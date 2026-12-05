package network

import (
	"log"
	"net"
	"strconv"
	"sync"

	"google.golang.org/protobuf/proto"

	"server/combat"
	"server/config"
	"server/game"
	"server/pb"
	"server/storage"
)

const battleTypeWorldBoss int32 = 14

type wbRelayTeam struct {
	snap  *combat.SquadInput
	squad *pb.BattleSquad
}

type wbRelaySession struct {
	teams   []*wbRelayTeam
	teamIdx int
}

var (
	wbRelayMu     sync.Mutex
	wbRelayByConn = make(map[*tcpConnState]*wbRelaySession)
)

func setWorldBossRelayTeams(state *tcpConnState, teams []*wbRelayTeam) {
	if state == nil {
		return
	}
	wbRelayMu.Lock()
	defer wbRelayMu.Unlock()
	if len(teams) == 0 {
		delete(wbRelayByConn, state)
		return
	}
	wbRelayByConn[state] = &wbRelaySession{
		teams:   teams,
		teamIdx: 0,
	}
}

func clearWorldBossRelayTeams(state *tcpConnState) {
	setWorldBossRelayTeams(state, nil)
}

// worldBossSectionContent 按 WorldbossdataData[sectionID].bossBattleId 构造 6001 进图内容。
func worldBossSectionContent(sectionID, bType int32) (sectionContent, bool) {
	if bType != battleTypeWorldBoss {
		return sectionContent{}, false
	}
	cfgMgr := config.GetConfigManager()
	if cfgMgr == nil {
		return sectionContent{}, false
	}
	boss, ok := cfgMgr.WorldBossBossByID(sectionID)
	if !ok || boss == nil || boss.BossBattleID <= 0 {
		return sectionContent{}, false
	}
	allWawe := cfgMgr.EnemyWaveCountByBattle(boss.BossBattleID)
	if allWawe <= 0 {
		allWawe = 1
	}
	log.Printf("[TCP] EnterSection content from WorldbossdataData: bossId=%d battleId=%d allWawe=%d",
		sectionID, boss.BossBattleID, allWawe)
	return sectionContent{
		curXY:          0,
		points:         nil,
		xys:            nil,
		allWawe:        allWawe,
		currentEventID: 0,
		battleID:       strconv.Itoa(int(boss.BossBattleID)),
		fromConfig:     true,
	}, true
}

// worldBossInitialSquad 从玩家存档中 220005 保存的 ActiveTeams 构造首队与 6001 预加载编队，
// 并将全部接力队缓存至连接状态。
//
// 返回值：
//   - snap        ：首队战斗引擎快照（pos=1..4）；
//   - enterSquad  ：6001 EnterSection_S2C.info.squad，在首队基础上追加第 2/3 队预加载条目（pos>=10），
//     使客户端 MapPreLoadControl.lua 进图时一次性把后续接力队的 Spine/技能/超猫球预加载入池，
//     同时因 MapRoleControl 仅遍历 1..6（MAPROLEMAX=6）且支援位占 7..9，不污染首队上场与支援槽；
//   - activeSquad ：首队纯净 BattleSquad（pos=1..4），供 state.squadPb / 6021 结算使用。
func worldBossInitialSquad(store *storage.Store, uid, sectionID int32, rejectionEnabled bool, state *tcpConnState) (*combat.SquadInput, *pb.BattleSquad, *pb.BattleSquad) {
	clearWorldBossRelayTeams(state)
	if store == nil || uid <= 0 {
		return nil, nil, nil
	}
	cs, ok := store.CombatSnapshot(uid)
	if !ok || cs == nil || cs.WorldBoss == nil {
		return nil, nil, nil
	}
	rawTeams := cs.WorldBoss.ActiveTeams
	if len(rawTeams) == 0 && len(cs.WorldBoss.LastTeam) > 0 {
		rawTeams = append(rawTeams, cs.WorldBoss.LastTeam)
	}
	if len(rawTeams) == 0 {
		return nil, nil, nil
	}

	built := make([]*wbRelayTeam, 0, len(rawTeams))
	for i, raw := range rawTeams {
		snap, sq := game.BuildWorldBossTeamSnapshot(store, uid, raw, i, rejectionEnabled)
		if snap != nil && len(snap.Units) > 0 && sq != nil && len(sq.GetArmorGirls()) > 0 {
			built = append(built, &wbRelayTeam{snap: snap, squad: sq})
		}
	}
	if len(built) == 0 {
		return nil, nil, nil
	}
	setWorldBossRelayTeams(state, built)
	return built[0].snap, mergeWorldBossPreloadSquad(built), built[0].squad
}

const worldBossPreloadPosBase int32 = 10

// mergeWorldBossPreloadSquad 构造 6001 专用 BattleSquad：
// 克隆第 1 队（保持原 pos=1..4），并把第 2/3 队未重复 showid 的战姬克隆追加到 pos=10,11,...，
// 绝不原地修改 teams[i].squad（后续 6014 接力仍使用各队自身 pos=1..4）。
func mergeWorldBossPreloadSquad(teams []*wbRelayTeam) *pb.BattleSquad {
	if len(teams) == 0 || teams[0] == nil || teams[0].squad == nil {
		return nil
	}
	if len(teams) == 1 {
		return teams[0].squad
	}
	merged, ok := proto.Clone(teams[0].squad).(*pb.BattleSquad)
	if !ok || merged == nil {
		return teams[0].squad
	}
	seenShowID := make(map[int32]bool, len(merged.GetArmorGirls())*len(teams))
	for _, bag := range merged.GetArmorGirls() {
		if bag != nil && bag.GetAg() != nil && bag.GetAg().GetShowid() != 0 {
			seenShowID[bag.GetAg().GetShowid()] = true
		}
	}
	nextPos := worldBossPreloadPosBase
	for _, team := range teams[1:] {
		if team == nil || team.squad == nil {
			continue
		}
		for _, bag := range team.squad.GetArmorGirls() {
			if bag == nil || bag.GetAg() == nil {
				continue
			}
			showID := bag.GetAg().GetShowid()
			if showID != 0 && seenShowID[showID] {
				continue
			}
			cloned, ok := proto.Clone(bag).(*pb.BattleArmorGirl)
			if !ok || cloned == nil || cloned.Ag == nil {
				continue
			}
			cloned.Ag.Pos = proto.Int32(nextPos)
			nextPos++
			if showID != 0 {
				seenShowID[showID] = true
			}
			merged.ArmorGirls = append(merged.ArmorGirls, cloned)
		}
	}
	return merged
}

// adjustWorldBossInitialPush 为 battleType==14 的首队 6014 补充我方初始波次 changeSide。
func adjustWorldBossInitialPush(state *tcpConnState, push *pb.BattleStart_S2C_Push) {
	if state == nil || push == nil || state.battleType != battleTypeWorldBoss || state.combatEngine == nil {
		return
	}
	state.combatEngine.InjectWorldBossInitialChangeSide(push)
}

// tryWorldBossRelayOnPlayerDefeat 在我方当前小队全灭时检查是否存在后续接力队：
//   - 若有下一队：发送 6020(HasResult=true) + 切换引擎我方小队（保留 Boss 残血与累计伤害遥测）+ 推 6014 接力开战，返回 true；
//   - 若无后续队伍：记录本场对 Boss 的累计伤害遥测到 store 供 220008 结算使用，返回 false 走 6021(isWin=false)。
func (s *TCPServer) tryWorldBossRelayOnPlayerDefeat(conn net.Conn, state *tcpConnState, reReq *pb.RoundEnd) bool {
	if state == nil || state.battleType != battleTypeWorldBoss || state.combatEngine == nil {
		return false
	}

	wbRelayMu.Lock()
	sess := wbRelayByConn[state]
	var next *wbRelayTeam
	var nextWave int32
	if sess != nil && sess.teamIdx+1 < len(sess.teams) {
		sess.teamIdx++
		next = sess.teams[sess.teamIdx]
		nextWave = int32(sess.teamIdx + 1)
	}
	wbRelayMu.Unlock()

	if next != nil && next.snap != nil {
		if roundEndPush, err := proto.Marshal(&pb.RoundEnd_S2C_Push{
			Round:     proto.Int32(reReq.GetRound()),
			HasResult: proto.Bool(true),
		}); err == nil {
			if _, werr := writeTCPPacket(conn, state, int32(pb.Cmd_RoundEndPush), roundEndPush); werr != nil {
				log.Printf("[TCP] WorldBoss relay RoundEndPush write failed uid=%d: %v", state.uid, werr)
			}
		}
		if state.combatEngine.SwapWorldBossPlayerTeam(next.snap) {
			state.squadSnap = next.snap
			state.squadPb = next.squad
			state.battleEnded = false
			state.lastBattleEndPush = nil
			state.roundEndSettled = false
			state.roundEndSettledRound = 0
			state.actionSkillSettled = false
			state.skillFWCastKey = ""
			state.roundSkillResponse = nil
			state.skillFWSettlementKey = ""
			state.skillFWSupportKey = ""

			if push := state.combatEngine.BuildWorldBossRelayPush(nextWave); push != nil {
				if pushBytes, merr := proto.Marshal(push); merr == nil {
					if _, werr := writeTCPPacket(conn, state, int32(pb.Cmd_BattleStartPush), pushBytes); werr != nil {
						log.Printf("[TCP] WorldBoss relay BattleStartPush write failed uid=%d: %v", state.uid, werr)
					}
					log.Printf("[TCP] WorldBoss relay team=%d/%d battle=%d section=%d",
						nextWave, len(sess.teams), state.combatEngine.BattleID, state.sectionID)
					return true
				}
			}
		}
	}

	// 全部小队均已阵亡：仍须把累计伤害遥测写入 store，保证 220008 解耦胜负后可拿到真实 hurt。
	clearWorldBossRelayTeams(state)
	var deaths int32
	for _, p := range state.combatEngine.Players {
		if p != nil && p.IsDead {
			deaths++
		}
	}
	s.store.RecordBattleChainTelemetry(
		state.uid, state.sectionID,
		state.combatEngine.TotalEnemyKills(),
		state.combatEngine.TotalBossKills(),
		deaths,
		state.combatEngine.CollectDamageRecords(),
		state.replaySettlement,
	)
	return false
}
