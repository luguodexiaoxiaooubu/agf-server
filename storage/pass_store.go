// 通行证域持久化（t74：M15 15000s 旧通行证 + M26 310000s 新版通行证）。
//
// 只持久化「服务端权威事实」：
//   - Bought: 哪些通行证已购买（15001/310004 的状态，重登后 PASS 面板据此显示已解锁）
//   - Claimed: 每个通行证每个等级行的领取位图（1=普通档 2=高级档 4=超级档）
//
// 等级经验**不落盘**：配表 EventpassgroupData_Xls 的 coinId(1029) 就是通行证经验
// 货币，经验余额的唯一权威是玩家背包里该道具的数量（与客户端 PASS 面板显示的
// exp 同源）。这样任何产出口径（活动任务/商城）发的经验都自动生效，不存在
// 「两套经验」互相打架的问题。BuyLevel 则是消耗 levelCost 道具换经验——同样是
// 背包事实，不需要额外状态。
package storage

import (
	mathrand "math/rand"
	"time"

	"server/config"
	"server/model"
	"server/pb"
)

// PassState 是一个账号的通行证域状态（整体进快照 JSON）。
type PassState struct {
	// Bought: passID -> 1（只记录已购买；未购买的键不存在）。
	Bought map[int32]int32 `json:"bought,omitempty"`
	// Claimed: passID -> levelID -> 位图（1 普通 / 2 高级 / 4 超级）。
	Claimed map[int32]map[int32]int32 `json:"claimed,omitempty"`
	// TaskClaimed: taskID -> 1（已领取奖励的通行证任务）。
	TaskClaimed map[int32]int32 `json:"task_claimed,omitempty"`
	// TaskClaimedPeriod: "taskID@periodKey" -> 1（新版舰队计划任务按日/周窗口领取，
	// periodKey 由 handler 按 region 日历生成：日=yyyyMMdd，周=yyyyWww）。
	TaskClaimedPeriod map[string]int32 `json:"task_claimed_period,omitempty"`
	// Migrated 记录是否已完成过旧通行证平移（持久化标记，单次生效，绝不重复铸币）。
	Migrated bool `json:"migrated,omitempty"`
	// MigratedVersion 是迁移规则的持久化版本号：0=未迁移，1=已按 v1 规则（等级折算
	// 经验 + 位图按 levelNum 映射）完成平移。版本号只增不减，重复调用直接 Already。
	MigratedVersion int32 `json:"migrated_version,omitempty"`
	// MigratedOldCoin 是迁移时刻旧经验货币（EventpassgroupData_Xls.coinId=1029）的余额
	// 快照，仅用于审计与报告，不再参与任何发奖判定（消费归零后绝不重补）。
	MigratedOldCoin int32 `json:"migrated_old_coin,omitempty"`
	// LoginDayKey 是最近一次记录的「服务日」键（YYYY-MM-DD，5 点刷新口径，
	// 见 storage/p0_store.go:taskServiceDay），用于同服务日登录去重。
	LoginDayKey string `json:"login_day_key,omitempty"`
	// LoginDays 是按服务日去重的生涯登录天数（funType=37 的长周期口径）。
	LoginDays int32 `json:"login_days,omitempty"`
	// LoginWeekKey / LoginWeekDays 是同一事实的 ISO 周视图：
	// 713101（funType=37、type=702 周窗口）要的是「本周登录了几天」，
	// 用生涯累计会让老账号开局即满进度，因此周计数单独维护。
	LoginWeekKey  string `json:"login_week_key,omitempty"`
	LoginWeekDays int32  `json:"login_week_days,omitempty"`
}

// PassOpStatus 是通行证写操作的业务结论。
type PassOpStatus int

const (
	// PassOpOK 操作生效。
	PassOpOK PassOpStatus = iota
	// PassOpAlready 目标状态已存在（重复购买 / 重复领取），零改动。
	PassOpAlready
	// PassOpNoCost 货币或道具不足，零改动。
	PassOpNoCost
	// PassOpUnknown 账号或配表前置条件不满足，零改动。
	PassOpUnknown
)

func (s *Store) passStateLocked(uid int32) *PassState {
	if s.passStates == nil {
		s.passStates = make(map[int32]*PassState)
	}
	st := s.passStates[uid]
	if st == nil {
		st = &PassState{
			Bought:            make(map[int32]int32),
			Claimed:           make(map[int32]map[int32]int32),
			TaskClaimed:       make(map[int32]int32),
			TaskClaimedPeriod: make(map[string]int32),
		}
		s.passStates[uid] = st
	}
	if st.Bought == nil {
		st.Bought = make(map[int32]int32)
	}
	if st.Claimed == nil {
		st.Claimed = make(map[int32]map[int32]int32)
	}
	if st.TaskClaimed == nil {
		st.TaskClaimed = make(map[int32]int32)
	}
	if st.TaskClaimedPeriod == nil {
		st.TaskClaimedPeriod = make(map[string]int32)
	}
	return st
}

// PassSnapshot 返回该账号通行证状态的只读副本（handler 拼实体用）。
func (s *Store) PassSnapshot(uid int32) PassState {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := PassState{
		Bought:            map[int32]int32{},
		Claimed:           map[int32]map[int32]int32{},
		TaskClaimed:       map[int32]int32{},
		TaskClaimedPeriod: map[string]int32{},
	}
	st := s.passStates[uid]
	if st == nil {
		return out
	}
	for k, v := range st.Bought {
		out.Bought[k] = v
	}
	for passID, levels := range st.Claimed {
		cp := make(map[int32]int32, len(levels))
		for levelID, mask := range levels {
			cp[levelID] = mask
		}
		out.Claimed[passID] = cp
	}
	for k, v := range st.TaskClaimed {
		out.TaskClaimed[k] = v
	}
	for k, v := range st.TaskClaimedPeriod {
		out.TaskClaimedPeriod[k] = v
	}
	out.Migrated = st.Migrated
	out.MigratedVersion = st.MigratedVersion
	out.MigratedOldCoin = st.MigratedOldCoin
	out.LoginDayKey = st.LoginDayKey
	out.LoginDays = st.LoginDays
	out.LoginWeekKey = st.LoginWeekKey
	out.LoginWeekDays = st.LoginWeekDays
	return out
}

// PassBought 报告某通行证是否已购买。
func (s *Store) PassBought(uid, passID int32) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := s.passStates[uid]
	if st == nil {
		return false
	}
	return st.Bought[passID] != 0
}

// PassBuy 把通行证标记为已购买（幂等）。
//
// 支付校验不在本层：真实支付走商城（EventpassgroupData_Xls.passbuyStore =
// 66000001 商品），商城订单链路不属于通行证域。本层只接受「调用方已确认可购买」
// 的结果并落状态，重复购买返回 PassOpAlready。
func (s *Store) PassBuy(uid, passID int32) PassOpStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.players[uid] == nil || passID <= 0 {
		return PassOpUnknown
	}
	st := s.passStateLocked(uid)
	if st.Bought[passID] != 0 {
		return PassOpAlready
	}
	st.Bought[passID] = 1
	s.savePlayerLocked(uid)
	return PassOpOK
}

// PassClaim 原子领取一个等级行的某一档奖励。
//
// 校验 → 发奖 → 落位图 → 一次 saveLocked：状态只可能「都没发生」或「全发生」。
// mask 已在位图里时返回 PassOpAlready 且不发奖（重复领取的权威拦截）。
func (s *Store) PassClaim(uid, passID, levelID, mask int32, rewards []*pb.Reward) (PassOpStatus, []*pb.PlayerChangeReward, []*model.PlayerItem) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.players[uid] == nil || passID <= 0 || levelID <= 0 || mask == 0 {
		return PassOpUnknown, nil, nil
	}
	st := s.passStateLocked(uid)
	levels := st.Claimed[passID]
	if levels == nil {
		levels = make(map[int32]int32)
		st.Claimed[passID] = levels
	}
	if levels[levelID]&mask != 0 {
		return PassOpAlready, nil, nil
	}
	currency, items := grantActivityRewardsSliceLocked(s, uid, rewards)
	levels[levelID] |= mask
	s.savePlayerLocked(uid)
	return PassOpOK, currency, items
}

// PassBuyLevelExp 消耗 levelCostCount 个 levelCostItemID，换取 expGain 点通行证经验。
//
// 经验余额就是 expItemID（配表 group.coinId，实测 1029）的背包数量，因此「升级」
// 等价于给玩家发这个道具。先复核后扣减，全部在同一把写锁内完成：
// 扣费失败零改动，成功则扣费+发经验+一次 saveLocked。
func (s *Store) PassBuyLevelExp(uid, levelCostItemID, levelCostCount, expItemID, expGain int32) (PassOpStatus, []*pb.PlayerChangeReward, []*model.PlayerItem) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.players[uid] == nil || levelCostItemID <= 0 || levelCostCount <= 0 || expItemID <= 0 || expGain <= 0 {
		return PassOpUnknown, nil, nil
	}
	if s.currencyBalanceLocked(uid, levelCostItemID) < levelCostCount {
		return PassOpNoCost, nil, nil
	}
	if !s.deductCurrencyLocked(uid, levelCostItemID, levelCostCount) {
		return PassOpNoCost, nil, nil
	}
	// type=2 是「道具」（pb.Reward.type 客户端按 2 走背包格子）。
	currency, items := s.GrantRewardsLocked(uid, []*pb.Reward{{
		DefId: protoInt32(expItemID),
		Count: protoInt32(expGain),
		Type:  protoInt32(2),
	}})
	s.savePlayerLocked(uid)
	return PassOpOK, currency, items
}

// PassExpBalance 返回通行证经验余额（经验道具背包数量）。
func (s *Store) PassExpBalance(uid, expItemID int32) int32 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.currencyBalanceLocked(uid, expItemID)
}

// PassBuyWithCost 检查并扣除消耗货币（如锻造玉 1002），原子标记购买成功。
// 货币不足时返回 PassOpNoCost，安全拒绝购买，绝不白送高级通行证。
func (s *Store) PassBuyWithCost(uid, passID, costItemID, costCount int32) (PassOpStatus, []*pb.PlayerChangeReward, []*model.PlayerItem) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.players[uid] == nil || passID <= 0 {
		return PassOpUnknown, nil, nil
	}
	st := s.passStateLocked(uid)
	if st.Bought[passID] != 0 {
		return PassOpAlready, nil, nil
	}
	if costItemID > 0 && costCount > 0 {
		if s.currencyBalanceLocked(uid, costItemID) < costCount {
			return PassOpNoCost, nil, nil
		}
		if !s.deductCurrencyLocked(uid, costItemID, costCount) {
			return PassOpNoCost, nil, nil
		}
	}
	st.Bought[passID] = 1
	s.savePlayerLocked(uid)
	var changeRewards []*pb.PlayerChangeReward
	if costItemID > 0 && costCount > 0 {
		changeRewards = append(changeRewards, &pb.PlayerChangeReward{
			DefID: costItemID,
			Count: s.currencyBalanceLocked(uid, costItemID),
		})
	}
	return PassOpOK, changeRewards, nil
}

func clonePassState(src *PassState) *PassState {
	if src == nil {
		return &PassState{
			Bought:            make(map[int32]int32),
			Claimed:           make(map[int32]map[int32]int32),
			TaskClaimed:       make(map[int32]int32),
			TaskClaimedPeriod: make(map[string]int32),
		}
	}
	cp := *src
	cp.Bought = make(map[int32]int32, len(src.Bought))
	for k, v := range src.Bought {
		cp.Bought[k] = v
	}
	cp.Claimed = make(map[int32]map[int32]int32, len(src.Claimed))
	for p, lvMap := range src.Claimed {
		m := make(map[int32]int32, len(lvMap))
		for k, v := range lvMap {
			m[k] = v
		}
		cp.Claimed[p] = m
	}
	cp.TaskClaimed = make(map[int32]int32, len(src.TaskClaimed))
	for k, v := range src.TaskClaimed {
		cp.TaskClaimed[k] = v
	}
	cp.TaskClaimedPeriod = make(map[string]int32, len(src.TaskClaimedPeriod))
	for k, v := range src.TaskClaimedPeriod {
		cp.TaskClaimedPeriod[k] = v
	}
	return &cp
}

// BattlePassGoodsBuySpec 描述商店 3002 购买通行证/舰队计划档位的原子成交参数。
type BattlePassGoodsBuySpec struct {
	StoreID             int32
	GoodsID             int32
	TimesLimit          int32
	Cycle               int32
	CurrencyID          int32
	Cost                int32
	TargetPassID        int32
	UnlockPassIDs       []int32
	RequireBoughtPassID int32
	ForbidBoughtPassID  int32
	ExpItemID           int32
	ExpGainFn           func(curExp int32) int32
	ExtraRewards        []*pb.Reward
}

// BuyBattlePassGoodsAtomic 在单把锁与单分片事务内原子完成：
// 档位校验（防重买 / 差价前提） → 限购计次校验 → 扣币记任务 → 解锁通行证档位 →
// 发放直升等级经验与附加奖励（直接路由至对应权威域，绝不把通行证 ID 写入 playerItems）→
// 同步写入分片 SQLite 后再发布内存态。
func (s *Store) BuyBattlePassGoodsAtomic(uid int32, cfg *config.ConfigManager, spec BattlePassGoodsBuySpec) (int32, StorePurchaseResult, *GrantResult) {
	if s == nil || uid <= 0 || spec.StoreID <= 0 || spec.GoodsID <= 0 || spec.Cost < 0 || spec.TargetPassID <= 0 || len(spec.UnlockPassIDs) == 0 {
		return 0, StorePurchaseInvalidParam, nil
	}

	var (
		outBuyNum int32
		outResult StorePurchaseResult = StorePurchaseStorageErr
		outGrant  *GrantResult
	)

	committed, storageErr := s.runAtomicPlayerShardTx(uid, "[PASS] BuyBattlePassGoodsAtomic", func(p *model.Player) *atomicShardStagePlan {
		if p == nil {
			outBuyNum, outResult = 0, StorePurchaseNoPlayer
			return nil
		}

		var curPass *PassState
		if s.passStates != nil {
			curPass = s.passStates[uid]
		}
		isPassBought := func(pid int32) bool {
			return pid > 0 && curPass != nil && curPass.Bought[pid] != 0
		}
		if isPassBought(spec.TargetPassID) {
			outBuyNum, outResult = 0, StorePurchaseLimit
			return nil
		}
		if spec.ForbidBoughtPassID > 0 && isPassBought(spec.ForbidBoughtPassID) {
			outBuyNum, outResult = 0, StorePurchaseInvalidParam
			return nil
		}
		if spec.RequireBoughtPassID > 0 && !isPassBought(spec.RequireBoughtPassID) {
			outBuyNum, outResult = 0, StorePurchaseInvalidParam
			return nil
		}

		currentBuy, cycleKey, cycleReset := s.evalPurchaseCycleLocked(uid, spec.StoreID, spec.GoodsID, spec.Cycle)
		if spec.TimesLimit > 0 && int64(currentBuy)+1 > int64(spec.TimesLimit) {
			outBuyNum, outResult = currentBuy, StorePurchaseLimit
			return nil
		}

		nowUnix := time.Now().Unix()
		if spec.Cost > 0 && !s.hasCurrencyAtLocked(uid, spec.CurrencyID, int64(spec.Cost), nowUnix) {
			outBuyNum, outResult = currentBuy, StorePurchaseNoCurrency
			return nil
		}

		// 深拷贝隔离写集（包含 Player 解锁切片，避免存储失败污染内存态）。
		ws := s.clonePurchaseWriteSetRLocked(uid, p, nowUnix, spec.StoreID, spec.GoodsID, cycleKey, true)
		stagedPass := clonePassState(curPass)
		for _, pid := range spec.UnlockPassIDs {
			if pid > 0 {
				stagedPass.Bought[pid] = 1
			}
		}
		ws.store.passStates = map[int32]*PassState{uid: stagedPass}

		if spec.Cost > 0 {
			ws.store.deductCurrencyAtLocked(uid, spec.CurrencyID, int64(spec.Cost), nowUnix)
			ws.store.recordCurrencySpendTaskLocked(uid, spec.CurrencyID, spec.Cost)
			ws.store.recomputeTaskProgressLocked(uid)
		}

		byStore := ws.purchases[spec.StoreID]
		if byStore == nil {
			byStore = make(map[int32]int32)
			ws.purchases[spec.StoreID] = byStore
		}
		if cycleReset {
			delete(byStore, spec.GoodsID)
		}
		byStore[spec.GoodsID]++
		newBuyNum := byStore[spec.GoodsID]

		grantOut := &GrantResult{}
		rnd := mathrand.New(mathrand.NewSource(time.Now().UnixNano()))
		if spec.ExpItemID > 0 && spec.ExpGainFn != nil {
			curExp := ws.store.currencyBalanceLocked(uid, spec.ExpItemID)
			if expGain := spec.ExpGainFn(curExp); expGain > 0 {
				if !ws.store.grantSingleRewardLocked(uid, spec.ExpItemID, expGain, cfg, rnd, grantOut) {
					outBuyNum, outResult = currentBuy, StorePurchaseInvalidParam
					return nil
				}
			}
		}
		for _, rw := range spec.ExtraRewards {
			if rw == nil || rw.GetDefId() <= 0 || rw.GetCount() <= 0 {
				continue
			}
			if !ws.store.grantSingleRewardLocked(uid, rw.GetDefId(), rw.GetCount(), cfg, rnd, grantOut) {
				outBuyNum, outResult = currentBuy, StorePurchaseInvalidParam
				return nil
			}
		}

		outBuyNum = currentBuy
		return &atomicShardStagePlan{
			patch: func(shard *storeSnapshot) {
				ws.applyToSnapshot(uid, shard)
				shard.PassStates = map[int32]*PassState{uid: stagedPass}
			},
			commitLocked: func() {
				ws.publishLocked(s, uid, p)
				if s.passStates == nil {
					s.passStates = make(map[int32]*PassState)
				}
				s.passStates[uid] = stagedPass
				outBuyNum = newBuyNum
				outResult = StorePurchaseOK
				outGrant = grantOut
			},
		}
	})
	if !committed {
		if storageErr {
			return outBuyNum, StorePurchaseStorageErr, nil
		}
		return outBuyNum, outResult, nil
	}
	return outBuyNum, outResult, outGrant
}
