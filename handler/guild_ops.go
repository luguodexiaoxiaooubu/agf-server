package handler

// 公会 M17 业务处理器（17001-17042，17039 见 guild_gvg.go）。
//
// 统一入口 HandleGuild 由 t10 在 tcp_server.go 里一行接入；本文件不改路由。
// 每个 handle* 都返回完整 S2C 字节：1 号字段 errorCode 恒写（客户端 required），
// 需要回显 GUILDINFO 的响应一律走 collectGuildWires + fillChats 两步
// （锁内纯标量、锁外补 CHATINFO），原因见 guild.go 的 guildWirePair 注释。

import (
	"server/pb"
)

// guildSupportMaxNum MIN-COMPAT：每名成员每日可被支援次数（官方配表未载入）。
const guildSupportMaxNum int32 = 5

// HandleGuild 是公会域（公会/Boss/GVG/推广族）统一入口。
//
// handled=false 表示该 cmd 不属于本域，调用方继续走自己的 switch。
// pushes 是本次操作需要下发给「本连接」的推送列表（跨成员实时 10011 推送请调 HandleGuildWithPeers）。
func (h *GuildHandler) HandleGuild(uid int32, cmd pb.CmdEnum, body []byte) (rsp []byte, pushes []GuildPush, handled bool, err error) {
	rsp, pushes, _, handled, err = h.HandleGuildWithPeers(uid, cmd, body)
	return rsp, pushes, handled, err
}

// HandleGuildWithPeers 在 HandleGuild 语义基础上额外返回本次操作改变其 GuildPlayer 状态的
// 其它玩家 UID（如 17003 解散、17005 踢人、17006 改权、17014 批入），供网关推 10011。
func (h *GuildHandler) HandleGuildWithPeers(uid int32, cmd pb.CmdEnum, body []byte) (rsp []byte, pushes []GuildPush, peerUIDs []int32, handled bool, err error) {
	switch cmd {
	// ---- M17 公会 ----
	case pb.Cmd_GuildCreate:
		rsp := h.handleCreate(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), nil, true, nil
	case pb.Cmd_GuildQuit:
		rsp := h.handleQuit(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), nil, true, nil
	case pb.Cmd_GuildDisband:
		rsp, peers := h.handleDisbandWithPeers(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), peers, true, nil
	case pb.Cmd_GuildBulletinChange:
		rsp := h.handleBulletin(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), nil, true, nil
	case pb.Cmd_GuildTick:
		rsp := h.handleTick(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), successTargetPeer(uid, rsp), true, nil
	case pb.Cmd_GuildPermissionChange:
		rsp := h.handlePermissionChange(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), successTargetPeer(uid, rsp), true, nil
	case pb.Cmd_GuildRandomList:
		rsp := h.handleRandomList(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), nil, true, nil
	case pb.Cmd_GuildSearch:
		rsp := h.handleSearchGuild(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), nil, true, nil
	case pb.Cmd_GuildJoinApply:
		rsp := h.handleJoinApply(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), nil, true, nil
	case pb.Cmd_GuildChange:
		rsp := h.handleChangeGuild(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), nil, true, nil
	case pb.Cmd_GuildGetJoinApplyList:
		rsp := h.handleApplyList(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), nil, true, nil
	case pb.Cmd_GuildPassJoinApply:
		rsp := h.handlePassApply(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), successTargetPeer(uid, rsp), true, nil
	case pb.Cmd_GuildRefuseJoinApply:
		rsp := h.handleRefuseApply(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), nil, true, nil
	case pb.Cmd_GuildInviteMeList:
		rsp := h.handleInviteMeList(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), nil, true, nil
	case pb.Cmd_GuildPassInviteMe:
		rsp := h.handlePassInviteMe(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), nil, true, nil
	case pb.Cmd_GuildRefuseInviteMe:
		rsp := h.handleRefuseInviteMe(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), nil, true, nil
	case pb.Cmd_GuildInvitePlayer:
		rsp := h.handleInvitePlayer(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), nil, true, nil
	case pb.Cmd_GuildSearchPlayerByNotJoin:
		rsp := h.handleSearchUserList(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), nil, true, nil
	case pb.Cmd_GuildSign:
		rsp := h.handleSign(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), nil, true, nil
	case pb.Cmd_GuildBuild:
		rsp := h.handleBuild(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), nil, true, nil
	case pb.Cmd_GuildBuildList:
		rsp := h.handleBuildList(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), nil, true, nil
	case pb.Cmd_GuildSupportList:
		rsp := h.handleSupportList(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), nil, true, nil
	case pb.Cmd_GuildSupport:
		rsp := h.handleSupport(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), nil, true, nil
	case pb.Cmd_GuildInitSupport:
		rsp := h.handleInitSupport(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), nil, true, nil
	case pb.Cmd_GuildTaskList:
		rsp := h.handleTaskList(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), nil, true, nil
	case pb.Cmd_GuildGetTaskReward:
		rsp := h.handleTaskReward(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), nil, true, nil
	case pb.Cmd_GetGuildInfo:
		rsp, signMutated := h.handleGetGuildInfo(uid, body)
		pushes := h.postPushes(uid, cmd, rsp)
		if signMutated {
			pushes = append(h.BuildLoginPushes(uid), pushes...)
		}
		return rsp, pushes, nil, true, nil
	case pb.Cmd_GuildMyApplyList:
		rsp := h.handleMyApplyList(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), nil, true, nil
	case pb.Cmd_GuildRevokeMyApply:
		rsp := h.handleRevokeMyApply(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), nil, true, nil
	case pb.Cmd_GuildInfoGetById:
		rsp := h.handleInfoById(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), nil, true, nil
	case pb.Cmd_GuildGetUnLockIcon:
		rsp := h.handleUnlockIcon(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), nil, true, nil
	case pb.Cmd_GuildGetUnLockIconFrame:
		rsp := h.handleUnlockIconFrame(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), nil, true, nil

	// ---- M18 公会 Boss ----
	case pb.Cmd_GuildBossMain:
		rsp := h.handleBossMain(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), nil, true, nil
	case pb.Cmd_BuyChallengeCount:
		rsp := h.handleBossBuyCount(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), nil, true, nil
	case pb.Cmd_AbandonBoss:
		rsp := h.handleBossAbandon(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), nil, true, nil
	case pb.Cmd_GuildBossTaskList:
		rsp := h.handleBossTaskList(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), nil, true, nil
	case pb.Cmd_GuildBossTaskReward:
		rsp := h.handleBossTaskReward(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), nil, true, nil
	case pb.Cmd_GuildBossTaskAllRewards:
		rsp := h.handleBossTaskAllRewards(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), nil, true, nil
	case pb.Cmd_NextGuildBossLog:
		rsp := h.handleBossNextLog(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), nil, true, nil
	case pb.Cmd_GuildBossSettleAccounts:
		rsp := h.handleBossSettle(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), nil, true, nil

	// ---- M22 公会战 ----
	case pb.Cmd_GuildGvgInfoGet:
		rsp := h.handleGvgInfoGet(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), nil, true, nil
	case pb.Cmd_GuildGvgGetInfo:
		rsp := h.handleGvgGetInfo(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), nil, true, nil
	case pb.Cmd_GuildGvgChangeFaction:
		rsp := h.handleGvgChangeFaction(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), nil, true, nil
	case pb.Cmd_GuildGvgChangePolicy:
		rsp := h.handleGvgChangePolicy(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), nil, true, nil
	case pb.Cmd_GuildGvgBattleshipConfig:
		rsp := h.handleGvgBattleshipSet(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), nil, true, nil
	case pb.Cmd_GuildGvgGetBattleshipConfig:
		rsp := h.handleGvgBattleshipGet(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), nil, true, nil
	case pb.Cmd_GuildGvgGetSeasonHonor:
		rsp := h.handleGvgSeasonHonor(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), nil, true, nil
	case pb.Cmd_GuildGvgGetDefensiveSquad:
		rsp := h.handleGvgGetSquad(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), nil, true, nil
	case pb.Cmd_GuildGvgGetAttackSquad:
		rsp := h.handleGvgGetSquad(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), nil, true, nil
	case pb.Cmd_GuildGvgDefensiveSquad:
		rsp := h.handleGvgSetSquad(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), nil, true, nil
	case pb.Cmd_GuildGvgMemberBattleStatus:
		rsp := h.handleGvgMemberStatus(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), nil, true, nil
	case pb.Cmd_GuildGvgMemberLastStatus:
		rsp := h.handleGvgMemberStatus(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), nil, true, nil
	case pb.Cmd_GuildGvgMemberSeasonStatus:
		rsp := h.handleGvgMemberSeasonStatus(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), nil, true, nil
	case pb.Cmd_GuildGvgRoundsBattleStatus:
		rsp := h.handleGvgRoundsStatus(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), nil, true, nil
	case pb.Cmd_GuildGvgSeasonRank:
		rsp := h.handleGvgSeasonRank(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), nil, true, nil
	case pb.Cmd_GuildGvgGetConfigPlayerInfo:
		rsp := h.handleGvgConfigPlayerInfo(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), nil, true, nil
	case pb.Cmd_GuildGvgPosConfigList:
		rsp := h.handleGvgPosConfigList(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), nil, true, nil
	case pb.Cmd_GuildGvgGetBattleLog:
		rsp := h.handleGvgBattleLog(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), nil, true, nil
	case pb.Cmd_GuildGvgChoiceSection:
		rsp := h.handleGvgChoiceSection(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), nil, true, nil
	case pb.Cmd_GuildGvgSettleAccounts:
		rsp := h.handleGvgSettle(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), nil, true, nil

	// ---- 推广族（同族 M17 19003-19006）+ 客户端配置 18001 ----
	case pb.Cmd_ClientConfig:
		rsp := h.handleClientConfig(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), nil, true, nil
	case pb.Cmd_PickCard:
		rsp := h.handlePickCard(uid, body)
		return rsp, h.postPushes(uid, cmd, rsp), nil, true, nil
	}
	return nil, nil, nil, false, nil
}

func successTargetPeer(callerUID int32, rsp []byte) []int32 {
	if len(rsp) == 0 {
		return nil
	}
	f, err := pb.ParseFields(rsp)
	if err != nil || f.Int32(1) != errOK {
		return nil
	}
	target := f.Int32(2)
	if target <= 0 || target == callerUID {
		return nil
	}
	return []int32{target}
}
