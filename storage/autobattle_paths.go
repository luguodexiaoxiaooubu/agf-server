package storage

import "sync"

// 旧版 JSON 玩家状态文件（autobattle_*.json）的路径常量与单测路径覆盖。
//
// 2026-11-04「全面换代」后的现状：玩家状态只存在于 SQLite 存档
// （players 域的 AutobattlePref 三态 + auto_battle_configs 域的 BossFilter/BossOnly/SkillPlans），
// 运行期**不再读写**这些 JSON，也不再兼容旧文件/旧库。
//
// 保留下面的常量与 Set*PathForTest / *PathForTest 仅为兼容既有单测的调用形状：
// 它们只记录一个字符串，不触发任何文件 IO；真正的测试隔离靠 SetSnapshotPathForTest 切库。
const (
	legacyAutoBattlePrefFile     = "autobattle_pref.json"
	legacyAutoBattleTargetFile   = "autobattle_target.json"
	legacyAutoBattleBossOnlyFile = "autobattle_boss_only.json"
	legacyAutoBattleSkillFile    = "autobattle_skill.json"
)

var (
	abLegacyMu sync.RWMutex
	// abLegacyOverrides 是单测的路径覆盖表（键 = 上面的文件名），只用于 *PathForTest 回读。
	abLegacyOverrides = map[string]string{}
)

// abLegacyPath 返回旧文件名义路径：单测覆盖优先，否则落到 data 目录。
// 该路径只用于 *PathForTest 的返回值，不会被任何读写路径使用。
func abLegacyPath(name string) string {
	abLegacyMu.RLock()
	p := abLegacyOverrides[name]
	abLegacyMu.RUnlock()
	if p != "" {
		return p
	}
	return serverDataFile(name)
}

// setLegacyPathOverride 设置/清除（path==""）单测的名义路径覆盖。
func setLegacyPathOverride(name, path string) {
	abLegacyMu.Lock()
	defer abLegacyMu.Unlock()
	if path == "" {
		delete(abLegacyOverrides, name)
		return
	}
	abLegacyOverrides[name] = path
}
