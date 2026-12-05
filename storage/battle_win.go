package storage

import "server/config"

// LedgerResolvedDualBattleType 在 MaterialData 与 CounterfeitcopiesData 同号时
// （目前仅 10110），用本进程最近一次 6019 清场账本的 battleId 反推玩法类型：
// 23920110 -> 3（数据采集），23910110 -> 4（目标歼灭）。
//
// 用途：2003 在没有可信会话类型（旧直连/冷启动）时，先按真实战斗账本归属定类型，
// 再进入判胜与记账，避免 type=0 同时命中两张表的记账分支。非双表同号、无账本或
// battleId 与两张表都对不上时返回 0（调用方保留历史兜底语义，不猜）。
func (s *Store) LedgerResolvedDualBattleType(uid, sectionID int32) int32 {
	if s == nil {
		return 0
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.dualBattleTypeFromLedgerLocked(uid, sectionID)
}

// dualBattleTypeFromLedgerLocked 是 LedgerResolvedDualBattleType 的持锁实现。
// Caller must hold s.mu（读锁或写锁）。
func (s *Store) dualBattleTypeFromLedgerLocked(uid, sectionID int32) int32 {
	if sectionID <= 0 {
		return 0
	}
	cfg := config.GetConfigManager()
	if cfg == nil {
		return 0
	}
	mat, mok := cfg.GetMaterialCopy(sectionID)
	cf, cok := cfg.GetCounterfeitCopy(sectionID)
	if !mok || !cok || mat == nil || cf == nil || mat.BattleID <= 0 || cf.BattleID <= 0 {
		return 0
	}
	bySec := s.lastWonBattle[uid]
	if bySec == nil {
		return 0
	}
	switch bySec[sectionID] {
	case mat.BattleID:
		return BattleTypeMaterial
	case cf.BattleID:
		return BattleTypeCounterfeit
	}
	return 0
}

// RecordSectionBattleWin 记录一次经 6021 确认的战斗胜利（内存态，不进存档）。
// battleID 是战斗胜利发生时的 BattleData id（与 FinalBattleForSection 同口径）。
func (s *Store) RecordSectionBattleWin(uid, sectionID, battleID int32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	bySec, ok := s.lastWonBattle[uid]
	if !ok {
		bySec = make(map[int32]int32)
		s.lastWonBattle[uid] = bySec
	}
	bySec[sectionID] = battleID
}

// LastWonBattle 取本进程内该 (uid, section) 最近一次 6021 胜利的 battleID。
// ok=false 表示进程内无记录（重启后、或该关从未在战斗里赢过），调用方应放行。
func (s *Store) LastWonBattle(uid, sectionID int32) (battleID int32, ok bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	bySec, ok := s.lastWonBattle[uid]
	if !ok {
		return 0, false
	}
	battleID, ok = bySec[sectionID]
	return battleID, ok
}

// HasWonBattle 判断该 (uid, section) 最近一次胜利是否就是 battleID。
//
// 【与「已胜集合」的区别 —— 以及为什么服务端刻意不引入跨会话已胜集合】
// lastWonBattle 只保存每关的**最后一胜**，问不出「更早的某一波打过没」。
// 曾考虑把它扩成 uid -> section -> battleID 集合，供 nextBattleAfterClear
// 排除已胜波次，但那样会引入两个真实故障：
//
//  1. 关卡允许重复刷。上一轮通关留下的胜场（例如 1-1 的 23010102）若参与
//     「下一场是否已打过」的判定，重刷第一场时就会被判成「已打过」直接收口，
//     1-1 的第二场永远打不到 —— 回归比要修的 bug 更严重。
//  2. store 是按 *Store 实例隔离的，而胜场集合若退化成包级 map，多测试库
//     （各自建库、uid 都从 1 开始）之间会串味，单测随机失败。
//
// 所以「本会话已打过哪些战」这一判断改由连接态 tcpConnState.foughtBattles
// 承担（见 network/tcp_server.go 的 markFought/hasFought），会话一换即清零，
// 天然满足「重刷照常、乱序回跳必拦」。本函数只作**观测**用途：
// 例如 6021 收口时记一条「本次是重复挑战已胜场次」的日志。
func (s *Store) HasWonBattle(uid, sectionID, battleID int32) bool {
	last, ok := s.LastWonBattle(uid, sectionID)
	return ok && last == battleID
}

// ConsumeLastWonBattle 原子读取并核销 (uid, sectionID) 最近一次战斗胜利记录，防止同一场胜利重放结算。
func (s *Store) ConsumeLastWonBattle(uid, sectionID int32) (battleID int32, ok bool) {
	return s.ConsumeLastWonBattleIf(uid, sectionID, nil)
}

// ConsumeLastWonBattleIf 在写锁内校验并原子核销 (uid, sectionID) 最近一次战斗胜利记录。
// 当 accept 非 nil 且返回 false 时保留记录并返回 (0, false)。
func (s *Store) ConsumeLastWonBattleIf(uid, sectionID int32, accept func(battleID int32) bool) (battleID int32, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	bySec, exists := s.lastWonBattle[uid]
	if !exists {
		return 0, false
	}
	battleID, exists = bySec[sectionID]
	if !exists {
		return 0, false
	}
	if accept != nil && !accept(battleID) {
		return 0, false
	}
	delete(bySec, sectionID)
	if len(bySec) == 0 {
		delete(s.lastWonBattle, uid)
	}
	return battleID, true
}
