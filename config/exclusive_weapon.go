package config

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// 专属武装配置装载（t62）。真源是 Lua Excel（client_dump/lua/Game/Excel/
// ExclusiveweaponlevellinkData_Xls.lua），服务端侧的 JSON 导出（server/data/config/
// Exclusiveweapon*_Xls.json）已逐行核对 skillChange 完整（129 行链完整，
// milestone 行 [before,after] 双元、级内行 {} 空对象），可直接作为索引与真源。
// t41/t61 的逐阶数值（触发概率、伤害倍率、等级链）均以该 Lua Excel 为准。

// ExclusiveWeaponConfig 对应 ExclusiveweaponData_Xls（一行一件专武）。
type ExclusiveWeaponConfig struct {
	ID          int32  `json:"id"`
	AgID        int32  `json:"agId"`
	Name        string `json:"name"`
	LevelUnlock int32  `json:"levelUnlock"`
	LevelLink   int32  `json:"levelLink"`
}

// ExclusiveWeaponLevelRow 对应 ExclusiveweaponlevellinkData_Xls（一行一级）。
//
// skillChange 是多形态字段：milestone 行（lv1/10/20/30）为 [before,after]
// 双元数组，级内行为 {} 空对象；缺失 extra 键时 Extra 为 ""。
// encoding/json 下缺键保持零值，无需自定义反序列化。
type ExclusiveWeaponLevelRow struct {
	ID          int32           `json:"id"`
	Level       int32           `json:"level"`
	NextLevelID int32           `json:"nextLevelID"`
	CostID      int32           `json:"costID"`
	Main1       string          `json:"main1"`
	MainNum1    int32           `json:"mainNum1"`
	Main2       string          `json:"main2"`
	MainNum2    int32           `json:"mainNum2"`
	Extra       string          `json:"extra"`
	ExtraNum    int32           `json:"extraNum"`
	SkillChange json.RawMessage `json:"skillChange"`
}

// ExclusiveWeaponLevelUnlockRow 对应 ExclusiveweaponlevelunlockData_Xls（专武突破段位表）。
type ExclusiveWeaponLevelUnlockRow struct {
	ID           int32  `json:"id"`
	Comment      string `json:"comment"`
	LevelMax     int32  `json:"levelMax"`
	NextLevelMax int32  `json:"nextLevelMax"`
	CostID       int32  `json:"costID"`
}

var (
	exclusiveWeaponLevelUnlocksMu sync.RWMutex
	exclusiveWeaponLevelUnlocks   map[int32]*ExclusiveWeaponLevelUnlockRow
)

// WeaponLevelAfter 解析等级行的技能替换 [before,after]。
// 返回 (after, true)；级内行（{}）或形态异常返回 (0, false)。
func WeaponLevelAfter(row *ExclusiveWeaponLevelRow) (int32, bool) {
	if row == nil || len(row.SkillChange) == 0 {
		return 0, false
	}
	s := strings.TrimSpace(string(row.SkillChange))
	if !strings.HasPrefix(s, "[") {
		return 0, false
	}
	var pair []int32
	if err := json.Unmarshal(row.SkillChange, &pair); err != nil || len(pair) != 2 {
		return 0, false
	}
	if pair[1] <= 0 {
		return 0, false
	}
	return pair[1], true
}

// WeaponTierOfLevel 把等级行的 level 映射到专武等阶（t41 等阶门槛）。
// lv1->0，lv10->1，lv20->2，lv30->3；非 milestone 等级返回 -1。
func WeaponTierOfLevel(level int32) int {
	switch level {
	case 1:
		return 0
	case 10:
		return 1
	case 20:
		return 2
	case 30:
		return 3
	default:
		return -1
	}
}

func (m *ConfigManager) loadExclusiveWeaponsStaged(actualDir string) (map[int32]*ExclusiveWeaponLevelUnlockRow, error) {
	var weapons map[int32]*ExclusiveWeaponConfig
	if err := loadJSONMap(filepath.Join(actualDir, "ExclusiveweaponData_Xls.json"), &weapons); err != nil {
		return nil, err
	}
	var levels map[int32]*ExclusiveWeaponLevelRow
	if err := loadJSONMap(filepath.Join(actualDir, "ExclusiveweaponlevellinkData_Xls.json"), &levels); err != nil {
		return nil, err
	}
	var unlocks map[int32]*ExclusiveWeaponLevelUnlockRow
	if err := loadJSONMap(filepath.Join(actualDir, "ExclusiveweaponlevelunlockData_Xls.json"), &unlocks); err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	m.exclusiveWeapons = weapons
	m.exclusiveWeaponLevels = levels
	m.validateExclusiveWeaponChains()
	return unlocks, nil
}

// validateExclusiveWeaponChains 校验每件专武 lv1..30 等级链完整。
// 缺行只记日志（不 fail-fast：缺失等级的武器在运行时按 fail-closed 跳过装配）。
func (m *ConfigManager) validateExclusiveWeaponChains() {
	for id, w := range m.exclusiveWeapons {
		if w == nil {
			continue
		}
		missing := []int32{}
		for lv := int32(1); lv <= 30; lv++ {
			if _, ok := m.exclusiveWeaponLevels[w.ID*1000+lv]; !ok {
				missing = append(missing, lv)
			}
		}
		if len(missing) > 0 {
			log.Printf("[CONFIG] ExclusiveWeapon id=%d 等级链缺行: %v", id, missing)
		}
	}
}

// GetExclusiveWeapon 取专武配置（id 如 1001）。
func (m *ConfigManager) GetExclusiveWeapon(id int32) (*ExclusiveWeaponConfig, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	cfg, ok := m.exclusiveWeapons[id]
	return cfg, ok
}

// GetExclusiveWeaponByAgID 按战姬 TableID 查找专武配置（覆盖全表全部专武，含 1102..1221 与 4001..4053）。
func (m *ConfigManager) GetExclusiveWeaponByAgID(agID int32) (*ExclusiveWeaponConfig, bool) {
	if m == nil || agID <= 0 {
		return nil, false
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	var matched *ExclusiveWeaponConfig
	for _, w := range m.exclusiveWeapons {
		if w != nil && w.AgID == agID {
			if matched == nil || w.ID < matched.ID {
				matched = w
			}
		}
	}
	if matched == nil {
		return nil, false
	}
	return matched, true
}

// GetExclusiveWeaponLevel 取专武等级行（levelId 如 1001001）。
func (m *ConfigManager) GetExclusiveWeaponLevel(levelID int32) (*ExclusiveWeaponLevelRow, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	row, ok := m.exclusiveWeaponLevels[levelID]
	return row, ok
}

// GetExclusiveWeaponLevelUnlock 取专武突破段位行（如 1001001, 1001002）。
func (m *ConfigManager) GetExclusiveWeaponLevelUnlock(id int32) (*ExclusiveWeaponLevelUnlockRow, bool) {
	exclusiveWeaponLevelUnlocksMu.RLock()
	if exclusiveWeaponLevelUnlocks != nil {
		row, ok := exclusiveWeaponLevelUnlocks[id]
		exclusiveWeaponLevelUnlocksMu.RUnlock()
		return row, ok
	}
	exclusiveWeaponLevelUnlocksMu.RUnlock()

	exclusiveWeaponLevelUnlocksMu.Lock()
	defer exclusiveWeaponLevelUnlocksMu.Unlock()
	if exclusiveWeaponLevelUnlocks == nil {
		var unlocks map[int32]*ExclusiveWeaponLevelUnlockRow
		for _, cfgDir := range configDirCandidates("") {
			path := filepath.Join(cfgDir, "ExclusiveweaponlevelunlockData_Xls.json")
			if err := loadJSONMap(path, &unlocks); err == nil && len(unlocks) > 0 {
				exclusiveWeaponLevelUnlocks = unlocks
				break
			}
		}
	}
	if exclusiveWeaponLevelUnlocks != nil {
		row, ok := exclusiveWeaponLevelUnlocks[id]
		return row, ok
	}
	return nil, false
}

// GetExclusiveWeaponLevelUnlock 全局便捷获取专武突破段位行。
func GetExclusiveWeaponLevelUnlock(id int32) (*ExclusiveWeaponLevelUnlockRow, bool) {
	return GetConfigManager().GetExclusiveWeaponLevelUnlock(id)
}
