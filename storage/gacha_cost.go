package storage

// 抽卡扣费、概率掷骰与阶梯里程奖励（由 gacha.go 拆分）

import (
	"math/rand"
	"time"

	"server/config"
	"server/model"
	"server/pb"
)

// gachaCostSummary records the exact cost deducted by consumeGachaCostLocked.
type gachaCostSummary struct {
	ticketID    int32
	ticketCount int32
	diamond     int32
}

// consumeGachaCostLocked 按“专用券优先、缺券走真实货架价”扣费。
// single=true 用 ticket/num 单抽价，false 用 ticket0/num0 十连价；
// poolType 4/6/8 的十连缺少专用券时使用 goods[2] 的 costId/costAmount。
// 成功时返回实际扣费明细与 true；任一不足返回零值与 false 且不改动。
func (s *Store) consumeGachaCostLocked(uid int32, cfg *config.CardpoolConfig, n int) (gachaCostSummary, bool) {
	if cfg == nil || s.players[uid] == nil || (n != 1 && n != 10) {
		return gachaCostSummary{}, false
	}
	single := n == 1
	// t77：step 池（poolType=4）客户端只提供十连，单抽无真实价格；
	// ticket=[-1] 是「不支持单抽」哨兵，items[1][1] 只是残留值。
	// 单抽在此直接 fail-closed（上层转 ErrGachaNoFunds），零副作用。
	// 判据必须落池型：ticket>0 通用门控曾致 13 回归（994 类 ticket=-1 即钻石价）。
	if single && cfg != nil && cfg.PoolType == 4 {
		return gachaCostSummary{}, false
	}
	var ticketID, ticketNeed int32
	if single {
		if len(cfg.Ticket) > 0 {
			ticketID = cfg.Ticket[0]
		}
		if len(cfg.Num) > 0 {
			ticketNeed = cfg.Num[0]
		}
	} else {
		if len(cfg.Ticket0) > 0 {
			ticketID = cfg.Ticket0[0]
		}
		if len(cfg.Num0) > 0 {
			ticketNeed = cfg.Num0[0]
		}
	}
	if ticketID > 0 && ticketNeed > 0 && s.itemCountLocked(uid, ticketID) >= ticketNeed {
		s.takeItemLocked(uid, ticketID, ticketNeed)
		return gachaCostSummary{ticketID: ticketID, ticketCount: ticketNeed}, true
	}
	// 7007 有限次数自选池（specialGachaCount>0, ticket=[-1], ticket0=[1987..1991]）优先消耗专用十连券。
	if single && cfg.SpecialGachaCount > 0 && ticketID <= 0 && len(cfg.Ticket0) > 0 && cfg.Ticket0[0] > 0 {
		t0 := cfg.Ticket0[0]
		n0 := int32(1)
		if len(cfg.Num0) > 0 && cfg.Num0[0] > 0 {
			n0 = cfg.Num0[0]
		}
		if s.itemCountLocked(uid, t0) >= n0 {
			s.takeItemLocked(uid, t0, n0)
			return gachaCostSummary{ticketID: t0, ticketCount: n0}, true
		}
	}
	if !single && cfg != nil && (cfg.PoolType == 4 || cfg.PoolType == 6 || cfg.PoolType == 8) {
		if len(cfg.Goods) < 2 || cfg.Goods[1] <= 0 {
			return gachaCostSummary{}, false
		}
		goods, ok := config.GetConfigManager().GetGoods(cfg.Goods[1])
		if !ok || goods == nil || goods.ItemID != ticketID || goods.ItemAmount != ticketNeed ||
			len(goods.CostID) != 1 || len(goods.CostAmount) != 1 {
			return gachaCostSummary{}, false
		}
		costID, costCount := goods.CostID[0], goods.CostAmount[0]
		if costID <= 0 || costCount <= 0 || s.currencyBalanceLocked(uid, costID) < costCount {
			return gachaCostSummary{}, false
		}
		if costID == pb.CoinDiamond {
			if !s.deductCurrencyLocked(uid, costID, costCount) {
				return gachaCostSummary{}, false
			}
			s.players[uid].UpdatedAt = time.Now().Unix()
			return gachaCostSummary{diamond: costCount}, true
		}
		if s.itemCountLocked(uid, costID) < costCount {
			return gachaCostSummary{}, false
		}
		s.takeItemLocked(uid, costID, costCount)
		return gachaCostSummary{ticketID: costID, ticketCount: costCount}, true
	}
	// 普通池单抽缺券仍走 items[1] 的钻石价。
	if single && len(cfg.Items) >= 2 && len(cfg.Items[1]) >= 2 {
		dNeed := cfg.Items[1][1]
		if dNeed > 0 && s.players[uid].Diamond >= dNeed {
			s.players[uid].Diamond -= dNeed
			s.players[uid].UpdatedAt = time.Now().Unix()
			return gachaCostSummary{diamond: dNeed}, true
		}
	}
	return gachaCostSummary{}, false
}

// itemCountLocked 读背包数量（调用方持锁）。
func (s *Store) itemCountLocked(uid, itemID int32) int32 {
	if bucket := s.playerItems[uid]; bucket != nil {
		if it := bucket[itemID]; it != nil {
			return it.Count
		}
	}
	return 0
}

// takeItemLocked 扣背包（调用方持锁且已验足；updateTime 严格递增复用道具时钟）。
func (s *Store) takeItemLocked(uid, itemID, count int32) {
	if bucket := s.playerItems[uid]; bucket != nil {
		if it := bucket[itemID]; it != nil {
			it.Count -= count
			if it.Count < 0 {
				it.Count = 0
			}
			it.UpdateTime = s.nextItemUpdateTimeLocked()
			if it.Count == 0 {
				delete(bucket, itemID)
			}
		}
	}
}

// tutorialZeroFourOutcomeLocked 构造 1-10 招募教学（guideId=8，池 1 首次免费单抽）
// 必出「狐狸」零四（10000007，rare=4）的结果，并按 4 星结果同步更新保底状态与下发 star5。
func (s *Store) tutorialZeroFourOutcomeLocked(cfg *config.CardpoolConfig, st *GachaPoolState, owned map[int32]bool) GachaDrawOutcome {
	tier := tierOf(cfg, tutorialGachaZeroFourID)
	if tier >= 5 {
		st.Star5Pity = 0
		st.Star4Pity = 0
	} else if tier == 4 {
		st.Star5Pity++
		st.Star4Pity = 0
	} else {
		st.Star5Pity++
		st.Star4Pity++
	}
	st.Star5 = star5DisplayPercent(cfg, st.Star5Pity)
	return GachaDrawOutcome{
		Tier:      tier,
		AGTableID: tutorialGachaZeroFourID,
		IsNew:     !owned[tutorialGachaZeroFourID],
	}
}

func pool1HasShinobu(st *GachaPoolState) bool {
	if st == nil {
		return false
	}
	for _, h := range st.History {
		for _, r := range h.Rewards {
			if r.DefID == pool1RookieShinobuID {
				return true
			}
		}
	}
	return false
}

// rookieShinobuOutcomeLocked 构造池 1 新手「前10次招募必出[风魔]忍」(10000043, rare=5) 的保底结果。
func (s *Store) rookieShinobuOutcomeLocked(cfg *config.CardpoolConfig, st *GachaPoolState, owned map[int32]bool) GachaDrawOutcome {
	tier := tierOf(cfg, pool1RookieShinobuID)
	st.Star5Pity = 0
	st.Star4Pity = 0
	st.Star5 = star5DisplayPercent(cfg, st.Star5Pity)
	if cfg != nil && cfg.Extract > 0 {
		st.Extract = cfg.Extract
	}
	return GachaDrawOutcome{
		Tier:      tier,
		AGTableID: pool1RookieShinobuID,
		IsNew:     !owned[pool1RookieShinobuID],
		Pity:      true,
	}
}

// rollOneLocked 掷一抽：档位->UP->保底->选人（调用方持锁，owned 含本连已出新 AG）。
// t4：档位掷骰叠加 5 星渐进保底（star5UrEffBp），5 星吃档自低档起
// （r 先缩，sr 保绝对宽度直至 r 耗尽）；SpecialCharacter 保底（A4）优先。
// 返回前统一推进 Star5Pity（命中 5 星清零）并刷新下发 star5。
func (s *Store) rollOneLocked(cfg *config.CardpoolConfig, st *GachaPoolState, owned map[int32]bool, rnd *rand.Rand) GachaDrawOutcome {
	return s.rollOneLockedWithForcedTier(cfg, st, owned, 0, rnd)
}

func (s *Store) rollOneLockedWithForcedTier(cfg *config.CardpoolConfig, st *GachaPoolState, owned map[int32]bool, forcedTier int32, rnd *rand.Rand) GachaDrawOutcome {
	tier := forcedTier
	if tier < 3 || tier > 5 {
		urEff := star5UrEffBp(cfg, st.Star5Pity)
		// 档位（第一套万分比，A2；ur 段按渐进值从顶部取，r/sr 自底部锚定）。
		tier = int32(3)
		if v := rnd.Intn(10000); v >= int(10000-urEff) {
			tier = 5
		} else if v >= int(10000-urEff-cfg.SrProb) {
			tier = 4
		}
		// 4星保底（每10次招募内至少获得1名4星或以上战姬）：
		// 连续 9 抽未得 4/5 星后，第 10 抽若 roll 到 3 星，则强制升至 4 星。
		if st.Star4Pity >= 9 && tier < 4 {
			tier = 4
		}
		// extract 硬保底（Details2：如 994..998 的 50 抽必出 5 星，991/999 的 10 抽必出 5 星）。
		if cfg.Extract > 0 && st.Extract <= 1 {
			tier = 5
		}
	}
	// 保底（A4）：特殊池（specialCharacter>0 且 protect>0）连败达线则强制。
	if cfg.SpecialCharacter > 0 && cfg.SpecialCharacterProtect > 0 {
		if st.PityCount+1 >= cfg.SpecialCharacterProtect {
			st.PityCount = 0
			forcedSpecTier := tierOf(cfg, cfg.SpecialCharacter)
			if forcedSpecTier >= 5 {
				st.Star5Pity = 0
				st.Star4Pity = 0
				if cfg.Extract > 0 {
					st.Extract = cfg.Extract
				}
			} else {
				st.Star5Pity++
				if forcedSpecTier == 4 {
					st.Star4Pity = 0
				} else {
					st.Star4Pity++
				}
				if cfg.Extract > 0 && st.Extract > 1 {
					st.Extract--
				}
			}
			st.Star5 = star5DisplayPercent(cfg, st.Star5Pity)
			return GachaDrawOutcome{Tier: forcedSpecTier, AGTableID: cfg.SpecialCharacter, IsNew: !owned[cfg.SpecialCharacter], IsUP: true, Pity: true}
		}
	}
	agID, isUP := pickGachaAGWithOwned(cfg, tier, owned, rnd)
	oc := GachaDrawOutcome{Tier: tier, AGTableID: agID, IsNew: !owned[agID], IsUP: isUP}
	if cfg.SpecialCharacter > 0 && cfg.SpecialCharacterProtect > 0 {
		if agID == cfg.SpecialCharacter {
			st.PityCount = 0
		} else {
			st.PityCount++
		}
	}
	if tier >= 5 {
		st.Star5Pity = 0
		st.Star4Pity = 0
		if cfg.Extract > 0 {
			st.Extract = cfg.Extract
		}
	} else if tier == 4 {
		st.Star5Pity++
		st.Star4Pity = 0
		if cfg.Extract > 0 && st.Extract > 1 {
			st.Extract--
		}
	} else {
		st.Star5Pity++
		st.Star4Pity++
		if cfg.Extract > 0 && st.Extract > 1 {
			st.Extract--
		}
	}
	st.Star5 = star5DisplayPercent(cfg, st.Star5Pity)
	return oc
}

// tierOf 取 UP/保底角色的 rare 档（配表无则回落 ur=5）。
func tierOf(cfg *config.CardpoolConfig, agID int32) int32 {
	if agCfg, ok := config.GetConfigManager().GetArmorGirl(agID); ok && agCfg != nil && agCfg.Rare >= 3 && agCfg.Rare <= 5 {
		return agCfg.Rare
	}
	return 5
}

// pickGachaAG 在档位内选人：UP 命中率 weight/10000（A3），余下均匀。
func pickGachaAG(cfg *config.CardpoolConfig, tier int32, rnd *rand.Rand) (int32, bool) {
	return pickGachaAGWithOwned(cfg, tier, nil, rnd)
}

func pickGachaAGWithOwned(cfg *config.CardpoolConfig, tier int32, owned map[int32]bool, rnd *rand.Rand) (int32, bool) {
	mgr := config.GetConfigManager()
	// HitAtOnce（poolType==6，991/999）：获得 5 星战姬时优先必出未解锁战姬，全拥有后再随机。
	if cfg.PoolType == 6 && tier == 5 {
		pool := mgr.PoolTierArmorGirlIDs(cfg.ID, 5)
		if len(owned) > 0 {
			var unowned []int32
			for _, id := range pool {
				if !owned[id] {
					unowned = append(unowned, id)
				}
			}
			if len(unowned) > 0 {
				return unowned[rnd.Intn(len(unowned))], false
			}
		}
		if len(pool) > 0 {
			return pool[rnd.Intn(len(pool))], false
		}
	}
	// UP 候选限定本池 UPcharacter 且其 rare==tier（跨档 UP 按字面忽略）。
	var upIDs []int32
	var upW []int32
	for i, id := range cfg.UPCharacter {
		if id <= 0 {
			continue
		}
		w := int32(0)
		if i < len(cfg.UPCharacterWeight) {
			w = cfg.UPCharacterWeight[i]
		}
		if w <= 0 {
			continue
		}
		if agCfg, ok := mgr.GetArmorGirl(id); ok && agCfg != nil && agCfg.Rare == tier {
			upIDs = append(upIDs, id)
			upW = append(upW, w)
		}
	}
	if len(upIDs) > 0 {
		total := int32(0)
		for _, w := range upW {
			total += w
		}
		if total > 0 {
			if v := rnd.Intn(10000); int32(v) < total {
				// 落在 UP 权重带内：按权重比选其一。
				pick := rnd.Intn(int(total))
				acc := int32(0)
				for i, w := range upW {
					acc += w
					if int32(pick) < acc {
						return upIDs[i], true
					}
				}
				return upIDs[len(upIDs)-1], true
			}
		}
	}
	pool := mgr.PoolTierArmorGirlIDs(cfg.ID, tier)
	// 排除 UP（非 UP 命中走均匀，避免 UP 双算）。
	upSet := make(map[int32]bool, len(upIDs))
	for _, id := range upIDs {
		upSet[id] = true
	}
	var rest []int32
	for _, id := range pool {
		if !upSet[id] {
			rest = append(rest, id)
		}
	}
	if len(rest) == 0 {
		rest = pool
	}
	if len(rest) == 0 {
		return 0, false // 调用方验空（ErrGachaNoTierPool）
	}
	return rest[rnd.Intn(len(rest))], false
}

// ClaimStepReward 原子执行抽卡阶段里程领取：校验阈值、防重、按 14-domain 路由发奖并记录已领。
func (s *Store) ClaimStepReward(uid, poolID, mileID int32, cfg *config.StepGachaMileConfig) (*GachaPoolState, *model.PlayerItem, error) {
	st, _, item, err := s.ClaimStepRewardWithGrant(uid, poolID, mileID, cfg)
	return st, item, err
}

// ClaimStepRewardWithGrant 执行抽卡阶段里程领取并返回完整 14-domain GrantResult（供 HTTP/TCP 推 10011）。
func (s *Store) ClaimStepRewardWithGrant(uid, poolID, mileID int32, cfg *config.StepGachaMileConfig) (*GachaPoolState, *GrantResult, *model.PlayerItem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if cfg == nil || cfg.StepGroup != poolID || cfg.ID != mileID || s.players[uid] == nil ||
		cfg.NeedStepMile <= 0 || cfg.RewardItemID <= 0 || cfg.RewardCount <= 0 {
		return nil, nil, nil, ErrGachaStepInvalidPool
	}

	st := seedGachaState(poolID)
	if current := s.playerGacha[uid][poolID]; current != nil {
		st = copyGachaPoolState(current)
	}
	if st.GachaAmount < cfg.NeedStepMile {
		return nil, nil, nil, ErrGachaStepThresholdNotMet
	}

	for _, id := range st.ScoreChangeRewardIds {
		if id == mileID {
			return nil, nil, nil, ErrGachaStepAlreadyClaimed
		}
	}

	var item *model.PlayerItem
	grantOut := &GrantResult{}
	if cfg.RewardItemID > 0 && cfg.RewardCount > 0 {
		rnd := rand.New(rand.NewSource(time.Now().UnixNano()))
		if !s.grantSingleRewardLocked(uid, cfg.RewardItemID, cfg.RewardCount, config.GetConfigManager(), rnd, grantOut) {
			return nil, nil, nil, ErrGachaStepInvalidPool
		}
		if bucket := s.playerItems[uid]; bucket != nil {
			if cur := bucket[cfg.RewardItemID]; cur != nil {
				cpItem := *cur
				item = &cpItem
			}
		}
	}

	st.ScoreChangeRewardIds = append(st.ScoreChangeRewardIds, mileID)
	if s.playerGacha == nil {
		s.playerGacha = make(map[int32]map[int32]*GachaPoolState)
	}
	if s.playerGacha[uid] == nil {
		s.playerGacha[uid] = make(map[int32]*GachaPoolState)
	}
	s.playerGacha[uid][poolID] = st
	s.savePlayerLocked(uid)

	return copyGachaPoolState(st), grantOut, item, nil
}
