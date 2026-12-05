package handler

import (
	"server/pb"
)

// ---- M21 世界 Boss ----
// handleWorldBoss 分派 M21 世界 Boss 域（220001-220009），handled=false 表示该 cmd 不属于本域。
func (d *CombatDomain) handleWorldBoss(uid int32, cmd pb.CmdEnum, body []byte) (reply DomainReply, handled bool) {
	switch cmd {
	case pb.CmdEnum_CmdEnum_WorldBossMain:
		rsp, sync, pushes := d.WorldBoss.HandleMainWithPushes(uid, body)
		return DomainReply{Rsp: rsp, Sync: sync, Pushes: pushes}, true
	case pb.CmdEnum_CmdEnum_WorldBossRankList:
		return DomainReply{Rsp: d.WorldBoss.HandleRankList(uid, body)}, true
	case pb.CmdEnum_CmdEnum_HistoryRankList:
		return DomainReply{Rsp: d.WorldBoss.HandleHistoryRankList(uid, body)}, true
	case pb.CmdEnum_CmdEnum_GetRankTeamInfo:
		return DomainReply{Rsp: d.WorldBoss.HandleGetRankTeamInfo(uid, body)}, true
	case pb.CmdEnum_CmdEnum_WorldBossChoiceSection:
		return DomainReply{Rsp: d.WorldBoss.HandleChoiceSection(uid, body)}, true
	case pb.CmdEnum_CmdEnum_BattleLog:
		return DomainReply{Rsp: d.WorldBoss.HandleBattleLog(uid, body)}, true
	case pb.CmdEnum_CmdEnum_linkView:
		return DomainReply{Rsp: d.WorldBoss.HandleLinkView(uid, body)}, true
	case pb.CmdEnum_CmdEnum_WorldBossSettleAccounts:
		rsp, sync := d.WorldBoss.HandleSettleAccounts(uid, body)
		return DomainReply{Rsp: rsp, Sync: sync}, true
	case pb.CmdEnum_CmdEnum_WorldBossSweep:
		rsp, sync := d.WorldBoss.HandleSweep(uid, body)
		return DomainReply{Rsp: rsp, Sync: sync}, true
	}
	return DomainReply{}, false
}
