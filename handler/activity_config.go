package handler

// ============================================================================
// CmdID 12014 ActivityConfigsPush —— 活动配置全量下发（服务端主动 Push）
//
// 契约依据：client_dump/protos/Activity.proto（ACTIVITYCONFIG :220-240 /
//           ACTIVITYCONFIGS_S2C :242-245 / SIGNREWARD :212-218）
//           手写编解码见 server/pb/activity_config_manual.go
//
// 【为什么这是必需项，而不是可选优化】
//   客户端**从不主动请求** 12014（全库 grep ActivityConfigsPush 只有回调注册与
//   函数定义，无任何发送点）⇒ 它是纯服务端主动 Push。而主界面初始化链
//   （_MainPanelShiftStep2 → ContrlInit → CardPoolDataMananger.GetShowType →
//   ActivityManager.GetDrawCardConfig）与签到面板（UISignMainCtrl → GetSignReward）
//   都直接读 UpdateConfig 建出来的表：
//     ActivityManager.UpdateConfig（work/device_lua_all/ActivityManager.lua:421-501）
//       m_SignData = {} / m_DrawCardData = {} —— **只有本 Push 会填充它们**。
//   2026-10-25 真机取证（logs/client_runtime.log）：
//     ：281 attempt to index upvalue 'm_DrawCardData' (a nil value)
//       ← GetShowType ← InitValue ← ContrlInit ← _MainPanelShiftStep2
//   紧随其后的 "curTime nil"（UIMainCtrl.ContrlUpdate）只是初始化被中断的连锁。
//   ⇒ 不补 12014，客户端必然卡在主界面切换。
//
// 【载荷口径】
//   ActivityManager.UpdateConfig 按 activityType 分流。它的条件是 Lua
//   `if configs[i].isOpen then`，而 Lua 中数值 0 仍为真，因此 DRAWCARD
//   不能只靠 isOpen=0 隐藏。GetDrawCardConfig 还会把 isOpen 强制改成 1，
//   卡池关闭必须同时给出明确的过期窗口。
//     activityType == 1 (SIGNIN)   → 查 SigninData_Xls[id]，按 xls.model 归档
//                                     SEVEN(1) → m_SignData[1]
//                                     THIRTY(2) → m_SignData[2]
//                                     其它值 → logError('未知签到类型')（空转）
//     activityType == 6 (DRAWCARD) → m_DrawCardData[id] = config
//     activityType == 其它         → logError('未知活动类型')
//   ⇒ 本函数只下发 SIGNIN(1) 与 DRAWCARD(6) 两类（客户端 if/elseif 链只认这两类
//     与 PASSPORT(2)；通行证见下方裁定）。
//
// 【ID 语义（两层各不相同）】
//   SIGNIN   : ActivityConfig.id = SigninData_Xls 主键（1/2/3），
//              signReward[] = 该组 SigninrewardData_Xls 行（sign_id 回指本组）。
//              客户端 GetSignReward(type,index) 直接 m_SignData[type].signReward[index]，
//              无 nil 守卫（ActivityManager.lua:535-547），且
//              UISignMainCtrl.lua:594 用 #m_30DayReward 当格子数、
//              :603/:610 取 .rewards[1].defId ⇒ **每档必须带 rewards**。
//   DRAWCARD : ActivityConfig.id = CardpoolData_Xls 主键（187 池）。
//              客户端 CardPoolDataMananger.GetShowType（:525-599）遍历抽卡池
//              并用 GetDrawCardConfig(v.id) 反查 ⇒ 必须逐池下发，不能只发一个。
//
// 【时间字段】UIDrawCardCtrl.lua:1199-1215 用 tonumber(ActivityData.overTime)
//   （nil 会崩）⇒ overTime 必须写入。auto 取 CardpoolData.upLastTime /
//   upStartTime：'0' 表示永久开放，映射为 0。open/closed 使用运营覆盖窗口。
//
// 【通行证 PASSPORT(2) 裁定：本批不下发】
//   server/data/config 下**没有任何** Eventpass* / Battlepass* 表，构造不出真实
//   PASSCONFIG（Pass.proto:94-106 共 11 字段）。真机 `_prefabNameUIPassport`
//   与 ":72 config nil" 属通行证系统整体缺失，不在 12014 最小修复面内；
//   下发伪造通行证只会把「nil 崩溃」换成「错数据崩溃」，故显式留空。
// ============================================================================

import (
	"fmt"
	"sort"
	"strconv"

	"google.golang.org/protobuf/proto"

	"server/config"
	"server/pb"
)

// NewActivityConfigsPush 构造 12014 ActivityConfigs_S2C 全量载荷。
//
// uid 目前不参与计算（活动开放与否只看配表 isOpen），保留形参是为了与
// 其它 Handler 签名一致，且后续接入按玩家进度的 isOpen 判定时无需改签名。
func (h *ActivityHandler) NewActivityConfigsPush(uid int32) *pb.ActivityConfigsS2C {
	_ = uid
	configs := make([]*pb.ActivityConfig, 0, 8)
	configs = append(configs, h.buildSigninActivityConfigs()...)
	configs = append(configs, h.buildPassportActivityConfigs()...)
	configs = append(configs, h.buildDrawcardActivityConfigs()...)
	return &pb.ActivityConfigsS2C{
		ErrorCode:      int32(pb.Err_Success),
		ActivityConfig: configs,
	}
}

// buildSigninActivityConfigs 把 SigninData_Xls 的每一组签到转成一条 ACTIVITYCONFIG。
//
// SigninData_Xls 实测 3 行：
//
//	1 = {note:"每日签到", model:2(THIRTY), Rewards:[1001,28], sort:2}
//	2 = {note:"7日签到",  model:1(SEVEN),  Rewards:[1040,7],  sort:1, getModel:6001}
//	3 = {note:"7日签到",  model:1(SEVEN),  Rewards:[1047,7],  sort:?, getModel:6002}
//
// 三组都必须下发：m_SignData[SEVEN] 与 m_SignData[THIRTY] 任一为 nil 时，
// UISignMainCtrl / UISignCtrl 调 GetSignReward(type,index) 会直接崩。
func (h *ActivityHandler) buildSigninActivityConfigs() []*pb.ActivityConfig {
	ids := h.cfg.SigninConfigIDs()
	if len(ids) == 0 {
		return nil
	}
	out := make([]*pb.ActivityConfig, 0, len(ids))
	for _, id := range ids {
		signCfg, ok := h.cfg.GetSigninConfig(id)
		if !ok || signCfg == nil {
			continue
		}
		ac := &pb.ActivityConfig{
			ID:   signCfg.ID,
			Name: signCfg.Note,
			// isOpen=1：客户端 UpdateConfig 只处理 isOpen 为真的配置，
			// 且签到数据来自本表（无其它来源），此处必须置 1。
			IsOpen:       1,
			OpenTime:     0,
			OverTime:     0,
			ActivityType: pb.ActivityTypeSignin,
			SignReward:   h.buildSignRewards(signCfg),
		}
		if signCfg.Sort != 0 {
			ac.Sort, ac.SortSet = signCfg.Sort, true
		}
		ac.Title, ac.TitleSet = signCfg.Note, true
		out = append(out, ac)
	}
	return out
}

// buildSignRewards 组装某签到组的全部档位（SIGNREWARD）。
//
// 行 id 口径见 handler/sign.go: day(1..N) 对应 Rewards[0]+day-1。
// 这里不按 day 反推，而是直接取 SigninRewardIDsForSign 的升序全集，
// 保证「档位数 = 配表实际行数」，与 12000 的 day 区间一致。
func (h *ActivityHandler) buildSignRewards(signCfg *config.SigninConfig) []*pb.ActivitySignReward {
	ids := h.cfg.SigninRewardIDsForSign(signCfg.ID)
	if len(ids) == 0 {
		return nil
	}
	out := make([]*pb.ActivitySignReward, 0, len(ids))
	for _, rewardID := range ids {
		row, ok := h.cfg.GetSigninReward(rewardID)
		if !ok || row == nil {
			continue
		}
		item := &pb.ActivitySignReward{
			ID:     row.ID,
			SignID: row.SignID,
			Note:   row.Note,
			// 客户端用 .rewards[1] 取图标与数量；空列表会让签到格子显示空白。
			Rewards: signRewards(row),
		}
		if row.Note != "" {
			item.Description = row.Note
		}
		out = append(out, item)
	}
	return out
}

// buildPassportActivityConfigs 把通行证组 + 明细 + 等级奖励转成 PASSPORT(2) 配置。
//
// 【为什么必须下发（t13，2026-10-25 真机归因）】
// ActivityManager.UpdateConfig 在 activityType==PASSPORT(2) 时把整条配置写进
// m_PassportData，这是它唯一的写入点；UIPassportCtrl.InitValue
// （work/effective_lua/UIPassportCtrl.lua:51-72）里取到
// ActivityManager.GetPassportConfig() 之后第 72 行直接读 config.bg1，
// **没有 nil 守卫** —— t12 真机日志的
// :72 attempt to index local config (a nil value) 就是这一行。
//
// 【字段真源（t17 重建的三张表）】
//
//	EventpassgroupData_Xls[282900002] = {containPass:[7001,7002,7003], passBg, adBg, passBanner, passRewardBg, coinId, expId, openTime, endTime}
//	EventpassData_Xls[7001/7002/7003] = {passTitle, passType, passIcon, purchaseCost, extraMoney, expPromote, achieveLevels, belongPass}
//	EventpasslevelData_Xls(60 行)      = {levelNum, passLevel, belongPass, requireExp, wetherBest, reward[]}
//
// bg1..bg4 映射（t17 核定）：bg1=passBg、bg2=adBg、bg3=passBanner、bg4=passRewardBg。
func (h *ActivityHandler) buildPassportActivityConfigs() []*pb.ActivityConfig {
	groupIDs := h.cfg.EventPassGroupIDs()
	if len(groupIDs) == 0 {
		return nil
	}
	out := make([]*pb.ActivityConfig, 0, len(groupIDs))
	for _, groupID := range groupIDs {
		group, ok := h.cfg.GetEventPassGroup(groupID)
		if !ok || group == nil {
			continue
		}
		// ACTIVITYCONFIG.name 是 required string：配表无 note 列时用组 id 拼可读名，
		// 避免下发空串（客户端部分标题控件对空串不设默认文本）。
		groupName := group.Note
		if groupName == "" {
			groupName = fmt.Sprintf("通行证%d", group.ID)
		}
		ac := &pb.ActivityConfig{
			ID:           group.ID,
			Name:         groupName,
			IsOpen:       1,
			OpenTime:     unixSeconds32FromInt64(group.OpenTime),
			OverTime:     unixSeconds32FromInt64(group.EndTime),
			ActivityType: pb.ActivityTypePassport,
			PassConfig:   h.buildPassConfigs(groupID),
		}
		// 四个贴图都是 optional string：空串不写，避免客户端把空串当资源名加载。
		if group.PassBg != "" {
			ac.Bg1, ac.Bg1Set = group.PassBg, true
		}
		if group.AdBg != "" {
			ac.Bg2, ac.Bg2Set = group.AdBg, true
		}
		if group.PassBanner != "" {
			ac.Bg3, ac.Bg3Set = group.PassBanner, true
		}
		if group.PassRewardBg != "" {
			ac.Bg4, ac.Bg4Set = group.PassRewardBg, true
		}
		out = append(out, ac)
	}
	return out
}

// buildPassConfigs 组装某通行证组下的 PASSCONFIG 列表（containPass 顺序）。
func (h *ActivityHandler) buildPassConfigs(groupID int32) []*pb.ActivityPassConfig {
	ids := h.cfg.EventPassIDsForGroup(groupID)
	if len(ids) == 0 {
		return nil
	}
	out := make([]*pb.ActivityPassConfig, 0, len(ids))
	for _, passID := range ids {
		pass, ok := h.cfg.GetEventPass(passID)
		if !ok || pass == nil {
			continue
		}
		pc := &pb.ActivityPassConfig{
			ID:              pass.ID,
			PassTitle:       pass.PassTitle,
			PassType:        pass.PassType,
			PassIcon:        pass.PassIcon,
			PurchaseCost:    pass.PurchaseCost,
			ExtraMoney:      pass.ExtraMoney,
			ExpPromote:      pass.ExpPromote,
			AchieveLevels:   pass.AchieveLevels,
			PurchaseReward:  eventTaskRewardsToPb(pass.PurchaseReward),
			PassLevelReward: h.buildPassLevelRewards(pass.ID),
		}
		out = append(out, pc)
	}
	return out
}

// buildPassLevelRewards 组装某通行证的 PASSLEVELREWARD 列表（levelNum 升序）。
func (h *ActivityHandler) buildPassLevelRewards(passID int32) []*pb.ActivityPassLevelReward {
	rows := h.cfg.EventPassLevelsForPass(passID)
	if len(rows) == 0 {
		return nil
	}
	out := make([]*pb.ActivityPassLevelReward, 0, len(rows))
	for _, row := range rows {
		if row == nil {
			continue
		}
		out = append(out, &pb.ActivityPassLevelReward{
			ID:         row.ID,
			PassLevel:  row.PassLevel,
			BelongPass: row.BelongPass,
			RequireExp: row.RequireExp,
			WetherBest: row.WetherBest,
			Rewards:    eventTaskRewardsToPb(row.Reward),
			LevelNum:   row.LevelNum,
		})
	}
	return out
}

// eventTaskRewardsToPb 把配表奖励（itemid/rewardnum）转成客户端 REWARD。
//
// Type=2 表示「道具」（与 handler/store.go 的 grant 口径一致）：
// 客户端只按 defId 取图标与数量，Type 仅用于区分货币/道具展示。
func eventTaskRewardsToPb(rows []config.EventTaskReward) []*pb.Reward {
	if len(rows) == 0 {
		return nil
	}
	out := make([]*pb.Reward, 0, len(rows))
	for _, r := range rows {
		if r.ItemID <= 0 || r.RewardNum <= 0 {
			continue
		}
		out = append(out, &pb.Reward{
			DefId: proto.Int32(r.ItemID),
			Count: proto.Int32(r.RewardNum),
			Type:  proto.Int32(2),
		})
	}
	return out
}

// unixSeconds32FromInt64 把配表的 unix 秒（int64）钳进 proto int32。
//
// 通行证组 openTime/endTime 实测是 1608953958/1616639795，仍在 int32 内；
// 但配表若有 0 或负值（=永久开放），一律映射 0（客户端 overTime==0 视为开放）。
func unixSeconds32FromInt64(v int64) int32 {
	if v <= 0 || v > 2147483647 {
		return 0
	}
	return int32(v)
}

// buildDrawcardActivityConfigs 把 CardpoolData_Xls 的每个抽卡池转成一条 ACTIVITYCONFIG。
//
// 为什么必须逐池下发：CardPoolDataMananger.GetShowType 遍历的是**抽卡池**，
// 而每条 ActivityConfig 的 id 也被当作池 id 反查（GetDrawCardConfig(v.id)）。
// 只下发一条会让其余池的 activityConfig 落到客户端 nil 兜底分支
// （work/device_lua_all/ActivityManager.lua:559-573 会造 isOpen=1 的假配置）。
// 设备版也有该兜底 ⇒ 必须服务端补齐全集并显式给出运营窗口。
//
// 运营排期：首载后的 GM schedule 决定 IsOpen/OpenTime/OverTime。关闭态保留
// 全部 DRAWCARD 必填字段并给出明确的过期窗口，不删条目，因为 7001/7004 的
// 池列表没有按 id 删除缓存的路径。
func (h *ActivityHandler) buildDrawcardActivityConfigs() []*pb.ActivityConfig {
	ids := h.cfg.CardpoolIDs()
	if len(ids) == 0 {
		return nil
	}
	sorted := append([]int32(nil), ids...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })

	out := make([]*pb.ActivityConfig, 0, len(sorted))
	for _, poolID := range sorted {
		pool, ok := h.cfg.GetCardpool(poolID)
		if !ok || pool == nil {
			continue
		}
		isOpen, openTime, overTime := h.drawcardActivityWindow(pool)
		ac := &pb.ActivityConfig{
			ID:           pool.ID,
			Name:         pool.Note,
			IsOpen:       isOpen,
			OpenTime:     openTime,
			OverTime:     overTime,
			ActivityType: pb.ActivityTypeDrawcard,
		}
		if pool.Note != "" {
			ac.Title, ac.TitleSet = pool.Note, true
		}
		out = append(out, ac)
	}
	return out
}

func (h *ActivityHandler) drawcardActivityWindow(
	pool *config.CardpoolConfig,
) (isOpen, openTime, overTime int32) {
	if schedule, ok := h.cfg.OperationSchedule("pool", pool.ID); ok {
		if !schedule.Enabled {
			return 0, 0, 1
		}
		openTime = int32(schedule.StartTime)
		overTime = int32(schedule.EndTime)
		if openTime > 0 && overTime == 0 {
			// 非 StepDraw 客户端在 overTime==0 时完全忽略 openTime。
			// 无结束边界必须传合法 int32 上限，才能保留未来开始限制。
			overTime = 2147483647
		}
		return 1, openTime, overTime
	}

	// 未 Load 的旧构造器行为仍由 legacy API 与原配表提供。
	switch h.cfg.OperationMode("pool", pool.ID) {
	case "open":
		return 1, 0, 0
	case "closed":
		return 0, 0, 1
	default:
		return 1, parseUnixSeconds32(pool.UpStartTime), parseUnixSeconds32(pool.UpLastTime)
	}
}

// parseUnixSeconds32 把配表里的时间字符串转成 unix 秒。
//
// 真源形态（server/data/config/CardpoolData_Xls.json）：
//
//	"0"          —— 永久开放/无窗口，映射 0（客户端 overTime==0 直接判为开放）
//	"2143242000" —— unix 秒
//
// int32 上界是 2147483647，配表最大 2143242000 仍在范围内；超界时钳到 0
// 而不是截断成负数——负数会让客户端时间窗判断恒假（面板反而打不开）。
func parseUnixSeconds32(s string) int32 {
	if s == "" {
		return 0
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil || v <= 0 {
		return 0
	}
	const maxInt32 = int64(2147483647)
	if v > maxInt32 {
		return 0
	}
	return int32(v)
}
