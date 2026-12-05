package combat

// t74：F6 组5 的**第二条独立子句**「每当场上有目标倒下，击退全体敌人行动条 N%」。
//
// 【与 t47 组5 的关系】t47 只登记了同 cell 的第一条子句「击杀目标时提高暴击伤害，
// 最多叠加 4 次」，并因每层增量在 overview/Skillsum/Skillbranch/Skillshow/
// Combateffect/Buffstate/Buffeffect/Buffsever 全部缺失而记真缺值。
// 本条子句有自己的 N%（15007002/11/12/13/14 的 lv2=22%、lv3=25%、lv4=30%），
// 与暴伤叠层互不替代：本文件不做任何暴伤计算，t47 的缺值也不因此条而改变。
//
// 【触发面】原文写「每当场上有目标倒下」，不含阵营限定，也不是「击杀」——
// 因此消费点是 t12 死亡总线 onUnitDiedLocked（trigger_death_t12.go:249），
// 由 finishDeathLocked（kill_count_t12.go:78）在「确实是存活→死亡跳变」后调用一次。
// 该总线是全部真实死亡来源的唯一漏斗：
//   engine_skill.go:899     主击
//   exclusive_weapon.go:304 额外行动/专属武器
//   buff_tick.go:111 / 245  DOT 逐跳
//   buff_query.go:1012      5053 分担/反伤类结算
// 所以本条对「任意 side 的任意来源倒下」一视同仁，且不需要新增扫描轮询。
// 救回（不屈 5004 / 急救 5002）不派发总线，故不会多发；同一单位二次死亡是第二次
// 真实死亡，会再触发一次（与原文「每当场上有目标倒下」一致）。
//
// 【数值纪律】N 逐 (overviewID, 合法等级) 从原文该句自己的捕获组解析，
// 无文本或解析失败一律不触发，不做近填、不借用相邻子句的数字。

import (
	"regexp"
	"strconv"
	"strings"

	"server/config"
)

// t74AnyDownClauseSkills 是持有该子句的 5 个技能（t68 F6_CLAUSE_LEDGER 组5 第二子句）。
var t74AnyDownClauseSkills = map[int32]bool{
	15007002: true, 15007011: true, 15007012: true, 15007013: true, 15007014: true,
}

var (
	t74ColorTagRe = regexp.MustCompile("<[^>]*>")
	t74AnyDownRe  = regexp.MustCompile("每当场上有目标倒下[^。；\n]{0,16}?击退全体(?:敌人|敌方目标)行动条\\s*(\\d+(?:\\.\\d+)?)%")
)

// t74AnyDownPercent 解析该技能该等级「击退全体敌人行动条 N%」的 N（百分数）。
// 返回 ok=false 表示该等级没有这条子句（例如 lv1 的 lv1Desc 键缺失），不得近填。
func t74AnyDownPercent(overviewID, level int32) (float64, bool) {
	mgr := config.GetConfigManager()
	if mgr == nil {
		return 0, false
	}
	ov, ok := mgr.GetSkillOverview(overviewID)
	if !ok || ov == nil {
		return 0, false
	}
	// 【纪律】优先真机 I18n 精确等级键（ActiveDescForExactParse），仅当 I18n 缺失时回退
	// ActiveDescs[level]；禁止近填（15007002 等 5 个技能在重做后的 I18n 中已无倒下击退）。
	raw := strings.TrimSpace(ov.ActiveDescForExactParse(level))
	if raw == "" {
		return 0, false
	}
	plain := t74ColorTagRe.ReplaceAllString(raw, "")
	m := t74AnyDownRe.FindStringSubmatch(plain)
	if m == nil {
		return 0, false
	}
	if v, err := strconv.ParseFloat(strings.TrimSpace(m[1]), 64); err == nil && v > 0 {
		return v, true
	}
	return 0, false
}

// t74OnAnyUnitDownLocked 在死亡总线上按「子句身份 (holder, overviewID, level)」结算：
// 每个持有者每个技能只算一次（同一次死亡不会因为遍历而重复击退），
// 不同技能/不同子句各自独立触发，不按 actor-target 做全局去重（那会互相抑制）。
func (e *CombatEngine) t74OnAnyUnitDownLocked(dying *CombatFighter) {
	if e == nil || dying == nil || !dying.IsDead {
		return
	}
	// 先取全部在场单位快照（player side 是 per-uid 的 SidePlayerFor，不能写死常量）。
	all := make([]*CombatFighter, 0, 16)
	e.eachFighterLocked(func(f *CombatFighter) {
		if f != nil {
			all = append(all, f)
		}
	})
	for _, holder := range all {
		for ovID := range t74AnyDownClauseSkills {
			sk := t12SkillByOverview(holder, ovID)
			if sk == nil {
				continue
			}
			pct, ok := t74AnyDownPercent(ovID, sk.SkillLevel)
			if !ok {
				continue // 该等级无此子句（或文本缺失）：不触发，不近填
			}
			amount := float32(pct) / 100.0
			for _, target := range all {
				if target.Side == holder.Side || target.IsDead {
					continue
				}
				// addProceedingLocked 自己会入队 proceedingEffectID 的 wire
				// （engine_timeline.go:243），这里不得再入队一次，否则客户端收到两条。
				e.addProceedingLocked(target, -amount)
			}
		}
	}
}
