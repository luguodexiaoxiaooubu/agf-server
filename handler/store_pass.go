package handler

import (
	"math"
	"time"

	"server/config"
	"server/pb"
	"server/storage"
)

// 本文件由 store.go 机械切分而来（零语义变更），承载商店内通行证与月卡商品解析辅助函数。

// IsBattlePassGoods 报告 goodsID 是否对应通行证/舰队计划档位商品（66000001）。
func (h *StoreHandler) IsBattlePassGoods(goodsID int32) bool {
	if h == nil || h.cfg == nil || goodsID <= 0 {
		return false
	}
	goods, ok := h.cfg.GetGoods(goodsID)
	if !ok || goods == nil {
		return false
	}
	_, okBP := h.resolveBattlePassForGoods(0, goods, 0, 0)
	return okBP
}

func computePassAchieveLevelsExpGain(levelReqs []int32, achieveLevels, curExp int32) int32 {
	if achieveLevels <= 0 || len(levelReqs) == 0 {
		return 0
	}
	curLevel := 0
	var maxExp64 int64
	rem := curExp
	for _, req := range levelReqs {
		if req < 0 {
			continue
		}
		maxExp64 += int64(req)
		if rem >= req {
			curLevel++
			rem -= req
		}
	}
	if int64(curExp) >= maxExp64 || maxExp64 > math.MaxInt32 {
		return 0
	}
	var add64 int64
	for i := 0; i < int(achieveLevels) && curLevel+i < len(levelReqs); i++ {
		if req := levelReqs[curLevel+i]; req > 0 {
			add64 += int64(req)
		}
	}
	if maxAdd := maxExp64 - int64(curExp); add64 > maxAdd {
		add64 = maxAdd
	}
	if add64 <= 0 || add64 > math.MaxInt32 {
		return 0
	}
	return int32(add64)
}

func (h *StoreHandler) resolveBattlePassForGoods(storeID int32, goods *config.GoodsConfig, currencyID, cost int32) (storage.BattlePassGoodsBuySpec, bool) {
	var zero storage.BattlePassGoodsBuySpec
	if h == nil || h.cfg == nil || goods == nil {
		return zero, false
	}

	// 1. 优先匹配当前激活期新版舰队计划，再回退遍历其余期数（BattlepassnewgroupData_Xls / BattlepassnewData_Xls: 91260011..91260016）。
	allGroupIDs := h.cfg.BattlePassNewGroupIDs()
	orderedGroupIDs := make([]int32, 0, len(allGroupIDs)+1)
	activeRes := h.cfg.ResolveBattlePassNewAt(time.Now().Unix())
	if activeRes.GroupID > 0 {
		orderedGroupIDs = append(orderedGroupIDs, activeRes.GroupID)
	}
	for _, gid := range allGroupIDs {
		if gid != activeRes.GroupID {
			orderedGroupIDs = append(orderedGroupIDs, gid)
		}
	}
	for _, gid := range orderedGroupIDs {
		g, gok := h.cfg.GetBattlePassNewGroup(gid)
		if !gok || g == nil {
			continue
		}
		var commonID, highID, superID int32
		for _, pid := range h.cfg.BattlePassNewIDsForGroup(gid) {
			p, pok := h.cfg.GetBattlePassNew(pid)
			if !pok || p == nil {
				continue
			}
			switch p.PassType {
			case 1:
				commonID = p.ID
			case 2:
				highID = p.ID
			case 3:
				superID = p.ID
			}
		}

		isBasic := goods.ID == g.BasicGoodsID
		isAdvance := goods.ID == g.AdvanceGoodsID
		isExtra := goods.ID == g.ExtraGoodsID
		if !isBasic && !isAdvance && !isExtra {
			if row, rok := h.cfg.GetBattlePassNew(goods.ItemID); rok && row != nil {
				for _, cid := range h.cfg.BattlePassNewIDsForGroup(gid) {
					if cid == row.ID {
						switch {
						case goods.ID == row.PassGoodsID && row.PassType == 2:
							isBasic = true
						case goods.ID == row.PassGoodsID && row.PassType == 3:
							isAdvance = true
						case goods.ID == row.ExtraMoney && row.PassType == 3:
							isExtra = true
						}
						break
					}
				}
			}
		}
		if !isBasic && !isAdvance && !isExtra {
			continue
		}

		spec := storage.BattlePassGoodsBuySpec{
			StoreID:    storeID,
			GoodsID:    goods.ID,
			TimesLimit: goods.Times,
			Cycle:      storage.PurchaseCycleOf(goods.RefreshType),
			CurrencyID: currencyID,
			Cost:       cost,
		}
		if isBasic {
			if highID <= 0 {
				return zero, false
			}
			spec.TargetPassID = highID
			spec.UnlockPassIDs = []int32{highID}
			spec.ForbidBoughtPassID = superID
			return spec, true
		}
		if superID <= 0 {
			return zero, false
		}
		spec.TargetPassID = superID
		if highID > 0 {
			spec.UnlockPassIDs = []int32{highID, superID}
		} else {
			spec.UnlockPassIDs = []int32{superID}
		}
		if isExtra {
			spec.RequireBoughtPassID = highID
		} else if highID > 0 {
			spec.ForbidBoughtPassID = highID
		}
		if g.AchieveLevels > 0 && g.ExpID > 0 && commonID > 0 {
			rows := h.cfg.BattlePassNewLevelsForPass(commonID)
			reqs := make([]int32, 0, len(rows))
			for _, r := range rows {
				if r != nil {
					reqs = append(reqs, r.RequireExp)
				}
			}
			spec.ExpItemID = g.ExpID
			ach := g.AchieveLevels
			spec.ExpGainFn = func(curExp int32) int32 {
				return computePassAchieveLevelsExpGain(reqs, ach, curExp)
			}
		}
		for _, sr := range []struct{ id, cnt int32 }{
			{g.SuperReward1, g.SuperRewardAmount1},
			{g.SuperReward2, g.SuperRewardAmount2},
			{g.SuperReward3, g.SuperRewardAmount3},
		} {
			if sr.id > 0 && sr.cnt > 0 {
				spec.ExtraRewards = append(spec.ExtraRewards, h.buildReward(sr.id, sr.cnt))
			}
		}
		return spec, true
	}

	// 2. 兼容旧版通行证 EventpassData_Xls（91260001..91260003）。
	for _, ep := range h.cfg.AllEventPasses() {
		if ep == nil || (goods.ID != ep.PassGoodsID && goods.ID != ep.ExtraMoney) {
			continue
		}
		if ep.PassType == 1 {
			return zero, false
		}
		var commonID, highID, superID int32
		var groupCfg *config.EventPassGroupConfig
		for _, gid := range h.cfg.EventPassGroupIDs() {
			g, ok := h.cfg.GetEventPassGroup(gid)
			if !ok || g == nil {
				continue
			}
			matched := false
			for _, pid := range h.cfg.EventPassIDsForGroup(gid) {
				row, rok := h.cfg.GetEventPass(pid)
				if !rok || row == nil {
					continue
				}
				if pid == ep.ID {
					matched = true
				}
				switch row.PassType {
				case 1:
					commonID = row.ID
				case 2:
					highID = row.ID
				case 3:
					superID = row.ID
				}
			}
			if matched {
				groupCfg = g
				break
			}
		}
		spec := storage.BattlePassGoodsBuySpec{
			StoreID:      storeID,
			GoodsID:      goods.ID,
			TimesLimit:   goods.Times,
			Cycle:        storage.PurchaseCycleOf(goods.RefreshType),
			CurrencyID:   currencyID,
			Cost:         cost,
			TargetPassID: ep.ID,
		}
		if ep.PassType == 3 && highID > 0 {
			spec.UnlockPassIDs = []int32{highID, ep.ID}
			if goods.ID == ep.ExtraMoney {
				spec.RequireBoughtPassID = highID
			} else {
				spec.ForbidBoughtPassID = highID
			}
		} else {
			spec.UnlockPassIDs = []int32{ep.ID}
			if ep.PassType == 2 && superID > 0 {
				spec.ForbidBoughtPassID = superID
			}
		}
		if groupCfg != nil && ep.AchieveLevels > 0 && groupCfg.CoinID > 0 && commonID > 0 {
			rows := h.cfg.EventPassLevelsForPass(commonID)
			reqs := make([]int32, 0, len(rows))
			for _, r := range rows {
				if r != nil {
					reqs = append(reqs, r.RequireExp)
				}
			}
			spec.ExpItemID = groupCfg.CoinID
			ach := ep.AchieveLevels
			spec.ExpGainFn = func(curExp int32) int32 {
				return computePassAchieveLevelsExpGain(reqs, ach, curExp)
			}
		}
		for _, rw := range ep.PurchaseReward {
			if rw.ItemID > 0 && rw.RewardNum > 0 {
				spec.ExtraRewards = append(spec.ExtraRewards, h.buildReward(rw.ItemID, rw.RewardNum))
			}
		}
		return spec, true
	}

	return zero, false
}

var _ = errStoreSys

// isUnlimitedStaminaGoods 判断商品是否属于取消购买次数上限的体力商品。
// 依据：PhysicalconversionData_Xls id=2 指名的 91108005（63000001 商店 30 钻石买 60 体力）。
func isUnlimitedStaminaGoods(goodsID int32, itemID int32) bool {
	return goodsID == 91108005 || itemID == int32(pb.CoinStrength)
}

// IsMonthCardGoods reports whether goodsID resolves to a MonthCardData entry (by ItemID or GoodsID).
func (h *StoreHandler) IsMonthCardGoods(goodsID int32) bool {
	if h == nil || h.cfg == nil || goodsID <= 0 {
		return false
	}
	if goods, ok := h.cfg.GetGoods(goodsID); ok && goods != nil {
		_, isMC := h.resolveMonthCardForGoods(goods)
		return isMC
	}
	_, isMC := h.monthCardByGoodsID(goodsID)
	return isMC
}

func (h *StoreHandler) monthCardByGoodsID(goodsID int32) (*config.MonthCardDataEntry, bool) {
	if goodsID <= 0 {
		return nil, false
	}
	if h != nil && h.cfg != nil {
		if mc, ok := h.cfg.GetMonthCardByGoodsID(goodsID); ok && mc != nil {
			return mc, true
		}
	}
	return config.GetMonthCardByGoodsID(goodsID)
}

func (h *StoreHandler) resolveMonthCardForGoods(g *config.GoodsConfig) (*config.MonthCardDataEntry, bool) {
	if g == nil {
		return nil, false
	}
	if h != nil && h.cfg != nil {
		if mc, ok := h.cfg.GetMonthCard(g.ItemID); ok && mc != nil {
			return mc, true
		}
		if mc, ok := h.cfg.GetMonthCardByGoodsID(g.ID); ok && mc != nil {
			return mc, true
		}
	}
	if mc, ok := config.GetMonthCardData(g.ItemID); ok && mc != nil {
		return mc, true
	}
	if mc, ok := config.GetMonthCardByGoodsID(g.ID); ok && mc != nil {
		return mc, true
	}
	return nil, false
}

func (h *StoreHandler) monthCardRewardSlices(mc *config.MonthCardDataEntry) (buyRw, dailyRw []*pb.Reward) {
	if mc == nil {
		return nil, nil
	}
	for _, rw := range mc.BuyReward {
		if rw.ItemID > 0 && rw.RewardNum > 0 {
			buyRw = append(buyRw, h.buildReward(rw.ItemID, rw.RewardNum))
		}
	}
	for _, rw := range mc.DailyReward {
		if rw.ItemID > 0 && rw.RewardNum > 0 {
			dailyRw = append(dailyRw, h.buildReward(rw.ItemID, rw.RewardNum))
		}
	}
	return buyRw, dailyRw
}

var _ = errStoreSys
