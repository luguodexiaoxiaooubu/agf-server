package config

// ============================================================================
// 竞技场敌方战姬快照表 ArenamaderobotData_Xls
//
// 【为什么需要这张表】
// 竞技场（M13 PVP）的 ENEMYAGFORMATION 是客户端面板的必填数据：
// UIJJCEnemyInfoCtrl.lua:282-300 逐只遍历 armorGirlSet[i].info 读
// tableId/level/star/combat/awakeLevel/rank/showId，缺一个就整块面板空。
// 服务端此前只能编造，现在有了完整真值链（客户端 MapPreLoadControl.lua:630-648
// 的竞技场分支就是这条链）：
//
//   ArenarobotData_Xls[robotID].battleId
//     -> BattleData_Xls[battleId].enemyWave          (服务端 GetBattle)
//     -> EnemywaveData_Xls[waveID].enemyWaveInfo     (服务端 GetEnemyWave)
//     -> ArenamaderobotData_Xls[enemyID]             (本表)
//          .armorGirlId / .agLevel / .agStar / .agAwake / .agRank
//
// 注意竞技场专用的 BattleData_Xls[23999999].enemyWave 指向的
// EnemywaveData_Xls[22999999].enemyWaveInfo 在配表里是**空表**（竞技场站位由
// 客户端另算），因此本表主要服务 ArenaseasonData.arenaBattle 之外的普通
// battleId 分支；解析为空时 handler 如实返回空阵容，不编造敌人。
// ============================================================================

import (
	"fmt"
	"path/filepath"
	"sort"
)

// ArenaMadeRobotConfig 是 ArenamaderobotData_Xls 单行（竞技场敌方战姬快照）。
type ArenaMadeRobotConfig struct {
	ID          int32        `json:"id"`
	ArmorGirlID int32        `json:"armorGirlId"`
	AgLevel     int32        `json:"agLevel"`
	AgStar      int32        `json:"agStar"`
	AgAwake     int32        `json:"agAwake"`
	AgRank      int32        `json:"agRank"`
	SkillLevel  LooseIntList `json:"skillLevel"`
	Combat      int32        `json:"combat"`
	Artifacts   int32        `json:"artifacts"`
	Attrs       string       `json:"attrs"`
}

func (m *ConfigManager) loadArenaMadeRobotTableLocked(actualDir string) error {
	rows := map[int32]*ArenaMadeRobotConfig{}
	if err := loadJSONMap(filepath.Join(actualDir, "ArenamaderobotData_Xls.json"), &rows); err != nil {
		return fmt.Errorf("failed to load ArenamaderobotData: %w", err)
	}
	if len(rows) == 0 {
		return fmt.Errorf("ArenamaderobotData_Xls is empty")
	}
	m.arenaMadeRobots = rows
	return nil
}

// ArenaMadeRobot 按 id 取竞技场敌方战姬快照。
func (m *ConfigManager) ArenaMadeRobot(id int32) (*ArenaMadeRobotConfig, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	cfg, ok := m.arenaMadeRobots[id]
	return cfg, ok
}

// ArenaMadeRobotIDs 返回 ArenamaderobotData 全部行 id（升序）。
//
// GVG 模拟敌方守军需要从真实 NPC 战姬快照里确定性地选队列；把枚举
// 留在 config 层，避免 handler 直接摸 map。
func (m *ConfigManager) ArenaMadeRobotIDs() []int32 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.sortedStaticCachesReady {
		return cloneSlice(m.arenaMadeRobotIDsSorted)
	}
	ids := make([]int32, 0, len(m.arenaMadeRobots))
	for id := range m.arenaMadeRobots {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}
