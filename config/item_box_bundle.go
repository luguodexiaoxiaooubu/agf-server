package config

// t236：奖励组（RewardpoolData.rewardPool）的两种发放语义。
//
// 背景：池子本身**不携带**「整套 vs 随机」标记 —— RewardpoolData 的行形态恒为
// {id, rewardPool, type, rewardId, rewardValue, weight, extra}，装箱箱与随机箱长得
// 一模一样（都是 weight=10 的若干行）。语义只写在箱子道具的 Itemshow 描述原文里，
// 因此这里按描述逐条登记。
//
// 整套发放（池里每一行都发，件数 = 各行 rewardValue）：
//   - 60000501-60000510「镀层方舱箱」：描述写「包含 A、B、C、D 各一件」，与池
//     880001-880010 的行数、逐件名字一一对应。例：60000502 → 880002 =
//     [49032001 制式射流枪MK.III, 49032004 制式能源推进器MK.III]，描述原文
//     「包含制式射流枪马克.3与制式能源推进器马克.3各一件」
//     （client_dump/lua/Game/Excel/I18nData_Xls_1.lua:12484）；
//   - 60000512「碳素镀层保险箱」：「包含三种科技秘钥各10个」→ 880012 三行、
//     rewardValue=10 ⇒ 一次开箱得 3×10=30 个（同文件 :12502）。
//
// 保持「加权抽一行」的反例（都已核对描述，绝不能进本表）：
//   - 60000035 初级科研密钥补给箱（usageRules=1）：TestT94ResearchKeySingleBox 锁定为随机抽 1 行；
//   - 60000511「可随机获得一个小队信物」→ 880011 十八行（type=1）；
//   - 60000516/60000517/60000518「尚不清楚里面有哪个系谱的勋章 / 哪个模块的晶片 /
//     谁的信物」→ 全是随机箱（type=1）；
//   - 60000031 中级晶片箱 → 800001 六行（六系随机一颗）。
//
// 全量物品实装扩展（2026-11-18）：
//  1. usageRules=1 中明确「各/全含/家具套」整池全发的 5 个箱子：60000064 / 60000076 /
//     60010004 / 60000801 / 60000805，及原有的 60000501..510, 60000512；
//  2. 其余 usageRules=3 且非 type=3 自选箱的礼包（含 206 个 showType=55 RMBBOX、
//     60000063/60000513/60000626/60010027/60011001..05/93001009/93002009 等）：
//     RewardpoolData 全有效行为 type=2 时均按整池全发（type=1 的 93000062/60000098 等仍走随机）。
var itemBundleBoxes = map[int32]struct{}{
	60000064: {},
	60000076: {},
	60000501: {},
	60000502: {},
	60000503: {},
	60000504: {},
	60000505: {},
	60000506: {},
	60000507: {},
	60000508: {},
	60000509: {},
	60000510: {},
	60000512: {},
	60000801: {},
	60000805: {},
	60010004: {},
}

// ItemBoxGrantsWholePool 报告该道具是否是「整套发放」的箱子（池内每一行都发）。
//
// 未登记且不满足 usageRules==3 && RewardpoolData.type==2 的道具一律返回 false ⇒ 走 RollRewardPool 加权抽一行。
func (m *ConfigManager) ItemBoxGrantsWholePool(itemID int32) bool {
	if m == nil || itemID <= 0 {
		return false
	}
	if _, ok := itemBundleBoxes[itemID]; ok {
		return true
	}
	list, ok := m.GetItemList(itemID)
	if !ok || list == nil || list.Type == 3 || list.UsageRules != 3 || len(list.Rewards) == 0 {
		return false
	}
	hasType2Row := false
	for _, poolID := range []int32(list.Rewards) {
		if poolID <= 0 {
			continue
		}
		rows := m.RewardPoolRows(poolID)
		if len(rows) == 0 {
			return false
		}
		for _, r := range rows {
			if r == nil || r.RewardID <= 0 {
				continue
			}
			if r.Type != 2 {
				return false
			}
			hasType2Row = true
		}
	}
	return hasType2Row
}
