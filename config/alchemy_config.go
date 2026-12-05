package config

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// t73：AlchemyexploreData_Xls（20 行）。旧 client_dump JSON 被截断，故从
// configs_lua 原表重导出 server/data/config/AlchemyexploreData_Xls.json；
// showTime 为 MM:SS，exploreReward 为 {itemId:count,...}。
type AlchemyExploreConfig struct {
	ID                 int32           `json:"id"`
	Note               string          `json:"note"`
	ExploreName        string          `json:"exploreName"`
	ExploreDescription string          `json:"exploreDescription"`
	ExploreReward      string          `json:"exploreReward"`
	ShowTime           string          `json:"showTime"`
	ExplorePic         string          `json:"explorePic"`
	ExploreOutVideo    int32           `json:"exploreOutVideo"`
	ExploreBackVideo   int32           `json:"exploreBackVideo"`
	DurationSeconds    int32           `json:"-"`
	Rewards            []AlchemyReward `json:"-"`
}

// UnmarshalJSON 同时兼容 string（"{10001:3,10007:2}"）与 JSON 对象（{"10001":3}）形态的 exploreReward。
func (c *AlchemyExploreConfig) UnmarshalJSON(b []byte) error {
	var raw struct {
		ID                 int32           `json:"id"`
		Note               string          `json:"note"`
		ExploreName        string          `json:"exploreName"`
		ExploreDescription string          `json:"exploreDescription"`
		ExploreReward      json.RawMessage `json:"exploreReward"`
		ShowTime           string          `json:"showTime"`
		ExplorePic         string          `json:"explorePic"`
		ExploreOutVideo    int32           `json:"exploreOutVideo"`
		ExploreBackVideo   int32           `json:"exploreBackVideo"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	rewardStr := ""
	if len(raw.ExploreReward) > 0 && string(raw.ExploreReward) != "null" {
		if err := json.Unmarshal(raw.ExploreReward, &rewardStr); err != nil {
			var obj map[string]int32
			if err := json.Unmarshal(raw.ExploreReward, &obj); err == nil {
				keys := make([]string, 0, len(obj))
				for k := range obj {
					keys = append(keys, k)
				}
				sort.Strings(keys)
				parts := make([]string, 0, len(keys))
				for _, k := range keys {
					parts = append(parts, fmt.Sprintf("%s:%d", k, obj[k]))
				}
				rewardStr = "{" + strings.Join(parts, ",") + "}"
			}
		}
	}
	*c = AlchemyExploreConfig{
		ID:                 raw.ID,
		Note:               raw.Note,
		ExploreName:        raw.ExploreName,
		ExploreDescription: raw.ExploreDescription,
		ExploreReward:      rewardStr,
		ShowTime:           raw.ShowTime,
		ExplorePic:         raw.ExplorePic,
		ExploreOutVideo:    raw.ExploreOutVideo,
		ExploreBackVideo:   raw.ExploreBackVideo,
	}
	return nil
}

type AlchemyReward struct {
	ItemID int32
	Count  int32
}

func (m *ConfigManager) loadAlchemyTablesLocked(actualDir string) error {
	var rows map[int32]*AlchemyExploreConfig
	if err := loadJSONMap(filepath.Join(actualDir, "AlchemyexploreData_Xls.json"), &rows); err != nil {
		return fmt.Errorf("failed to load AlchemyexploreData: %w", err)
	}
	for id, row := range rows {
		if row == nil {
			continue
		}
		if row.ID == 0 {
			row.ID = id
		}
		dur, err := parseAlchemyShowTime(row.ShowTime)
		if err != nil {
			return fmt.Errorf("AlchemyexploreData id=%d showTime %q: %w", row.ID, row.ShowTime, err)
		}
		row.DurationSeconds = dur
		rewards, err := parseAlchemyRewards(row.ExploreReward)
		if err != nil {
			return fmt.Errorf("AlchemyexploreData id=%d exploreReward %q: %w", row.ID, row.ExploreReward, err)
		}
		row.Rewards = rewards
	}
	if len(rows) != 20 {
		return fmt.Errorf("AlchemyexploreData row count=%d, want 20", len(rows))
	}
	m.alchemyExplores = rows
	return nil
}

func parseAlchemyShowTime(s string) (int32, error) {
	var mm, ss int32
	if _, err := fmt.Sscanf(strings.TrimSpace(s), "%d:%d", &mm, &ss); err != nil || mm < 0 || ss < 0 || ss >= 60 {
		return 0, fmt.Errorf("want MM:SS")
	}
	return mm*60 + ss, nil
}

func parseAlchemyRewards(s string) ([]AlchemyReward, error) {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "{")
	s = strings.TrimSuffix(s, "}")
	if s == "" {
		return nil, nil
	}
	parts := strings.Split(s, ",")
	out := make([]AlchemyReward, 0, len(parts))
	for _, p := range parts {
		kv := strings.SplitN(strings.TrimSpace(p), ":", 2)
		if len(kv) != 2 {
			return nil, fmt.Errorf("bad item %q", p)
		}
		id, err := strconv.Atoi(strings.TrimSpace(kv[0]))
		if err != nil || id <= 0 {
			return nil, fmt.Errorf("bad item id %q", p)
		}
		cnt, err := strconv.Atoi(strings.TrimSpace(kv[1]))
		if err != nil || cnt <= 0 {
			return nil, fmt.Errorf("bad item count %q", p)
		}
		out = append(out, AlchemyReward{ItemID: int32(id), Count: int32(cnt)})
	}
	return out, nil
}

func (m *ConfigManager) GetAlchemyExplore(id int32) (*AlchemyExploreConfig, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	row, ok := m.alchemyExplores[id]
	return row, ok
}

// AlchemyExploreIDs 返回任务 id 升序，供 12024 计算 unfinishedTask。
func (m *ConfigManager) AlchemyExploreIDs() []int32 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.sortedStaticCachesReady {
		return cloneSlice(m.alchemyExploreIDsSorted)
	}
	ids := make([]int32, 0, len(m.alchemyExplores))
	for id := range m.alchemyExplores {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}
