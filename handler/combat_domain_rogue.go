package handler

import (
	"server/pb"
)

// ---- M28 肉鸽 ----
// handleRogue 分派 M28 肉鸽域（350000-350019），handled=false 表示该 cmd 不属于本域。
func (d *CombatDomain) handleRogue(uid int32, cmd pb.CmdEnum, body []byte) (reply DomainReply, handled bool) {
	switch cmd {
	case pb.CmdEnum_CmdEnum_GetChapterInfo:
		rsp, sync := d.Rogue.HandleGetChapterInfo(uid, body)
		return DomainReply{Rsp: rsp, Sync: sync}, true
	case pb.CmdEnum_CmdEnum_GetSectionInfo:
		return DomainReply{Rsp: d.Rogue.HandleGetSectionInfo(uid, body)}, true
	case pb.CmdEnum_CmdEnum_ConfirmNode:
		return DomainReply{Rsp: d.Rogue.HandleConfirmNode(uid, body)}, true
	case pb.CmdEnum_CmdEnum_ConfirmEvent:
		rsp, sync := d.Rogue.HandleConfirmEvent(uid, body)
		return DomainReply{Rsp: rsp, Sync: sync}, true
	case pb.CmdEnum_CmdEnum_SetSupportAG:
		return DomainReply{Rsp: d.Rogue.HandleSetSupportAG(uid, body)}, true
	case pb.CmdEnum_CmdEnum_GetRoguePointReward:
		rsp, sync := d.Rogue.HandleGetRoguePointReward(uid, body)
		return DomainReply{Rsp: rsp, Sync: sync}, true
	case pb.CmdEnum_CmdEnum_GetRogueHandBookReward:
		rsp, sync := d.Rogue.HandleGetRogueHandBookReward(uid, body)
		return DomainReply{Rsp: rsp, Sync: sync}, true
	case pb.CmdEnum_CmdEnum_BlessEnhanced:
		rsp, sync := d.Rogue.HandleBlessEnhanced(uid, body)
		return DomainReply{Rsp: rsp, Sync: sync}, true
	case pb.CmdEnum_CmdEnum_GetRogueHandBook:
		return DomainReply{Rsp: d.Rogue.HandleGetRogueHandBook(uid, body)}, true
	case pb.CmdEnum_CmdEnum_RecoverRogueAG:
		rsp, sync := d.Rogue.HandleRecoverRogueAG(uid, body)
		return DomainReply{Rsp: rsp, Sync: sync}, true
	case pb.CmdEnum_CmdEnum_RogueBattleSettle:
		rsp, sync := d.Rogue.HandleRogueBattleSettle(uid, body)
		return DomainReply{Rsp: rsp, Sync: sync}, true
	case pb.CmdEnum_CmdEnum_GetExploreInfo:
		return DomainReply{Rsp: d.Rogue.HandleGetExploreInfo(uid, body)}, true
	case pb.CmdEnum_CmdEnum_RecoverRogueAGAll:
		rsp, sync := d.Rogue.HandleRecoverRogueAGAll(uid, body)
		return DomainReply{Rsp: rsp, Sync: sync}, true
	case pb.CmdEnum_CmdEnum_GetRecoverRogueStore:
		return DomainReply{Rsp: d.Rogue.HandleGetRecoverStore(uid, body)}, true
	case pb.CmdEnum_CmdEnum_RecoverAG:
		rsp, sync := d.Rogue.HandleRecoverAG(uid, body)
		return DomainReply{Rsp: rsp, Sync: sync}, true
	case pb.CmdEnum_CmdEnum_RecoverAllAG:
		rsp, sync := d.Rogue.HandleRecoverAllAG(uid, body)
		return DomainReply{Rsp: rsp, Sync: sync}, true
	case pb.CmdEnum_CmdEnum_QuitChapterSettle:
		rsp, sync := d.Rogue.HandleQuitChapterSettle(uid, body)
		return DomainReply{Rsp: rsp, Sync: sync}, true
	case pb.CmdEnum_CmdEnum_SetRogueAuto:
		return DomainReply{Rsp: d.Rogue.HandleSetRogueAuto(uid, body)}, true
	}
	return DomainReply{}, false
}
