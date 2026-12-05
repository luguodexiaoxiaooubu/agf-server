package storage

import (
	mathrand "math/rand"
	"sort"
	"time"

	"google.golang.org/protobuf/proto"

	"server/config"
	"server/model"
	"server/pb"
)

// 本文件是 t2 基础账号 / 战斗 / 招募域缺口协议的存档读写：
//
//	10040 StartRecharge / 10041 GoogleExchange  充值下单账本（model.Player.RechargeOrders）
//	6035 ApplyRecommendTeam                     已应用推荐编队（model.Player.AppliedRecommendTeams）
//	6037 SpireFastRanking                       塔层速通记录（model.Player.SpireFastRecords）
//	6036 SpireRanking                           塔进度跨玩家聚合（只读，真源 PlayerPveState）
//
// 为什么全部挂在 model.Player 上：新增独立存档 domain 需要同步改
// snapshot.go(storeSnapshot)、sqlite.go(domain 常量/putIntMap/getIntMap) 与
// shard.go(分片 split/merge)，而 Player 字段随 domainPlayers 自动持久化与分片，
// 不动这三处就能保证「重启不丢、分片不裂」。
//
// 数值口径一律来自已有真源：速通 turn 只由战斗结算写入（RecordSpireFast），
// 排行榜只读已有记录，没有记录就是未上榜，绝不补假数据。

// maxRechargeOrders 是每名玩家保留的充值订单条数上限（有界，避免存档无限增长）。
const maxRechargeOrders = 32

// ---- 10040 / 10041 充值下单账本 ----

// AppendRechargeOrder 追加一条充值下单记录，返回补齐了 Seq/CreatedAt 的记录。
// 玩家不存在或 order 为 nil 时返回 (nil, false)。
func (s *Store) AppendRechargeOrder(uid int32, order *model.RechargeOrder, now int64) (*model.RechargeOrder, bool) {
	if order == nil {
		return nil, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	p, ok := s.players[uid]
	if !ok || p == nil {
		return nil, false
	}
	seq := int32(0)
	if n := len(p.RechargeOrders); n > 0 {
		if last := p.RechargeOrders[n-1]; last != nil {
			seq = last.Seq + 1
		}
	}
	order.Seq = seq
	order.CreatedAt = now
	p.RechargeOrders = append(p.RechargeOrders, order)
	if len(p.RechargeOrders) > maxRechargeOrders {
		p.RechargeOrders = p.RechargeOrders[len(p.RechargeOrders)-maxRechargeOrders:]
	}
	p.UpdatedAt = now
	s.savePlayerLocked(uid)
	return order, true
}

// RechargeOrders 返回该玩家的充值订单（按时间正序的副本，调用方可安全遍历）。
func (s *Store) RechargeOrders(uid int32) []*model.RechargeOrder {
	s.mu.RLock()
	defer s.mu.RUnlock()

	p, ok := s.players[uid]
	if !ok || p == nil || len(p.RechargeOrders) == 0 {
		return nil
	}
	out := make([]*model.RechargeOrder, len(p.RechargeOrders))
	copy(out, p.RechargeOrders)
	return out
}

// LatestRechargeOrder 返回最近一条充值订单（10117 GetRechargeItemPush 的 outTradeNo 来源）。
func (s *Store) LatestRechargeOrder(uid int32) (*model.RechargeOrder, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	p, ok := s.players[uid]
	if !ok || p == nil || len(p.RechargeOrders) == 0 {
		return nil, false
	}
	last := p.RechargeOrders[len(p.RechargeOrders)-1]
	if last == nil {
		return nil, false
	}
	return last, true
}

// RechargeOrderByTradeNo 按订单号在**该玩家自己的**订单账本里定位一条记录。
//
// 只在本玩家账本内查（不跨 uid）是刻意的：outTradeNo 是客户端可自由回传的字符串，
// 跨账号查会让任何人拿别人的订单号把自己置成"已支付"。
func (s *Store) RechargeOrderByTradeNo(uid int32, outTradeNo string) (*model.RechargeOrder, bool) {
	if outTradeNo == "" {
		return nil, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	p, ok := s.players[uid]
	if !ok || p == nil {
		return nil, false
	}
	for _, o := range p.RechargeOrders {
		if o != nil && o.OutTradeNo == outTradeNo {
			cp := *o
			return &cp, true
		}
	}
	return nil, false
}

// RechargeSettleResult 是 10116 EndRecharge 结算的结果码。
type RechargeSettleResult int

const (
	// RechargeSettleOK 表示本次调用真正完成了「置为已发货 + 发放奖励」。
	RechargeSettleOK RechargeSettleResult = iota
	// RechargeSettleNotFound 表示 outTradeNo 不属于该玩家（伪造/过期/别的账号的订单号）。
	RechargeSettleNotFound
	// RechargeSettleReplay 表示订单此前已结算过：只回放，不再发一次奖励。
	RechargeSettleReplay
)

// ---- 6035 已应用推荐编队 ----

// ApplyRecommendTeam 保存一次「应用推荐编队」的编队快照，返回存档后的副本。
// 每关只保留最后一次应用结果（客户端 UI 只展示当前选中的推荐队）。
func (s *Store) ApplyRecommendTeam(uid, sectionID int32, snaps []*model.SquadFormationSnapshot, now int64) ([]*model.SquadFormationSnapshot, bool) {
	if len(snaps) == 0 {
		return nil, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	p, ok := s.players[uid]
	if !ok || p == nil {
		return nil, false
	}
	stored := make([]*model.SquadFormationSnapshot, 0, len(snaps))
	for _, snap := range snaps {
		if snap == nil || len(snap.Raw) == 0 {
			continue
		}
		cp := make([]byte, len(snap.Raw))
		copy(cp, snap.Raw)
		stored = append(stored, &model.SquadFormationSnapshot{SquadID: snap.SquadID, Raw: cp})
	}
	if len(stored) == 0 {
		return nil, false
	}
	if p.AppliedRecommendTeams == nil {
		p.AppliedRecommendTeams = map[int32][]*model.SquadFormationSnapshot{}
	}
	p.AppliedRecommendTeams[sectionID] = stored
	p.UpdatedAt = now
	s.savePlayerLocked(uid)
	return stored, true
}

// AppliedRecommendTeam 读取某关已应用的推荐编队（无记录返回 nil, false）。
func (s *Store) AppliedRecommendTeam(uid, sectionID int32) ([]*model.SquadFormationSnapshot, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	p, ok := s.players[uid]
	if !ok || p == nil || p.AppliedRecommendTeams == nil {
		return nil, false
	}
	snaps, ok := p.AppliedRecommendTeams[sectionID]
	if !ok || len(snaps) == 0 {
		return nil, false
	}
	return snaps, true
}

// ---- 6037 塔层速通记录 ----

// RecordSpireFast 记录某层速通成绩：首次写入或 turn 更小时覆盖。
// 返回最终生效的记录与「本次是否刷新了记录」。
func (s *Store) RecordSpireFast(uid, spireID, turn int32, now int64) (*model.SpireFastRecord, bool) {
	if spireID == 0 || turn <= 0 {
		return nil, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	p, ok := s.players[uid]
	if !ok || p == nil {
		return nil, false
	}
	if p.SpireFastRecords == nil {
		p.SpireFastRecords = map[int32]*model.SpireFastRecord{}
	}
	cur, exists := p.SpireFastRecords[spireID]
	if exists && cur != nil && cur.Turn > 0 && cur.Turn <= turn {
		return cur, false
	}
	rec := &model.SpireFastRecord{SpireID: spireID, Turn: turn, Time: now, UpdatedAt: now}
	p.SpireFastRecords[spireID] = rec
	p.UpdatedAt = now
	s.savePlayerLocked(uid)
	return rec, true
}

// SpireFastRecord 读取某玩家某层的速通记录。
func (s *Store) SpireFastRecord(uid, spireID int32) (*model.SpireFastRecord, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	p, ok := s.players[uid]
	if !ok || p == nil || p.SpireFastRecords == nil {
		return nil, false
	}
	rec, ok := p.SpireFastRecords[spireID]
	if !ok || rec == nil {
		return nil, false
	}
	return rec, true
}

// ---- 排行榜聚合（跨玩家，只读）----

// PlayerCardSnapshot 是排行榜条目的展示卡字段（ChatInfo 的模型侧真源）。
//
// 只搬运 Player 里已有字段，不做任何推断：Combat 取 Player.Power（战力），
// Icon/Head 都取 Player.Icon（客户端 ChatInfo 的 icon 与 head 是同一头像资源）。
type PlayerCardSnapshot struct {
	UID           int32
	Name          string
	Icon          int32
	Level         int32
	NameCard      int32
	CommanderBG   int32
	PVPSeasonRank int32
	Birthday      int32
	CreateTime    int32
	Combat        int32
}

// SpireProgressRow 是 6036 rankingInfo 的一行：某玩家在该塔组的通关层数。
type SpireProgressRow struct {
	PlayerCardSnapshot
	Rank              int32
	TotalPassedLayers int32
	Time              int64
}

// SpireFastRankRow 是 6037 fastRankingInfo 的一行：某玩家某层的速通成绩。
type SpireFastRankRow struct {
	PlayerCardSnapshot
	Rank int32
	Turn int32
	Time int64
}

// SpireFastTopRow 是 6036 fastTopRankingInfo 的一行：某层的全服最佳 + 查询者成绩。
type SpireFastTopRow struct {
	SpireID int32
	Best    PlayerCardSnapshot
	Turn    int32
	MyTurn  int32
}

func cardOf(p *model.Player) PlayerCardSnapshot {
	if p == nil {
		return PlayerCardSnapshot{}
	}
	return PlayerCardSnapshot{
		UID:           p.UID,
		Name:          p.Name,
		Icon:          p.Icon,
		Level:         p.Level,
		NameCard:      p.NameCard,
		CommanderBG:   p.CommanderBG,
		PVPSeasonRank: p.PVPSeasonRank,
		Birthday:      p.Birthday,
		CreateTime:    int32(p.CreatedAt),
		Combat:        p.Power,
	}
}

// SpireProgressRows 聚合某塔组的全服通关层数排行（降序，同层数按达成时间升序）。
//
// spireType：1 = 热熔裂缝（PlayerPveState.Spire），2 = 属性塔（ThreeColorTowers[groupID]）。
// leves 是该组的层 id 序列（config.SpireGroupLeves），用于「组内已通关层数」计数，
// 不在 leves 里的层 id（历史脏数据）不计分。
func (s *Store) SpireProgressRows(groupID, spireType int32, leves []int32) []SpireProgressRow {
	allowed := make(map[int32]struct{}, len(leves))
	for _, id := range leves {
		allowed[id] = struct{}{}
	}

	s.mu.RLock()
	rows := make([]SpireProgressRow, 0, len(s.players))
	for uid, p := range s.players {
		if p == nil {
			continue
		}
		passed, ts := 0, int64(0)
		if pve := s.playerPveStates[uid]; pve != nil {
			var cleared []int32
			switch {
			case spireType == 2:
				if tower := pve.ThreeColorTowers[groupID]; tower != nil {
					cleared = tower.ClearFloors
					ts = tower.UpdatedAt
				}
			default:
				if pve.Spire != nil {
					cleared = pve.Spire.ClearFloors
					ts = pve.Spire.UpdatedAt
				}
			}
			for _, id := range cleared {
				if _, ok := allowed[id]; ok {
					passed++
				}
			}
		}
		if passed == 0 {
			continue // 未上榜：不伪造 0 层成绩
		}
		rows = append(rows, SpireProgressRow{
			PlayerCardSnapshot: cardOf(p),
			TotalPassedLayers:  int32(passed),
			Time:               ts,
		})
	}
	s.mu.RUnlock()

	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].TotalPassedLayers != rows[j].TotalPassedLayers {
			return rows[i].TotalPassedLayers > rows[j].TotalPassedLayers
		}
		if rows[i].Time != rows[j].Time {
			return rows[i].Time < rows[j].Time
		}
		return rows[i].UID < rows[j].UID
	})
	for i := range rows {
		rows[i].Rank = int32(i + 1)
	}
	return rows
}

// SpireFastRankRows 聚合某层全服速通排行（turn 升序，同 turn 按达成时间升序）。
func (s *Store) SpireFastRankRows(spireID int32) []SpireFastRankRow {
	if spireID == 0 {
		return nil
	}
	s.mu.RLock()
	rows := make([]SpireFastRankRow, 0, len(s.players))
	for _, p := range s.players {
		if p == nil || p.SpireFastRecords == nil {
			continue
		}
		rec := p.SpireFastRecords[spireID]
		if rec == nil || rec.Turn <= 0 {
			continue
		}
		rows = append(rows, SpireFastRankRow{
			PlayerCardSnapshot: cardOf(p),
			Turn:               rec.Turn,
			Time:               rec.Time,
		})
	}
	s.mu.RUnlock()

	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].Turn != rows[j].Turn {
			return rows[i].Turn < rows[j].Turn
		}
		if rows[i].Time != rows[j].Time {
			return rows[i].Time < rows[j].Time
		}
		return rows[i].UID < rows[j].UID
	})
	for i := range rows {
		rows[i].Rank = int32(i + 1)
	}
	return rows
}

// SpireFastTopRows 聚合若干层的全服最佳速通 + 查询者本人成绩（6036 的 fastTopRankingInfo）。
//
// 只返回全服确实有记录的层：没有记录就不写这一层（空 repeated 客户端安全）。
func (s *Store) SpireFastTopRows(uid int32, spireIDs []int32) []SpireFastTopRow {
	if len(spireIDs) == 0 {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make([]SpireFastTopRow, 0, len(spireIDs))
	for _, spireID := range spireIDs {
		if spireID == 0 {
			continue
		}
		var best *model.SpireFastRecord
		var bestCard PlayerCardSnapshot
		for _, p := range s.players {
			if p == nil || p.SpireFastRecords == nil {
				continue
			}
			rec := p.SpireFastRecords[spireID]
			if rec == nil || rec.Turn <= 0 {
				continue
			}
			if best == nil || rec.Turn < best.Turn || (rec.Turn == best.Turn && rec.Time < best.Time) {
				best = rec
				bestCard = cardOf(p)
			}
		}
		if best == nil {
			continue
		}
		myTurn := int32(0)
		if me := s.players[uid]; me != nil && me.SpireFastRecords != nil {
			if rec := me.SpireFastRecords[spireID]; rec != nil && rec.Turn > 0 {
				myTurn = rec.Turn
			}
		}
		out = append(out, SpireFastTopRow{
			SpireID: spireID,
			Best:    bestCard,
			Turn:    best.Turn,
			MyTurn:  myTurn,
		})
	}
	return out
}

// GrantRoutedRewards delivers arbitrary rewards (items, 233 currencies, 1004 commander exp,
// equips, AGs, SuperCatBalls, fashions, prestige 1013..1017, icons/frames/namecards/BGs, furniture)
// atomically through item_reward_router.go + prestige_store.go and persists once.
func (s *Store) GrantRoutedRewards(uid int32, cfg *config.ConfigManager, rewards []*pb.Reward) *GrantResult {
	out := &GrantResult{}
	if s == nil || len(rewards) == 0 {
		return out
	}
	if cfg == nil {
		cfg = config.GetConfigManager()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.players[uid] == nil {
		return out
	}
	rnd := mathrand.New(mathrand.NewSource(time.Now().UnixNano()))
	dirty := false
	for _, rw := range rewards {
		if rw == nil {
			continue
		}
		defID := rw.GetDefId()
		cnt := rw.GetCount()
		if defID <= 0 || cnt <= 0 {
			continue
		}
		if s.IsPrestigeItem(defID) {
			s.addPrestigeLocked(uid, defID, cnt)
			out.Rewards = append(out.Rewards, &pb.Reward{DefId: proto.Int32(defID), Count: proto.Int32(cnt)})
			dirty = true
			continue
		}
		if s.grantSingleRewardLocked(uid, defID, cnt, cfg, rnd, out) {
			dirty = true
		}
	}
	if dirty {
		s.savePlayerLocked(uid)
	}
	return out
}
