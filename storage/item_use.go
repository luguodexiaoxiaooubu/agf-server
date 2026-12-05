package storage

import (
	"fmt"
	"log"
	mathrand "math/rand"
	"time"

	"google.golang.org/protobuf/proto"

	"server/config"
	"server/model"
	"server/pb"
)

// t50：10022 道具使用（宝箱开箱）的原子事务。
//
// 背景（t49 契约 docs/agent_cache/module_notes/item_use_first_t49.md）：
// 旧 10022 是「先 ConsumePlayerItem 再 GrantRewards」两次独立加锁，扣箱成功后
// 若奖励解析失败（rewards 为空 / 池缺失）玩家道具就永久丢失。本函数把
// 「查库存 → 扣箱 → 发货 → 落盘」压进同一把写锁、同一次 saveLocked：
// 任一前置不满足直接返回 (false, nil)，内存与存档都不会出现半截状态。
//
// 调用方（handler）必须在调用本函数**之前**完成全部配表预检与掷骰子，
// 本函数不解析配表、不做随机、也不校验奖励品类 —— 它只保证原子性。
//
// 返回：
//   - (true, nil)  成功：扣减与发放都已落盘
//   - (false, nil) 库存不足：零改动，调用方应答 1008
//   - (false, err) 存档无该玩家 / 参数非法：内部错误，调用方应答 9998
func (s *Store) UseItemAtomic(uid int32, costItemID, costNum int32, rewards []*pb.Reward) (bool, error) {
	if costNum <= 0 {
		return false, fmt.Errorf("UseItemAtomic: costNum must be > 0, got %d", costNum)
	}
	if costItemID <= 0 {
		return false, fmt.Errorf("UseItemAtomic: costItemID must be > 0, got %d", costItemID)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, found := s.players[uid]; !found {
		return false, fmt.Errorf("UseItemAtomic: player %d not found", uid)
	}
	bucket := s.playerItems[uid]
	if bucket == nil || bucket[costItemID] == nil || bucket[costItemID].Count < costNum {
		return false, nil
	}

	// 1) 扣箱
	cost := bucket[costItemID]
	cost.Count -= costNum
	cost.UpdateTime = s.nextItemUpdateTimeLocked()
	if cost.Count <= 0 {
		delete(bucket, costItemID)
	}

	// 2) 发奖（同一把写锁内，不落盘；奖励已由 handler 预解析并预检）
	for _, rw := range rewards {
		if rw == nil || rw.GetCount() <= 0 || rw.GetDefId() <= 0 {
			continue
		}
		s.addItemLockedNoSave(uid, rw.GetDefId(), rw.GetCount())
	}

	// 3) 一次落盘：扣减与发放同生共死
	s.savePlayerLocked(uid)
	return true, nil
}

// ChestGrant 是一次开箱的结果：S2C rewards 原样回给客户端，Equips 用于兼容补推 10011，
// Full 携带全量实体的铸造与解锁结果。
type ChestGrant struct {
	Rewards []*pb.Reward
	Equips  []*model.PlayerEquip
	Full    GrantResult
}

// UseStaminaItemAtomic 原子消费备用燃料类体力恢复道具（例如 60000030 每件 +60 体力）。
// 返回 (rewards, enough, err)；库存不足时零改动返回 (nil, false, nil)。
func (s *Store) UseStaminaItemAtomic(uid, itemID, num, powerPerItem int32) ([]*pb.Reward, bool, error) {
	if itemID <= 0 || num <= 0 || powerPerItem <= 0 {
		return nil, false, fmt.Errorf("UseStaminaItemAtomic: invalid args item=%d num=%d per=%d", itemID, num, powerPerItem)
	}
	totalPower := int64(num) * int64(powerPerItem)
	if totalPower > 0x7fffffff {
		return nil, false, fmt.Errorf("UseStaminaItemAtomic: overflow num=%d per=%d", num, powerPerItem)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	player := s.players[uid]
	if player == nil {
		return nil, false, fmt.Errorf("UseStaminaItemAtomic: player %d not found", uid)
	}
	bucket := s.playerItems[uid]
	if bucket == nil || bucket[itemID] == nil || bucket[itemID].Count < num {
		return nil, false, nil
	}
	cost := bucket[itemID]
	cost.Count -= num
	cost.UpdateTime = s.nextItemUpdateTimeLocked()
	if cost.Count <= 0 {
		delete(bucket, itemID)
	}
	addPlayerPowerLocked(player, int32(totalPower), time.Now().Unix())
	s.savePlayerLocked(uid)
	return []*pb.Reward{{
		DefId: proto.Int32(pb.CoinStrength),
		Count: proto.Int32(int32(totalPower)),
		Type:  proto.Int32(1),
	}}, true, nil
}

// OpenChestAtomic 是 t233 的通用开箱事务（宝箱按 ItemlistData.rewards 里的奖励组
// 逐箱掷骰）。与 UseItemAtomic 的差别：
//
//   - 奖励在**锁内**通过 grantSingleRewardLocked 权威展开：支持货币、指挥官经验、
//     装备实例、战姬/猫球战姬实例、超级猫球、支援战姬、时装、头像/头像框/名片/背景、
//     家具套装/单品及背包道具；
//   - 返回 GrantResult 与 ChestGrant.Equips，配合 HTTP/TCP 10011 增量推送；
//   - 逐箱独立掷骰（num 箱 = num 次 roll；rewardId==0 为合法空掉落槽，轮空不报错）。
//
// 返回：
//   - (grant, true, nil)   成功：扣箱 + 发奖同一次 saveLocked 落盘
//   - (zero, false, nil)   库存不足：零改动，调用方应答 1008
//   - (zero, false, err)   参数非法 / 存档无该玩家
func (s *Store) OpenChestAtomic(uid, chestItemID, num int32, poolIDs []int32, cfg *config.ConfigManager, rnd *mathrand.Rand) (ChestGrant, bool, error) {
	out := ChestGrant{Rewards: []*pb.Reward{}, Equips: []*model.PlayerEquip{}}
	if num <= 0 {
		return out, false, fmt.Errorf("OpenChestAtomic: num must be > 0, got %d", num)
	}
	if chestItemID <= 0 {
		return out, false, fmt.Errorf("OpenChestAtomic: chestItemID must be > 0, got %d", chestItemID)
	}
	if cfg == nil {
		return out, false, fmt.Errorf("OpenChestAtomic: cfg must not be nil")
	}
	if rnd == nil {
		rnd = newDropRand()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, found := s.players[uid]; !found {
		return ChestGrant{Rewards: []*pb.Reward{}, Equips: []*model.PlayerEquip{}}, false, fmt.Errorf("OpenChestAtomic: player %d not found", uid)
	}
	bucket := s.playerItems[uid]
	if bucket == nil || bucket[chestItemID] == nil || bucket[chestItemID].Count < num {
		return ChestGrant{Rewards: []*pb.Reward{}, Equips: []*model.PlayerEquip{}}, false, nil
	}

	// 1) 逐箱展开奖励（整套发放或加权随机，不落盘）
	bundle := cfg.ItemBoxGrantsWholePool(chestItemID)
	grantRow := func(row *config.RewardPoolConfig) {
		if row == nil || row.RewardID <= 0 || row.RewardValue <= 0 {
			return
		}
		if _, isEquip := cfg.GetEquip(row.RewardID); isEquip {
			if show, _ := cfg.HasItemShow(row.RewardID); !show {
				log.Printf("[ITEM] uid=%d 开箱 %d：装备 %d 无 Itemshow 行（仍按 EquiplistData 铸造）", uid, chestItemID, row.RewardID)
			}
		}
		s.grantSingleRewardLocked(uid, row.RewardID, row.RewardValue, cfg, rnd, &out.Full)
	}
	for i := int32(0); i < num; i++ {
		for _, poolID := range poolIDs {
			if poolID <= 0 {
				continue
			}
			if bundle {
				for _, row := range cfg.RewardPoolRows(poolID) {
					grantRow(row)
				}
				continue
			}
			row, ok := cfg.RollRewardPool(poolID, rnd)
			if !ok {
				continue
			}
			grantRow(row)
		}
	}
	out.Rewards = out.Full.Rewards
	out.Equips = out.Full.Equips

	// 2) 扣箱
	cost := bucket[chestItemID]
	cost.Count -= num
	cost.UpdateTime = s.nextItemUpdateTimeLocked()
	if cost.Count <= 0 {
		delete(bucket, chestItemID)
	}

	// 3) 一次落盘：扣箱与全部奖励同生共死
	s.savePlayerLocked(uid)
	return out, true, nil
}
