package config

// 序章试用队的布局来自 SectionData_Xls 16000000.exConfigure。
// 真机 UITeamInfoCtrl.RefreshAGList() 把每 4 个槽位当作一场战斗的
// 4 人编队，0 表示空位；服务端必须与这个口径一致，不能另写一份硬编码。
const (
	PrologueSectionID    int32 = 16000000
	PrologueBattleSlots  int32 = 4
	PrologueFirstBattle  int32 = 23000101
	PrologueSecondBattle int32 = 23000201
)

var prologueFallbackTrialIDs = map[int32][]int32{
	PrologueFirstBattle:  {100000101, 100001101},
	PrologueSecondBattle: {100009801, 100004801, 100000101, 100009001},
}

// PrologueTrialCustomIDsFromExConfigure 从 exConfigure 中取指定 battleID 的试用队。
//
// 公式：每 PrologueBattleSlots 个槽位是一场战斗；23000101 取第 0 行，23000201 取
// 第 1 行，其余 battleID 保持首战口径（历史测试把任意 battleID 传给序章引擎）。
// id<=0 是空位；同一行内重复 ID 保留。返回值总是新切片，调用方不能改到配表缓存。
func PrologueTrialCustomIDsFromExConfigure(exConfigure []int32, battleID int32) ([]int32, bool) {
	row := int32(0)
	if battleID == PrologueSecondBattle {
		row = 1
	}
	start := row * PrologueBattleSlots
	end := start + PrologueBattleSlots
	if int(start) >= len(exConfigure) {
		return nil, false
	}
	if int(end) > len(exConfigure) {
		end = int32(len(exConfigure))
	}
	ids := make([]int32, 0, end-start)
	for _, id := range exConfigure[start:end] {
		if id > 0 {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil, false
	}
	return ids, true
}

// PrologueTrialCustomIDs 从服务端实际加载的 SectionData 读取序章试用队。
// ok=false 表示配表行/对应战斗槽位不可用，调用方使用历史回退值。
func (m *ConfigManager) PrologueTrialCustomIDs(sectionID int32, battleID int32) ([]int32, bool) {
	if m == nil {
		return nil, false
	}
	section, found := m.GetSection(sectionID)
	if !found || section == nil {
		return nil, false
	}
	return PrologueTrialCustomIDsFromExConfigure(section.ExConfigure, battleID)
}

// PrologueTrialCustomIDsWithFallback 是协议层和战斗引擎共用的单一入口。
// 缺配表时保留旧硬编码，避免启动早期/损坏配表让整条序章链路失效。
func PrologueTrialCustomIDsWithFallback(sectionID int32, battleID int32) []int32 {
	if ids, ok := GetConfigManager().PrologueTrialCustomIDs(sectionID, battleID); ok {
		return ids
	}
	rowBattle := PrologueFirstBattle
	if battleID == PrologueSecondBattle {
		rowBattle = PrologueSecondBattle
	}
	fallback := prologueFallbackTrialIDs[rowBattle]
	return append([]int32(nil), fallback...)
}
