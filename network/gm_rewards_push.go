package network

import (
	"fmt"
	"log"
	"net"
	"sort"
	"time"

	"google.golang.org/protobuf/proto"

	"server/game"
	"server/model"
	"server/pb"
	"server/storage"
)

type gmRewardDelivery struct {
	uid          int32
	token        string
	revision     uint64
	unlocks      storage.GMRewardUnlockDelta
	supportIDs   []int32
	furnitureRev uint64
}

type gmPushOutcome struct {
	sent      bool
	skipped   bool
	failed    bool
	frames    int
	protocols []int32
}

func (s *TCPServer) pushGMRewards(conn net.Conn, state *tcpConnState) bool {
	outcome := s.pushGMRewardsOutcome(conn, state)
	return outcome.sent && !outcome.failed
}

func (s *TCPServer) pushGMRewardsOutcome(conn net.Conn, state *tcpConnState) gmPushOutcome {
	if s == nil || s.store == nil || conn == nil || state == nil ||
		state.uid <= 0 || state.token == "" ||
		!gmTCPIdentityValid(s.store, state) ||
		!s.store.LoginInfoServed(state.uid) {
		return gmPushOutcome{skipped: true}
	}
	delivered := state.gmRewardDelivery
	if delivered.uid != state.uid || delivered.token != state.token {
		delivered = gmRewardDelivery{uid: state.uid, token: state.token}
	}
	revision := s.store.GMRewardRevision(state.uid)
	if revision == 0 {
		state.gmRewardDelivery = delivered
		return gmPushOutcome{skipped: true}
	}
	current := s.store.GMRewardUnlockSnapshot(state.uid)
	outcome := gmPushOutcome{}

	if revision > delivered.revision {
		payload, builtRevision, unlocks, err := buildGMRewardsPlayerChange(
			s.store, state.uid, delivered.revision, delivered.unlocks,
		)
		if err != nil {
			log.Printf("[GM] build reward sync failed uid=%d revision=%d: %v", state.uid, revision, err)
			outcome.failed = true
			state.gmRewardDelivery = delivered
			return outcome
		}
		if len(payload) > 0 {
			if !writeGMWireFrame(conn, state, pb.CmdPlayerChangeInfo, payload, &outcome) {
				state.gmRewardDelivery = delivered
				return outcome
			}
			delivered.revision = builtRevision
			delivered.unlocks = unlocks
		}
	}

	supportIDs := gmUndeliveredIDs(current.SupportGirlIDs, delivered.supportIDs)
	if len(supportIDs) > 0 {
		supports := s.store.GMSupportGirlsByIDs(state.uid, supportIDs)
		if body := marshalSupportArmorGirlPush(supports); len(body) > 0 {
			if !writeGMWireFrame(conn, state, int32(pb.CmdEnum_CmdEnum_SupportArmorGirlPush), body, &outcome) {
				state.gmRewardDelivery = delivered
				return outcome
			}
			delivered.supportIDs = mergeGMIDs(delivered.supportIDs, supportIDs)
		}
	}

	if current.FurnitureRev > delivered.furnitureRev && s.homeHandler != nil {
		body := s.homeHandler.HandleGetHomeInfo(state.uid)
		if len(body) > 0 {
			if !writeGMWireFrame(conn, state, int32(pb.Cmd_GetHomeInfo), body, &outcome) {
				state.gmRewardDelivery = delivered
				return outcome
			}
			delivered.furnitureRev = current.FurnitureRev
		}
	}

	state.gmRewardDelivery = delivered
	outcome.skipped = !outcome.sent && !outcome.failed
	if outcome.sent {
		log.Printf(
			"[GM] pushed live reward sync uid=%d revision=%d frames=%d protocols=%v",
			state.uid, revision, outcome.frames, outcome.protocols,
		)
	}
	return outcome
}

func writeGMWireFrame(conn net.Conn, state *tcpConnState, msgID int32, body []byte, outcome *gmPushOutcome) bool {
	if conn == nil || len(body) == 0 || outcome == nil {
		return false
	}
	outcome.protocols = append(outcome.protocols, msgID)
	written, err := writeTCPPacket(conn, state, msgID, body)
	if err != nil {
		outcome.failed = true
		log.Printf("[GM] live push write failed cmd=%d written=%d err=%v", msgID, written, err)
		return false
	}
	outcome.sent = true
	outcome.frames++
	return true
}

func mergeGMIDs(dst, src []int32) []int32 {
	seen := make(map[int32]struct{}, len(dst)+len(src))
	for _, id := range dst {
		if id > 0 {
			seen[id] = struct{}{}
		}
	}
	for _, id := range src {
		if id > 0 {
			seen[id] = struct{}{}
		}
	}
	out := make([]int32, 0, len(seen))
	for id := range seen {
		out = append(out, id)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func (g *HTTPGateway) appendGMRewardsPush(call *httpCall) {
	if g == nil || g.store == nil || call == nil || call.req == nil || call.req.Token == "" {
		return
	}
	switch pb.CmdEnum(call.req.MsgID) {
	case pb.Cmd_PlayerLogin, pb.Cmd_PlayerRegist, pb.Cmd_PlayerLoginGetInfo:
		return
	}
	uid, ok := g.store.GetPlayerByToken(call.req.Token)
	if !ok || uid <= 0 ||
		!g.store.GMHasCurrentPlayerToken(uid, call.req.Token) ||
		!g.store.LoginInfoServed(uid) {
		return
	}
	revision := g.store.GMRewardRevision(uid)
	if revision == 0 {
		return
	}
	delivered := gmRewardDelivery{uid: uid, token: call.req.Token}
	if stored, ok := g.gmRewardDeliveries.Load(uid); ok {
		previous := stored.(gmRewardDelivery)
		if previous.token == call.req.Token {
			delivered = previous
		}
	}
	current := g.store.GMRewardUnlockSnapshot(uid)
	next := delivered
	frames := 0

	if revision > delivered.revision {
		payload, builtRevision, unlocks, err := buildGMRewardsPlayerChange(
			g.store, uid, delivered.revision, delivered.unlocks,
		)
		if err != nil {
			log.Printf("[GM] build HTTP reward sync failed uid=%d revision=%d: %v", uid, revision, err)
			return
		}
		if len(payload) > 0 {
			appendGMHTTPFrame(call, pb.CmdPlayerChangeInfo, payload)
			next.revision = builtRevision
			next.unlocks = unlocks
			frames++
		}
	}

	supportIDs := gmUndeliveredIDs(current.SupportGirlIDs, delivered.supportIDs)
	if len(supportIDs) > 0 {
		supports := g.store.GMSupportGirlsByIDs(uid, supportIDs)
		if body := marshalSupportArmorGirlPush(supports); len(body) > 0 {
			appendGMHTTPFrame(call, int32(pb.CmdEnum_CmdEnum_SupportArmorGirlPush), body)
			frames++
			next.supportIDs = mergeGMIDs(delivered.supportIDs, supportIDs)
		}
	}

	if current.FurnitureRev > delivered.furnitureRev && g.homeHandler != nil {
		if body := g.homeHandler.HandleGetHomeInfo(uid); len(body) > 0 {
			appendGMHTTPFrame(call, int32(pb.Cmd_GetHomeInfo), body)
			next.furnitureRev = current.FurnitureRev
			frames++
		}
	}

	if frames > 0 {
		call.gmRewardsDelivery = &next
	}
}

func appendGMHTTPFrame(call *httpCall, msgID int32, body []byte) {
	if call == nil || len(body) == 0 {
		return
	}
	if call.trailingPushes == nil {
		call.trailingPushes = &pb.PushMsg2Client{PushBodys: []*pb.PushBody{}}
	}
	call.trailingPushes.PushBodys = append(call.trailingPushes.PushBodys, &pb.PushBody{
		Header:    proto.Int32(msgID),
		BodyBytes: body,
	})
}

func (g *HTTPGateway) markGMRewardsDelivered(call *httpCall) {
	if g == nil || call == nil || call.gmRewardsDelivery == nil {
		return
	}
	delivery := *call.gmRewardsDelivery
	g.gmRewardDeliveries.Store(delivery.uid, delivery)
}

func buildGMRewardsPlayerChange(
	store *storage.Store,
	uid int32,
	afterRevision uint64,
	deliveredUnlocks storage.GMRewardUnlockDelta,
) ([]byte, uint64, storage.GMRewardUnlockDelta, error) {
	if store == nil || uid <= 0 {
		return nil, 0, storage.GMRewardUnlockDelta{}, fmt.Errorf("invalid GM reward sync target uid=%d", uid)
	}
	revision := store.GMRewardRevision(uid)
	if revision == 0 || revision <= afterRevision {
		return nil, revision, storage.GMRewardUnlockDelta{}, nil
	}

	pc := &pb.PlayerChangeInfo{}
	appendGMCurrentCurrency(pc, store, uid)
	appendGMCurrentItems(pc, store, uid)
	appendGMCurrentArmorGirls(pc, store, uid)
	appendGMDeltaEquips(pc, store, uid, afterRevision, revision)
	currentUnlocks := appendGMUnlockDeltas(pc, store, uid, deliveredUnlocks)

	payload, err := pb.MarshalPlayerChangeInfo(pc)
	if err != nil {
		return nil, revision, storage.GMRewardUnlockDelta{}, err
	}
	if len(pc.Handbook) > 0 {
		if statBytes := marshalPlayerStatDeltaBytes(nil, store.PlayerStatMap(uid)); len(statBytes) > 0 {
			payload = append(payload, statBytes...)
		}
	}
	return payload, revision, currentUnlocks, nil
}

func appendGMCurrentCurrency(pc *pb.PlayerChangeInfo, store *storage.Store, uid int32) {
	curr, ok := snapshotFullCurrency(store, uid)
	if !ok {
		return
	}
	updateTime := pb.NextSyncUpdateTimeMS()
	seen := make(map[int32]struct{})
	add := func(id int32, count int64) {
		if id <= 0 || !pb.AllowedCurrencyID(id) {
			return
		}
		if _, exists := seen[id]; exists {
			return
		}
		seen[id] = struct{}{}
		pc.Currency = append(pc.Currency, pb.PlayerChangeReward{
			DefID: id, Count: int32(count), UpdateTime: updateTime,
		})
	}
	add(pb.CoinGold, curr.Gold)
	add(pb.CoinDiamond, int64(curr.Diamond))
	add(pb.CoinVDiamond, int64(curr.VDiamond))
	add(pb.CoinStrength, int64(curr.Power))
	add(pb.CoinTicket, int64(curr.Ticket))
	add(pb.CoinTrainingExp, int64(curr.TrainExp))
	add(pb.CoinResearchTicket, int64(curr.ResearchTicket))
	add(pb.CoinWeeklyBossSample, int64(curr.Sample1072))
	add(pb.CoinSkipTicket, int64(curr.SkipTicket1603))
	add(pb.CoinSpecialTicket, int64(curr.SpecialTicket))
	add(pb.CoinAgRecruitBook, int64(curr.AgRecruitBook))
	add(pb.CoinPassExp, int64(curr.PassExp))
	for _, id := range pb.ExtraCurrencyIDs {
		add(id, int64(curr.Extra[id]))
	}
	if _, powerTime, ok := store.PowerSnapshot(uid); ok {
		pc.Power = game.BuildPowerInfo(curr.Power, powerTime)
	}
	if level, curExp, maxExp, ok := store.PlayerLevelExpSnapshot(uid); ok {
		pc.LevelInfo = &pb.LevelExp{
			Level: proto.Int32(level), CurExp: proto.Int32(curExp), MaxExp: proto.Int32(maxExp),
		}
	}
}

func appendGMCurrentItems(pc *pb.PlayerChangeInfo, store *storage.Store, uid int32) {
	items, ok := store.PlayerItemSnapshot(uid)
	if !ok {
		return
	}
	byID := make(map[int32]pb.PlayerChangeItem, len(items))
	for _, item := range items {
		if item == nil || item.ID <= 0 || item.Count <= 0 {
			continue
		}
		updateTime := item.UpdateTime
		if updateTime == "" {
			updateTime = pb.NextSyncUpdateTimeMS()
		}
		byID[item.ID] = pb.PlayerChangeItem{
			ID: item.ID, Count: item.Count, UpdateTime: updateTime,
		}
	}
	for _, id := range store.GMRewardTrackedItemIDs(uid) {
		if _, exists := byID[id]; !exists {
			byID[id] = pb.PlayerChangeItem{
				ID: id, Count: 0, UpdateTime: pb.NextSyncUpdateTimeMS(),
			}
		}
	}
	ids := make([]int32, 0, len(byID))
	for id := range byID {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		pc.Items = append(pc.Items, byID[id])
	}
}

func appendGMCurrentArmorGirls(pc *pb.PlayerChangeInfo, store *storage.Store, uid int32) {
	signatures := store.ArmorGirlSignatures(uid)
	guids := make([]int32, 0, len(signatures))
	for guid := range signatures {
		if guid > 0 {
			guids = append(guids, guid)
		}
	}
	sort.Slice(guids, func(i, j int) bool { return guids[i] < guids[j] })
	for _, guid := range guids {
		if info, ok := store.ArmorGirlInfoByGUID(uid, guid); ok && info != nil {
			pc.ArmorGirls = append(pc.ArmorGirls, info)
		}
	}
}

func appendGMDeltaEquips(
	pc *pb.PlayerChangeInfo,
	store *storage.Store,
	uid int32,
	afterRevision uint64,
	upToRevision uint64,
) {
	equipIDs, complete := store.GMRewardEquipDelta(uid, afterRevision, upToRevision)
	var equips []*model.PlayerEquip
	if complete {
		if len(equipIDs) == 0 {
			return
		}
		equips = store.SnapshotPlayerEquipsByIDs(uid, equipIDs)
	} else {
		equips = store.SnapshotPlayerEquips(uid)
	}
	sort.Slice(equips, func(i, j int) bool {
		if equips[i] == nil {
			return false
		}
		if equips[j] == nil {
			return true
		}
		return equips[i].ID < equips[j].ID
	})
	for _, equip := range equips {
		if equip == nil {
			continue
		}
		if out := storage.EquipToPb(equip); out != nil {
			pc.Equips = append(pc.Equips, out)
		}
	}
}

func appendGMUnlockDeltas(
	pc *pb.PlayerChangeInfo,
	store *storage.Store,
	uid int32,
	delivered storage.GMRewardUnlockDelta,
) storage.GMRewardUnlockDelta {
	current := store.GMRewardUnlockSnapshot(uid)
	for _, fashionID := range gmUndeliveredIDs(current.Fashions, delivered.Fashions) {
		appendArmorGirlFashionDelta(pc, fashionID)
	}
	pc.HeadIcons = append(pc.HeadIcons, gmUndeliveredIDs(current.HeadIcons, delivered.HeadIcons)...)
	pc.HeadIconFrames = append(pc.HeadIconFrames, gmUndeliveredIDs(current.HeadFrames, delivered.HeadFrames)...)
	pc.NameCards = append(pc.NameCards, gmUndeliveredIDs(current.NameCards, delivered.NameCards)...)
	pc.CommanderBGs = append(pc.CommanderBGs, gmUndeliveredIDs(current.CommanderBGs, delivered.CommanderBGs)...)
	if balls := store.PlayerSuperCatBallsByIDs(
		uid,
		gmUndeliveredIDs(current.SuperCatBallIDs, delivered.SuperCatBallIDs),
	); len(balls) > 0 {
		pc.SuperCatBalls = append(pc.SuperCatBalls, game.SuperCatBallsToWire(balls)...)
	}
	if hbIDs := gmUndeliveredIDs(current.HandbookGroupIDs, delivered.HandbookGroupIDs); len(hbIDs) > 0 {
		hbTimes := store.HandbookIDSet(uid)
		now := int32(time.Now().Unix())
		for _, gid := range hbIDs {
			t := hbTimes[gid]
			if t <= 0 {
				t = now
			}
			pc.Handbook = append(pc.Handbook, pb.PlayerChangeHandbook{ID: gid, Time: t})
		}
	}
	return current
}

func gmUndeliveredIDs(current, delivered []int32) []int32 {
	if len(current) == 0 {
		return nil
	}
	seen := make(map[int32]struct{}, len(delivered))
	for _, id := range delivered {
		seen[id] = struct{}{}
	}
	out := make([]int32, 0, len(current))
	for _, id := range current {
		if id <= 0 {
			continue
		}
		if _, ok := seen[id]; !ok {
			out = append(out, id)
		}
	}
	return out
}
