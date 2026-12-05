package handler

import (
	"server/pb"
)

// ---- M25 RTA ----
// handleRTA 分派 M25 RTA 域（300000-300020），handled=false 表示该 cmd 不属于本域。
func (d *CombatDomain) handleRTA(uid int32, cmd pb.CmdEnum, body []byte) (reply DomainReply, handled bool) {
	switch cmd {
	case pb.CmdEnum_CmdEnum_GetRTAServerInfo:
		return DomainReply{Rsp: d.RTA.HandleServerInfo(uid, body)}, true
	case pb.CmdEnum_CmdEnum_SaveIntDatas:
		return DomainReply{Rsp: d.RTA.HandleSaveIntDatas(uid, body)}, true
	case pb.CmdEnum_CmdEnum_GetIntDatas:
		return DomainReply{Rsp: d.RTA.HandleGetIntDatas(uid, body)}, true
	// 房间/选人会话 300001~300018：状态机在 rta_session.go，一条 case 统一分派。
	// 注意：这几个号必须由 tcp_server 的 RTA 专用 case 调度（先回包后推送），
	// 若走合并 case 的 pushes→rsp 顺序，客户端会在收到 RTAMatch_S2C 之前就跳状态。
	case pb.CmdEnum_CmdEnum_RTALogin, pb.CmdEnum_CmdEnum_RTAMain, pb.CmdEnum_CmdEnum_RTAMatch,
		pb.CmdEnum_CmdEnum_RTACancelMatch, pb.CmdEnum_CmdEnum_RTAEnterRoom, pb.CmdEnum_CmdEnum_RTAPreBan,
		pb.CmdEnum_CmdEnum_RTAPick, pb.CmdEnum_CmdEnum_RTABan, pb.CmdEnum_CmdEnum_RTAChangePosition,
		pb.CmdEnum_CmdEnum_Reconnect, pb.CmdEnum_CmdEnum_RTAExpression, pb.CmdEnum_CmdEnum_GetRTABattleLog,
		pb.CmdEnum_CmdEnum_GetRTARankList, pb.CmdEnum_CmdEnum_GetHallOfFame, pb.CmdEnum_CmdEnum_Preliminary:
		return d.RTA.HandleSession(uid, cmd, body)
	}
	return DomainReply{}, false
}
