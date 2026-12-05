package config

import (
	"path/filepath"
	"sort"
)

// t11 特别接待室（雇佣 UIHire，270001/270002/270003/270004）两表。
//
// 真源：client_dump/lua/Game/Excel/Charactertask{,main}Data_Xls.lua（自动生成），
// 由一次性转换脚本导出为 server/data/config 下的同名 JSON（参数数组全量，
// 旧导出脚本截断 parameter 字符串的坑已避开）。客户端同表见
// PveDataManager.InitHireTaskGroupData（client_dump/lua/Data/PveDataManager.lua:1267）。
//
// 服务端此前没有这两张表，buildCharGroups 只能下发玩家事实；事实为空时
// 下发空组 -> 客户端 GetHireCurGroupId:1451 对空表取 [1] 直接 nil 崩溃
// （2026-11-05 23:13:28 现场），特别接待室不可进入。有表之后下发全量组+任务，
// 进度按任务计数器/持有量如实计算，无数据源的 funType fail-closed 为 0。

// CharHireGroupConfig 对应 CharactertaskmainData_Xls（4 行，id 即组 id 1-4）。
type CharHireGroupConfig struct {
	ID            int32  `json:"id"`
	Name          string `json:"name"`
	CharacterID   int32  `json:"characterId"`
	CharacterIcon string `json:"characterIcon"`
	PlotRole      string `json:"plotRole"`
	UnlockBg      string `json:"unlockBg"`
	Sort          int32  `json:"sort"`
}

// CharHireTaskConfig 对应 CharactertaskData_Xls（64 行）。
// Parameter 与主任务 TaskConfig 同构（末位即 maxSchedule）；Rewards 全表为空
// （客户端领奖弹框读 S2C 回包的 rewards，配表不带奖励，领取即标记+提交扣道具）。
type CharHireTaskConfig struct {
	ID        int32        `json:"id"`
	GroupID   int32        `json:"type"`
	FunType   int32        `json:"funType"`
	Parameter LooseIntList `json:"parameter"`
	Rewards   []int32      `json:"rewards"`
	Desc      string       `json:"desc"`
	CountDown int32        `json:"countDown"`
	NextTask  int32        `json:"nextTask"`
}

func (m *ConfigManager) loadCharHireTablesLocked(actualDir string) error {
	var groups map[int32]*CharHireGroupConfig
	var tasks map[int32]*CharHireTaskConfig
	tabs := []error{
		loadHomeTable(filepath.Join(actualDir, "CharactertaskmainData_Xls.json"), &groups, "CharactertaskmainData_Xls", 4),
		loadHomeTable(filepath.Join(actualDir, "CharactertaskData_Xls.json"), &tasks, "CharactertaskData_Xls", 64),
	}
	for _, err := range tabs {
		if err != nil {
			return err
		}
	}
	byGroup := make(map[int32][]int32, 4)
	for id, t := range tasks {
		if t == nil {
			continue
		}
		byGroup[t.GroupID] = append(byGroup[t.GroupID], id)
	}
	for gid := range byGroup {
		sort.Slice(byGroup[gid], func(i, j int) bool {
			return byGroup[gid][i] < byGroup[gid][j]
		})
	}
	m.charHireGroups = groups
	m.charHireTasks = tasks
	m.charHireTaskIDsByGroup = byGroup
	return nil
}

// GetCharHireGroup 按组 id 取雇佣组行。
func (m *ConfigManager) GetCharHireGroup(groupID int32) (*CharHireGroupConfig, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	g, ok := m.charHireGroups[groupID]
	return g, ok
}

// CharHireGroupIDs 返回组 id 升序（客户端 InitHireTaskGroupData 按配表 sort 再排，
// 服务端侧只保证确定性顺序）。
func (m *ConfigManager) CharHireGroupIDs() []int32 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.sortedStaticCachesReady {
		return cloneSlice(m.charHireGroupIDsSorted)
	}
	ids := make([]int32, 0, len(m.charHireGroups))
	for id := range m.charHireGroups {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}

// GetCharHireTask 按任务 id 取雇佣任务行。
func (m *ConfigManager) GetCharHireTask(taskID int32) (*CharHireTaskConfig, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	t, ok := m.charHireTasks[taskID]
	return t, ok
}

// CharHireTaskIDsByGroup 返回某组的任务 id 升序。
func (m *ConfigManager) CharHireTaskIDsByGroup(groupID int32) []int32 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	src := m.charHireTaskIDsByGroup[groupID]
	out := make([]int32, len(src))
	copy(out, src)
	return out
}
