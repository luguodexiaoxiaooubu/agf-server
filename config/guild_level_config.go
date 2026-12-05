// t6：公会等级曲线与建会规则配表的真源读取。
//
// 【为什么需要这份加载器】
// 修复前服务端用两条硬编码曲线（handler/guild_member.go）：
//
//	UpLevelExp = 1200 * Level
//	MaxNum     = 15 + 2 * (Level - 1)
//
// 与 GuildlevelData_Xls 原始表自 L2 起即偏离：L2 应为 1500/17（旧式 2400/17），
// L3 应为 2000/18（旧式 3600/19）。原版口径：client_dump/configs_lua/GuildlevelData_Xls.lua
// 的 id=公会等级、exp=升到下一级所需经验（GUILDINFO.upLevelExp）、member=该等级人数上限。
//
// 【建会规则（t6 P0）】
//   - 金币消耗：GuildconfigData 2001.data1 → ItemcostData 行（note="创建公会消耗"）
//     moneyCost=[{itemid:1001,costnum:100000}]。客户端 UIGuildCreateCtrl.lua:49-54
//     按这条渲染消耗图标与数字。修复前服务端零校验、零扣费。
//   - joinLevel 白名单：GuildconfigData 2007.data2={0,10,20,30,40,50,60}；
//     客户端 UIGuildCreateCtrl.lua:31 / UIGuildLimitCtrl.lua:28 同源取值。
//     JSON 导出把数组列截断成 "{"，必须从 Lua 原文读（同 2003.data3 的处理方式）。
//   - 踢人冷却：GuildconfigData 2009.data1=86400（24h）；
//     客户端 UIGuildOperateTipCtrl.lua:136 用它渲染
//     "将<X>逐出同盟后……他将在 %d 小时内无法创建或加入任何同盟"。
//
// 【证据边界（不臆造）】
// 建会「30 级门槛」在 GuildconfigData 中没有任何一行给出 30（t91 §10.3 已核），
// 因此本文件只提供「读表机制」，门槛值仍由 handler 常量 guildCreateMinLevel 决定，
// 当前为 1（等价无门槛）。门槛真值待策划确认后再改常量，绝不把猜测写进业务。
package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// GuildLevelRow 是 GuildlevelData_Xls 的一行（id=等级）。
type GuildLevelRow struct {
	Level  int32 `json:"id"`
	Exp    int64 `json:"exp"`    // 升到下一级所需经验
	Member int32 `json:"member"` // 该等级人数上限
}

// GuildCostEntry 是一条消耗（ItemcostData 的 itemCost / moneyCost 元素）。
type GuildCostEntry struct {
	ItemID  int32 `json:"itemid"`
	CostNum int32 `json:"costnum"`
}

// 兜底值：与原始配表逐值一致（部署包缺 client_dump 时仍按原版数值服务）。
// 出处：ItemcostData 66400001 moneyCost、GuildconfigData 2009.data1、2007.data2。
const (
	guildFallbackCreateCostItemID = 66400001
	guildFallbackCreateCostItem   = 1001
	guildFallbackCreateCostNum    = 100000
	guildFallbackKickCdSeconds    = 86400
)

var guildFallbackJoinLevelWhitelist = []int32{0, 10, 20, 30, 40, 50, 60}

func (m *ConfigManager) loadGuildLevelTablesLocked() {
	m.guildLevels = loadGuildLevels()
	costItemID, kickCd, whitelist := loadGuildRules()
	if entries, ok := guildCostEntriesFromItemCostMap(m.itemCosts, costItemID); ok {
		m.guildCreateCost = entries
	} else {
		m.guildCreateCost = loadGuildCreateCost(costItemID)
	}
	m.guildKickCdSeconds = kickCd
	m.guildJoinLevelWhitelist = whitelist
}

func guildCostEntriesFromItemCostMap(itemCosts map[int32]*ItemCostConfig, costItemID int32) ([]GuildCostEntry, bool) {
	if len(itemCosts) == 0 {
		return nil, false
	}
	row, ok := itemCosts[costItemID]
	if !ok || row == nil {
		return nil, false
	}
	out := make([]GuildCostEntry, 0, len(row.ItemCost)+len(row.MoneyCost))
	for _, c := range row.ItemCost {
		if c.ItemID > 0 && c.CostNum > 0 {
			out = append(out, GuildCostEntry{ItemID: c.ItemID, CostNum: c.CostNum})
		}
	}
	for _, c := range row.MoneyCost {
		if c.ItemID > 0 && c.CostNum > 0 {
			out = append(out, GuildCostEntry{ItemID: c.ItemID, CostNum: c.CostNum})
		}
	}
	return out, len(out) > 0
}

// loadGuildLevels 读 GuildlevelData_Xls.json（20 行，按等级升序）。
func loadGuildLevels() []GuildLevelRow {
	for _, dir := range guildTableDirs() {
		var out []GuildLevelRow
		if err := streamJSONValues(filepath.Join(dir, "GuildlevelData_Xls.json"), func(_ string, r *GuildLevelRow) error {
			if r.Level > 0 && r.Member > 0 {
				out = append(out, *r)
			}
			return nil
		}); err != nil || len(out) == 0 {
			continue
		}
		sort.Slice(out, func(i, j int) bool { return out[i].Level < out[j].Level })
		return out
	}
	return nil
}

// loadGuildRules 读建会消耗条目 id / 踢人冷却秒数（JSON data1）与 joinLevel 白名单（Lua data2）。
func loadGuildRules() (costItemID int32, kickCd int64, whitelist []int32) {
	costItemID = guildFallbackCreateCostItemID
	kickCd = guildFallbackKickCdSeconds
	whitelist = append([]int32(nil), guildFallbackJoinLevelWhitelist...)

	type guildCfgRow struct {
		ID    int32 `json:"id"`
		Data1 int32 `json:"data1"`
	}
	for _, dir := range guildTableDirs() {
		if err := streamJSONValues(filepath.Join(dir, "GuildconfigData_Xls.json"), func(_ string, r *guildCfgRow) error {
			switch r.ID {
			case 2001:
				if r.Data1 > 0 {
					costItemID = r.Data1
				}
			case 2009:
				if r.Data1 > 0 {
					kickCd = int64(r.Data1)
				}
			}
			return nil
		}); err != nil {
			continue
		}
		break
	}

	// 2007.data2 是数组列，JSON 导出截断（"{"），必须从 Lua 原文取。
	for _, p := range guildConfigLuaCandidates() {
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(raw), "\n") {
			trimmed := strings.TrimSpace(line)
			if !strings.HasPrefix(trimmed, `["2007"]=`) {
				continue
			}
			i := strings.Index(trimmed, "data2=")
			if i < 0 {
				return costItemID, kickCd, whitelist
			}
			seg := trimmed[i:]
			if j := strings.Index(seg, "data4="); j > 0 {
				seg = seg[:j]
			}
			if ids := looseIntsIn(seg); len(ids) > 0 {
				whitelist = ids
			}
			return costItemID, kickCd, whitelist
		}
	}
	return costItemID, kickCd, whitelist
}

// loadGuildCreateCost 按 GuildconfigData 2001 指向的 ItemcostData 行读建会消耗。
func loadGuildCreateCost(costItemID int32) []GuildCostEntry {
	type guildItemCostRow struct {
		ID        int32            `json:"id"`
		ItemCost  []GuildCostEntry `json:"itemCost"`
		MoneyCost []GuildCostEntry `json:"moneyCost"`
	}
	for _, dir := range guildTableDirs() {
		var matched []GuildCostEntry
		var raw json.RawMessage
		if _, err := streamJSONTopObject(filepath.Join(dir, "ItemcostData_Xls.json"), func(_ string, dec *json.Decoder) error {
			if err := dec.Decode(&raw); err != nil {
				return err
			}
			if len(matched) > 0 || isJSONNull(raw) {
				return nil
			}
			var r guildItemCostRow
			if json.Unmarshal(raw, &r) != nil || r.ID != costItemID {
				return nil
			}
			out := make([]GuildCostEntry, 0, len(r.ItemCost)+len(r.MoneyCost))
			for _, c := range r.ItemCost {
				if c.ItemID > 0 && c.CostNum > 0 {
					out = append(out, c)
				}
			}
			for _, c := range r.MoneyCost {
				if c.ItemID > 0 && c.CostNum > 0 {
					out = append(out, c)
				}
			}
			if len(out) > 0 {
				matched = out
			}
			return nil
		}); err != nil {
			continue
		}
		if len(matched) > 0 {
			return matched
		}
	}
	return []GuildCostEntry{{ItemID: guildFallbackCreateCostItem, CostNum: guildFallbackCreateCostNum}}
}

// GuildLevelRow 返回指定等级的行（无表/越界时 false）。
func (m *ConfigManager) GuildLevelRow(level int32) (GuildLevelRow, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, r := range m.guildLevels {
		if r.Level == level {
			return r, true
		}
	}
	return GuildLevelRow{}, false
}

// GuildMaxLevel 返回配表最高等级（无表时 0）。
func (m *ConfigManager) GuildMaxLevel() int32 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if len(m.guildLevels) == 0 {
		return 0
	}
	return m.guildLevels[len(m.guildLevels)-1].Level
}

// GuildCreateCosts 返回建会消耗副本（无表时返回原版兜底 1001×100000）。
func (m *ConfigManager) GuildCreateCosts() []GuildCostEntry {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if len(m.guildCreateCost) == 0 {
		return []GuildCostEntry{{ItemID: guildFallbackCreateCostItem, CostNum: guildFallbackCreateCostNum}}
	}
	out := make([]GuildCostEntry, len(m.guildCreateCost))
	copy(out, m.guildCreateCost)
	return out
}

// GuildJoinLevelAllowed 报告 joinLevel 是否在 GuildconfigData 2007.data2 白名单内。
func (m *ConfigManager) GuildJoinLevelAllowed(level int32) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	list := m.guildJoinLevelWhitelist
	if len(list) == 0 {
		list = guildFallbackJoinLevelWhitelist
	}
	for _, v := range list {
		if v == level {
			return true
		}
	}
	return false
}

// GuildKickCdSeconds 返回踢人/退会冷却秒数（GuildconfigData 2009.data1）。
func (m *ConfigManager) GuildKickCdSeconds() int64 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.guildKickCdSeconds <= 0 {
		return guildFallbackKickCdSeconds
	}
	return m.guildKickCdSeconds
}

// guildConfigLuaCandidates 是 GuildconfigData_Xls.lua 的候选路径。
func guildConfigLuaCandidates() []string {
	if p := strings.TrimSpace(os.Getenv("AGF_GUILDCONFIG_LUA")); p != "" {
		return []string{p}
	}
	roots := []string{"", "..", "../..", "../../.."}
	out := standaloneLuaCandidates("", "GuildconfigData_Xls.lua")
	for _, r := range roots {
		out = append(out, filepath.Join(r, "work/device_lua_all/GuildconfigData_Xls.lua"))
	}
	for _, r := range roots {
		out = append(out, filepath.Join(r, "client_dump/configs_lua/GuildconfigData_Xls.lua"))
	}
	return out
}
