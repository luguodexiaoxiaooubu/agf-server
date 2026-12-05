package storage

import "time"

// CurrencySnapshot 在持读锁状态下一次性拷贝玩家的四种货币。
//
// 返回未导出标量而不是 *model.Player，调用方拿到的是值拷贝，不会踩到
// 「指针已返回、字段随后被并发改写」的撕裂读。ok=false 表示该 uid 不存在。
// 体力（1009）使用无副作用纯投影计算当前自然恢复后的余额。
func (s *Store) CurrencySnapshot(uid int32) (gold int64, diamond, vdiamond, power int32, ok bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p, found := s.players[uid]
	if !found || p == nil {
		return 0, 0, 0, 0, false
	}
	projPower, _ := projectPlayerPowerWithBonus(p, s.prestigePowerLimitBonusLocked(uid), time.Now().Unix())
	return p.Gold, p.Diamond, p.VDiamond, projPower, true
}

// PowerSnapshot 在持读锁状态下返回当前时刻投影结算后的体力值与恢复锚点（秒，恒 > 0）。
// ok=false 表示该 uid 不存在。
func (s *Store) PowerSnapshot(uid int32) (power int32, powerTime int32, ok bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p, found := s.players[uid]
	if !found || p == nil {
		return 0, 0, false
	}
	projPower, projTime := projectPlayerPowerWithBonus(p, s.prestigePowerLimitBonusLocked(uid), time.Now().Unix())
	return projPower, projTime, true
}

// PlayerLevelExpSnapshot 在持读锁状态下拷贝指挥官等级与经验（t228）。
//
// 10011 的 levelInfo 段（field 1）唯一数据源：客户端 playerLevelExp 只在登录
// 与 10011 下发时更新（PlayerDataManager.lua:140 / DataManager.lua:1048），
// 所以每次结算改完经验都要用它重算一帧，否则客户端等级永远停在登录值。
func (s *Store) PlayerLevelExpSnapshot(uid int32) (level, curExp, maxExp int32, ok bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p, found := s.players[uid]
	if !found || p == nil {
		return 0, 0, 0, false
	}
	level, curExp, maxExp = resolvePlayerLevelExpForRead(p)
	return level, curExp, maxExp, true
}
