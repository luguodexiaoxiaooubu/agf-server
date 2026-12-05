package config

// 指挥官等级经验表 PlayerlevelData_Xls 的真源加载器。
//
// 原版来源：client_dump/configs_lua/PlayerlevelData_Xls.lua（与 client_dump/configs/PlayerlevelData_Xls.json
// 逐行一致，100 行，字段 id/exp/limit/friend/Times/limitUp）。
//
// 关键语义（以客户端实机 Lua 为准）：
//   - id=1..69：exp=400..1894400，limitUp=10..35（升级回复体力，UICommanderLvUpCtrl.lua:71,76）。
//   - id=70：exp=-1（客户端 UIBattleSettlementCtrl.lua:3667-3678 顺序扫到第一个 exp==-1 即 break，
//     判定常规等级上限 maxlevel=70；UICommanderInfoCtrl.lua:1235 判 maxExp==-1 显示 MAX）。
//   - id=71..99：exp=64392..89786；id=100：exp=-1。对旧占位公式时期已超过 70 级的存量存档，
//     仍可按原表对应行查到 exp/limit/limitUp，并在 100 级封顶，避免静默降级或客户端 nil 崩溃。

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// PlayerLevelRow 是 PlayerlevelData_Xls 的单行数据（id = 指挥官等级）。
type PlayerLevelRow struct {
	Level   int32 `json:"id"`
	Exp     int32 `json:"exp"`     // 升到下一级所需经验，-1 表示等级上限
	Limit   int32 `json:"limit"`   // 体力自然恢复上限
	Friend  int32 `json:"friend"`  // 好友人数上限
	Times   int32 `json:"Times"`   // 每日购买体力次数上限
	LimitUp int32 `json:"limitUp"` // 升级回复体力（UICommanderLvUpCtrl.lua:71,76）
}

var playerLevelLuaRowRe = regexp.MustCompile(
	`\["(\d+)"\]\s*=\s*\{id=(-?\d+),exp=(-?\d+),limit=(-?\d+),friend=(-?\d+),Times=(-?\d+),limitUp=(-?\d+)\}`,
)

func (m *ConfigManager) loadPlayerLevelTableLocked(actualDir string) {
	rows := loadPlayerLevels(actualDir)
	m.playerLevels = rows
	byID := make(map[int32]PlayerLevelRow, len(rows))
	for _, r := range rows {
		byID[r.Level] = r
	}
	m.playerLevelByID = byID
}

func playerLevelTableDirs(actualDir string) []string {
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
	for _, r := range []string{"", "..", "../..", "../../.."} {
		add(filepath.Join(r, "client_dump", "configs"))
	}
	return out
}

func playerLevelLuaCandidates(actualDir string) []string {
	if p := strings.TrimSpace(os.Getenv("AGF_PLAYERLEVEL_LUA")); p != "" {
		return []string{p}
	}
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
	for _, p := range standaloneLuaCandidates(actualDir, "PlayerlevelData_Xls.lua") {
		add(p)
	}
	for _, r := range []string{"", "..", "../..", "../../.."} {
		add(filepath.Join(r, "client_dump", "configs_lua", "PlayerlevelData_Xls.lua"))
		add(filepath.Join(r, "work", "effective_lua", "PlayerlevelData_Xls.lua"))
		add(filepath.Join(r, "client_dump", "lua", "Game", "Excel", "PlayerlevelData_Xls.lua"))
	}
	return out
}

// loadPlayerLevels 优先从 server/data/config 或 client_dump/configs 读 JSON，
// 缺失时回退直接解析原始 PlayerlevelData_Xls.lua。
func loadPlayerLevels(actualDir string) []PlayerLevelRow {
	for _, dir := range playerLevelTableDirs(actualDir) {
		raw, err := os.ReadFile(filepath.Join(dir, "PlayerlevelData_Xls.json"))
		if err != nil {
			continue
		}
		if rows := parsePlayerLevelJSON(raw); len(rows) > 0 {
			return rows
		}
	}
	for _, p := range playerLevelLuaCandidates(actualDir) {
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		if rows := parsePlayerLevelLua(string(raw)); len(rows) > 0 {
			return rows
		}
	}
	return nil
}

func parsePlayerLevelJSON(raw []byte) []PlayerLevelRow {
	var dict map[string]PlayerLevelRow
	if err := json.Unmarshal(raw, &dict); err == nil && len(dict) > 0 {
		out := make([]PlayerLevelRow, 0, len(dict))
		for _, r := range dict {
			if r.Level <= 0 {
				continue
			}
			out = append(out, r)
		}
		sort.Slice(out, func(i, j int) bool { return out[i].Level < out[j].Level })
		return out
	}
	var slice []PlayerLevelRow
	if err := json.Unmarshal(raw, &slice); err == nil && len(slice) > 0 {
		out := make([]PlayerLevelRow, 0, len(slice))
		for _, r := range slice {
			if r.Level <= 0 {
				continue
			}
			out = append(out, r)
		}
		sort.Slice(out, func(i, j int) bool { return out[i].Level < out[j].Level })
		return out
	}
	return nil
}

func parsePlayerLevelLua(src string) []PlayerLevelRow {
	matches := playerLevelLuaRowRe.FindAllStringSubmatch(src, -1)
	if len(matches) == 0 {
		return nil
	}
	out := make([]PlayerLevelRow, 0, len(matches))
	for _, m := range matches {
		id, err1 := strconv.Atoi(m[2])
		exp, err2 := strconv.Atoi(m[3])
		limit, err3 := strconv.Atoi(m[4])
		friend, err4 := strconv.Atoi(m[5])
		times, err5 := strconv.Atoi(m[6])
		limitUp, err6 := strconv.Atoi(m[7])
		if err1 != nil || err2 != nil || err3 != nil || err4 != nil || err5 != nil || err6 != nil || id <= 0 {
			continue
		}
		out = append(out, PlayerLevelRow{
			Level:   int32(id),
			Exp:     int32(exp),
			Limit:   int32(limit),
			Friend:  int32(friend),
			Times:   int32(times),
			LimitUp: int32(limitUp),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Level < out[j].Level })
	return out
}

// HasPlayerLevelTable 报告 PlayerlevelData_Xls 是否已加载。
func (m *ConfigManager) HasPlayerLevelTable() bool {
	if m == nil {
		return false
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.playerLevels) > 0
}

// PlayerLevelRow 返回指定指挥官等级的配置行。
func (m *ConfigManager) PlayerLevelRow(level int32) (PlayerLevelRow, bool) {
	if m == nil || level <= 0 {
		return PlayerLevelRow{}, false
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.playerLevelByID == nil {
		return PlayerLevelRow{}, false
	}
	r, ok := m.playerLevelByID[level]
	return r, ok
}

// PlayerMaxLevel 返回常规升级上限（顺序扫描首个 exp < 0 的行，对齐客户端
// UIBattleSettlementCtrl.lua:3667-3678，原表为 70；无表时返回 0）。
func (m *ConfigManager) PlayerMaxLevel() int32 {
	if m == nil {
		return 0
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if len(m.playerLevels) == 0 {
		return 0
	}
	for _, r := range m.playerLevels {
		if r.Exp < 0 {
			return r.Level
		}
	}
	return m.playerLevels[len(m.playerLevels)-1].Level
}

// PlayerHighestTableLevel 返回配表最大等级 ID（原表为 100；无表时返回 0）。
// 用于对旧存档越界等级做上限钳制，保证客户端 GetExcelData(level) 不会 nil 崩溃。
func (m *ConfigManager) PlayerHighestTableLevel() int32 {
	if m == nil {
		return 0
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if len(m.playerLevels) == 0 {
		return 0
	}
	return m.playerLevels[len(m.playerLevels)-1].Level
}

// PlayerLevelMaxExp 返回指定等级升到下一级所需经验（满级返回 -1）。
func (m *ConfigManager) PlayerLevelMaxExp(level int32) (int32, bool) {
	row, ok := m.PlayerLevelRow(level)
	if !ok {
		return 0, false
	}
	if row.Exp < 0 {
		return -1, true
	}
	return row.Exp, true
}

// PlayerLevelCount 返回已加载的指挥官等级行数（供诊断与测试用）。
func (m *ConfigManager) PlayerLevelCount() int {
	if m == nil {
		return 0
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.playerLevels)
}
