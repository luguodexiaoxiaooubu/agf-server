package handler

// ============================================================================
// 通用增量同步（Delta Sync）载荷
//
// 契约依据：AGENTS.md 第五章阶段三 §1「通用增量数据同步器」
//           server/pb/player_change_manual.go（CmdPlayerChangeInfo = 10011）
//
// 客户端侧消费点：
//   - 货币：PlayerData 的 10011 回调直接按 defId 覆盖余额
//   - 道具：BagModel 按 items[].id 覆盖 / 删除（count 为 0 即移除）
//
// 设计要点：
//  1. TCP 通道（tcp_server.go:handleConn）每包 dispatch 后【只自动】推货币
//     增量（CurrencyDelta）；道具增量必须由 handler 显式返回后再推，
//     否则客户端背包不刷新（历史缺陷：卖装备后材料不显示）。
//  2. HTTP 通道（http_gateway.go）已有 snapshotPlayerDelta/appendPlayerDelta
//     统一夹层，本载荷在 HTTP 侧会被自动比对覆盖；两条通道共用同一
//     handler 返回值即可，不需要分支。
//  3. 快照-差分（snapshot → diff）而非「手工记账」，能保证任何被
//     deductCurrencyLocked / GrantRewardsLocked / ConsumePlayerItem 触及的
//     条目都会被覆盖到，不会漏推。
// ============================================================================

import (
	"sort"

	"server/config"
	"server/model"
	"server/pb"
	"server/storage"
)

// HandlerSync 是 handler 返回给网络层的增量同步载荷。
//
// 两个字段都为空时网络层【不推】10011 包（避免空包噪声）。
type HandlerSync struct {
	Currency      []*pb.PlayerChangeReward
	Items         []pb.PlayerChangeItem
	Equips        []*pb.Equip
	ArmorGirls    []*pb.ArmorGirlInfo
	SuperCatBalls []*model.SuperCatBall
	HeadFrames    []int32
	HeadIcons     []int32
}

// Empty 报告该载荷是否无事可推。
func (s *HandlerSync) Empty() bool {
	return s == nil || (len(s.Currency) == 0 && len(s.Items) == 0 && len(s.Equips) == 0 && len(s.ArmorGirls) == 0 && len(s.SuperCatBalls) == 0 && len(s.HeadFrames) == 0 && len(s.HeadIcons) == 0)
}

// syncCurrencyIDs 是需要做差分比对的货币定义 id。
//
// 与 storage.p0_store.GrantRewardsLocked 的分支保持一致：
// 这 4 个 id 走 Player 字段（Gold/Diamond/VDiamond/Power），其余走 playerItems。
var syncCurrencyIDs = func() []int32 {
	base := []int32{
		pb.CoinGold,
		pb.CoinDiamond,
		pb.CoinVDiamond,
		pb.CoinStrength,
		pb.CoinTicket,           // t44：1018 券镜像（CurrencyBalance 回落读 items，无 Player 字段）
		pb.CoinTrainingExp,      // t6：1023 训练点数镜像（CurrencyBalance 回落读 items，规划训练里程碑契约）
		pb.CoinWeeklyBossSample, // t1：1072只读镜像playerItems，保持既有存档单源
		pb.CoinSkipTicket,       // t4：1603由Player.SkipTicket权威存储
		pb.CoinSpecialTicket,    // t5：1020 特殊任用许可镜像
		pb.CoinAgRecruitBook,    // t5：1997 AG入伍书镜像
		pb.CoinResearchTicket,   // t69/t80：1601 深研票据（Player.ResearchTicket 权威存储）
		pb.CoinPassExp,          // t21：1701 舰队计划经验货币镜像（客户端 GetCoin(1701) 是 PAS 唯一来源）
	}
	base = append(base, pb.ExtraCurrencyIDs...)
	return base
}()

// syncSnapshot 是操作前的余额/背包快照。
//
// 注意：它只在【阶段A 全部校验通过之后、阶段B 提交之前】采集，
// 因此不会把失败的请求算进增量。
type syncSnapshot struct {
	currency  map[int32]int32
	items     map[int32]int32
	itemTime  map[int32]string
	superCats map[int32]model.SuperCatBall
}

// takeSyncSnapshot 采集当前货币与道具余额。
func takeSyncSnapshot(store *storage.Store, uid int32) *syncSnapshot {
	snap := &syncSnapshot{
		currency:  make(map[int32]int32, len(syncCurrencyIDs)),
		items:     make(map[int32]int32),
		itemTime:  make(map[int32]string),
		superCats: make(map[int32]model.SuperCatBall),
	}
	for _, defID := range syncCurrencyIDs {
		snap.currency[defID] = store.CurrencyBalance(uid, defID)
	}
	if list, ok := store.PlayerItemSnapshot(uid); ok {
		for _, it := range list {
			if it == nil {
				continue
			}
			snap.items[it.ID] = it.Count
			snap.itemTime[it.ID] = it.UpdateTime
		}
	}
	for _, scb := range store.GetPlayerSuperCatBalls(uid) {
		if scb == nil {
			continue
		}
		snap.superCats[scb.ID] = *scb
	}
	return snap
}

// diff 对比操作后的余额，产出可直接下发的 10011 载荷。
//
// 货币条目按 syncCurrencyIDs 的固定顺序输出；道具条目按 id 升序输出
// （客户端 BagModel 按 id 建键，顺序只影响可复现性，不影响正确性）。
func (snap *syncSnapshot) diff(store *storage.Store, uid int32) *HandlerSync {
	out := &HandlerSync{}
	if snap == nil {
		return out
	}
	for _, defID := range syncCurrencyIDs {
		now := store.CurrencyBalance(uid, defID)
		before, had := snap.currency[defID]
		if !had {
			before = 0
		}
		if now == before {
			continue
		}
		out.Currency = append(out.Currency, &pb.PlayerChangeReward{
			DefID:      defID,
			Count:      now,
			UpdateTime: pb.NextSyncUpdateTimeMS(),
		})
	}
	after := make(map[int32]*model.PlayerItem)
	if list, ok := store.PlayerItemSnapshot(uid); ok {
		for _, it := range list {
			if it == nil {
				continue
			}
			after[it.ID] = it
		}
	}
	ids := make([]int32, 0, len(after)+len(snap.items))
	for id := range after {
		ids = append(ids, id)
	}
	for id := range snap.items {
		if _, ok := after[id]; !ok {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		now := int32(0)
		updateTime := snap.itemTime[id]
		if it, ok := after[id]; ok && it != nil {
			now = it.Count
			updateTime = it.UpdateTime
		}
		before := snap.items[id]
		if now == before {
			continue
		}
		if updateTime == "" {
			updateTime = pb.NextSyncUpdateTimeMS()
		}
		out.Items = append(out.Items, pb.PlayerChangeItem{
			ID:         id,
			Count:      now,
			UpdateTime: updateTime,
		})
	}
	for _, scb := range store.GetPlayerSuperCatBalls(uid) {
		if scb == nil {
			continue
		}
		if before, ok := snap.superCats[scb.ID]; !ok || before != *scb {
			out.SuperCatBalls = append(out.SuperCatBalls, scb)
		}
	}
	return out
}

// grantRewardsSync 通过 storage 14-domain 路由（item_reward_router + prestige_store）
// 统一发放奖励并按操作前后快照差分产出可直接下发的 10011 增量载荷（含货币、道具与新装备）。
func grantRewardsSync(store *storage.Store, uid int32, rewards []*pb.Reward) *HandlerSync {
	sync, _ := grantRoutedRewardsSync(store, config.GetConfigManager(), uid, rewards)
	return sync
}
