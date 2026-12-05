package game

// ============================================================================
// CmdID 4006 装备强化：经验/等级计算（严格对齐客户端 CalcExpLv）
// ============================================================================

import (
	"log"

	"server/config"
)

// SystemConfig 99900118：附加属性解锁强化等级（data2 = {3,6,10,15}）。
const sysCfgSubAttrUnlockLevels int32 = 99900118

// SystemConfig 99900102：装备提供经验折扣比例（data1 = 50，即 0.5）。
const sysCfgEquipExpDiscount int32 = 99900102

// SubAttrUnlockLevelsOf 返回本次应采用的解锁档位。
//
// 数据来源 SystemconfigData_Xls[99900118].data2，配表是唯一来源：
//   - 缺失/为空由 LoadAllConfigs 的 validateSubAttrUnlockLevels 在加载期 fail-fast；
//   - 运行期若仍取不到（例如未走全局加载器），返回 nil（= 无解锁档），
//     绝不再回退到硬编码数字。
func SubAttrUnlockLevelsOf() []int32 {
	cfg, ok := config.GetConfigManager().GetSystemConfig(sysCfgSubAttrUnlockLevels)
	if !ok || cfg == nil {
		return nil
	}
	return cfg.Data2Ints()
}

// EquipExpDiscountRatio 返回材料装备提供经验的折扣比例（配表 data1/100）。
//
// 客户端 RefreshCostEquip:913 是 expRatio = data1/100 = 0.5。
func EquipExpDiscountRatio() float64 {
	cfg, ok := config.GetConfigManager().GetSystemConfig(sysCfgEquipExpDiscount)
	if !ok || cfg == nil {
		// 配表缺失会让材料装备的存量 exp 贡献被静默归零（审计 N1）。
		// 加载期 validateEquipExpDiscount 已 fail-fast；此处再留一条 error 日志，
		// 覆盖"未走全局加载器"的运行期路径。返回值语义保持不变，不引入兜底数值。
		log.Printf("[EQUIP] SystemconfigData_Xls[%d] missing: 材料装备 exp 折扣按 0 计算", sysCfgEquipExpDiscount)
		return 0
	}
	return float64(cfg.Data1Int()) / 100.0
}

// CalcExpLv 严格对齐客户端 UIEquipIntensifyCtrl.CalcExpLv:882~899。
//
// 客户端算法：
//
//	curExp    = equip.exp
//	needExp   = expTable[star][equip.enhanced]
//	overExp   = provide + curExp - needExp
//	upgradeLv = equip.enhanced
//	if overExp >= 0 then
//	   for i = enhanced+1 .. maxLevel:
//	      if overExp > expTable[star][i] then
//	         overExp = overExp - expTable[star][i]; upgradeLv = i
//	      else
//	         upgradeLv = i; break        -- 注意：break 时等级仍记为 i
//
// 两个边界细节必须逐位对齐，否则玩家看到的预览等级与实际结果不符：
//   - 只有 overExp >= 0 才进循环（overExp == 0 也会进，且首轮即 break，等级 = enhanced+1）；
//   - 循环内用严格大于号 overExp > exp[i] 才扣经验。
//
// 返回值：newLevel = 强化后的等级；remainExp = 溢出余量（存回 equip.exp）。
func CalcExpLv(star, curLevel, curExp, provideExp int32) (newLevel, remainExp int32, ok bool) {
	cfg := config.GetConfigManager()
	cur, has := cfg.GetEquipLevel(star, curLevel)
	if !has {
		return 0, 0, false
	}
	overExp := provideExp + curExp - cur.Exp
	newLevel = curLevel
	if overExp < 0 {
		// 经验不足，未升级：进度仍在当前级累加（不能存负数）。
		return newLevel, curExp + provideExp, true
	}
	levels := cfg.GetEquipLevelStarLevels(star)
	for _, lv := range levels {
		if lv <= curLevel {
			continue
		}
		row, has := cfg.GetEquipLevel(star, lv)
		if !has {
			break
		}
		if overExp > row.Exp {
			overExp -= row.Exp
			newLevel = lv
			continue
		}
		newLevel = lv
		break
	}
	return newLevel, overExp, true
}
