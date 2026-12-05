package storage

import (
	"fmt"
	"sort"

	"server/config"
	"server/game"
	"server/model"
	"server/pb"
)

// 专属武装拥有状态存取（CmdID 4043 ArmorGirlWeaponPush，t62）。
//
// 键语义：uid -> 战姬 GUID（model.ArmorGirl.GUID，不是 ArmorgirlData tableID）
// -> *model.ArmorGirlWeapon。ID 字段即战姬 GUID（与客户端
// ExclusiveWeaponData.lua:10-18「id 为战姬 GUID」同口径）。
//
// 4044 与 4045 使用 CommitArmorGirlWeaponUpgrade 扣费并提交。

// GetPlayerArmorGirlWeapons 返回该玩家全部专属武装，按战姬 GUID 升序。
// 空玩家返回空切片（非 nil），调用方 4043 据此跳过推送、不伪造数据。
func (s *Store) GetPlayerArmorGirlWeapons(uid int32) []*model.ArmorGirlWeapon {
	s.mu.RLock()
	defer s.mu.RUnlock()

	bucket := s.playerArmorGirlWeapons[uid]
	if len(bucket) == 0 {
		return []*model.ArmorGirlWeapon{}
	}
	res := make([]*model.ArmorGirlWeapon, 0, len(bucket))
	for _, w := range bucket {
		if w == nil {
			continue
		}
		cpy := *w
		res = append(res, &cpy)
	}
	sort.Slice(res, func(i, j int) bool {
		return res[i].ID < res[j].ID
	})
	return res
}

// GetArmorGirlWeapon 取某战姬的专属武装（uid + 战姬 GUID 双键）。
// 不存在返回 (nil, false)；返回的是拷贝，调用方修改不影响存档。
func (s *Store) GetArmorGirlWeapon(uid, agGUID int32) (*model.ArmorGirlWeapon, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	bucket := s.playerArmorGirlWeapons[uid]
	if bucket == nil {
		return nil, false
	}
	w, ok := bucket[agGUID]
	if !ok || w == nil {
		return nil, false
	}
	cpy := *w
	return &cpy, true
}

// SetArmorGirlWeapon 显式写入某战姬的专属武装状态，供测试与管理工具使用。
// w.ID 必须等于 agGUID（双键一致性），否则拒绝写入。
func (s *Store) SetArmorGirlWeapon(uid, agGUID int32, w *model.ArmorGirlWeapon) error {
	if w == nil {
		return fmt.Errorf("armor girl weapon is nil (uid=%d agGUID=%d)", uid, agGUID)
	}
	if w.ID != agGUID {
		return fmt.Errorf("armor girl weapon id %d != agGUID %d", w.ID, agGUID)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.putArmorGirlWeaponLocked(uid, agGUID, w)
	s.savePlayerLocked(uid)
	return nil
}

func (s *Store) putArmorGirlWeaponLocked(uid, agGUID int32, w *model.ArmorGirlWeapon) {
	if s.playerArmorGirlWeapons == nil {
		s.playerArmorGirlWeapons = make(map[int32]map[int32]*model.ArmorGirlWeapon)
	}
	bucket := s.playerArmorGirlWeapons[uid]
	if bucket == nil {
		bucket = make(map[int32]*model.ArmorGirlWeapon)
		s.playerArmorGirlWeapons[uid] = bucket
	}
	cpy := *w
	bucket[agGUID] = &cpy
}

// CommitArmorGirlWeaponUpgrade commits the prepared transition and its full cost.
// The expected state is nil when the transition unlocks a weapon for the first time.
func (s *Store) CommitArmorGirlWeaponUpgrade(uid, agGUID, tableID int32, expected, next *model.ArmorGirlWeapon, cost *config.ItemCostConfig) bool {
	return s.CommitArmorGirlWeaponUpgradeWithCode(uid, agGUID, tableID, expected, next, cost) == 0
}

// CommitArmorGirlWeaponUpgradeWithCode 在单写锁内原子校验余额/材料与武器状态并发起扣费提交。
// 返回 0 表示成功，否则返回对应协议错误码（Err_ParamError / ErrorEnum_NoGold / ErrorEnum_ArmorGirlLackOfMaterial）。
func (s *Store) CommitArmorGirlWeaponUpgradeWithCode(uid, agGUID, tableID int32, expected, next *model.ArmorGirlWeapon, cost *config.ItemCostConfig) int32 {
	if next == nil || next.ID != agGUID || cost == nil {
		return int32(pb.Err_ParamError)
	}
	var gold int64
	for _, entry := range cost.MoneyCost {
		if entry.CostNum == 0 {
			continue
		}
		if entry.ItemID != pb.CoinGold || entry.CostNum < 0 {
			return int32(pb.Err_ParamError)
		}
		gold += int64(entry.CostNum)
	}
	materials := make(map[int32]int64, len(cost.ItemCost))
	materialIDs := make([]int32, 0, len(cost.ItemCost))
	for _, entry := range cost.ItemCost {
		if entry.CostNum > 0 {
			if materials[entry.ItemID] == 0 {
				materialIDs = append(materialIDs, entry.ItemID)
			}
			materials[entry.ItemID] += int64(entry.CostNum)
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	player := s.players[uid]
	ag, ok := s.findPlayerArmorGirlLocked(uid, agGUID)
	if player == nil || !ok || ag.TableID != tableID {
		return int32(pb.Err_ParamError)
	}
	current := s.playerArmorGirlWeapons[uid][agGUID]
	if (current == nil) != (expected == nil) || (current != nil && *current != *expected) {
		return int32(pb.Err_ParamError)
	}
	if player.Gold < gold {
		return int32(pb.ErrorEnum_ErrorEnum_NoGold)
	}
	items := s.playerItems[uid]
	for _, id := range materialIDs {
		if item := items[id]; item == nil || int64(item.Count) < materials[id] {
			return int32(pb.ErrorEnum_ErrorEnum_ArmorGirlLackOfMaterial)
		}
	}

	player.Gold -= gold
	for _, id := range materialIDs {
		item := items[id]
		item.Count -= int32(materials[id])
		item.UpdateTime = s.nextItemUpdateTimeLocked()
		if item.Count == 0 {
			delete(items, id)
		}
	}
	s.putArmorGirlWeaponLocked(uid, agGUID, next)
	prevUpdateTime := ag.UpdateTime
	ts := s.nextArmorGirlUpdateTimeLocked()
	if game.ApplyWeaponSkillToModel(ag, next, ts) {
		ag.UpdateTime = ts
	}
	s.refreshCombatLocked(ag)
	if ag.UpdateTime == prevUpdateTime {
		ag.UpdateTime = s.nextArmorGirlUpdateTimeLocked()
	}
	s.savePlayerLocked(uid)
	return 0
}
