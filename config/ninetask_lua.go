// t77 九宫格任务配表：从原始 Lua 补齐被导出管线丢弃的列。
//
// 【为什么必须补】server/data/config/NinetaskData_Xls.json 只有 4 列
// (id/type/funType/parameter)，且 parameter 被截断成只剩第一个整数：
//
//	Lua 原始   : ["100011"]={id=100011,type=1,funType=8,parameter={4,30},
//	              rewards={{itemid=1002,rewardnum=1}},desc="NineTask_desc_100011",page=10,...}
//	JSON 导出  : {"id":100011,"type":1,"funType":8,"parameter":"{4"}
//
// 后果有三个，都不是「实现没写完」而是**数据缺失**：
//
//  1. taskProgressMaxOf 取 parameter 末位当目标次数，截断后末位变成目标对象 id，
//     于是 100013「风魔忍强化至30级」的 maxSchedule = 10000043、
//     100016「阿尔弗斯1升至4星」= 10080029 —— 客户端渲染成 0/10000043，永远不可能达成；
//  2. 每条任务自己的 rewards 丢失，8008 领奖只能按「无奖励」处理；
//  3. desc 丢失，服务端无法反查文案自检。
//
// 【真源优先级】AGENTS.md §3：真机 Lua (work/device_lua_all) > 客户端导出
// (client_dump/configs_lua)。两个目录下都有同一份 NinetaskData_Xls.lua。
//
// 【fail-open 纪律】找不到 Lua 或该行解析失败时**保留 JSON 原值**，绝不臆造参数；
// 宁可 maxSchedule 维持现状，也不编一个假目标次数。
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// nineTaskLuaRowPrefix 匹配一行任务定义的开头：["100011"]={id=100011,
var nineTaskLuaRowPrefix = regexp.MustCompile(`^\["(\d+)"\]=\{`)

// nineTaskLuaParam 抓 parameter={4,30} 里的整数串。
var nineTaskLuaParam = regexp.MustCompile(`parameter=\{([^}]*)\}`)

// nineTaskLuaRewards 抓 rewards={{itemid=1002,rewardnum=1},...}（只取第一段）。
var nineTaskLuaRewards = regexp.MustCompile(`rewards=\{\{itemid=(\d+),rewardnum=(\d+)\}`)

// nineTaskLuaPage 抓 page=N。
var nineTaskLuaPage = regexp.MustCompile(`page=(\d+)`)

// nineTaskLuaType 抓 type=N。
var nineTaskLuaType = regexp.MustCompile(`type=(\d+)`)

// nineTaskLuaFunType 抓 funType=N。
var nineTaskLuaFunType = regexp.MustCompile(`funType=(\d+)`)

// NinetaskLuaCandidates 返回 NinetaskData_Xls.lua 的候选路径。
//
// 服务端一般在 server/ 下启动，测试在 server/tests、server/config 下运行，
// 故覆盖 0~3 层上级目录；也允许 AGF_NINETASK_LUA 显式指定。
func NinetaskLuaCandidates() []string {
	if p := strings.TrimSpace(os.Getenv("AGF_NINETASK_LUA")); p != "" {
		return []string{p}
	}
	roots := []string{"", "..", "../..", "../../.."}
	out := standaloneLuaCandidates("", "NinetaskData_Xls.lua")
	for _, r := range roots {
		out = append(out, filepath.Join(r, "work/device_lua_all/NinetaskData_Xls.lua"))
	}
	for _, r := range roots {
		out = append(out, filepath.Join(r, "client_dump/configs_lua/NinetaskData_Xls.lua"))
	}
	return out
}

// loadNinetaskLuaFile 解析一份 NinetaskData_Xls.lua，返回 id -> 补齐行。
//
// 逐行解析（该表每行一条任务，无跨行记录），任何解析不出的行直接跳过 ——
// 调用方据此保留 JSON 原值。
func loadNinetaskLuaFile(path string) (map[int32]NinetaskConfig, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	out := make(map[int32]NinetaskConfig, 384)
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		idm := nineTaskLuaRowPrefix.FindStringSubmatch(line)
		if len(idm) < 2 {
			continue
		}
		id64, err := strconv.ParseInt(idm[1], 10, 32)
		if err != nil || id64 <= 0 {
			continue
		}
		id := int32(id64)
		row := NinetaskConfig{ID: id}
		if m := nineTaskLuaType.FindStringSubmatch(line); len(m) == 2 {
			if v, err := strconv.ParseInt(m[1], 10, 32); err == nil {
				row.Type = int32(v)
			}
		}
		if m := nineTaskLuaFunType.FindStringSubmatch(line); len(m) == 2 {
			if v, err := strconv.ParseInt(m[1], 10, 32); err == nil {
				row.FunType = int32(v)
			}
		}
		if m := nineTaskLuaParam.FindStringSubmatch(line); len(m) == 2 {
			var params LooseIntList
			for _, tok := range strings.Split(m[1], ",") {
				tok = strings.TrimSpace(tok)
				if tok == "" {
					continue
				}
				if v, err := strconv.ParseInt(tok, 10, 32); err == nil {
					params = append(params, int32(v))
				}
			}
			row.Params = params
		}
		if m := nineTaskLuaRewards.FindStringSubmatch(line); len(m) == 3 {
			itemID, e1 := strconv.ParseInt(m[1], 10, 32)
			num, e2 := strconv.ParseInt(m[2], 10, 32)
			if e1 == nil && e2 == nil && itemID > 0 && num > 0 {
				row.TaskRewards = []TaskRewardEntry{{ItemID: int32(itemID), RewardNum: int32(num)}}
			}
		}
		if m := nineTaskLuaPage.FindStringSubmatch(line); len(m) == 2 {
			if v, err := strconv.ParseInt(m[1], 10, 32); err == nil {
				row.Page = int32(v)
			}
		}
		if row.FunType == 0 {
			continue
		}
		out[id] = row
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("NinetaskData_Xls.lua 未解析出任何任务行: %s", path)
	}
	return out, nil
}

func (m *ConfigManager) enrichNinetaskFromLuaLocked() (int32, string) {
	var rows map[int32]NinetaskConfig
	var src string
	for _, p := range NinetaskLuaCandidates() {
		st, err := os.Stat(p)
		if err != nil || st.IsDir() {
			continue
		}
		parsed, perr := loadNinetaskLuaFile(p)
		if perr != nil || len(parsed) == 0 {
			continue
		}
		rows = parsed
		src = p
		break
	}
	if len(rows) == 0 {
		return 0, ""
	}
	var filled int32
	for id, enriched := range rows {
		cur := m.ninetasks[id]
		if cur == nil {
			continue
		}
		if len(enriched.Params) > 0 {
			cur.Params = enriched.Params
		}
		if len(enriched.TaskRewards) > 0 {
			cur.TaskRewards = enriched.TaskRewards
		}
		if enriched.Page > 0 {
			cur.Page = enriched.Page
		}
		filled++
	}
	return filled, src
}
