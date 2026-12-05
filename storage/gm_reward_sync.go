package storage

import (
	"sort"

	"server/config"
	"server/model"
	"server/pb"
)

type gmRewardUnlockState struct {
	fashions         map[int32]struct{}
	headIcons        map[int32]struct{}
	headFrames       map[int32]struct{}
	nameCards        map[int32]struct{}
	commanderBGs     map[int32]struct{}
	superCatBallIDs  map[int32]struct{}
	supportGirlIDs   map[int32]struct{}
	handbookGroupIDs map[int32]struct{}
}

// GMRewardUnlockDelta 汇总某个 UID 在一组成功 GM 发奖中实际新增的解锁项。
// 基础资产由网络层读取当前终值快照；这里只保留需要增量追加的少量字段。
type GMRewardUnlockDelta struct {
	Fashions         []int32
	HeadIcons        []int32
	HeadFrames       []int32
	NameCards        []int32
	CommanderBGs     []int32
	SuperCatBallIDs  []int32
	SupportGirlIDs   []int32
	HandbookGroupIDs []int32
	FurnitureRev     uint64
}

// GMRewardRevision 返回某 UID 最近一次成功 GM 发奖后的单调版本。
func (s *Store) GMRewardRevision(uid int32) uint64 {
	if s == nil || uid <= 0 {
		return 0
	}
	s.gmMu.Lock()
	defer s.gmMu.Unlock()
	return s.gmRewardRevisions[uid]
}

// GMRewardUnlockSnapshot 返回该 UID 经 GM 发放累计解锁的全部增量项。
// 它不依赖可淘汰的请求收据，网络层按连接已发送集合自行求差。
func (s *Store) GMRewardUnlockSnapshot(uid int32) GMRewardUnlockDelta {
	var delta GMRewardUnlockDelta
	if s == nil || uid <= 0 {
		return delta
	}
	s.gmMu.Lock()
	state := s.gmRewardUnlocks[uid]
	delta.Fashions = sortedPositiveIDs(state.fashions)
	delta.HeadIcons = sortedPositiveIDs(state.headIcons)
	delta.HeadFrames = sortedPositiveIDs(state.headFrames)
	delta.NameCards = sortedPositiveIDs(state.nameCards)
	delta.CommanderBGs = sortedPositiveIDs(state.commanderBGs)
	delta.SuperCatBallIDs = sortedPositiveIDs(state.superCatBallIDs)
	if len(state.supportGirlIDs) > 0 {
		delta.SupportGirlIDs = sortedPositiveIDs(state.supportGirlIDs)
	}
	if len(state.handbookGroupIDs) > 0 {
		delta.HandbookGroupIDs = sortedPositiveIDs(state.handbookGroupIDs)
	}
	delta.FurnitureRev = s.gmFurnitureRev[uid]
	s.gmMu.Unlock()
	return delta
}

// GMRewardTrackedItemIDs 返回经 GM 发放、可能需要补发零余额终值的背包道具。
func (s *Store) GMRewardTrackedItemIDs(uid int32) []int32 {
	if s == nil || uid <= 0 {
		return nil
	}
	s.gmMu.Lock()
	ids := make(map[int32]struct{}, len(s.gmRewardItemIDs[uid]))
	for id := range s.gmRewardItemIDs[uid] {
		ids[id] = struct{}{}
	}
	s.gmMu.Unlock()
	return sortedPositiveIDs(ids)
}

// GMRewardEquipDelta 返回该 UID 在 (afterRevision, upToRevision] 区间内经 GM 发放
// 实际新增的装备实例 GUID（升序去重）。
//
// 仅当区间内所有 revision 的进程内回执均未淘汰且完整覆盖时返回 complete=true；
// 只要有任意 revision 的回执缺失/淘汰，即返回 (nil, false)，由网络层回退全量快照兜底。
func (s *Store) GMRewardEquipDelta(uid int32, afterRevision, upToRevision uint64) ([]int32, bool) {
	if s == nil || uid <= 0 || upToRevision == 0 || upToRevision <= afterRevision {
		return nil, true
	}
	expected := upToRevision - afterRevision
	s.gmMu.Lock()
	defer s.gmMu.Unlock()
	if len(s.gmReceipts) == 0 {
		return nil, false
	}
	covered := make(map[uint64]struct{})
	equipIDs := make(map[int32]struct{})
	for _, receipt := range s.gmReceipts {
		if receipt.UID != uid || receipt.Revision == 0 {
			continue
		}
		if receipt.Revision <= afterRevision || receipt.Revision > upToRevision {
			continue
		}
		covered[receipt.Revision] = struct{}{}
		for _, entity := range receipt.Grant.Entities {
			if entity.Kind == GMRewardKindEquip && entity.GUID > 0 {
				equipIDs[entity.GUID] = struct{}{}
			}
		}
	}
	if uint64(len(covered)) != expected {
		return nil, false
	}
	if len(equipIDs) == 0 {
		return nil, true
	}
	return sortedPositiveIDs(equipIDs), true
}

// SnapshotPlayerEquipsByIDs 返回该玩家指定装备 GUID 集合的深拷贝快照（按 ID 升序）。
func (s *Store) SnapshotPlayerEquipsByIDs(uid int32, ids []int32) []*model.PlayerEquip {
	if s == nil || uid <= 0 || len(ids) == 0 {
		return nil
	}
	wanted := make(map[int32]struct{}, len(ids))
	for _, id := range ids {
		if id > 0 {
			wanted[id] = struct{}{}
		}
	}
	if len(wanted) == 0 {
		return nil
	}
	s.mu.RLock()
	out := make([]*model.PlayerEquip, 0, len(wanted))
	for _, equip := range s.playerEquips[uid] {
		if equip == nil {
			continue
		}
		if _, ok := wanted[equip.ID]; !ok {
			continue
		}
		out = append(out, clonePlayerEquip(equip))
	}
	s.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// GMSupportGirlsByIDs returns copies of the requested support AG inventory
// entries. The map key is SupportagData_Xls.id.
func (s *Store) GMSupportGirlsByIDs(uid int32, ids []int32) []*pb.SupportGirl {
	if s == nil || uid <= 0 || len(ids) == 0 {
		return nil
	}
	wanted := make(map[int32]struct{}, len(ids))
	for _, id := range ids {
		if id > 0 {
			wanted[id] = struct{}{}
		}
	}
	if len(wanted) == 0 {
		return nil
	}
	rows := s.GetPlayerSupportGirls(uid)
	out := make([]*pb.SupportGirl, 0, len(wanted))
	for _, row := range rows {
		if row == nil {
			continue
		}
		if _, ok := wanted[row.ID]; !ok {
			continue
		}
		out = append(out, &pb.SupportGirl{
			Id:           protoInt32(row.ID),
			ShowId:       protoInt32(row.ShowID),
			Favorability: protoInt32(row.Favorability),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].GetId() < out[j].GetId() })
	return out
}

// incrementGMRewardRevisionLocked 只由成功的新发奖在持有 gmMu 时调用。
func (s *Store) incrementGMRewardRevisionLocked(uid int32) uint64 {
	if s.gmRewardRevisions == nil {
		s.gmRewardRevisions = make(map[int32]uint64)
	}
	s.gmRewardRevisions[uid]++
	return s.gmRewardRevisions[uid]
}

// mergeGMRewardStateLocked 在持有 gmMu 时合并本次真实路由产物。
func (s *Store) mergeGMRewardStateLocked(uid int32, result GMRewardResult, cfg *config.ConfigManager) {
	if s.gmRewardUnlocks == nil {
		s.gmRewardUnlocks = make(map[int32]gmRewardUnlockState)
	}
	state := s.gmRewardUnlocks[uid]
	if state.fashions == nil {
		state.fashions = make(map[int32]struct{})
	}
	if state.headIcons == nil {
		state.headIcons = make(map[int32]struct{})
	}
	if state.headFrames == nil {
		state.headFrames = make(map[int32]struct{})
	}
	if state.nameCards == nil {
		state.nameCards = make(map[int32]struct{})
	}
	if state.commanderBGs == nil {
		state.commanderBGs = make(map[int32]struct{})
	}
	if state.superCatBallIDs == nil {
		state.superCatBallIDs = make(map[int32]struct{})
	}
	if state.supportGirlIDs == nil {
		state.supportGirlIDs = make(map[int32]struct{})
	}
	if state.handbookGroupIDs == nil {
		state.handbookGroupIDs = make(map[int32]struct{})
	}
	mergeIDs(state.fashions, result.sync.Fashions)
	mergeIDs(state.headIcons, result.sync.HeadIcons)
	mergeIDs(state.headFrames, result.sync.HeadFrames)
	mergeIDs(state.nameCards, result.sync.NameCards)
	mergeIDs(state.commanderBGs, result.sync.CommanderBGs)
	mergeIDs(state.superCatBallIDs, result.sync.SuperCatBallIDs)
	mergeIDs(state.supportGirlIDs, result.sync.SupportGirlIDs)
	for _, reward := range result.Rewards {
		if gid, ok := config.HandbookAGGroupIDForTableID(reward.ID); ok {
			state.handbookGroupIDs[gid] = struct{}{}
		}
		if gid, ok := config.HandbookSupportGroupIDForID(reward.ID); ok {
			state.handbookGroupIDs[gid] = struct{}{}
		}
	}
	for _, supID := range result.sync.SupportGirlIDs {
		if gid, ok := config.HandbookSupportGroupIDForID(supID); ok {
			state.handbookGroupIDs[gid] = struct{}{}
		}
	}
	s.gmRewardUnlocks[uid] = state
	if len(result.sync.FurnitureIDs) > 0 {
		if s.gmFurnitureRev == nil {
			s.gmFurnitureRev = make(map[int32]uint64)
		}
		s.gmFurnitureRev[uid] = s.gmRewardRevisions[uid]
	}

	if s.gmRewardItemIDs == nil {
		s.gmRewardItemIDs = make(map[int32]map[int32]struct{})
	}
	itemIDs := s.gmRewardItemIDs[uid]
	if itemIDs == nil {
		itemIDs = make(map[int32]struct{})
	}
	for _, reward := range result.Rewards {
		if cfg == nil || reward.ID <= 0 || isNonBagEntityRewardID(reward.ID, cfg) {
			continue
		}
		if _, ok := cfg.GetItemList(reward.ID); ok || cfg.IsGMRewardOathItemID(reward.ID) {
			itemIDs[reward.ID] = struct{}{}
		}
	}
	s.gmRewardItemIDs[uid] = itemIDs
}

func mergeIDs(dst map[int32]struct{}, ids []int32) {
	for _, id := range ids {
		if id > 0 {
			dst[id] = struct{}{}
		}
	}
}

func sortedPositiveIDs(set map[int32]struct{}) []int32 {
	ids := make([]int32, 0, len(set))
	for id := range set {
		if id > 0 {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}
