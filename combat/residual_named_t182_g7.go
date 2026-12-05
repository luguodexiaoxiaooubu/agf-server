package combat

import (
	"log"
	"regexp"
	"strings"

	"server/config"
)

// t182 G7：两条已明清的被动子句（captain 直接指派，不再进 unknown 清单）。
//
// 15007684「异化」（高难航点银河被动，isPassive=1，skillPos=4，maxLevel=1）原文：
//   自身行动开始前，若对方全体目标中，有目标处于〈免疫〉状态，则清除敌方全体 1 个增益状态。
// 15200297「深潜者之怒」（被动1清弱化，isPassive=1，skillPos=0，maxLevel=1）原文：
//   受到攻击时为自身消除一个减益状态，技能冷却时间 1 回合。
//   ⇒ 前半「为自身消除一个减益状态」本文件实施；后半「技能冷却时间 1 回合」**仍标 unknown**：
//     原文只给 CD 数值，没有动词说明是「减少某技能 CD」还是「本被动自身 CD」，谁/哪个技能被减不明，
//     不猜、不写死。（captain 口径：只标那半 unknown。）

// reT182G7StartDispelBuff 15007684 的启动清增益子句。
var reT182G7StartDispelBuff = regexp.MustCompile(`自身行动开始前[^。]*?有目标处于\s*[〈「]?\s*免疫\s*[〉」]?\s*状态[^。]*?清除敌方全体\s*([0-9一二两三四五六七八九十]+)\s*个增益状态`)

// reT182G7HitCleanse 15200297 的受击自清减益子句（前半）。
var reT182G7HitCleanse = regexp.MustCompile(`受到攻击时为自身消除\s*([0-9一二两三四五六七八九十]+)\s*个减益状态`)

// t182G7Count 中文数词/阿拉伯数字 → 数量（沿用 G5 的口径）。
func t182G7Count(s string) int {
	s = strings.TrimSpace(s)
	switch s {
	case "一":
		return 1
	case "二", "两":
		return 2
	case "三":
		return 3
	case "四":
		return 4
	case "五":
		return 5
	}
	if n := parseT12Int(s, 0); n > 0 {
		return int(n)
	}
	return 0
}

// t182HasInfluenceLocked 持有者身上是否有指定影响族的状态（如 5003 = 免疫）。
func t182HasInfluenceLocked(f *CombatFighter, influence int32) bool {
	if f == nil || len(f.Buffs) == 0 {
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
		if st, ok := mgr.GetBuffState(b.StateID); ok && st != nil && st.Influence == influence {
			return true
		}
	}
	return false
}

// t182FoesForLocked 返回 holder 的对方阵营表（与 teamForSideLocked 同口径）。
func (e *CombatEngine) t182FoesForLocked(holder *CombatFighter) map[int32]*CombatFighter {
	return e.foesTableLocked(holder)
}

// t182StartDispelIfEnemyImmuneLocked 15007684：自身行动开始前，若对方有〈免疫〉，清除敌方全体 N 个增益。
// 返回实际被清除的增益个数（0 = 条件未成立或无可清除）。
func (e *CombatEngine) t182StartDispelIfEnemyImmuneLocked(actor *CombatFighter) int {
	if e == nil || actor == nil || actor.IsDead || e.passivesDisabled {
		return 0
	}
	count := 0
	for _, slot := range t114SortedSlots(actor) {
		sk := actor.Skills[slot]
		if sk == nil || !sk.IsPassive || sk.SkillLevel <= 0 || sk.OverviewID <= 0 {
			continue
		}
		m, ok := t12Match(sk.OverviewID, sk.SkillLevel, reT182G7StartDispelBuff)
		if !ok {
			continue
		}
		n := t182G7Count(m[1])
		if n <= 0 {
			log.Printf("[T182G7] %d 清除数量解析失败 m=%v ⇒ 不执行", sk.OverviewID, m)
			continue
		}
		foes := e.t182FoesForLocked(actor)
		immunity := false
		for _, f := range foes {
			if f != nil && !f.IsDead && t182HasInfluenceLocked(f, BuffInfluenceImmunity) {
				immunity = true
				break
			}
		}
		if !immunity {
			continue
		}
		for pos := int32(1); pos <= 6; pos++ {
			f := foes[pos]
			if f == nil || f.IsDead {
				continue
			}
			count += len(e.ExecuteDispelLocked(f, 1, n))
		}
		log.Printf("[T182G7] %d 自身行动开始前发现对方〈免疫〉⇒ 清除敌方全体 %d 个增益，实清 %d", sk.OverviewID, n, count)
	}
	return count
}

// t182HitSelfCleanseLocked 15200297 前半：受到攻击时为自身消除 N 个减益状态。
// 由 t296OnAttackedLocked（L-ATTACKED 真实入口）在 victim 槽位循环内调用。
func (e *CombatEngine) t182HitSelfCleanseLocked(victim *CombatFighter, n int) int {
	if e == nil || victim == nil || victim.IsDead || n <= 0 {
		return 0
	}
	// 防重：t296OnAttackedLocked 在每一段命中上都调一次；原文只写「受到攻击时」，
	// 未给回合级上限 ⇒ 按「同一次攻击事件只净化一次」去重（换动作重新生效）。
	key := itoa32(e.currentActionIdentityLocked()) + "|" + string(victim.Side) + "|" + itoa32(victim.Position)
	if e.t182CleanseSeen == nil {
		e.t182CleanseSeen = map[string]struct{}{}
	}
	if _, dup := e.t182CleanseSeen[key]; dup {
		return 0
	}
	e.t182CleanseSeen[key] = struct{}{}
	removed := e.ExecuteDispelLocked(victim, 2, n)
	if len(removed) > 0 {
		log.Printf("[T182G7] 受击自清减益 side=%v pos=%d 清除=%d want=%d", victim.Side, victim.Position, len(removed), n)
	}
	return len(removed)
}
