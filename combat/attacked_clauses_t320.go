package combat

import (
	"log"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"server/skilltext"
)

// t320：15904704〈仿傀儡生命体〉除「单体贯穿净化」（t280 已实现）之外的其余子句。
//
// 原文 lv1（i18n_all_shards.lua，配表 maxLevel=1 / isPassive=1 / skillPos=4）逐字：
//
//	「敌方每 4 次回合结束时，赋予自身〈状态命中上升〉、〈状态抵抗上升〉、〈命中率上升〉、
//	   〈速度上升〉、〈防御力上升〉、〈免疫〉状态中的 2 个，持续 1 回合。
//	  敌方回合结束时，推进自身行动条 10%。
//	  受到单体贯穿攻击后，解除自身 2 个增益状态；受到群体攻击的伤害提高 15%。
//	  不受克制关系影响。」
//
// 分工（不重复挂）：
//   - 「受到单体贯穿攻击后，解除自身 2 个增益状态」→ t280，本文件不碰。
//   - 其余四条 → 本文件。
//
// 视角：holder 是**敌方 BOSS**，原文里的「敌方」= holder 的**对面阵营**（通常是玩家侧）。
// 因此计数判据是 actor.Side != holder.Side，不是「任意角色」也不是「自身回合」。
const t320SkillID int32 = 15904704

// t320Spec 四条子句的参数化规格（逐级读原文，缺一 fail-open）。
type t320Spec struct {
	Every          int32   // 「敌方每 N 次回合结束时」
	GrantCount     int32   // 「状态中的 M 个」
	GrantDur       int32   // 「持续 R 回合」
	Proceed        float32 // 「推进自身行动条 P%」→ P/100
	GroupDamagePct int32   // 「受到群体攻击的伤害提高 G%」
	IgnoreElement  bool    // 「不受克制关系影响」
}

var (
	reT320TurnEndGrant = regexp.MustCompile(`敌方每\s*([0-9]+)\s*次回合结束时，赋予自身(.+?)状态中的\s*([0-9]+)\s*个，持续\s*([0-9]+)\s*回合`)
	reT320Proceed      = regexp.MustCompile(`敌方回合结束时，推进自身行动条\s*([0-9]+(?:\.[0-9]+)?)\s*%`)
	reT320GroupDamage  = regexp.MustCompile(`受到群体攻击的伤害提高\s*([0-9]+(?:\.[0-9]+)?)\s*%`)
	reT320Name         = regexp.MustCompile(`〈([^〉]+)〉`)
	reT320IgnoreElem   = regexp.MustCompile(`不受克制关系影响`)

	t320PoolMu    sync.RWMutex
	t320PoolCache map[string][]int32
)

// t320SpecCache 解析结果缓存（伤害链与回合结束链每帧都会问一次，避免重复跑正则）。
var t320SpecCache sync.Map // key "ovID/level" -> t320Spec

// t320SpecFor 逐级解析四条子句；非法级/缺原文/任一子句缺失即 ok=false（不猜、不近填）。
func t320SpecFor(ovID, level int32) (t320Spec, bool) {
	var out t320Spec
	if level <= 0 {
		return out, false
	}
	key := itoa32(ovID) + "/" + itoa32(level)
	if v, ok := t320SpecCache.Load(key); ok {
		out = v.(t320Spec)
		return out, out.Every > 0
	}
	raw, ok := skilltext.DescFor(ovID, level)
	if !ok || strings.TrimSpace(raw) == "" {
		return out, false
	}
	text := skilltext.StripMarkup(raw)
	m := reT320TurnEndGrant.FindStringSubmatch(text)
	if len(m) < 5 {
		return out, false
	}
	every, e1 := strconv.Atoi(strings.TrimSpace(m[1]))
	grantN, e2 := strconv.Atoi(strings.TrimSpace(m[3]))
	grantDur, e3 := strconv.Atoi(strings.TrimSpace(m[4]))
	if e1 != nil || e2 != nil || e3 != nil || every <= 0 || grantN <= 0 || grantDur <= 0 {
		return out, false
	}
	pm := reT320Proceed.FindStringSubmatch(text)
	if len(pm) < 2 {
		return out, false
	}
	procPct, e4 := strconv.ParseFloat(strings.TrimSpace(pm[1]), 64)
	if e4 != nil || procPct <= 0 {
		return out, false
	}
	gm := reT320GroupDamage.FindStringSubmatch(text)
	if len(gm) < 2 {
		return out, false
	}
	groupPct, e5 := strconv.ParseFloat(strings.TrimSpace(gm[1]), 64)
	if e5 != nil || groupPct <= 0 {
		return out, false
	}
	out.Every = int32(every)
	out.GrantCount = int32(grantN)
	out.GrantDur = int32(grantDur)
	out.Proceed = float32(procPct / 100.0)
	out.GroupDamagePct = int32(groupPct)
	out.IgnoreElement = reT320IgnoreElem.MatchString(text)
	t320SpecCache.Store(key, out)
	return out, true
}

// t320PoolStates 「〈A〉、〈B〉…状态中的 M 个」里的候选状态池（按原文顺序逐名反查）。
//
// 名字→落子行沿用 t317 的同一通道（BuffstateData.buffItemShow → I18n Itemshow_name_<id>，
// 增益行优先、id 最小）；名字列表来自本技能原文，不写死 id。
func t320PoolStates(ovID, level int32) []int32 {
	key := itoa32(ovID) + "/" + itoa32(level)
	t320PoolMu.RLock()
	if v, ok := t320PoolCache[key]; ok {
		t320PoolMu.RUnlock()
		return v
	}
	t320PoolMu.RUnlock()

	raw, ok := skilltext.DescFor(ovID, level)
	if !ok {
		return nil
	}
	text := skilltext.StripMarkup(raw)
	m := reT320TurnEndGrant.FindStringSubmatch(text)
	if len(m) < 5 {
		return nil
	}
	names := reT320Name.FindAllStringSubmatch(m[2], -1)
	pool := make([]int32, 0, len(names))
	for _, nm := range names {
		ids := t317StateIDsForName(nm[1])
		if len(ids) == 0 {
			log.Printf("[Combat] t320 状态名无法反查 skill=%d lv=%d name=%s（池不完整，整条子句 fail-open）", ovID, level, nm[1])
			return nil
		}
		pool = append(pool, ids[0])
	}
	if len(pool) == 0 {
		return nil
	}
	t320PoolMu.Lock()
	if t320PoolCache == nil {
		t320PoolCache = make(map[string][]int32, 2)
	}
	t320PoolCache[key] = pool
	t320PoolMu.Unlock()
	return pool
}

// t320PickFn 从候选池里挑 n 个。
//
// 【未证 + 显式工程选择，不编造概率】原文只写「…状态中的 2 个」，**没有给抽取规则**：
// 既没有「随机/几率/概率」字样，配表 Desc2 也没有权重列（ActiveBuffSpecsForSkill 实测为空）。
// 因此生产**不做随机抽取**：
//   - 按原文里状态的书写顺序取前 n 个（deterministic、可复现、同一输入恒定结果）；
//   - 不引入任何概率常数，也不使用不受控的 rand 源（会让同一场战斗不可复现）；
//   - 标记 unknown：若日后拿到原版抽取证据（随机 / 权重 / 固定优先级），只需替换本函数，
//     调用方与用例不动。用例用 SetT320PickForTest 注入任意序列（含"随机"实现）验证接口形状。
var t320PickFn = func(pool []int32, n int) []int32 {
	if n <= 0 || len(pool) == 0 {
		return nil
	}
	if n > len(pool) {
		n = len(pool)
	}
	out := make([]int32, 0, n)
	out = append(out, pool[:n]...)
	return out
}

// SetT320PickForTest 只供测试替换抽取实现，返回恢复函数。生产代码不得调用。
func SetT320PickForTest(fn func(pool []int32, n int) []int32) func() {
	old := t320PickFn
	if fn != nil {
		t320PickFn = fn
	}
	return func() { t320PickFn = old }
}

// t320HolderSpec 该单位是否持有 15904704 且该级原文可解析。
func t320HolderSpec(f *CombatFighter) (t320Spec, int32, bool) {
	if f == nil {
		return t320Spec{}, 0, false
	}
	for _, sk := range f.Skills {
		if sk == nil || sk.OverviewID != t320SkillID || sk.SkillLevel <= 0 {
			continue
		}
		if spec, ok := t320SpecFor(sk.OverviewID, sk.SkillLevel); ok {
			return spec, sk.SkillLevel, true
		}
	}
	return t320Spec{}, 0, false
}

// t320OnActorTurnEndLocked 真实生命周期入口（每个行动者回合结束时一次，不复用回合开始）。
//
// 只数「敌方」= holder 对面阵营的真实回合结束：
//   - 每次这样的回合结束：holder 自身推进 P%（原文第二句，无次数条件）；
//   - 第 N 次（N 的整数倍）：赋予自身候选池中的 M 个状态，持续 R 回合。
func (e *CombatEngine) t320OnActorTurnEndLocked(actor *CombatFighter) {
	if e == nil || actor == nil || actor.IsDead {
		return
	}
	for _, holder := range e.t239AllFighters() {
		spec, level, ok := t320HolderSpec(holder)
		if !ok {
			continue
		}
		if holder.Side == actor.Side {
			continue // 「敌方回合结束时」：自身/同阵营回合结束不算
		}
		holder.T320EnemyTurnEnds++
		// 第二句：敌方每次回合结束 → 自身推条 P%。同一 owner 每次事件只推一次。
		e.addProceedingLocked(holder, spec.Proceed)
		if spec.Every > 0 && holder.T320EnemyTurnEnds%spec.Every == 0 {
			pool := t320PoolStates(t320SkillID, level)
			picked := t320PickFn(pool, int(spec.GrantCount))
			if len(picked) == 0 {
				log.Printf("[Combat] t320 第 %d 次敌方回合结束：状态池为空，跳过赋予 holder=%s", holder.T320EnemyTurnEnds, holder.Name)
				continue
			}
			for _, stateID := range picked {
				bs := BuffSpecFromConfig(stateID, spec.GrantDur)
				bs.Duration = spec.GrantDur
				bs.SourceSide, bs.SourcePos = holder.Side, holder.Position
				bs.Label = "t320:turnend:" + itoa32(t320SkillID)
				e.applyBuffLocked(holder.Side, holder.Position, bs)
			}
			log.Printf("[Combat] t320 第 %d 次敌方回合结束 holder=%s pos=%d 赋予 %v 持续 %d",
				holder.T320EnemyTurnEnds, holder.Name, holder.Position, picked, spec.GrantDur)
		}
	}
}

// t320IsGroupAttack 「受到群体攻击」的判据 = **配表设计目标数**，不是 len(targets)
// （引擎对群体技能逐目标结算，len(targets) 恒为 1）。TargetAmount==-1 是「全体」，
// 同属群体；0/1（单体或未知）一律不算。
func t320IsGroupAttack(sk *CombatSkill) bool {
	if sk == nil {
		return false
	}
	return sk.TargetAmount <= -1 || sk.TargetAmount >= 2
}

// t320GroupDamageMul 15904704「受到群体攻击的伤害提高 G%」的乘区（无该子句=1.0）。
//
// 只在伤害乘区里乘一次（与减伤/克制/贯穿连乘），治疗不吃（调用点在 !healSkill 分支内）。
func (e *CombatEngine) t320GroupDamageMul(victim *CombatFighter, sk *CombatSkill) float64 {
	spec, _, ok := t320HolderSpec(victim)
	if !ok || spec.GroupDamagePct <= 0 {
		return 1.0
	}
	if !t320IsGroupAttack(sk) {
		return 1.0
	}
	return 1.0 + float64(spec.GroupDamagePct)/100.0
}

// t320IgnoresElementCounter 「不受克制关系影响」：holder 作为**防御方**时属性关系归零
// （优势方不再吃 ×1.10，也不再触发偏斜），复用 elementRelationFor 这一唯一入口。
// 未持该被动的单位完全不受影响。
func t320IgnoresElementCounter(f *CombatFighter) bool {
	spec, _, ok := t320HolderSpec(f)
	if !ok {
		return false
	}
	return spec.IgnoreElement
}
