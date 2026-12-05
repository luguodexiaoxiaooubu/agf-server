package network

import (
	"log"
	"net"
	"time"

	"server/combat"
	"server/handler"
	"server/model"
	"server/pb"
	"server/storage"
)

// 本文件由 tcp_server.go 机械切分而来（零语义变更），承载社交/编队/充值/公会/域扩展组：5002/50015/1002-1008/10019/10032/10116/11000/6031/6035-6037/9100/10021/10034 及各域整包转发组（含 M25 RTA 会话 300001~300018）。

func (s *TCPServer) handleChatMessage(conn net.Conn, pkt *TCPPacket, state *tcpConnState) {
	req := s.chatHandler.DecodeChatMessage(pkt.BodyBytes)
	if req.Type == 4 || req.Type == 5 {
		s.handleDirectedChatMessage(conn, pkt, state, req)
		return
	}
	// 回包成功分支客户端为空（DataManager.lua:2130-2139，只判
	// errorCode==9），先 ACK 再广播，正文经 5006 推送渲染。
	writeTCPPacket(conn, state, pkt.MsgID, s.chatHandler.EncodeChatMessageS2C(int32(pb.Err_Success)))
	if req.Type != 3 || req.Message == "" {
		log.Printf("[TCP] ChatMessage (5002) ACK-only: uid=%d type=%d len=%d", state.uid, req.Type, len(req.Message))
		return
	}
	ch := req.Channel
	if ch == 0 {
		ch = 1
	}
	ts := time.Now().Unix()
	s.store.AppendChatHistory(&model.ChatLogEntry{
		UID:          state.uid,
		Message:      req.Message,
		MessageType:  req.MessageType,
		WorldChannel: ch,
		Time:         ts,
	})
	if push, ok := s.buildPlayerChatPush(state.uid, req.Message, req.MessageType, ts); ok {
		s.broadcastChatPush(ch, push)
	}
	log.Printf("[TCP] ChatMessage (5002) world: uid=%d ch=%d len=%d", state.uid, ch, len(req.Message))
}

// handleDirectedChatMessage 分发私聊(4)/公会(5)的在线 5006。
// 这两类正文不属于世界历史，也没有已证实的离线 outbox 协议；失败必须先于
// 任何推送返回，不能把 HTTP trailing push 或 LocalServer 的规则搬到这里。
func (s *TCPServer) handleDirectedChatMessage(conn net.Conn, pkt *TCPPacket, state *tcpConnState, req handler.ChatMessageReq) {
	code := int32(pb.Err_Success)
	targets := make(map[int32]bool)
	if state.uid <= 0 {
		code = int32(pb.Err_ParamError)
	} else if _, ok := s.store.GetPlayer(state.uid); !ok {
		code = int32(pb.ErrorEnum_ErrorEnum_NoPlayer)
	}
	if code == int32(pb.Err_Success) {
		switch req.Type {
		case 4:
			// OpenPrivateChat 用空正文建立会话（UIChatCtrl.lua:942-964），
			// AddPrivateChatData 也只把非空 message 加入正文列表。
			if req.Message == "" {
				break
			}
			if req.UID <= 0 || req.UID == state.uid {
				code = int32(pb.Err_ParamError)
				break
			}
			if _, ok := s.store.GetPlayer(req.UID); !ok {
				code = int32(pb.ErrorEnum_ErrorEnum_NoPlayer)
				break
			}
			for _, blocked := range s.store.GetBlacklist(req.UID) {
				if blocked != nil && blocked.UID == state.uid {
					code = int32(pb.ErrorEnum_ErrorEnum_OnBlackList)
					break
				}
			}
			if code == int32(pb.Err_Success) {
				// 发送者也必须收到回填：客户端按 mCurPrivateInfo 归桶。
				targets[state.uid] = true
				targets[req.UID] = true
			}
		case 5:
			if req.Message == "" {
				code = int32(pb.Err_ParamError)
				break
			}
			s.store.GuildRead(func(w *storage.GuildWorld) {
				g := w.GuildOf(state.uid)
				if g == nil || g.Members[state.uid] == nil {
					code = int32(pb.ErrorEnum_ErrorEnum_NotInGuild)
					return
				}
				for uid, member := range g.Members {
					if uid > 0 && member != nil && member.GuildID == g.ID {
						targets[uid] = true
					}
				}
			})
		default:
			code = int32(pb.Err_ParamError)
		}
	}
	writeTCPPacket(conn, state, pkt.MsgID, s.chatHandler.EncodeChatMessageS2C(code))
	if code != int32(pb.Err_Success) {
		log.Printf("[TCP] ChatMessage (5002) directed rejected: uid=%d type=%d target=%d code=%d", state.uid, req.Type, req.UID, code)
		return
	}
	if len(targets) == 0 {
		return
	}
	push, ok := s.buildTypedPlayerChatPush(state.uid, req.Type, req.Message, req.MessageType, time.Now().Unix())
	if !ok {
		log.Printf("[TCP] ChatMessage (5002) sender profile missing: uid=%d type=%d", state.uid, req.Type)
		return
	}
	delivered := s.pushChatToOnlineUIDs(targets, push)
	log.Printf("[TCP] ChatMessage (5002) directed: uid=%d type=%d target=%d online=%d", state.uid, req.Type, req.UID, delivered)
}

// buildTypedPlayerChatPush 保留世界 buildPlayerChatPush 的 required 填值口径，
// 只把推送频道改为请求对应的 4/5；不能调用硬编码 type=3 的世界构造函数。
func (s *TCPServer) buildTypedPlayerChatPush(senderUID, chatType int32, message string, messageType int32, ts int64) ([]byte, bool) {
	info, ok := s.encodeSenderChatInfo(senderUID)
	if !ok {
		return nil, false
	}
	return s.chatHandler.EncodeChatMessagePush(message, chatType, info, ts, messageType), true
}

// pushChatToOnlineUIDs 在注册表锁内只复制目标，锁外写 socket，避免慢连接
// 阻塞登录/注销。公会成员资格已在上一步按请求时状态核验。
func (s *TCPServer) pushChatToOnlineUIDs(targets map[int32]bool, body []byte) int {
	if s == nil || len(body) == 0 || len(targets) == 0 {
		return 0
	}
	s.chatMu.Lock()
	conns := make([]chatBroadcastTarget, 0, len(targets))
	for uid := range targets {
		if targets[uid] {
			if reg := s.chatConns[uid]; reg != nil && reg.conn != nil {
				conns = append(conns, chatBroadcastTarget{conn: reg.conn, state: reg.state})
			}
		}
	}
	s.chatMu.Unlock()
	delivered := 0
	for _, t := range conns {
		if _, err := writeTCPPacket(t.conn, t.state, int32(pb.CmdEnum_CmdEnum_ChatMessagePush), body); err == nil {
			delivered++
		}
	}
	return delivered
}

func (s *TCPServer) handleSyncData(conn net.Conn, pkt *TCPPacket, state *tcpConnState) {
	// 客户端未注册该回包分派（全注册表 0 命中），未注册分派只 logError
	// 不崩（档案§2/铁律6）。服务端静默不回包，避免无谓 9998 toast。
	log.Printf("[TCP] SyncData (10032) silent: uid=%d (no reply by design)", state.uid)
}

func (s *TCPServer) handleRefresh(conn net.Conn, pkt *TCPPacket, state *tcpConnState) {
	reqType, respBytes := s.chatHandler.DecodeRefresh(pkt.BodyBytes)
	writeTCPPacket(conn, state, pkt.MsgID, s.chatHandler.EncodeRefreshS2C(reqType, respBytes))
	log.Printf("[TCP] Refresh (50015) echoed: uid=%d type=%d bytes=%d", state.uid, reqType, len(respBytes))
}

func (s *TCPServer) handleRTASession(conn net.Conn, pkt *TCPPacket, state *tcpConnState) {
	if state != nil && state.uid > 0 && conn != nil {
		s.registerRTAConn(state.uid, conn, state)
	}
	// 顺序与本文件合并 case 相反：先回包、再推 300005/300004。
	// 客户端 Logic/RTA/S1EnterMain.lua:27-30 收到 300005 立即转 S3EnterRoom，
	// 若推送先到，随后的 RTAMatch_S2C 会落在已切走的状态里被丢弃，匹配界面永不出现。
	rtaReply, rtaHandled := s.combat.RTA.HandleSession(state.uid, pb.CmdEnum(pkt.MsgID), pkt.BodyBytes)
	if !rtaHandled {
		log.Printf("[TCP] RTA unhandled cmd %d", pkt.MsgID)
		return
	}
	if len(rtaReply.Rsp) > 0 {
		writeTCPPacket(conn, state, pkt.MsgID, rtaReply.Rsp)
	}
	for _, ps := range rtaReply.Pushes {
		writeTCPPacket(conn, state, ps.CmdID, ps.Body)
	}
}

func (s *TCPServer) handleCombatDomainCmd(conn net.Conn, pkt *TCPPacket, state *tcpConnState) {
	isWorldBossProgressCmd := pb.CmdEnum(pkt.MsgID) == pb.CmdEnum_CmdEnum_WorldBossSettleAccounts ||
		pb.CmdEnum(pkt.MsgID) == pb.CmdEnum_CmdEnum_WorldBossSweep
	var beforeTasks []*model.PlayerTaskProgress
	if isWorldBossProgressCmd && s.store != nil && s.taskHandler != nil && state != nil && state.uid > 0 {
		beforeTasks, _ = s.store.TaskSnapshot(state.uid)
	}
	combatReply, combatHandled := s.combat.Handle(state.uid, pb.CmdEnum(pkt.MsgID), pkt.BodyBytes)
	if !combatHandled {
		log.Printf("[TCP] combat unhandled cmd %d", pkt.MsgID)
		return
	}
	for _, ps := range combatReply.Pushes {
		writeTCPPacket(conn, state, ps.CmdID, ps.Body)
	}
	if combatReply.Sync != nil {
		s.pushHandlerSync(conn, state, state.uid, combatReply.Sync)
	}
	writeTCPPacket(conn, state, pkt.MsgID, combatReply.Rsp)
	if isWorldBossProgressCmd && s.store != nil && s.taskHandler != nil && state != nil && state.uid > 0 {
		afterTasks, _ := s.store.TaskSnapshot(state.uid)
		newly := s.store.ConsumeNewlyFinishedTaskIDs(state.uid)
		if len(newly) > 0 || taskProgressListChanged(beforeTasks, afterTasks) {
			tlBytes, extra := s.taskHandler.BuildTaskListPushWithNewly(state.uid)
			newly = mergeUniqueTaskIDs(newly, extra)
			if len(tlBytes) > 0 {
				writeTCPPacket(conn, state, int32(pb.CmdEnum_CmdEnum_TaskListPush), tlBytes)
			}
			if push8006 := pb.MarshalFinishTaskPush(newly); len(push8006) > 0 {
				writeTCPPacket(conn, state, int32(pb.CmdEnum_CmdEnum_FinishTaskPush), push8006)
			}
			log.Printf("[TCP] Pushed 8003/8006 TaskPush uid=%d msgId=%d newly=%v", state.uid, pkt.MsgID, newly)
		}
	}
}

func taskProgressListChanged(before, after []*model.PlayerTaskProgress) bool {
	if len(before) != len(after) {
		return true
	}
	for i := range before {
		b, a := before[i], after[i]
		if b == nil || a == nil {
			if b != a {
				return true
			}
			continue
		}
		if b.TaskID != a.TaskID || b.Cur != a.Cur || b.Max != a.Max || b.State != a.State || b.Day != a.Day {
			return true
		}
	}
	return false
}

func (s *TCPServer) handleGuildCmd(conn net.Conn, pkt *TCPPacket, state *tcpConnState) {
	var needDelta bool
	switch pb.CmdEnum(pkt.MsgID) {
	case pb.Cmd_GuildCreate, pb.Cmd_GuildChange, pb.Cmd_GuildPassInviteMe, pb.Cmd_GetGuildInfo,
		pb.Cmd_GuildSign, pb.Cmd_GuildBuild, pb.Cmd_GuildSupport, pb.Cmd_GuildGetTaskReward,
		pb.Cmd_BuyChallengeCount, pb.Cmd_GuildBossTaskReward, pb.Cmd_GuildBossTaskAllRewards,
		pb.Cmd_GuildBossSettleAccounts:
		needDelta = true
	}
	beforeGuild := s.mGuild.SnapshotGuildPlayer(state.uid)
	var beforeItems map[int32]pb.PlayerChangeItem
	if needDelta {
		beforeItems = s.playerItems(state.uid)
	}
	guildRsp, guildPushes, peerUIDs, guildHandled, guildErr := s.mGuild.HandleGuildWithPeers(state.uid, pb.CmdEnum(pkt.MsgID), pkt.BodyBytes)
	if guildErr != nil {
		log.Printf("[TCP] HandleGuild error: %v", guildErr)
		return
	}
	if !guildHandled {
		log.Printf("[TCP] guild unhandled cmd %d", pkt.MsgID)
		return
	}
	for _, gp := range guildPushes {
		writeTCPPacket(conn, state, int32(gp.Cmd), gp.Body)
	}
	writeTCPPacket(conn, state, pkt.MsgID, guildRsp)
	var itemSync *handler.HandlerSync
	if needDelta {
		itemSync = s.itemSyncSince(state.uid, beforeItems)
	}
	var guildDelta []byte
	if afterGuild := s.mGuild.SnapshotGuildPlayer(state.uid); !beforeGuild.Equal(afterGuild) {
		guildDelta = s.mGuild.MarshalGuildPlayerChangeInfoFromSnapshot(afterGuild)
	}
	s.pushHandlerSyncAndGuild(conn, state, state.uid, itemSync, guildDelta)
	if len(peerUIDs) > 0 {
		pushGuildPlayerChangeToStorePeers(s.store, s.mGuild, peerUIDs)
		if pb.CmdEnum(pkt.MsgID) == pb.Cmd_GuildPassJoinApply {
			pushGuildGvgToStorePeers(s.store, s.mGuild, peerUIDs)
		}
	}
}

func (s *TCPServer) handleSetOption(conn net.Conn, pkt *TCPPacket, state *tcpConnState) {
	optReq, err := pb.UnmarshalSetOptionReq(pkt.BodyBytes)
	if err != nil {
		log.Printf("[TCP] Failed to unmarshal SetOptionReq: %v", err)
		return
	}
	optRsp, err := s.playerHandler.HandleSetOptionForClient(state.uid, optReq, handler.SetOptionClientContext{
		Transport:     storage.MOHStopTransportTCP,
		PlaySessionID: state.playSessionID,
		SectionID:     state.sectionID,
	})
	if err != nil {
		log.Printf("[TCP] HandleSetOption error: %v", err)
		return
	}
	rspBytes, err := pb.MarshalSetOptionRsp(optRsp)
	if err != nil {
		log.Printf("[TCP] Failed to marshal SetOptionRsp: %v", err)
		return
	}
	writeTCPPacket(conn, state, pkt.MsgID, rspBytes)
}

func (s *TCPServer) handleSetSupportAuto(conn net.Conn, pkt *TCPPacket, state *tcpConnState) {
	saReq, err := pb.UnmarshalSetSupportAutoReq(pkt.BodyBytes)
	if err != nil {
		log.Printf("[TCP] Failed to unmarshal SetSupportAutoReq: %v", err)
		return
	}
	saRsp, err := s.playerHandler.HandleSetSupportAuto(state.uid, saReq)
	if err != nil {
		log.Printf("[TCP] HandleSetSupportAuto error: %v", err)
		return
	}
	rspBytes, err := pb.MarshalSetSupportAutoRsp(saRsp)
	if err != nil {
		log.Printf("[TCP] Failed to marshal SetSupportAutoRsp: %v", err)
		return
	}
	writeTCPPacket(conn, state, pkt.MsgID, rspBytes)
}

func (s *TCPServer) handleFormationDefault(conn net.Conn, pkt *TCPPacket, state *tcpConnState) {
	formReq, err := pb.UnmarshalFormationDefaultReq(pkt.BodyBytes)
	if err != nil {
		log.Printf("[TCP] Failed to unmarshal FormationDefaultReq: %v", err)
		return
	}
	formRsp, err := s.playerHandler.HandleFormationDefault(state.uid, formReq)
	if err != nil {
		log.Printf("[TCP] HandleFormationDefault error: %v", err)
		return
	}
	rspBytes, err := pb.MarshalFormationDefaultRsp(formRsp)
	if err != nil {
		log.Printf("[TCP] Failed to marshal FormationDefaultRsp: %v", err)
		return
	}
	writeTCPPacket(conn, state, pkt.MsgID, rspBytes)
}

func (s *TCPServer) handleFormationName(conn net.Conn, pkt *TCPPacket, state *tcpConnState) {
	fnReq, err := pb.UnmarshalFormationNameReq(pkt.BodyBytes)
	if err != nil {
		log.Printf("[TCP] Failed to unmarshal FormationNameReq: %v", err)
		return
	}
	fnRspBytes, err := s.playerHandler.HandleFormationName(state.uid, fnReq)
	if err != nil {
		log.Printf("[TCP] HandleFormationName error: %v", err)
		return
	}
	writeTCPPacket(conn, state, pkt.MsgID, fnRspBytes)
}

func (s *TCPServer) handleFormationReplace(conn net.Conn, pkt *TCPPacket, state *tcpConnState) {
	frReq, err := pb.UnmarshalFormationReplaceReq(pkt.BodyBytes)
	if err != nil {
		log.Printf("[TCP] Failed to unmarshal FormationReplaceReq: %v", err)
		return
	}
	frRspBytes, err := s.playerHandler.HandleFormationReplace(state.uid, frReq)
	if err != nil {
		log.Printf("[TCP] HandleFormationReplace error: %v", err)
		return
	}
	writeTCPPacket(conn, state, pkt.MsgID, frRspBytes)
}

func (s *TCPServer) handleGetAgAutoSkill(conn net.Conn, pkt *TCPPacket, state *tcpConnState) {
	gaReq, err := pb.UnmarshalGetAgAutoSkillReq(pkt.BodyBytes)
	if err != nil {
		log.Printf("[TCP] Failed to unmarshal GetAgAutoSkillReq: %v", err)
		return
	}
	gaRspBytes, err := s.playerHandler.HandleGetAgAutoSkill(state.uid, gaReq)
	if err != nil {
		log.Printf("[TCP] HandleGetAgAutoSkill error: %v", err)
		return
	}
	writeTCPPacket(conn, state, pkt.MsgID, gaRspBytes)
}

func (s *TCPServer) handleSetAgAutoSkillIndexName(conn net.Conn, pkt *TCPPacket, state *tcpConnState) {
	snReq, err := pb.UnmarshalSetAgAutoSkillIndexNameReq(pkt.BodyBytes)
	if err != nil {
		log.Printf("[TCP] Failed to unmarshal SetAgAutoSkillIndexNameReq: %v", err)
		return
	}
	snRspBytes, err := s.playerHandler.HandleSetAgAutoSkillIndexName(state.uid, snReq)
	if err != nil {
		log.Printf("[TCP] HandleSetAgAutoSkillIndexName error: %v", err)
		return
	}
	writeTCPPacket(conn, state, pkt.MsgID, snRspBytes)
}

func (s *TCPServer) handleSetAgAutoSkill(conn net.Conn, pkt *TCPPacket, state *tcpConnState) {
	asReq, err := combat.ParseSetAgAutoSkillC2S(pkt.BodyBytes)
	if err != nil {
		log.Printf("[TCP] Failed to unmarshal SetAgAutoSkillC2S: %v", err)
		return
	}
	asRspBytes, err := s.playerHandler.HandleSetAgAutoSkill(state.uid, asReq)
	if err != nil {
		log.Printf("[TCP] HandleSetAgAutoSkill error: %v", err)
		return
	}
	writeTCPPacket(conn, state, pkt.MsgID, asRspBytes)
}

func (s *TCPServer) handleStartRecharge(conn net.Conn, pkt *TCPPacket, state *tcpConnState) {
	rechargeRsp, err := s.rechargeHandler.Handle(state.uid, pb.CmdEnum(pkt.MsgID), pkt.BodyBytes)
	if err != nil {
		log.Printf("[TCP] HandleStartRecharge error: %v", err)
		return
	}
	writeTCPPacket(conn, state, pkt.MsgID, rechargeRsp)
}

func (s *TCPServer) handleGoogleExchange(conn net.Conn, pkt *TCPPacket, state *tcpConnState) {
	googleRsp, err := s.rechargeHandler.Handle(state.uid, pb.CmdEnum(pkt.MsgID), pkt.BodyBytes)
	if err != nil {
		log.Printf("[TCP] HandleGoogleExchange error: %v", err)
		return
	}
	writeTCPPacket(conn, state, pkt.MsgID, googleRsp)

	// 10116 EndRecharge：客户端「确认发货」。发送点是 **chat socket**
	// （Logic/RequestCenter.lua:1473-1477 -> SocketReqCenter.WriteChatBuffer），
	// 不是 HTTP，也不是 battle socket；本 switch 按 MsgID 统一分发，chat 连接
	// 完成 SocketLogin 后 state.uid 已就绪，直接走同一个 handler。
	// PayManager.OnPerSecondEvent 每秒重发一次，幂等由 storage 的原子结算保证。
}

func (s *TCPServer) handleEndRecharge(conn net.Conn, pkt *TCPPacket, state *tcpConnState) {
	endRsp, pushes, err := s.rechargeHandler.HandleEndRechargeWithPushes(state.uid, pkt.BodyBytes)
	if err != nil {
		log.Printf("[TCP] HandleEndRecharge error: %v", err)
		return
	}
	for _, ps := range pushes {
		writeTCPPacket(conn, state, ps.CmdID, ps.Body)
	}
	writeTCPPacket(conn, state, pkt.MsgID, endRsp)
}

func (s *TCPServer) handleApplyRecommendTeam(conn net.Conn, pkt *TCPPacket, state *tcpConnState) {
	artRsp, err := s.spireHandler.Handle(state.uid, pb.CmdEnum(pkt.MsgID), pkt.BodyBytes)
	if err != nil {
		log.Printf("[TCP] HandleApplyRecommendTeam error: %v", err)
		return
	}
	writeTCPPacket(conn, state, pkt.MsgID, artRsp)
}

func (s *TCPServer) handleSpireRanking(conn net.Conn, pkt *TCPPacket, state *tcpConnState) {
	srRsp, err := s.spireHandler.Handle(state.uid, pb.CmdEnum(pkt.MsgID), pkt.BodyBytes)
	if err != nil {
		log.Printf("[TCP] HandleSpireRanking error: %v", err)
		return
	}
	writeTCPPacket(conn, state, pkt.MsgID, srRsp)
}

func (s *TCPServer) handleSpireFastRanking(conn net.Conn, pkt *TCPPacket, state *tcpConnState) {
	sfrRsp, err := s.spireHandler.Handle(state.uid, pb.CmdEnum(pkt.MsgID), pkt.BodyBytes)
	if err != nil {
		log.Printf("[TCP] HandleSpireFastRanking error: %v", err)
		return
	}
	writeTCPPacket(conn, state, pkt.MsgID, sfrRsp)
}

func (s *TCPServer) handleM03Cmd(conn net.Conn, pkt *TCPPacket, state *tcpConnState) {
	m03Reply, m03Handled := s.m03.Handle(state.uid, pb.CmdEnum(pkt.MsgID), pkt.BodyBytes)
	if !m03Handled {
		log.Printf("[TCP] M03 unhandled cmd %d", pkt.MsgID)
		return
	}
	for _, ps := range m03Reply.Pushes {
		writeTCPPacket(conn, state, ps.CmdID, ps.Body)
	}
	if m03Reply.Sync != nil {
		s.pushHandlerSync(conn, state, state.uid, m03Reply.Sync)
	}
	writeTCPPacket(conn, state, pkt.MsgID, m03Reply.Rsp)
}

func (s *TCPServer) handleM04Cmd(conn net.Conn, pkt *TCPPacket, state *tcpConnState) {
	m04Reply, m04Handled := s.m04.Handle(state.uid, pb.CmdEnum(pkt.MsgID), pkt.BodyBytes)
	if !m04Handled {
		log.Printf("[TCP] M04 unhandled cmd %d", pkt.MsgID)
		return
	}
	for _, ps := range m04Reply.Pushes {
		writeTCPPacket(conn, state, ps.CmdID, ps.Body)
	}
	if m04Reply.Sync != nil {
		s.pushHandlerSync(conn, state, state.uid, m04Reply.Sync)
	}
	writeTCPPacket(conn, state, pkt.MsgID, m04Reply.Rsp)
}

func (s *TCPServer) handleM08Cmd(conn net.Conn, pkt *TCPPacket, state *tcpConnState) {
	m08Reply, m08Handled := s.m08.Handle(state.uid, pb.CmdEnum(pkt.MsgID), pkt.BodyBytes)
	if !m08Handled {
		log.Printf("[TCP] M08 unhandled cmd %d", pkt.MsgID)
		return
	}
	for _, ps := range m08Reply.Pushes {
		writeTCPPacket(conn, state, ps.CmdID, ps.Body)
	}
	if m08Reply.Sync != nil {
		s.pushHandlerSync(conn, state, state.uid, m08Reply.Sync)
	}
	writeTCPPacket(conn, state, pkt.MsgID, m08Reply.Rsp)
}

func (s *TCPServer) handleMails(conn net.Conn, pkt *TCPPacket, state *tcpConnState) {
	mailsRsp, err := s.mailHandler.HandleMails(state.uid)
	if err != nil {
		log.Printf("[TCP] HandleMails error: %v", err)
		return
	}
	rspBytes, err := pb.MarshalMailsRsp(mailsRsp)
	if err != nil {
		log.Printf("[TCP] Failed to marshal MailsRsp: %v", err)
		return
	}
	writeTCPPacket(conn, state, pkt.MsgID, rspBytes)
}

func (s *TCPServer) handleRecordGuideStep(conn net.Conn, pkt *TCPPacket, state *tcpConnState) {
	guideIDs := parseRecordGuideStep(pkt.BodyBytes)
	if state.uid > 0 && len(guideIDs) > 0 {
		s.store.AddPlayerGuides(state.uid, guideIDs)
	}
	writeTCPPacket(conn, state, pkt.MsgID, []byte{0x08, 0x09})
	log.Printf("[TCP] RecordGuideStep (10034) 直发: uid=%d guides=%v", state.uid, guideIDs)
}

func (s *TCPServer) handleChangeGuide(conn net.Conn, pkt *TCPPacket, state *tcpConnState) {
	guideIDs := parseChangeGuide(pkt.BodyBytes)
	if state.uid > 0 && len(guideIDs) > 0 {
		s.store.AddPlayerGuides(state.uid, guideIDs)
	}
	respBytes := []byte{0x08, 0x09} // ChangeGuide_S2C: errorCode=9
	writeTCPPacket(conn, state, pkt.MsgID, respBytes)
	log.Printf("[TCP] ChangeGuide (10021) handled: uid=%d guides=%v", state.uid, guideIDs)
}

func (s *TCPServer) handleSyncLogPacket(conn net.Conn, pkt *TCPPacket, state *tcpConnState) {
	packets := parseSyncPacket(pkt.BodyBytes)
	for _, pp := range packets {
		if pp.command == 10034 && state.uid > 0 {
			guideIDs := parseRecordGuideStep(pp.body)
			if len(guideIDs) > 0 {
				s.store.AddPlayerGuides(state.uid, guideIDs)
			}
		} else if pp.command == 10035 {
			// t84：10035 走 SaveBuffer 重发时以内层 command=10035 到达——
			// ACK 不入库（与直发 10035 同口径）。
			log.Printf("[TCP] SyncLogPacket inner PlotSkip ACK-only (uid=%d)", state.uid)
		}
	}
	respBytes := buildSyncPacketS2C(packets)
	writeTCPPacket(conn, state, pkt.MsgID, respBytes)
	log.Printf("[TCP] SyncLogPacket (9100) ACKed: %d inner packet(s)", len(packets))
}
