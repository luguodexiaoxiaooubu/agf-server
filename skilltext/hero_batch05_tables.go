package skilltext

// hero-batch05：05 组 5 位战姬配表口径（纯数据，无战斗副作用）。
//
// 原文依据（client_dump/configs_lua）：
//   SP克拉丽丝 S1 15019301 L1..L6 I18nData_Xls_1.lua:1492-1497；S3 15019303 L1..L6 :1518-1523。
//   瓦蕾莉亚 S1 15009901 L1..L7 / S2 15009902 L1..L4（被动，maxLv=4）/ S3 15009903 L1..L7
//     I18nData_Xls.lua:27151-27189；S2 概率 50/55/65/75（L1..L4），HP<=50% 时 +25。
//   艾卡西亚 S1 15009301 L1..L6 / S2 15009302 L1..L6 / S3 15009303 L1..L6
//     I18nData_Xls.lua:26729-26767；S3 防御上升持续 2 回合（压缩 lvNDesc，I18n 只写 1 回合处以配表 Desc2 语义为准见下）。
//     注：S3 I18n L1..L6 写防御上升持续 2 回合、命中降低 1 回合、无敌 1 回合；Desc2=50999002,50999501（防升+无敌）。
//     命中降低无 Desc2 条目，载体取 Buffstate 50000083（itemshow 50999210，bsInfluence=110，debuff）。
//   克拉丽斯 S1 15012001 L1..L6 / S2 15012002 L1..L6 / S3 15012003 L1..L6
//     I18nData_Xls.lua:28386-28424；S2 Desc2=50999001,50999003,50999101,50999004；S3 Desc2=50999506。
//   普莉西亚 S1 15021901 L1..L6 / S2 15021902 L1..L6（被动）/ S3 15021903 L1..L6
//     I18nData_Xls_1.lua:2306-2344；S3 Desc2=50999201,50999204；S2 Desc2=50999701。
// 配表依据：tools/query_config.py SkilloverviewData_Xls.json <id>（isPassive/skillPos/maxLevel/
// targetNum/cpGain/lvNCD/lvNDesc2/lvNPassive）；BuffstateData_Xls.json --where buffItemShow=<id>。
// 等级一律 1-based 精确等级，超界返回 ok=false（fail-closed，不猜不借级）。

func lookupLevel[T any](level int32, table []T) (T, bool) {
	var zero T
	if level < 1 || int(level) > len(table) {
		return zero, false
	}
	return table[level-1], true
}

type h05RatePair struct{ atk, maxHP float64 }
type h05RateTriple struct{ atk, maxHP, def float64 }

var (
	h05SPClariceS1Rates     = []float64{106, 111.3, 111.3, 121.9, 121.9, 143.1}
	h05SPClariceS1DownProbs = []int32{35, 35, 40, 40, 50, 50}
	h05SPClariceS3Rates     = []float64{159, 170.0, 174.9, 174.9, 190.8, 206.7}

	h05ValeriaS1Table = []h05RateTriple{
		{53, 4.2, 50}, {55.7, 4.5, 52.5}, {55.7, 4.5, 52.5},
		{58.3, 4.7, 55}, {58.3, 4.7, 55}, {63.6, 5.1, 60}, {68.9, 5.5, 65},
	}
	h05ValeriaS1DefDownProbs = []int32{35, 35, 40, 40, 50, 50, 50}
	h05ValeriaS2Probs        = []int32{50, 55, 65, 75}
	h05ValeriaS3Table        = []h05RateTriple{
		{74.2, 6.6, 50}, {77.9, 7.0, 52.5}, {77.9, 7.0, 52.5}, {77.9, 7.0, 52.5},
		{85.3, 7.6, 57.5}, {85.3, 7.6, 57.5}, {96.5, 8.6, 65},
	}
	h05ValeriaS3MarkProbs = []int32{75, 75, 85, 85, 85, 100, 100}

	h05AkasiaS1Table = []h05RatePair{
		{100.7, 4.0}, {105.7, 4.2}, {105.7, 4.2}, {115.8, 4.6}, {115.8, 4.6}, {135.9, 5.4},
	}
	h05AkasiaS1StunProbs = []int32{20, 20, 25, 25, 35, 35}
	h05AkasiaS2MaxHPPcts = []float64{10, 10, 15, 15, 20, 20}
	h05AkasiaS2SharePcts = []float64{8, 10, 10, 13, 13, 16}
	h05AkasiaS3Rates     = []float64{84.8, 89, 89, 89, 89, 101.8}

	h05ClariceS1Rates        = []float64{116.6, 122.4, 122.4, 134.1, 134.1, 151.6}
	h05ClariceS1PushPcts     = []float64{8, 8, 11, 11, 15, 15}
	h05ClariceS2PushPcts     = []float64{40, 45, 55, 55, 65, 80}
	h05ClariceS3CounterRates = []float64{137.8, 151.5, 151.5, 151.5, 151.5, 179.1}
	h05ClariceS3PushPcts     = []float64{20, 20, 25, 25, 35, 35}

	h05PrishiaS1Table = []h05RatePair{
		{53, 6.4}, {55.7, 6.7}, {55.7, 6.7}, {61.0, 7.3}, {61.0, 7.3}, {68.9, 8.3},
	}
	h05PrishiaS1AtkDownProbs = []int32{25, 25, 30, 30, 35, 35}
	h05PrishiaS3Table        = []h05RatePair{
		{84.8, 12.7}, {89.0, 13.4}, {89.0, 13.4}, {97.5, 14.6}, {97.5, 14.6}, {110.2, 16.5},
	}
)

// ---------- SP克拉丽丝 ----------

func H05SPClariceS1Rate(level int32) (float64, bool) { return lookupLevel(level, h05SPClariceS1Rates) }
func H05SPClariceS1DowntimeProb(level int32) (int32, bool) {
	return lookupLevel(level, h05SPClariceS1DownProbs)
}
func H05SPClariceS3Rate(level int32) (float64, bool) { return lookupLevel(level, h05SPClariceS3Rates) }

// ---------- 瓦蕾莉亚 ----------

func H05ValeriaS1Rates(level int32) (atk, maxHP, def float64, ok bool) {
	r, ok := lookupLevel(level, h05ValeriaS1Table)
	return r.atk, r.maxHP, r.def, ok
}
func H05ValeriaS1DefDownProb(level int32) (int32, bool) {
	return lookupLevel(level, h05ValeriaS1DefDownProbs)
}
func H05ValeriaS2Prob(level int32) (int32, bool) { return lookupLevel(level, h05ValeriaS2Probs) }
func H05ValeriaS3Rates(level int32) (atk, maxHP, def float64, ok bool) {
	r, ok := lookupLevel(level, h05ValeriaS3Table)
	return r.atk, r.maxHP, r.def, ok
}
func H05ValeriaS3MarkProb(level int32) (int32, bool) {
	return lookupLevel(level, h05ValeriaS3MarkProbs)
}

// ---------- 艾卡西亚 ----------

func H05AkasiaS1Rates(level int32) (atk, maxHP float64, ok bool) {
	r, ok := lookupLevel(level, h05AkasiaS1Table)
	return r.atk, r.maxHP, ok
}
func H05AkasiaS1StunProb(level int32) (int32, bool) { return lookupLevel(level, h05AkasiaS1StunProbs) }
func H05AkasiaS2MaxHPPct(level int32) (float64, bool) {
	return lookupLevel(level, h05AkasiaS2MaxHPPcts)
}
func H05AkasiaS2SharePct(level int32) (float64, bool) {
	return lookupLevel(level, h05AkasiaS2SharePcts)
}
func H05AkasiaS3Rate(level int32) (float64, bool) { return lookupLevel(level, h05AkasiaS3Rates) }
func H05AkasiaS3HitDownProb(level int32) (int32, bool) {
	return lookupLevel(level, h05SPClariceS1DownProbs)
}

// ---------- 克拉丽斯 ----------

func H05ClariceS1Rate(level int32) (float64, bool) { return lookupLevel(level, h05ClariceS1Rates) }
func H05ClariceS1PushPct(level int32) (float64, bool) {
	return lookupLevel(level, h05ClariceS1PushPcts)
}
func H05ClariceS2PushPct(level int32) (float64, bool) {
	return lookupLevel(level, h05ClariceS2PushPcts)
}
func H05ClariceS3CounterRate(level int32) (float64, bool) {
	return lookupLevel(level, h05ClariceS3CounterRates)
}
func H05ClariceS3CounterPushPct(level int32) (float64, bool) {
	return lookupLevel(level, h05ClariceS3PushPcts)
}

// ---------- 普莉西亚 ----------

func H05PrishiaS1Rates(level int32) (atk, maxHP float64, ok bool) {
	r, ok := lookupLevel(level, h05PrishiaS1Table)
	return r.atk, r.maxHP, ok
}
func H05PrishiaS1AtkDownProb(level int32) (int32, bool) {
	return lookupLevel(level, h05PrishiaS1AtkDownProbs)
}

// H05PrishiaS2ShieldAmount 能量档位护罩量（L1..L6 × 档0/1/2）。
func H05PrishiaS2ShieldAmount(level int32, tier int) (int32, bool) {
	if tier < 0 || tier > 2 {
		return 0, false
	}
	bump := [6]int32{0, 200, 400, 600, 800, 1000}
	if level < 1 || level > 6 {
		return 0, false
	}
	return (2000 + bump[level-1]) * (int32(tier) + 1), true
}

func H05PrishiaS2Refund(tier int) (int32, bool) {
	if tier < 0 || tier > 2 {
		return 0, false
	}
	return int32(tier + 2), true
}

func H05PrishiaS3Rates(level int32) (atk, maxHP float64, ok bool) {
	r, ok := lookupLevel(level, h05PrishiaS3Table)
	return r.atk, r.maxHP, ok
}

// H05PrishiaS3TierProb 能量门档位概率（档0:≥20 攻击下降；档1:≥40 攻击下降；档2:≥60 攻击下降+暴伤下降）。
func H05PrishiaS3TierProb(level int32, tier int) (int32, bool) {
	if level < 1 || level > 6 || tier < 0 || tier > 2 {
		return 0, false
	}
	t0 := [6]int32{45, 45, 50, 50, 60, 60}
	t1 := [6]int32{85, 85, 90, 90, 100, 100}
	if tier == 0 {
		return t0[level-1], true
	}
	return t1[level-1], true
}
