package storage

// 自动战斗账号级设置的存档聚合根。
//
// 历史问题（2026-11-04 改造）：目标策略 / 必杀限制 / 技能方案曾各自落在
// data/autobattle_target.json、autobattle_boss_only.json、autobattle_skill.json
// 三个独立 JSON 文件里，每次写入都要 marshal 整张 map 再 tmp+rename；这三份文件
// 不在 storeSnapshot 里，因此既不进账号分片、也不随 SQLite 备份，进程多开或崩溃
// 时会与 kv_docs 里的其它玩家数据不一致（典型症状：回档后技能方案比装备旧）。
//
// 现在统一为 domainAutoBattleConfigs 的一行：dkey=uid，val=本结构 JSON，
// 随 storeSnapshot 全量快照落 SQLite（全局库与账号分片各一份），与其它玩家数据同事务。
//
// 注意：字段都用 omitempty，使「从未写入」的账号在 DB 里不产生空行语义；
// 读取侧一律以缺省值 0/nil 表示「不介入 / 直接释放 / 无方案」，与接线前行为一致。
type AutoBattleConfig struct {
	// BossFilter 目标优先级：0/缺省=不介入，1=优先头目，2=优先傀儡群（6032 AutoConf.bossFilter）。
	BossFilter int32 `json:"boss_filter,omitempty"`
	// BossOnly 必杀限制：0/缺省=直接释放，1=仅对 BOSS 释放（6032 AutoConf.bossOnly）。
	BossOnly int32 `json:"boss_only,omitempty"`
	// SkillPlans 技能方案：tableID -> planID -> change -> 方案（1007 SetAgAutoSkill）。
	// 键里必须带 change（形态），同档不同形态是两套独立方案，见 autobattle_skill.go 文件头。
	SkillPlans map[int32]AutoSkillPlansOfTable `json:"skill_plans,omitempty"`
}

// autoBattleConfigLocked 返回该 uid 的可写设置行（不存在则创建）。
// Caller must hold s.mu（写锁）。
func (s *Store) autoBattleConfigLocked(uid int32) *AutoBattleConfig {
	if s.playerAutoBattleConfigs == nil {
		s.playerAutoBattleConfigs = make(map[int32]*AutoBattleConfig)
	}
	cfg := s.playerAutoBattleConfigs[uid]
	if cfg == nil {
		cfg = &AutoBattleConfig{}
		s.playerAutoBattleConfigs[uid] = cfg
	}
	return cfg
}

// autoBattleConfigOrNilLocked 只读访问该 uid 的设置行（不存在返回 nil）。
// Caller must hold s.mu（读锁即可）。
func (s *Store) autoBattleConfigOrNilLocked(uid int32) *AutoBattleConfig {
	if s.playerAutoBattleConfigs == nil {
		return nil
	}
	return s.playerAutoBattleConfigs[uid]
}
