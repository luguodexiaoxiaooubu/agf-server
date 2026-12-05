package combat

import (
	"regexp"
	"strconv"
	"strings"

	"server/config"
)

// t103 / 15007902 原文逐级（I18n Skilloverview_lv{1..6}Desc_15007902）：
//
//	每经过 2 回合，有 75/80/85/90/95/100% 概率使自身受到的下次攻击发生 偏斜 。
//
// 「偏斜」本身**已在本仓库实现**（combat/element.go:100-107，t36，按客户端
// HelpData 100102 逐字：偏斜伤害降低 25%、且攻击携带的效果无法附加；
// 判定入口 elementDeflectRoll → elementDeflectRoller，测试可注入）。
// 因此本文件只补原版这条**独立待发通道**：每 2 回合按原文概率生成"待发偏斜"，
// 由**下一次真正受击**消费一次（同一待发不会被多次攻击重复触发），
// 复用的仍是既有偏斜结算（无新增乘区、无新增 wire 字段）。
const t103Passive07902 int32 = 15007902

// t103Awaken07904 缇米 S2 觉醒替换行（AwakeData 471：mainNum={15007902,15007904}）。
const t103Awaken07904 int32 = 15007904

// reT103DeflectPct 「每经过 2 回合，有 N% 概率使自身受到的下次攻击发生偏斜」。
var reT103DeflectPct = regexp.MustCompile(`每经过\s*([0-9]+)\s*回合，有\s*([0-9]+(?:\.[0-9]+)?)\s*%\s*概率使自身受到的下次攻击发生\s*偏斜`)

// 测试可注入待发偏斜的样本。生产使用由当前战局维护的抽样账本。
var t103DeflectRollForTest func() float64

// SetT103DeflectRollForTest 测试注入固定掷骰，返回恢复函数。
func SetT103DeflectRollForTest(fn func() float64) func() {
	old := t103DeflectRollForTest
	t103DeflectRollForTest = fn
	return func() { t103DeflectRollForTest = old }
}

// t103DeflectRule 返回 (周期回合数, 概率%)；未持有/超等级/原文不匹配 ⇒ false。
func t103DeflectRule(f *CombatFighter) (int32, float64, bool) {
	if f == nil {
		return 0, 0, false
	}
	mgr := config.GetConfigManager()
	for _, sk := range f.Skills {
		// B03-G05 t14：觉醒替换行 15007904（AwakeData id=471 agId=10000079 mainNum={15007902,15007904}）
		// 原文同句「每经过 2 回合，有 75% 概率使自身受到的下次攻击发生偏斜」，同一实现覆盖。
		if sk == nil || (sk.OverviewID != t103Passive07902 && sk.OverviewID != t103Awaken07904) {
			continue
		}
		if mgr != nil {
			if ov, ok := mgr.GetSkillOverview(sk.OverviewID); ok && ov != nil && sk.SkillLevel > ov.MaxLevel {
				return 0, 0, false
			}
		}
		// 两个捕获组：1=周期回合数、2=概率%。必须自己取第 2 组 —— t35TextNum 只取第 1 组，
		// 直接用会把周期 2 当成概率（初版就是这个 bug）。
		m, hit := t12Match(sk.OverviewID, sk.SkillLevel, reT103DeflectPct)
		if !hit || len(m) < 3 || m[1] != "2" {
			return 0, 0, false
		}
		pct, err := strconv.ParseFloat(strings.TrimSpace(m[2]), 64)
		if err != nil || pct <= 0 || pct > 100 {
			return 0, 0, false
		}
		return 2, pct, true
	}
	return 0, 0, false
}

// t103RollPendingDeflectLocked 回合边界：每经过 period 回合按原文概率生成待发偏斜。
// 调用方持 e.mu（NextRound 内）。同一回合只掷一次，避免重复回合边界重复触发。
func (e *CombatEngine) t103RollPendingDeflectLocked() {
	if e == nil || e.Round <= 0 {
		return
	}
	for _, m := range []map[int32]*CombatFighter{e.Players, e.Enemies} {
		for _, f := range sortedFighters(m) {
			if f.IsDead {
				continue
			}
			period, pct, ok := t103DeflectRule(f)
			if !ok || period <= 0 {
				continue
			}
			if e.Round%period != 0 {
				continue
			}
			if f.t103DeflectRollRound == e.Round {
				continue
			}
			f.t103DeflectRollRound = e.Round
			var triggered bool
			if t103DeflectRollForTest != nil {
				triggered = t103DeflectRollForTest()*100 < pct
			} else {
				triggered = e.rollChanceLocked(f, pct/100, "t103:round-deflect-pending")
			}
			if triggered {
				f.t103DeflectPending = 1
			}
		}
	}
}

// consumePendingDeflect 消费一次待发偏斜（一次待发只挡一次攻击）。
func (f *CombatFighter) consumePendingDeflect() bool {
	if f == nil || f.t103DeflectPending == 0 {
		return false
	}
	f.t103DeflectPending = 0
	return true
}
