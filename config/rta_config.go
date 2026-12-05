package config

// ============================================================================
// M25 RTA 赛季配表族
//
// 真源：server/data/config/RealtimearenaseasonData_Xls.json
//       由 tools/lua_excel_to_json.py 从 client_dump/lua/Game/Excel/
//       RealtimearenaseasonData_Xls.lua 逐行转换（32 行，bad=0）。
//
// 为什么必须进服务端配表：
//   - UIRTAPreBanCtrl.lua:88 `m_PreBanNum = RealtimearenaseasonData_Xls.GetExcelData(
//     m_S2CRtaServerInfo.seasonId).preBanNum` —— 300000 下发的 seasonId 若不在表里，
//     客户端取到 nil 后取字段直接报错，预禁用界面打不开；
//   - MapPreLoadControl.lua:578-579 用 seasonBg / battleFrenzy 进 RTA 战场；
//   - 因此「赛季 id 真值」是 RTA 全部流程的前置条件，不能在 handler 里写死 0/1。
// ============================================================================

import (
	"fmt"
	"path/filepath"
	"sort"
)

// RTASeasonConfig 是 RealtimearenaseasonData_Xls 单行（RTA 赛季）。
type RTASeasonConfig struct {
	ID           int32  `json:"id"`
	SeasonName   string `json:"seasonName"`
	SeasonType   int32  `json:"seasonType"`
	SeasonVer    int32  `json:"seasonVer"`
	SeasonBg     int32  `json:"seasonBg"`
	SeasonStart  int32  `json:"seasonStart"`
	SeasonEnd    int32  `json:"seasonEnd"`
	Settlement   int32  `json:"seasonSettlement"`
	BattleFrenzy int32  `json:"battleFrenzy"`
	PreBanSwitch int32  `json:"preBanSwitch"`
	PreBanNum    int32  `json:"preBanNum"`
}

// LoadRTASeasonTable 加载 RTA 赛季表并预计算派生索引。
//
// fail-fast：RTA 域所有下发给客户端的赛季字段都必须来自本表，缺表即不可继续
// （与 LoadCombatConfigs 的纪律一致）。
func (m *ConfigManager) LoadRTASeasonTable(actualDir string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.loadRTASeasonTableLocked(actualDir)
}

func (m *ConfigManager) loadRTASeasonTableLocked(actualDir string) error {
	seasons := map[int32]*RTASeasonConfig{}
	if err := loadJSONMap(filepath.Join(actualDir, "RealtimearenaseasonData_Xls.json"), &seasons); err != nil {
		return fmt.Errorf("failed to load RealtimearenaseasonData: %w", err)
	}
	if len(seasons) == 0 {
		return fmt.Errorf("RealtimearenaseasonData is empty")
	}
	ids := make([]int32, 0, len(seasons))
	for id := range seasons {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	m.rtaSeasons = seasons
	m.rtaLatestSeasonID = ids[len(ids)-1]
	return nil
}

// RTASeason 按 id 取赛季（不存在返回 false，调用方必须回真实错误码而不是编造）。
func (m *ConfigManager) RTASeason(id int32) (*RTASeasonConfig, bool) {
	if m == nil {
		return nil, false
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.rtaSeasons == nil {
		return nil, false
	}
	s, ok := m.rtaSeasons[id]
	return s, ok
}

// RTALatestSeasonID 返回表中最大赛季 id（本服的「当前赛季」）。
func (m *ConfigManager) RTALatestSeasonID() int32 {
	if m == nil {
		return 0
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.rtaLatestSeasonID
}

// ActiveRTASeason 取当前生效赛季：优先选时间窗覆盖 now 的赛季，
// 否则回落到表内最大 id（停机后时间窗早已过期，仍需给客户端一个可解析的赛季）。
func (m *ConfigManager) ActiveRTASeason(now int64) (*RTASeasonConfig, bool) {
	if m == nil {
		return nil, false
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if len(m.rtaSeasons) == 0 {
		return nil, false
	}
	var best *RTASeasonConfig
	for _, s := range m.rtaSeasons {
		if s != nil && int64(s.SeasonStart) <= now && now <= int64(s.Settlement) {
			if best == nil || s.ID > best.ID {
				best = s
			}
		}
	}
	if best != nil {
		return best, true
	}
	s, ok := m.rtaSeasons[m.rtaLatestSeasonID]
	return s, ok
}
