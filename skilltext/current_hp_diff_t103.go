package skilltext

import (
	"regexp"
	"strconv"
	"strings"
)

// t103 / C3（15011303 / 15011311 / 15011312 / 15011313）：「A% 攻击力 + B% 目标当前生命值**高于自身部分**」，
// 并带「最多获得 N 当前生命差值的加成」的**差值封顶**。
//
// 原文逐字（C_BATCH_ORIGINAL_TEXT.csv，L1 例）：
//
//	对单体敌方目标造成 153.7% 攻击力 + 53% 目标当前生命值高于自身部分的伤害，最多获得 12000 当前生命差值的加成。
//
// 这是**第三套基址**，与另两套互不混用：
//   - targetHP 通道（B1）= 目标最大/已损失/当前生命值；
//   - selfMaxHP 通道（15005501/5502）= 自身最大生命值；
//   - **本通道 = max(0, 目标当前生命 − 自身当前生命)**，并对该**差值**封顶 N。
//
// 纪律：一段内三个要素齐全才给系数（A% 攻击力 / B% 目标当前生命值高于自身部分 / 最多获得 N 差值加成），
// 缺一即 fail-open —— 不拿别的技能数值顶替、不把封顶丢掉。
var chdRe = regexp.MustCompile(`造成\s*([0-9]+(?:\.[0-9]+)?)\s*%\s*攻击力\s*\+\s*([0-9]+(?:\.[0-9]+)?)\s*%\s*目标当前生命值高于自身部分的伤害，最多获得\s*([0-9]+)\s*当前生命差值的加成`)

// CurrentHPDiffFor 返回 (攻击力系数, 差值系数, 差值封顶)，均为**原文原值**（百分比已除 100）。
func CurrentHPDiffFor(ovID, level int32) (float64, float64, float64, bool) {
	if ovID <= 0 || level <= 0 {
		return 0, 0, 0, false
	}
	raw, ok := DescFor(ovID, level)
	if !ok || strings.TrimSpace(raw) == "" {
		return 0, 0, 0, false
	}
	text := StripMarkup(raw)
	m := chdRe.FindStringSubmatch(text)
	if len(m) < 4 {
		return 0, 0, 0, false
	}
	atk, err1 := strconv.ParseFloat(m[1], 64)
	diff, err2 := strconv.ParseFloat(m[2], 64)
	capv, err3 := strconv.ParseFloat(m[3], 64)
	if err1 != nil || err2 != nil || err3 != nil || atk <= 0 || diff <= 0 || capv <= 0 {
		return 0, 0, 0, false
	}
	return atk / 100.0, diff / 100.0, capv, true
}
