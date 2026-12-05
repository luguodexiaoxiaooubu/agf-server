package config

import (
	"encoding/json"
	"fmt"
	"path/filepath"
)

// t20 Ninetask 三表族（九宫格新手任务）服务端化。
//
// 真源：client_dump/configs/{NinetaskData,NinetaskgroupData,NinetasklibraryData}_Xls.json
// 移植纪律：逐行零差异（程序化对照脚本 tools/compare_ninetask_tables.py 验证），
// 禁增删改行、禁编造数据。
//
// 字段类型实测（脚本 tools/inspect_ninetask_schema.py）：
//   NinetaskData        360 行: id:int, type:int, funType:int, parameter:str
//   NinetaskgroupData    40 行: id:int, libraryId:int, rewards:str, rewardnum:int
//   NinetasklibraryData  13 行: id:int, sprite:str, icon:str, bg:str, name:str, groupIds:str
// parameter/rewards/groupIds 为 Lua 表序列化字符串（形如 '{4' / '{{itemid=1002' / '{1'），
// Go 侧用 string 承载，不在此处解析（业务 handler 未实现，数据就绪即可）。

// NinetaskConfig 是 NinetaskData_Xls 单行（九宫格任务条件）。
//
// 【t77：JSON 只有 4 列，其余由 ninetask_lua.go 从原始 Lua 补齐】
//
//	JSON 导出   : {id,type,funType,parameter:"{4"}   ← parameter 被截断成首整数
//	Lua 原始    : {parameter={4,30}, rewards={{itemid=1002,rewardnum=1}}, page=10}
//
// Params/TaskRewards/Page 三个字段**不参与 JSON 反序列化**（无 json tag 对应列），
// 只由 EnrichNinetaskFromLua 填充。全零/空表示「Lua 没找到，保持缺省」，
// 调用方必须按 fail-open 处理（保留 JSON 语义），不得据此编造目标次数或奖励。
type NinetaskConfig struct {
	ID         int32        `json:"id"`
	Type       int32        `json:"type"`
	FunType    int32        `json:"funType"`
	Parameter  LooseIntList `json:"parameter"`
	Desc       string       `json:"desc"`
	Icon       string       `json:"icon"`
	JumpType   int32        `json:"jumpType"`
	JumpParam  int32        `json:"jumpParam"`
	JumpParam2 int32        `json:"jumpParam2"`

	// Params 是 parameter={...} 的完整整数序列（如 [4,30]）。
	// 无损 JSON 下直接由 Parameter 填充，旧 JSON 下由 EnrichNinetaskFromLua 补齐。
	Params LooseIntList `json:"-"`
	// TaskRewards 是单条任务自身的奖励。
	// 8008 领奖发它；为空表示该行不可确定，调用方拒绝发奖而不是发空。
	TaskRewards []TaskRewardEntry `json:"rewards"`
	// Page 是客户端跳转页 id（0 = 无跳转，客户端隐藏 GoBtn）。
	Page int32 `json:"page"`
}

// UnmarshalJSON 同时兼容无损数组/对象 JSON 与旧截断字符串 JSON。
func (c *NinetaskConfig) UnmarshalJSON(b []byte) error {
	var raw struct {
		ID         int32          `json:"id"`
		Type       int32          `json:"type"`
		FunType    int32          `json:"funType"`
		Parameter  LooseIntList   `json:"parameter"`
		Desc       string         `json:"desc"`
		Icon       string         `json:"icon"`
		JumpType   int32          `json:"jumpType"`
		JumpParam  int32          `json:"jumpParam"`
		JumpParam2 int32          `json:"jumpParam2"`
		Rewards    MailRewardList `json:"rewards"`
		Page       int32          `json:"page"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	var params LooseIntList
	if len(raw.Parameter) > 0 {
		params = append(LooseIntList(nil), raw.Parameter...)
	}
	*c = NinetaskConfig{
		ID:          raw.ID,
		Type:        raw.Type,
		FunType:     raw.FunType,
		Parameter:   raw.Parameter,
		Desc:        raw.Desc,
		Icon:        raw.Icon,
		JumpType:    raw.JumpType,
		JumpParam:   raw.JumpParam,
		JumpParam2:  raw.JumpParam2,
		Params:      params,
		TaskRewards: []TaskRewardEntry(raw.Rewards),
		Page:        raw.Page,
	}
	return nil
}

// NinetaskGroupConfig 是 NinetaskgroupData_Xls 单行（任务组奖励）。
type NinetaskGroupConfig struct {
	ID        int32          `json:"id"`
	LibraryID int32          `json:"libraryId"`
	Rewards   MailRewardList `json:"rewards"`
	RewardNum int32          `json:"rewardnum"`
	TaskIDs   LooseIntList   `json:"taskIds"`
}

// UnmarshalJSON 兼容无损 JSON（rewards 为数组、无顶层 rewardnum）与旧截断 JSON。
func (c *NinetaskGroupConfig) UnmarshalJSON(b []byte) error {
	type rawGroup NinetaskGroupConfig
	var r rawGroup
	if err := json.Unmarshal(b, &r); err != nil {
		return err
	}
	if r.RewardNum == 0 && len(r.Rewards) > 0 && r.Rewards[0].RewardNum > 0 {
		r.RewardNum = r.Rewards[0].RewardNum
	}
	*c = NinetaskGroupConfig(r)
	return nil
}

// NinetaskLibraryConfig 是 NinetasklibraryData_Xls 单行（九宫格页库）。
type NinetaskLibraryConfig struct {
	ID       int32        `json:"id"`
	Sprite   string       `json:"sprite"`
	Icon     string       `json:"icon"`
	Bg       string       `json:"bg"`
	Name     string       `json:"name"`
	GroupIds LooseIntList `json:"groupIds"`
}

func (m *ConfigManager) loadNinetaskTablesLocked(actualDir string) error {
	var tasks map[int32]*NinetaskConfig
	if err := loadJSONMap(filepath.Join(actualDir, "NinetaskData_Xls.json"), &tasks); err != nil {
		return fmt.Errorf("failed to load NinetaskData: %w", err)
	}
	var groups map[int32]*NinetaskGroupConfig
	if err := loadJSONMap(filepath.Join(actualDir, "NinetaskgroupData_Xls.json"), &groups); err != nil {
		return fmt.Errorf("failed to load NinetaskgroupData: %w", err)
	}
	var libs map[int32]*NinetaskLibraryConfig
	if err := loadJSONMap(filepath.Join(actualDir, "NinetasklibraryData_Xls.json"), &libs); err != nil {
		return fmt.Errorf("failed to load NinetasklibraryData: %w", err)
	}
	m.ninetasks = tasks
	m.ninetaskGroups = groups
	m.ninetaskLibrarys = libs
	return nil
}

// GetNinetask 返回九宫格任务条件行。
func (m *ConfigManager) GetNinetask(id int32) (*NinetaskConfig, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	c, ok := m.ninetasks[id]
	return c, ok
}

// GetNinetaskGroup 返回九宫格任务组行。
func (m *ConfigManager) GetNinetaskGroup(id int32) (*NinetaskGroupConfig, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	c, ok := m.ninetaskGroups[id]
	return c, ok
}

// GetNinetaskLibrary 返回九宫格页库行。
func (m *ConfigManager) GetNinetaskLibrary(id int32) (*NinetaskLibraryConfig, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	c, ok := m.ninetaskLibrarys[id]
	return c, ok
}
