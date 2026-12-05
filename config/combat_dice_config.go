package config

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
)

// CombatDiceConfig 对应 CombatdiceData_Xls（场地规则 / 战场干预配置）。
// 仅保留服务端下发 CombatDiceDataBag 与校验所需的原表字段。
type CombatDiceConfig struct {
	ID              int32  `json:"id"`
	RoundCount      int32  `json:"roundCount"`
	ShowDelay       int32  `json:"showDelay"`
	ShowCombatEff   int32  `json:"showCombatEff"`
	ShowUI          int32  `json:"showUI"`
	ShowIcon        string `json:"showIcon"`
	DetailIcon      string `json:"detailIcon"`
	DetailTitle     string `json:"detailTitle"`
	DetailContent   string `json:"detailContent"`
	UIDetailContent string `json:"UIdetailContent"`
	UIDetailTitle   string `json:"UIdetailTitle"`
	UIDetailIcon    string `json:"UIdetailIcon"`
}

// GetCombatDice 按规则 ID 读取 CombatdiceData_Xls 配置行。
func (m *ConfigManager) GetCombatDice(id int32) (*CombatDiceConfig, bool) {
	if m == nil {
		return nil, false
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	cfg, ok := m.combatDices[id]
	return cfg, ok
}

func combatDiceTableDirs(actualDir string) []string {
	var out []string
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		for _, existing := range out {
			if existing == p {
				return
			}
		}
		out = append(out, p)
	}
	if actualDir != "" {
		add(actualDir)
	}
	for _, d := range configDirCandidates(actualDir) {
		add(d)
	}
	if exeDir := ExecutableDir(); exeDir != "" {
		add(filepath.Join(exeDir, "client_dump", "configs"))
		add(filepath.Join(exeDir, "..", "client_dump", "configs"))
	}
	if actualDir != "" && filepath.IsAbs(actualDir) {
		base := actualDir
		for i := 0; i < 4; i++ {
			add(filepath.Join(base, "client_dump", "configs"))
			parent := filepath.Dir(base)
			if parent == base {
				break
			}
			base = parent
		}
	}
	for _, r := range []string{"", "..", "../..", "../../.."} {
		add(filepath.Join(r, "client_dump", "configs"))
	}
	return out
}

// loadCombatDicesLocked 优先从 actualDir / server config 目录加载 CombatdiceData_Xls.json，
// 若该表尚未拷贝至 server/data/config，则回退读取 client_dump/configs/CombatdiceData_Xls.json。
// 若所有候选目录均不存在该文件（如精简合成夹具目录），保持空表不报错；存在但损坏则返回 error。
func (m *ConfigManager) loadCombatDicesLocked(actualDir string) error {
	for _, dir := range combatDiceTableDirs(actualDir) {
		path := filepath.Join(dir, "CombatdiceData_Xls.json")
		if _, err := os.Stat(path); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return fmt.Errorf("stat CombatdiceData_Xls.json: %w", err)
		}
		loaded := make(map[int32]*CombatDiceConfig)
		if err := loadJSONMap(path, &loaded); err != nil {
			return fmt.Errorf("failed to load CombatdiceData: %w", err)
		}
		shard1 := filepath.Join(dir, "CombatdiceData_Xls_1.json")
		if _, err := os.Stat(shard1); err == nil {
			if err := loadJSONMapMerge(shard1, &loaded); err != nil {
				return fmt.Errorf("failed to load CombatdiceData_Xls_1: %w", err)
			}
		}
		m.combatDices = loaded
		log.Printf("[CONFIG] CombatdiceData_Xls loaded: %d rows", len(loaded))
		return nil
	}
	return nil
}
