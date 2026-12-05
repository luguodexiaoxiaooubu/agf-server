package combat

// t16 draft：伤害倍率的「原文/配表依据」判定。
//
// 为什么单独抽出来：15980203「冥海怒涛」这类载荷的伤害倍率**原文没有百分比**（I18n 只写「造成伤害」），
// 配表链路上也没有倍率列（Skillsum 11980203 只有 skillType/boxType/targetAmount/floorBranch；
// Skillbranch 13980203 只有 Skills=[12200240] 与 SkillsSeg=20×0.05 的**跳字切分**）。
// 此时 Go 侧能拿到的数字只有槽位基准 SlotBaseRateForPos(pos)（config/skill.go:459-461，
// 注释自己写明是「任务提案默认值」1.0/1.5/2.2）再乘 UpgradeFactor —— 这是引擎通用兜底，
// **不是**该技能的原文/配表数值。
//
// 口径（captain 明示）：「若 Go slot 缺省，只会 guard 数字而留状态，status 不要把 payload 非空
// 叫倍率已恢复」。因此本文件的 Authored 只认两种真接管：TextRateApplied / EnemyPrimaryApplied；
// 其余一律 Authored=false，调用方必须把倍率记为「未证」，只 guard 数值子句，状态载荷照常施加。

// t16RateProvenance 一个技能伤害倍率的来源判定结果。
type t16RateProvenance struct {
	Rate     float64 // 引擎实际会用的倍率（未证时即槽位基准×升级系数）
	Authored bool    // true = 有原文/配表列依据（TextRateApplied / EnemyPrimaryApplied）
	Detail   string  // 人读依据，写日志与报告用
}

// t16RateProvenanceForSkill 判定某技能的伤害倍率是否有原文/配表依据。
func t16RateProvenanceForSkill(sk *CombatSkill) t16RateProvenance {
	if sk == nil {
		return t16RateProvenance{Rate: 1.0, Authored: false, Detail: "skill=nil（无可判载体）"}
	}
	if sk.TextRateApplied && sk.TotalRate > 0 {
		return t16RateProvenance{Rate: sk.TotalRate, Authored: true,
			Detail: "原文倍率接管 TextRateApplied（TotalRate 已整体替换）"}
	}
	if sk.EnemyPrimaryApplied && sk.TotalRate > 0 {
		return t16RateProvenance{Rate: sk.TotalRate, Authored: true,
			Detail: "敌方原文主伤害 EnemyPrimaryApplied（TotalRate 已整体替换）"}
	}
	rate := 1.0
	if sk.SlotBaseRate > 0 {
		rate *= sk.SlotBaseRate
	}
	if sk.UpgradeFactor > 0 {
		rate *= sk.UpgradeFactor
	}
	return t16RateProvenance{Rate: rate, Authored: false,
		Detail: "仅槽位基准 SlotBaseRateForPos×UpgradeFactor（config/skill.go:459-461 任务提案默认值，非原文/配表列）"}
}

// t16G8LastRate 记录最近一次 g8 追放时载荷倍率的来源判定（只供诊断/用例读取）。
var t16G8LastRate t16RateProvenance

// T16G8LastRateProvenanceForTest 只供用例读取最近一次 g8 载荷倍率来源。
func T16G8LastRateProvenanceForTest() (rate float64, authored bool, detail string) {
	return t16G8LastRate.Rate, t16G8LastRate.Authored, t16G8LastRate.Detail
}
