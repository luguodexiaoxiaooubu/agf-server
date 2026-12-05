package config

import (
	"log"
	"path/filepath"
	"sync"
)

const (
	// sysCfgEquipMaxIntensifyLevel：装备最大强化等级（99900053.data1 = 15）。
	sysCfgEquipMaxIntensifyLevel int32 = 99900053
	// sysCfgEquipResearchSwitch：科研舰装备研究功能开关（99900279.data1 == 1 为开启）。
	sysCfgEquipResearchSwitch int32 = 99900279
)

// EquipFusionConfig 对应 EquipfusionData_Xls：装备合成（副词条替换与经验转移）消耗表。
type EquipFusionConfig struct {
	ID          int32   `json:"id"`
	Star        int32   `json:"star"`
	Type        int32   `json:"type"`
	MainCostID  int32   `json:"mainCostID"`
	ExtraCostID int32   `json:"extraCostID"`
	ExpCostID   int32   `json:"expCostID"`
	ChangeStar  []int32 `json:"changeStar"`
}

// AllowsSlaveQuality 校验材料装备副词条品质是否在 changeStar 允许集合内。
func (c *EquipFusionConfig) AllowsSlaveQuality(q int32) bool {
	if c == nil || len(c.ChangeStar) == 0 {
		return false
	}
	for _, s := range c.ChangeStar {
		if s == q {
			return true
		}
	}
	return false
}

type equipFusionKey struct {
	star      int32
	equipType int32
}

var (
	equipFusionOnce sync.Once
	equipFusionMap  map[equipFusionKey]*EquipFusionConfig
	equipFusionErr  error
)

func initEquipFusion() {
	dir, err := resolveAGConfigDir()
	if err != nil {
		equipFusionErr = err
		return
	}
	raw := make(map[int32]*EquipFusionConfig)
	if loadErr := loadJSONMap(filepath.Join(dir, "EquipfusionData_Xls.json"), &raw); loadErr != nil {
		equipFusionErr = loadErr
		log.Printf("[CONFIG] EquipfusionData 未加载（%v）", loadErr)
		return
	}
	byKey := make(map[equipFusionKey]*EquipFusionConfig, len(raw))
	for _, row := range raw {
		if row == nil || row.Star <= 0 || row.Type <= 0 {
			continue
		}
		byKey[equipFusionKey{star: row.Star, equipType: row.Type}] = row
	}
	equipFusionMap = byKey
}

// GetEquipFusion 按（主装备星级, 主装备部位类型）取装备合成消耗及材料门槛配置。
func (m *ConfigManager) GetEquipFusion(star, equipType int32) (*EquipFusionConfig, bool) {
	equipFusionOnce.Do(initEquipFusion)
	if equipFusionErr != nil || len(equipFusionMap) == 0 {
		return nil, false
	}
	cfg, ok := equipFusionMap[equipFusionKey{star: star, equipType: equipType}]
	if !ok || cfg == nil {
		return nil, false
	}
	copyCfg := *cfg
	copyCfg.ChangeStar = append([]int32(nil), cfg.ChangeStar...)
	return &copyCfg, true
}

// EquipMaxIntensifyLevel 返回装备最大强化等级（99900053.data1，配表缺失时回退 15）。
func (m *ConfigManager) EquipMaxIntensifyLevel() int32 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if cfg, ok := m.systemConfigs[sysCfgEquipMaxIntensifyLevel]; ok && cfg != nil {
		if v := cfg.Data1Int(); v > 0 {
			return v
		}
	}
	return 15
}

// IsEquipResearchEnabled 返回科研舰装备研究功能开关状态（SystemconfigData_Xls[99900279].data1 == 1）。
func (m *ConfigManager) IsEquipResearchEnabled() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	cfg, ok := m.systemConfigs[sysCfgEquipResearchSwitch]
	if !ok || cfg == nil {
		return true
	}
	return cfg.Data1Int() == 1
}
