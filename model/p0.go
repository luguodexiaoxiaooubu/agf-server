package model

// ============================================================================
// t24 P0 协议批需要的存档结构（道具背包 / 任务进度 / 邮件 / 图鉴）。
//
// 设计约束：
//   1. 这三类数据此前在服务端**完全不存在**（Store 只有货币、战姬、装备、
//      强化石与关卡进度），而 3002/10022/11002/8002/10017 都需要它们；
//   2. 一律用「扁平结构 + 显式 updateTime 字符串」：客户端
//      ItemDataManager.SetItemFromPushData（ItemDataManager.lua:62-100）用
//      tonumber(updateTime) > lastUpdateTime 做新鲜度门，缺字段会直接
//      LuaException，相等则静默丢弃；
//   3. 不引入 pb 依赖：model 包不 import pb（存档 JSON 必须与协议解耦）。
// ============================================================================

// PlayerItem 是一件道具的存档实例（背包）。
type PlayerItem struct {
	ID         int32  `json:"id"`
	Count      int32  `json:"count"`
	UpdateTime string `json:"update_time"`
}

// PlayerTaskProgress 是一条任务的进度（8002 GetTaskReward）。
//
// State 语义对齐客户端 MissionDataManager：0 进行中 / 1 可领 / 2 已领。
// Day 是 funType=27（每日定时补给）任务的「所属自然日」（local，YYYY-MM-DD）。
//
// 只有 funType=27 会写它：客户端 CheckMission（work/effective_lua/
// MissionDataManager.lua:48-104）按 parameter 的小时窗判定 state，窗口过去后
// 需要「次日重新开放」；服务端用 Day 与 todayStr 比对来惰性重置进度
// （见 storage.RefreshDailyTaskWindowsLocked，t25）。其它 funType 的任务
// 不受 Day 影响（保持空串），避免给 519 行任务全量加日期语义。
type PlayerTaskProgress struct {
	TaskID int32  `json:"task_id"`
	Cur    int32  `json:"cur"`
	Max    int32  `json:"max"`
	State  int32  `json:"state"`
	Type   int32  `json:"type"`
	Time   string `json:"time"`
	Day    string `json:"day"`
}

// 任务状态常量（与客户端 UIMissionCtrl 的红点判定一致）。
const (
	TaskStateDoing   int32 = 0
	TaskStateCanGet  int32 = 1
	TaskStateClaimed int32 = 2
)

// PlayerMail 是一封邮件的存档实例（11002 领取 / 11006 删除）。
//
// Status：0 未领 / 1 已领（客户端 MailDataManager.GetRewardCallBack 置 1）。
// Title/Content/From 只用于动态 GM 邮件，最终投影为 MailInfo.params；
// Time 是绝对 Unix 过期秒，Start 是创建秒。旧邮件三字段为空，保持原有语义。
type PlayerMail struct {
	ID      int32         `json:"id"`
	Type    int32         `json:"type"`
	MailID  int32         `json:"mail_id"`
	Time    int32         `json:"time"`
	Status  int32         `json:"status"`
	Start   int32         `json:"start"`
	Receive int32         `json:"receive"`
	Rewards []*PlayerItem `json:"rewards"`
	Title   string        `json:"title,omitempty"`
	Content string        `json:"content,omitempty"`
	From    string        `json:"from,omitempty"`
}

// PlayerMailTypeGM 是 GM 动态邮件的 MailInfo.type。
const PlayerMailTypeGM int32 = 1

// PlayerHandbookGroup 是一条图鉴解锁记录（10017 拉取 / 10121 解锁）。
type PlayerHandbookGroup struct {
	ID   int32 `json:"id"`
	Time int32 `json:"time"`
}

// PlayerSignRecord 是一条签到领取记录（CmdID 12000 Sign）。
//
// 键口径（见 storage/sign_store.go 的 signRecordKey）：
//   - SignID = SigninData_Xls 主键（1=每日签到 28 档 / 2=七日签到 7 档 /
//     3=七日签到二 7 档），对应客户端 ActivityManager.UpdateConfig 里按
//     SigninData_Xls[id].model 归档的 SEVEN(1)/THIRTY(2) 两个页签；
//   - Day = 该组内的档位序号（1..N），即 SigninrewardData_Xls 里 sign_id 相同
//     的那批行按 id 升序后的位次；
//   - Time = 领取时刻（毫秒字符串），用于 12002 SignPush 的刷新时间与
//     「今天是否已签到」的展示判定。
//
// 客户端 12000 回包回调（DataManager.lua:3355-3365）只判 errorCode 就把
// isSignBool 置 false，不读 day/id；真正的展示数据来自 12002/12012 推送，
// 因此服务端必须自己把「已签到档位」持久化，否则重登即丢失。
type PlayerSignRecord struct {
	SignID int32  `json:"sign_id"`
	Day    int32  `json:"day"`
	Time   string `json:"time"`
}

// PlayerPrestige 是一类声望的累计值与等级（8001 TaskListPush 的 RENOWN 真源）。
//
// 口径（client_dump/lua/Data/PrestigeData.lua:11-15）：
//   - ItemID = 声望条目 id（1013..1017，即 PrestigeData_Xls 的 itemID 列）；
//     客户端 PrestigeDataManager.GetTypeData(type) 的 type 参数就是它，
//     Utility.GetItemCount 对 ITEM_TYPE.PRESTIGE 也按它查表；
//   - Num = 累计声望（客户端 PrestigeData.num，任务奖励里 1013..1017 的道具
//     数量会累加到这里，不走背包）；
//   - Level = 当前等级（1..12），由 Num 与 PrestigeData_Xls.upgradeNeed 反推，
//     服务端持久化是为了避免每次 8001 都重算（重算逻辑仍在 config 侧）；
//   - Time = 最近变更毫秒串，语义与其它存档条目一致。
//
// 为什么必须持久化：客户端 UIMissionCtrl.lua:661-700 在声望信息缺失时会打
// 「声望信息不存在」并跳过整块声望条；任务奖励发的 1013..1016 若不入档，
// 重登后声望清零，任务页签的进度条与升级按钮全部错乱。
type PlayerPrestige struct {
	ItemID int32  `json:"item_id"`
	Num    int32  `json:"num"`
	Level  int32  `json:"level"`
	Time   string `json:"time"`
}
