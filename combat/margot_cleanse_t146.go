package combat

// t146：玛格特 601/602/603 的净化条款（原文逐级概率 + 目标选择）。
//
// 【原文依据】work/device_lua_all/I18nData_Xls.lua 未屏蔽原文，18 条（三技能 × L1..L6）：
//
//	15000601「轻啄」  单体敌方 106/111.3/111.3/121.9/121.9/137.8% 攻击力伤害，
//	                  **有 50/50/60/60/75/75% 的概率为随机 1 名己方目标清除 1 个减益状态**
//	15000602「展翅」  **为全体己方目标清除 1 个减益状态**，为目标恢复 10/10.5/11/12/13/14.5% 目标最大生命值
//	                  （文案无概率 ⇒ 100%）
//	15000603「羽落」  为 1 名己方目标恢复 40/42/44/48/52/58% 目标最大生命值，
//	                  **并为目标清除 全部 减益状态**；赋予目标〈免疫〉状态，持续 2 回合（文案无概率 ⇒ 100%）
//
// 【为什么用白名单而不是扩 ParseDispelSpecFromDesc 词表】t145（REACTION_AND_CLEANSE.md §6.1）
// 已证实：该解析器吃的是 ActiveDescFor 掩码展示串，且扩「清除/减益」词会把其他技能一并重分类。
// 本文件只登记这三个技能，概率/数量逐级取自**原文常量表**（下方表格，逐行来源见注释），
// 不做 lv>=5?75:50 之类外推，也不从展示串取数。
//
// 【目标选择口径（原文未写明的部分，明确假设，不择优）】
//   - 601「随机 1 名己方目标」：候选 = 施法者一方**全部存活成员（含自身）**，等概率随机 1 名；
//     不排除自身、不优先有减益者（原文没有这种措辞）；若该成员身上没有可移除减益，则本次净化自然无效果。
//   - 602「全体己方目标」：施法者一方全部存活成员，各清 1 个。
//   - 603「为 1 名己方目标…并为目标清除全部减益」：只对**本次治疗实际选中的目标**生效，
//     不因 boxType==1 退化成「只清施法者」，也不扩展到其他友军。
//
// 【禁疗无关】净化直接走 ExecuteDispelLocked，不复用 IsFighterBanHeal 守卫：禁疗只钳治疗量。
//
// 【免疫（载体已定位，本文件不涉及）】603 的〈免疫〉：配表 lv1..lv6Desc2 = 50999503 是 ItemshowData「免疫」指针，
// 经 BuffstateData.buffItemShow 反查得 50000371–50000380（bsInfluence=5003，icon buff_immunity），仓库常量
// buffStateImmune=50000371（combat/buff.go）即此族；本文件只做净化。603 的**实际目标**与「持续 2 回合」的
// duration 待 E2E 取证：原文 I18n「赋予目标〈免疫〉」与配表压缩文案「赋予全体己方目标免疫」目标口径冲突。

import (
	"sort"
)

const (
	margotCleanseT146Ov1 int32 = 15000601 // 轻啄：单体伤害 + 概率清洁随机 1 名己方
	margotCleanseT146Ov2 int32 = 15000602 // 展翅：治疗全体己方 + 全体各清 1 个
	margotCleanseT146Ov3 int32 = 15000603 // 羽落：治疗 1 名己方 + 该目标清全部
)

// margotCleanseT146Prob 逐级净化概率（%）——**逐行来自 I18n 未屏蔽原文**：
//
//	601: lv1「有 50% 的概率」lv2「有 50% 的概率」lv3「有 60% 的概率」
//	     lv4「有 60% 的概率」lv5「有 75% 的概率」lv6「有 75% 的概率」
//	602/603: 六级文案均无概率措辞 ⇒ 按必中 100（与 t52 既有「无概率文本按 100% 处理」同口径）
var margotCleanseT146Prob = map[int32][6]int32{
	margotCleanseT146Ov1: {50, 50, 60, 60, 75, 75},
	margotCleanseT146Ov2: {100, 100, 100, 100, 100, 100},
	margotCleanseT146Ov3: {100, 100, 100, 100, 100, 100},
}

// margotCleanseT146Mode 净化目标选择模式（决定"清谁"，与被移除数量无关）。
type margotCleanseT146Mode int32

const (
	margotCleanseModeNone          margotCleanseT146Mode = iota
	margotCleanseModeRandomAllyOne                       // 601：己方池随机 1 名
	margotCleanseModeAllAllies                           // 602：全体己方各 1 个
	margotCleanseModeHealTargetAll                       // 603：本次治疗目标，全部
)

// margotCleanseT146SpecFor 返回该技能该等级的净化参数与目标选择模式。
// 只认 601/602/603；其他技能返回 ok=false，交给 t52/t67 原有管线，行为不变。
func margotCleanseT146SpecFor(sk *CombatSkill) (DispelSpec, margotCleanseT146Mode, bool) {
	if sk == nil {
		return DispelSpec{}, margotCleanseModeNone, false
	}
	prob, ok := margotCleanseT146Prob[sk.OverviewID]
	if !ok {
		return DispelSpec{}, margotCleanseModeNone, false
	}
	lv := sk.SkillLevel
	if lv <= 0 {
		lv = 1
	}
	if lv > int32(len(prob)) { // 配表 maxLevel = 6；超出按末级，不外推
		lv = int32(len(prob))
	}
	spec := DispelSpec{IsDispel: true, TargetType: 2, Probability: prob[lv-1]}
	switch sk.OverviewID {
	case margotCleanseT146Ov2:
		spec.Count = 1 // 「清除 1 个减益状态」
		return spec, margotCleanseModeAllAllies, true
	case margotCleanseT146Ov3:
		spec.Count = 0 // 「清除 全部 减益状态」⇒ 0 = 全部（DispelSpec 约定）
		return spec, margotCleanseModeHealTargetAll, true
	default:
		spec.Count = 1 // 「清除 1 个减益状态」
		return spec, margotCleanseModeRandomAllyOne, true
	}
}

// margotCleanseT146AllyPoolLocked 返回施法者一方的存活成员，按位置升序（随机取模不受 map 顺序影响）。
func (e *CombatEngine) margotCleanseT146AllyPoolLocked(actor *CombatFighter) []*CombatFighter {
	if e == nil || actor == nil {
		return nil
	}
	team := e.teamForSideLocked(actor.Side)
	pool := make([]*CombatFighter, 0, len(team))
	for _, f := range team {
		if f != nil && !f.IsDead {
			pool = append(pool, f)
		}
	}
	sort.Slice(pool, func(i, j int) bool { return pool[i].Position < pool[j].Position })
	return pool
}

// margotCleanseT146TargetsLocked 计算本次净化的目标清单。
// ok=false 表示"不是本任务的三个技能"，调用方沿用原有 liveTargets / 施法者兜底逻辑。
func (e *CombatEngine) margotCleanseT146TargetsLocked(actor *CombatFighter, sk *CombatSkill, liveTargets []*CombatFighter) ([]*CombatFighter, bool) {
	if e == nil || actor == nil || sk == nil {
		return nil, false
	}
	_, mode, ok := margotCleanseT146SpecFor(sk)
	if !ok {
		return nil, false
	}
	switch mode {
	case margotCleanseModeRandomAllyOne:
		pool := e.margotCleanseT146AllyPoolLocked(actor)
		if len(pool) == 0 {
			return []*CombatFighter{}, true // 无可选（理论不可达：施法者存活）⇒ 本次不清，绝不回落清施法者
		}
		return e.chooseRandomFightersLocked(pool, 1, "t146:margot-cleanse:pick", "t146:margot-cleanse"), true
	case margotCleanseModeAllAllies:
		return e.margotCleanseT146AllyPoolLocked(actor), true
	case margotCleanseModeHealTargetAll:
		out := make([]*CombatFighter, 0, len(liveTargets))
		for _, t := range liveTargets {
			if t != nil && !t.IsDead && t.Side == actor.Side {
				out = append(out, t)
			}
		}
		if len(out) == 0 {
			return nil, false // 拿不到本次治疗目标 ⇒ 交回原有兜底（不猜别的友军）
		}
		return out, true
	}
	return nil, false
}
