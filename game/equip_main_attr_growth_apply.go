package game

// ============================================================================
// 主词条成长的【接入层】（t6）：把 MainAttrGrowth* 纯函数落到 EquipInst.MainAttrs。
// 纯函数本体在 equip_main_attr_growth.go；本文件只做「该不该写 / 写什么」的判定，
// 便于 handler 一行接入并被单测覆盖。
// ============================================================================

// ApplyMainAttrGrowth 把主词条按 (star, propEnum, newLevel) 成长到目标等级。
//
// 接入约定（server/handler/equip.go HandleEquipIntensify，CommitIntensify 之前）：
//   - 幂等且闭式：直接按【最终等级】取表/公式，一次跨多级无需逐档累加；
//   - newLevel <= 0：不写（未强化 / 异常等级保持初始表值，不回退成 0）；
//   - 主属性指针为空、或 propEnum 不在 11 类主词条、或算出非正值：一律不写，
//     绝不臆造缺省词条、绝不把已有值清零；
//   - Intensify 档位来自 SystemconfigData_Xls[99900118].data2（SubAttrUnlockLevelsOf），
//     与客户端图标档位同源，值域恒 ⊆ [1,5]（ResConst.lua:17253-17297 实测资源域）；
//   - 只改 MainAttrs.Value / MainAttrs.Intensify；等级、经验、副词条、UpdateTime
//     由 handler 其余部分负责，本函数不碰。
//
// 返回 1 表示已写入，0 表示未改动。
func ApplyMainAttrGrowth(inst *EquipInst, star, newLevel int32) int {
	if inst == nil || inst.MainAttrs == nil {
		return 0
	}
	if newLevel <= 0 {
		return 0
	}
	attr := inst.MainAttrs
	value, ok := MainAttrGrowthValue(star, attr.PropEnum, newLevel)
	if !ok || value <= 0 {
		return 0
	}
	attr.Value = value
	attr.Intensify = MainAttrIntensifyTier(newLevel, SubAttrUnlockLevelsOf())
	return 1
}
