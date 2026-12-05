package handler

// t91 编队族：1002 改名 / 1004 替换 / 1006 预设查询 / 1008 预设改名。
//
// 客户端语义依据（t31 protocol-dossiers 编队 4 档，双真源已精读）：
//   1002 FormationName      Req{1 squadId, 2 squadName} → S2C{1 err, 2 单队快照}
//     回调 OnFormationNameCallBack :1022-1032 → SetSquadData 全量重建。
//   1004 FormationReplace   Req{1 repeated squadFormation} → S2C{1 err, 2 repeated}
//     发送侧 squadName 恒 ""、isMain 恒 false（RequestCenter :204-222）；
//     失败包 DataManager 调 SetData(msg)（:1002-1019），故失败也须带快照。
//   1006 getAgAutoSkill     Req{1 agTableId} → S2C{1 err, 2 agTableId, 3 repeated}
//     DataManager 层成功分支为空（:4865-4875），全交 UI；
//     Utility.AutoSkillSet 要求 change==0 条目（否则 UIAutoSettingCtrl
//     TeamSetAgNameCallBack :124-129 取 tempx=nil 崩溃）。
//   1008 SetAgAutoSkillIndexName Req{1? agTableId, 2? index, 3? indexName}
//     → S2C{1 err}；成功 UI 已乐观更新（TeamSetSetAgAutoSkillIndexName :4889）。
//
// 三写同源：写入口唯一收敛 storage/formation_family.go；本文件只读/调方法。
// 出战链：1004 改动 playerFormations → 6001 game.BuildSquadForPlayer 经
// DefaultFormation 读同一份存档（1005 FormationDefault 负责切换默认队）。

import (
	"fmt"
	"log"
	"sort"

	"google.golang.org/protobuf/proto"

	"server/model"
	"server/pb"
)

// squadToPb 编队存档 → 生成类型（与登录快照同一结构体，见 login.go）。
//
// 字段对齐：FormationSlot.ArmorGirlGUID → armorGirlId（实例 GUID，
// SetSquadData :105 语义）；Position/IsMain 直填；
// AutoSkillIndex 经 normalizeAutoSkillIndex 归一后下发；Assist 原样透传。
// nil 输入返回 nil。
func squadToPb(f *model.Formation) *pb.SquadFormation {
	if f == nil {
		return nil
	}
	var slots []*pb.ArmorGirlFormation
	for _, s := range f.Slots {
		if s == nil {
			continue
		}
		slots = append(slots, &pb.ArmorGirlFormation{
			Position:       proto.Int32(s.Position),
			ArmorGirlId:    proto.Int32(s.ArmorGirlGUID),
			IsMain:         proto.Bool(s.IsMain),
			AutoSkillIndex: proto.Int32(normalizeAutoSkillIndex(s.AutoSkillIndex)),
		})
	}
	return &pb.SquadFormation{
		SquadId:      proto.Int32(f.SquadID),
		SquadName:    proto.String(f.SquadName),
		ArmorGirlSet: slots,
		Assist:       append([]int32(nil), f.Assist...),
	}
}

// formationErr 通用 fail-closed 回包（编码失败仅记日志，不断连）。
func formationErrLog(format string, args ...interface{}) {
	log.Printf("[Formation] "+format, args...)
}

// HandleFormationName 处理 CmdID 1002（小队改名）。返回已编码 S2C。
func (h *PlayerHandler) HandleFormationName(uid int32, req *pb.FormationNameReq) ([]byte, error) {
	if req == nil {
		return nil, fmt.Errorf("nil FormationNameReq")
	}
	if req.SquadID <= 0 || !h.cfg.IsValidSquadID(req.SquadID) {
		formationErrLog("RenameFormation invalid squad uid=%d squad=%d", uid, req.SquadID)
		return pb.MarshalFormationNameRsp(int32(pb.ErrorEnum_ErrorEnum_FAIL), nil)
	}
	if err := h.store.EnsureAndRenameFormation(uid, req.SquadID, req.SquadName); err != nil {
		formationErrLog("RenameFormation uid=%d squad=%d err: %v", uid, req.SquadID, err)
		// 缺失编队无快照可带：裸 errorCode（客户端走 ErrorMessageHandler）。
		return pb.MarshalFormationNameRsp(int32(pb.ErrorEnum_ErrorEnum_FAIL), nil)
	}
	f, _ := h.store.GetFormation(uid, req.SquadID)
	return pb.MarshalFormationNameRsp(int32(pb.Err_Success), squadToPb(f))
}

const maxFormationSquadSlots = 4

// HandleFormationReplace 处理 CmdID 1004（编队替换/保存）。返回已编码 S2C。
//
// 整包原子校验后逐队落盘：
//   - 队号非法 → FAIL
//   - 槽位数 > 4 → SquadMaxSizeLimit (2001)
//   - 槽位 position ∉ [1..4] 或同队 position 重复 → SquadPosIsError (2003)
//   - GUID 非该玩家所有或禁上阵类型 (99900134) → FAIL
//   - 同队 GUID 重复或触发 ArmorgirlData.sameAg 互斥 → SquadArmorGirlIsUsed (2004)
//
// 失败均 fail-closed 并带请求队中当前已存在的快照供客户端回滚。
func (h *PlayerHandler) HandleFormationReplace(uid int32, req *pb.FormationReplaceReq) ([]byte, error) {
	if req == nil || len(req.Squads) == 0 {
		return pb.MarshalFormationReplaceRsp(int32(pb.ErrorEnum_ErrorEnum_FAIL), nil)
	}
	// 1. 原子校验：队号合法性 + 槽位数量/位置 + GUID 归属 + 禁上阵/sameAg 互斥。
	for _, sq := range req.Squads {
		if sq == nil || !h.cfg.IsValidSquadID(sq.SquadID) {
			formationErrLog("ReplaceFormation invalid squad uid=%d", uid)
			return pb.MarshalFormationReplaceRsp(int32(pb.ErrorEnum_ErrorEnum_FAIL), h.snapshotOf(uid, req))
		}
		usedPos := make(map[int32]bool, maxFormationSquadSlots)
		usedGUID := make(map[int32]bool, maxFormationSquadSlots)
		var tableIDs []int32
		validSlotCount := 0
		for _, sl := range sq.Slots {
			if sl == nil {
				continue
			}
			validSlotCount++
			if validSlotCount > maxFormationSquadSlots {
				formationErrLog("ReplaceFormation max size exceeded uid=%d squad=%d", uid, sq.SquadID)
				return pb.MarshalFormationReplaceRsp(int32(pb.ErrorEnum_ErrorEnum_SquadMaxSizeLimit), h.snapshotOf(uid, req))
			}
			if sl.Position < 1 || sl.Position > maxFormationSquadSlots || usedPos[sl.Position] {
				formationErrLog("ReplaceFormation invalid/dup pos uid=%d squad=%d pos=%d", uid, sq.SquadID, sl.Position)
				return pb.MarshalFormationReplaceRsp(int32(pb.ErrorEnum_ErrorEnum_SquadPosIsError), h.snapshotOf(uid, req))
			}
			usedPos[sl.Position] = true
			if sl.ArmorGirlID <= 0 {
				formationErrLog("ReplaceFormation empty guid uid=%d squad=%d pos=%d", uid, sq.SquadID, sl.Position)
				return pb.MarshalFormationReplaceRsp(int32(pb.ErrorEnum_ErrorEnum_SquadPosIsError), h.snapshotOf(uid, req))
			}
			ag, ok := h.store.FindPlayerArmorGirl(uid, sl.ArmorGirlID)
			if !ok || ag == nil {
				formationErrLog("ReplaceFormation foreign guid uid=%d squad=%d guid=%d", uid, sq.SquadID, sl.ArmorGirlID)
				return pb.MarshalFormationReplaceRsp(int32(pb.ErrorEnum_ErrorEnum_FAIL), h.snapshotOf(uid, req))
			}
			if usedGUID[sl.ArmorGirlID] {
				formationErrLog("ReplaceFormation dup guid uid=%d squad=%d guid=%d", uid, sq.SquadID, sl.ArmorGirlID)
				return pb.MarshalFormationReplaceRsp(int32(pb.ErrorEnum_ErrorEnum_SquadArmorGirlIsUsed), h.snapshotOf(uid, req))
			}
			usedGUID[sl.ArmorGirlID] = true
			if h.cfg.IsArmorGirlForbidBattle(ag.TableID) {
				formationErrLog("ReplaceFormation forbid battle type uid=%d squad=%d table=%d", uid, sq.SquadID, ag.TableID)
				return pb.MarshalFormationReplaceRsp(int32(pb.ErrorEnum_ErrorEnum_FAIL), h.snapshotOf(uid, req))
			}
			for _, prevTable := range tableIDs {
				if h.cfg.AreArmorGirlsSameAGConflict(ag.TableID, prevTable) {
					formationErrLog("ReplaceFormation sameAg conflict uid=%d squad=%d t1=%d t2=%d", uid, sq.SquadID, ag.TableID, prevTable)
					return pb.MarshalFormationReplaceRsp(int32(pb.ErrorEnum_ErrorEnum_SquadArmorGirlIsUsed), h.snapshotOf(uid, req))
				}
			}
			tableIDs = append(tableIDs, ag.TableID)
		}
	}
	// 2. 落盘（队名空保护与特殊队按需创建在 storage 内）。
	var snapshots []*pb.SquadFormation
	for _, sq := range req.Squads {
		stored, _, err := h.store.ReplaceFormationSquad(uid, &model.Formation{
			SquadID:   sq.SquadID,
			SquadName: sq.SquadName,
			Slots:     squadSlotsToModel(sq.Slots),
			Assist:    append([]int32(nil), sq.Assist...),
		})
		if err != nil {
			formationErrLog("ReplaceFormationSquad uid=%d squad=%d err: %v", uid, sq.SquadID, err)
			return pb.MarshalFormationReplaceRsp(int32(pb.ErrorEnum_ErrorEnum_SysError), h.snapshotOf(uid, req))
		}
		snapshots = append(snapshots, squadToPb(stored))
	}
	return pb.MarshalFormationReplaceRsp(int32(pb.Err_Success), snapshots)
}

// snapshotOf 取请求队中当前已存在的快照（1004 失败包用，见 DataManager :1002-1019）。
func (h *PlayerHandler) snapshotOf(uid int32, req *pb.FormationReplaceReq) []*pb.SquadFormation {
	var out []*pb.SquadFormation
	if req == nil {
		return out
	}
	for _, sq := range req.Squads {
		if sq == nil {
			continue
		}
		if f, ok := h.store.GetFormation(uid, sq.SquadID); ok {
			out = append(out, squadToPb(f))
		}
	}
	return out
}

// squadSlotsToModel Req 槽位 → 存档槽位（字段直拷；position 由战斗层钳制）。
func squadSlotsToModel(slots []*pb.FormationSlotReq) []*model.FormationSlot {
	out := make([]*model.FormationSlot, 0, len(slots))
	for _, s := range slots {
		if s == nil {
			continue
		}
		out = append(out, &model.FormationSlot{
			Position:       s.Position,
			ArmorGirlGUID:  s.ArmorGirlID,
			IsMain:         s.IsMain,
			AutoSkillIndex: s.AutoSkillIndex,
		})
	}
	return out
}

// autoSkillDefaultPlans 客户端默认档（TableSkillNameDataManager.AddData：1-4 空名）。
var autoSkillDefaultPlans = []int32{1, 2, 3, 4}

// normalizeAutoSkillIndex 把槽位的「未选」档位号归一到客户端默认档 1。
//
// 存档契约：ArmorGirlFormation.autoSkillIndex <= 0 表示玩家尚未为该战姬选过方案
// （storage.SelectedAutoSkillPlanIDs :342 据此跳过，回退最小 planID 规则）。
// 但**下发端不能原样送 0**：客户端 UITeamInfoCtrl.OnAGInfoSkillClick :221 取到该值后
// 作为 Skillindex 传给 UIAutoSettingCtrl，只有 nil 才回退 1（:1860-1862），0 会一路透传；
// FirstOpenusePlan :312 → SetPlanLeft(0) → RefreshSkill(1, 0) 按
// (index==0 and change==0) 匹配，而 1006 回包最低档位是 index=1（autoSkillDefaultPlans），
// 于是 tempSkilldata 保持 nil，:522 索引空表 → LuaException "attempt to index a nil value"。
// 2026-11-03 21:30:10 实测即此崩溃。0/负数一律视为未选 → 1。
func normalizeAutoSkillIndex(idx int32) int32 {
	if idx <= 0 {
		return 1
	}
	return idx
}

// HandleGetAgAutoSkill 处理 CmdID 1006（技能预设查询）。返回已编码 S2C。
//
// 基础档 = 默认 4 档 ∪ 已存改名档（升序去重），再叠加该战姬**全部已保存方案**
// （每档 × 每形态各一条，带完整 skillConfig/use），由 buildAutoSkillEntries 组装
// （server/handler/formation_autoskill.go）。t2 之前这里自己拼 Change 恒 0 的空槽条目，
// 导致 1007 保存的方案内容与形态在 1006 回读时整条丢失（玩家切形态看到空方案）。
//
// 每 plan ≥1 条 change==0 是 UIAutoSettingCtrl :124-129 的防崩红线，merge 阶段保证。
// 归属不校验（档案：只做存取）。
func (h *PlayerHandler) HandleGetAgAutoSkill(uid int32, req *pb.GetAgAutoSkillReq) ([]byte, error) {
	if req == nil {
		return nil, fmt.Errorf("nil GetAgAutoSkillReq")
	}
	stored := h.store.GetAutoSkillNames(uid, req.AgTableID)
	names := make(map[int32]string, len(stored))
	seen := make(map[int32]bool)
	var indices []int32
	for _, idx := range autoSkillDefaultPlans {
		if !seen[idx] {
			seen[idx] = true
			indices = append(indices, idx)
		}
	}
	for idx, name := range stored {
		names[idx] = name
		if !seen[idx] {
			seen[idx] = true
			indices = append(indices, idx)
		}
	}
	sort.Slice(indices, func(i, j int) bool { return indices[i] < indices[j] })
	return pb.MarshalGetAgAutoSkillRsp(int32(pb.Err_Success), req.AgTableID,
		buildAutoSkillEntries(uid, req.AgTableID, indices, names))
}

// HandleSetAgAutoSkillIndexName 处理 CmdID 1008（技能预设改名）。返回已编码 S2C。
func (h *PlayerHandler) HandleSetAgAutoSkillIndexName(uid int32, req *pb.SetAgAutoSkillIndexNameReq) ([]byte, error) {
	if req == nil {
		return nil, fmt.Errorf("nil SetAgAutoSkillIndexNameReq")
	}
	if req.AgTableID <= 0 || req.Index <= 0 {
		formationErrLog("SetAgAutoSkillIndexName bad args uid=%d table=%d index=%d", uid, req.AgTableID, req.Index)
		return pb.MarshalSetAgAutoSkillIndexNameRsp(int32(pb.ErrorEnum_ErrorEnum_FAIL))
	}
	h.store.SetAutoSkillIndexName(uid, req.AgTableID, req.Index, req.IndexName)
	return pb.MarshalSetAgAutoSkillIndexNameRsp(int32(pb.Err_Success))
}
