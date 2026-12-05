package storage

import (
	"math"
	mathrand "math/rand"
	"time"

	"server/config"
	"server/model"
	"server/pb"
)

// grantActivityRewardLocked 在已持锁前提下按 14 域路由发放单件活动奖励：
// 声望(1013..1017) -> addPrestigeLocked；
// 合法配置目标（货币/经验/装备/战姬/猫球/时装/头像/框/名片/背景/家具/道具）-> grantSingleRewardLocked；
// 其余未入表活动专属代币 -> 兼容账户货币或背包道具兜底。
func grantActivityRewardLocked(s *Store, uid, itemID, amount int32) []*pb.Reward {
	if s == nil || uid <= 0 || itemID <= 0 || amount <= 0 {
		return nil
	}
	p := s.players[uid]
	if p == nil {
		return nil
	}
	cfg := config.GetConfigManager()
	if s.IsPrestigeItem(itemID) {
		s.addPrestigeLocked(uid, itemID, amount)
		return []*pb.Reward{buildTypedReward(cfg, itemID, amount)}
	}
	if cfg != nil && s.IsDeliverableRewardID(itemID, cfg) {
		var grantOut GrantResult
		rnd := mathrand.New(mathrand.NewSource(time.Now().UnixNano()))
		if s.grantSingleRewardLocked(uid, itemID, amount, cfg, rnd, &grantOut) {
			return grantOut.Rewards
		}
	}
	switch itemID {
	case pb.CoinGold:
		p.Gold += int64(amount)
	case pb.CoinDiamond:
		p.Diamond += amount
	case pb.CoinVDiamond:
		p.VDiamond += amount
	case pb.CoinStrength:
		addPlayerPowerLocked(p, amount, time.Now().Unix())
	default:
		s.addItemLockedNoSave(uid, itemID, amount)
	}
	return []*pb.Reward{buildTypedReward(cfg, itemID, amount)}
}

// grantActivityRewardsSliceLocked 在持写锁前提下按 14 域路由发放一组奖励（不单独落盘）。
func grantActivityRewardsSliceLocked(s *Store, uid int32, rewards []*pb.Reward) ([]*pb.PlayerChangeReward, []*model.PlayerItem) {
	if s == nil || len(rewards) == 0 {
		return nil, nil
	}
	for _, r := range rewards {
		if r == nil {
			continue
		}
		grantActivityRewardLocked(s, uid, r.GetDefId(), r.GetCount())
	}
	return nil, nil
}

// t59：活动商店（12010 BuyActGoods）购买原子事务。
//
// 背景：活动币（如活动 28 的 1047）不是登录下发的四种货币（1001/1002/1003/1009），
// 而是**背包道具**——见 p0_store.go DeductCurrency 的 default 分支直接返回 false，
// 而 CurrencyBalance 对非货币 id 回落到 playerItems（本次实测 1047 余额 5000 却
// 被 DeductCurrency 判「不足」即此原因）。旧 12010 用 DeductCurrency 扣活动币，
// 因此活动商店永远买不成。
//
// 复用既有原子范式（与 UseItemAtomic、TryAddPurchaseCount 一致）：把
// 「玩家存在 → 道具库存 → 限购 → 扣活动币 → 累加购买次数 → 发货 → 一次落盘」
// 压进同一把写锁，任一前置不满足则零副作用返回。
//
// 调用方（handler）必须先完成配表预检（商品归属、定价、奖励品类），本函数
// 不解析配表、不做随机。

// BuyActivityGoodsResult 是活动商店购买的原子结果码。
type BuyActivityGoodsResult int32

const (
	// BuyActivityGoodsOK 购买成功：扣减、次数累加、发货与落盘都已完成。
	BuyActivityGoodsOK BuyActivityGoodsResult = iota
	// BuyActivityGoodsNoPlayer 存档无该玩家（内部错误，调用方应答 9998）。
	BuyActivityGoodsNoPlayer
	// BuyActivityGoodsNoCurrency 活动币不足：零改动。
	BuyActivityGoodsNoCurrency
	// BuyActivityGoodsLimit 超出限购：零改动。
	BuyActivityGoodsLimit
)

// BuyActivityGoodsAtomic 原子执行一次活动商店购买。
//
// 参数：costItemID/unitCost 是商品标价币种与其单价（支持 1001/1002/1003/1009/1601/1603
// 一等账户货币及活动币等背包道具）；rewardItemID/rewardAmount 是本次发货（<=0 表示只计次不发货）。
// timesLimit<=0 视为不限购（与 TryAddPurchaseCount 口径一致）。
//
// 返回累加后的购买次数与结果码；结果码非 OK 时内存与存档均无改动。
func (s *Store) BuyActivityGoodsAtomic(uid, storeID, goodsID, num, timesLimit, costItemID, unitCost, rewardItemID, rewardAmount int32) (int32, BuyActivityGoodsResult) {
	newCount, _, res := s.BuyActivityGoodsWithRewardsAtomic(uid, storeID, goodsID, num, timesLimit, costItemID, unitCost, rewardItemID, rewardAmount)
	return newCount, res
}

// BuyActivityGoodsWithRewardsAtomic 是 BuyActivityGoodsAtomic 的完整回包版本：
// 在单把写锁内完成「余额预检 -> 限购校验 -> 货币/道具路由扣减 -> 购买计次 -> 单次 14 域发货 -> 落盘」，
// 返回累加购买次数、已发奖励明细（含 IsNew/Extral/Type/Quality）及结果码。
func (s *Store) BuyActivityGoodsWithRewardsAtomic(uid, storeID, goodsID, num, timesLimit, costItemID, unitCost, rewardItemID, rewardAmount int32) (int32, []*pb.Reward, BuyActivityGoodsResult) {
	if num <= 0 || unitCost < 0 {
		return 0, nil, BuyActivityGoodsNoPlayer
	}
	cost := int64(unitCost) * int64(num)
	if cost < 0 || cost > math.MaxInt32 {
		return 0, nil, BuyActivityGoodsLimit
	}
	if cost > 0 && costItemID <= 0 {
		return 0, nil, BuyActivityGoodsNoPlayer
	}

	newCount, granted, res := func() (int32, []*pb.Reward, BuyActivityGoodsResult) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.players[uid] == nil {
			return 0, nil, BuyActivityGoodsNoPlayer
		}

		nowUnix := time.Now().Unix()
		if cost > 0 && !s.hasCurrencyAtLocked(uid, costItemID, cost, nowUnix) {
			return 0, nil, BuyActivityGoodsNoCurrency
		}

		byStore := s.purchaseBucketLocked(uid)
		byGoods := byStore[storeID]
		if byGoods == nil {
			byGoods = make(map[int32]int32)
			byStore[storeID] = byGoods
		}
		nextBought := int64(byGoods[goodsID]) + int64(num)
		if nextBought > math.MaxInt32 || (timesLimit > 0 && nextBought > int64(timesLimit)) {
			return byGoods[goodsID], nil, BuyActivityGoodsLimit
		}

		// 1) 扣费（统一货币/道具路由）
		if cost > 0 {
			c32 := int32(cost)
			if !s.deductCurrencyAtLocked(uid, costItemID, cost, nowUnix) {
				return 0, nil, BuyActivityGoodsNoCurrency
			}
			s.recordCurrencySpendTaskLocked(uid, costItemID, c32)
			s.recomputeTaskProgressLocked(uid)
		}

		// 2) 累加购买次数（限购真源，重登后仍然有效）
		byGoods[goodsID] += num
		count := byGoods[goodsID]

		// 3) 发货（同一把写锁内单次 14 域路由，避免二次重复铸造）
		var items []*pb.Reward
		if rewardItemID > 0 && rewardAmount > 0 {
			items = grantActivityRewardLocked(s, uid, rewardItemID, rewardAmount)
		}

		// 4) 一次落盘：扣减、次数与发货同生共死
		s.savePlayerLocked(uid)
		return count, items, BuyActivityGoodsOK
	}()
	if res != BuyActivityGoodsOK {
		return newCount, granted, res
	}

	if cost > 0 {
		s.RecordCumConsume(int64(uid), costItemID, cost, ActExtNow())
	}
	return newCount, granted, BuyActivityGoodsOK
}
