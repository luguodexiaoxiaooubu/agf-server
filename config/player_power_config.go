package config

// 指挥官体力（1009 能源）自然恢复配置读取：
//   - 恢复间隔：SystemconfigData_Xls["99900095"].data1（默认 300 秒/点，Utility.lua:231）
//   - 自然恢复上限：PlayerlevelData_Xls[level].limit（Lv1=90，CoinDataManager.lua:154）

const (
	// DefaultRecoverStrengthIntervalSec 是体力自然恢复的默认间隔（秒/点）。
	DefaultRecoverStrengthIntervalSec int32 = 300
	// DefaultPlayerPowerLimit 是缺表时的默认体力自然恢复上限。
	DefaultPlayerPowerLimit int32 = 90

	systemConfigRecoverStrengthID int32 = 99900095
)

// RecoverStrengthIntervalSec 返回每恢复 1 点体力所需的秒数（SystemconfigData 99900095.data1，兜底 300）。
func (m *ConfigManager) RecoverStrengthIntervalSec() int32 {
	if m == nil {
		return DefaultRecoverStrengthIntervalSec
	}
	sc, ok := m.GetSystemConfig(systemConfigRecoverStrengthID)
	if !ok || sc == nil {
		return DefaultRecoverStrengthIntervalSec
	}
	if v := sc.Data1Int(); v > 0 {
		return v
	}
	return DefaultRecoverStrengthIntervalSec
}

// PlayerPowerLimit 返回指定指挥官等级对应的体力自然恢复上限（PlayerlevelData_Xls.limit）。
// 越界等级取表末行 limit，缺表或无效值兜底 90。
func (m *ConfigManager) PlayerPowerLimit(level int32) int32 {
	if m == nil || !m.HasPlayerLevelTable() {
		return DefaultPlayerPowerLimit
	}
	if level <= 0 {
		level = 1
	}
	if highest := m.PlayerHighestTableLevel(); highest > 0 && level > highest {
		level = highest
	}
	if row, ok := m.PlayerLevelRow(level); ok && row.Limit > 0 {
		return row.Limit
	}
	return DefaultPlayerPowerLimit
}
