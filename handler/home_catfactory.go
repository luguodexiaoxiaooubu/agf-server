package handler

import (
	"log"
	"sort"

	"server/config"
	"server/model"
	"server/pb"
	"server/storage"
)

// ---- 14001 猫球工厂升级（地雷：客户端发送函数名错位）----

// HandleCatFactoryUpgrade 14001 UpgradeCatFactory{} →
// UpgradeCatFactory_S2C{errorCode, catFactory}。
//
// 地雷实测结论（验收 B）：client_dump/protos/Home.proto 里 UpgradeCatFactory 与
// UpgradeCatFactory_S2C 两个 message 都存在，DataManager.lua:379 也确实注册了
// DataManager.OnUpgradeCatFactoryCallBack，上下文在 HomeCatFactoryDataManager:294
// 无条件读 msg.catFactory.level —— 所以**空体回包会崩**，必须 catFactory 满构造。
// 客户端发送侧 RequestCenter.lua:1127 的函数名是 SendMsg_UpgradeCatFactory，
// 与 14005 的 SendMsg_UpgradeResourceShip 只差名词，属可读性坑，不影响线格式。
//
// 语义：{} 表示「开始升级」。校验金币/道具后置 state=1 并写 upgradeStartTime /
// upgradeEndTime（配表 upgradeSecond），立即回包满构造 catFactory；真正的完成由
// 14003 UpgradeCatFactoryFinish 收口。
func (h *HomeHandler) HandleCatFactoryUpgrade(uid int32) []byte {
	var out []byte
	out = nil
	_, err := h.store.WithHomeState(uid, func(st *storage.HomeState, p *model.Player) error {
		h.ensureHomeSeeded(st)
		cat := &st.CatFactory
		if cat.Level >= cat.MaxLevel && cat.MaxLevel > 0 {
			out = pb.MarshalUpgradeCatFactoryRsp(int32(pb.Err_Locked), catWire(cat))
			return errAbort
		}
		if cat.State != 0 {
			out = pb.MarshalUpgradeCatFactoryRsp(int32(pb.Err_Locked), catWire(cat))
			return errAbort
		}
		_, ok := h.cfg.GetCatFactoryLevel(cat.Level + 1)
		if !ok {
			out = pb.MarshalUpgradeCatFactoryRsp(int32(pb.Err_Locked), catWire(cat))
			return errAbort
		}
		// 升级费与升级耗时均按当前等级行（UIHouseFactoryUpgradeCtrl:364-367、
		// UIHomeMainCtrl:191、UIHouseCatFactoryCtrl:384 及 14003 加速计费同源）。
		cur, cok := h.cfg.GetCatFactoryLevel(cat.Level)
		if !cok || cur == nil || !h.store.DeductHomeCostLocked(uid, p, homeItemCost(cur.UpgradeCost)) {
			out = pb.MarshalUpgradeCatFactoryRsp(int32(pb.Err_Insufficient), catWire(cat))
			return errAbort
		}
		now := nowSeconds()
		cat.State = 1
		cat.UpgradeStartTime = now
		cat.UpgradeEndTime = now + cur.UpgradeSecond
		out = pb.MarshalUpgradeCatFactoryRsp(int32(pb.Err_Success), catWire(cat))
		return nil
	})
	if err != nil && out == nil {
		log.Printf("[HOME] 14001 uid=%d: %v", uid, err)
		return pb.MarshalUpgradeCatFactoryRsp(int32(pb.Err_TokenError), catWire(nil))
	}
	return out
}

// ---- 14003 猫球工厂升级完成 ----

// HandleUpgradeCatFactoryFinish 14003 UpgradeCatFactoryFinish{?type} →
// {errorCode, catFactory, rewards, catFactoryExp}。
//
// 客户端只读 errorCode 判成功，随后取 catFactory / catFactoryExp 交给
// HomeDataManager.SetCatFactoryInfoupgradedata —— 但 proto 里这两个是 required，
// 故一律满构造（验收 B）。
//
// 语义：type 是「加速」「普通」之类的完成方式（RequestCenter 里 14003 与 14006
// 共用同一份 Req 结构，tag 1 = type）；这里只按到点与否判定，不消费 type 差值
// （加速道具消耗 OPEN 登记：配表无「加速消耗」真源）。
func (h *HomeHandler) HandleUpgradeCatFactoryFinish(uid int32, body []byte) []byte {
	req, perr := pb.ParseUpgradeCatFactoryFinishReq(body)
	if perr != nil {
		log.Printf("[HOME] 14003 uid=%d 解析失败: %v", uid, perr)
		return pb.MarshalUpgradeCatFactoryFinishRsp(int32(pb.Err_ParamError), catWire(nil), nil, 0)
	}
	var out []byte
	_, err := h.store.WithHomeState(uid, func(st *storage.HomeState, p *model.Player) error {
		h.ensureHomeSeeded(st)
		cat := &st.CatFactory
		if cat.State == 0 {
			out = pb.MarshalUpgradeCatFactoryFinishRsp(int32(pb.Err_Locked), catWire(cat), nil, uint32(cat.Exp))
			return errAbort
		}
		now := nowSeconds()
		if cat.UpgradeEndTime > 0 && now < cat.UpgradeEndTime {
			// t11 未到点：type==0 普通领取 → 仍锁定（保持旧语义）；type!=0 为加速
			// （UIHomeFactoryMessageBoxCtrl:222-238 先验钻石再发 Finish(1)），
			// 按客户端公式照分钟扣钻后立即完成；费用不足零改动拒绝。
			if req.Type == 0 {
				// 未到点：不改状态，但回包仍须满构造（客户端无条件读）。
				out = pb.MarshalUpgradeCatFactoryFinishRsp(int32(pb.Err_Locked), catWire(cat), nil, uint32(cat.Exp))
				return errAbort
			}
			cur, cok := h.cfg.GetCatFactoryLevel(cat.Level)
			if !cok || cur == nil {
				out = pb.MarshalUpgradeCatFactoryFinishRsp(int32(pb.Err_Locked), catWire(cat), nil, uint32(cat.Exp))
				return errAbort
			}
			coinID, amount, ok := homeSpeedupCost(cat.UpgradeEndTime, cur.UpgradeSecond, cur.FastUpgradeCost, now)
			if !ok {
				out = pb.MarshalUpgradeCatFactoryFinishRsp(int32(pb.Err_Locked), catWire(cat), nil, uint32(cat.Exp))
				return errAbort
			}
			if !h.store.DeductHomeCostLocked(uid, p, &config.ItemCostConfig{MoneyCost: config.ItemCostEntries{{ItemID: coinID, CostNum: amount}}}) {
				out = pb.MarshalUpgradeCatFactoryFinishRsp(int32(pb.Err_Insufficient), catWire(cat), nil, uint32(cat.Exp))
				return errAbort
			}
		}
		cfgRow, ok := h.cfg.GetCatFactoryLevel(cat.Level + 1)
		if !ok {
			cfgRow = &config.CatFactoryLevelConfig{Level: cat.Level + 1}
		}
		cat.Level = cfgRow.Level
		cat.State = 0
		cat.UpgradeStartTime = 0
		cat.UpgradeEndTime = 0
		out = pb.MarshalUpgradeCatFactoryFinishRsp(int32(pb.Err_Success), catWire(cat), nil, uint32(cat.Exp))
		_ = req
		return nil
	})
	if err != nil && out == nil {
		log.Printf("[HOME] 14003 uid=%d: %v", uid, err)
		return pb.MarshalUpgradeCatFactoryFinishRsp(int32(pb.Err_TokenError), catWire(nil), nil, 0)
	}
	return out
}

// settleCatFactory 按配表结算猫球工厂经验，累加到 cat.Exp（受 generateExpLimit 截断）。
func (h *HomeHandler) settleCatFactory(cat *storage.CatFactoryState, now int32) {
	cfgRow, ok := h.cfg.GetCatFactoryLevel(cat.Level)
	if !ok || cfgRow.PerTimes <= 0 || cfgRow.PerTimesExp <= 0 {
		if cat.LastReceiveTime <= 0 {
			cat.LastReceiveTime = now
		}
		return
	}
	if cat.LastReceiveTime <= 0 {
		cat.LastReceiveTime = now
		return
	}
	elapsed := now - cat.LastReceiveTime
	if elapsed <= 0 {
		return
	}
	cycles := elapsed / cfgRow.PerTimes
	if cycles <= 0 {
		return
	}
	gain := cycles * cfgRow.PerTimesExp
	if cfgRow.GenerateExpLimit > 0 && cat.Exp+gain > cfgRow.GenerateExpLimit {
		gain = cfgRow.GenerateExpLimit - cat.Exp
	}
	if gain > 0 {
		cat.Exp += gain
	}
	cat.LastReceiveTime = now - elapsed%cfgRow.PerTimes
}

type catFactoryExchangeTier struct {
	expCost int32
	agID    int32
}

// exchangeCatFactoryExp 按当前等级 CatfactorylevelData_Xls 的 expList / armorGirlList
// 贪心兑换经验猫球，扣减 cat.Exp 并返回对应的 RewardWire 列表（实例铸造由调用方统一走 GrantRewardsLocked）。
func (h *HomeHandler) exchangeCatFactoryExp(cat *storage.CatFactoryState) []*pb.RewardWire {
	if h == nil || h.cfg == nil || cat == nil || cat.Exp <= 0 {
		return nil
	}
	cfgRow, ok := h.cfg.GetCatFactoryLevel(cat.Level)
	if !ok || cfgRow == nil {
		return nil
	}
	n := len(cfgRow.ExpList)
	if len(cfgRow.ArmorGirlList) < n {
		n = len(cfgRow.ArmorGirlList)
	}
	if n <= 0 {
		return nil
	}
	tiers := make([]catFactoryExchangeTier, 0, n)
	for i := 0; i < n; i++ {
		expCost := cfgRow.ExpList[i]
		agID := cfgRow.ArmorGirlList[i]
		if expCost <= 0 || agID <= 0 {
			continue
		}
		if _, exists := h.cfg.GetArmorGirl(agID); !exists {
			continue
		}
		tiers = append(tiers, catFactoryExchangeTier{expCost: expCost, agID: agID})
	}
	if len(tiers) == 0 {
		return nil
	}
	sort.SliceStable(tiers, func(i, j int) bool {
		return tiers[i].expCost > tiers[j].expCost
	})
	var rewards []*pb.RewardWire
	for _, tier := range tiers {
		cnt := cat.Exp / tier.expCost
		if cnt <= 0 {
			continue
		}
		cat.Exp -= cnt * tier.expCost
		typ := int32(40)
		qual := int32(1)
		if show, hasShow := h.cfg.GetItemShow(tier.agID); hasShow && show != nil {
			if show.Type > 0 {
				typ = show.Type
			}
			if show.Quality > 0 {
				qual = show.Quality
			}
		}
		rewards = append(rewards, &pb.RewardWire{
			DefID:   tier.agID,
			Count:   cnt,
			Type:    typ,
			Quality: qual,
		})
	}
	return rewards
}
