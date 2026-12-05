package combat

// dk：灵魂收集族真实 profile 工厂（死亡/击杀被动真正消费的唯一新增逻辑）。
//
// 范围（六个推进 ID 逐级原文核销，不宣称 46 个死亡技能）：
// 击杀链 15001302/15001304/15001311/15001312/15001313/15001314
// ——「自身击杀敌人时，赋予自身〈攻击力上升〉状态，持续 2 回合，
// 使用「灵魂收集」进行追击，使用「灵魂收集」击杀敌人时，不会再次触发追击。」
// 死亡推进 15001304/15001311（+20%）/15001312/15001313/15001314（+25%）
// ——「有敌方目标死亡时，推进自身行动条 N%。」15001302 无此句，不推进。
//
// 原文证据（client_dump/configs_lua/I18nData_Xls.lua）：
// 15001302 :21101（63.6%，速度 +0.05%/点）；15001304 :21127（63.6%，+20%）；
// 15001311 :21140（68.9%，+20%；EW :21192 佐证 63.6%→68.9%）；
// 15001312 :21153（68.9%，+25%；EW :21193 佐证 20%→25%）；
// 15001313 :21166（68.9%，速度 +0.05%/点，暴击时暴伤 +30%；EW :21194 佐证）；
// 15001314 :21179（68.9%，速度 +0.09%/点，暴击时暴伤 +30%；EW :21195 佐证）。
// 状态名 :11712-11713（50999001「攻击力上升」50%，Desc2 通道）。
//
// 本族只在既有 t114 消费点复用，不另起事件派发（前死亡路 dkConsumeKillLocked /
// dkOnFighterDiedLocked / DkChaseReq 与 t47->t114 重复，已删除）：
//   - 击杀：t47KillFamilyLocked 尾部（kill_family_t47.go:194）
//     -> t114KillFamilyExtraLocked -> t114KillSoulCollectLocked（本族唯一击杀入口；
//     已在 !isExtraAction 域内，追击（isExtraAction=true）击杀天然不再递归）；
//   - 死亡：onUnitDiedLocked 尾部（trigger_death_t12.go:271）
//     -> t114OnAnyUnitDownLocked（finishDeathLocked:92-95 只在真实死亡派发，
//     救回不派发；每次阵亡各推一次）。
//
// 公共虚拟技能契约（共享入口由主控串行接线，本文件不碰既有文件）：
// R1 t35ExtraReq.skill 字段已由本轮加入（counter_t35.go）：非空时 drain 调用
// e.executeSkillWithOverrideLocked(actor, slot, targetPos, nil, true, false, skill)，
// 为空仍走原槽位（既有反击/援助/追加零改动）。override 方法本身由主控在
// engine_skill.go 提供（本文件只调用，不定义，避免重复定义）。
// R2 暴伤：engine_skill.go 暴击乘区 t114CastCritDmgBonusLocked 调用处（:725
// 附近）旁加一行：if bonus := dkSoulCritBonus(sk.OverviewID); bonus > 0 {
// critMul *= 1.0 + bonus }（主控串行写入）。
// R3 engine_push：t35 队列子施放 res（T35LastExtraResForTest 可见）当前未并入
// 外层 res.TargetHits/追加表现队列，报告已指出，先不改（客户端证据由另一成员读）。
//
// 未实现（缺原证，不断言）：46 个死亡技能中除本族外的全部；追击外其他 313/314
// 文案项无；t114SoulPushIDs 之外的推进资格无。

import (
	"server/config"
	"server/skilltext"
)

// dkSoulChaseProfile 构造灵魂收集追击的真实具名技能 profile。
//
// 输入 holder 是持有者技能表里的被动本体（六 ID 之一，等级即追击等级）。
// 配表事实：holder 自身的 Skillsum（11001320/11001350…）本来就是
// targetAmount=-1、boxType=1 的全体敌方载体，branch segs 只做段切分；
// 真实倍率与速度加成在 I18n 原文通道（skilltext.StatScaleFor）。
// 因此：以 ResolveSkill(holder)/skillFromResolved 为骨架（真实段表/sum/branch），
// 关被动标记、开 ScaleBySpeed（速度载体），目标域保持全体敌方；
// TextRate 回退保底只在原文通道未接管时生效（主路径 textStatScaleBasePower
// 返回 mulOverride=1 会忽略 TotalRate，不双算）。
// 资格外 ID / 缺配表 / 缺原文基量返回 nil（fail-closed，不猜）。
func dkSoulChaseProfile(holder *CombatSkill) *CombatSkill {
	if holder == nil || holder.OverviewID <= 0 || holder.SkillLevel <= 0 {
		return nil
	}
	switch holder.OverviewID {
	case 15001302, 15001304, 15001311, 15001312, 15001313, 15001314:
	default:
		return nil
	}
	mgr := config.GetConfigManager()
	if mgr == nil {
		return nil
	}
	rs := mgr.ResolveSkill(holder.OverviewID, holder.SkillLevel)
	if rs == nil {
		return nil
	}
	sk := skillFromResolved(rs)
	if sk == nil {
		return nil
	}
	sk.IsPassive = false
	sk.ScaleBySpeed = true
	sk.TargetAmount = -1
	sk.BoxType = 1
	sk.TargetOnly = 0
	sk.IsAOE = true
	if scale := skilltext.StatScaleFor(holder.OverviewID, holder.SkillLevel); scale.Applied && scale.AtkPct > 0 {
		sk.TextRateApplied = true
		sk.TextRatePct = scale.AtkPct * 100.0
		sk.TotalRate = scale.AtkPct
	}
	return sk
}

// dkSoulCritBonus 灵魂收集追击的暴击伤害加成（小数）：
// 15001313/15001314 为 0.30，其余为 0。
// 原文：I18nData_Xls.lua:21166（313）/:21179（314）
// “触发暴击时，本次攻击暴击伤害增加 30%”；EW :21194 佐证 313。
func dkSoulCritBonus(overviewID int32) float64 {
	switch overviewID {
	case 15001313, 15001314:
		return 0.30
	}
	return 0
}
