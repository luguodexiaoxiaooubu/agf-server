package combat

import (
	"regexp"
	"strings"

	"server/config"
)

// t103 / 15016902 被动两句（原文逐级，I18n Skilloverview_lv{1..5}Desc_15016902）：
//
//	自身存在减益状态时，速度上升 10/15/20/25/30% 。
//	不会受到〈眩晕〉、〈宕机〉、〈挑衅〉状态的影响。
//
// 配表链：isPassive=1 / skillPos=2；lvNPassive 每级两条状态
// （50169210: bsInfluence=20101、50169230: bsInfluence=20001，均 buffItemShow=0 / bsAddEffect=0）。
// **20101/20001 是通用触发载体**（equipment_suit.go 记录 50501002/50501005/50501007=20101、
// 50501001/50501004=20001，分别承载免疫套装/掠能/剥蚀/干扰/反应装甲），不是语义类，
// 因此实现按 **技能 id + 等级** 从原文取数，不用 influence 猜语义。
const t103Passive16902 int32 = 15016902

// reT103DebuffSpeedUp 第 1 句：只在「自身存在减益状态时」成立，数值即等级值。
var reT103DebuffSpeedUp = regexp.MustCompile(`自身存在减益状态时，速度上升\s*([0-9]+(?:\.[0-9]+)?)\s*%`)

// reT103NamedImmune 第 2 句：具名状态免疫。名字→influence 由既有语义常量绑定
// （BuffInfluenceStun/Downtime/Taunt，见 control_dispel.go:29-31 与 taunt.go:18）。
var reT103NamedImmune = regexp.MustCompile(`不会受到〈([^〉]+)〉(?:、〈([^〉]+)〉)?(?:、〈([^〉]+)〉)?状态的影响`)

// t103NamedStateInfluence 具名状态 → BuffstateData.bsInfluence（**稳定语义键**）。
//
// 身份由 t135（skill-ledger-analyst）全库实测给出（identity_bindings/IDENTITY_BINDINGS.csv）：
//
//	眩晕 = Itemshow 50999602（desc「无法行动」；不可解除变体 50999652）→ 122 个状态，键 bsInfluence=5102
//	宕机 = Itemshow 50999601（desc「无法行动/受击暴击率+100%/受伤解除」；变体 50999651）→ 42 个状态，键 bsInfluence=5101
//	挑衅 = Itemshow 50999607（desc「轮到自身行动时强制用基本技能攻击该状态添加者」；变体 50999657）→ 88 个状态，键 bsInfluence=5107
//
// 链路 ItemshowData.name/description → BuffstateData.buffItemShow → state id；**bsInfluence 才是判定键**
// （不能用 BuffeffectData.beInfluence：全表 5307 行无 5101/5102/5107 任何一行）。
// 同名状态有 122/42/88 个共享 ⇒ 名字不能唯一定 state，只能定 influence 类别，这与原文
// 「不会受到〈眩晕〉…状态的影响」的类别语义一致；具体某技能用哪个 state 由该技能 lvNBuff 决定，
// 本被动的作用对象是**所有**该类别的新状态，故按 influence 类判才是原文口径。
var t103NamedStateInfluence = map[string]int32{
	"眩晕": BuffInfluenceStun,     // 5102
	"宕机": BuffInfluenceDowntime, // 5101
	"挑衅": BuffInfluenceTaunt,    // 5107
}

// t103PassiveText 取持有者身上 15016902 的该级原文（未命中返回空串）。
func t103PassiveText(f *CombatFighter) (int32, string) {
	if f == nil {
		return 0, ""
	}
	for _, sk := range f.Skills {
		if sk == nil || sk.OverviewID != t103Passive16902 || sk.SkillLevel <= 0 {
			continue
		}
		return sk.SkillLevel, strings.Join(t12SkillTexts(sk.OverviewID, sk.SkillLevel), "\n")
	}
	return 0, ""
}

// t103DebuffSpeedPct 第 1 句的速度上升百分比（等级值；未持有/原文不匹配 ⇒ false）。
func t103DebuffSpeedPct(f *CombatFighter) (float64, bool) {
	if f == nil {
		return 0, false
	}
	mgr := config.GetConfigManager()
	for _, sk := range f.Skills {
		if sk == nil || sk.OverviewID != t103Passive16902 {
			continue
		}
		// 合法等级门（同 15009302）：超配表 maxLevel 一律不解析，防止文本检索回落近填。
		if mgr != nil {
			if ov, ok := mgr.GetSkillOverview(sk.OverviewID); ok && ov != nil && sk.SkillLevel > ov.MaxLevel {
				return 0, false
			}
		}
		if pct, ok := t35TextNum(sk.OverviewID, sk.SkillLevel, reT103DebuffSpeedUp); ok && pct > 0 && pct <= 100 {
			return pct, true
		}
		return 0, false
	}
	return 0, false
}

// t103HasAnyDebuff 第 1 句的条件：「自身存在减益状态」。
// 口径 = bsType∈{2（弱化）,4} 或控制类状态，与 t61 的 t61TargetHasDebuff 同源但补上控制类
// （控制状态在配表里不一定标 Type=2）。
//
// **不按 Duration>0 过滤**：本仓库把 Duration=0 定义为**永久挂载**（passive.go:122
// 「BuffSpecFromConfig(stateID, 0) // Duration=0：永久（TickBuffs 不递减）」），
// 永久减益/永久控制同样是「存在减益状态」，用 Duration>0 会把它们错误排除。
// 过期的实例由 TickBuffs 直接移除（不会以 Duration<=0 的形式留在 Buffs 里），
// 因此这里遍历 Buffs 即"当前实际存在的状态"，不再叠一层 Duration 判据。
func t103HasAnyDebuff(f *CombatFighter) bool {
	if f == nil {
		return false
	}
	mgr := config.GetConfigManager()
	if mgr == nil {
		return false
	}
	for _, b := range f.Buffs {
		if b == nil {
			continue
		}
		if isControlBuffState(b.StateID) {
			return true
		}
		if cfg, ok := mgr.GetBuffState(b.StateID); ok && cfg != nil && (cfg.Type == 2 || cfg.Type == 4) {
			return true
		}
	}
	return false
}

// t103NamedImmuneInfluences 第 2 句：持有者 15016902 免疫的 influence 集合。
// **必须由原文驱动**：只免疫原文逐字列出的名字，原文没有的不加（不整族免疫）。
func t103NamedImmuneInfluences(f *CombatFighter) map[int32]bool {
	level, text := t103PassiveText(f)
	if level <= 0 || strings.TrimSpace(text) == "" {
		return nil
	}
	m := reT103NamedImmune.FindStringSubmatch(text)
	if m == nil {
		return nil
	}
	out := make(map[int32]bool, 3)
	for _, name := range m[1:] {
		if name == "" {
			continue
		}
		if inf, ok := t103NamedStateInfluence[name]; ok {
			out[inf] = true
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// t103NamedImmuneBlocks 第 2 句的生产门：新状态的影响类别是否被具名免疫拦下。
func t103NamedImmuneBlocks(f *CombatFighter, influence int32, stateID int32) bool {
	set := t103NamedImmuneInfluences(f)
	if len(set) == 0 {
		return false
	}
	// 只认 bsInfluence 类别（t135：这是全库稳定语义键）。不额外用 isControlBuffState 兜底 ——
	// 那个 helper 拿 influence 常量与 **state id** 比较，会把别的类别也扫进来，属过度拦截。
	return set[influence]
}
