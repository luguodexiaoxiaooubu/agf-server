package config

import (
	"fmt"
	"log"
	"sort"
	"strconv"
	"strings"
	"sync"

	"server/model"
)

func (m *ConfigManager) GetArmorGirl(id int32) (*ArmorGirlConfig, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	cfg, ok := m.armorGirls[id]
	return cfg, ok
}

func (m *ConfigManager) GetCustomMadeAG(id int32) (*CustomMadeAGConfig, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	cfg, ok := m.customMadeAG[id]
	return cfg, ok
}

// GetCustomMadeAGList 按 id 列表批量取 CustommadeagData_Xls（跳过<=0；任一正id缺失或结果为空则返回 false）。
func (m *ConfigManager) GetCustomMadeAGList(ids []int32) ([]*CustomMadeAGConfig, bool) {
	if len(ids) == 0 {
		return nil, false
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]*CustomMadeAGConfig, 0, len(ids))
	for _, id := range ids {
		if id <= 0 {
			continue
		}
		cfg, ok := m.customMadeAG[id]
		if !ok || cfg == nil {
			return nil, false
		}
		out = append(out, cfg)
	}
	if len(out) == 0 {
		return nil, false
	}
	return out, true
}

// SectionTrialCustomIDs 返回 sectionType==3 体验关的试用战姬 CustommadeagData id 列表（保序、过滤<=0）。
// 仅对 SectionData / TimeeventsectionData 的 sectionType==3 有效；序章（sectionType==4）请用 PrologueTrialCustomIDs。
func (m *ConfigManager) SectionTrialCustomIDs(sectionID int32) ([]int32, bool) {
	sec, ok := m.GetSection(sectionID)
	if !ok || sec == nil || sec.SectionType != 3 || len(sec.ExConfigure) == 0 {
		return nil, false
	}
	out := make([]int32, 0, len(sec.ExConfigure))
	for _, id := range sec.ExConfigure {
		if id > 0 {
			out = append(out, id)
		}
	}
	if len(out) == 0 {
		return nil, false
	}
	return out, true
}

// IsTrialSection 判断关卡是否为 sectionType==3 且配置了有效 exConfigure 试用编队的体验关。
func (m *ConfigManager) IsTrialSection(sectionID int32) bool {
	ids, ok := m.SectionTrialCustomIDs(sectionID)
	return ok && len(ids) > 0
}

func (m *ConfigManager) GetCustomMadeBattle(id int32) (*CustomMadeBattleConfig, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	cfg, ok := m.customMadeBattle[id]
	return cfg, ok
}

// GetEquipLevel 取某星级某强化等级的经验/消耗行。
// ok=false 表示该 (star, level) 不在配表中（调用方必须报错，不可臆造）。
func (m *ConfigManager) GetEquipLevel(star, level int32) (*EquipLevelConfig, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	levels, ok := m.equipLevels[star]
	if !ok {
		return nil, false
	}
	row, ok := levels[level]
	return row, ok
}

// GetEquipLevelStarLevels 返回某星级下的全部等级号（升序）。
func (m *ConfigManager) GetEquipLevelStarLevels(star int32) []int32 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	levels, ok := m.equipLevels[star]
	if !ok {
		return nil
	}
	out := make([]int32, 0, len(levels))
	for lv := range levels {
		out = append(out, lv)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// GetIntensifyStone 按物品 id 取强化石配置。
func (m *ConfigManager) GetIntensifyStone(id int32) (*IntensifyStoneConfig, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	cfg, ok := m.intensifyStones[id]
	return cfg, ok
}

// 4006 装备强化用到的 SystemconfigData_Xls 主键。
const (
	// sysCfgEquipExpDiscount：装备提供经验折扣比例（data1 = 50）。
	sysCfgEquipExpDiscount int32 = 99900102
	// sysCfgIntensifyCrit：装备强化暴击档位（data4 = {"100","100","100"}）。
	sysCfgIntensifyCrit int32 = 99900080
)

// IntensifyCritRates 返回 4006 回包 rare 的合法取值域（99900080.data4）。
//
// 客户端 UIEquipIntensifyCtrl.lua:938 用 m_ExpCrit[msg.rare] 查暴击档位：
// rare 不在本集合内 -> m_ExpCrit[rare] == nil -> nil > 1 Lua 运行时错误（C4）。
func (m *ConfigManager) IntensifyCritRates() []int32 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.intensifyCritRatesLocked()
}

// intensifyCritRatesLocked 是 IntensifyCritRates 的无锁实现，供加载期校验复用。
// Caller must already hold m.mu.
func (m *ConfigManager) intensifyCritRatesLocked() []int32 {
	cfg, ok := m.systemConfigs[sysCfgIntensifyCrit]
	if !ok || cfg == nil {
		return nil
	}
	strs := cfg.Data4Strings()
	if len(strs) == 0 {
		return nil
	}
	out := make([]int32, 0, len(strs))
	for _, s := range strs {
		v, err := strconv.Atoi(s)
		if err != nil {
			continue
		}
		out = append(out, int32(v))
	}
	return out
}

// IntensifyCritRate 返回服务端应当下发的 rare 值（99900080.data4 的尾元素）。
//
// 客户端建表是 for i = 1, #data4 do m_ExpCrit[tonumber(data4[i])] = i end，
// 重复键由后者覆盖，因此尾元素正是客户端解析出的最高档位；当前配置三项
// 全为 "100"，尾元素 == 100，与历史行为逐位一致。
// ok=false 表示配表缺失（加载期 validateIntensifyCritRates 已 fail-fast）。
func (m *ConfigManager) IntensifyCritRate() (int32, bool) {
	rates := m.IntensifyCritRates()
	if len(rates) == 0 {
		return 0, false
	}
	return rates[len(rates)-1], true
}

// HasItemShow 报告 id 是否存在于 ItemshowData_Xls。
//
// loaded=false 表示该表未加载（可选校验源缺失）：调用方不得据此判断"不可显示"，
// 只能跳过校验。loaded=true 且 exists=false 才是真正的"客户端显示不出来"。
func (m *ConfigManager) HasItemShow(id int32) (exists bool, loaded bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.itemShowIDs == nil {
		return false, false
	}
	return m.itemShowIDs[id], true
}

// EquipDisplayIssue 是一件"客户端显示不出来"的装备及其原因。
type EquipDisplayIssue struct {
	EquipID int32
	TableID int32
	Msg     string
}

// EquipDisplayIssues 返回每件装备的显示问题（每件最多一条，顺序同入参）。
//
// 三处数据源都查，合并成一条文案（历史问题：同一件坏装备会分别从
// EquiplistData 与 ItemshowData 各打一行，日志里看起来像两件装备）：
//  1. tableId 不在 EquiplistData_Xls：客户端 EquipData.lua:211-216 整条丢弃；
//  2. tableId 不在 ItemshowData_Xls：EquipData.lua:229-234 取空 return false；
//  3. suitId 不在 EquipsuitData_Xls（t25）：客户端 Utility.FilterEquip
//     （Common/Utility.lua:13095）直接取
//     EquipsuitData_Xls.GetExcelData(suitId).displayOrder，没有 nil 守卫，
//     一件坏装备会同时炸 5 个界面（仓库 UIBackpackCtrl:506 / 装备背包
//     UIEquipBagCtrl:417 / 更换 UIEquipChangeCtrl:462 / DIY
//     UIAGInfo_EquipDIYCtrl:1954 / 多倍挂机结算 UIMultipleOnHookEndCtrl:551），
//     且仓库面板 isopen 置位后无法复位 → 永久打不开。
//
// (1)(2) 让已穿戴装备的 GetEquipById 返回 nil（AGDataManager.lua:1461 崩）。
//
// Itemshow/Equipsuit 未加载时跳过对应检查，绝不因"无从判断"而误报。
// 【纯查询：不记日志、不过滤】，发射列表不受影响。
func (m *ConfigManager) EquipDisplayIssues(equips []*model.PlayerEquip) []EquipDisplayIssue {
	m.mu.RLock()
	defer m.mu.RUnlock()
	itemShow := m.itemShowIDs
	equipSuits := m.equipSuits

	var out []EquipDisplayIssue
	for _, e := range equips {
		if e == nil || e.ID == 0 {
			continue
		}
		var reasons []string
		// suitBroken 单独记一个标志：suit 非法与「表里查不到」是两种后果，
		// 不能共用同一句尾话（t26-F1）。
		suitBroken := false
		if _, ok := m.equips[e.TableID]; !ok {
			reasons = append(reasons, "不在 EquiplistData_Xls")
		}
		if itemShow != nil && !itemShow[e.TableID] {
			reasons = append(reasons, "不在 ItemshowData_Xls")
		}
		if equipSuits != nil {
			if _, ok := equipSuits[e.SuitID]; !ok {
				suitBroken = true
				reasons = append(reasons, fmt.Sprintf("suitId=%d 不在 EquipsuitData_Xls", e.SuitID))
			}
		}
		if len(reasons) == 0 {
			continue
		}
		// t26-F1：尾句按后果分流。
		//   - suit 非法：不是「静默丢弃」而是**崩溃** —— 客户端
		//     Utility.FilterEquip（client_dump/lua/Common/Utility.lua:13095）直接写
		//     EquipsuitData_Xls.GetExcelData(data.equip.suitId).displayOrder，
		//     查不到即对 nil 取字段，背包筛选一打开就报错（档案见 t24/t25）。
		//   - 其余（Equiplist / Itemshow 缺行）：客户端只是丢弃该条，不崩。
		// 两种后果混用同一句尾话会把排障引向错误方向（原实现即如此）。
		tail := "客户端会静默丢弃该装备（若已穿戴则 GetEquipById 返回 nil）"
		if suitBroken {
			tail = "suit 非法时客户端 FilterEquip 会崩溃（见 t24/t25 档案）"
		}
		out = append(out, EquipDisplayIssue{
			EquipID: e.ID,
			TableID: e.TableID,
			Msg: fmt.Sprintf("equip id=%d tableId=%d %s：%s",
				e.ID, e.TableID, strings.Join(reasons, " 且 "), tail),
		})
	}
	return out
}

// EquipDisplayWarnings 是 EquipDisplayIssues 的文案视图（保留给既有调用/用例）。
func (m *ConfigManager) EquipDisplayWarnings(equips []*model.PlayerEquip) []string {
	issues := m.EquipDisplayIssues(equips)
	if len(issues) == 0 {
		return nil
	}
	out := make([]string, 0, len(issues))
	for _, it := range issues {
		out = append(out, it.Msg)
	}
	return out
}

// equipWarnKey 是告警去重键：【(uid, equipID)】。
//
// 不能只用 equipID：装备没有全局 id 分配器，掉落器若按玩家各自从 1 递增，
// B 玩家的 id=1 会被 A 玩家先报过而"吞掉"。
type equipWarnKey struct {
	UID     int32
	EquipID int32
}

// equipWarned 按 (uid, equipID) 去重：同一玩家的同一件坏装备只报一次，
// 不论它从 10002、4001 还是 squad 的 WornEquipIDs 被重复扫到。
var equipWarned sync.Map // map[equipWarnKey]struct{}

// LogEquipDisplayIssues 按 equipID 去重后逐条记日志，返回本次实际记录条数。
//
// 去重键是【equipID】而不是调用点：squad 每只战姬都会调一次 WornEquipIDs，
// 按调用点去重会刷屏；按装备去重才是"这件装备只值得报一次"。
func (m *ConfigManager) LogEquipDisplayIssues(uid int32, tag string, equips []*model.PlayerEquip) int {
	issues := m.EquipDisplayIssues(equips)
	logged := 0
	for _, it := range issues {
		key := equipWarnKey{UID: uid, EquipID: it.EquipID}
		if _, seen := equipWarned.LoadOrStore(key, struct{}{}); seen {
			continue
		}
		log.Printf("%s %s", tag, it.Msg)
		logged++
	}
	return logged
}
