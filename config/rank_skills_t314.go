package config

// t314：AgrankData 的 RANK 技能引用（extra1="skill" + extraNum1 列表）——**配置解析缺口**的补口。
//
// 【缺口事实（t316 已证实，本文件按此实现）】
//   - 原始 Lua `work/device_lua_all/AgrankData_Xls.lua`（sha256 4AD77FA3…2A17）1284 行里
//     extra1="skill" 共 60 行，每行载荷是 `extraNum1={技能id,...}`，`showSkillId` 只是同族的
//     展示用 id（t316 §1 #1/#2）。
//   - 服务端导出 `server/data/config/AgrankData_Xls.json` 把 extraNum1 数组导出成**被截断的字符串**
//     （1284/1284，例如 `"{15000402"`），extra1 列存在但 loader 从未读取 ⇒ 这是 **config parse
//     缺口**，不是「原文没有规则」，也不是采样遗漏（t316 §1 #3）。
//   - 因为 JSON 里数组元素已丢失，无法在 loader 内恢复，只能以原始 Lua 为生产者逐行导出本表
//     （生成器 tools/gen_rank_skills_t314.py，勿手改数值）。
//
// 【消费口径：只做查询/展示，不做战斗槽位替换】
//   - 客户端对 extra1=="skill" 的唯一消费是展示层：
//     UISPAGRankUpgradeCtrl.GetAGRankSkillByRank(agTableId, rankLv)（work/device_lua_all/
//     UISPAGRankUpgradeCtrl.lua:220-230）在 rankData[i].extra1=="skill" 时取 rankData[i].showSkillId；
//     RefreshRankList(:232-275) 用它渲染图标与详情。
//   - 数值/战斗侧完全不消费该列表：AGDataManager.lua:861 把 CONST.AG_ATTR.SKILL 映射为 0，
//     extraNum1 只在 extra1==BUFF 分支作为 buff id 使用（t316 §1 #5）。
//   - ⇒「RANK 技能是否替换战斗技能槽」属 **original_unknown**。本文件**不提供**任何战斗装配函数，
//     也不得被 combat/game 的建技能路径调用；Effect 侧实现须等 owner 裁定后另立任务。
//
// 【本表能回答什么】
//   - RankSkills(agID, rankLv)：复刻客户端查询语义（第 i 个 rank 行若是 skill 行则给出 showSkillId，
//     否则该位为 0），供 SP 面板/后续协议字段使用。
//   - RankSkillRefs(agID, rankLv)：给出 extraNum1 真实引用列表（当前无消费方，登记为可查事实）。

// RankSkillRow 是 AgrankData 中一条 extra1="skill" 行（原始 Lua 逐行导出）。
type RankSkillRow struct {
	RowID int32   // AgrankData 主键
	AGID  int32   // ArmorgirlData 主键（SP 角色映射的唯一锚点：AgrankData.agId）
	Num   int32   // 该行的 rank 档位（AgrankData.num）
	Refs  []int32 // extraNum1 真实技能 id 列表（原始载荷；当前无战斗消费者）
	Show  int32   // showSkillId（展示用，客户端 GetAGRankSkillByRank 取的字段）
}

// rankSkillRows 由 tools/gen_rank_skills_t314.py 从原始 Lua 导出（60 行，勿手改）。
var rankSkillRows = [...]RankSkillRow{
	{RowID: 19, AGID: 10000004, Num: 1, Refs: []int32{15000402, 15000405}, Show: 15000415},
	{RowID: 20, AGID: 10000004, Num: 2, Refs: []int32{15000405, 15000406}, Show: 15000416},
	{RowID: 21, AGID: 10000004, Num: 3, Refs: []int32{15000406, 15000407}, Show: 15000417},
	{RowID: 22, AGID: 10000004, Num: 4, Refs: []int32{15000407, 15000408}, Show: 15000418},
	{RowID: 23, AGID: 10000004, Num: 5, Refs: []int32{15000408, 15000409}, Show: 15000419},
	{RowID: 24, AGID: 10000004, Num: 6, Refs: []int32{15000409, 15000410}, Show: 15000420},
	{RowID: 49, AGID: 10000009, Num: 1, Refs: []int32{15000902, 15000905}, Show: 15000915},
	{RowID: 50, AGID: 10000009, Num: 2, Refs: []int32{15000905, 15000906}, Show: 15000916},
	{RowID: 51, AGID: 10000009, Num: 3, Refs: []int32{15000906, 15000907}, Show: 15000917},
	{RowID: 52, AGID: 10000009, Num: 4, Refs: []int32{15000903, 15000908}, Show: 15000918},
	{RowID: 53, AGID: 10000009, Num: 5, Refs: []int32{15000907, 15000909}, Show: 15000919},
	{RowID: 54, AGID: 10000009, Num: 6, Refs: []int32{15000908, 15000910}, Show: 15000920},
	{RowID: 1099, AGID: 10000185, Num: 1, Refs: []int32{15018503, 15018505}, Show: 15018515},
	{RowID: 1100, AGID: 10000185, Num: 2, Refs: []int32{15018502, 15018506}, Show: 15018516},
	{RowID: 1101, AGID: 10000185, Num: 3, Refs: []int32{15018505, 15018507}, Show: 15018517},
	{RowID: 1102, AGID: 10000185, Num: 4, Refs: []int32{15018507, 15018508}, Show: 15018518},
	{RowID: 1103, AGID: 10000185, Num: 5, Refs: []int32{15018506, 15018509}, Show: 15018519},
	{RowID: 1104, AGID: 10000185, Num: 6, Refs: []int32{15018509, 15018510}, Show: 15018520},
	{RowID: 1135, AGID: 10000191, Num: 1, Refs: []int32{15019102, 15019105}, Show: 15019115},
	{RowID: 1136, AGID: 10000191, Num: 2, Refs: []int32{15019103, 15019106}, Show: 15019116},
	{RowID: 1137, AGID: 10000191, Num: 3, Refs: []int32{15019105, 15019107}, Show: 15019117},
	{RowID: 1138, AGID: 10000191, Num: 4, Refs: []int32{15019107, 15019108}, Show: 15019118},
	{RowID: 1139, AGID: 10000191, Num: 5, Refs: []int32{15019108, 15019109}, Show: 15019119},
	{RowID: 1140, AGID: 10000191, Num: 6, Refs: []int32{15019106, 15019110}, Show: 15019120},
	{RowID: 1142, AGID: 10000192, Num: 2, Refs: []int32{15019202, 15019205}, Show: 15019205},
	{RowID: 1144, AGID: 10000192, Num: 4, Refs: []int32{15019205, 15019206}, Show: 15019206},
	{RowID: 1147, AGID: 10000193, Num: 1, Refs: []int32{15019302, 15019305}, Show: 15019315},
	{RowID: 1148, AGID: 10000193, Num: 2, Refs: []int32{15019305, 15019306}, Show: 15019316},
	{RowID: 1149, AGID: 10000193, Num: 3, Refs: []int32{15019306, 15019307}, Show: 15019317},
	{RowID: 1150, AGID: 10000193, Num: 4, Refs: []int32{15019307, 15019308}, Show: 15019318},
	{RowID: 1151, AGID: 10000193, Num: 5, Refs: []int32{15019308, 15019309}, Show: 15019319},
	{RowID: 1152, AGID: 10000193, Num: 6, Refs: []int32{15019309, 15019310}, Show: 15019320},
	{RowID: 1171, AGID: 10000197, Num: 1, Refs: []int32{15019702, 15019705}, Show: 15019715},
	{RowID: 1172, AGID: 10000197, Num: 2, Refs: []int32{15019703, 15019706}, Show: 15019716},
	{RowID: 1173, AGID: 10000197, Num: 3, Refs: []int32{15019706, 15019707}, Show: 15019717},
	{RowID: 1174, AGID: 10000197, Num: 4, Refs: []int32{15019705, 15019708}, Show: 15019718},
	{RowID: 1175, AGID: 10000197, Num: 5, Refs: []int32{15019707, 15019709}, Show: 15019719},
	{RowID: 1176, AGID: 10000197, Num: 6, Refs: []int32{15019708, 15019710}, Show: 15019720},
	{RowID: 1178, AGID: 10000198, Num: 2, Refs: []int32{15019803, 15019805}, Show: 15019805},
	{RowID: 1180, AGID: 10000198, Num: 4, Refs: []int32{15019805, 15019806}, Show: 15019806},
	{RowID: 1197, AGID: 10000201, Num: 3, Refs: []int32{15020102, 15020105}, Show: 15020105},
	{RowID: 1200, AGID: 10000201, Num: 6, Refs: []int32{15020105, 15020106}, Show: 15020106},
	{RowID: 1279, AGID: 10000215, Num: 1, Refs: []int32{15021502, 15021505}, Show: 15021515},
	{RowID: 1280, AGID: 10000215, Num: 2, Refs: []int32{15021503, 15021506}, Show: 15021516},
	{RowID: 1281, AGID: 10000215, Num: 3, Refs: []int32{15021506, 15021507}, Show: 15021517},
	{RowID: 1282, AGID: 10000215, Num: 4, Refs: []int32{15021505, 15021508}, Show: 15021518},
	{RowID: 1283, AGID: 10000215, Num: 5, Refs: []int32{15021507, 15021509}, Show: 15021519},
	{RowID: 1284, AGID: 10000215, Num: 6, Refs: []int32{15021508, 15021510}, Show: 15021520},
	{RowID: 1287, AGID: 10000216, Num: 3, Refs: []int32{15021602, 15021615}, Show: 15021615},
	{RowID: 1290, AGID: 10000216, Num: 6, Refs: []int32{15021615, 15021616}, Show: 15021616},
	{RowID: 1293, AGID: 10000217, Num: 3, Refs: []int32{15021703, 15021705}, Show: 15021705},
	{RowID: 1295, AGID: 10000217, Num: 5, Refs: []int32{15021705, 15021706}, Show: 15021706},
	{RowID: 1305, AGID: 10000219, Num: 3, Refs: []int32{15021902, 15021905}, Show: 15021905},
	{RowID: 1307, AGID: 10000219, Num: 5, Refs: []int32{15021905, 15021906}, Show: 15021906},
	{RowID: 1311, AGID: 10000220, Num: 3, Refs: []int32{15022003, 15022005}, Show: 15022005},
	{RowID: 1313, AGID: 10000220, Num: 5, Refs: []int32{15022005, 15022006}, Show: 15022006},
	{RowID: 1317, AGID: 10000221, Num: 3, Refs: []int32{15022102, 15022105}, Show: 15022105},
	{RowID: 1319, AGID: 10000221, Num: 5, Refs: []int32{15022105, 15022106}, Show: 15022106},
	{RowID: 1322, AGID: 10000222, Num: 2, Refs: []int32{15022202, 15022205}, Show: 15022205},
	{RowID: 1324, AGID: 10000222, Num: 4, Refs: []int32{15022205, 15022206}, Show: 15022206},
}

// RankSkillProducerOrigin 返回生产者原文与哈希，以及 A/B 观测分组计数（供报告/台账引用）。
// A = showSkillId 恰为 extraNum1 末尾元素（18 行，链式族）；B = showSkillId 是第三个 id（42 行）。
func RankSkillProducerOrigin() (source, sha256 string, rows, aRows, bRows int) {
	return "work/device_lua_all/AgrankData_Xls.lua",
		"4AD77FA3D4E4C119A56F4BA61A28BF349CF1BBAB65DCFE68E5BDB167E6627A17",
		len(rankSkillRows), 18, 42
}

// RankSkillRowsFor 返回某战姬的全部 RANK 技能行（按 Num 升序）；无行返回 nil。
func RankSkillRowsFor(agID int32) []RankSkillRow {
	var out []RankSkillRow
	for _, r := range rankSkillRows {
		if r.AGID == agID {
			out = append(out, r)
		}
	}
	return out
}

// RankSkillMaxRank 是客户端公开的 rank 上限（面板文案覆盖 0..6：
// work/device_lua_all/UISPAGRankUpgradeCtrl.lua:360-363）。按战姬的真实上限由
// AGDataManager 的 m_AGRankData[agId] 行数决定（gate 侧为 game.rankMaxFor）。
// 本表只含 extra1="skill" 的行，不知道每只战姬的 rank 行数，故以此常量作公开上限：
// rankLv > RankSkillMaxRank 时按上限截断，尾部不补假数据。
const RankSkillMaxRank int32 = 6

// RankSkills 按 **Num 下标对齐** 给出某战姬的 RANK 技能展示视图（t332 / F324-1 修正）。
//
// 证据链：
//   - AGDataManager.lua:116-122 用 m_AGRankData[v.agId][v.num] = v 建索引 ⇒ rankData[i] 就是
//     num == i 的那一行；UISPAGRankUpgradeCtrl.RefreshRankList（:258-275）用 i=1..6 与之对齐。
//   - GetAGRankSkillByRank（:220-230）写作 table.insert(prop, i, rankData[i].showSkillId)：
//     在 skill 行不连续的族（198 的 num=2/4、216 的 num=3/6、220 的 num=3/5、222 的 num=2/4）
//     会对稀疏位置做越界 insert；标准 Lua 的 table.insert 在 pos > #prop+1 处报
//     position out of bounds ⇒ 客户端在稀疏族上的真实运行行为未被证据覆盖（unknown）。
//
// 本函数因此只实现「下标对齐」这一可证意图（等价于 RefreshRankList 的 i ↔ num 对齐），不做压缩：
//   - 返回切片下标 p（0 起）对应 num = p+1；
//   - 该 num 是 skill 行 ⇒ 给 showSkillId；否则给 0（保留空位，不压缩、不前移）；
//   - 长度 = min(rankLv, RankSkillMaxRank)；rankLv<=0 或该战姬无 skill 行 ⇒ nil。
//     例：10000198（skill 行 num=2,4）RankSkills(198,1) == [0]，不含 num=2 的技能。
//
// 只用于展示/查询，不参与战斗技能槽解析（见 combat/rank_assembly_unknown_t314_test.go）。
//
// 【F337-3 命名】第二个参数是**槽位数**，不是客户端 0 基的 serverData.rank：
// 等价于客户端 m_SelectNum = serverData.rank + 1（UISPAGRankUpgradeCtrl.lua:202-218；
// AGDataManager.lua:1383 用 ag.serverData.rank 做 0 基比较）。参数名取 slotCount，
// 调用方传 serverData.rank 会差一格（off-by-one），必须显式 +1。
func RankSkills(agID int32, slotCount int32) []int32 {
	if slotCount <= 0 {
		return nil
	}
	rows := RankSkillRowsFor(agID)
	if len(rows) == 0 {
		return nil
	}
	n := slotCount
	if n > RankSkillMaxRank {
		n = RankSkillMaxRank
	}
	out := make([]int32, n)
	for _, r := range rows {
		if r.Num >= 1 && r.Num <= n {
			out[r.Num-1] = r.Show
		}
	}
	return out
}

// RankSkillRefs 返回某战姬截至 rankLv 的 extraNum1 真实引用（去重、保持出现顺序）。
//
// 与 RankSkills 的口径差别（t332 / F324-2）：
//   - Refs 是 extraNum1 的原义载荷（这一档引用了哪些技能），可能同时包含 base 与 next；
//   - Show 是 showSkillId（面板展示 id），B 组 42 行里它是 refs 之外的第三个 id；
//   - 二者都不是战斗技能槽依据，也不等于台账 owner：owner 判据见 CELL90_RANK_STATUS_T314.csv
//     的 owner_criteria 列（仅当某 id 只以 extraNum1 引用出现、且从不作 showSkillId 时才记该族 agId）。
//
// 该列表当前没有任何战斗/数值消费者（t316 §1 #5），仅作可查询事实。
func RankSkillRefs(agID int32, rankLv int32) []int32 {
	if rankLv <= 0 {
		return nil
	}
	var out []int32
	seen := make(map[int32]bool)
	for _, r := range RankSkillRowsFor(agID) {
		if r.Num > rankLv {
			continue
		}
		for _, id := range r.Refs {
			if id > 0 && !seen[id] {
				seen[id] = true
				out = append(out, id)
			}
		}
	}
	return out
}

// SPRankSkillSteps 返回 SP 战姬（ArmorgirlData.spAG == 1）从 rank 1..rankLv 逐阶的
// extraNum1 技能替换链 [fromSkillID, toSkillID]（按 num 升序）。
//
// 证据依据：
//   - 客户端 UIAGInfo_InfoTabCtrl.lua:2070 / AGDataManager.lua:618 / UIAutoCombatCtrl.lua:594 /
//     UISkillUpgradeCtrl.lua:328 全部直接消费 ArmorGirl.Skills，从不按 rank 在客户端动态替换；
//   - DataManager.lua:1976-1987 (4015) / 1932-1945 (4001) / 1947-1960 (4036) / 3556-3568 (4028)
//     以服务端推送的 ArmorGirlInfo.skills 作为技能权威；
//   - 只对 spAG == 1 且目标技能存在于 SkilloverviewData_Xls 的行生效（7 名 SP 角色共 42 个 05..10 技能全部有效；
//     非 SP 角色保持不消费 RankSkills/RankSkillRefs，兼容 rank_assembly_unknown_t314_test）。
func SPRankSkillSteps(agID, rankLv int32) [][2]int32 {
	if rankLv <= 0 {
		return nil
	}
	cfg := GetConfigManager()
	if cfg == nil {
		return nil
	}
	agCfg, ok := cfg.GetArmorGirl(agID)
	if !ok || agCfg == nil || agCfg.SpAG != 1 {
		return nil
	}
	return rankSkillStepsForCfg(cfg, agID, rankLv)
}

// AllRankSkillSteps 返回任意战姬（含 SP 与带合法 RankSkillData 的非 SP 角色，如 #201/#217/#219/#221）
// 从 rank 1..rankLv 逐阶的有效技能替换链 [fromSkillID, toSkillID]（目标技能必须真实存在于 SkilloverviewData）。
//
// #26（Batch 6A / B6-T2 方案 A1）：生产已无调用——原唯一越界消费点
// combat/squad_engine.go BuildTrialUnitSpec 已统一改走 SPRankSkillSteps（与全仓其余
// 6 处装配/持久化同口径，仅 spAG==1）。保留本函数仅作原始引用查询；非 SP 不做替换，
// 否则 4028 反向链（ReverseSPRankSkillSteps 对非 SP 返回 nil）会让技能永久卡在变体 id。
func AllRankSkillSteps(agID, rankLv int32) [][2]int32 {
	if rankLv <= 0 {
		return nil
	}
	cfg := GetConfigManager()
	if cfg == nil {
		return nil
	}
	return rankSkillStepsForCfg(cfg, agID, rankLv)
}

func rankSkillStepsForCfg(cfg *ConfigManager, agID, rankLv int32) [][2]int32 {
	rows := RankSkillRowsFor(agID)
	if len(rows) == 0 {
		return nil
	}
	// 按 Num 升序提取（rankSkillRows 原表同 agId 已按 num 升序，此处防御性排序）
	sorted := make([]RankSkillRow, 0, len(rows))
	for _, r := range rows {
		if r.Num > 0 && r.Num <= rankLv && len(r.Refs) >= 2 {
			sorted = append(sorted, r)
		}
	}
	for i := 1; i < len(sorted); i++ {
		for j := i; j > 0 && sorted[j-1].Num > sorted[j].Num; j-- {
			sorted[j-1], sorted[j] = sorted[j], sorted[j-1]
		}
	}
	var steps [][2]int32
	for _, r := range sorted {
		fromID, toID := r.Refs[0], r.Refs[1]
		if fromID <= 0 || toID <= 0 {
			continue
		}
		if _, ok := cfg.GetSkillOverview(toID); !ok {
			continue
		}
		steps = append(steps, [2]int32{fromID, toID})
	}
	return steps
}

// ReverseSPRankSkillSteps 返回 SP 战姬从 fromRank 降回 toRank（如 4028/4029 重置到 0）的
// 逆序还原链 [toSkillID, fromSkillID]（按 num 降序）。
func ReverseSPRankSkillSteps(agID, fromRank, toRank int32) [][2]int32 {
	if fromRank <= toRank || toRank < 0 {
		return nil
	}
	forward := SPRankSkillSteps(agID, fromRank)
	if len(forward) == 0 {
		return nil
	}
	keepCount := len(SPRankSkillSteps(agID, toRank))
	if keepCount >= len(forward) {
		return nil
	}
	diff := forward[keepCount:]
	out := make([][2]int32, 0, len(diff))
	for i := len(diff) - 1; i >= 0; i-- {
		out = append(out, [2]int32{diff[i][1], diff[i][0]})
	}
	return out
}
