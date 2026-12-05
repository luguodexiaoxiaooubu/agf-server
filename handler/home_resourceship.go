package handler

import (
	"log"

	"server/config"
	"server/model"
	"server/pb"
	"server/storage"
)

// ---- 14005 / 14006 资源舰 ----

// HandleUpgradeResourceShip 14005 UpgradeResourceShip{} →
// {errorCode, resourceShipInfo}。
func (h *HomeHandler) HandleUpgradeResourceShip(uid int32) []byte {
	var out []byte
	_, err := h.store.WithHomeState(uid, func(st *storage.HomeState, p *model.Player) error {
		h.ensureHomeSeeded(st)
		sh := &st.ResourceShip
		if sh.State != 0 || (sh.MaxLevel > 0 && sh.Level >= sh.MaxLevel) {
			out = pb.MarshalUpgradeResourceShipRsp(int32(pb.Err_Locked), shipWire(sh))
			return errAbort
		}
		_, ok := h.cfg.GetResourceShipLevel(sh.Level + 1)
		if !ok {
			out = pb.MarshalUpgradeResourceShipRsp(int32(pb.Err_Locked), shipWire(sh))
			return errAbort
		}
		// 升级费与升级耗时均按当前等级行（UIHouseFactoryUpgradeCtrl:401-404、
		// UIHomeMainCtrl:233、UIHouseCatFactoryCtrl:481 及 14006 加速计费同源）。
		cur, cok := h.cfg.GetResourceShipLevel(sh.Level)
		if !cok || cur == nil || !h.store.DeductHomeCostLocked(uid, p, homeItemCost(cur.UpgradeCost)) {
			out = pb.MarshalUpgradeResourceShipRsp(int32(pb.Err_Insufficient), shipWire(sh))
			return errAbort
		}
		now := nowSeconds()
		sh.State = 1
		sh.UpgradeStartTime = now
		sh.UpgradeEndTime = now + cur.UpgradeSecond
		out = pb.MarshalUpgradeResourceShipRsp(int32(pb.Err_Success), shipWire(sh))
		return nil
	})
	if err != nil && out == nil {
		log.Printf("[HOME] 14005 uid=%d: %v", uid, err)
		return pb.MarshalUpgradeResourceShipRsp(int32(pb.Err_TokenError), shipWire(nil))
	}
	return out
}

// HandleUpgradeResourceShipFinish 14006 UpgradeResourceShipFinish{?type} →
// {errorCode, resourceShipInfo, rewards, resourceShipGold, resourceShipDiamond}。
func (h *HomeHandler) HandleUpgradeResourceShipFinish(uid int32, body []byte) []byte {
	req, perr := pb.ParseUpgradeResourceShipFinishReq(body)
	if perr != nil {
		log.Printf("[HOME] 14006 uid=%d 解析失败: %v", uid, perr)
		return pb.MarshalUpgradeResourceShipFinishRsp(int32(pb.Err_ParamError), shipWire(nil), nil, 0, 0)
	}
	var out []byte
	_, err := h.store.WithHomeState(uid, func(st *storage.HomeState, p *model.Player) error {
		h.ensureHomeSeeded(st)
		sh := &st.ResourceShip
		if sh.State == 0 {
			out = pb.MarshalUpgradeResourceShipFinishRsp(int32(pb.Err_Locked), shipWire(sh), nil, uint32(sh.Gold), uint32(sh.Diamond))
			return errAbort
		}
		now := nowSeconds()
		if sh.UpgradeEndTime > 0 && now < sh.UpgradeEndTime {
			// t11：客户端 14006 发送侧写死 type=1（RequestCenter.lua:1203），故
			// type 无意义，到点即免费完成、未到点一律按加速扣钻完成（费用不足
			// 拒绝且零改动）。与 14003 同一公式（homeSpeedupCost）。
			cur, cok := h.cfg.GetResourceShipLevel(sh.Level)
			if !cok || cur == nil {
				out = pb.MarshalUpgradeResourceShipFinishRsp(int32(pb.Err_Locked), shipWire(sh), nil, uint32(sh.Gold), uint32(sh.Diamond))
				return errAbort
			}
			coinID, amount, ok := homeSpeedupCost(sh.UpgradeEndTime, cur.UpgradeSecond, cur.FastUpgradeCost, now)
			if !ok {
				out = pb.MarshalUpgradeResourceShipFinishRsp(int32(pb.Err_Locked), shipWire(sh), nil, uint32(sh.Gold), uint32(sh.Diamond))
				return errAbort
			}
			if !h.store.DeductHomeCostLocked(uid, p, &config.ItemCostConfig{MoneyCost: config.ItemCostEntries{{ItemID: coinID, CostNum: amount}}}) {
				out = pb.MarshalUpgradeResourceShipFinishRsp(int32(pb.Err_Insufficient), shipWire(sh), nil, uint32(sh.Gold), uint32(sh.Diamond))
				return errAbort
			}
		}
		if cfgRow, ok := h.cfg.GetResourceShipLevel(sh.Level + 1); ok {
			sh.Level = cfgRow.Level
		}
		sh.State = 0
		sh.UpgradeStartTime = 0
		sh.UpgradeEndTime = 0
		out = pb.MarshalUpgradeResourceShipFinishRsp(int32(pb.Err_Success), shipWire(sh), nil, uint32(sh.Gold), uint32(sh.Diamond))
		_ = req
		return nil
	})
	if err != nil && out == nil {
		log.Printf("[HOME] 14006 uid=%d: %v", uid, err)
		return pb.MarshalUpgradeResourceShipFinishRsp(int32(pb.Err_TokenError), shipWire(nil), nil, 0, 0)
	}
	return out
}

// ---- 14012 收取家园资源 ----

// HandleReceiveHomeResource 14012 ReceiveHomeResource{type} →
// {errorCode, resourceShipRewards, catFactoryRewards, resourceShipInfo,
// catFactory, catFactoryExp, resourceShipGold, resourceShipDiamond, ?firstTime}。
//
// type：1 全部 / 2 猫球工厂 / 3 资源舰 / 4 预览不扣（CONST.UIHomeResourceCollectionType）。
// required 1/4/5/6/7/8 全满（验收 A）；firstTime(9) 为 optional，仅首次收取写 true。
//
// 产出公式全部照表：
//   - 资源舰：ResourceshiplevelData.generateStatement → GeneratorData（interval 秒
//     产 count 个，limit 存量上限），自 lastReceiveTime 起按整周期结算，受 limit 截断；
//   - 猫球工厂：Catfactorylevel.generateExpLimit 是离线累计经验上限、perTimesExp 是
//     每次产出经验、perTimes 是周期秒；结算后按 expList/armorGirlList 贪心兑换
//     经验猫球实例，扣减 cat.Exp，填充 catFactoryRewards 并由 10011 增量推送 ArmorGirls；
//     catFactoryExp 返回兑换后剩余经验值。
func (h *HomeHandler) HandleReceiveHomeResource(uid int32, body []byte) []byte {
	req, perr := pb.ParseReceiveHomeResourceReq(body)
	if perr != nil {
		log.Printf("[HOME] 14012 uid=%d 解析失败: %v", uid, perr)
		return pb.MarshalReceiveHomeResourceRsp(int32(pb.Err_ParamError), nil, nil, shipWire(nil), catWire(nil), 0, 0, 0, false)
	}
	want := req.Type
	if want < 1 || want > 4 {
		log.Printf("[HOME] 14012 uid=%d 非法 type=%d", uid, want)
		return pb.MarshalReceiveHomeResourceRsp(int32(pb.Err_ParamError), nil, nil, shipWire(nil), catWire(nil), 0, 0, 0, false)
	}
	if want == 4 {
		var out []byte
		_, err := h.store.WithHomeState(uid, func(st *storage.HomeState, p *model.Player) error {
			h.ensureHomeSeeded(st)
			now := nowSeconds()
			shCopy := st.ResourceShip
			catCopy := st.CatFactory
			previewShip := h.settleResourceShip(&shCopy, now)
			h.settleCatFactory(&catCopy, now)
			previewCat := h.exchangeCatFactoryExp(&catCopy)
			out = pb.MarshalReceiveHomeResourceRsp(int32(pb.Err_Success),
				previewShip, previewCat, shipWire(&st.ResourceShip), catWire(&st.CatFactory),
				uint32(st.CatFactory.Exp), uint32(st.ResourceShip.Gold), uint32(st.ResourceShip.Diamond), false)
			return errAbort
		})
		if err != nil && out == nil {
			log.Printf("[HOME] 14012 uid=%d preview: %v", uid, err)
			return pb.MarshalReceiveHomeResourceRsp(int32(pb.Err_TokenError), nil, nil, shipWire(nil), catWire(nil), 0, 0, 0, false)
		}
		return out
	}
	wantCat := want == 1 || want == 2
	wantShip := want == 1 || want == 3

	var out []byte
	var shipRewards, catRewards []*pb.RewardWire
	var grant []*pb.Reward
	_, err := h.store.WithHomeState(uid, func(st *storage.HomeState, p *model.Player) error {
		h.ensureHomeSeeded(st)
		now := nowSeconds()
		sh := &st.ResourceShip
		cat := &st.CatFactory
		firstTime := !st.FirstResourceReceived && (wantShip || wantCat)

		if wantShip {
			if y := h.settleResourceShip(sh, now); len(y) > 0 {
				shipRewards = y
				for _, r := range y {
					grant = append(grant, &pb.Reward{DefId: proto32(r.DefID), Count: proto32(r.Count)})
				}
			}
		}
		var catGrantIdx []int
		if wantCat {
			h.settleCatFactory(cat, now)
			if cr := h.exchangeCatFactoryExp(cat); len(cr) > 0 {
				catRewards = cr
				catGrantIdx = make([]int, len(cr))
				for i, r := range cr {
					catGrantIdx[i] = len(grant)
					grant = append(grant, &pb.Reward{DefId: proto32(r.DefID), Count: proto32(r.Count)})
				}
			}
		}
		if firstTime {
			st.FirstResourceReceived = true
		}
		// 发奖走统一入口（货币直接进 Player，经验猫球铸造入 playerArmorGirls），10011 由网关比对快照发出。
		if len(grant) > 0 {
			h.store.GrantRewardsLocked(uid, grant)
			for i, r := range catRewards {
				if idx := catGrantIdx[i]; idx >= 0 && idx < len(grant) && grant[idx] != nil {
					r.IsNew = grant[idx].GetIsNew()
				}
			}
		}
		// 真的收到了东西，才记任务计数（次数语义，分流至军备舰/补给舰/总家园收取）：
		//   - funType=47「军备舰收取N次猫球」→ TaskCounterHomeCollectCatFactory（仅猫球工厂真兑换出猫球时 +1）；
		//   - funType=48/57「补给舰收取N次资源」→ TaskCounterHomeCollectResourceShip（仅资源舰真产出货币时 +1）；
		//   - funType=62「舰队收取N次资源」→ TaskCounterHomeCollect（单次 14012 至多 +1，AllResource 不双计）。
		// 必须用 RecordTaskEventsLocked（持锁版）：本闭包跑在 WithHomeState 里，已持有 s.mu 写锁。
		var taskEvents []storage.TaskEvent
		if len(catRewards) > 0 {
			taskEvents = append(taskEvents, storage.TaskEvent{Key: storage.TaskCounterHomeCollectCatFactory, Delta: 1})
		}
		if len(shipRewards) > 0 {
			taskEvents = append(taskEvents, storage.TaskEvent{Key: storage.TaskCounterHomeCollectResourceShip, Delta: 1})
		}
		if len(catRewards) > 0 || len(shipRewards) > 0 {
			taskEvents = append(taskEvents, storage.TaskEvent{Key: storage.TaskCounterHomeCollect, Delta: 1})
			h.store.RecordTaskEventsLocked(uid, taskEvents)
		}
		out = pb.MarshalReceiveHomeResourceRsp(int32(pb.Err_Success),
			shipRewards, catRewards, shipWire(sh), catWire(cat),
			uint32(cat.Exp), uint32(sh.Gold), uint32(sh.Diamond), firstTime)
		return nil
	})
	if err != nil && out == nil {
		log.Printf("[HOME] 14012 uid=%d: %v", uid, err)
		return pb.MarshalReceiveHomeResourceRsp(int32(pb.Err_TokenError), nil, nil, shipWire(nil), catWire(nil), 0, 0, 0, false)
	}
	return out
}

// settleResourceShip 按配表结算资源舰产出，返回本轮可领取奖励并清零舰仓未领存量。
//
// 依据客户端 HomeCatFactoryDataManager.lua:111-184（GetResourceShipGoldAndDiamond）：
//   - shipInfo.gold / shipInfo.diamond 是舰仓中尚未领取的存量余额；
//   - 收取时先按 lastReceiveTime 累计满周期新产出（分别受 generator.limit 截断），
//     再将舰仓存量一次性转为 REWARD 发放并置 0，避免达到 limit 后永久停产。
func (h *HomeHandler) settleResourceShip(sh *storage.ResourceShipState, now int32) []*pb.RewardWire {
	shipCfg, ok := h.cfg.GetResourceShipLevel(sh.Level)
	if !ok {
		return nil
	}
	if sh.LastReceiveTime <= 0 {
		sh.LastReceiveTime = now
	} else if elapsed := now - sh.LastReceiveTime; elapsed > 0 {
		var minLeft int32 = -1
		for _, genID := range shipCfg.GenerateStatement {
			gen, gok := h.cfg.GetGenerator(genID)
			if !gok || gen.Interval <= 0 || gen.Count <= 0 {
				continue
			}
			cycles := elapsed / gen.Interval
			if cycles <= 0 {
				if minLeft < 0 || elapsed < minLeft {
					minLeft = elapsed
				}
				continue
			}
			got := cycles * gen.Count
			switch gen.ItemID {
			case pb.CoinGold:
				if room := gen.Limit - sh.Gold; room > 0 {
					if got > room {
						got = room
					}
					sh.Gold += got
				}
			case pb.CoinDiamond:
				if room := gen.Limit - sh.Diamond; room > 0 {
					if got > room {
						got = room
					}
					sh.Diamond += got
				}
			}
			// 记录本条目下一个未满周期的剩余秒数，作为新的 lastReceiveTime 偏移。
			if left := elapsed % gen.Interval; left > 0 && (minLeft < 0 || left < minLeft) {
				minLeft = left
			}
		}
		// lastReceiveTime 推进：把已结算的整周期去掉，保留余数，避免吞掉零头。
		if minLeft >= 0 {
			sh.LastReceiveTime = now - minLeft
		} else {
			sh.LastReceiveTime = now
		}
	}
	var out []*pb.RewardWire
	if sh.Gold > 0 {
		out = append(out, &pb.RewardWire{DefID: pb.CoinGold, Count: sh.Gold, Type: 1})
		sh.Gold = 0
	}
	if sh.Diamond > 0 {
		out = append(out, &pb.RewardWire{DefID: pb.CoinDiamond, Count: sh.Diamond, Type: 1})
		sh.Diamond = 0
	}
	return out
}
