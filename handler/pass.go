package handler

// ============================================================================
// t74 通行证域：M15 旧通行证（15000-15004）+ M26 新版通行证（310000-310009）
//
// 协议真源：client_dump/protos/Pass.proto:16-276；CmdID 见 CmdDefine.proto。
// 客户端发送点：RequestCenter.lua:1257-1276（旧）/ 2488-2546（新）。
// 配表真源：server/data/config/EventpassgroupData_Xls.json（1 组）、
//           EventpassData_Xls.json（3 条：passType 1 免费 / 2 高级 / 3 超级）、
//           EventpasslevelData_Xls.json（60 条等级奖励，belongPass 指向 pass id）。
//
// 【经验口径（关键）】group.coinId = 1029 就是通行证经验货币，玩家背包里 1029 的
// 数量即客户端 PASS 面板显示的 exp。因此经验不落第二套状态：读 = 背包余额，
// 升级 = 消耗 levelCost 道具（66300612）换取等额 1029。
//
// 【兼容标注】以下三点为「配表/链路缺失下的最小可运行兼容实现」，不是官方还原：
//  1. 15001/310004 购买通行证：真实支付走商城商品（group.passbuyStore），商城订单
//     链路不在通行证域内。本域只做「标记已购买 + 幂等」，未校验收据（明确标注）。
//  2. 15003/310005 购买等级：每级消耗 1 个 levelCost 道具（配表 int32 字段真值），
//     差额经验按等级表 requireExp 计算后补足；官方是否另有折扣未知。
//  3. 310008 通行证任务奖励：读 BattlepassnewtaskData_Xls（13 行，idGroup=7130010），
//     进度走 storage.TaskProgressObserved（与日常任务同源的权威 funType 映射），
//     领取记录按「任务+日/周周期」持久化；映射不到的任务保持未完成并在报告中登记。
// ============================================================================

import (
	"math"
	"time"

	"server/config"
	"server/pb"
	"server/storage"
)

// PassHandler 处理通行证域全部 13 条 C2S。
type PassHandler struct {
	store *storage.Store
	cfg   *config.ConfigManager
}

// NewPassHandler 创建 PassHandler。
func NewPassHandler(store *storage.Store, cfg *config.ConfigManager) *PassHandler {
	if cfg == nil {
		cfg = config.GetConfigManager()
	}
	return &PassHandler{store: store, cfg: cfg}
}

// 领取档位位图（与客户端 PASS 面板三档一一对应）。
const (
	passTierCommon = int32(1)
	passTierHigh   = int32(2)
	passTierSuper  = int32(4)
)

// passGroupForID 返回组配置；组 id 缺失时回退到第一个组（配表仅 1 组）。
func (h *PassHandler) passGroupForID(groupID int32) (*config.EventPassGroupConfig, int32, bool) {
	if g, ok := h.cfg.GetEventPassGroup(groupID); ok {
		return g, groupID, true
	}
	for _, id := range h.cfg.EventPassGroupIDs() {
		if g, ok := h.cfg.GetEventPassGroup(id); ok {
			return g, id, true
		}
	}
	return nil, 0, false
}

// passGroupForPass 反查某通行证明细所属组。
func (h *PassHandler) passGroupForPass(passID int32) (*config.EventPassGroupConfig, int32, bool) {
	for _, gid := range h.cfg.EventPassGroupIDs() {
		g, ok := h.cfg.GetEventPassGroup(gid)
		if !ok || g == nil {
			return nil, 0, false
		}
		for _, id := range h.cfg.EventPassIDsForGroup(gid) {
			if id == passID {
				return g, gid, true
			}
		}
	}
	return h.passGroupForID(0)
}

// passIDs 按 passType 归类组内三条通行证：1 免费 / 2 高级 / 3 超级。
func (h *PassHandler) passIDs(groupID int32) (common, high, super int32) {
	for _, id := range h.cfg.EventPassIDsForGroup(groupID) {
		row, ok := h.cfg.GetEventPass(id)
		if !ok || row == nil {
			continue
		}
		switch row.PassType {
		case 1:
			common = id
		case 2:
			high = id
		case 3:
			super = id
		}
	}
	return
}

// passRewardList 把配表奖励行转成 pb.Reward 列表（type=2 道具）。
func passRewardList(rows []config.EventTaskReward) []*pb.Reward {
	out := make([]*pb.Reward, 0, len(rows))
	for _, r := range rows {
		if r.ItemID <= 0 || r.RewardNum <= 0 {
			continue
		}
		out = append(out, &pb.Reward{
			DefId: proto32(r.ItemID),
			Count: proto32(r.RewardNum),
			Type:  proto32(2),
		})
	}
	return out
}

// levelRewards 返回某通行证的全部等级奖励行（PASSLEVELREWARD，按等级升序）。
func (h *PassHandler) levelRewards(passID int32) []*pb.PassLevelReward {
	rows := h.cfg.EventPassLevelsForPass(passID)
	out := make([]*pb.PassLevelReward, 0, len(rows))
	for _, row := range rows {
		if row == nil {
			continue
		}
		out = append(out, &pb.PassLevelReward{
			ID:         row.ID,
			PassLevel:  row.PassLevel,
			BelongPass: row.BelongPass,
			RequireExp: row.RequireExp,
			WetherBest: row.WetherBest,
			LevelNum:   row.LevelNum,
			Rewards:    passRewardList(row.Reward),
		})
	}
	return out
}

// levelRow 按 levelID（PASSLEVELREWARD.id）查等级行；兼容客户端用 levelNum 的写法。
func (h *PassHandler) levelRow(passID, levelID int32) *config.EventPassLevelConfig {
	for _, row := range h.cfg.EventPassLevelsForPass(passID) {
		if row == nil {
			continue
		}
		if row.ID == levelID || row.LevelNum == levelID {
			return row
		}
	}
	return nil
}

// passExp 返回玩家在该组的通行证经验（经验道具背包数量）。
func (h *PassHandler) passExp(uid int32, g *config.EventPassGroupConfig) int32 {
	if g == nil || g.CoinID <= 0 {
		return 0
	}
	return h.store.PassExpBalance(uid, g.CoinID)
}

// achievedLevel 返回经验可达的最高等级（requireExp <= exp 的最大 levelNum）。
func (h *PassHandler) achievedLevel(passID, exp int32) int32 {
	var best int32
	for _, row := range h.cfg.EventPassLevelsForPass(passID) {
		if row == nil || row.RequireExp > exp {
			continue
		}
		if row.LevelNum > best {
			best = row.LevelNum
		}
	}
	return best
}

// levelExpNeeded 返回 levelNum 级所需的累计经验（取该级行的 requireExp）。
func (h *PassHandler) levelExpNeeded(passID, levelNum int32) (int32, bool) {
	for _, row := range h.cfg.EventPassLevelsForPass(passID) {
		if row != nil && row.LevelNum == levelNum {
			return row.RequireExp, true
		}
	}
	return 0, false
}

// claimedIDs 返回某通行证已领取某档的等级行 id 升序列表。
func claimedIDs(st storage.PassState, passID, mask int32) []int32 {
	levels := st.Claimed[passID]
	if len(levels) == 0 {
		return nil
	}
	out := make([]int32, 0, len(levels))
	for levelID, bits := range levels {
		if bits&mask != 0 {
			out = append(out, levelID)
		}
	}
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j-1] > out[j]; j-- {
			out[j-1], out[j] = out[j], out[j-1]
		}
	}
	return out
}

// claimOne 领取一个等级行的某一档：前置经验/购买校验 → storage 原子领取。
func (h *PassHandler) claimOne(uid int32, g *config.EventPassGroupConfig, passID, levelID, mask int32) (storage.PassOpStatus, []*pb.Reward) {
	row := h.levelRow(passID, levelID)
	if row == nil {
		return storage.PassOpUnknown, nil
	}
	// 高级档必须已购买对应通行证；免费档无需购买。
	if mask != passTierCommon && !h.store.PassBought(uid, passID) {
		return storage.PassOpUnknown, nil
	}
	// 只有免费档可以不看等级；付费档同样需要等级达标（经验由经验道具承载）。
	if h.achievedLevel(passID, h.passExp(uid, g)) < row.LevelNum {
		return storage.PassOpNoCost, nil
	}
	rewards := passRewardList(row.Reward)
	status, _, _ := h.store.PassClaim(uid, passID, row.ID, mask, rewards)
	return status, rewards
}

// passStatusError 把 storage 结论映射成客户端错误码。
func passStatusError(st storage.PassOpStatus) int32 {
	switch st {
	case storage.PassOpAlready:
		return int32(pb.ErrorEnum_ErrorEnum_NotUpToCondition)
	case storage.PassOpNoCost:
		return int32(pb.ErrorEnum_ErrorEnum_NotUpToCondition)
	case storage.PassOpUnknown:
		return int32(pb.Err_ParamError)
	}
	return int32(pb.Err_Success)
}

// ---- 旧通行证 M15 -----------------------------------------------------------

// HandleNowEventPass 15000 NowEventPass{groupId} → NowEventPass_S2C。
func (h *PassHandler) HandleNowEventPass(uid int32, body []byte) ([]byte, *HandlerSync) {
	f, err := pb.ParseFields(body)
	if err != nil {
		return mustMarshalPass(pb.MarshalNowEventPassS2C(&pb.NowEventPassS2C{ErrorCode: int32(pb.Err_ParamError)}))
	}
	g, gid, ok := h.passGroupForID(f.Int32(1))
	if !ok {
		return mustMarshalPass(pb.MarshalNowEventPassS2C(&pb.NowEventPassS2C{ErrorCode: int32(pb.Err_ParamError)}))
	}
	_ = g
	raw, _ := pb.MarshalNowEventPassS2C(&pb.NowEventPassS2C{
		ErrorCode:       int32(pb.Err_Success),
		PassEnterEntity: h.nowEventPassEntity(uid, gid),
	})
	return raw, nil
}

// nowEventPassEntity 构造 PASSENTERENTITY（15000 回包与登录主动下发共用同一份口径）。
func (h *PassHandler) nowEventPassEntity(uid, gid int32) *pb.PassEnterEntity {
	common, high, _ := h.passIDs(gid)
	st := h.store.PassSnapshot(uid)
	return &pb.PassEnterEntity{
		ID:                 gid,
		CommonID:           common,
		PayID:              high,
		ReceiveLevel:       claimedIDs(st, common, passTierCommon),
		HighPassLevel:      claimedIDs(st, high, passTierHigh),
		ReceiveLevelReward: h.levelRewards(common),
		HighLevelReward:    h.levelRewards(high),
	}
}

// passGroupWindowActive 判断组当前是否处于开放窗口内。
//
// 窗口字段用的就是配置里的 OpenTime/EndTime —— 已被 t17 的
// config.ApplyOfflinePassCycles 在内存中改写成离线复刻周期，
// 因此这里读到的与 12014 下发给客户端的是同一个值（单一真源）。
// 端点闭区间与客户端 PassportDataManager.GetPassportAvailable 一致
// （work/effective_lua/PassportDataManager.lua:96-105 用 < 与 > 排除）。
func passGroupWindowActive(g *config.EventPassGroupConfig, now time.Time) bool {
	if g == nil || g.OpenTime <= 0 || g.EndTime <= 0 {
		return false
	}
	sec := now.Unix()
	return sec >= g.OpenTime && sec <= g.EndTime
}

// ActivePassGroup 返回当前处于开放窗口内的通行证组 id（升序取第一个）。
//
// 供 12014 之外的推送链复用；没有任何组在窗口内时 ok=false（不伪造）。
func (h *PassHandler) ActivePassGroup(now time.Time) (int32, bool) {
	for _, gid := range h.cfg.EventPassGroupIDs() {
		g, ok := h.cfg.GetEventPassGroup(gid)
		if !ok || g == nil {
			continue
		}
		if passGroupWindowActive(g, now) {
			return gid, true
		}
	}
	return 0, false
}

// BuildNowEventPassPush 生成登录时主动下发的 15000 NowEventPass_S2C（uid 相关）。
//
// 【为什么必须主动下发 —— t17 实证的入口点亮链条】
// 客户端主界面通行证按钮的显隐是 PassportDataManager.GetPassportAvailable()
// （work/effective_lua/UIMainCtrl.lua:2876-2891），它先判 m_PassGroupId：
//
//	PassportDataManager.lua:77-95  if not m_PassGroupId -> false（"无效的通行证组id"）
//
// 而 m_PassGroupId **只**由 15000 回包里的 passEnterEntity.id 赋值
// （PassportDataManager.lua:111-115 UpdateData，调用点 DataManager.lua:4034
// OnPassportDataPush，注册于 DataManager.lua:399 allCallBackFun[NowEventPass]）。
// 客户端全库没有任何地方在登录时给 m_PassGroupId 兜底（只有 PassportDataManager.lua:470
// 的每日 5 点定时刷新会重发 15000，而它同样带着 nil groupId）。
//
// ⇒ 只把 12014 的 isOpen/时间窗改对，玩家仍然看不到入口按钮：缺少
// m_PassGroupId。本包就是补这一环：登录后由服务端主动下发一次 15000，
// 让客户端 OnPassportDataPush 走与「玩家自己点进面板」完全相同的解析路径，
// 不新增协议、不改客户端判定，也不伪造 isOpen。
//
// 无组在窗口内时返回 nil（不发），调用方据此跳过 —— 绝不发空成功包。
func (h *PassHandler) BuildNowEventPassPush(uid int32) []byte {
	if h == nil || h.store == nil {
		return nil
	}
	gid, ok := h.ActivePassGroup(time.Now())
	if !ok {
		return nil
	}
	raw, err := pb.MarshalNowEventPassS2C(&pb.NowEventPassS2C{
		ErrorCode:       int32(pb.Err_Success),
		PassEnterEntity: h.nowEventPassEntity(uid, gid),
	})
	if err != nil || len(raw) == 0 {
		return nil
	}
	return raw
}

// HandleBuyPass 15001 BuyPass{passId} → BuyPass_S2C{errorCode,payId}。
func (h *PassHandler) HandleBuyPass(uid int32, body []byte) ([]byte, *HandlerSync) {
	before := takeSyncSnapshot(h.store, uid)
	f, err := pb.ParseFields(body)
	if err != nil {
		return mustMarshalPass(pb.MarshalBuyPassS2C(&pb.BuyPassS2C{ErrorCode: int32(pb.Err_ParamError)}))
	}
	passID := f.Int32(1)
	g, _, ok := h.passGroupForPass(passID)
	if !ok {
		return mustMarshalPass(pb.MarshalBuyPassS2C(&pb.BuyPassS2C{ErrorCode: int32(pb.Err_ParamError)}))
	}
	row, okRow := h.cfg.GetEventPass(passID)
	if !okRow || row == nil || row.PassType == 1 {
		// 免费通行证不能也不需要购买。
		return mustMarshalPass(pb.MarshalBuyPassS2C(&pb.BuyPassS2C{ErrorCode: int32(pb.Err_ParamError)}))
	}
	_ = g
	if row.PurchaseCost <= 0 {
		return mustMarshalPass(pb.MarshalBuyPassS2C(&pb.BuyPassS2C{ErrorCode: int32(pb.ErrorEnum_ErrorEnum_ServerStateError)}))
	}
	costItemID, costCount, costOK := h.passLevelCost(row.PurchaseCost)
	if !costOK || costItemID <= 0 || costCount <= 0 {
		return mustMarshalPass(pb.MarshalBuyPassS2C(&pb.BuyPassS2C{ErrorCode: int32(pb.ErrorEnum_ErrorEnum_ServerStateError)}))
	}
	st, _, _ := h.store.PassBuyWithCost(uid, passID, costItemID, costCount)
	if st == storage.PassOpAlready {
		return mustMarshalPass(pb.MarshalBuyPassS2C(&pb.BuyPassS2C{ErrorCode: int32(pb.ErrorEnum_ErrorEnum_NoRepeatBuy)}))
	}
	if st == storage.PassOpNoCost {
		return mustMarshalPass(pb.MarshalBuyPassS2C(&pb.BuyPassS2C{ErrorCode: int32(pb.ErrorEnum_ErrorEnum_NotUpToCondition)}))
	}
	if st != storage.PassOpOK {
		return mustMarshalPass(pb.MarshalBuyPassS2C(&pb.BuyPassS2C{ErrorCode: passStatusError(st)}))
	}
	raw, _ := pb.MarshalBuyPassS2C(&pb.BuyPassS2C{ErrorCode: int32(pb.Err_Success), PayID: passID})
	return raw, before.diff(h.store, uid)
}

// HandleReceiveLevelReward 15002 ReceiveLevelReward{passId,levelId}。
func (h *PassHandler) HandleReceiveLevelReward(uid int32, body []byte) ([]byte, *HandlerSync) {
	before := takeSyncSnapshot(h.store, uid)
	f, err := pb.ParseFields(body)
	if err != nil {
		return mustMarshalPass(pb.MarshalReceiveLevelRewardS2C(&pb.ReceiveLevelRewardS2C{ErrorCode: int32(pb.Err_ParamError)}))
	}
	passID, levelID := f.Int32(1), f.Int32(2)
	g, gid, ok := h.passGroupForPass(passID)
	if !ok {
		return mustMarshalPass(pb.MarshalReceiveLevelRewardS2C(&pb.ReceiveLevelRewardS2C{ErrorCode: int32(pb.Err_ParamError)}))
	}
	common, high, _ := h.passIDs(gid)
	mask := passTierCommon
	switch passID {
	case high:
		mask = passTierHigh
	case common:
		mask = passTierCommon
	default:
		// 旧通行证只有免费/高级两档实体；其它 pass 视为参数非法。
		return mustMarshalPass(pb.MarshalReceiveLevelRewardS2C(&pb.ReceiveLevelRewardS2C{ErrorCode: int32(pb.Err_ParamError)}))
	}
	status, rewards := h.claimOne(uid, g, passID, levelID, mask)
	if status != storage.PassOpOK {
		return mustMarshalPass(pb.MarshalReceiveLevelRewardS2C(&pb.ReceiveLevelRewardS2C{
			ErrorCode: passStatusError(status),
			LevelID:   levelID,
		}))
	}
	raw, _ := pb.MarshalReceiveLevelRewardS2C(&pb.ReceiveLevelRewardS2C{
		ErrorCode: int32(pb.Err_Success),
		Rewards:   rewards,
		LevelID:   levelID,
	})
	return raw, before.diff(h.store, uid)
}

// HandleBatchReceive 15004 BatchReceive{ordinaryList,highList}。
func (h *PassHandler) HandleBatchReceive(uid int32, body []byte) ([]byte, *HandlerSync) {
	before := takeSyncSnapshot(h.store, uid)
	f, err := pb.ParseFields(body)
	if err != nil {
		return mustMarshalPass(pb.MarshalBatchReceiveS2C(&pb.BatchReceiveS2C{ErrorCode: int32(pb.Err_ParamError)}))
	}
	g, gid, ok := h.passGroupForID(0)
	if !ok {
		return mustMarshalPass(pb.MarshalBatchReceiveS2C(&pb.BatchReceiveS2C{ErrorCode: int32(pb.Err_ParamError)}))
	}
	common, high, _ := h.passIDs(gid)
	var rewards []*pb.Reward
	var claimed []int32
	for _, levelID := range f.Int32s(1) {
		if st, rw := h.claimOne(uid, g, common, levelID, passTierCommon); st == storage.PassOpOK {
			rewards = append(rewards, rw...)
			claimed = append(claimed, levelID)
		}
	}
	for _, levelID := range f.Int32s(2) {
		if st, rw := h.claimOne(uid, g, high, levelID, passTierHigh); st == storage.PassOpOK {
			rewards = append(rewards, rw...)
			claimed = append(claimed, levelID)
		}
	}
	if len(claimed) == 0 {
		// 一个都没领到：明确失败，绝不返回空成功包。
		return mustMarshalPass(pb.MarshalBatchReceiveS2C(&pb.BatchReceiveS2C{ErrorCode: int32(pb.ErrorEnum_ErrorEnum_NotUpToCondition)}))
	}
	raw, _ := pb.MarshalBatchReceiveS2C(&pb.BatchReceiveS2C{
		ErrorCode: int32(pb.Err_Success),
		Rewards:   rewards,
		LevelIDs:  claimed,
	})
	return raw, before.diff(h.store, uid)
}

// HandleBuyLevel 15003 BuyLevel{addLevel} → BuyLevel_S2C{errorCode,exp}。
func (h *PassHandler) HandleBuyLevel(uid int32, body []byte) ([]byte, *HandlerSync) {
	before := takeSyncSnapshot(h.store, uid)
	f, err := pb.ParseFields(body)
	if err != nil {
		return mustMarshalPass(pb.MarshalBuyLevelS2C(&pb.BuyLevelS2C{ErrorCode: int32(pb.Err_ParamError)}))
	}
	addLevel := f.Int32(1)
	g, gid, ok := h.passGroupForID(0)
	if !ok || addLevel <= 0 {
		return mustMarshalPass(pb.MarshalBuyLevelS2C(&pb.BuyLevelS2C{ErrorCode: int32(pb.Err_ParamError)}))
	}
	common, _, _ := h.passIDs(gid)
	exp := h.buyLevels(uid, g, common, addLevel)
	if exp < 0 {
		return mustMarshalPass(pb.MarshalBuyLevelS2C(&pb.BuyLevelS2C{ErrorCode: passStatusError(storage.PassOpNoCost)}))
	}
	raw, _ := pb.MarshalBuyLevelS2C(&pb.BuyLevelS2C{ErrorCode: int32(pb.Err_Success), Exp: exp})
	return raw, before.diff(h.store, uid)
}

// buyLevels 购买 addLevel 级：按目标级 requireExp 补足经验，消耗 addLevel 个 levelCost。
// 返回购买后的经验；失败返回 -1（零改动）。
func (h *PassHandler) buyLevels(uid int32, g *config.EventPassGroupConfig, passID, addLevel int32) int32 {
	if g == nil || passID <= 0 || addLevel <= 0 || g.LevelCost <= 0 || g.CoinID <= 0 {
		return -1
	}
	cur := h.passExp(uid, g)
	curLevel := h.achievedLevel(passID, cur)
	if int64(curLevel)+int64(addLevel) > math.MaxInt32 {
		return -1
	}
	target := curLevel + addLevel
	need, ok := h.levelExpNeeded(passID, target)
	if !ok || need <= cur {
		return -1
	}
	status, _, _ := h.store.PassBuyLevelExp(uid, g.LevelCost, addLevel, g.CoinID, need-cur)
	if status != storage.PassOpOK {
		return -1
	}
	return need
}

// mustMarshalPass 把（编码结果, error）收敛成字节。
func mustMarshalPass(raw []byte, err error) ([]byte, *HandlerSync) {
	if err != nil {
		return nil, nil
	}
	return raw, nil
}
