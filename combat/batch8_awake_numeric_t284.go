package combat

import (
	"math"
	"strings"

	"server/config"
	"server/skilltext"
)

// t284：两个互不相关的觉醒数值恢复（依据 t282 证据 + t283 分项裁决）。
//
//	P2（15003704「苍雷希尔雷安」S2 觉醒）：原文八级概率 75/75/75/85/85/100/100/100，
//	    当前被通用解析回落成 100（根因：同句两个 % 而状态数 n=1，见 t282 §1.2）。
//	    ⇒ 只在 batch8AwakeApplyStateGates 的**入口末尾**按权威表写 50999209/21000031 条目的 Probability，
//	      并先用原文「状态子句」校验，条款解析不到/不唯一/与表不符一律保旧（fail-open）。
//	    行动条 30%、Duration、IsDebuff、抵抗链一律不碰（t278 已定的宿主/时长语义保持）。
//
//	D1（15000404「傀儡之王妮欧」S3 觉醒）：每级两套 sum 的 branch 段表逐位相同，
//	    引擎把两套 SkillsSeg 首尾拼成 44 段（segSum=2.0）⇒ 伤害 2×。
//	    ⇒ 施放时只把本次施放的**局部 rates** 换成首 sum 所指 branch 的 22 段（Σ=1.0）；
//	      sk 指针、目标池、res 的两个 id、TotalRate、CP/CD、config.ResolveSkill 的叠加逻辑全不动。
//
// 两个机制各有独立名单：清空本文件任一名单只回滚该机制，另一机制不受影响（见 TestT284* 与
// batch8_awake_state_t278_test.go 的独立性断言）。

// t284SpeedDownProb 是 P2 的权威八级表（原文，逐级）。
var t284SpeedDownProb = map[int32]int32{
	1: 75, 2: 75, 3: 75,
	4: 85, 5: 85,
	6: 100, 7: 100, 8: 100,
}

const (
	t284SpeedSkill    int32 = 15003704 // 苍雷希尔雷安 S2 觉醒（base 15003702）
	t284SpeedItemshow int32 = 50999209 // 速度下降
	t284SpeedState    int32 = 21000031 // 速度下降（state 固定，不切换）
	t284SpeedName           = "速度下降"
)

// batch8AwakeNumericApplySpeedDownProb 按 t284 P2 表恢复 15003704 的速度下降概率。
//
// 只写 Probability 一个字段；下列任一条件不满足即原样返回（保旧值，绝不半途改一半）：
//   - overviewID 不是 15003704，或 level 不在 1..8（超等级不猜）；
//   - spec 列表里没有 ItemShowID=50999209 且 StateID=21000031 的条目；
//   - 没有精确等级原文，或原文里「速度下降」状态子句解析不唯一/失败；
//   - 子句概率与权威表不一致（配表/文案被改过 ⇒ 不静默采信任一侧）。
func batch8AwakeNumericApplySpeedDownProb(overviewID, level int32, specs []ActiveBuffSpec) []ActiveBuffSpec {
	if overviewID != t284SpeedSkill || len(specs) == 0 {
		return specs
	}
	want, legal := t284SpeedDownProb[level]
	if !legal {
		// 超等级/0 级：配表可能仍有别级装配，不拿别级值套用。
		batch8ProbWarnOnce("t284-p2-level", overviewID, level, "15003704 非合法等级，保旧概率")
		return specs
	}
	idx := -1
	for i := range specs {
		if specs[i].ItemShowID != t284SpeedItemshow {
			continue
		}
		if specs[i].StateID != t284SpeedState {
			// 同 itemshow 但 state 被换：本项只认这一对，其它一律不碰。
			batch8ProbWarnOnce("t284-p2-state", overviewID, level, "50999209 的 state 不是 21000031，保旧概率")
			continue
		}
		if idx >= 0 {
			batch8ProbWarnOnce("t284-p2-dup", overviewID, level, "50999209/21000031 条目重复，保旧概率")
			return specs
		}
		idx = i
	}
	if idx < 0 {
		return specs
	}
	text, ok := skilltext.DescFor(overviewID, level)
	if !ok || strings.TrimSpace(text) == "" {
		batch8ProbWarnOnce("t284-p2-text", overviewID, level, "无精确等级原文，保旧概率")
		return specs
	}
	clause := awkStateBindFromText(text, t284SpeedName)
	if !clause.ProbOK || clause.Prob != want {
		batch8ProbWarnOnce("t284-p2-clause", overviewID, level, "状态子句概率与权威表不符，保旧概率")
		return specs
	}
	specs[idx].Probability = want
	return specs
}

// t284KeepFirstMaxLevel 是 D1 的合法级上限（配表 MaxLevel=6；合同只批 L1..L6）。
var t284KeepFirstSkills = map[int32]int32{
	15000404: 6, // 傀儡之王妮欧 S3 觉醒（base 15000403）
	// b01：15008303 莉迪亚 S3 两段 sum（11008350 单体 / 11008330 全体）指向同一
	// branch 13008330，五段表被首尾累加成 10 段、segSum=2.0 ⇒ 每目标打出 2 倍
	// （实测 133.6% 打出 5333/2000；I18n 六级皆为单值 133.6%+全体）。复用本函数
	// 三条结构断言（段数减半/前半一致/Σ≈1.0），只取首 sum 单套段表；目标域由
	// engine_skill.go 的 15008303 全体钩子定。
	15008303: 6, // 锋拳莉迪亚 S3（base；maxLevel=6，L1..L6 皆为 [单体, 全体] 对）
	// t33：15008304 觉醒 S3（科技3经 AwakeData 495 行可达，maxLevel=6；[11008360
	// 单体, 11008340 全体] 同指 branch 13008340 五段表 Σ=1.0，与基座同构）。复用同三条
	// 结构断言；不成立即 fail-open，等级门仍为 L1..L6。
	15008304: 6, // 锋拳莉迪亚 S3 觉醒（maxLevel=6，L1..L6 皆为 [单体, 全体] 对）
}

// batch8AwakeNumericRatesForCast 为本次施放给出「首 sum 所指 branch 的单套段表」。
//
// ok=false 表示本次不接管（不在名单、等级非法、配表取不到、或结构断言不成立）⇒ 调用方
// 保持旧的叠加段表（44 段），失败方向 fail-open，绝不半途只改一部分。
//
// 结构断言（不是选套依据，只防配表漂移）：段数恰为 sk.Rates 的一半、逐位等于 sk.Rates 的前半段、
// Σ 段值 ≈ 1.0。三条任一不成立即不接管。
func batch8AwakeNumericRatesForCast(sk *CombatSkill) ([]float64, bool) {
	if sk == nil {
		return nil, false
	}
	maxLevel, listed := t284KeepFirstSkills[sk.OverviewID]
	if !listed {
		return nil, false
	}
	if sk.SkillLevel < 1 || sk.SkillLevel > maxLevel {
		batch8ProbWarnOnce("t284-d1-level", sk.OverviewID, sk.SkillLevel, "非合法等级，保持旧段表")
		return nil, false
	}
	mgr := config.GetConfigManager()
	if mgr == nil {
		return nil, false
	}
	ov, ok := mgr.GetSkillOverview(sk.OverviewID)
	if !ok || ov == nil {
		batch8ProbWarnOnce("t284-d1-ov", sk.OverviewID, sk.SkillLevel, "取不到 overview，保持旧段表")
		return nil, false
	}
	sums := ov.Level(sk.SkillLevel)
	if len(sums) < 2 {
		// 只有一套 sum ⇒ 不存在叠加，走旧路径（零行为变化）。
		return nil, false
	}
	sum, ok := mgr.GetSkillSum(sums[0])
	if !ok || sum == nil {
		batch8ProbWarnOnce("t284-d1-sum", sk.OverviewID, sk.SkillLevel, "首 sum 取不到 Skillsum 行，保持旧段表")
		return nil, false
	}
	br, ok := mgr.GetSkillBranch(sum.FloorBranch)
	if !ok || br == nil || len(br.SkillsSeg) == 0 {
		batch8ProbWarnOnce("t284-d1-branch", sk.OverviewID, sk.SkillLevel, "首 sum 的 branch 无 SkillsSeg，保持旧段表")
		return nil, false
	}
	segs := br.SkillsSeg
	if len(segs)*2 != len(sk.Rates) {
		batch8ProbWarnOnce("t284-d1-len", sk.OverviewID, sk.SkillLevel, "首 sum 段数不是叠加段表的一半，保持旧段表")
		return nil, false
	}
	for i, v := range segs {
		if sk.Rates[i] != v {
			batch8ProbWarnOnce("t284-d1-shape", sk.OverviewID, sk.SkillLevel, "首 sum 段表与叠加段表前半不一致，保持旧段表")
			return nil, false
		}
	}
	sumSeg := 0.0
	for _, v := range segs {
		sumSeg += v
	}
	if math.Abs(sumSeg-1.0) > 0.01 {
		batch8ProbWarnOnce("t284-d1-sumseg", sk.OverviewID, sk.SkillLevel, "首 sum 段值和不是 1.0，保持旧段表")
		return nil, false
	}
	out := make([]float64, len(segs))
	copy(out, segs)
	return out, true
}
