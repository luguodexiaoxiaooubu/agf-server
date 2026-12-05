// t76：公会签到奖励配表（GuildCreate_S2C field4/field5 的真源）。
//
// 【为什么需要这份加载器】
// proto（Guild.proto:109-115）：
//
//	message GuildCreate_S2C {
//	    required int32 errorCode = 1;
//	    optional GUILDINFO guildInfo = 2;
//	    optional int32 signReward = 3;
//	    repeated REWARD signCompletionRateReward = 4;   ← 签到达成度梯级展示奖励
//	    repeated REWARD signEverydayReward = 5;         ← 每日签到展示奖励
//	}
//
// 客户端 DataManager.lua:4779-4782 在 Success 时调
// GuildDataManager.SetSignRewardData(msg.signEverydayReward, msg.signCompletionRateReward)，
// 公会主界面签到进度条按这两份列表画奖励图标。修复前 Go 侧恒发空数组，
// 表现为「签到进度条奖励格全空」。
//
// 【为什么不能硬编码】
// 这是配表数据，不是代码常量。硬编码等于把补丁当原版。
// 因此按真源读取，读不到就返回空（客户端画空，与修复前一致），绝不伪造。
//
// 【真源位置与字段塌缩】
//  1. signCompletionRateReward ← GuildsigninData_Xls（6 行）；
//     JSON 侧 reward 串被导出管线截断成 "{{itemid=1074"，但 itemid 仍可解析，
//     rewardnum 是独立完整列（5/8/10/12/15/20）⇒ 可无损还原。
//  2. signEverydayReward ← GuildconfigData_Xls id=2003 的 **data3**；
//     ⚠ JSON 只导出 id/data1/data2，data3 整列丢失，
//     必须从原始 Lua 行读：data3={{itemid=1074,rewardnum=10}}。
package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// GuildSignTier 是一条「签到次数达成」梯级（GuildsigninData_Xls 单行）。
type GuildSignTier struct {
	ID        int32
	SigninNum int32 // 需要的累计签到次数（= 公会当日已签人数达成度）
	ItemID    int32 // 奖励道具（实测恒 1074「同盟磁卡」）
	RewardNum int32
	// t6：GuildsigninData 原始三列。JSON 导出**整列丢失**（只有 id/signinNum/
	// reward/rewardnum 四列），必须从 Lua 原文补齐。语义按列名：
	//   playerContribution -> 签到玩家的个人贡献经验；
	//   guildContribution  -> 记入公会的贡献值；
	//   guildExp           -> 记入公会的经验（驱动公会升级）。
	PlayerContribution int32
	GuildContribution  int32
	GuildExp           int32
}

// guildTableDirs 是公会两表的候选目录（服务端 data/config 优先，客户端导出兜底）。
func guildTableDirs() []string {
	roots := []string{"", "..", "../..", "../../.."}
	out := configDirCandidates("")
	for _, r := range roots {
		out = append(out, filepath.Join(r, "client_dump/configs"))
	}
	return out
}

// guildSigninLuaCandidates 是 GuildconfigData_Xls.lua 的候选路径（data3 只能从这读）。
func guildSigninLuaCandidates() []string {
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

func (m *ConfigManager) loadGuildSignTablesLocked() {
	m.guildSignTiers = loadGuildSigninTiers()
	m.guildEverydaySignReward = loadGuildEverydaySignReward()
}

// guildSigninTableLuaCandidates 是 GuildsigninData_Xls.lua 的候选路径（贡献三列只能从这读）。
func guildSigninTableLuaCandidates() []string {
	if p := strings.TrimSpace(os.Getenv("AGF_GUILDSIGNIN_LUA")); p != "" {
		return []string{p}
	}
	roots := []string{"", "..", "../..", "../../.."}
	out := standaloneLuaCandidates("", "GuildsigninData_Xls.lua")
	for _, r := range roots {
		out = append(out, filepath.Join(r, "work/device_lua_all/GuildsigninData_Xls.lua"))
	}
	for _, r := range roots {
		out = append(out, filepath.Join(r, "client_dump/configs_lua/GuildsigninData_Xls.lua"))
	}
	return out
}

// loadGuildSigninTiers 读 GuildsigninData_Xls 的 6 条梯级（按 signinNum 升序）。
//
// t6：优先从 Lua 原文读（含 playerContribution/guildContribution/guildExp 三列），
// JSON 只作为没有客户端资源时的降级源（三列为 0，签到仍按达成度发 reward）。
func loadGuildSigninTiers() []GuildSignTier {
	if tiers := loadGuildSigninTiersFromLua(); len(tiers) > 0 {
		return tiers
	}
	for _, dir := range guildTableDirs() {
		p := filepath.Join(dir, "GuildsigninData_Xls.json")
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var rows map[string]struct {
			ID        int32  `json:"id"`
			SigninNum int32  `json:"signinNum"`
			Reward    string `json:"reward"`
			RewardNum int32  `json:"rewardnum"`
		}
		if json.Unmarshal(raw, &rows) != nil || len(rows) == 0 {
			continue
		}
		out := make([]GuildSignTier, 0, len(rows))
		for _, r := range rows {
			ids := looseIntsIn(r.Reward)
			if len(ids) == 0 || r.RewardNum <= 0 {
				continue
			}
			out = append(out, GuildSignTier{
				ID: r.ID, SigninNum: r.SigninNum, ItemID: ids[0], RewardNum: r.RewardNum,
			})
		}
		if len(out) == 0 {
			continue
		}
		sort.Slice(out, func(i, j int) bool {
			if out[i].SigninNum != out[j].SigninNum {
				return out[i].SigninNum < out[j].SigninNum
			}
			return out[i].ID < out[j].ID
		})
		return out
	}
	return nil
}

// loadGuildSigninTiersFromLua 解析 GuildsigninData_Xls.lua 的 6 行（含贡献三列）。
//
// 原始行形态（client_dump/configs_lua/GuildsigninData_Xls.lua:5-10）：
//
//	["1"]={id=1,signinNum=5,reward={{itemid=1074,rewardnum=5}},playerContribution=5,guildContribution=5,guildExp=5},
func loadGuildSigninTiersFromLua() []GuildSignTier {
	for _, p := range guildSigninTableLuaCandidates() {
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		out := make([]GuildSignTier, 0, 6)
		for _, line := range strings.Split(string(raw), "\n") {
			trimmed := strings.TrimSpace(line)
			if !strings.HasPrefix(trimmed, `["`) || !strings.Contains(trimmed, "signinNum=") {
				continue
			}
			id := int32(firstIntAfter(trimmed, "id="))
			signinNum := int32(firstIntAfter(trimmed, "signinNum="))
			rewardNum := int32(firstIntAfter(trimmed, "rewardnum="))
			itemID := int32(firstIntAfter(trimmed, "itemid="))
			playerCb := int32(firstIntAfter(trimmed, "playerContribution="))
			guildCb := int32(firstIntAfter(trimmed, "guildContribution="))
			guildExp := int32(firstIntAfter(trimmed, "guildExp="))
			if signinNum <= 0 || rewardNum <= 0 || itemID <= 0 {
				continue
			}
			out = append(out, GuildSignTier{
				ID: id, SigninNum: signinNum, ItemID: itemID, RewardNum: rewardNum,
				PlayerContribution: playerCb, GuildContribution: guildCb, GuildExp: guildExp,
			})
		}
		if len(out) == 0 {
			continue
		}
		sort.Slice(out, func(i, j int) bool {
			if out[i].SigninNum != out[j].SigninNum {
				return out[i].SigninNum < out[j].SigninNum
			}
			return out[i].ID < out[j].ID
		})
		return out
	}
	return nil
}

// firstIntAfter 取 key 之后紧跟的第一个非负整数（配表是单行 Lua 字面量）。
func firstIntAfter(s, key string) int {
	i := strings.Index(s, key)
	if i < 0 {
		return 0
	}
	seg := s[i+len(key):]
	n := 0
	seen := false
	for _, r := range seg {
		if r >= '0' && r <= '9' {
			n = n*10 + int(r-'0')
			seen = true
			continue
		}
		if seen {
			break
		}
		// key 后允许空白/等号/花括号，但不允许跨到别的 key（字母）才停。
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == '_' {
			return 0
		}
	}
	if !seen {
		return 0
	}
	return n
}

// loadGuildEverydaySignReward 从原始 Lua 读 GuildconfigData_Xls id=2003 的 data3。
//
// JSON 侧 data3 整列被丢弃（只导出 id/data1/data2），故必须解析 Lua 原文：
//
// 原 Lua 行示例（此前误写为未注释代码，导致共享包语法错误）：
// ["2003"]={id=2003,data1=0,data2={},data3={{itemid=1074,rewardnum=10}},data4={},...}
func loadGuildEverydaySignReward() []TaskRewardEntry {
	for _, p := range guildSigninLuaCandidates() {
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(raw), "\n") {
			trimmed := strings.TrimSpace(line)
			if !strings.HasPrefix(trimmed, `["2003"]=`) {
				continue
			}
			// 只取 data3={...} 段，避免把 data2/data4 的空表误当奖励。
			i := strings.Index(trimmed, "data3=")
			if i < 0 {
				return nil
			}
			seg := trimmed[i:]
			if j := strings.Index(seg, "data4="); j > 0 {
				seg = seg[:j]
			}
			itemID, num := 0, 0
			if k := strings.Index(seg, "itemid="); k >= 0 {
				if ids := looseIntsIn(seg[k:]); len(ids) > 0 {
					itemID = int(ids[0])
				}
			}
			if k := strings.Index(seg, "rewardnum="); k >= 0 {
				if ids := looseIntsIn(seg[k:]); len(ids) > 0 {
					num = int(ids[0])
				}
			}
			if itemID > 0 && num > 0 {
				return []TaskRewardEntry{{ItemID: int32(itemID), RewardNum: int32(num)}}
			}
			return nil
		}
	}
	return nil
}

// GuildSignTiers 返回签到达成度梯级（只读副本）。
func (m *ConfigManager) GuildSignTiers() []GuildSignTier {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if len(m.guildSignTiers) == 0 {
		return nil
	}
	out := make([]GuildSignTier, len(m.guildSignTiers))
	copy(out, m.guildSignTiers)
	return out
}

// GuildEverydaySignReward 返回每日签到展示奖励（只读副本）。
func (m *ConfigManager) GuildEverydaySignReward() []TaskRewardEntry {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if len(m.guildEverydaySignReward) == 0 {
		return nil
	}
	out := make([]TaskRewardEntry, len(m.guildEverydaySignReward))
	copy(out, m.guildEverydaySignReward)
	return out
}
