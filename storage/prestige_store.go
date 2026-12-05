package storage

// t13 声望族存档（8001 TaskListPush 的 RENOWN 真源）。
//
// 【为什么声望要单独入档，而不是当普通道具放背包】
// 客户端 PrestigeDataManager.lua:11-15 的 PrestigeData:InitData 只读
//   {renownId -> id, num, level}
// 并把它们存进 mPrestigeInfo[renownId]；UIMissionCtrl.lua:661-700 的声望条
// 只从 mPrestigeInfo 取值，不存在时打「声望信息不存在」并整块跳过。
// 而任务奖励里的 1013..1017 在 TaskData_Xls 里是声望条目（ItemshowData 的
// type=17），客户端 Utility.GetItemCount 对 ITEM_TYPE.PRESTIGE 走
// PrestigeDataManager.GetTypeNum(item.id) —— 也就是说这些「道具」的持有量
// 就是声望累计值，不能落进普通背包（否则任务页签声望条永远为 0）。
//
// 【等级不信任客户端，由服务端按配表反推】
// PrestigeData_Xls 每类 12 级，upgradeNeed 是「升到下一级」的门槛，
// 满级行为 -1。config.PrestigeLevelFor 已实现同一套逐级减算法，
// 因此 AddPrestige 每次变更都调用它重算 level，避免存档里的 level 与 num 脱节。

import (
	"time"

	"server/config"
	"server/model"
	"server/pb"
)

// prestigeLevelFor 用配表把累计值换算成 (level, 当前级内进度)。
//
// 配表缺失时退化为 (1, num)：宁可显示 1 级，也不能把 nil 传出去。
func prestigeLevelFor(itemID, num int32) (int32, int32) {
	cfg := config.GetConfigManager()
	if cfg == nil {
		return 1, num
	}
	return cfg.PrestigeLevelFor(itemID, num)
}

// normalizePrestigeLocked 把一条声望记录按配表重算等级（调用方持写锁）。
func normalizePrestigeLocked(p *model.PlayerPrestige) {
	if p == nil {
		return
	}
	level, _ := prestigeLevelFor(p.ItemID, p.Num)
	if level > 0 {
		p.Level = level
	}
}

// PrestigeSnapshot 返回玩家 5 类声望的值拷贝（按 itemID 升序）。
//
// 老存档没有声望域时返回「按配表播种的 1 级全 0」而不是空切片：
// 客户端 UIMainCtrl 与 UIMissionCtrl 都假定 5 个 tab 的声望条目齐全，
// 缺条目会让页签的声望条整块不渲染。ok=false 表示无该玩家。
func (s *Store) PrestigeSnapshot(uid int32) ([]*model.PlayerPrestige, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, found := s.players[uid]; !found {
		return nil, false
	}
	seeded := s.ensurePrestigeLocked(uid)
	out := make([]*model.PlayerPrestige, 0, len(seeded))
	for _, p := range seeded {
		if p == nil {
			continue
		}
		cp := *p
		out = append(out, &cp)
	}
	sortPrestige(out)
	return out, true
}

// ensurePrestigeLocked 惰性按 PrestigeData_Xls 的 itemID 集合播种声望（调用方持写锁）。
func (s *Store) ensurePrestigeLocked(uid int32) map[int32]*model.PlayerPrestige {
	if s.playerPrestiges == nil {
		s.playerPrestiges = make(map[int32]map[int32]*model.PlayerPrestige)
	}
	bucket := s.playerPrestiges[uid]
	if bucket == nil {
		bucket = make(map[int32]*model.PlayerPrestige)
		s.playerPrestiges[uid] = bucket
	}
	cfg := config.GetConfigManager()
	if cfg != nil {
		for _, itemID := range cfg.PrestigeItemIDs() {
			if itemID <= 0 {
				continue
			}
			if bucket[itemID] == nil {
				level, _ := prestigeLevelFor(itemID, 0)
				bucket[itemID] = &model.PlayerPrestige{ItemID: itemID, Num: 0, Level: level}
			}
		}
	}
	for _, p := range bucket {
		normalizePrestigeLocked(p)
	}
	s.syncPlayerPowerBonusLocked(uid)
	return bucket
}

// AddPrestige 累加某类声望并返回变更后的拷贝（ok=false 表示无该玩家）。
//
// 只累加不扣减：客户端没有任何扣除声望的入口（PrestigeData_Xls 只用于
// 升级判定），因此接口不提供负向操作，避免误减。delta<=0 原样返回当前值。
func (s *Store) AddPrestige(uid, itemID, delta int32) (*model.PlayerPrestige, bool) {
	if itemID <= 0 {
		return nil, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, found := s.players[uid]; !found {
		return nil, false
	}
	bucket := s.ensurePrestigeLocked(uid)
	p := bucket[itemID]
	if p == nil {
		// 配表里没有该 itemID（例如未来新增声望类）：仍然建档，level 走兜底。
		level, _ := prestigeLevelFor(itemID, 0)
		p = &model.PlayerPrestige{ItemID: itemID, Level: level}
		bucket[itemID] = p
	}
	if delta > 0 {
		p.Num += delta
		p.Time = pb.NextSyncUpdateTimeMS()
		normalizePrestigeLocked(p)
		s.syncPlayerPowerBonusLocked(uid)
		if itemID == config.PrestigeItemPowerLimit {
			syncPowerAnchorAfterLevelChangeLocked(s.players[uid], time.Now().Unix())
		}
		s.savePlayerLocked(uid)
	}
	cp := *p
	return &cp, true
}

// AddPrestigeLocked 是 AddPrestige 的持锁版，供任务领取在同一把锁内完成
// 「标记已领 + 发奖 + 累加声望」三步（调用方持写锁，本函数不 saveLocked）。
func (s *Store) addPrestigeLocked(uid, itemID, delta int32) *model.PlayerPrestige {
	if itemID <= 0 {
		return nil
	}
	if _, found := s.players[uid]; !found {
		return nil
	}
	bucket := s.ensurePrestigeLocked(uid)
	p := bucket[itemID]
	if p == nil {
		level, _ := prestigeLevelFor(itemID, 0)
		p = &model.PlayerPrestige{ItemID: itemID, Level: level}
		bucket[itemID] = p
	}
	if delta <= 0 {
		cp := *p
		return &cp
	}
	p.Num += delta
	p.Time = pb.NextSyncUpdateTimeMS()
	normalizePrestigeLocked(p)
	s.syncPlayerPowerBonusLocked(uid)
	if itemID == config.PrestigeItemPowerLimit {
		syncPowerAnchorAfterLevelChangeLocked(s.players[uid], time.Now().Unix())
	}
	cp := *p
	return &cp
}

// prestigeLevelLocked 读取指定声望条目的有效等级（1..12），可在 RLock/Lock 下调用。
func (s *Store) prestigeLevelLocked(uid, itemID int32) int32 {
	if s == nil || uid <= 0 || itemID <= 0 {
		return 1
	}
	bucket := s.playerPrestiges[uid]
	if bucket == nil {
		return 1
	}
	p := bucket[itemID]
	if p == nil {
		return 1
	}
	level, _ := prestigeLevelFor(itemID, p.Num)
	if level > 0 {
		return level
	}
	if p.Level > 0 {
		return p.Level
	}
	return 1
}

// prestigeBuffBpsLocked 读取指定声望的万分比增益值（可在 RLock/Lock 下调用）。
func (s *Store) prestigeBuffBpsLocked(uid, itemID int32) int32 {
	if s == nil || uid <= 0 {
		return 0
	}
	cfg := config.GetConfigManager()
	if cfg == nil {
		return 0
	}
	return cfg.PrestigeBuffBonusBps(itemID, s.prestigeLevelLocked(uid, itemID))
}

// prestigePowerLimitBonusLocked 读取 1015 声望等级提供的能源上限增量（+0..+20）。
func (s *Store) prestigePowerLimitBonusLocked(uid int32) int32 {
	if s == nil || uid <= 0 {
		return 0
	}
	cfg := config.GetConfigManager()
	if cfg == nil {
		return 0
	}
	return cfg.PrestigePowerLimitBonus(s.prestigeLevelLocked(uid, config.PrestigeItemPowerLimit))
}

// syncPlayerPowerBonusLocked 把玩家当前 1015 声望提供的体力上限增量同步到内存中 Player.PowerLimitBonus（调用方持写锁）。
func (s *Store) syncPlayerPowerBonusLocked(uid int32) {
	if s == nil || uid <= 0 {
		return
	}
	if p := s.players[uid]; p != nil {
		p.PowerLimitBonus = s.prestigePowerLimitBonusLocked(uid)
	}
}

// EquipIntensifyPrestigeBonus 返回装备强化相关的两项声望增益（万分比）：
// expBonusBps 来自 1017（+1%..+10%），extraProbBps 来自 1013（+0.5%..+5%）。
func (s *Store) EquipIntensifyPrestigeBonus(uid int32) (expBonusBps int32, extraProbBps int32) {
	if s == nil || uid <= 0 {
		return 0, 0
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.prestigeBuffBpsLocked(uid, config.PrestigeItemEquipExp),
		s.prestigeBuffBpsLocked(uid, config.PrestigeItemEquipCritProb)
}

// applyPrestigePercentBonus 把 val 按万分比 bonusBps 放大（向下取整，非正数原样返回）。
func applyPrestigePercentBonus(val, bonusBps int32) int32 {
	if val <= 0 || bonusBps <= 0 {
		return val
	}
	return val + int32(int64(val)*int64(bonusBps)/10000)
}

// IsPrestigeItem 报告某道具 id 是否是声望条目（1013..1017）。
//
// 8002 发奖时用它分流：声望条目不走 addItemLockedNoSave（背包），
// 而是进声望域，否则客户端拿不到 num 变化。
func (s *Store) IsPrestigeItem(itemID int32) bool {
	cfg := config.GetConfigManager()
	if cfg == nil {
		return false
	}
	levels := cfg.PrestigeLevelsForItem(itemID)
	return len(levels) > 0
}

// sortPrestige 按 itemID 升序（就地）。
func sortPrestige(list []*model.PlayerPrestige) {
	for i := 1; i < len(list); i++ {
		for j := i; j > 0 && list[j-1].ItemID > list[j].ItemID; j-- {
			list[j-1], list[j] = list[j], list[j-1]
		}
	}
}
