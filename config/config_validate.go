package config

import (
	"fmt"
	"log"
	"sort"
)

// validateEquipLevels 加载期不变量：每个 star 的等级号必须从 0 连续递增。
//
// 客户端 CalcExpLv 按 exp[level] 的下标逐级推进，若等级号有缺口，
// 服务端算出的等级会与客户端预览不一致（且 break 分支会取到 nil）。
// Caller must already hold m.mu (LoadAllConfigs acquires the write lock).
func (m *ConfigManager) validateEquipLevels() error {
	if len(m.equipLevels) == 0 {
		return fmt.Errorf("EquiplevelData_Xls is empty")
	}
	stars := make([]int32, 0, len(m.equipLevels))
	for star := range m.equipLevels {
		stars = append(stars, star)
	}
	sort.Slice(stars, func(i, j int) bool { return stars[i] < stars[j] })
	for _, star := range stars {
		levels := m.equipLevels[star]
		lv := make([]int32, 0, len(levels))
		for k := range levels {
			lv = append(lv, k)
		}
		sort.Slice(lv, func(i, j int) bool { return lv[i] < lv[j] })
		for i, want := range lv {
			if want != int32(i) {
				return fmt.Errorf("EquiplevelData_Xls star=%d: level numbers not contiguous from 0: %v", star, lv)
			}
		}
		if levels[0] == nil || levels[0].Exp <= 0 {
			return fmt.Errorf("EquiplevelData_Xls star=%d: level 0 exp must be > 0", star)
		}
	}
	return nil
}

// validateSubAttrUnlockLevels 加载期不变量（fail-fast）：
// SystemconfigData_Xls[99900118].data2 必须存在、非空且严格递增。
//
// 契约：docs/team/plans/equip-subattr-engine.md A1；G4 阻断项要求删除
// {3,6,10,15} 的代码兜底，配表成为唯一来源。
//
// Caller must already hold m.mu (LoadAllConfigs acquires the write lock).
func (m *ConfigManager) validateSubAttrUnlockLevels() error {
	const id int32 = 99900118
	cfg, ok := m.systemConfigs[id]
	if !ok || cfg == nil {
		return fmt.Errorf("SystemconfigData_Xls missing %d (sub attr unlock levels)", id)
	}
	lv := cfg.Data2Ints()
	if len(lv) == 0 {
		return fmt.Errorf("SystemconfigData_Xls %d.data2 is empty", id)
	}
	prev := int32(0)
	for i, v := range lv {
		if v <= prev {
			return fmt.Errorf("SystemconfigData_Xls %d.data2 not strictly increasing at [%d]: %v", id, i, lv)
		}
		prev = v
	}
	return nil
}

// validateEquipExpDiscount 加载期不变量（fail-fast）：
// SystemconfigData_Xls[99900102].data1 必须存在且 > 0。
//
// 客户端 RefreshCostEquip:913 用 expRatio = data1/100 计算材料装备存量 exp 的
// 贡献；缺失时服务端旧实现返回 0，材料经验被静默归零且无人察觉（审计 N1）。
//
// Caller must already hold m.mu (LoadAllConfigs acquires the write lock).
func (m *ConfigManager) validateEquipExpDiscount() error {
	cfg, ok := m.systemConfigs[sysCfgEquipExpDiscount]
	if !ok || cfg == nil {
		return fmt.Errorf("SystemconfigData_Xls missing %d (equip exp discount)", sysCfgEquipExpDiscount)
	}
	if v := cfg.Data1Int(); v <= 0 {
		return fmt.Errorf("SystemconfigData_Xls %d.data1 = %d, must be > 0 (equip exp discount)",
			sysCfgEquipExpDiscount, v)
	}
	return nil
}

// validateIntensifyCritRates 加载期不变量（fail-fast）：
// SystemconfigData_Xls[99900080].data4 必须存在、非空，且每个元素都是 > 0 的整数。
//
// Caller must already hold m.mu (LoadAllConfigs acquires the write lock).
func (m *ConfigManager) validateIntensifyCritRates() error {
	cfg, ok := m.systemConfigs[sysCfgIntensifyCrit]
	if !ok || cfg == nil {
		return fmt.Errorf("SystemconfigData_Xls missing %d (intensify crit rates)", sysCfgIntensifyCrit)
	}
	rates := m.intensifyCritRatesLocked()
	if len(rates) == 0 {
		return fmt.Errorf("SystemconfigData_Xls %d.data4 is empty or unparsable", sysCfgIntensifyCrit)
	}
	for i, v := range rates {
		if v <= 0 {
			return fmt.Errorf("SystemconfigData_Xls %d.data4[%d] = %d, must be > 0", sysCfgIntensifyCrit, i, v)
		}
	}
	return nil
}

// validateChapters 加载期不变量（fail-fast）：
//  1. ChapterData_Xls 必须非空；
//  2. 每个章节在 SectionData_Xls 里必须至少有一个关卡（chapter->section 引用必须存在）；
//  3. EventquestgroupData_Xls 必须非空，且 EventquestData 的 group 引用必须存在
//     （客户端对分组 4~7 是无守卫访问，脏 id 会直接 nil 索引）。
//
// Caller must already hold m.mu (LoadAllConfigs acquires the write lock).
func (m *ConfigManager) validateChapters() error {
	if len(m.chapters) == 0 {
		return fmt.Errorf("ChapterData_Xls is empty")
	}
	// 注意：这里不能调用 ChapterIDs()/GetChapterSectionIDs() 等公开访问器 ——
	// LoadAllConfigs 已持有写锁，访问器再 RLock 会自死锁（Go 的 RWMutex 不可重入）。
	ids := make([]int32, 0, len(m.chapters))
	for id, ch := range m.chapters {
		if ch != nil {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		if len(m.chapterSections[id]) == 0 {
			return fmt.Errorf("chapter %d has no section in SectionData_Xls", id)
		}
	}
	if len(m.eventQuestGroups) == 0 {
		return fmt.Errorf("EventquestgroupData_Xls is empty")
	}
	// t2：分组的 leves 首关必须真的是本组的一关。客户端 UIExpDungeonsCtrl.InitChapter
	// 用 EventquestgroupData.leves 展开卡片，而 UICopyMainCtrl 用 2005 下发的
	// section 集合算 curChapter；两者错位会让「当前可打关」指到别的组。
	for gid, g := range m.eventQuestGroups {
		if g == nil || len(g.Leves) == 0 {
			continue
		}
		first := g.Leves[0]
		inGroup := false
		for _, id := range m.eventQuestSections[gid] {
			if id == first {
				inGroup = true
				break
			}
		}
		if !inGroup {
			return fmt.Errorf("EventquestgroupData %d leves[0]=%d is not an EventquestData row of that group", gid, first)
		}
	}
	for _, q := range m.eventQuests {
		if q == nil {
			continue
		}
		if _, ok := m.eventQuestGroups[q.EventQuestGroup]; !ok {
			return fmt.Errorf("EventquestData %d references unknown group %d", q.ID, q.EventQuestGroup)
		}
		// t2：资源本进图硬前提 —— 没有 battleId/scene 的行走不到 6001
		// （缺字段时客户端 MapPreLoadControl.lua:540 会拿 nil 直接崩），
		// 也会让 2003 判胜失去真源。宁可加载期起不来，也不要在实机上
		// 表现成「通讯中」挂死。
		if q.BattleID <= 0 || q.Scene <= 0 {
			return fmt.Errorf("EventquestData %d missing battleId/scene (battleId=%d scene=%d); run python tools/rebuild_eventquest_data.py", q.ID, q.BattleID, q.Scene)
		}
		if _, bok := m.battles[q.BattleID]; !bok {
			return fmt.Errorf("EventquestData %d battleId %d not in BattleData_Xls", q.ID, q.BattleID)
		}
	}
	return nil
}

// validateMapData 加载期不变量。Caller must already hold m.mu.
//
// fail-fast（真实数据 100% 成立）：
//  1. 同一 section 内 evtGroup[].point 唯一（客户端按 point 建索引，重复会互相覆盖）；
//  2. 每个 evtGroup[].event 必须存在于 MapeventData（否则客户端取到 nil 事件）；
//  3. COMBAT(type==3) 事件的 eventParam1 必须非空，且 eventParam1[0] 必须是合法 battleId；
//  4. mapEnter != 0（否则客户端没有出生坐标）。
//
// 降级为告警（真实数据不成立，硬 fail 会让服务端起不来）：
//  5. 「mapEnter 出现在 evtGroup[].point 中」：1576/1582 张地图不成立 ——
//     mapEnter 是出生点，事件点是另一套坐标（16100101: mapEnter=201, 事件点=401/601），
//     这条只对序章 16000000 恰好成立；
//  6. 「jumpId > 0 时跳转目标存在」：实测 2 处悬挂（10000121->10000045、
//     10000184->10000171），属策划表历史脏数据，只告警不阻断。
func (m *ConfigManager) validateMapData() error {
	if len(m.mapData) == 0 {
		return fmt.Errorf("MapData_Xls is empty")
	}
	if len(m.mapEvents) == 0 {
		return fmt.Errorf("MapeventData_Xls is empty")
	}
	ids := make([]int32, 0, len(m.mapData))
	for id := range m.mapData {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })

	var enterNotInEvt, danglingJump int
	for _, id := range ids {
		md := m.mapData[id]
		if md == nil {
			continue
		}
		if md.MapEnter == 0 {
			return fmt.Errorf("MapData %d: mapEnter is 0 (no spawn point)", id)
		}
		seenPt := make(map[int32]struct{}, len(md.EvtGroup))
		inEvt := false
		for _, p := range md.EvtGroup {
			if _, dup := seenPt[p.Point]; dup {
				return fmt.Errorf("MapData %d: duplicate evtGroup point %d", id, p.Point)
			}
			seenPt[p.Point] = struct{}{}
			if p.Point == md.MapEnter {
				inEvt = true
			}
			me := m.mapEvents[p.Event]
			if me == nil {
				return fmt.Errorf("MapData %d: evtGroup point %d references unknown event %d", id, p.Point, p.Event)
			}
			if me.Type == MapEventTypeCombat {
				if len(me.EventParam1) == 0 {
					return fmt.Errorf("MapeventData %d (COMBAT at MapData %d point %d): eventParam1 is empty", p.Event, id, p.Point)
				}
				if _, ok := m.battles[me.EventParam1[0]]; !ok {
					return fmt.Errorf("MapeventData %d (COMBAT): eventParam1[0]=%d is not a BattleData id", p.Event, me.EventParam1[0])
				}
			}
		}
		if !inEvt {
			enterNotInEvt++
		}
	}
	for _, me := range m.mapEvents {
		if me == nil || me.JumpID <= 0 {
			continue
		}
		if _, ok := m.mapEvents[me.JumpID]; !ok {
			danglingJump++
		}
	}
	if enterNotInEvt > 0 {
		log.Printf("[CONFIG] MapData: %d/%d maps have mapEnter not present in evtGroup.point (spawn point is a separate coordinate system; only prologue 16000000 coincides)",
			enterNotInEvt, len(m.mapData))
	}
	if danglingJump > 0 {
		log.Printf("[CONFIG] MapeventData: %d events have jumpId pointing to a missing event (legacy dirty rows, not fatal)", danglingJump)
	}
	return nil
}
