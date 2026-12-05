package handler

import (
	"slices"

	"google.golang.org/protobuf/proto"

	"server/model"
	"server/pb"
	"server/storage"
)

const defaultNoGuildMaxSupportNum int32 = 3

// GuildPlayerSnapshot captures the authoritative GuildPlayer state of one player
// for before/after delta detection across HTTP and TCP handlers.
type GuildPlayerSnapshot struct {
	UID              int32
	GuildID          int32
	PermissionLevel  int32
	CdTime           int64
	Exp              int64
	StatusGuild      int32
	CbVal            int64
	TotalCbVal       int64
	CbRefreshTime    int64
	BuildIDs         []int32
	BuildRefreshTime int32
	NowSupportNum    int32
	MaxSupportNum    int32
	TodaySupportInit int32
	GuildName        string
}

// Equal reports whether two GuildPlayerSnapshot values represent identical wire state.
func (a GuildPlayerSnapshot) Equal(b GuildPlayerSnapshot) bool {
	return a.UID == b.UID &&
		a.GuildID == b.GuildID &&
		a.PermissionLevel == b.PermissionLevel &&
		a.CdTime == b.CdTime &&
		a.Exp == b.Exp &&
		a.StatusGuild == b.StatusGuild &&
		a.CbVal == b.CbVal &&
		a.TotalCbVal == b.TotalCbVal &&
		a.CbRefreshTime == b.CbRefreshTime &&
		slices.Equal(a.BuildIDs, b.BuildIDs) &&
		a.BuildRefreshTime == b.BuildRefreshTime &&
		a.NowSupportNum == b.NowSupportNum &&
		a.MaxSupportNum == b.MaxSupportNum &&
		a.TodaySupportInit == b.TodaySupportInit &&
		a.GuildName == b.GuildName
}

// SnapshotGuildPlayer reads the current authoritative GuildPlayer snapshot for uid.
func (h *GuildHandler) SnapshotGuildPlayer(uid int32) GuildPlayerSnapshot {
	snap := GuildPlayerSnapshot{
		UID:           uid,
		MaxSupportNum: defaultNoGuildMaxSupportNum,
	}
	if h == nil || h.store == nil || uid <= 0 {
		return snap
	}
	h.store.GuildRead(func(w *storage.GuildWorld) {
		g := w.GuildOf(uid)
		if g == nil {
			snap.CdTime = w.JoinCdUntil(uid)
			return
		}
		m := g.Members[uid]
		if m == nil {
			snap.CdTime = w.JoinCdUntil(uid)
			return
		}
		snap.GuildID = g.ID
		snap.GuildName = g.Name
		snap.PermissionLevel = m.PermissionLevel
		snap.CdTime = m.CdTime
		snap.Exp = m.Exp
		snap.StatusGuild = m.StatusGuild
		snap.CbVal = m.CbVal
		snap.TotalCbVal = m.TotalCbVal
		snap.CbRefreshTime = m.CbRefreshTime
		snap.BuildIDs = append([]int32(nil), m.BuildIDs...)
		snap.BuildRefreshTime = m.BuildRefreshTime
		snap.NowSupportNum = m.NowSupportNum
		snap.MaxSupportNum = m.MaxSupportNum
		snap.TodaySupportInit = m.TodaySupportInit
	})
	return snap
}

// GuildNameOf returns the current guild name of uid, or "" if outside any guild.
func (h *GuildHandler) GuildNameOf(uid int32) string {
	if h == nil || h.store == nil || uid <= 0 {
		return ""
	}
	var name string
	h.store.GuildRead(func(w *storage.GuildWorld) {
		if g := w.GuildOf(uid); g != nil {
			name = g.Name
		}
	})
	return name
}

// WireFromGuildPlayerSnapshot builds a complete GuildPlayerWire (with ChatInfo).
func (h *GuildHandler) WireFromGuildPlayerSnapshot(snap GuildPlayerSnapshot) *pb.GuildPlayerWire {
	pw := &pb.GuildPlayerWire{
		UID:              snap.UID,
		GuildID:          snap.GuildID,
		PermissionLevel:  snap.PermissionLevel,
		CdTime:           snap.CdTime,
		Exp:              snap.Exp,
		StatusGuild:      snap.StatusGuild,
		CbVal:            snap.CbVal,
		TotalCbVal:       snap.TotalCbVal,
		CbRefreshTime:    snap.CbRefreshTime,
		BuildIDs:         append([]int32(nil), snap.BuildIDs...),
		BuildRefreshTime: snap.BuildRefreshTime,
		NowSupportNum:    snap.NowSupportNum,
		MaxSupportNum:    snap.MaxSupportNum,
		TodaySupportInit: snap.TodaySupportInit,
	}
	h.fillPlayerChats(snap.GuildName, []*pb.GuildPlayerWire{pw})
	return pw
}

// MarshalGuildPlayerChangeInfoFromSnapshot encodes the PlayerChangeInfo_S2C.GuildPlayer
// (tag 20) segment from an already captured snapshot.
func (h *GuildHandler) MarshalGuildPlayerChangeInfoFromSnapshot(snap GuildPlayerSnapshot) []byte {
	pw := h.WireFromGuildPlayerSnapshot(snap)
	return pb.NewWireBuf(128).Msg(20, pb.MarshalGuildPlayer(pw)).Bytes()
}

// MarshalGuildPlayerChangeInfo encodes a standalone 10011 PlayerChangeInfo payload
// carrying the latest authoritative GuildPlayer (including GuildId=0 when outside a guild).
func (h *GuildHandler) MarshalGuildPlayerChangeInfo(uid int32) []byte {
	return h.MarshalGuildPlayerChangeInfoFromSnapshot(h.SnapshotGuildPlayer(uid))
}

// BuildProtoGuildPlayer returns a full proto *pb.GuildPlayer backed by the same
// authoritative snapshot as 10011 PlayerChangeInfo.GuildPlayer (for 10002 login).
func (h *GuildHandler) BuildProtoGuildPlayer(uid int32) *pb.GuildPlayer {
	pw := h.WireFromGuildPlayerSnapshot(h.SnapshotGuildPlayer(uid))
	raw := pb.MarshalGuildPlayer(pw)
	out := &pb.GuildPlayer{}
	if err := proto.Unmarshal(raw, out); err != nil {
		return &pb.GuildPlayer{
			Uid:              proto.Int32(pw.UID),
			GuildId:          proto.Int32(pw.GuildID),
			PermissionLevel:  proto.Int32(pw.PermissionLevel),
			CdTime:           proto.Int64(pw.CdTime),
			Exp:              proto.Int64(pw.Exp),
			StatusGuild:      proto.Int32(pw.StatusGuild),
			CbVal:            proto.Int64(pw.CbVal),
			TotalCbVal:       proto.Int64(pw.TotalCbVal),
			CbRefreshTime:    proto.Int64(pw.CbRefreshTime),
			BuildIds:         []int32{},
			BuildRefreshTime: proto.Int32(pw.BuildRefreshTime),
			NowSupportNum:    proto.Int32(pw.NowSupportNum),
			MaxSupportNum:    proto.Int32(pw.MaxSupportNum),
			TodaySupportInit: proto.Int32(pw.TodaySupportInit),
		}
	}
	if out.BuildIds == nil {
		out.BuildIds = []int32{}
	}
	return out
}

// BuildLoginPushes 返回登录后公会域需要补的推送（客户端靠 17000/17035 恢复红点）。
//
// 说明：官方在进入大厅后推 GuildPush（17000）+ GuildRedPointPush（17035）。
// 17000 GuildPush 的字段定义在 protobuf 还原中整体缺失（t1 矩阵登记），这里用
// 「17027 GuildPlayerPush（guildPlayer，required 已齐）+ 17035 红点」替代，
// 保留既有推送契约以兼容测试，同时 10002 主回包由 BuildProtoGuildPlayer 直接提供权威值。
func buildGuildRedPointPushBytes(m *model.GuildMember, g *model.GuildRecord) []byte {
	if m == nil {
		return nil
	}
	// GuildDataManager.SetGuildRedPointData（GuildDataManager.lua:592-594）：
	// taskRedPoint: 1=有可领取任务奖励，-1=没有任务可领取（0=忽略不覆盖旧值）。
	taskRP := int32(-1)
	var supportRP, applyRP, bossRP int32
	if g != nil {
		for _, t := range g.Tasks {
			if t != nil && t.State == 1 {
				taskRP = 1
				break
			}
		}
		if m.MaxSupportNum == 0 || m.NowSupportNum < m.MaxSupportNum {
			if len(g.Supports) > 0 {
				supportRP = 1
			}
		}
		if m.PermissionLevel >= 1 && len(g.Applies) > 0 {
			applyRP = 1
		}
		if g.Boss != nil {
			for _, bt := range g.Boss.Tasks {
				if bt != nil && bt.State == 1 {
					bossRP = 1
					break
				}
			}
		}
	}
	body, _ := proto.Marshal(&pb.GuildRedPointPush{
		SignRedPoint:         proto.Int32(int32(redPointSign(m))),
		TaskRedPoint:         proto.Int32(taskRP),
		SupportRedPoint:      proto.Int32(supportRP),
		ApplyMyGuildRedPoint: proto.Int32(applyRP),
		InviteRedPoint:       proto.Int32(0),
		BossTaskRedPoint:     proto.Int32(bossRP),
	})
	return body
}

// BuildGuildTaskPush 构造 17028 GuildTaskListPush（Guild.proto:336-338），
// 复用 17034/17029 的 taskStateToWire + pb.MarshalGuildTaskInfo，仅携带本次变更的任务。
func (h *GuildHandler) BuildGuildTaskPush(tasks []*model.GuildTaskState) []byte {
	if len(tasks) == 0 {
		return nil
	}
	b := pb.NewWireBuf(64 * len(tasks))
	wrote := false
	for _, t := range tasks {
		tw := taskStateToWire(t)
		if tw == nil {
			continue
		}
		b.Msg(1, pb.MarshalGuildTaskInfo(tw))
		wrote = true
	}
	if !wrote {
		return nil
	}
	return b.Bytes()
}

// BuildGuildRedPointPush 构造当前公会成员的 17035 GuildRedPointPush（未入会返回 nil）。
func (h *GuildHandler) BuildGuildRedPointPush(uid int32) []byte {
	if h == nil || h.store == nil || uid <= 0 {
		return nil
	}
	var out []byte
	h.store.GuildRead(func(w *storage.GuildWorld) {
		g := w.GuildOf(uid)
		if g == nil {
			return
		}
		m := g.Members[uid]
		if m == nil {
			return
		}
		out = buildGuildRedPointPushBytes(m, g)
	})
	return out
}

func (h *GuildHandler) BuildLoginPushes(uid int32) []GuildPush {
	m, gid := h.store.GuildMembership(uid)
	if m == nil || gid == 0 {
		return nil
	}
	guildName := ""
	var redPointBody []byte
	h.store.GuildRead(func(w *storage.GuildWorld) {
		if g := w.Guild(gid); g != nil {
			guildName = g.Name
			redPointBody = buildGuildRedPointPushBytes(m, g)
		}
	})
	if len(redPointBody) == 0 {
		redPointBody = buildGuildRedPointPushBytes(m, nil)
	}
	pw := memberToWire(m)
	h.fillPlayerChats(guildName, []*pb.GuildPlayerWire{pw})

	playerPush := pb.NewWireBuf(128)
	playerPush.Varint(1, int64(errOK)).
		Msg(2, pb.MarshalGuildPlayer(pw))

	return []GuildPush{
		{Cmd: pb.Cmd_GuildPlayerPush, Body: playerPush.Bytes()},
		{Cmd: pb.Cmd_GuildRedPointPush, Body: redPointBody},
	}
}

// guildMutatingCmds 是「会改变公会/成员状态」的请求集合：成功后需要向发起端补一次
// 自同步推送（GuildPlayerPush 17027 + GuildRedPointPush 17035），否则客户端公会页
// 停留在旧快照（人数、红点、任务进度不刷新）。
//
// 多人兼容语义：官方按公会广播给所有在线成员；本外置服务端只回给发起连接（t10 的
// 会话注册表掌握在线连接，跨成员广播需在路由层 fan-out）。同公会其他成员下一次
// 17005 GuildTick / 17031 GetGuildInfo 拉取即可拿到最新状态。
var guildMutatingCmds = map[pb.CmdEnum]bool{
	pb.Cmd_GuildCreate:              true,
	pb.Cmd_GuildQuit:                true,
	pb.Cmd_GuildDisband:             true,
	pb.Cmd_GuildBulletinChange:      true,
	pb.Cmd_GuildPermissionChange:    true,
	pb.Cmd_GuildJoinApply:           true,
	pb.Cmd_GuildPassJoinApply:       true,
	pb.Cmd_GuildRefuseJoinApply:     true,
	pb.Cmd_GuildPassInviteMe:        true,
	pb.Cmd_GuildInvitePlayer:        true,
	pb.Cmd_GuildSign:                true,
	pb.Cmd_GuildBuild:               true,
	pb.Cmd_GuildSupport:             true,
	pb.Cmd_GuildInitSupport:         true,
	pb.Cmd_GuildGetTaskReward:       true,
	pb.Cmd_BuyChallengeCount:        true,
	pb.Cmd_AbandonBoss:              true,
	pb.Cmd_GuildBossTaskReward:      true,
	pb.Cmd_GuildBossTaskAllRewards:  true,
	pb.Cmd_GuildBossSettleAccounts:  true,
	pb.Cmd_GuildGvgChangeFaction:    true,
	pb.Cmd_GuildGvgChangePolicy:     true,
	pb.Cmd_GuildGvgBattleshipConfig: true,
	pb.Cmd_GuildGvgDefensiveSquad:   true,
	pb.Cmd_GuildGvgChoiceSection:    true,
	pb.Cmd_GuildGvgSettleAccounts:   true,
}

// postPushes 在地道地返回成功码时补自同步推送；失败响应不带推送（客户端走错误提示）。
func (h *GuildHandler) postPushes(uid int32, cmd pb.CmdEnum, rsp []byte) []GuildPush {
	if len(rsp) == 0 {
		return nil
	}
	f, err := pb.ParseFields(rsp)
	if err != nil || f.Int32(1) != errOK {
		return nil
	}

	var pushes []GuildPush
	if guildMutatingCmds[cmd] {
		pushes = h.BuildLoginPushes(uid)
	}
	if guildGvgBootstrapCommand(cmd) {
		if push, ok := h.BuildGuildGvgBootstrapPush(uid); ok {
			pushes = append(pushes, push)
		}
	}
	return pushes
}

func guildGvgBootstrapCommand(cmd pb.CmdEnum) bool {
	switch cmd {
	case pb.Cmd_GetGuildInfo, pb.Cmd_GuildCreate, pb.Cmd_GuildJoinApply, pb.Cmd_GuildPassInviteMe:
		return true
	default:
		return false
	}
}

// redPointSign 返回签到红点（今日未签 = 1，已签或未入会 = -1；客户端 GuildDataManager.lua:589 忽略 0）。
func redPointSign(m *model.GuildMember) int64 {
	if m == nil {
		return -1
	}
	if m.SignDay != guildDayKey(guildNow()) {
		return 1
	}
	return -1
}
