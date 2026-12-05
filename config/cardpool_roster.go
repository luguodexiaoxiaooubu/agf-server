package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

// CardpoolRosterOverride describes only non-UP candidates for one pool.
type CardpoolRosterOverride struct {
	Mode         string  `json:"mode"`
	Tier3        IntList `json:"tier3"`
	Tier4        IntList `json:"tier4"`
	Tier5        IntList `json:"tier5"`
	Element      int32   `json:"element"`
	Career       int32   `json:"career"`
	MaxOpenOrder int32   `json:"maxOpenOrder"`
	Include      IntList `json:"include"`
	Exclude      IntList `json:"exclude"`
}

func isPublicGachaArmorGirl(ag *ArmorGirlConfig) bool {
	if ag == nil || ag.Type != 1 || ag.Open != 1 || ag.SpAG != 0 || ag.OpenOrder >= 999 {
		return false
	}
	if ag.ID < 10000000 || ag.ID >= 10010000 {
		return false
	}
	switch ag.ID {
	case 10000005, // 猫球糖糖
		10000135,                     // 临时：肉锯（open==0 且占位）
		10000166, 10000167, 10000168: // 国魂御敌刘星瑶（非抽卡占位重复ID）
		return false
	}
	return true
}

// nonNormalLimitedArmorGirlSetLocked 返回配表声明「不会加入常规招募」（detailText 含 11/36/46）
// 且从未出现在 joinNormalGacha==1 或 detailText 含 10（加入常规招募）池中的 UP 战姬集合。
// 调用方持 m.mu 锁。
func (m *ConfigManager) nonNormalLimitedArmorGirlSetLocked() map[int32]bool {
	limited := make(map[int32]bool)
	joinedNormal := make(map[int32]bool)
	for _, pool := range m.cardpools {
		if pool == nil {
			continue
		}
		isNormalJoin := pool.JoinNormalGacha == 1
		isNonNormal := false
		for _, dt := range pool.DetailText {
			if dt == 10 {
				isNormalJoin = true
			} else if dt == 11 || dt == 36 || dt == 46 {
				isNonNormal = true
			}
		}
		for _, id := range pool.UPCharacter {
			if id <= 0 {
				continue
			}
			if isNormalJoin {
				joinedNormal[id] = true
			}
			if isNonNormal {
				limited[id] = true
			}
		}
	}
	for id := range joinedNormal {
		delete(limited, id)
	}
	return limited
}

// LoadCardpoolRosterOverrides publishes a fully validated optional roster file.
func (m *ConfigManager) LoadCardpoolRosterOverrides(dir string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.loadCardpoolRosterOverridesLocked(dir)
}

func (m *ConfigManager) loadCardpoolRosterOverridesLocked(dir string) error {
	raw, err := os.ReadFile(filepath.Join(dir, "cardpool_roster_override.json"))
	if errors.Is(err, os.ErrNotExist) {
		m.cardpoolRosters = nil
		return nil
	}
	if err != nil {
		return err
	}
	var rosters map[int32]*CardpoolRosterOverride
	if err := json.Unmarshal(raw, &rosters); err != nil {
		return fmt.Errorf("cardpool roster: %w", err)
	}
	for poolID, roster := range rosters {
		if m.cardpools[poolID] == nil || roster == nil {
			return fmt.Errorf("cardpool roster %d: unknown pool or null rules", poolID)
		}
		if roster.Mode == "" {
			roster.Mode = "normal"
		}
		if roster.Mode != "normal" && roster.Mode != "whitelist" {
			return fmt.Errorf("cardpool roster %d: invalid mode %q", poolID, roster.Mode)
		}
		if roster.Element < 0 || roster.Career < 0 || roster.MaxOpenOrder < 0 {
			return fmt.Errorf("cardpool roster %d: negative filters", poolID)
		}
		for tier, ids := range map[int32]IntList{3: roster.Tier3, 4: roster.Tier4, 5: roster.Tier5} {
			for _, id := range ids {
				ag := m.armorGirls[id]
				if ag == nil || ag.Type != 1 || ag.Rare != tier {
					return fmt.Errorf("cardpool roster %d: invalid tier %d candidate %d", poolID, tier, id)
				}
			}
		}
		for _, id := range roster.Include {
			ag := m.armorGirls[id]
			if ag == nil || ag.Type != 1 || ag.Rare < 3 || ag.Rare > 5 {
				return fmt.Errorf("cardpool roster %d: invalid included candidate %d", poolID, id)
			}
		}
	}
	m.cardpoolRosters = rosters
	return nil
}

// PoolTierArmorGirlIDs returns detached, sorted non-UP candidates.
// Explicit includes are applied after normal filters, then excludes win.
func (m *ConfigManager) PoolTierArmorGirlIDs(poolID, rare int32) []int32 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.cardpools[poolID] == nil || rare < 3 || rare > 5 {
		return nil
	}
	roster := m.cardpoolRosters[poolID]
	selected := make(map[int32]bool)
	if roster != nil && roster.Mode == "whitelist" {
		for _, id := range map[int32]IntList{3: roster.Tier3, 4: roster.Tier4, 5: roster.Tier5}[rare] {
			selected[id] = true
		}
	} else {
		limited := m.nonNormalLimitedArmorGirlSetLocked()
		for id, ag := range m.armorGirls {
			if !isPublicGachaArmorGirl(ag) || limited[id] || ag.Rare != rare {
				continue
			}
			if roster != nil && ((roster.Element > 0 && ag.Element != roster.Element) ||
				(roster.Career > 0 && ag.Career != roster.Career) ||
				(roster.MaxOpenOrder > 0 && ag.OpenOrder > roster.MaxOpenOrder)) {
				continue
			}
			selected[id] = true
		}
	}
	if roster != nil {
		for _, id := range roster.Include {
			if ag := m.armorGirls[id]; ag != nil && ag.Rare == rare {
				selected[id] = true
			}
		}
		for _, id := range roster.Exclude {
			delete(selected, id)
		}
	}
	ids := make([]int32, 0, len(selected))
	for id := range selected {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}
