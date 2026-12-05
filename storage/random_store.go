package storage

import (
	"errors"
	"fmt"
	"math"
	"math/rand"
	"time"

	"server/config"
	"server/pb"
)

var (
	ErrRandomStoreNoFunds       = errors.New("insufficient funds for random store")
	ErrRandomStoreBadCount      = errors.New("cannot draw more items than remaining in pool")
	ErrRandomStoreCannotReset   = errors.New("cannot reset random store: important items remaining")
	ErrRandomStoreInvalidTurn   = errors.New("invalid random store turn")
	ErrRandomStoreGroupNotFound = errors.New("random store group not found")
)

// RandomStoreItemStock 是单个奖池条目的当前剩余库存快照。
type RandomStoreItemStock struct {
	ID            int32
	RewardPool    int32
	ItemType      int32
	DropItemID    int32
	DropPoolValue int32 // 剩余库存数量
}

func randomStoreDrawnBucketKey(groupID, turn int32) string {
	return fmt.Sprintf("m12_drawn_%d_%d", groupID, turn)
}

func randomStoreLegacyDrawnBucketKey(turn int32) string {
	return fmt.Sprintf("m12_drawn_%d", turn)
}

func canonicalRandomGroupAndAliases(groupID int32, grpCfg *config.EventRandomPoolGroupConfig, extraAliases []int32) (int32, []int32) {
	canonical := groupID
	if grpCfg != nil && grpCfg.ID > 0 {
		canonical = grpCfg.ID
	} else if cfg := config.GetConfigManager(); cfg != nil && groupID > 0 {
		if resolved := cfg.ResolveRandomGroupID(groupID); resolved > 0 {
			canonical = resolved
		}
	}

	seen := map[int32]bool{canonical: true}
	var aliases []int32
	addAlias := func(id int32) {
		if id > 0 && !seen[id] {
			seen[id] = true
			aliases = append(aliases, id)
		}
	}

	addAlias(groupID)
	for _, a := range extraAliases {
		addAlias(a)
	}
	if canonical > 0 {
		if cfg := config.GetConfigManager(); cfg != nil {
			for _, actID := range cfg.AllEventIDs() {
				ev, ok := cfg.GetActivityEvent(actID)
				if !ok || ev == nil {
					continue
				}
				for _, rg := range ev.RandomGroup {
					if rg == canonical {
						addAlias(actID)
						break
					}
				}
			}
		}
	}
	return canonical, aliases
}

func defaultRandomStoreTurn(grpCfg *config.EventRandomPoolGroupConfig) int32 {
	if grpCfg != nil {
		if len(grpCfg.NormalTurn) > 0 && grpCfg.NormalTurn[0] > 0 {
			return grpCfg.NormalTurn[0]
		}
		if grpCfg.FinalTurn > 0 {
			return grpCfg.FinalTurn
		}
	}
	return 1
}

func randomStoreTurnRank(grpCfg *config.EventRandomPoolGroupConfig, turn int32) int {
	if turn <= 0 {
		return -1
	}
	if grpCfg != nil {
		for i, t := range grpCfg.NormalTurn {
			if t == turn {
				return 1_000_000 + i
			}
		}
		if grpCfg.FinalTurn > 0 && grpCfg.FinalTurn == turn {
			return 1_000_000 + len(grpCfg.NormalTurn)
		}
	}
	return int(turn)
}

func resolveRandomStoreTurn(turnBucket map[int32]int32, canonicalID int32, aliasIDs []int32, grpCfg *config.EventRandomPoolGroupConfig) int32 {
	best := turnBucket[canonicalID]
	bestRank := randomStoreTurnRank(grpCfg, best)
	for _, aid := range aliasIDs {
		t := turnBucket[aid]
		if t <= 0 {
			continue
		}
		r := randomStoreTurnRank(grpCfg, t)
		if best <= 0 || r > bestRank {
			best = t
			bestRank = r
		}
	}
	if best <= 0 {
		best = defaultRandomStoreTurn(grpCfg)
	}
	return best
}

func commitRandomStoreTurnLocked(turnBucket map[int32]int32, canonicalID int32, aliasIDs []int32, turn int32) {
	turnBucket[canonicalID] = turn
	for _, aid := range aliasIDs {
		delete(turnBucket, aid)
	}
}

func buildRandomStoreStocks(turn int32, poolItems []*config.EventRandomPoolConfig, drawnMap map[int32]int32) ([]RandomStoreItemStock, bool) {
	var stocks []RandomStoreItemStock
	importantRemaining := int32(0)
	for _, it := range poolItems {
		if it.RewardPool != turn {
			continue
		}
		drawn := drawnMap[it.ID]
		rem := it.DropPoolValue - drawn
		if rem < 0 {
			rem = 0
		}
		stocks = append(stocks, RandomStoreItemStock{
			ID:            it.ID,
			RewardPool:    it.RewardPool,
			ItemType:      it.ItemType,
			DropItemID:    it.DropItemID,
			DropPoolValue: rem,
		})
		if it.ItemType == 0 {
			importantRemaining += rem
		}
	}
	return stocks, importantRemaining == 0
}

func (s *Store) randomStoreDrawnReadLocked(uid, canonicalID int32, aliasIDs []int32, turn int32) map[int32]int32 {
	canon := s.actExtReadLocked(uid, randomStoreDrawnBucketKey(canonicalID, turn))
	var nonEmpty []map[int32]int32
	if len(canon) > 0 {
		nonEmpty = append(nonEmpty, canon)
	}
	for _, aid := range aliasIDs {
		if m := s.actExtReadLocked(uid, randomStoreDrawnBucketKey(aid, turn)); len(m) > 0 {
			nonEmpty = append(nonEmpty, m)
		}
	}
	switch len(nonEmpty) {
	case 0:
		return s.actExtReadLocked(uid, randomStoreLegacyDrawnBucketKey(turn))
	case 1:
		return nonEmpty[0]
	default:
		merged := make(map[int32]int32, len(nonEmpty[0]))
		for _, m := range nonEmpty {
			for itemID, cnt := range m {
				merged[itemID] += cnt
			}
		}
		return merged
	}
}

func (s *Store) randomStoreDrawnWriteBucketLocked(uid, canonicalID int32, aliasIDs []int32, turn int32) map[int32]int32 {
	c := s.actExtLocked(uid)
	key := randomStoreDrawnBucketKey(canonicalID, turn)
	bucket := c.bucketLocked(key)
	for _, aid := range aliasIDs {
		aliasKey := randomStoreDrawnBucketKey(aid, turn)
		if aliasBucket, ok := c.Kinds[aliasKey]; ok {
			for itemID, cnt := range aliasBucket {
				bucket[itemID] += cnt
			}
			delete(c.Kinds, aliasKey)
		}
	}
	if len(bucket) == 0 {
		if legacy := c.Kinds[randomStoreLegacyDrawnBucketKey(turn)]; len(legacy) > 0 {
			for itemID, cnt := range legacy {
				bucket[itemID] = cnt
			}
		}
	}
	return bucket
}

// GetRandomStoreState 获取指定组当前轮次的奖池状态与各道具剩余库存。
func (s *Store) GetRandomStoreState(uid, groupID int32, grpCfg *config.EventRandomPoolGroupConfig, poolItems []*config.EventRandomPoolConfig) (int32, bool, []RandomStoreItemStock) {
	return s.GetRandomStoreStateWithAliases(uid, groupID, grpCfg, poolItems, nil)
}

// GetRandomStoreStateWithAliases 获取指定组当前轮次的奖池状态，并兼容读取老存档中的活动别名键。
func (s *Store) GetRandomStoreStateWithAliases(uid, groupID int32, grpCfg *config.EventRandomPoolGroupConfig, poolItems []*config.EventRandomPoolConfig, aliasIDs []int32) (int32, bool, []RandomStoreItemStock) {
	canonicalID, aliases := canonicalRandomGroupAndAliases(groupID, grpCfg, aliasIDs)

	s.mu.RLock()
	defer s.mu.RUnlock()

	turn := resolveRandomStoreTurn(s.actExtReadLocked(uid, "m12_rand_turn"), canonicalID, aliases, grpCfg)
	drawnMap := s.randomStoreDrawnReadLocked(uid, canonicalID, aliases, turn)
	stocks, canReset := buildRandomStoreStocks(turn, poolItems, drawnMap)
	return turn, canReset, stocks
}

// BuyRandomGoodsAtomic 原子执行随机商店抽奖：扣除代币、加权不放回抽赏、扣减库存、发放奖励并落盘。
func (s *Store) BuyRandomGoodsAtomic(uid, groupID int32, grpCfg *config.EventRandomPoolGroupConfig, poolItems []*config.EventRandomPoolConfig, thisTurn, num, costItemID, unitCost int32, rnd *rand.Rand) (int32, bool, []RandomStoreItemStock, []*pb.Reward, error) {
	return s.BuyRandomGoodsAtomicWithAliases(uid, groupID, grpCfg, poolItems, thisTurn, num, costItemID, unitCost, rnd, nil)
}

// BuyRandomGoodsAtomicWithAliases 原子执行随机商店抽奖，并将轮次/库存键规范化到 resolvedGroup（幂等迁移别名键）。
func (s *Store) BuyRandomGoodsAtomicWithAliases(uid, groupID int32, grpCfg *config.EventRandomPoolGroupConfig, poolItems []*config.EventRandomPoolConfig, thisTurn, num, costItemID, unitCost int32, rnd *rand.Rand, aliasIDs []int32) (int32, bool, []RandomStoreItemStock, []*pb.Reward, error) {
	if num <= 0 {
		return 0, false, nil, nil, ErrRandomStoreBadCount
	}
	canonicalID, aliases := canonicalRandomGroupAndAliases(groupID, grpCfg, aliasIDs)

	s.mu.Lock()
	defer s.mu.Unlock()

	p := s.players[uid]
	if p == nil {
		return 0, false, nil, nil, errors.New("player not found")
	}

	turn := resolveRandomStoreTurn(s.actExtReadLocked(uid, "m12_rand_turn"), canonicalID, aliases, grpCfg)
	if thisTurn > 0 && thisTurn != turn {
		return turn, false, nil, nil, ErrRandomStoreInvalidTurn
	}

	// 1. 资产余额校验
	totalCost := int64(unitCost) * int64(num)
	if totalCost < 0 || (costItemID != pb.CoinGold && totalCost > math.MaxInt32) {
		return turn, false, nil, nil, ErrRandomStoreNoFunds
	}
	if totalCost > 0 && !s.hasCurrencyAtLocked(uid, costItemID, totalCost, time.Now().Unix()) {
		return turn, false, nil, nil, ErrRandomStoreNoFunds
	}

	// 2. 奖池道具与库存计算（先只读校验，确保失败零副作用）
	drawnRead := s.randomStoreDrawnReadLocked(uid, canonicalID, aliases, turn)

	type candidate struct {
		item *config.EventRandomPoolConfig
		rem  int32
	}
	var cands []candidate
	totalRem := int32(0)
	for _, it := range poolItems {
		if it.RewardPool != turn {
			continue
		}
		drawn := drawnRead[it.ID]
		rem := it.DropPoolValue - drawn
		if rem < 0 {
			rem = 0
		}
		cands = append(cands, candidate{item: it, rem: rem})
		totalRem += rem
	}

	if num > totalRem {
		return turn, false, nil, nil, ErrRandomStoreBadCount
	}

	// 3. 加权不放回抽赏
	var rewards []*pb.Reward
	drawnIncrement := make(map[int32]int32)
	for k := int32(0); k < num; k++ {
		totalWeight := int32(0)
		for i := range cands {
			if cands[i].rem > 0 {
				totalWeight += cands[i].item.DropWeight
			}
		}
		if totalWeight <= 0 {
			break
		}
		roll := rnd.Intn(int(totalWeight))
		acc := 0
		for i := range cands {
			if cands[i].rem <= 0 {
				continue
			}
			acc += int(cands[i].item.DropWeight)
			if roll < acc {
				cands[i].rem--
				drawnIncrement[cands[i].item.ID]++
				dropID := cands[i].item.DropItemID
				dropNum := cands[i].item.DropNum
				rewards = append(rewards, &pb.Reward{
					DefId: &dropID,
					Count: &dropNum,
				})
				break
			}
		}
	}

	// 4. 扣除代币
	if totalCost > 0 {
		s.deductCurrencyAtLocked(uid, costItemID, totalCost, time.Now().Unix())
	}

	// 5. 发放奖励
	for _, r := range rewards {
		if r != nil && r.DefId != nil && r.Count != nil {
			grantActivityRewardLocked(s, uid, *r.DefId, *r.Count)
		}
	}

	// 6. 规范化轮次键并更新库存抽取记录（幂等迁移别名键）
	turnBucket := s.actExtLocked(uid).bucketLocked("m12_rand_turn")
	commitRandomStoreTurnLocked(turnBucket, canonicalID, aliases, turn)
	drawnBucket := s.randomStoreDrawnWriteBucketLocked(uid, canonicalID, aliases, turn)
	for itemID, cnt := range drawnIncrement {
		drawnBucket[itemID] += cnt
	}

	s.savePlayerLocked(uid)

	// 7. 汇总最新剩余库存与刷新状态
	stocks, canReset := buildRandomStoreStocks(turn, poolItems, drawnBucket)
	return turn, canReset, stocks, rewards, nil
}

// RefreshRandomStoreAtomicWithAliases 原子执行随机商店刷新重置，并统一迁移轮次/库存键至 resolvedGroup。
func (s *Store) RefreshRandomStoreAtomicWithAliases(uid, groupID int32, grpCfg *config.EventRandomPoolGroupConfig, poolItems []*config.EventRandomPoolConfig, thisTurn int32, aliasIDs []int32) (int32, bool, []RandomStoreItemStock, error) {
	canonicalID, aliases := canonicalRandomGroupAndAliases(groupID, grpCfg, aliasIDs)

	s.mu.Lock()
	defer s.mu.Unlock()

	turn := resolveRandomStoreTurn(s.actExtReadLocked(uid, "m12_rand_turn"), canonicalID, aliases, grpCfg)
	if thisTurn > 0 && thisTurn != turn {
		return turn, false, nil, ErrRandomStoreInvalidTurn
	}

	// 校验重要道具是否已抽空（只读校验，失败零副作用）
	drawnRead := s.randomStoreDrawnReadLocked(uid, canonicalID, aliases, turn)
	for _, it := range poolItems {
		if it.RewardPool == turn && it.ItemType == 0 {
			rem := it.DropPoolValue - drawnRead[it.ID]
			if rem > 0 {
				return turn, false, nil, ErrRandomStoreCannotReset
			}
		}
	}

	nextTurn := turn + 1
	resetFinal := false
	if grpCfg != nil {
		found := false
		for i, t := range grpCfg.NormalTurn {
			if t == turn {
				found = true
				if i+1 < len(grpCfg.NormalTurn) {
					nextTurn = grpCfg.NormalTurn[i+1]
				} else {
					nextTurn = grpCfg.FinalTurn
				}
				break
			}
		}
		if !found && turn == grpCfg.FinalTurn {
			nextTurn = grpCfg.FinalTurn
			resetFinal = true
		}
	}

	turnBucket := s.actExtLocked(uid).bucketLocked("m12_rand_turn")
	commitRandomStoreTurnLocked(turnBucket, canonicalID, aliases, nextTurn)
	// 若当前轮次存在老存档别名键，同步迁移至规范键。
	_ = s.randomStoreDrawnWriteBucketLocked(uid, canonicalID, aliases, turn)
	if resetFinal {
		// 终极轮次重置库存
		finalDrawn := s.randomStoreDrawnWriteBucketLocked(uid, canonicalID, aliases, grpCfg.FinalTurn)
		for _, it := range poolItems {
			if it.RewardPool == grpCfg.FinalTurn {
				delete(finalDrawn, it.ID)
			}
		}
	}
	s.savePlayerLocked(uid)

	// 重新计算新轮次库存
	newDrawnBucket := s.randomStoreDrawnReadLocked(uid, canonicalID, aliases, nextTurn)
	stocks, canReset := buildRandomStoreStocks(nextTurn, poolItems, newDrawnBucket)
	return nextTurn, canReset, stocks, nil
}
