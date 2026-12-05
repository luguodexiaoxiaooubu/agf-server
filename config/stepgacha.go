package config

import (
	"bufio"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// StepGachaMileConfig 对应 StepgachamileData_Xls（抽卡里程/积分阶梯奖励）。
//
// 依据：EVIDENCE_AND_REQUIREMENTS.md §2；真源为 client_dump/configs_lua/StepgachamileData_Xls.lua。
// JSON 导出版本 needStepMile 存在截断且 mileReward 整列丢失，因此由本模块直接从原始 Lua 解析加载。
type StepGachaMileConfig struct {
	ID                   int32  `json:"id"`
	NextID               int32  `json:"nextId"`
	Name                 string `json:"name"`
	StepGroup            int32  `json:"stepGroup"`    // 对应的卡池 ID (poolId)
	NeedStepMile         int32  `json:"needStepMile"` // 所需累计抽卡数阈值
	RewardItemID         int32  `json:"rewardItemId"` // 奖励道具 ID
	RewardCount          int32  `json:"rewardCount"`  // 奖励道具数量
	SpecialSecondConfirm int32  `json:"specialSecondConfirm"`
}

var stepGachaLineRe = regexp.MustCompile(`\["(\d+)"\]\s*=\s*\{id=(\d+),\s*nextId=(\d+),\s*name="([^"]*)",\s*stepGroup=(\d+),\s*needStepMile=\{([^}]*)\},\s*mileReward=\{([^}]*)\},\s*specialSecondConfirm=(\d+)`)

// StepgachaLuaCandidates 返回 StepgachamileData_Xls.lua 的候选探测路径。
func StepgachaLuaCandidates(dir string) []string {
	var candidates []string
	if custom := os.Getenv("AGF_STEPGACHAMILE_LUA"); custom != "" {
		candidates = append(candidates, custom)
	}
	candidates = append(candidates, standaloneLuaCandidates(dir, "StepgachamileData_Xls.lua")...)
	candidates = append(candidates,
		filepath.Join("work", "device_lua_all", "StepgachamileData_Xls.lua"),
		filepath.Join("..", "work", "device_lua_all", "StepgachamileData_Xls.lua"),
		filepath.Join("client_dump", "configs_lua", "StepgachamileData_Xls.lua"),
		filepath.Join("..", "client_dump", "configs_lua", "StepgachamileData_Xls.lua"),
		filepath.Join("..", "..", "client_dump", "configs_lua", "StepgachamileData_Xls.lua"),
		filepath.Join("client_dump", "lua", "Game", "Excel", "StepgachamileData_Xls.lua"),
		filepath.Join("..", "client_dump", "lua", "Game", "Excel", "StepgachamileData_Xls.lua"),
	)
	return candidates
}

func (m *ConfigManager) loadStepGachaMileTableLocked(dir string) error {
	miles := make(map[int32]*StepGachaMileConfig)
	byGroup := make(map[int32][]*StepGachaMileConfig)

	var targetPath string
	for _, c := range StepgachaLuaCandidates(dir) {
		if fi, err := os.Stat(c); err == nil && !fi.IsDir() {
			targetPath = c
			break
		}
	}

	if targetPath == "" {
		m.stepGachaMiles = miles
		m.stepGachaMilesByGroup = byGroup
		log.Printf("[CONFIG] StepgachamileData_Xls.lua not found in candidates, stepgacha mile disabled")
		return nil
	}

	f, err := os.Open(targetPath)
	if err != nil {
		return fmt.Errorf("failed to open StepgachamileData_Xls.lua (%s): %w", targetPath, err)
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	loaded := 0
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, `["`) {
			continue
		}
		matches := stepGachaLineRe.FindStringSubmatch(line)
		if len(matches) < 9 {
			continue
		}
		id, _ := strconv.Atoi(matches[2])
		nextID, _ := strconv.Atoi(matches[3])
		name := matches[4]
		stepGroup, _ := strconv.Atoi(matches[5])
		needMileStr := strings.TrimSpace(matches[6])
		needMile, _ := strconv.Atoi(needMileStr)

		rewardStr := strings.TrimSpace(matches[7])
		rewardParts := strings.Split(rewardStr, ",")
		rewardItemID := 0
		rewardCount := 0
		if len(rewardParts) >= 2 {
			rewardItemID, _ = strconv.Atoi(strings.TrimSpace(rewardParts[0]))
			rewardCount, _ = strconv.Atoi(strings.TrimSpace(rewardParts[1]))
		}

		secConfirm, _ := strconv.Atoi(matches[8])

		row := &StepGachaMileConfig{
			ID:                   int32(id),
			NextID:               int32(nextID),
			Name:                 name,
			StepGroup:            int32(stepGroup),
			NeedStepMile:         int32(needMile),
			RewardItemID:         int32(rewardItemID),
			RewardCount:          int32(rewardCount),
			SpecialSecondConfirm: int32(secConfirm),
		}

		miles[row.ID] = row
		byGroup[row.StepGroup] = append(byGroup[row.StepGroup], row)
		loaded++
	}

	if err := scanner.Err(); err != nil {
		return fmt.Errorf("scan StepgachamileData error: %w", err)
	}

	m.stepGachaMiles = miles
	m.stepGachaMilesByGroup = byGroup

	log.Printf("[CONFIG] StepgachamileData_Xls loaded: %d entries across %d groups from %s",
		loaded, len(m.stepGachaMilesByGroup), targetPath)
	return nil
}

// GetStepGachaMile 按里程记录 ID 查询配置。
func (m *ConfigManager) GetStepGachaMile(id int32) (*StepGachaMileConfig, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	cfg, ok := m.stepGachaMiles[id]
	return cfg, ok
}

// GetStepGachaMilesByGroup 按卡池 ID 查询该卡池的所有阶梯里程配置。
func (m *ConfigManager) GetStepGachaMilesByGroup(stepGroup int32) []*StepGachaMileConfig {
	m.mu.RLock()
	defer m.mu.RUnlock()
	list := m.stepGachaMilesByGroup[stepGroup]
	out := make([]*StepGachaMileConfig, len(list))
	copy(out, list)
	return out
}
