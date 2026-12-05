package storage

// t130：4054 ItemResolve（深研素材出售）的存储层实现。
//
// 三条硬约束（来自 t128/t129 只读审计，见
// docs/agent_cache/module_notes/item_sell_implementation_t130.md）：
//  1. 1601 深研票据是**一等货币**（model.Player.ResearchTicket），绝不进 playerItems
//     背包桶：1601 在 ItemlistData_Xls / ItemshowData_Xls 均无行，走 10011 的 items
//     段会被 ItemDataManager.SetItemFromPushData:69 整条丢弃。
//  2. 售价**完全由配表驱动**：调用方通过 SellPriceFunc 注入（形态同
//     EquipMainAttrPool 的 pick 注入），本文件不出现任何物品 id 常量。
//  3. 单锁内「全量校验 → 扣减 → 发票据 → 一次 saveLocked」，任一校验失败整单零扣。

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"server/config"
	"server/model"
	"server/pb"
)

var (
	// ErrSellEmpty 空请求。
	ErrSellEmpty = errors.New("sell: empty order")
	// ErrSellNoPlayer 玩家记录不存在。
	ErrSellNoPlayer = errors.New("sell: player not found")
	// ErrSellBadCount 物品 id 或数量非法（<=0）。
	ErrSellBadCount = errors.New("sell: invalid item id or count")
	// ErrSellNotSellable 配表未开放出售（sellswitch != 1 / sellreward 缺失）。
	ErrSellNotSellable = errors.New("sell: item not sellable")
	// ErrSellNotEnough 背包数量不足。
	ErrSellNotEnough = errors.New("sell: not enough items")
	// ErrSellOverflow 票据累加溢出 int32。
	ErrSellOverflow = errors.New("sell: reward overflow")
)

// SellOrder 是一条出售请求（对应客户端 ResolveInfo{id, count}）。
type SellOrder struct {
	ItemID int32
	Count  int32
}

// SellPriceFunc 由上层按配表实现：返回该物品的可售定价。
//
// rewardID 是票据 id，rewardCount 是**单件**售价；ok=false 表示不可出售。
// 生产实现见 handler/sell.go：读 ItemListConfig.Sellswitch / Sellreward，
// 用 string.split("|") 同款两段解析（客户端 ItemDataManager.lua:318-333）。
type SellPriceFunc func(itemID int32) (rewardID int32, rewardCount int32, ok bool)

// SellPriceFromItemList 把配表行翻译成 SellPriceFunc 的单件结果。
//
// 依据客户端 client_dump/lua/Data/ItemDataManager.lua:318-333
// GetResearchItemReward：sellswitch 必须为 1，sellreward 形如 "1601|5"，
// string.split('|') 的 [1] 是票据 id、[2] 是数量。任一段缺失或非正即不可售。
//
// 服务端**只按这两列**判定，不按物品 id 硬编码售价。
func SellPriceFromItemList(cfg *config.ItemListConfig) (rewardID int32, rewardCount int32, ok bool) {
	if cfg == nil || cfg.Sellswitch != 1 {
		return 0, 0, false
	}
	raw := strings.TrimSpace(cfg.Sellreward)
	if raw == "" {
		return 0, 0, false
	}
	parts := strings.SplitN(raw, "|", 2)
	if len(parts) != 2 {
		return 0, 0, false
	}
	id, err := strconv.ParseInt(strings.TrimSpace(parts[0]), 10, 32)
	if err != nil || id <= 0 {
		return 0, 0, false
	}
	n, err := strconv.ParseInt(strings.TrimSpace(parts[1]), 10, 32)
	if err != nil || n <= 0 {
		return 0, 0, false
	}
	return int32(id), int32(n), true
}

// SellOutcome 是一次成功出售的全部结果，供上层拼 4054 回包与 10011 增量。
type SellOutcome struct {
	// Rewards 是**本次获得量**（4054 ItemResolve_S2C.rewards）。
	Rewards []*pb.Reward
	// Currency 是票据**出售后的余额终值**（10011 currencyInfo 用终值不用增量）。
	Currency []*pb.PlayerChangeReward
	// Items 是本次被扣减物品的**背包终值**（10011 items 段）。
	Items []*model.PlayerItem
	// RewardTotal 是本次票据增量合计，便于测试与日志。
	RewardTotal int32
}

// sellPlan 是校验阶段产出的、即将执行的扣减计划。
type sellPlan struct {
	itemID      int32
	count       int64
	rewardCount int64
}

// SellItemsAtomic 出售一组物品并发放票据，返回本次增量与两条终值快照。
//
// 原子性：全部校验（条目合法性 / 配表可售 / 背包数量 / int32 溢出）在任何
// 状态改动之前完成；通过后才扣减并发票据，最后统一 saveLocked 一次。
// 任一校验失败返回对应 error 且**背包与票据均零改动**。
//
// 落盘语义（不伪成功）：saveLocked（snapshot.go:223）是 2s 防抖**异步**落盘，
// 签名无 error，瞬时 IO 失败由 flushSnapshot 的重试兜底，因此本函数能保证的
// 是「内存态一致 + 已登记落盘」，不宣称同步写入完成。需要同步确认的调用方
// 应在释放锁之后另调 Save()。
func (s *Store) SellItemsAtomic(uid int32, orders []SellOrder, priceOf SellPriceFunc) (*SellOutcome, error) {
	if len(orders) == 0 {
		return nil, ErrSellEmpty
	}
	if priceOf == nil {
		// 没有配表就没有价格：宁可拒绝，也不按任何内置猜测发货。
		return nil, fmt.Errorf("%w: nil price func", ErrSellNotSellable)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	player := s.players[uid]
	if player == nil {
		return nil, fmt.Errorf("%w: uid=%d", ErrSellNoPlayer, uid)
	}

	// ---- 第一遍：纯校验 + 聚合，只读不写 ----
	plans := make([]sellPlan, 0, len(orders))
	index := make(map[int32]int, len(orders))
	for _, o := range orders {
		if o.ItemID <= 0 || o.Count <= 0 {
			return nil, fmt.Errorf("%w: item=%d count=%d", ErrSellBadCount, o.ItemID, o.Count)
		}
		rewardID, rewardCount, ok := priceOf(o.ItemID)
		if !ok || rewardID <= 0 || rewardCount <= 0 {
			return nil, fmt.Errorf("%w: item=%d", ErrSellNotSellable, o.ItemID)
		}
		if rewardID != pb.CoinResearchTicket {
			// 本批只做 1601；其他币种不外扩，宁可拒绝也不误发。
			return nil, fmt.Errorf("%w: item=%d reward=%d unsupported", ErrSellNotSellable, o.ItemID, rewardID)
		}
		if i, seen := index[o.ItemID]; seen {
			plans[i].count += int64(o.Count)
			plans[i].rewardCount += int64(rewardCount) * int64(o.Count)
			continue
		}
		index[o.ItemID] = len(plans)
		plans = append(plans, sellPlan{
			itemID:      o.ItemID,
			count:       int64(o.Count),
			rewardCount: int64(rewardCount) * int64(o.Count),
		})
	}

	bucket := s.playerItems[uid]
	var total int64
	for _, p := range plans {
		var have int64
		if bucket != nil {
			if it := bucket[p.itemID]; it != nil {
				have = int64(it.Count)
			}
		}
		if have < p.count {
			return nil, fmt.Errorf("%w: item=%d want=%d have=%d", ErrSellNotEnough, p.itemID, p.count, have)
		}
		if p.rewardCount <= 0 || total > math.MaxInt64-p.rewardCount {
			return nil, fmt.Errorf("%w: item=%d", ErrSellOverflow, p.itemID)
		}
		total += p.rewardCount
	}
	after := int64(player.ResearchTicket) + total
	if after > math.MaxInt32 {
		return nil, fmt.Errorf("%w: after=%d total=%d", ErrSellOverflow, after, total)
	}

	// ---- 第二遍：执行，前面已保证不会失败 ----
	stamp := pb.NextSyncUpdateTimeMS()
	out := &SellOutcome{RewardTotal: int32(total)}
	for _, p := range plans {
		it := bucket[p.itemID]
		it.Count -= int32(p.count)
		it.UpdateTime = s.nextItemUpdateTimeLocked()
		cp := *it
		out.Items = append(out.Items, &cp)
		if it.Count <= 0 {
			delete(bucket, p.itemID)
		}
	}
	player.ResearchTicket = int32(after)
	// pb.Reward 是 proto2 required 指针字段，取地址后赋值。
	rewardID := pb.CoinResearchTicket
	rewardTotal := int32(total)
	out.Rewards = []*pb.Reward{{DefId: &rewardID, Count: &rewardTotal}}
	out.Currency = []*pb.PlayerChangeReward{{
		DefID:      pb.CoinResearchTicket,
		Count:      int32(after),
		UpdateTime: stamp,
	}}
	s.savePlayerLocked(uid)
	return out, nil
}
