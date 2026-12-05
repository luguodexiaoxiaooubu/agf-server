package handler

import (
	"errors"
	"log"
	"math/rand"
	"time"

	"server/config"
	"server/pb"
	"server/storage"
)

// t80-S2/S3：抽卡族 handler（7001/7002/7003/7004/7005/7011）。
//
// 7002 type=1 单抽 / type=2 十连（UIDrawCardCtrl.lua:2708/2716 实证）；
// 7003 系积分兑换（回调只刷新池状态，奖励表 OPEN，本切片 fail-closed）；
// 7004 系服务端推送（登录时由 tcp 下发）；7001 空请求兼容（发送点被注释但注册在）；
// 7005 回调不读但必须发（t31 档案）；7011 容忍任意 body。
//
// 10011 夹层：货币（钻石）由 tcp 分发的自动前后快照覆盖；券消耗与新 AG
// 由 GachaSync 带回，tcp 显式再推一条 10011（items + armorGirlInfo）。
type GachaHandler struct {
	store *storage.Store
	cfg   *config.ConfigManager
}

// NewGachaHandler 创建抽卡 handler。
func NewGachaHandler(store *storage.Store, cfg *config.ConfigManager) *GachaHandler {
	return &GachaHandler{store: store, cfg: cfg}
}

// GachaSync 是 7002/7003 成功后需要走 10011 夹层的增量。
type GachaSync struct {
	AGInfos       []*pb.ArmorGirlInfo
	ConsumedItems []pb.PlayerChangeItem
	Equips        []*pb.Equip
	Currencies    []pb.PlayerChangeReward
}

func (h *GachaHandler) gachaItemTerminalState(uid, itemID int32) pb.PlayerChangeItem {
	if item, ok := h.store.PlayerItemCopy(uid, itemID); ok && item != nil {
		return pb.PlayerChangeItem{ID: item.ID, Count: item.Count, UpdateTime: item.UpdateTime}
	}
	return pb.PlayerChangeItem{ID: itemID, Count: 0, UpdateTime: pb.NextSyncUpdateTimeMS()}
}

// HandleDrawCard 处理 CmdID 7002（单抽/十连，type=1/2）。
func (h *GachaHandler) HandleDrawCard(uid int32, req *pb.DrawCardReq) (*pb.DrawCardRsp, *GachaSync, error) {
	return h.HandleDrawCardWithRand(uid, req, rand.New(rand.NewSource(time.Now().UnixNano())))
}

// HandleDrawCardWithRand 是 HandleDrawCard 的可注入版本（测试固定种子）。
func (h *GachaHandler) HandleDrawCardWithRand(uid int32, req *pb.DrawCardReq, rnd *rand.Rand) (*pb.DrawCardRsp, *GachaSync, error) {
	failWith := func(code int32) (*pb.DrawCardRsp, *GachaSync, error) {
		return &pb.DrawCardRsp{ErrorCode: code}, nil, nil
	}
	if req == nil {
		return failWith(int32(pb.ErrorEnum_ErrorEnum_FAIL))
	}
	n := 0
	switch req.Type {
	case 1:
		n = 1
	case 2:
		n = 10
	default:
		log.Printf("[Gacha] DrawCard uid=%d pool=%d 非法 type=%d", uid, req.ID, req.Type)
		return failWith(int32(pb.ErrorEnum_ErrorEnum_FAIL))
	}
	res, err := h.store.DrawCards(uid, req.ID, n, rnd)
	if err != nil {
		if errors.Is(err, storage.ErrGachaPoolNotFound) || errors.Is(err, storage.ErrGachaBadCount) {
			log.Printf("[Gacha] DrawCard uid=%d pool=%d 拒绝: %v", uid, req.ID, err)
		} else {
			log.Printf("[Gacha] DrawCard uid=%d pool=%d x%d 失败: %v", uid, req.ID, n, err)
		}
		return failWith(h.mapDrawCardErrorCode(req.ID, n, err))
	}
	rsp := &pb.DrawCardRsp{ErrorCode: int32(pb.Err_Success), Pool: h.toCardPoolMsgWithSchedule(res.State)}
	sync := &GachaSync{}
	for _, oc := range res.Outcomes {
		switch oc.Tier {
		case 3:
			rsp.Star3++
		case 4:
			rsp.Star4++
		default:
			rsp.Star5++
		}
		rsp.Rewards = append(rsp.Rewards, pb.RewardMsg{DefID: oc.AGTableID, Count: 1, IsNew: oc.IsNew})
	}
	rsp.FirstTen = res.State.FirstTen
	// t239：MintedAGs 含重复抽中物化的实例，全部随 10011 下发（否则仓库看不到重复战姬）。
	if len(res.MintedAGs) > 0 || len(res.StepMintedAGs) > 0 {
		agDeps := snapshotArmorGirlBatchDeps(h.store, uid, nil)
		for _, ag := range res.MintedAGs {
			sync.AGInfos = append(sync.AGInfos, agDeps.buildInfo(ag))
		}
		for _, ag := range res.StepMintedAGs {
			sync.AGInfos = append(sync.AGInfos, agDeps.buildInfo(ag))
		}
	}
	if res.TicketID > 0 && res.TicketCount > 0 {
		sync.ConsumedItems = append(sync.ConsumedItems, h.gachaItemTerminalState(uid, res.TicketID))
		if pb.AllowedCurrencyID(res.TicketID) {
			sync.Currencies = append(sync.Currencies, pb.PlayerChangeReward{
				DefID:      res.TicketID,
				Count:      h.store.CurrencyBalance(uid, res.TicketID),
				UpdateTime: pb.NextSyncUpdateTimeMS(),
			})
		}
	}
	if res.Diamond > 0 {
		sync.Currencies = append(sync.Currencies, pb.PlayerChangeReward{
			DefID:      pb.CoinDiamond,
			Count:      h.store.CurrencyBalance(uid, pb.CoinDiamond),
			UpdateTime: pb.NextSyncUpdateTimeMS(),
		})
	}
	if res.SpecialCurrencyID > 0 {
		if it, ok := h.store.PlayerItemCopy(uid, res.SpecialCurrencyID); ok && it != nil {
			sync.ConsumedItems = append(sync.ConsumedItems, pb.PlayerChangeItem{
				ID:         it.ID,
				Count:      it.Count,
				UpdateTime: it.UpdateTime,
			})
		}
		if pb.AllowedCurrencyID(res.SpecialCurrencyID) {
			sync.Currencies = append(sync.Currencies, pb.PlayerChangeReward{
				DefID:      res.SpecialCurrencyID,
				Count:      h.store.CurrencyBalance(uid, res.SpecialCurrencyID),
				UpdateTime: pb.NextSyncUpdateTimeMS(),
			})
		}
	}
	// StepGacha 阶段奖励增量同步（AG / 道具 / 货币 / 装备，14-domain）。
	if res.StepGrant != nil {
		for _, eq := range res.StepGrant.Equips {
			if eq != nil {
				sync.Equips = append(sync.Equips, equipToPb(eq))
			}
		}
	}
	seenStepID := make(map[int32]bool, len(res.StepItemIDs))
	for _, id := range res.StepItemIDs {
		if id <= 0 || seenStepID[id] {
			continue
		}
		seenStepID[id] = true
		if pb.AllowedCurrencyID(id) {
			sync.Currencies = append(sync.Currencies, pb.PlayerChangeReward{
				DefID:      id,
				Count:      h.store.CurrencyBalance(uid, id),
				UpdateTime: pb.NextSyncUpdateTimeMS(),
			})
		}
		if it, ok := h.store.PlayerItemCopy(uid, id); ok && it != nil {
			sync.ConsumedItems = append(sync.ConsumedItems, pb.PlayerChangeItem{
				ID:         it.ID,
				Count:      it.Count,
				UpdateTime: it.UpdateTime,
			})
		}
	}
	return rsp, sync, nil
}

// HandleAllPoolInfo 处理 CmdID 7001（空请求，全量池快照）。
func (h *GachaHandler) HandleAllPoolInfo(uid int32) (*pb.AllPoolInfoRsp, error) {
	rsp := &pb.AllPoolInfoRsp{ErrorCode: int32(pb.Err_Success)}
	for _, id := range h.cfg.CardpoolIDs() {
		rsp.Pools = append(rsp.Pools, h.toCardPoolMsgWithSchedule(h.store.GetGachaState(uid, id)))
	}
	return rsp, nil
}

// BuildPoolInfoPush 构造 7004 全量池推送（登录时下发，池状态权威）。
func (h *GachaHandler) BuildPoolTypePush(uid int32) ([]byte, error) {
	cfg := h.cfg
	if cfg == nil {
		cfg = config.GetConfigManager()
	}
	var order []int32
	first := make(map[int32]int32)
	seen := make(map[int32]bool)
	for _, id := range cfg.CardpoolIDs() {
		c, ok := cfg.GetCardpool(id)
		if !ok || c == nil || c.InheritType <= 0 || seen[c.InheritType] {
			continue
		}
		seen[c.InheritType] = true
		order = append(order, c.InheritType)
		first[c.InheritType] = id
	}
	entries := make([]pb.PoolTypeEntry, 0, len(order))
	for _, g := range order {
		_, star5 := h.store.GetGachaGroupDisplay(uid, first[g])
		entries = append(entries, pb.PoolTypeEntry{Type: g, Star5: star5})
	}
	return pb.MarshalPoolTypePush(entries)
}
func (h *GachaHandler) BuildPoolInfoPush(uid int32) ([]byte, error) {
	var pools []*pb.CardPoolMsg
	for _, id := range h.cfg.CardpoolIDs() {
		pools = append(pools, h.toCardPoolMsgWithSchedule(h.store.GetGachaState(uid, id)))
	}
	return pb.MarshalPoolInfoPush(pools)
}

func (h *GachaHandler) mapDrawCardErrorCode(poolID int32, n int, err error) int32 {
	switch {
	case errors.Is(err, storage.ErrGachaPoolNotFound):
		return int32(pb.ErrorEnum_ErrorEnum_NoPool)
	case errors.Is(err, storage.ErrGachaPoolNotOpen):
		return int32(pb.ErrorEnum_ErrorEnum_NotInDrawTime)
	case errors.Is(err, storage.ErrGachaNoFunds):
		if h.cfg != nil {
			if c, ok := h.cfg.GetCardpool(poolID); ok && c != nil {
				if n == 1 {
					if len(c.Ticket) == 0 || c.Ticket[0] <= 0 {
						return int32(pb.ErrorEnum_ErrorEnum_NoDiamond)
					}
					return int32(pb.ErrorEnum_ErrorEnum_NoTicket)
				}
				if (c.PoolType == 4 || c.PoolType == 6 || c.PoolType == 8) && len(c.Goods) >= 2 && c.Goods[1] > 0 {
					if g, gok := h.cfg.GetGoods(c.Goods[1]); gok && g != nil && len(g.CostID) == 1 && g.CostID[0] == pb.CoinDiamond {
						return int32(pb.ErrorEnum_ErrorEnum_NoDiamond)
					}
				}
				return int32(pb.ErrorEnum_ErrorEnum_NoTicket)
			}
		}
		return int32(pb.ErrorEnum_ErrorEnum_NoTicket)
	default:
		return int32(pb.ErrorEnum_ErrorEnum_FAIL)
	}
}

func (h *GachaHandler) buildCardPoolProbability(poolID int32) []pb.CardProbabilityMsg {
	if h.cfg == nil {
		return nil
	}
	c, ok := h.cfg.GetCardpool(poolID)
	if !ok || c == nil {
		return nil
	}
	tier5 := h.cfg.PoolTierArmorGirlIDs(poolID, 5)
	tier4 := h.cfg.PoolTierArmorGirlIDs(poolID, 4)
	tier3 := h.cfg.PoolTierArmorGirlIDs(poolID, 3)

	// 客户端 UIDrawCardCtrl.lua:4851,4935 按 score/1000 + "%" 展示，故总分母=100000（万分比*10）。
	out := make([]pb.CardProbabilityMsg, 0, len(tier5)+len(tier4)+len(tier3)+len(c.UPCharacter))
	if c.UrProb > 0 {
		urBudget := c.UrProb * 10
		var upIDs, upScores []int32
		upSet := make(map[int32]bool)
		upScoreTotal := int32(0)
		for i, id := range c.UPCharacter {
			if id <= 0 || upSet[id] {
				continue
			}
			w := int32(0)
			if i < len(c.UPCharacterWeight) {
				w = c.UPCharacterWeight[i]
			}
			if w <= 0 {
				continue
			}
			if ag, agok := h.cfg.GetArmorGirl(id); agok && ag != nil && ag.Rare == 5 {
				sc := (urBudget * w) / 10000
				upIDs = append(upIDs, id)
				upScores = append(upScores, sc)
				upScoreTotal += sc
				upSet[id] = true
			}
		}
		for i, id := range upIDs {
			out = append(out, pb.CardProbabilityMsg{ID: id, Score: upScores[i], Type: 5})
		}
		var nonUP []int32
		for _, id := range tier5 {
			if !upSet[id] {
				nonUP = append(nonUP, id)
			}
		}
		if len(nonUP) > 0 {
			rem := urBudget - upScoreTotal
			if rem < 0 {
				rem = 0
			}
			each := rem / int32(len(nonUP))
			for _, id := range nonUP {
				out = append(out, pb.CardProbabilityMsg{ID: id, Score: each, Type: 5})
			}
		}
	}
	if c.SrProb > 0 && len(tier4) > 0 {
		each4 := (c.SrProb * 10) / int32(len(tier4))
		for _, id := range tier4 {
			out = append(out, pb.CardProbabilityMsg{ID: id, Score: each4, Type: 4})
		}
	}
	if c.RProb > 0 && len(tier3) > 0 {
		each3 := (c.RProb * 10) / int32(len(tier3))
		for _, id := range tier3 {
			out = append(out, pb.CardProbabilityMsg{ID: id, Score: each3, Type: 3})
		}
	}
	return out
}

func (h *GachaHandler) toCardPoolMsgWithSchedule(st *storage.GachaPoolState) *pb.CardPoolMsg {
	msg := ToCardPoolMsg(st)
	if st == nil || h.cfg == nil {
		return msg
	}
	msg.Probability = h.buildCardPoolProbability(st.PoolID)
	schedule, ok := h.cfg.OperationSchedule("pool", st.PoolID)
	if !ok {
		return msg
	}
	now := time.Now().Unix()
	if schedule.Enabled && (schedule.StartTime == 0 || now > schedule.StartTime) &&
		(schedule.EndTime == 0 || now < schedule.EndTime) {
		msg.Status = 1
	} else {
		msg.Status = 0
		msg.Free = 0
		msg.FreeTen = 0
	}
	msg.StartTime = int32(schedule.StartTime)
	if schedule.EndTime > 0 {
		msg.EndTime = int32(schedule.EndTime)
	} else if msg.Status == 0 {
		// 闭池不发 endTime=-1，防止客户端 CardPoolDataMananger.HaveRed 误判永久开放红点。
		msg.EndTime = 0
	} else {
		msg.EndTime = -1
	}
	return msg
}

// HandleCardGetReward 处理 CmdID 7003（抽卡里程/积分兑换）。
//
// 依据：EVIDENCE_AND_REQUIREMENTS.md §2 与 StepgachamileData_Xls.lua。
// 客户端以 id=poolId, num=mileId 发起请求；服务端权威校验抽卡次数门槛与防重，
// 原子发放奖励道具并把 mileId 追加至 cardPool.scoreChangeRewardIds。
// 未配置/非法请求一律 fail-closed 返回错误码。
func (h *GachaHandler) HandleCardGetReward(uid int32, req *pb.CardGetRewardReq) (*pb.CardGetRewardRsp, error) {
	rsp, _, err := h.HandleCardGetRewardWithSync(uid, req)
	return rsp, err
}

// HandleCardGetRewardWithSync 处理 CmdID 7003 并返回 14-domain 10011 同步载荷（供 HTTP/TCP 共用）。
func (h *GachaHandler) HandleCardGetRewardWithSync(uid int32, req *pb.CardGetRewardReq) (*pb.CardGetRewardRsp, *GachaSync, error) {
	if req == nil || req.ID <= 0 || req.Num <= 0 {
		st := h.store.GetGachaState(uid, 0)
		reqID := int32(0)
		reqNum := int32(0)
		if req != nil {
			reqID = req.ID
			reqNum = req.Num
			if req.ID > 0 {
				st = h.store.GetGachaState(uid, req.ID)
			}
		}
		return &pb.CardGetRewardRsp{
			ErrorCode: int32(pb.ErrorEnum_ErrorEnum_FAIL),
			ID:        reqID,
			Num:       reqNum,
			Pool:      h.toCardPoolMsgWithSchedule(st),
		}, nil, nil
	}

	if _, ok := h.cfg.GetCardpool(req.ID); !ok {
		return &pb.CardGetRewardRsp{
			ErrorCode: int32(pb.ErrorEnum_ErrorEnum_NoPool),
			ID:        req.ID,
			Num:       req.Num,
		}, nil, nil
	}
	st := h.store.GetGachaState(uid, req.ID)

	mileCfg, ok := h.cfg.GetStepGachaMile(req.Num)
	if !ok || mileCfg.StepGroup != req.ID {
		log.Printf("[Gacha] CardGetReward uid=%d pool=%d mile=%d 无有效配表，fail-closed", uid, req.ID, req.Num)
		return &pb.CardGetRewardRsp{
			ErrorCode: int32(pb.ErrorEnum_ErrorEnum_FAIL),
			ID:        req.ID,
			Num:       req.Num,
			Pool:      h.toCardPoolMsgWithSchedule(st),
		}, nil, nil
	}

	updatedState, grantOut, _, err := h.store.ClaimStepRewardWithGrant(uid, req.ID, req.Num, mileCfg)
	if err != nil {
		log.Printf("[Gacha] CardGetReward uid=%d pool=%d mile=%d 领取失败: %v", uid, req.ID, req.Num, err)
		return &pb.CardGetRewardRsp{
			ErrorCode: int32(pb.ErrorEnum_ErrorEnum_FAIL),
			ID:        req.ID,
			Num:       req.Num,
			Pool:      h.toCardPoolMsgWithSchedule(st),
		}, nil, nil
	}

	var rewards []pb.RewardMsg
	if mileCfg.RewardItemID > 0 && mileCfg.RewardCount > 0 {
		rewards = []pb.RewardMsg{{
			DefID: mileCfg.RewardItemID,
			Count: mileCfg.RewardCount,
		}}
	}

	sync := &GachaSync{}
	if grantOut != nil {
		sync.AGInfos = append(sync.AGInfos, grantOut.ArmorGirls...)
		for _, eq := range grantOut.Equips {
			if eq != nil {
				sync.Equips = append(sync.Equips, equipToPb(eq))
			}
		}
	}
	if mileCfg.RewardItemID > 0 {
		if pb.AllowedCurrencyID(mileCfg.RewardItemID) {
			sync.Currencies = append(sync.Currencies, pb.PlayerChangeReward{
				DefID:      mileCfg.RewardItemID,
				Count:      h.store.CurrencyBalance(uid, mileCfg.RewardItemID),
				UpdateTime: pb.NextSyncUpdateTimeMS(),
			})
		}
		if it, ok := h.store.PlayerItemCopy(uid, mileCfg.RewardItemID); ok && it != nil {
			sync.ConsumedItems = append(sync.ConsumedItems, pb.PlayerChangeItem{
				ID:         it.ID,
				Count:      it.Count,
				UpdateTime: it.UpdateTime,
			})
		}
	}

	return &pb.CardGetRewardRsp{
		ErrorCode: int32(pb.Err_Success),
		ID:        req.ID,
		Num:       req.Num,
		Rewards:   rewards,
		Pool:      h.toCardPoolMsgWithSchedule(updatedState),
	}, sync, nil
}

// historyWireTime 把历史条目时间换算为下发单位（秒）。
// 客户端用 os.date("*t", time) 显示抽卡日期（UIDrawCardCtrl.lua:3737 经
// TimeCenter.ServerTimeToClientDate → os.date，秒级），而 HISTORY.time 是
// int32（Card_pb.lua:479-487 type=5）：毫秒直接下发会截断成垃圾日期。
// 存储自 t86 起记秒；早于该改动的毫秒旧行按 /1000 兼容（快照本地开发态）。
func historyWireTime(v int64) int64 {
	if v > 1<<31-1 {
		return v / 1000
	}
	return v
}

// HandleHistoryRecord 处理 CmdID 7005（抽卡历史分页）。
// lotteryTime = 1 基页码（客户端 HistoryTableRefresh：首屏发 1，size 恒 20，
// 旧时间戳用法已注释掉 UIDrawCardCtrl.lua:3327；页数 = ceil(totalSize/20）。
// lotteryTime<=0 视为第 1 页。offset=(page-1)*size，恒倒序（最新在前）。
func (h *GachaHandler) HandleHistoryRecord(uid int32, req *pb.HistoryRecordReq) (*pb.HistoryRecordRsp, error) {
	if req == nil {
		return &pb.HistoryRecordRsp{ErrorCode: int32(pb.ErrorEnum_ErrorEnum_FAIL)}, nil
	}
	if _, ok := h.cfg.GetCardpool(req.CardPoolID); !ok {
		return &pb.HistoryRecordRsp{ErrorCode: int32(pb.ErrorEnum_ErrorEnum_NoPool)}, nil
	}
	size := req.Size
	if size <= 0 {
		size = 20
	}
	if size > 50 {
		size = 50
	}
	page := req.LotteryTime
	if page <= 0 {
		page = 1
	}
	st := h.store.GetGachaState(uid, req.CardPoolID)
	rsp := &pb.HistoryRecordRsp{ErrorCode: int32(pb.Err_Success), TotalSize: int32(len(st.History))}
	start := len(st.History) - 1 - int((page-1)*size)
	for i := start; i >= 0 && int32(len(rsp.Historys)) < size; i-- {
		e := st.History[i]
		hm := pb.CardHistoryMsg{Time: historyWireTime(e.Time)}
		for _, c := range e.Currency {
			hm.Currency = append(hm.Currency, pb.CardCurrencyMsg{
				ID:  c.ID,
				Num: c.Num,
			})
		}
		for _, r := range e.Rewards {
			hm.Rewards = append(hm.Rewards, pb.RewardMsg{DefID: r.DefID, Count: r.Count, IsNew: r.IsNew})
		}
		rsp.Historys = append(rsp.Historys, hm)
	}
	return rsp, nil
}

// HandleDrawCardNew 处理 CmdID 7007（特殊池单抽入口，真抽卡，t88 S4-S6）。
// DrawCardNew_S2C = {errorCode, pool}。客户端证据：Req{id1}，三处调用
// （UIDrawCardCtrl:2775、UIDrawInfoCtrl:380/387、UIJPDraw:258/265）；
// UI 门控：LimitDrawTime 池 #result>=specialGachaCount 拒抽（UIDrawInfoCtrl:375），
// 回包经 SetSingleCardPoolTable 入 CurrentPoolData.result 列表展示
// （OnMsgDrawCardNewCallBack UIDrawInfoCtrl:530-540）。
// 语义：扣费/掷骰/保底/积分/历史与 7002 单抽同源（DrawSpecial），新 AG 暂不入包
// （候选进 pool.result），7008 确认后才发。勿信旧注「与 7002 同」——t86 勘误。
func (h *GachaHandler) HandleDrawCardNew(uid, poolID int32) ([]byte, *GachaSync, error) {
	return h.HandleDrawCardNewWithRand(uid, poolID, rand.New(rand.NewSource(time.Now().UnixNano())))
}

// HandleDrawCardNewWithRand 是 HandleDrawCardNew 的可注入版本（测试固定种子）。
// 返回 rsp 字节 + 10011 显式夹层（券消耗；货币快照由分发自动层覆盖）。
func (h *GachaHandler) HandleDrawCardNewWithRand(uid, poolID int32, rnd *rand.Rand) ([]byte, *GachaSync, error) {
	fail := func() ([]byte, *GachaSync, error) {
		b, _ := pb.MarshalDrawCardNewRsp(int32(pb.ErrorEnum_ErrorEnum_FAIL), nil)
		return b, nil, nil
	}
	res, err := h.store.DrawSpecial(uid, poolID, rnd)
	if err != nil {
		log.Printf("[Gacha] DrawCardNew uid=%d pool=%d 失败: %v", uid, poolID, err)
		return fail()
	}
	sync := &GachaSync{}
	if res.TicketID > 0 && res.TicketCount > 0 {
		sync.ConsumedItems = append(sync.ConsumedItems, h.gachaItemTerminalState(uid, res.TicketID))
		if pb.AllowedCurrencyID(res.TicketID) {
			sync.Currencies = append(sync.Currencies, pb.PlayerChangeReward{
				DefID:      res.TicketID,
				Count:      h.store.CurrencyBalance(uid, res.TicketID),
				UpdateTime: pb.NextSyncUpdateTimeMS(),
			})
		}
	}
	if res.Diamond > 0 {
		sync.Currencies = append(sync.Currencies, pb.PlayerChangeReward{
			DefID:      pb.CoinDiamond,
			Count:      h.store.CurrencyBalance(uid, pb.CoinDiamond),
			UpdateTime: pb.NextSyncUpdateTimeMS(),
		})
	}
	if b, err := pb.MarshalDrawCardNewRsp(int32(pb.Err_Success), h.toCardPoolMsgWithSchedule(res.State)); err == nil {
		return b, sync, nil
	}
	log.Printf("[Gacha] DrawCardNew marshal 失败")
	return fail()
}

// HandleSelectResult 处理 CmdID 7008（抽后选择确认，真确认，t88 S4-S6）。
// SelectResult_S2C = {errorCode1, rewards2, pool3}：times=CurrentSelect（1-based，
// OnDrawSelectbtnClick UIDrawInfoCtrl:390-403 经 SendMsg_SelectRelust 发送）；
// 回调关闭面板（OnMsgSelectRelustCallBack :544-552），AG 经 10011 落盘
// （OnDrawSelectCallBack DataManager:1545-1559 SetNewArmorGirl）。
// 确认后 result 清空（服务端权威重置，否则池恒满=砖池）。
func (h *GachaHandler) HandleSelectResult(uid, poolID, index int32) ([]byte, *GachaSync, error) {
	fail := func() ([]byte, *GachaSync, error) {
		b, _ := pb.MarshalSelectResultRsp(int32(pb.ErrorEnum_ErrorEnum_FAIL), nil, nil)
		return b, nil, nil
	}
	ag, isNew, st, err := h.store.ConfirmSpecial(uid, poolID, index)
	if err != nil {
		log.Printf("[Gacha] SelectResult uid=%d pool=%d index=%d 失败: %v", uid, poolID, index, err)
		return fail()
	}
	sync := &GachaSync{}
	var rewards []pb.RewardMsg
	if ag != nil {
		rewards = append(rewards, pb.RewardMsg{DefID: ag.TableID, Count: 1, IsNew: isNew})
		sync.AGInfos = append(sync.AGInfos, buildPlayerArmorGirlInfo(h.store, uid, ag))
	}
	if b, err := pb.MarshalSelectResultRsp(int32(pb.Err_Success), rewards, h.toCardPoolMsgWithSchedule(st)); err == nil {
		return b, sync, nil
	}
	log.Printf("[Gacha] SelectResult marshal 失败")
	return fail()
}

// HandleBuyCard 处理 CmdID 7009（JP 兑换角色，fail-closed，t88 S4-S6 核实结论）。
// BuyCard_S2C = {errorCode1, rewards2}：客户端 UIJPDrawCtrl:342 ChangeAgConfirm
// 发送 BuyCard{cardPoolId, exchangeCharacter[index]}，成功刷 specialCurrency 显示
// 并经 RewardDataManager:SetRewardData 弹窗（UIJPDrawCtrl:345-357）。
// 核实：187 池 exchangeCharacter 全空（Lua 真源 + JSON 双证），无可定价兑换——
// 不扣费直接失败（7003 同例），语义 OPEN 登记 t80-gacha-open.md。
func (h *GachaHandler) HandleBuyCard(uid int32, req *pb.BuyCardReq) ([]byte, error) {
	if req == nil {
		return pb.MarshalBuyCardRsp(int32(pb.ErrorEnum_ErrorEnum_FAIL))
	}
	log.Printf("[Gacha] BuyCard uid=%d pool=%d char=%d 无兑换数据，fail-closed", uid, req.CardPoolID, req.ExchangeCharacter)
	return pb.MarshalBuyCardRsp(int32(pb.ErrorEnum_ErrorEnum_FAIL))
}

// HandleTransformClear 处理 CmdID 7011（JP 币转换清除，复用 BuyCard wire）。
// 容忍任意 body；S2C 未定义，复用 BuyCard_S2C{errorCode} 空奖励。
func (h *GachaHandler) HandleTransformClear(uid int32, req *pb.TransformClearReq) ([]byte, error) {
	if req == nil {
		return pb.MarshalBuyCardRsp(int32(pb.ErrorEnum_ErrorEnum_FAIL))
	}
	log.Printf("[Gacha] TransformClear uid=%d pool=%d char=%d 容忍通过", uid, req.CardPoolID, req.ExchangeCharacter)
	return pb.MarshalBuyCardRsp(int32(pb.Err_Success))
}

// ToCardPoolMsg 把服务端权威状态映射为下发形态（Handler/tcp 共用）。
func ToCardPoolMsg(st *storage.GachaPoolState) *pb.CardPoolMsg {
	if st == nil {
		return &pb.CardPoolMsg{}
	}
	m := &pb.CardPoolMsg{
		ID:                   st.PoolID,
		Score:                st.Score,
		RuleScore:            st.RuleScore,
		Status:               st.Status,
		Times:                st.Times,
		Extract:              st.Extract,
		Free:                 st.Free,
		FreeTen:              st.FreeTen,
		EndTime:              st.EndTime,
		FirstTen:             st.FirstTen,
		SpecialCharacter:     st.SpecialCharacter,
		FreeForLife:          st.FreeForLife,
		Star5:                st.Star5,
		GachaAmount:          st.GachaAmount,
		Gachanum1:            st.Gachanum1,
		Gachanum2:            st.Gachanum2,
		Ssrnum:               st.Ssrnum,
		StepNum:              st.StepNum,
		StepPool:             st.StepPool,
		FreeStartTime:        st.FreeStartTime,
		FreeEndTime:          st.FreeEndTime,
		StartTime:            st.StartTime,
		ScoreChangeRewardIds: append([]int32(nil), st.ScoreChangeRewardIds...),
	}
	for _, c := range st.Result {
		five := int32(0)
		if c.Tier >= 5 {
			five = 1
		}
		m.Result = append(m.Result, pb.CardPoolResultEntry{
			Times:    c.Order,
			AgIDs:    []int32{c.AGTableID},
			Selected: c.Selected,
			Five:     five,
		})
	}
	for _, e := range st.History {
		hm := pb.CardHistoryMsg{Time: historyWireTime(e.Time)}
		for _, c := range e.Currency {
			hm.Currency = append(hm.Currency, pb.CardCurrencyMsg{
				ID:  c.ID,
				Num: c.Num,
			})
		}
		for _, r := range e.Rewards {
			hm.Rewards = append(hm.Rewards, pb.RewardMsg{DefID: r.DefID, Count: r.Count, IsNew: r.IsNew})
		}
		m.History = append(m.History, hm)
	}
	return m
}
