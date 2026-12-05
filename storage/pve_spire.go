package storage

import (
	"fmt"
	"time"

	"google.golang.org/protobuf/proto"
	"server/config"
	"server/pb"
)

// RaidSpire 是热熔裂缝（SpiregroupData[2]）的扫荡结算（CmdID 2011）。
//
// t5 重写（旧实现是纯死值）：
//   - 旧实现无论请求什么都发 {1001×5000, 60000030×5}，而这两件既不是热熔裂缝
//     任何一层的奖励（SpireData.serverRewardid 指向 RewardpoolData 池
//     62002194/401005/676…），也和存档进度无关，于是「扫荡」既不进背包也不推进。
//   - 现在按客户端语义真实结算：客户端 UITowerCtrl.Init 末尾
//     （client_dump/lua/UI/UITower/UITowerCtrl.lua:62-85）
//     对**任一** getReward==false 的层自动发 2011，req.id 恒为 2
//     （RequestCenter.SendMsg_TowerMopup 写死 msg.id=2），因此这里的 floorID
//     不是层 id 而是塔组 id；真正的层来自本函数按存档推导的「已通关未领奖」集合。
//   - 奖励真源：每层 SpireData_Xls.serverRewardid[0] 是 RewardpoolData_Xls 的
//     池 id（实测 1001→62002194={1001,250}、1005→401005={1001,10000}），
//     用 RollRewardPool 加权抽取，再统一 GrantRewardsLocked 入包。
//   - 同时把 RewardedFloors 置位，让 2005 的 Spire.GetReward 变 true，
//     客户端才不会每次都重发 2011。
func (s *Store) RaidSpire(uid int32, towerGroupID int32) ([]*pb.Reward, []int32, int32, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	pve := s.playerPveStates[uid]
	if pve == nil || pve.Spire == nil {
		return nil, nil, 0, fmt.Errorf("spire state not found")
	}
	spire := pve.Spire

	cfgMgr := config.GetConfigManager()
	groupID := towerGroupID
	if _, ok := cfgMgr.GetSpireGroup(groupID); !ok {
		// 客户端恒发 id=2（热熔裂缝）；配表缺失时按真源常量兜底。
		groupID = config.SpireGroupHeatCrack
	}
	leves := cfgMgr.SpireGroupLeves(groupID)
	if len(leves) == 0 {
		return nil, nil, 0, fmt.Errorf("spire group %d has no leves in SpiregroupData", groupID)
	}
	restoreHeatCrackNextFloor(cfgMgr, spire)

	// 1. 找出「已通关但未领奖」的层（按配表顺序，保证 lastId 单调）。
	cleared := make(map[int32]bool, len(spire.ClearFloors))
	for _, id := range spire.ClearFloors {
		cleared[id] = true
	}
	rewarded := make(map[int32]bool, len(spire.RewardedFloors))
	for _, id := range spire.RewardedFloors {
		rewarded[id] = true
	}

	var pending []int32
	for _, id := range leves {
		if cleared[id] && !rewarded[id] {
			pending = append(pending, id)
		}
	}
	if len(pending) == 0 {
		// 没有可扫荡的层：不是错误（客户端会在任意 getReward==false 时自动发），
		// 但要如实返回空奖励，绝不发死值。
		spire.IsDailyRaided = true
		spire.UpdatedAt = time.Now().Unix()
		s.savePlayerLocked(uid)
		return nil, nil, spire.CurrentFloor, nil
	}

	// 2. 逐层按 SpireData.serverRewardid 抽奖（RewardpoolData 加权池）。
	rnd := newDropRand()
	var rewards []*pb.Reward
	var lastID int32
	for _, floorID := range pending {
		lastID = floorID
		cfg, ok := cfgMgr.GetSpireData(floorID)
		if !ok || cfg == nil {
			continue
		}
		for _, poolID := range cfg.ServerRewardid {
			if poolID <= 0 {
				continue
			}
			row, ok := cfgMgr.RollRewardPool(poolID, rnd)
			if !ok || row == nil || row.RewardID <= 0 || row.RewardValue <= 0 {
				continue
			}
			rewards = append(rewards, &pb.Reward{
				DefId: proto.Int32(row.RewardID),
				Count: proto.Int32(row.RewardValue),
				Type:  proto.Int32(rewardTypeOf(row.RewardID)),
			})
		}
		// 服务端侧的固定通关奖（SpireData.rewardId）也一并发放：
		// 客户端 ShowRewardGrid 展示的就是它，扫荡不发会让展示与实际不一致。
		rewards = append(rewards, spireRewards(cfg.RewardID)...)
	}

	// 3. 置位 + 入包。
	for _, id := range pending {
		spire.RewardedFloors = appendUniqueInt32(spire.RewardedFloors, id)
	}
	spire.IsDailyRaided = true
	spire.UpdatedAt = time.Now().Unix()

	if len(rewards) > 0 {
		s.GrantPVERewardsLockedWithRand(uid, rewards, rnd)
	}
	s.savePlayerLocked(uid)

	getRewards := make([]int32, 0, len(pending))
	getRewards = append(getRewards, pending...)
	// lastId names the last paid floor in the reward panel, not the next challenge.
	return rewards, getRewards, lastID, nil
}
