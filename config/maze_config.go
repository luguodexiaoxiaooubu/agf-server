package config

import (
	"fmt"
	"log"
)

// MazeGroupConfig corresponds to client_dump/configs_lua/MazegroupData_Xls.lua.
type MazeGroupConfig struct {
	ID           int32   `json:"id"`
	Note         string  `json:"note"`
	Leves        []int32 `json:"leves"`
	Facility     string  `json:"facility"`
	Bg           string  `json:"bg"`
	MazeVideo    int32   `json:"mazeVideo"`
	AudioID      int32   `json:"audioId"`
	Start        int32   `json:"start"`
	Unlock       int32   `json:"unlock"`
	Pass         int32   `json:"pass"`
	Completeness []int32 `json:"completeness"`
	Section      int32   `json:"section"`
}

// MazeConfig corresponds to client_dump/configs_lua/MazeData_Xls.lua.
type MazeConfig struct {
	ID               int32   `json:"id"`
	MazeGroup        int32   `json:"mazeGroup"`
	MazeCost         []int32 `json:"mazeCost"`
	Bg               string  `json:"bg"`
	Icon             string  `json:"icon"`
	ResultImage      string  `json:"resultImage"`
	Boss             int32   `json:"boss"`
	ShowEnemy        []int32 `json:"showEnemy"`
	RecLevel         int32   `json:"reclevel"`
	Code             string  `json:"code"`
	PosX             float64 `json:"posX"`
	PosY             float64 `json:"posY"`
	RewardID         []int32 `json:"rewardId"`
	ServerRewardID   []int32 `json:"serverRewardid"`
	Infectiosity     int32   `json:"infectiosity"`
	InfectiosityType int32   `json:"InfectiosityType"`
	Completeness     []int32 `json:"completeness"`
	Target           []int32 `json:"target"`
	Transmit         []int32 `json:"transmit"`
}

// LoadMazeTables loads MazegroupData_Xls.lua and MazeData_Xls.lua under write lock.
func (m *ConfigManager) LoadMazeTables(dir string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.loadMazeTablesLocked(dir)
}

func (m *ConfigManager) loadMazeTablesLocked(dir string) error {
	groups := make(map[int32]*MazeGroupConfig)
	if path := resolveLuaXlsPath(dir, "AGF_MAZEGROUP_LUA", "MazegroupData_Xls.lua"); path == "" {
		log.Printf("[CONFIG] MazegroupData_Xls.lua not found in candidates, maze groups disabled")
	} else {
		err := scanLuaXlsRows(path, func(keyID int32, kv map[string]string) {
			id := parseLuaInt32(kv["id"])
			if id == 0 {
				id = keyID
			}
			if id <= 0 {
				return
			}
			groups[id] = &MazeGroupConfig{
				ID:           id,
				Note:         parseLuaString(kv["note"]),
				Leves:        parseLuaIntSlice(kv["leves"]),
				Facility:     parseLuaString(kv["facility"]),
				Bg:           parseLuaString(kv["bg"]),
				MazeVideo:    parseLuaInt32(kv["mazeVideo"]),
				AudioID:      parseLuaInt32(kv["audioId"]),
				Start:        parseLuaInt32(kv["start"]),
				Unlock:       parseLuaInt32(kv["unlock"]),
				Pass:         parseLuaInt32(kv["pass"]),
				Completeness: parseLuaIntSlice(kv["completeness"]),
				Section:      parseLuaInt32(kv["section"]),
			}
		})
		if err != nil {
			return fmt.Errorf("failed to load MazegroupData_Xls.lua (%s): %w", path, err)
		}
		log.Printf("[CONFIG] MazegroupData_Xls loaded: %d groups from %s", len(groups), path)
	}

	mazes := make(map[int32]*MazeConfig)
	if path := resolveLuaXlsPath(dir, "AGF_MAZE_LUA", "MazeData_Xls.lua"); path == "" {
		log.Printf("[CONFIG] MazeData_Xls.lua not found in candidates, mazes disabled")
	} else {
		err := scanLuaXlsRows(path, func(keyID int32, kv map[string]string) {
			id := parseLuaInt32(kv["id"])
			if id == 0 {
				id = keyID
			}
			if id <= 0 {
				return
			}
			mazes[id] = &MazeConfig{
				ID:               id,
				MazeGroup:        parseLuaInt32(kv["mazeGroup"]),
				MazeCost:         parseLuaIntSlice(kv["mazeCost"]),
				Bg:               parseLuaString(kv["bg"]),
				Icon:             parseLuaString(kv["icon"]),
				ResultImage:      parseLuaString(kv["resultImage"]),
				Boss:             parseLuaInt32(kv["boss"]),
				ShowEnemy:        parseLuaIntSlice(kv["showEnemy"]),
				RecLevel:         parseLuaInt32(kv["reclevel"]),
				Code:             parseLuaString(kv["code"]),
				PosX:             parseLuaFloat64(kv["posX"]),
				PosY:             parseLuaFloat64(kv["posY"]),
				RewardID:         parseLuaIntSlice(kv["rewardId"]),
				ServerRewardID:   parseLuaIntSlice(kv["serverRewardid"]),
				Infectiosity:     parseLuaInt32(kv["infectiosity"]),
				InfectiosityType: parseLuaInt32(kv["InfectiosityType"]),
				Completeness:     parseLuaIntSlice(kv["completeness"]),
				Target:           parseLuaIntSlice(kv["target"]),
				Transmit:         parseLuaIntSlice(kv["transmit"]),
			}
		})
		if err != nil {
			return fmt.Errorf("failed to load MazeData_Xls.lua (%s): %w", path, err)
		}
		log.Printf("[CONFIG] MazeData_Xls loaded: %d stages from %s", len(mazes), path)
	}

	m.mazeGroups = groups
	m.mazes = mazes
	return nil
}

// AllMazeGroups returns all MazeGroupConfig entries sorted by ID ascending.
func (m *ConfigManager) AllMazeGroups() []*MazeGroupConfig {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.sortedStaticCachesReady {
		return cloneSlice(m.mazeGroupsSorted)
	}
	return buildSortedNonNilValues(m.mazeGroups, func(v *MazeGroupConfig) int32 { return v.ID })
}

// GetMazeGroup returns the MazeGroupConfig for id.
func (m *ConfigManager) GetMazeGroup(id int32) (*MazeGroupConfig, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	cfg, ok := m.mazeGroups[id]
	return cfg, ok && cfg != nil
}

// GetMaze returns the MazeConfig for id.
func (m *ConfigManager) GetMaze(id int32) (*MazeConfig, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	cfg, ok := m.mazes[id]
	return cfg, ok && cfg != nil
}

// AllMazes returns all MazeConfig entries sorted by ID ascending.
func (m *ConfigManager) AllMazes() []*MazeConfig {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.sortedStaticCachesReady {
		return cloneSlice(m.mazesSorted)
	}
	return buildSortedNonNilValues(m.mazes, func(v *MazeConfig) int32 { return v.ID })
}
