package combat

import (
	"log"
	"regexp"
	"strconv"
	"strings"
)

// t182 G6：召唤类原句第 2 句「并增加傀儡行动条100%」。
//
// 一手事实（逐条核过，不靠转述）：
//   - SkilloverviewData_Xls_1 15901403「召唤3名天刃傀儡，并增加傀儡行动条100%。」
//     note=编织者atk3 2-10，isCharge=1，skillPos=3，targetNum=2，maxLevel=1；
//     15901404「对敌方全体造成速度下降2回合，召唤3名天刃傀儡，并增加傀儡行动条100%。」同句式。
//   - 其 level1 → SkillsumData 11901403：skillType=6、stParam 三条
//     {SummonID:21625098, PosIndex:2/3/4, Replace:0}、floorBranch=13901403。
//   - 21625098 命中 EnemyData_Xls_3：note=「25天刃傀儡」level=25 baseHP=3858
//     ShowEnemy=20100098 ⇒ 模板真实存在，**spawn 由既有 special_skills.summonLocked 完成**
//     （建单位、写 e.Enemies、noteSpawnedLocked 进 6018 alivelist）。
//   - 新单位初始行动条 = pos*0.1（buildSummonFighter），故「增加100%」= +1.0 后被 clamp 到 1.0。
//
// 本文件只负责第 2 句：召唤**成功后**对本次新建单位推进行动条。它必须挂在特殊技分支内
// （summonLocked 尾部），因为 runSpecialSkillLocked 返回 true 后不再走普通伤害路径。

// reT182G6SummonGauge 匹配「增加傀儡行动条100%」/「增加召唤物行动条N%」。
var reT182G6SummonGauge = regexp.MustCompile(`增加\s*(?:傀儡|召唤物)?\s*行动条\s*([0-9]+)\s*%`)

// t182G6SummonGaugePct 解析原文推进百分比（1.0 = 100%）；无该句返回 false（fail-closed）。
func t182G6SummonGaugePct(overviewID, level int32) (float32, bool) {
	m, ok := t12Match(overviewID, level, reT182G6SummonGauge)
	if !ok {
		return 0, false
	}
	// 注意：parseT12Int 有「>99 视为非法」的旧守卫（用于等级/回合数），
	// 行动条百分比可以到 100，故这里用 strconv 解析，不用它。
	n, err := strconv.Atoi(strings.TrimSpace(m[1]))
	if err != nil || n <= 0 || n > 1000 {
		return 0, false
	}
	return float32(n) / 100, true
}

// t182G6SummonGaugeLocked 对 created（本次召唤**真正建成**的单位）按原文推进行动条。
// 只处理 created：配表缺行/落位被占/Rewplace=0 跳过的单位一律不在列表里，绝不误推该格老单位。
func (e *CombatEngine) t182G6SummonGaugeLocked(sk *CombatSkill, created []*CombatFighter) int {
	if e == nil || sk == nil || len(created) == 0 {
		return 0
	}
	amt, ok := t182G6SummonGaugePct(sk.OverviewID, sk.SkillLevel)
	if !ok {
		return 0
	}
	n := 0
	for _, u := range created {
		if u == nil || u.IsDead {
			continue
		}
		before := u.Proceeding
		e.addProceedingLocked(u, amt)
		if u.Proceeding != before {
			n++
		}
	}
	log.Printf("[COMBAT] t182 G6 召唤推进 battleId=%d skillOv=%d 单位数=%d/%d pct=%.2f pos=%d",
		e.BattleID, sk.OverviewID, n, len(created), amt, sk.SkillPos)
	return n
}
