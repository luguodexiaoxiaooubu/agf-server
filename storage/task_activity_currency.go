package storage

import "strconv"

// 活动任务 funType=3「收集勾玉/灰羽 N 个」的货币道具 id 白名单。
//
// 真源：server/data/config/EventtaskData_Xls.json 里 funType==3 的全部 280 行，
// 其 parameter[0] 就是活动货币 itemID（末位才是目标数量），去重后共 56 个：
//
//	1043(勾玉) 1045(灰羽) 1047 1049 1051 1100 1103 ... 1491
//
// ItemshowData_Xls 里这些 id 的 type 均为 44（活动货币），与 1001/1002/1009 等
// 主货币、1013..1017 声望、6000xxxx 材料完全不相交。
//
// 为什么写成显式白名单而不是「type==44」：
//   - type 在配表里可被策划改动，且 ItemshowData_Xls 有分片（_1 有 1621 行），
//     运行期反查会把一次道具入库变成一次配表查询，出现在最热的发奖路径上；
//   - 白名单是编译期常量，越界立刻被守护用例抓住（见 t29 用例）；
//   - 活动货币集合随活动批次变化，本表由活动任务表现场生成，可读性最好。
var activityTaskCurrencyItems = map[int32]bool{
	1043: true,
	1045: true,
	1047: true,
	1049: true,
	1051: true,
	1100: true,
	1103: true,
	1104: true,
	1105: true,
	1106: true,
	1108: true,
	1109: true,
	1110: true,
	1112: true,
	1115: true,
	1116: true,
	1118: true,
	1119: true,
	1120: true,
	1122: true,
	1124: true,
	1126: true,
	1128: true,
	1130: true,
	1133: true,
	1135: true,
	1138: true,
	1140: true,
	1146: true,
	1150: true,
	1172: true,
	1180: true,
	1190: true,
	1212: true,
	1242: true,
	1250: true,
	1261: true,
	1280: true,
	1291: true,
	1300: true,
	1311: true,
	1331: true,
	1340: true,
	1351: true,
	1360: true,
	1371: true,
	1380: true,
	1391: true,
	1410: true,
	1421: true,
	1430: true,
	1441: true,
	1450: true,
	1461: true,
	1470: true,
	1491: true,
}

// isActivityTaskCurrency 判断某道具 id 是否是活动任务 funType=3 的收集对象。
func isActivityTaskCurrency(itemID int32) bool {
	return activityTaskCurrencyItems[itemID]
}

// taskCounterCurrencyCollectKey 生成「按活动货币 itemID 分键的累计入库量」计数器键。
//
// t63 复审结论：funType=3 的 280 行里 parameter[0] 是**不同币种**（1043 勾玉 /
// 1045 灰羽 / 1047 / 1049 … 共 56 个，见上方白名单），若只累一个全局
// activity_collect，「收集 1043 N 个」会被「收集 1047」的入库量一起点亮 —— 客户端
// 点亮「领取」而服务端按 parameter[0] 校验失败，比不亮更糟（t22/t27 教训）。
// 故按币种分键，键形如 currency_collect:1047（只由真实入库累加，扣费不倒退）。
func taskCounterCurrencyCollectKey(itemID int32) string {
	return "currency_collect:" + strconv.FormatInt(int64(itemID), 10)
}
