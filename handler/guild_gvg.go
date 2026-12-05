package handler

// 公会战 GVG（M22: 17039 + 230001-230030）业务处理器。
//
// 配表接入与 MIN-COMPAT 边界：
//   - 已接入真源表：GuildgvgseasonData_Xls（赛季起止/准备期）、GuildgvgroundsData_Xls（轮次时间）、
//     GuildgvgfactionData_Xls（阵营校验）、GuildconfigData_Xls 4001/4002/4003/4007/4008/4009/4022。
//   - Batch 6B Wave2：默认开启「模拟敌方公会」（AGF_GVG_SOLO=0 可关闭）。solo 模式下
//     enemyInfo=影子公会、bye=false、5 个模拟据点、230012 GVGARMORGIRLINFO 守军、
//     230020 真实 BattleSession、230030 真实结算/奖励/战报；关闭后回到原 MIN-COMPAT：
//     enemyInfo 空壳、bye=true、230020 不建会话、230030 空结算。
//   - 赛季结算 icon/iconFrame 语义未确证，继续不发无据奖励。
//
// 多人兼容语义：GVG 状态（阵营/策略/舰队/阵容/战斗记录）是公会级共享数据，
// 读改写全部在 storage.GuildTx 写锁内串行；玩家防守阵容保存客户端原始
// ARMORGIRLFORMATION 载荷，模拟守军保存 GVGARMORGIRLINFO 载荷，两者字段族不混用。

import (
	"log"
	"sort"

	"google.golang.org/protobuf/proto"

	"server/config"
	"server/model"
	"server/pb"
	"server/storage"
)

// GVG 赛季参数（来源：GuildgvgseasonData_Xls / GuildgvgroundsData_Xls / GuildconfigData_Xls）。
const (
	gvgAttackMaxNum   int32 = config.GuildGvgAttackMaxNum // GuildconfigData[4003].data1
	gvgStatusNotStart int32 = -1
	gvgStatusWarmUp   int32 = 1
	gvgStatusReady    int32 = 2
	gvgStatusBattle   int32 = 3
)

// gvgChoiceSectionS2C 编码 230020 回包：客户端强制按
// PveAndTask_pb.ChoiceSection_S2C 解析（errorCode/host/port/sectionId）。
func gvgChoiceSectionS2C(uid, code, sectionID int32) []byte {
	resp := &pb.ChoiceSection_S2C{ErrorCode: proto.Int32(code)}
	if code == errOK {
		host, port := config.PublicBattleEndpointForUID(uid)
		resp.Host = proto.String(host)
		resp.Port = proto.Int32(port)
		resp.SectionId = proto.Int32(sectionID)
	}
	raw, err := proto.Marshal(resp)
	if err != nil {
		return nil
	}
	return raw
}

// gvgActiveSeasonAndStatus 从 GuildgvgseasonData_Xls 与 GuildgvgroundsData_Xls
// 推导当前真实赛季与阶段（WarmUp=1 / Ready=2 / Battle=3）。
// 若当前时间处于两季空窗或末季之后，对齐 Arena/WB/RTA 口径取即将开始的下一季（WarmUp）
// 或最近一季（Ready），不再用虚假 28 天周期。
func gvgActiveSeasonAndStatus(now int64) (config.GuildGvgSeasonEntry, int32) {
	seasons := config.AllGuildGvgSeasons()
	if len(seasons) == 0 {
		return config.GuildGvgSeasonEntry{}, gvgStatusNotStart
	}
	for _, s := range seasons {
		if now >= s.SeasonStartTime && now <= s.SeasonEndTime {
			if now <= s.PrepareEndTime {
				return s, gvgStatusWarmUp
			}
			for _, r := range config.GetGuildGvgRoundsBySeason(s.ID) {
				if now >= r.StartTime && now <= r.EndTime {
					return s, gvgStatusBattle
				}
			}
			return s, gvgStatusReady
		}
	}
	for _, s := range seasons {
		if now < s.SeasonStartTime {
			return s, gvgStatusWarmUp
		}
	}
	return seasons[len(seasons)-1], gvgStatusReady
}

// gvgSeasonID 由配表推导当前赛季号。
func gvgSeasonID(now int64) int32 {
	s, _ := gvgActiveSeasonAndStatus(now)
	return s.ID
}

// gvgStatus 由配表推导当前赛季阶段（WarmUp=1 / Ready=2 / Battle=3）。
func gvgStatus(now int64) int32 {
	_, st := gvgActiveSeasonAndStatus(now)
	return st
}

// ensureGvg 保证公会 GVG 状态处于当前赛季并补齐成员条目。
//
// Batch 6B Wave2：solo 模式默认开启。开启时惰性初始化模拟敌方公会/据点/守军，
// 并在 GuildgvgroundsData 轮次切换时按官方「每轮 3 次进攻」口径重置
// MyAttackNum、回满 5 个影子据点；关闭开关只停用影子数据，不清除已落盘字段。
func ensureGvg(g *model.GuildRecord, now int64) *model.GuildGvgState {
	st := g.GvgState()
	season := gvgSeasonID(now)
	if st.SeasonID != season {
		st.SeasonID = season
		st.Score = 0
		st.SeasonScore = 0
		st.Rank = 0
		st.MyAttackNum = 0
		st.PendingRoundReward = 0
		st.RoundRewardDelivered = false
		st.RoundRewardDeliveredRound = 0
	}
	if st.AttackMaxNum <= 0 {
		st.AttackMaxNum = gvgAttackMaxNum
	}
	if st.Members == nil {
		st.Members = map[int32]*model.GuildGvgMemberStatus{}
	}
	for uid := range g.Members {
		s := st.Members[uid]
		if s == nil {
			s = &model.GuildGvgMemberStatus{UID: uid}
			st.Members[uid] = s
		}
		if m := g.Members[uid]; m != nil {
			s.Position = m.PermissionLevel
		}
	}

	if gvgSoloEnabled() {
		st.SoloMode = true
		st.AttackMaxNum = gvgAttackMaxNum
		roundID := gvgCurrentRoundID(now)
		if st.SoloRoundID != roundID {
			st.SoloRoundID = roundID
			st.MyAttackNum = 0
			st.PendingRoundReward = 0
			st.RoundRewardDelivered = false
			st.RoundRewardDeliveredRound = 0
			for p, fleet := range st.ShadowFleets {
				if fleet == nil {
					continue
				}
				if maxHP := config.GuildGvgFleetMaxHP(p); maxHP > 0 {
					fleet.Blood = maxHP
				}
			}
			log.Printf("[GUILDGVG] solo 轮次切换 guild=%d season=%d round=%d：MyAttackNum 归零、影子据点回满",
				g.ID, season, roundID)
		}
		gvgEnsureShadow(g, st, now)
	} else {
		st.SoloMode = false
	}
	return st
}

// gvgInfo 组装 GUILDGVGINFO（不含 CHATINFO，调用方在锁外补）。
func gvgInfo(g *model.GuildRecord, st *model.GuildGvgState) *pb.GvgInfoWire {
	if g == nil || st == nil {
		return &pb.GvgInfoWire{}
	}
	return &pb.GvgInfoWire{
		ID:              g.ID,
		Name:            g.Name,
		Badge:           g.Badge,
		Border:          g.Border,
		Level:           g.Level,
		Score:           st.Score,
		Faction:         st.Faction,
		Policy:          st.Policy,
		Rank:            st.Rank,
		SeasonScore:     st.SeasonScore,
		AttackMaxNum:    st.AttackMaxNum,
		AttackNum:       int32(len(st.BattleLogs)),
		PosConfigMaxNum: int32(len(g.Members)),
		PosConfigNum:    int32(len(st.Squads)),
		MyAttackNum:     st.MyAttackNum,
	}
}

// gvgSeasonInfoFromEntry 构造真实赛季信息。
func gvgSeasonInfoFromEntry(s config.GuildGvgSeasonEntry) *pb.GvgSeasonInfoWire {
	return &pb.GvgSeasonInfoWire{
		SeasonID:   s.ID,
		SeasonName: s.SeasonName,
		StartTime:  s.SeasonStartTime,
		EndTime:    s.SeasonEndTime,
	}
}

// gvgMeetInfoFromRound 构造真实轮次信息。
func gvgMeetInfoFromRound(r config.GuildGvgRoundEntry) *pb.GvgMeetInfoWire {
	return &pb.GvgMeetInfoWire{
		MeetID:       r.ID,
		MeetName:     r.SeasonName,
		StartGvgTime: r.StartTime,
		EndGvgTime:   r.EndTime,
	}
}

// gvgSelectSeasonMeets 从 GuildgvgroundsData_Xls 选择某赛季的 last/now/next 轮次。
func gvgSelectSeasonMeets(season config.GuildGvgSeasonEntry, now int64) (lastMeet, nowMeet, nextMeet *pb.GvgMeetInfoWire) {
	rounds := config.GetGuildGvgRoundsBySeason(season.ID)
	if len(rounds) == 0 {
		fallback := &pb.GvgMeetInfoWire{
			MeetID:       season.ID*1000 + 1,
			MeetName:     season.SeasonName,
			StartGvgTime: season.PrepareEndTime + 1,
			EndGvgTime:   season.SeasonEndTime,
		}
		return nil, fallback, fallback
	}
	idx := len(rounds) - 1
	for i, r := range rounds {
		if now <= r.EndTime {
			idx = i
			break
		}
	}
	nowMeet = gvgMeetInfoFromRound(rounds[idx])
	if idx > 0 {
		lastMeet = gvgMeetInfoFromRound(rounds[idx-1])
	}
	if idx+1 < len(rounds) {
		nextMeet = gvgMeetInfoFromRound(rounds[idx+1])
	} else {
		nextMeet = nowMeet
	}
	return lastMeet, nowMeet, nextMeet
}

// gvgMemberWires 生成成员战斗状态骨架（CHATINFO 由调用方锁外补）。
func gvgMemberWires(g *model.GuildRecord, st *model.GuildGvgState) ([]int32, []*pb.GvgMemberStatusWire) {
	if st == nil {
		return nil, nil
	}
	uids := make([]int32, 0, len(st.Members))
	for uid := range st.Members {
		uids = append(uids, uid)
	}
	sort.Slice(uids, func(i, j int) bool { return uids[i] < uids[j] })
	wires := make([]*pb.GvgMemberStatusWire, 0, len(uids))
	for _, uid := range uids {
		s := st.Members[uid]
		if s == nil {
			s = &model.GuildGvgMemberStatus{UID: uid}
		}
		perm := int32(0)
		if m := g.Members[uid]; m != nil {
			perm = m.PermissionLevel
		}
		wires = append(wires, &pb.GvgMemberStatusWire{
			Position: s.Position, Blood: s.Blood,
			DefendWin: s.DefendWin, DefendLose: s.DefendLose, DefendEven: s.DefendEven,
			AttackWin: s.AttackWin, AttackLose: s.AttackLose, AttackEven: s.AttackEven,
			Attacks: s.Attacks, PermissionLevel: perm,
		})
	}
	return uids, wires
}

// handleGvgInfoGet 对应 17039 GuildGvgInfoGet（INFOGET_S2C：1 status 是 required）。
func (h *GuildHandler) handleGvgInfoGet(uid int32, body []byte) []byte {
	now := guildNow()
	seasonEntry, status := gvgActiveSeasonAndStatus(now)
	lastMeet, nowMeet, nextMeet := gvgSelectSeasonMeets(seasonEntry, now)

	var enemyInfo *pb.GvgInfoWire
	bye := true
	h.store.GuildTx(func(gw *storage.GuildWorld) {
		g := gw.GuildOf(uid)
		if g == nil {
			return
		}
		st := ensureGvg(g, now)
		if !st.SoloMode || st.ShadowGuild == nil {
			return
		}
		bye = false
		enemyInfo = gvgShadowGuildInfo(st)
		if status == gvgStatusBattle {
			nowMeet = gvgFriendlyMeetInfo(now, nowMeet)
		}
	})

	b := pb.NewWireBuf(320)
	b.Varint(1, int64(status))
	b.Msg(2, pb.MarshalGvgSeasonInfo(gvgSeasonInfoFromEntry(seasonEntry)))
	if lastMeet != nil {
		b.Msg(3, pb.MarshalGvgMeetInfo(lastMeet))
	}
	b.Msg(4, pb.MarshalGvgMeetInfo(nowMeet))
	b.Msg(5, pb.MarshalGvgMeetInfo(nextMeet))
	if seasonEntry.LastSeasonID > 0 {
		if prev, ok := config.GetGuildGvgSeason(seasonEntry.LastSeasonID); ok {
			b.Msg(6, pb.MarshalGvgSeasonInfo(gvgSeasonInfoFromEntry(prev)))
		}
	}
	if seasonEntry.NextSeasonID > 0 {
		if nextS, ok := config.GetGuildGvgSeason(seasonEntry.NextSeasonID); ok {
			b.Msg(7, pb.MarshalGvgSeasonInfo(gvgSeasonInfoFromEntry(nextS)))
		}
	}
	// 8 enemyInfo 必须非 nil：客户端 OnGuildGvgInfoGetCallBack 直接
	// SetEnemyData(msg.enemyInfo)，nil 会 Lua 报错。solo 回影子公会；否则回空骨架。
	if enemyInfo != nil {
		b.Msg(8, pb.MarshalGvgInfo(enemyInfo))
	} else {
		b.Msg(8, pb.MarshalGvgInfo(&pb.GvgInfoWire{}))
	}
	b.Bool(9, bye)
	return b.Bytes()
}

// BuildGuildGvgBootstrapPush builds the authoritative S2C-only 230000 snapshot
// needed before the client opens UIGuildHome. It intentionally reuses the same
// config-backed season/round calculation as 17039 and only includes member data
// persisted for this UID.
func (h *GuildHandler) BuildGuildGvgBootstrapPush(uid int32) (GuildPush, bool) {
	return h.buildGuildGvgBootstrapPushAt(uid, guildNow())
}

func (h *GuildHandler) buildGuildGvgBootstrapPushAt(uid int32, now int64) (GuildPush, bool) {
	if h == nil || h.store == nil || uid <= 0 {
		return GuildPush{}, false
	}

	seasonEntry, status := gvgActiveSeasonAndStatus(now)
	var lastMeet, nowMeet, nextMeet *pb.GvgMeetInfoWire
	if seasonEntry.ID > 0 {
		lastMeet, nowMeet, nextMeet = gvgSelectSeasonMeets(seasonEntry, now)
	}
	var myAttackNum int32
	var set1Raw, set2Raw [][]byte
	var memberFound, hasGvgState, solo bool
	h.store.GuildRead(func(gw *storage.GuildWorld) {
		g := gw.GuildOf(uid)
		if g == nil {
			return
		}
		memberFound = true
		st := g.Gvg
		if st != nil {
			hasGvgState = true
			solo = st.SoloMode && st.ShadowGuild != nil
			// ensureGvg resets this counter on a season change. Project the same
			// value without mutating persisted state during a read-only bootstrap.
			if st.SeasonID == seasonEntry.ID {
				myAttackNum = st.MyAttackNum
				if st.SoloMode && st.SoloRoundID != gvgCurrentRoundID(now) {
					myAttackNum = 0
				}
			}
			if squad := st.Squads[uid]; squad != nil {
				set1Raw = cloneRaws(squad.Set1)
				set2Raw = cloneRaws(squad.Set2)
			}
		}
	})
	if !memberFound {
		return GuildPush{}, false
	}
	if solo && status == gvgStatusBattle {
		nowMeet = gvgFriendlyMeetInfo(now, nowMeet)
	}

	push := &pb.GuildGvgPush{
		Status:        pb.GuildGvgStatusEnum(status).Enum(),
		NowMeetInfo:   guildGvgPushMeetInfo(nowMeet),
		NextMeetInfo:  guildGvgPushMeetInfo(nextMeet),
		ArmorGirlSet1: guildGvgPushArmorGirls(set1Raw),
		ArmorGirlSet2: guildGvgPushArmorGirls(set2Raw),
	}
	if seasonEntry.ID > 0 {
		push.SeasonInfo = guildGvgPushSeasonInfo(seasonEntry)
	}
	if hasGvgState && seasonEntry.ID > 0 {
		push.MyAttackNum = proto.Int32(myAttackNum)
	}
	// The server currently has no authoritative inlet-close schedule,
	// available-member count or used-id source for 230000; leave those optional
	// fields absent instead of synthesizing values.
	if lastMeet != nil {
		push.LastMeetInfo = guildGvgPushMeetInfo(lastMeet)
	}
	if seasonEntry.LastSeasonID > 0 {
		if previous, ok := config.GetGuildGvgSeason(seasonEntry.LastSeasonID); ok {
			push.LastSeasonInfo = guildGvgPushSeasonInfo(previous)
		}
	}
	if seasonEntry.NextSeasonID > 0 {
		if next, ok := config.GetGuildGvgSeason(seasonEntry.NextSeasonID); ok {
			push.NextSeasonInfo = guildGvgPushSeasonInfo(next)
		}
	}

	body, err := proto.Marshal(push)
	if err != nil || len(body) == 0 {
		return GuildPush{}, false
	}
	return GuildPush{Cmd: pb.CmdEnum_CmdEnum_GuildGvgPush, Body: body}, true
}

func guildGvgPushSeasonInfo(entry config.GuildGvgSeasonEntry) *pb.GuildGvgSeasonInfo {
	return &pb.GuildGvgSeasonInfo{
		SeasonId:   proto.Int32(entry.ID),
		SeasonName: proto.String(entry.SeasonName),
		StartTime:  proto.Int32(int32(entry.SeasonStartTime)),
		EndTime:    proto.Int32(int32(entry.SeasonEndTime)),
	}
}

func guildGvgPushMeetInfo(entry *pb.GvgMeetInfoWire) *pb.GuildGvgMeetInfo {
	if entry == nil {
		return nil
	}
	return &pb.GuildGvgMeetInfo{
		MeetId:       proto.Int32(entry.MeetID),
		MeetName:     proto.String(entry.MeetName),
		StartGvgTime: proto.Int32(int32(entry.StartGvgTime)),
		EndGvgTime:   proto.Int32(int32(entry.EndGvgTime)),
	}
}

func guildGvgPushArmorGirls(raws [][]byte) []*pb.ArmorGirlFormation {
	if len(raws) == 0 {
		return nil
	}
	out := make([]*pb.ArmorGirlFormation, 0, len(raws))
	for _, raw := range raws {
		var formation pb.ArmorGirlFormation
		if err := (proto.UnmarshalOptions{AllowPartial: true}).Unmarshal(raw, &formation); err != nil {
			continue
		}
		// These are required by the source proto and are the fields consumed by
		// GuildPVPDataManager.SetDefensiveSquad; don't fabricate absent values.
		if formation.Position == nil || formation.ArmorGirlId == nil {
			continue
		}
		out = append(out, &formation)
	}
	return out
}

// handleGvgGetInfo 对应 230001 GuildGvgGetInfo（GETINFO_S2C：1 err / 3 info / ...）。
//
// Batch 6B Wave2：solo 模式回 bye=false + 影子公会 enemyInfo(field4)，
// attackMaxNum 固定为 GuildconfigData 4003=3；roundRewardInfo(field5) 只在
// 有未展示奖励时发一次（防重复弹窗），seasonRewardInfo(field7) 继续不发
// （icon/iconFrame 语义未确证，绝不编造）。
func (h *GuildHandler) handleGvgGetInfo(uid int32, body []byte) []byte {
	now := guildNow()
	var code int32 = errOK
	var info *pb.GvgInfoWire
	var enemyInfo *pb.GvgInfoWire
	var roundRewardRaw []byte
	var seasonName string
	var presidentUID int32
	bye := true
	h.store.GuildTx(func(gw *storage.GuildWorld) {
		g := gw.GuildOf(uid)
		if g == nil {
			code = errNotInGuild
			return
		}
		st := ensureGvg(g, now)
		info = gvgInfo(g, st)
		seasonName = g.Name
		presidentUID = g.PresidentUID
		if st.SoloMode && st.ShadowGuild != nil {
			bye = false
			enemyInfo = gvgShadowGuildInfo(st)
			if st.PendingRoundReward > 0 && !st.RoundRewardDelivered {
				roundRewardRaw = pb.MarshalGvgRoundReward(&pb.GvgRoundRewardWire{
					WinEnum:     int32(pb.GuildGvgBattleWinEnum_GuildGvgBattleWinEnum_Win),
					RoundReward: [][]byte{gvgRewardBytes(config.GuildGvgRewardItemID, st.PendingRoundReward)},
				})
				st.RoundRewardDelivered = true
				st.RoundRewardDeliveredRound = st.SoloRoundID
				st.PendingRoundReward = 0
			}
		}
	})
	if info != nil {
		// updatePolicyPlayer:9 是 CHATINFO，锁外补（记录最后修改策略的人）。
		_ = seasonName
		info.UpdatePolicyInfo = h.chatInfo(presidentUID, seasonName)
	}
	b := pb.NewWireBuf(512)
	b.Varint(1, int64(code))
	if info != nil {
		b.Msg(3, pb.MarshalGvgInfo(info))
	}
	// 4 enemyInfo：solo 回影子公会；非 solo 仍给非 nil 空骨架，
	// 防 GuildPVPDataManager.SetEnemyData 后取 id/name 崩。
	if enemyInfo != nil {
		b.Msg(4, pb.MarshalGvgInfo(enemyInfo))
	} else {
		b.Msg(4, pb.MarshalGvgInfo(&pb.GvgInfoWire{}))
	}
	if roundRewardRaw != nil {
		b.Msg(5, roundRewardRaw)
	}
	b.Bool(6, bye)
	b.Varint(8, 0) // seasonSettle=false：本季未结算
	b.Varint(9, int64(gvgStatus(now)))
	return b.Bytes()
}

// handleGvgChangeFaction 对应 230002（req faction:1，S2C 只有 err）。
func (h *GuildHandler) handleGvgChangeFaction(uid int32, body []byte) []byte {
	f, err := pb.ParseFields(body)
	if err != nil {
		return errRsp(errOperationNotAllow)
	}
	faction := f.Int32(1)
	now := guildNow()
	var code int32 = errOK
	h.store.GuildTx(func(gw *storage.GuildWorld) {
		g := gw.GuildOf(uid)
		if g == nil {
			code = errNotInGuild
			return
		}
		if m := g.Members[uid]; m == nil || m.PermissionLevel < 1 {
			code = errInsufficientAuthority
			return
		}
		// 阵营来自 GuildgvgfactionData_Xls（1/2）；0 表示重置为未选阵营。
		if faction != 0 && !config.IsValidGuildGvgFaction(faction) {
			code = errGvgNotFindFaction
			return
		}
		st := ensureGvg(g, now)
		if gvgStatus(now) != gvgStatusReady && gvgStatus(now) != gvgStatusWarmUp {
			code = errGvgChangeFactionStatus
			return
		}
		st.Faction = faction
	})
	return errRsp(code)
}

// handleGvgChangePolicy 对应 230003（req policy:string:1；S2C 1 err + 2 updateInfo）。
func (h *GuildHandler) handleGvgChangePolicy(uid int32, body []byte) []byte {
	f, err := pb.ParseFields(body)
	if err != nil {
		return errRsp(errOperationNotAllow)
	}
	policy := f.String(1)
	now := guildNow()
	var code int32 = errOK
	var guildName string
	h.store.GuildTx(func(gw *storage.GuildWorld) {
		g := gw.GuildOf(uid)
		if g == nil {
			code = errNotInGuild
			return
		}
		if m := g.Members[uid]; m == nil || m.PermissionLevel < 1 {
			code = errInsufficientAuthority
			return
		}
		st := ensureGvg(g, now)
		st.Policy = policy
		guildName = g.Name
	})
	b := pb.NewWireBuf(64)
	b.Varint(1, int64(code))
	if code == errOK {
		b.Msg(2, h.chatInfo(uid, guildName))
	}
	return b.Bytes()
}

// handleGvgBattleshipSet 对应 230004 GuildGvgBattleshipConfig（req infos rep，S2C 只有 err）。
//
// 每艘舰队按 position(1) 覆盖保存原始载荷；服务端不解释战姬明细，230005 原样回显。
func (h *GuildHandler) handleGvgBattleshipSet(uid int32, body []byte) []byte {
	f, err := pb.ParseFields(body)
	if err != nil {
		return errRsp(errOperationNotAllow)
	}
	infos := f.Msgs(1)
	now := guildNow()
	var code int32 = errOK
	h.store.GuildTx(func(gw *storage.GuildWorld) {
		g := gw.GuildOf(uid)
		if g == nil {
			code = errNotInGuild
			return
		}
		if m := g.Members[uid]; m == nil || m.PermissionLevel < 1 {
			code = errInsufficientAuthority
			return
		}
		st := ensureGvg(g, now)
		for _, raw := range infos {
			sub, perr := pb.ParseFields(raw)
			if perr != nil {
				code = errOperationNotAllow
				return
			}
			pos := sub.Int32(1)
			if pos <= 0 {
				code = errGvgPosBreak
				return
			}
			st.Battleships[pos] = &model.GuildGvgBattleship{
				Position: pos, Blood: sub.Int32(2), UID: sub.Int32(4),
				AttackedNum: sub.Int32(6), Raw: append([]byte(nil), raw...),
			}
		}
	})
	return errRsp(code)
}

// handleGvgBattleshipGet 对应 230005（S2C 1 err + 2 infos rep）。
//
// 请求体是 GuildGvgBattleshipConfig{guildId:1}（客户端 GetBattleshipConfig）。
// solo 模式下 guildId == ShadowGuild.ID 回模拟据点的 5 艘舰队；attackedNum 恒 0，
// 显式绕开 GuildconfigData 4022=1 的「同舰位只能打一次」（日志标注）。
func (h *GuildHandler) handleGvgBattleshipGet(uid int32, body []byte) []byte {
	f, _ := pb.ParseFields(body)
	reqGuildID := int32(0)
	if f != nil {
		reqGuildID = f.Int32(1)
	}
	now := guildNow()
	var code int32 = errOK
	var raws [][]byte
	h.store.GuildTx(func(gw *storage.GuildWorld) {
		g := gw.GuildOf(uid)
		if g == nil {
			code = errNotInGuild
			return
		}
		st := ensureGvg(g, now)
		if st.SoloMode && st.ShadowGuild != nil && reqGuildID == st.ShadowGuild.ID {
			pos := make([]int32, 0, len(st.ShadowFleets))
			for p := range st.ShadowFleets {
				pos = append(pos, p)
			}
			sort.Slice(pos, func(i, j int) bool { return pos[i] < pos[j] })
			for _, p := range pos {
				if raw := h.gvgShadowBattleshipWire(st, p); len(raw) > 0 {
					raws = append(raws, raw)
				}
			}
			log.Printf("[GUILDGVG] solo 230005 guild=%d shadow=%d fleets=%d attackedNum 恒 0（4022=1 显式放宽）",
				g.ID, st.ShadowGuild.ID, len(raws))
			return
		}
		pos := make([]int32, 0, len(st.Battleships))
		for p := range st.Battleships {
			pos = append(pos, p)
		}
		sort.Slice(pos, func(i, j int) bool { return pos[i] < pos[j] })
		for _, p := range pos {
			bs := st.Battleships[p]
			if bs == nil {
				continue
			}
			if len(bs.Raw) > 0 {
				raws = append(raws, bs.Raw)
				continue
			}
			raws = append(raws, pb.MarshalGvgBattleship(&pb.GvgBattleshipWire{
				Position: bs.Position, Blood: bs.Blood, UID: bs.UID, AttackedNum: bs.AttackedNum,
			}))
		}
	})
	b := pb.NewWireBuf(256)
	b.Varint(1, int64(code))
	for _, r := range raws {
		b.Msg(2, r)
	}
	return b.Bytes()
}

// handleGvgSeasonHonor 对应 230006（S2C 1 err + 2 seasonHonor rep GUILDGVGSEASONHONOR）。
//
// MIN-COMPAT：单机只有本公会，rank 固定为本季排名（未参战则 0），战区名 "S1"。
func (h *GuildHandler) handleGvgSeasonHonor(uid int32, body []byte) []byte {
	now := guildNow()
	var code int32 = errOK
	var honor []byte
	h.store.GuildTx(func(gw *storage.GuildWorld) {
		g := gw.GuildOf(uid)
		if g == nil {
			code = errNotInGuild
			return
		}
		st := ensureGvg(g, now)
		honor = pb.MarshalGvgSeasonHonor(st.SeasonID, []*pb.GvgSeasonHonorInfoWire{{
			SeasonID: st.SeasonID, Rank: st.Rank, Score: st.SeasonScore,
			GuildID: g.ID, Area: "S1", Name: g.Name, Badge: g.Badge, Border: g.Border,
		}})
	})
	b := pb.NewWireBuf(256)
	b.Varint(1, int64(code))
	if honor != nil {
		b.Msg(2, honor)
	}
	return b.Bytes()
}

// handleGvgGetSquad 同时服务 230007 GetDefensiveSquad 与 230017 GetAttackSquad
// （两者 S2C 同构：1 err + 2 set1 rep + 3 set2 rep）。
//
// 请求字段若给出 uid（1）则取该成员阵容（用于查看他人），缺省取自己。
func (h *GuildHandler) handleGvgGetSquad(uid int32, body []byte) []byte {
	f, _ := pb.ParseFields(body)
	target := uid
	if f != nil {
		if t := f.Int32(1); t != 0 {
			target = t
		}
	}
	now := guildNow()
	var code int32 = errOK
	var set1, set2 [][]byte
	h.store.GuildTx(func(gw *storage.GuildWorld) {
		g := gw.GuildOf(uid)
		if g == nil {
			code = errNotInGuild
			return
		}
		st := ensureGvg(g, now)
		if !g.IsMember(target) {
			code = errOperationNotAllow
			return
		}
		if sq := st.Squads[target]; sq != nil {
			set1, set2 = sq.Set1, sq.Set2
		}
	})
	b := pb.NewWireBuf(256)
	b.Varint(1, int64(code))
	for _, s := range set1 {
		b.Msg(2, s)
	}
	for _, s := range set2 {
		b.Msg(3, s)
	}
	return b.Bytes()
}

// handleGvgSetSquad 对应 230008 GuildGvgDefensiveSquad（req set1 rep:1 / set2 rep:2，S2C 只有 err）。
func (h *GuildHandler) handleGvgSetSquad(uid int32, body []byte) []byte {
	f, err := pb.ParseFields(body)
	if err != nil {
		return errRsp(errOperationNotAllow)
	}
	set1 := f.Msgs(1)
	set2 := f.Msgs(2)
	now := guildNow()
	var code int32 = errOK
	h.store.GuildTx(func(gw *storage.GuildWorld) {
		g := gw.GuildOf(uid)
		if g == nil {
			code = errNotInGuild
			return
		}
		if gvgStatus(now) == gvgStatusBattle {
			// 战斗阶段锁定防守阵容（MIN-COMPAT 规则）。
			code = errGvgInit
			return
		}
		st := ensureGvg(g, now)
		st.Squads[uid] = &model.GuildGvgSquad{
			UID: uid, Position: g.Members[uid].PermissionLevel,
			Set1: cloneRaws(set1), Set2: cloneRaws(set2), UpdateAt: now,
		}
	})
	return errRsp(code)
}

// cloneRaws 深拷贝 repeated 子消息载荷（避免与请求缓冲共享内存）。
func cloneRaws(src [][]byte) [][]byte {
	if len(src) == 0 {
		return nil
	}
	out := make([][]byte, 0, len(src))
	for _, s := range src {
		out = append(out, append([]byte(nil), s...))
	}
	return out
}

// handleGvgMemberStatus 同时服务 230009 MemberBattleStatus 与 230022 MemberLastStatus
// （S2C 同构：1 err + 2 infos rep GUILDGVGMEMBERBATTLESTATUSINFO）。
func (h *GuildHandler) handleGvgMemberStatus(uid int32, body []byte) []byte {
	now := guildNow()
	var code int32 = errOK
	var uids []int32
	var wires []*pb.GvgMemberStatusWire
	var guildName string
	h.store.GuildTx(func(gw *storage.GuildWorld) {
		g := gw.GuildOf(uid)
		if g == nil {
			code = errNotInGuild
			return
		}
		st := ensureGvg(g, now)
		uids, wires = gvgMemberWires(g, st)
		guildName = g.Name
	})
	for i, w := range wires {
		w.ChatInfo = h.chatInfo(uids[i], guildName)
	}
	b := pb.NewWireBuf(256)
	b.Varint(1, int64(code))
	for _, w := range wires {
		b.Msg(2, pb.MarshalGvgMemberStatus(w))
	}
	return b.Bytes()
}

// handleGvgMemberSeasonStatus 对应 230021（S2C 1 err + 2 seasonInfos rep
// GUILDGVGGETMEMBERSEASONSTATUSINFO{1 season, 2 infos}）。
func (h *GuildHandler) handleGvgMemberSeasonStatus(uid int32, body []byte) []byte {
	now := guildNow()
	var code int32 = errOK
	var payload []byte
	summaries := map[int32]bool{}
	h.store.GuildTx(func(gw *storage.GuildWorld) {
		g := gw.GuildOf(uid)
		if g == nil {
			code = errNotInGuild
			return
		}
		st := ensureGvg(g, now)
		summaries[st.SeasonID] = true
		// 同时回显上一赛季的条目（若状态里没有历史，则只发当前赛季）。
		if st.SeasonID > 1 {
			summaries[st.SeasonID-1] = true
		}
	})
	seasons := make([]int32, 0, len(summaries))
	for s := range summaries {
		seasons = append(seasons, s)
	}
	sort.Slice(seasons, func(i, j int) bool { return seasons[i] < seasons[j] })
	b := pb.NewWireBuf(256)
	b.Varint(1, int64(code))
	for _, s := range seasons {
		// 各赛季成员状态用当前赛季条目表达（历史明细未持久化，标注 MIN-COMPAT）。
		var uids []int32
		var wires []*pb.GvgMemberStatusWire
		var guildName string
		h.store.GuildTx(func(gw *storage.GuildWorld) {
			g := gw.GuildOf(uid)
			if g == nil {
				return
			}
			st := ensureGvg(g, now)
			uids, wires = gvgMemberWires(g, st)
			guildName = g.Name
		})
		_ = uids
		_ = guildName
		infos := make([][]byte, 0, len(wires))
		for i, w := range wires {
			w.ChatInfo = h.chatInfo(uids[i], guildName)
			infos = append(infos, pb.MarshalGvgMemberStatus(w))
		}
		payload = pb.MarshalGvgMemberSeasonStatus(&pb.GvgMemberSeasonStatusWire{Season: s, Infos: infos})
		b.Msg(2, payload)
	}
	return b.Bytes()
}

// handleGvgRoundsStatus 对应 230010 RoundsBattleStatus（S2C 1 err + 2 infos rep）。
//
// Batch 6B Wave2：solo 模式把 st.BattleLogs 最近 N 条映射成
// GUILDGVGROUNDSBATTLESTATUSINFO（required 字段全部写满）；无战绩时仍回空列表。
func (h *GuildHandler) handleGvgRoundsStatus(uid int32, body []byte) []byte {
	type roundsRow struct {
		winType, battle1, battle2 int32
		at                        int64
	}
	var code int32 = errOK
	var rows []roundsRow
	var guildName, shadowName string
	var shadowID int32
	h.store.GuildRead(func(w *storage.GuildWorld) {
		g := w.GuildOf(uid)
		if g == nil {
			code = errNotInGuild
			return
		}
		guildName = g.Name
		if g.Gvg == nil {
			return
		}
		st := g.Gvg
		if st.ShadowGuild != nil {
			shadowName = st.ShadowGuild.Name
			shadowID = st.ShadowGuild.ID
		}
		for i := len(st.BattleLogs) - 1; i >= 0 && len(rows) < 10; i-- {
			logRow := st.BattleLogs[i]
			if logRow == nil {
				continue
			}
			rows = append(rows, roundsRow{
				winType: logRow.WinType,
				battle1: logRow.Battle1,
				battle2: logRow.Battle2,
				at:      logRow.Time,
			})
		}
	})
	b := pb.NewWireBuf(512)
	b.Varint(1, int64(code))
	if code == errOK && len(rows) > 0 {
		myChat := h.chatInfo(uid, guildName)
		enemyChat := h.gvgShadowChatInfo(shadowID, 0, &model.GuildGvgShadowGuild{Name: shadowName})
		for _, row := range rows {
			b.Msg(2, pb.MarshalGvgRoundsBattleStatus(&pb.GvgRoundsBattleStatusWire{
				MyChatInfo:     myChat,
				EnemyChatInfo:  enemyChat,
				WinType:        row.winType,
				Battle1:        row.battle1,
				Battle2:        row.battle2,
				AttackOrDefend: 1,
				BattleTime:     int32(row.at),
			}))
		}
	}
	return b.Bytes()
}

// handleGvgSeasonRank 对应 230011（req rankType:1；S2C 1 err + 2 infos rep + 3 myInfo）。
func (h *GuildHandler) handleGvgSeasonRank(uid int32, body []byte) []byte {
	now := guildNow()
	var code int32 = errOK
	var all []*pb.GvgInfoWire
	var mine *pb.GvgInfoWire
	h.store.GuildTx(func(gw *storage.GuildWorld) {
		g := gw.GuildOf(uid)
		if g == nil {
			code = errNotInGuild
			return
		}
		st := ensureGvg(g, now)
		mine = gvgInfo(g, st)
		// 排行榜：所有参战公会按 SeasonScore 降序（单机通常只有自己）。
		type row struct {
			score int32
			info  *pb.GvgInfoWire
		}
		rows := make([]row, 0, len(gw.Guilds)+1)
		for _, gg := range gw.All() {
			s := gg.GvgState()
			if s == nil {
				continue
			}
			rows = append(rows, row{score: s.SeasonScore, info: gvgInfo(gg, s)})
		}
		// Batch 6B Wave2：solo 排行榜补入模拟敌方公会行。
		if st.SoloMode && st.ShadowGuild != nil {
			if shadow := gvgShadowGuildInfo(st); shadow != nil {
				rows = append(rows, row{score: shadow.SeasonScore, info: shadow})
			}
		}
		sort.SliceStable(rows, func(i, j int) bool { return rows[i].score > rows[j].score })
		for i, r := range rows {
			r.info.Rank = int32(i + 1)
			all = append(all, r.info)
			if mine != nil && r.info.ID == mine.ID {
				mine.Rank = r.info.Rank
				st.Rank = r.info.Rank
			}
		}
		if st.Rank <= 0 {
			st.Rank = 1
			if mine != nil {
				mine.Rank = 1
			}
		}
	})
	b := pb.NewWireBuf(512)
	b.Varint(1, int64(code))
	for _, w := range all {
		b.Msg(2, pb.MarshalGvgInfo(w))
	}
	if mine != nil {
		b.Msg(3, pb.MarshalGvgInfo(mine))
	}
	return b.Bytes()
}

// handleGvgConfigPlayerInfo 对应 230012（req uid:1 / guildId:2；S2C 1 err + 2 info GVGPLAYERINFO）。
//
// solo 模式：guildId == ShadowGuild.ID 且 uid 属于 ShadowSquads 时回该守军的
// GVGPLAYERINFO；armorGirlSet1/2 严格使用 GVGARMORGIRLINFO 编码（修复 G5）。
// 其余情况维持原「只许本公会」逻辑。
func (h *GuildHandler) handleGvgConfigPlayerInfo(uid int32, body []byte) []byte {
	f, _ := pb.ParseFields(body)
	target := uid
	guildID := int32(0)
	if f != nil {
		if t := f.Int32(1); t != 0 {
			target = t
		}
		guildID = f.Int32(2)
	}
	now := guildNow()
	var code int32 = errOK
	var guildName string
	var memberWire *pb.GvgMemberStatusWire
	var set1, set2 [][]byte
	var shadowSet1, shadowSet2 [][]byte
	var shadowPos int32
	var shadowUID int32
	var shadowChat []byte
	h.store.GuildTx(func(gw *storage.GuildWorld) {
		g := gw.GuildOf(uid)
		if g == nil {
			code = errNotInGuild
			return
		}
		st := ensureGvg(g, now)
		if st.SoloMode && st.ShadowGuild != nil && guildID == st.ShadowGuild.ID {
			sq := st.ShadowSquads[target]
			if sq == nil {
				code = errOperationNotAllow
				return
			}
			shadowUID = target
			shadowPos = sq.Position
			shadowSet1 = cloneRaws(sq.Set1)
			shadowSet2 = cloneRaws(sq.Set2)
			shadowChat = h.gvgShadowChatInfo(target, shadowPos, st.ShadowGuild)
			return
		}
		if guildID != 0 && guildID != g.ID {
			// MIN-COMPAT：跨公会查询未开放（单机/局域网只有本公会可见）。
			code = errNotFindGuild
			return
		}
		if !g.IsMember(target) {
			code = errOperationNotAllow
			return
		}
		guildName = g.Name
		uids, wires := gvgMemberWires(g, st)
		for i, w := range uids {
			if w == target {
				// t11 DEFECT-1（t6 修复）：锁内只拷贝纯标量骨架。
				// chatInfo → FindFriendCandidate 会取 Store 读锁，而 GuildTx 持有写锁，
				// Go sync.RWMutex 不可重入，锁内补 CHATINFO 会永久自死锁。
				memberWire = wires[i]
				break
			}
		}
		if sq := st.Squads[target]; sq != nil {
			set1, set2 = sq.Set1, sq.Set2
		}
	})
	// 锁外补 CHATINFO（读档案快照，不持任何公会锁）。
	var info *pb.GvgPlayerInfoWire
	if code == errOK {
		if shadowUID != 0 {
			memberWire = &pb.GvgMemberStatusWire{
				ChatInfo: shadowChat,
				Position: shadowPos,
				Blood:    100,
			}
			info = &pb.GvgPlayerInfoWire{
				ChatInfo: shadowChat,
				Set1:     shadowSet1,
				Set2:     shadowSet2,
			}
			info.MemberInfo = pb.MarshalGvgMemberStatus(memberWire)
		} else {
			ci := h.chatInfo(target, guildName)
			info = &pb.GvgPlayerInfoWire{ChatInfo: ci, Set1: set1, Set2: set2}
			if memberWire != nil {
				memberWire.ChatInfo = ci
				info.MemberInfo = pb.MarshalGvgMemberStatus(memberWire)
			}
		}
	}
	b := pb.NewWireBuf(512)
	b.Varint(1, int64(code))
	if info != nil {
		b.Msg(2, pb.MarshalGvgPlayerInfo(info))
	}
	return b.Bytes()
}

// handleGvgPosConfigList 对应 230013（S2C 1 err + 2 info rep GVGPLAYERPOSCONFIG）。
func (h *GuildHandler) handleGvgPosConfigList(uid int32, body []byte) []byte {
	now := guildNow()
	var code int32 = errOK
	var uids []int32
	var positions []int32
	var raws [][2][][]byte
	var guildName string
	h.store.GuildTx(func(gw *storage.GuildWorld) {
		g := gw.GuildOf(uid)
		if g == nil {
			code = errNotInGuild
			return
		}
		st := ensureGvg(g, now)
		guildName = g.Name
		list := make([]int32, 0, len(st.Squads))
		for suid := range st.Squads {
			list = append(list, suid)
		}
		sort.Slice(list, func(i, j int) bool { return list[i] < list[j] })
		for _, suid := range list {
			sq := st.Squads[suid]
			if sq == nil {
				continue
			}
			uids = append(uids, suid)
			positions = append(positions, sq.Position)
			raws = append(raws, [2][][]byte{sq.Set1, sq.Set2})
		}
	})
	_ = positions
	_ = raws
	b := pb.NewWireBuf(512)
	b.Varint(1, int64(code))
	for i, suid := range uids {
		cfg := &pb.GvgPosConfigWire{ChatInfo: h.chatInfo(suid, guildName), Position: positions[i],
			ArmorGirlSet1: raws[i][0], ArmorGirlSet2: raws[i][1]}
		b.Msg(2, pb.MarshalGvgPosConfig(cfg))
	}
	return b.Bytes()
}

// handleGvgBattleLog 对应 230014（S2C 1 err + 2 logs rep GUILDGVGBATTLELOG）。
//
// Batch 6B Wave2：solo 模式把 st.BattleLogs 映射成真实战报，guild1=本公会、
// guild2=ShadowGuild，两个 required GUILDGVGINFO 均非空。无战绩时回空列表。
func (h *GuildHandler) handleGvgBattleLog(uid int32, body []byte) []byte {
	var code int32 = errOK
	var logs []*model.GuildGvgBattleLog
	var seasonID int32
	var mineRaw, enemyRaw []byte
	h.store.GuildRead(func(w *storage.GuildWorld) {
		g := w.GuildOf(uid)
		if g == nil {
			code = errNotInGuild
			return
		}
		st := g.Gvg
		if st == nil {
			return
		}
		seasonID = st.SeasonID
		mineRaw = pb.MarshalGvgInfo(gvgInfo(g, st))
		if shadow := gvgShadowGuildInfo(st); shadow != nil {
			enemyRaw = pb.MarshalGvgInfo(shadow)
		} else {
			enemyRaw = pb.MarshalGvgInfo(&pb.GvgInfoWire{})
		}
		for _, logRow := range st.BattleLogs {
			if logRow != nil {
				logs = append(logs, logRow)
			}
		}
	})
	b := pb.NewWireBuf(512)
	b.Varint(1, int64(code))
	for _, logRow := range logs {
		b.Msg(2, pb.MarshalGvgBattleLog(&pb.GvgBattleLogWire{
			WinType:  logRow.WinType,
			SeasonID: seasonID,
			Rounds:   logRow.Rounds,
			Guild1:   mineRaw,
			Guild2:   enemyRaw,
		}))
	}
	return b.Bytes()
}

// handleGvgChoiceSection 对应 230020 GuildGvgChoiceSection。
//
// Batch 6B Wave2（solo）：
//  1. 校验进攻次数 < GuildconfigData 4003、目标据点血量 > 0、target ∈ ShadowSquads；
//  2. 把客户端 armorGirlSet1（pos 1..8）写入 PendingAttack（300s 过期）；
//  3. 真正创建 BattleSession(type=15, section=23999998)；
//  4. 回 ChoiceSection_S2C{9, host, port, 23999998}。
//
// 非 solo 维持原 MIN-COMPAT：只保存本成员 GVG 阵容，回 sectionId=target uid。
func (h *GuildHandler) handleGvgChoiceSection(uid int32, body []byte) []byte {
	f, err := pb.ParseFields(body)
	if err != nil {
		return gvgChoiceSectionS2C(uid, errOperationNotAllow, uid)
	}
	target := f.Int32(1)
	if target == 0 {
		target = uid
	}
	set1 := f.Msgs(2)
	set2 := f.Msgs(3)
	round := f.Int32(4)
	now := guildNow()
	var code int32 = errOK
	solo := false
	var fleetPos int32
	h.store.GuildTx(func(gw *storage.GuildWorld) {
		g := gw.GuildOf(uid)
		if g == nil {
			code = errNotInGuild
			return
		}
		st := ensureGvg(g, now)
		if st.SoloMode && st.ShadowGuild != nil {
			fleet := gvgShadowFleetByUID(st, target)
			if fleet == nil || st.ShadowSquads[target] == nil {
				code = errOperationNotAllow
				return
			}
			if st.MyAttackNum >= gvgAttackMaxNum {
				log.Printf("[GUILDGVG] 230020 拒绝 uid=%d：进攻次数已用尽 %d/%d", uid, st.MyAttackNum, gvgAttackMaxNum)
				code = errOperationNotAllow
				return
			}
			if fleet.Blood <= 0 {
				log.Printf("[GUILDGVG] 230020 拒绝 uid=%d：据点 %d 血量已为 0", uid, fleet.Position)
				code = errOperationNotAllow
				return
			}
			raws := gvgNormalizeChoiceRaws(set1, set2)
			if len(raws) == 0 {
				log.Printf("[GUILDGVG] 230020 拒绝 uid=%d：提交编队为空/非法", uid)
				code = errOperationNotAllow
				return
			}
			st.PendingAttack = &model.GuildGvgPendingAttack{
				TargetUID:     target,
				FleetPos:      fleet.Position,
				Round:         round,
				ArmorGirlSet1: cloneRaws(raws),
				CreatedAt:     now,
				ExpireAt:      now + 300,
			}
			solo = true
			fleetPos = fleet.Position
			log.Printf("[GUILDGVG] 230020 solo uid=%d target=%d fleet=%d hp=%d attack=%d/%d units=%d",
				uid, target, fleet.Position, fleet.Blood, st.MyAttackNum, gvgAttackMaxNum, len(raws))
			return
		}
		// 原 MIN-COMPAT 分支：只许保存自己的 GVG 阵容。
		if target != uid {
			// 严禁越权修改其他成员的 GVG 阵容。
			code = errOperationNotAllow
			return
		}
		if !g.IsMember(uid) {
			code = errOperationNotAllow
			return
		}
		sq := st.Squads[uid]
		if sq == nil {
			sq = &model.GuildGvgSquad{UID: uid}
			st.Squads[uid] = sq
		}
		if m := g.Members[uid]; m != nil {
			sq.Position = m.PermissionLevel
		}
		if len(set1) > 0 {
			sq.Set1 = cloneRaws(set1)
		}
		if len(set2) > 0 {
			sq.Set2 = cloneRaws(set2)
		}
		sq.UpdateAt = now
	})
	if code != errOK {
		return gvgChoiceSectionS2C(uid, code, target)
	}
	if solo {
		host, port := config.PublicBattleEndpointForUID(uid)
		sess := h.store.CreateBattleSessionForChoice(uid, config.GuildGvgBattleSectionID, 0, storage.BattleTypeGuildGvg, host, port, 1)
		if sess == nil {
			log.Printf("[GUILDGVG] 230020 创建战斗会话失败 uid=%d target=%d fleet=%d", uid, target, fleetPos)
			return gvgChoiceSectionS2C(uid, errOperationNotAllow, uid)
		}
		h.store.ClearMOHSessionForNonMOHEntry(uid, "230020_guild_gvg")
		log.Printf("[GUILDGVG] 230020 建会话 uid=%d session=%s section=%d type=%d",
			uid, sess.SessionID, config.GuildGvgBattleSectionID, storage.BattleTypeGuildGvg)
		return gvgChoiceSectionS2C(uid, errOK, config.GuildGvgBattleSectionID)
	}
	h.store.ClearMOHSessionForNonMOHEntry(uid, "230020_guild_gvg")
	return gvgChoiceSectionS2C(uid, code, target)
}

// gvgShadowFleetByUID 按守军 uid 找影子据点。
func gvgShadowFleetByUID(st *model.GuildGvgState, uid int32) *model.GuildGvgBattleship {
	if st == nil {
		return nil
	}
	for _, fleet := range st.ShadowFleets {
		if fleet != nil && fleet.UID == uid {
			return fleet
		}
	}
	return nil
}

// handleGvgSettle 对应 230030 GuildGvgSettleAccounts（req isQuit:1）。
//
// S2C: 1 err / 2 isQuit / 3 reward rep / 4 damageInfo rep DEMAGEINFO /
// 5 enemyDamageInfo rep / 6 win1 / 7 win2 / 8 score。
//
// Batch 6B Wave2（solo）：
//   - isQuit=true 业务零副作用（不扣次数、不扣据点血量、不发奖），但必须收口
//     本局：认领会话 + 清 6019 结果/伤害遥测 + 清 PendingAttack；
//   - 读取 6019 记录的本场结果与 6021 遥测伤害，按 pos<=4/>4 对称下发；
//   - 6019 结果必须与本次认领会话的 PlaySessionID 一致，跨局残留整条丢弃；
//   - win1/win2 取一队/二队存活快照（退化时 win1=win、win2=false 并打日志）；
//   - score=胜?4002(10000):0，累加 Score/SeasonScore，MyAttackNum++；
//   - 奖励严格取 4007/4008/4009：胜 1080×5、平 1080×3、负 1 条 0 数量占位
//     （占位只用于客户端 RewardData[1].count，绝不写入背包）；
//   - 扣减 ShadowFleets[pos].Blood 并追加 BattleLogs，供 230010/230014/230011。
func (h *GuildHandler) handleGvgSettle(uid int32, body []byte) []byte {
	f, err := pb.ParseFields(body)
	isQuit := false
	if err == nil {
		isQuit = f.Bool(1)
	}
	if isQuit {
		// Batch 6B Wave2 round1：撤退业务上零副作用（不扣次数、不扣据点血量、
		// 不发奖/积分、不写 BattleLogs），但必须收口本局未完成状态，否则随后
		// 再发 230030(isQuit=false) 仍能完整结算同一局：
		//   - 认领（置 Settled）本次 GVG 战斗会话，阻断重放；
		//   - 清 6019 结果与伤害遥测；
		//   - 清 GuildGvgState.PendingAttack。
		if sess, ok := h.store.GetActiveBattleSessionByUID(uid); ok && sess != nil &&
			sess.SectionID == config.GuildGvgBattleSectionID &&
			sess.BattleType == storage.BattleTypeGuildGvg {
			h.store.ClaimActiveBattleSessionForSettle(uid)
		}
		h.store.DiscardGvgRoundState(uid)
		h.store.GuildTx(func(gw *storage.GuildWorld) {
			if g := gw.GuildOf(uid); g != nil && g.Gvg != nil {
				g.Gvg.PendingAttack = nil
			}
		})
		return h.gvgSettleResponse(uid, true, errOK, nil, nil, nil, false, false, 0)
	}

	sess, hasSess := h.store.GetActiveBattleSessionByUID(uid)
	if !hasSess || sess == nil || sess.SectionID != config.GuildGvgBattleSectionID || sess.BattleType != storage.BattleTypeGuildGvg {
		log.Printf("[GUILDGVG] 230030 拒绝 uid=%d：无有效 GVG 战斗会话", uid)
		return h.gvgSettleResponse(uid, false, errOperationNotAllow, nil, nil, nil, false, false, 0)
	}
	sectionID, sessionID, claimed, alreadySettled := h.store.ClaimActiveBattleSessionForSettle(uid)
	if !claimed || sectionID != config.GuildGvgBattleSectionID || alreadySettled {
		log.Printf("[GUILDGVG] 230030 拒绝 uid=%d：会话已结算或无会话 section=%d claimed=%v already=%v",
			uid, sectionID, claimed, alreadySettled)
		return h.gvgSettleResponse(uid, false, errOperationNotAllow, nil, nil, nil, false, false, 0)
	}

	records := h.store.ConsumeBattleDamageRecords(uid, config.GuildGvgBattleSectionID)
	result, hasResult := h.store.ConsumeGvgBattleResult(uid)
	if hasResult && result.BattleID != config.GuildGvgBattleSectionID {
		log.Printf("[GUILDGVG] 230030 丢弃不匹配结果 uid=%d battle=%d want=%d", uid, result.BattleID, config.GuildGvgBattleSectionID)
		result = model.GvgBattleResult{}
		hasResult = false
	}
	if hasResult && !gvgResultBelongsToSession(result, sessionID) {
		// 局次绑定：每场 GVG 的 BattleID 恒为 23999998，只有 PlaySessionID
		// 能区分「本局 6019」与上一局残留。不匹配时连伤害遥测一起丢弃，
		// 绝不用上一局的遥测去扣本局据点血量。
		log.Printf("[GUILDGVG] 230030 丢弃跨局结果 uid=%d result_session=%s settle_session=%s",
			uid, result.PlaySessionID, sessionID)
		result = model.GvgBattleResult{}
		hasResult = false
		records = nil
	}
	win := hasResult && result.Win
	draw := hasResult && result.Draw

	now := guildNow()
	var code int32 = errOK
	var damageInfo, enemyDamageInfo []*pb.DemageInfo
	var win1, win2 bool
	var score int32
	var fleetBlood int32
	h.store.GuildTx(func(gw *storage.GuildWorld) {
		g := gw.GuildOf(uid)
		if g == nil {
			code = errNotInGuild
			return
		}
		st := ensureGvg(g, now)
		if !st.SoloMode || st.ShadowGuild == nil {
			code = errOperationNotAllow
			return
		}
		pa := st.PendingAttack
		if pa == nil {
			log.Printf("[GUILDGVG] 230030 拒绝 uid=%d：无 PendingAttack", uid)
			code = errOperationNotAllow
			return
		}
		if pa.ExpireAt > 0 && pa.ExpireAt < now && !hasResult {
			log.Printf("[GUILDGVG] 230030 拒绝 uid=%d：进攻意图过期且无战斗结果", uid)
			code = errOperationNotAllow
			return
		}
		fleet := st.ShadowFleets[pa.FleetPos]
		if fleet == nil {
			code = errOperationNotAllow
			return
		}
		if st.ShadowSquads[pa.TargetUID] == nil {
			code = errOperationNotAllow
			return
		}

		dealt := gvgSettleDamageDealt(records)
		if dealt < 0 {
			dealt = 0
		}
		if dealt > int64(fleet.Blood) {
			dealt = int64(fleet.Blood)
		}
		fleet.Blood -= int32(dealt)
		fleetBlood = fleet.Blood
		st.MyAttackNum++

		if win {
			score = config.GuildGvgWinScore
			st.Score += score
			st.SeasonScore += score
			st.PendingRoundReward = config.GuildGvgBattleRewardCount(true, false)
			st.RoundRewardDelivered = false
			st.RoundRewardDeliveredRound = 0
		} else if draw {
			st.PendingRoundReward = config.GuildGvgBattleRewardCount(false, true)
			st.RoundRewardDelivered = false
			st.RoundRewardDeliveredRound = 0
		}

		if hasResult {
			win1 = result.Team1Alive
			win2 = result.Team2Alive
			if win && !win1 && !win2 {
				win1 = true
				log.Printf("[GUILDGVG] 230030 uid=%d 结果缺存活快照，退化为 win1=true/win2=false", uid)
			} else if !win2 {
				log.Printf("[GUILDGVG] 230030 uid=%d 二队未参战/无存活快照，按退化口径 win2=false", uid)
			}
		} else if win {
			win1 = true
			log.Printf("[GUILDGVG] 230030 uid=%d 无 6019 结果但判胜，退化为 win1=true/win2=false", uid)
		}

		winType := int32(pb.GuildGvgBattleWinEnum_GuildGvgBattleWinEnum_Fail)
		if win {
			winType = int32(pb.GuildGvgBattleWinEnum_GuildGvgBattleWinEnum_Win)
		} else if draw {
			winType = int32(pb.GuildGvgBattleWinEnum_GuildGvgBattleWinEnum_Error)
		}
		battle1, battle2 := int32(0), int32(0)
		if win1 {
			battle1 = 1
		}
		if win2 {
			battle2 = 1
		}
		rounds := pa.Round
		if rounds <= 0 {
			rounds = gvgCurrentRoundID(now)
		}
		st.BattleLogs = append(st.BattleLogs, &model.GuildGvgBattleLog{
			WinType:        winType,
			SeasonID:       st.SeasonID,
			Rounds:         rounds,
			Guild1:         g.Name,
			Guild2:         st.ShadowGuild.Name,
			Time:           now,
			Battle1:        battle1,
			Battle2:        battle2,
			AttackOrDefend: 1,
			MyUID:          uid,
			EnemyUID:       pa.TargetUID,
		})
		st.Rank = 1
		st.PendingAttack = nil

		damageInfo = gvgDamageInfo(records, 1)
		enemyDamageInfo = gvgDamageInfo(records, 2)
		log.Printf("[GUILDGVG] 230030 solo uid=%d target=%d fleet=%d win=%v draw=%v score=%d attack=%d fleetHP=%d dmg=%d enemyDmg=%d",
			uid, pa.TargetUID, pa.FleetPos, win, draw, score, st.MyAttackNum, fleetBlood, len(damageInfo), len(enemyDamageInfo))
	})
	if code != errOK {
		return h.gvgSettleResponse(uid, false, code, nil, nil, nil, false, false, 0)
	}

	rewards := gvgBattleRewards(win, draw)
	if win || draw {
		grant := make([]*pb.Reward, 0, len(rewards))
		for _, r := range rewards {
			if r != nil && r.GetDefId() > 0 && r.GetCount() > 0 {
				grant = append(grant, r)
			}
		}
		if len(grant) > 0 {
			h.store.GrantRoutedRewards(uid, config.GetConfigManager(), grant)
		}
	}
	return h.gvgSettleResponse(uid, false, errOK, rewards, damageInfo, enemyDamageInfo, win1, win2, score)
}

// gvgResultBelongsToSession 判断 6019 记录的结果是否属于本次 230030 认领的
// 游玩实例。PlaySessionID 为空的旧结果（老版本/测试夹具）按兼容口径放行；
// 只有双方都有值且不一致才判定为跨局脏数据。
func gvgResultBelongsToSession(result model.GvgBattleResult, sessionID string) bool {
	if result.PlaySessionID == "" || sessionID == "" {
		return true
	}
	return result.PlaySessionID == sessionID
}

// gvgSettleResponse 统一编码 230030 S2C（含 isQuit 短路/错误路径）。
func (h *GuildHandler) gvgSettleResponse(uid int32, isQuit bool, code int32, rewards []*pb.Reward, damage, enemyDamage []*pb.DemageInfo, win1, win2 bool, score int32) []byte {
	if code == errOK && isQuit {
		var check int32 = errOK
		h.store.GuildRead(func(w *storage.GuildWorld) {
			if w.GuildOf(uid) == nil {
				check = errNotInGuild
			}
		})
		code = check
	}
	b := pb.NewWireBuf(256)
	b.Varint(1, int64(code))
	b.Bool(2, isQuit)
	for _, r := range rewards {
		if r == nil {
			continue
		}
		b.Msg(3, pb.MarshalReward(&pb.RewardWire{DefID: r.GetDefId(), Count: r.GetCount()}))
	}
	for _, d := range damage {
		if d == nil {
			continue
		}
		if raw, err := proto.Marshal(d); err == nil {
			b.Msg(4, raw)
		}
	}
	for _, d := range enemyDamage {
		if d == nil {
			continue
		}
		if raw, err := proto.Marshal(d); err == nil {
			b.Msg(5, raw)
		}
	}
	b.Bool(6, win1)
	b.Bool(7, win2)
	b.Varint(8, int64(score))
	return b.Bytes()
}
