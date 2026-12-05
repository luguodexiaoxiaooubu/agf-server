package game

// t73：RTA 真实对局编队构造。
//
// RTA 房间只保存选人快照（model.RTAPick：GUID/TableID/Level/Star/Tech/...），
// 不含面板数值；战斗所需的 HP/Atk/Def/... 必须从真实存档按 GUID 取，
// 与 6001 进图编队共用同一份面板（game.buildBattleArmorGirl），绝不重算或编造。

import (
	"fmt"

	"server/combat"
	"server/model"
	"server/pb"
)

// BuildRTASquadInput 用 RTA 选人快照 + 出战顺序构造 combat.SquadInput。
func BuildRTASquadInput(src SquadDataSource, uid int32, picks []model.RTAPick, order []int32) (*combat.SquadInput, error) {
	snap, _, err := BuildRTASquadSnapshotAndPb(src, uid, picks, order)
	return snap, err
}

// isPersistentStoreLike 识别真实持久化存储（如 *storage.Store），严禁负 UID 落到真实存档读写路径。
func isPersistentStoreLike(src SquadDataSource) bool {
	if _, ok := src.(interface{ AllPlayerUIDs() []int32 }); ok {
		return true
	}
	if _, ok := src.(interface {
		CombatSnapshot(int32) (*model.CombatState, bool)
	}); ok {
		return true
	}
	return false
}

// BuildRTASquadSnapshotAndPb 同时构造 combat.SquadInput 与 6001 EnterSection 所需 BattleSquad。
//
//   - order 里的未禁用 GUID 先按顺序入列，order 为空时才按未禁用 picks 顺延；
//   - 任一 pick 都找不到真实战姬时返回错误，由调用方拒绝结算（不造假阵容）；
//   - 负 UID（RTA 内存 AI 影子对手）仅允许搭配只读内存 botSrc，严禁落到真实 *storage.Store。
func BuildRTASquadSnapshotAndPb(src SquadDataSource, uid int32, picks []model.RTAPick, order []int32) (*combat.SquadInput, *pb.BattleSquad, error) {
	if src == nil || uid == 0 || len(picks) == 0 {
		return nil, nil, fmt.Errorf("rta squad: empty picks or zero uid=%d", uid)
	}
	if uid < 0 && isPersistentStoreLike(src) {
		return nil, nil, fmt.Errorf("rta squad: negative uid=%d forbidden on persistent store", uid)
	}
	byGUID := make(map[int32]*model.ArmorGirl, len(picks))
	byTable := make(map[int32]*model.ArmorGirl, len(picks))
	for _, ag := range src.GetPlayerArmorGirls(uid) {
		if ag == nil {
			continue
		}
		byGUID[ag.GUID] = ag
		if _, ok := byTable[ag.TableID]; !ok {
			byTable[ag.TableID] = ag
		}
	}
	pickByGUID := make(map[int32]model.RTAPick, len(picks))
	for _, p := range picks {
		pickByGUID[p.ID] = p
	}
	used := make(map[int32]bool, len(picks))
	selected := make([]*model.ArmorGirl, 0, len(picks))
	add := func(p model.RTAPick) {
		if p.IsBan {
			return
		}
		ag := byGUID[p.ID]
		if ag == nil {
			ag = byTable[p.TableID]
		}
		if ag == nil || used[ag.GUID] {
			return
		}
		used[ag.GUID] = true
		selected = append(selected, ag)
	}
	for _, guid := range order {
		if p, ok := pickByGUID[guid]; ok && !p.IsBan {
			add(p)
		}
	}
	// 只有显式 order 为空时才按 picks 补齐（若前端只传 4 个已过滤顺序，不再额外塞第 5 个被 ban/替补单位）。
	if len(selected) == 0 {
		for _, p := range picks {
			add(p)
		}
	}
	if len(selected) == 0 {
		return nil, nil, fmt.Errorf("rta squad: no archived armor girl for %d picks uid=%d", len(picks), uid)
	}
	formation := &model.Formation{SquadID: 1}
	for i, ag := range selected {
		if i >= maxSquadSlots {
			break
		}
		formation.Slots = append(formation.Slots, &model.FormationSlot{
			Position: int32(i + 1), ArmorGirlGUID: ag.GUID,
		})
	}
	view := rtaSquadSource{SquadDataSource: src, units: selected, formation: formation}
	var snap *combat.SquadInput
	var squadPb *pb.BattleSquad
	if uid < 0 {
		// 仅内存 Bot SquadDataSource（已通过 !isPersistentStoreLike 校验）放行负 UID。
		squad := buildSquadForSourceWithSquad(view, uid, 0, 1)
		snap, squadPb = buildSquadSnapshotFromBags(view, uid, 0, squad, false)
	} else {
		snap, squadPb = BuildSquadSnapshotWithSquad(view, uid, 0, 1, false)
	}
	if snap == nil || len(snap.Units) == 0 {
		return nil, nil, fmt.Errorf("rta squad: snapshot empty uid=%d", uid)
	}
	return snap, squadPb, nil
}

type rtaSquadSource struct {
	SquadDataSource
	units     []*model.ArmorGirl
	formation *model.Formation
}

func (s rtaSquadSource) GetPlayerArmorGirls(int32) []*model.ArmorGirl {
	return s.units
}

func (s rtaSquadSource) GetPlayerFormations(int32) []*model.Formation {
	return []*model.Formation{s.formation}
}
