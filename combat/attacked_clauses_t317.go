package combat

import (
	"log"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"server/config"
	"server/skilltext"
)

// t317：两条「原文只给名字/次数、没有任何数值列」的子句，各自接真实时点。
//
//	1) 15903804 / 15903910 / 15904004（回合结束自我净化族，实现体在 t239）：
//	   「自身回合结束时，若自身存在减益数目大于等于 4 个，则解除自身 2 个减益状态
//	     并赋予自身〈…〉状态，持续 2 回合。」—— 第二分句此前只解析未赋值
//	   （t239CleanseSpec.Grant 空），本文件提供「原文状态名 → BuffstateData 落子行」
//	   的精确反查与施加，消费点仍是唯一的 onActorTurnEnd 派发（t239OnActorTurnEndLocked）。
//	2) 15003182 第一分句（受击计数族）：
//	   「每受到 3 次攻击，为自身赋予〈防护罩〉状态，根据自身攻击力决定防护罩效果量，
//	     持续 1 回合。」—— 次数/持续取原文，护盾状态取配表 Desc2（ActiveBuffSpecsForSkill
//	     里唯一的盾态），盾量走既有 ShieldBuffSpec + ShieldAmountForSkill（基准=攻击力）。
//
// 不新增任何概率/系数：配表没有盾量系数列，生产值仍按既有口径为 0（状态照挂、日志
// 「护盾数值待取证」）；用例用 setSkillShieldRatioForTest 注入系数验证数值管线。

const (
	t317SkillShield int32 = 15003182
)

var (
	// 15903804 族：…则解除自身 N 个减益状态并赋予自身〈A〉[和〈B〉]状态，持续 M 回合。
	reT317CleanseGrant = regexp.MustCompile(`并赋予自身(.+?)状态，持续\s*([0-9]+)\s*回合`)
	reT317GrantName    = regexp.MustCompile(`〈([^〉]+)〉`)
	// 15003182：每受到 N 次攻击，为自身赋予〈防护罩〉状态，…，持续 M 回合。
	reT317Shield = regexp.MustCompile(`每受到\s*([0-9]+)\s*次攻击，为自身赋予〈防护罩〉状态[^。]*?持续\s*([0-9]+)\s*回合`)
)

// t317NameStates 状态名 → BuffstateData 落子行（缓存；同一次进程内只算一遍）。
//
// 反查链与客户端/协议一致：BuffstateData.buffItemShow → I18n Itemshow_name_<itemShow>。
// 同名多行时的取舍：先要「增益行」（bsType==1，与 t239IsBuffState 同口径），再取 id 最小
// ——与 config.BuffStateIDsForItemShow 注释里「有数值 Mods 优先、id 最小」同族规则，
// 只是本处没有 Mods 列可用，因此以「增益行 + 最小 id」为准，全部候选写进日志便于复核。
var (
	t317NameMu    sync.RWMutex
	t317NameCache map[string][]int32
)

func t317StateIDsForName(name string) []int32 {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil
	}
	t317NameMu.RLock()
	if cached, ok := t317NameCache[name]; ok {
		t317NameMu.RUnlock()
		return cached
	}
	t317NameMu.RUnlock()

	mgr := config.GetConfigManager()
	if mgr == nil {
		return nil
	}
	var all []int32
	for _, id := range mgr.AllBuffStateIDs() {
		st, ok := mgr.GetBuffState(id)
		if !ok || st == nil || st.ItemShow == 0 {
			continue
		}
		nm, ok := skilltext.ItemShowName(st.ItemShow)
		if !ok {
			continue
		}
		if skilltext.StripMarkup(nm) != name {
			continue
		}
		all = append(all, id)
	}
	// 增益行优先（bsType==1），其余保持升序在后（与「增益/减益同名的极小概率」无关，
	// 只保证不把减益行当作要赋予的增益）。
	var gains []int32
	for _, id := range all {
		if st, ok := mgr.GetBuffState(id); ok && st != nil && st.Type == 1 {
			gains = append(gains, id)
		}
	}
	pick := gains
	if len(pick) == 0 {
		pick = all
	}
	t317NameMu.Lock()
	if t317NameCache == nil {
		t317NameCache = make(map[string][]int32, 8)
	}
	t317NameCache[name] = pick
	t317NameMu.Unlock()
	if len(pick) > 0 {
		log.Printf("[Combat] t317 状态名反查 name=%s 候选=%v 取=%d", name, all, pick[0])
	}
	return pick
}

type t317ParseCacheKey struct {
	mgr     *config.ConfigManager
	descTbl *skilltext.DescTable
	ovID    int32
	level   int32
}

type t317CleanseGrantCached struct {
	states []int32
	dur    int32
	ok     bool
}

type t317ShieldSpecCached struct {
	spec t317ShieldSpec
	ok   bool
}

var (
	t317CleanseGrantCache sync.Map // t317ParseCacheKey -> t317CleanseGrantCached
	t317ShieldSpecCache   sync.Map // t317ParseCacheKey -> t317ShieldSpecCached
)

// t317CleanseGrantFor 解析「并赋予自身〈…〉状态，持续 M 回合」并反查落子行。
// 原文缺名/缺时长/名字查不到 ⇒ ok=false（不猜、不近填）。
func t317CleanseGrantFor(ovID, level int32) ([]int32, int32, bool) {
	if level <= 0 {
		return nil, 0, false
	}
	key := t317ParseCacheKey{
		mgr:     config.GetConfigManager(),
		descTbl: skilltext.DefaultDescTable(),
		ovID:    ovID,
		level:   level,
	}
	if v, hit := t317CleanseGrantCache.Load(key); hit {
		c := v.(t317CleanseGrantCached)
		return c.states, c.dur, c.ok
	}
	states, dur, ok := parseT317CleanseGrantFor(ovID, level)
	t317CleanseGrantCache.Store(key, t317CleanseGrantCached{states: states, dur: dur, ok: ok})
	return states, dur, ok
}

func parseT317CleanseGrantFor(ovID, level int32) ([]int32, int32, bool) {
	raw, ok := skilltext.DescFor(ovID, level)
	if !ok || strings.TrimSpace(raw) == "" {
		return nil, 0, false
	}
	text := skilltext.StripMarkup(raw)
	m := reT317CleanseGrant.FindStringSubmatch(text)
	if len(m) < 3 {
		return nil, 0, false
	}
	dur64, err := strconv.Atoi(strings.TrimSpace(m[2]))
	if err != nil || dur64 <= 0 {
		return nil, 0, false
	}
	names := reT317GrantName.FindAllStringSubmatch(m[1], -1)
	if len(names) == 0 {
		return nil, 0, false
	}
	states := make([]int32, 0, len(names))
	for _, nm := range names {
		ids := t317StateIDsForName(nm[1])
		if len(ids) == 0 {
			// 有一个名字查不到 ⇒ 整条子句按「机制/数值待取证」处理，不部分施加。
			log.Printf("[Combat] t317 状态名无法反查 skill=%d lv=%d name=%s", ovID, level, nm[1])
			return nil, 0, false
		}
		states = append(states, ids[0])
	}
	return states, int32(dur64), true
}

// t317ApplyCleanseGrantLocked 净化成功后按原文顺序赋予自身状态（同一回合、同一时点，
// 解除在前、赋予在后）。施加走既有 applyBuffLocked（同源同态刷新，不叠层）。
func (e *CombatEngine) t317ApplyCleanseGrantLocked(holder *CombatFighter, states []int32, dur int32, from int32) int {
	if e == nil || holder == nil || holder.IsDead || len(states) == 0 || dur <= 0 {
		return 0
	}
	n := 0
	for _, stateID := range states {
		if stateID <= 0 {
			continue
		}
		bs := BuffSpecFromConfig(stateID, dur)
		bs.Duration = dur
		bs.SourceSide, bs.SourcePos = holder.Side, holder.Position
		bs.Label = "t317:cleanse_grant:" + itoa32(from)
		if e.applyBuffLocked(holder.Side, holder.Position, bs) {
			n++
		}
	}
	if n > 0 {
		log.Printf("[Combat] t317 净化后赋予自身 holder=%s pos=%d states=%v dur=%d from=%d", holder.Name, holder.Position, states, dur, from)
	}
	return n
}

// t317ShieldSpec 15003182 第一分句的参数化规格。
type t317ShieldSpec struct {
	Every   int32 // 「每受到 N 次攻击」
	Dur     int32 // 「持续 M 回合」
	StateID int32 // 配表 Desc2 里的盾态（ActiveBuffSpecsForSkill 唯一 isShield 行）
}

// t317ShieldSpecFor 逐级解析（原文次数/持续 + 配表盾态）；缺一 fail-open。
func t317ShieldSpecFor(ovID, level int32) (t317ShieldSpec, bool) {
	if level <= 0 {
		return t317ShieldSpec{}, false
	}
	key := t317ParseCacheKey{
		mgr:     config.GetConfigManager(),
		descTbl: skilltext.DefaultDescTable(),
		ovID:    ovID,
		level:   level,
	}
	if v, hit := t317ShieldSpecCache.Load(key); hit {
		c := v.(t317ShieldSpecCached)
		return c.spec, c.ok
	}
	spec, ok := parseT317ShieldSpecFor(ovID, level)
	t317ShieldSpecCache.Store(key, t317ShieldSpecCached{spec: spec, ok: ok})
	return spec, ok
}

func parseT317ShieldSpecFor(ovID, level int32) (t317ShieldSpec, bool) {
	var out t317ShieldSpec
	raw, ok := skilltext.DescFor(ovID, level)
	if !ok || strings.TrimSpace(raw) == "" {
		return out, false
	}
	text := skilltext.StripMarkup(raw)
	m := reT317Shield.FindStringSubmatch(text)
	if len(m) < 3 {
		return out, false
	}
	every, e1 := strconv.Atoi(strings.TrimSpace(m[1]))
	dur, e2 := strconv.Atoi(strings.TrimSpace(m[2]))
	if e1 != nil || e2 != nil || every <= 0 || dur <= 0 {
		return out, false
	}
	stateID := int32(0)
	for _, sp := range ActiveBuffSpecsForSkill(ovID, level) {
		if sp.StateID > 0 && isShieldBuffState(sp.StateID) {
			stateID = sp.StateID
			break
		}
	}
	if stateID == 0 {
		return out, false
	}
	out.Every, out.Dur, out.StateID = int32(every), int32(dur), stateID
	return out, true
}

// t317ShieldSkillOf 取该单位身上承载 15003182 的技能条目（按 overview id）。
func t317ShieldSkillOf(f *CombatFighter) *CombatSkill {
	if f == nil {
		return nil
	}
	for _, sk := range f.Skills {
		if sk != nil && sk.OverviewID == t317SkillShield && sk.SkillLevel > 0 {
			return sk
		}
	}
	return nil
}

// t317NeedsHitCount 该单位是否有需要「逐次受击计数」的子句（15900911 每第 N 次电击 /
// 15003182 每 N 次护盾）。只有这些持有者才累加计数，别的单位不涨。
func t317NeedsHitCount(f *CombatFighter) bool {
	if f == nil {
		return false
	}
	if t317ShieldSkillOf(f) != nil {
		return true
	}
	return t302SkillOf(f, t302SkillEvery) != nil
}

// t317CountHitLocked 真实受击计数（进程内唯一自增点）。
//
// 为什么单独抽出来：15900911（每第 2 次电击）与 15003182（每 3 次护盾）必须共用
// **同一次**受击计数——若各自自增，15003182 的「100%+概率额外一发」会被算成多次攻击，
// 计数直接翻倍。因此计数只在这里加一次，两个子句都读同一个值。
func (e *CombatEngine) t317CountHitLocked(victim *CombatFighter) int32 {
	if victim == nil || victim.IsDead {
		return 0
	}
	if !t317NeedsHitCount(victim) {
		return victim.T302HitsTaken
	}
	victim.T302HitsTaken++
	return victim.T302HitsTaken
}

// t317ShieldOnHitLocked 15003182 第一分句：每第 N 次受击给自身挂〈防护罩〉M 回合。
func (e *CombatEngine) t317ShieldOnHitLocked(victim *CombatFighter, hits int32) {
	if e == nil || victim == nil || victim.IsDead {
		return
	}
	sk := t317ShieldSkillOf(victim)
	if sk == nil {
		return
	}
	spec, ok := t317ShieldSpecFor(sk.OverviewID, sk.SkillLevel)
	if !ok || spec.Every <= 0 || hits <= 0 || hits%spec.Every != 0 {
		return
	}
	amount := ShieldAmountForSkill(victim, sk)
	bs := ShieldBuffSpec(spec.StateID, spec.Dur, amount, "t317:shield:"+itoa32(sk.OverviewID))
	// 护盾是「为自身赋予」，owner 必须落在自身（与 t275/t239 的自身状态同口径），
	// 否则 BuffSeq 上会被读成他人来源。
	bs.SourceSide, bs.SourcePos = victim.Side, victim.Position
	e.applyBuffLocked(victim.Side, victim.Position, bs)
	log.Printf("[Combat] t317 每%d次受击护盾 holder=%s pos=%d hits=%d state=%d dur=%d amount=%d atk=%d",
		spec.Every, victim.Name, victim.Position, hits, spec.StateID, spec.Dur, amount, victim.EffectiveAtk())
}
