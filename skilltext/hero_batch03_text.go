package skilltext

// hero_batch03_text：第三组技能文案侧数值（纯函数，无战斗副作用）。
//
// 菲蒂三技能的速度加成与护盾加成系数来自 I18n 原文（client_dump/configs_lua/
// I18nData_Xls.lua:20742-20773），combat 侧乘区与此同源；文案侧只做数值暴露，
// 供描述/校验复用，不做伤害计算。

// B03FeidiSpeedBonus 每点速度的伤害提高（小数）：S1 0.075% / S2 0.05% / S3 0.1%。
func B03FeidiSpeedBonus(overviewID int32) float64 {
	switch overviewID {
	case 15000801:
		return 0.00075
	case 15000802:
		return 0.0005
	case 15000803:
		return 0.001
	default:
		return 0
	}
}

// B03FeidiShieldBonus 目标有盾时的额外提高：S1 +35%，S2/S3 为 0（S2/S3 对盾的
// 处理是解除/贯穿/强化判定，不是直接加伤）。
func B03FeidiShieldBonus(overviewID int32) float64 {
	if overviewID == 15000801 {
		return 0.35
	}
	return 0
}

// B03FeidiBaseRate 文案基础倍率（小数），等级越界返回 0（fail-closed）。
func B03FeidiBaseRate(overviewID, level int32) float64 {
	switch overviewID {
	case 15000801:
		switch level {
		case 1:
			return 1.007
		case 2:
			return 1.057
		case 3:
			return 1.108
		case 4:
			return 1.158
		case 5:
			return 1.259
		case 6:
			return 1.410
		}
	case 15000802:
		switch level {
		case 1:
			return 0.689
		case 2, 3, 4, 5:
			return 0.758
		case 6:
			return 0.896
		}
	case 15000803:
		switch level {
		case 1:
			return 1.166
		case 2:
			return 1.224
		case 3, 4:
			return 1.283
		case 5:
			return 1.399
		case 6:
			return 1.574
		}
	}
	return 0
}
