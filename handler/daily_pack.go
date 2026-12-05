package handler

// CmdID 12017 DailyPackPush —— 签到页「每日定点补给」礼包推送（纯服务端主动 Push）。
//
// 【协议定义】client_dump/protos/Activity.proto:265-277（逐 tag 核对）：
//
//	message DailyPackReward {
//	    optional bool  needOpen    = 1;
//	    required int32 id          = 2;
//	    repeated REWARD rewards    = 3;   // REWARD = Msg.proto:301-310
//	    optional int32 nextGetTime = 4;
//	    optional int32 GetTime     = 5;
//	    required int32 endTime     = 6;
//	    optional int32 overDays    = 7;
//	}
//	message DailyPackPush { repeated DAILYPACKREWARD dailyPackReward = 1; }
//
// 线格式编码见 server/pb/daily_pack_manual.go（server/pb 无 Activity 族 protoc
// 生成物，按既有 *_manual.go 惯例手写）。
//
// 【客户端消费链（为什么必须推，且为什么字段不能乱填）】
//   - work/effective_lua/DataManager.lua:405 注册回调
//     allCallBackFun[CmdDefine_pb.DailyPackPush] = DataManager.DailyPackRewardPushCallBack；
//     work/device_lua_all/DataManager.lua:4115-4132 的实体先 ParseFromString、再
//     DailyPackDataMananger.Init(msg)，逐条落 cardpooltable[id] = {id, nextGetTime,
//     day=overDays, needOpen, rewards, endTime}。
//   - work/effective_lua/SignDataManager.lua:263-283 造签到页左侧卡片前必须先过
//     DailyPackDataMananger.CheckDataByID(uiParams.itemid)；该函数在 cardpooltable
//     为 nil 时直接 return false ⇒ 服务端不发 12017，这张「每日补给」卡片永远不出现。
//   - UISignCtrl.lua:157-167 渲染 type==5 卡片时直接取
//     DailyPackDataMananger.GetDataByDayiliPackID(cellData.id).endTime 与
//     DailypackData_Xls.GetExcelData(cellData.id).time，:400-440 取 .rewards，
//     三处都没有 nil 守卫 ⇒ 少一项就崩在签到面板。
//   - 同一张表还被商店页消费（UIStoreCtrl.lua:879 / :2556 / :3451 / :5903 /
//     :5913、UITipStoreCtrl.lua:457）：CheckDataByID 为假 ⇒ GROUPBOXGIFT 礼包永远
//     留在 salelist（买过也不消失）。
//
// 【字段裁定表 —— 只下发有证据的字段】
//
//	id        = PromotionconfigData_Xls.uiParams.itemid（id=17 → 94000003）
//	endTime   = PromotionconfigData_Xls.endTime（id=17 → 1909370857），原样透传；
//	            客户端 CheckDataByID 用 TimeCenter.Now() <= endTime 自行判定有效期，
//	            服务端不做二次时间判定，也绝不发明有效期。
//	rewards   = DailypackData_Xls.dailyReward（94000003 → 1018x1 / 1002x90 /
//	            60000030x3 / 10080012x2），与客户端
//	            ItemshowData_Xls_1.lua:1175「每日定点补给（7天）」的 packContent 完全一致。
//	overDays  = DailypackData_Xls.time（94000003 → 7），对应 UISignCtrl 的
//	            I18nFormat.GetString('dailybox_7day', time) 文案参数。
//	needOpen  = 【t10 修订：有状态才下发】。早期结论「needOpen 只用于首次开启
//	            弹窗、服务端零消费」不完整，实测消费点有三处：
//	              work/device_lua_all/DataManager.lua:4120-4129 扫到任一条
//	                needOpen 为真就 SetIsSignBool(true) + SetIsFirst(true)（签到红点
//	                + 首次开启弹窗）；
//	              work/device_lua_all/SignDataManager.lua:279 把
//	                GetDataByDayiliPackID(itemid).needOpen 直接当卡片 isOpen；
//	              UIGetRewardsCtrl.lua:212-219 的 dailyBool 分支读 .day(=overDays)。
//	            服务端原先没有任何持有/领取状态 ⇒ 不下发；现在 SyncAndGrant 在登录
//	            结算时把「本次登录刚补发过奖励」记为 LastGrantDay=今天，只有这一天
//	            才下发 needOpen=true（不会每次登录都弹窗），其余情况保持 nil。
//	nextGetTime / GetTime
//	          = 【仍不下发】。客户端 DailyPackDataMananger.Init 只把它们存进
//	            cardpooltable（:25 / :26），全库无读取点 ⇒ 没有语义，不猜。
//	            每日补给的「下次可领时间」由客户端用 overDays 自己算，服务端不重复表达。
//
// 【t10 状态机（SyncAndGrant）】
//
//	持有事实 = 背包里有 DailypackData 道具（94000003 / 94000002）。购买入口是商店
//	GoodsData_Xls 91252010 / 91252009（各 680 钻），购买即发道具，所以「背包持有」
//	就是权威持有事实，不需要先建购买链路，也不硬编码全开。
//	激活后按「权益天数 = min(今日-激活日+1, Days)」补发漏领天数（断登不损失奖励），
//	已发天数落 storage.SupplyPackRecord.ClaimDays，重复登录不会重复发。
//
// 【触发点】与 12014 ActivityConfigsPush 同型：客户端**从不主动请求** 12017
// （work/effective_lua 全库 grep DailyPack 只有回调注册与函数定义，零发送），
// 因此挂在 10002 PlayerLoginGetInfo 的尾包里（server/network/http_gateway.go）。
// 每条连接登录时重发一次，天然幂等（客户端 Init 按 id 覆盖写，不累加）。
//
// 【本文件不做的事】
//   - 不实现礼包购买/领取（GoodsData id=91252010 是 680 钻的商店条目，本批无证据
//     支撑其扣费与发奖链路，不越界实现）。
//   - 不代发 19002 PromotionInfoPush（那条推送负责 PromotionInfoManager 注册，
//     与 12017 是两条独立链路，见 server/network/tcp_server.go:312-331 的现状）。

import (
	"math"
	"time"

	"server/config"
	"server/pb"
	"server/storage"
)

// SupplyPackDayIndex 把时间点折算成本地时区的「日序号」（1970-01-01 记为 0）。
//
// 用日期折算而不是 unix/86400：服务端与客户端同在 +08:00，直接除会按 UTC 切日，
// 每天 08:00 才算「新的一天」，把「昨晚 23:00 领过、今早 09:00 又领」算成同日。
func SupplyPackDayIndex(t time.Time) int32 {
	t = t.In(config.CSTLocation())
	y, m, d := t.Date()
	return int32(time.Date(y, m, d, 0, 0, 0, 0, time.UTC).Unix() / 86400)
}

// scaleSupplyPackRewards 把「一天的奖励」按天数合并（保持配表顺序，同 itemID 累加；用 int64 防溢出）。
func scaleSupplyPackRewards(daily []config.DailypackReward, days int32) []*pb.Reward {
	if days <= 0 || len(daily) == 0 {
		return nil
	}
	order := make([]int32, 0, len(daily))
	counts := make(map[int32]int64, len(daily))
	for _, r := range daily {
		if r.ItemID <= 0 || r.Num <= 0 {
			continue
		}
		if _, ok := counts[r.ItemID]; !ok {
			order = append(order, r.ItemID)
		}
		total := counts[r.ItemID] + int64(r.Num)*int64(days)
		if total > math.MaxInt32 {
			total = math.MaxInt32
		}
		counts[r.ItemID] = total
	}
	if len(order) == 0 {
		return nil
	}
	out := make([]*pb.Reward, 0, len(order))
	for _, id := range order {
		def := id
		cnt := int32(counts[id])
		out = append(out, &pb.Reward{DefId: &def, Count: &cnt})
	}
	return out
}

// DailyPackHandler 处理签到页补给礼包推送（12017）。
//
// 目前只有构造推送一个方法：客户端对 12017 没有任何主动请求（见文件头），
// 所以这里不存在 Handle* 入口。
type DailyPackHandler struct {
	store *storage.Store
	cfg   *config.ConfigManager
}

// NewDailyPackHandler 创建 DailyPackHandler。
func NewDailyPackHandler(store *storage.Store, cfg *config.ConfigManager) *DailyPackHandler {
	if cfg == nil {
		cfg = config.GetConfigManager()
	}
	return &DailyPackHandler{store: store, cfg: cfg}
}

// SyncAndGrant 结算该账号的全部每日补给礼包，返回本次登录是否真的发放了奖励。
//
// 结算依据（修订后的客户端证据，见文件头「字段裁定表·修订」）：
//   - 购买入口是商店条目 GoodsData_Xls 91252010 → itemId 94000003（7 天）/
//     91252009 → 94000002（1 天），购买即把礼包道具发进背包 ⇒「背包持有该
//     itemID」就是服务端权威的持有事实，不需要先建一套购买链路；
//   - 奖励由服务端在登录时结算（客户端 type==5 面板没有领取按钮，
//     UISignMainCtrl.lua:362-367 只写文案），且 ItemshowData_Xls 的描述是
//     「中断登录不会损失奖励」⇒ 漏领的天数必须在下次登录补发。
//
// 结算规则：权益天数 = min(今日 - 激活日 + 1, Days)，把 ClaimDays..权益天数
// 之间的每一天奖励合并成**一次** GrantRewards（单次落盘，不会出现「发了奖
// 但没记已领」的中间态）。
func (h *DailyPackHandler) SyncAndGrant(uid int32) bool {
	if h == nil || h.cfg == nil || h.store == nil || uid <= 0 {
		return false
	}
	today := SupplyPackDayIndex(time.Now())
	granted := false
	for _, promo := range h.cfg.SupplyPackPromotions() {
		if promo.Open == 0 {
			continue
		}
		itemID, ok := promo.SupplyPackItemID()
		if !ok {
			continue
		}
		pack, ok := h.cfg.GetDailypack(itemID)
		if !ok || pack == nil || len(pack.DailyReward) == 0 || pack.Time <= 0 {
			continue
		}
		rec, has := h.store.SupplyPack(uid, itemID)
		if !has {
			// 没有持有记录时，只有背包里真的握着礼包道具才激活；
			// 否则视为未购买（禁止无条件全开）。
			if h.store.PlayerItemCount(uid, itemID) <= 0 {
				continue
			}
			rec = &storage.SupplyPackRecord{ItemID: itemID, StartDay: today, Days: pack.Time}
		}
		if rec.Days <= 0 {
			rec.Days = pack.Time
		}
		elapsed := today - rec.StartDay + 1
		if elapsed < 0 {
			elapsed = 0
		}
		entitled := elapsed
		if entitled > rec.Days {
			entitled = rec.Days
		}
		if entitled > rec.ClaimDays {
			rewards := scaleSupplyPackRewards(pack.DailyReward, entitled-rec.ClaimDays)
			if len(rewards) > 0 {
				h.store.GrantRoutedRewards(uid, h.cfg, rewards)
				granted = true
			}
			rec.ClaimDays = entitled
			rec.LastGrantDay = today
		}
		h.store.SetSupplyPack(uid, rec)
	}
	return granted
}

// NewDailyPackPush 构造 12017 DailyPackPush 全量载荷。
//
// uid 参与两件事：有持有/领取状态时把 overDays 换成「剩余可领天数」，并在
// 「本次登录刚补发过奖励」时置 needOpen。没有状态（未购买）时输出与 t22 契约
// 完全一致（overDays = 配表 time，三个 optional 字段不下发）。
//
// 返回 nil 表示「没有任何可下发的补给礼包」——调用方必须据此跳过推送，
// 因为客户端回调第一行就是 ParseFromString(data)，0 字节 body 会直接抛错。
func (h *DailyPackHandler) NewDailyPackPush(uid int32) *pb.DailyPackPush {
	if h == nil || h.cfg == nil {
		return nil
	}
	rows := h.cfg.SupplyPackPromotions()
	if len(rows) == 0 {
		return nil
	}
	out := &pb.DailyPackPush{DailyPackReward: make([]*pb.DailyPackReward, 0, len(rows))}
	for _, promo := range rows {
		// open==0 的行客户端 PromotionInfoManager.SetPromotion 会直接 RemovePromotion
		// （work/effective_lua/PromotionInfoManager.lua:160-176），服务端不能一边让
		// 它不注册、一边又用 12017 把礼包数据塞进 cardpooltable ⇒ 跳过。
		if promo.Open == 0 {
			continue
		}
		itemID, ok := promo.SupplyPackItemID()
		if !ok {
			continue
		}
		// 缺 DailypackData 行 = 没有礼包内容证据。客户端 ShowReward 取 .rewards
		// 无 nil 守卫，宁可不下发这张卡，也不能编造奖励。
		pack, ok := h.cfg.GetDailypack(itemID)
		if !ok || pack == nil || len(pack.DailyReward) == 0 {
			continue
		}
		rewards := make([]*pb.RewardWire, 0, len(pack.DailyReward))
		for _, r := range pack.DailyReward {
			if r.ItemID <= 0 || r.Num <= 0 {
				continue
			}
			rewards = append(rewards, &pb.RewardWire{DefID: r.ItemID, Count: r.Num})
		}
		if len(rewards) == 0 {
			continue
		}
		entry := &pb.DailyPackReward{
			ID:      itemID,
			Rewards: rewards,
			EndTime: promo.EndTime,
		}
		// overDays 缺省 = 配表 time：没有持有状态时它的语义就是「礼包时长」，
		// 与 t22 契约逐字段一致，不能因为「查不到状态」就变成 0。
		if pack.Time > 0 {
			overDays := pack.Time
			entry.OverDays = &overDays
		}
		// 有持有/领取状态时：
		//   overDays = 剩余可领天数（客户端 UIGetRewardsCtrl.lua:212-219 用 .day
		//   （即本字段）渲染「剩余%d天奖励可领取」）；
		//   needOpen = 本次登录刚补发过奖励（DataManager.lua:4120-4129 据此点亮
		//   签到红点，SignDataManager.lua:279 拿它当卡片开启态）。
		// nextGetTime / GetTime 仍然不下发：客户端只把它们存进 cardpooltable
		// （DailyPackDataMananger.lua:25-26），全库无读取点，没有语义可依据。
		if h.store != nil {
			if rec, ok := h.store.SupplyPack(uid, itemID); ok && rec.Days > 0 {
				remaining := rec.Days - rec.ClaimDays
				if remaining < 0 {
					remaining = 0
				}
				entry.OverDays = &remaining
				today := SupplyPackDayIndex(time.Now())
				if rec.LastGrantDay != 0 && rec.LastGrantDay == today && rec.NoticeDay != today {
					needOpen := true
					entry.NeedOpen = &needOpen
					// 记下「今天已经提示过」，同一天再登录就不再点红点/弹窗。
					rec.NoticeDay = today
					h.store.SetSupplyPack(uid, rec)
				}
			}
		}
		out.DailyPackReward = append(out.DailyPackReward, entry)
	}
	if len(out.DailyPackReward) == 0 {
		return nil
	}
	return out
}
