package network

import (
	"log"
	"strconv"

	"google.golang.org/protobuf/proto"

	"server/combat"
	"server/config"
	"server/game"
	"server/model"
	"server/pb"
	"server/storage"
)

func rogueSectionContentForPlayer(store *storage.Store, uid, sectionID, bType int32) (sectionContent, bool) {
	if bType != battleTypeRogue || store == nil {
		return sectionContent{}, false
	}
	cfgMgr := config.GetConfigManager()
	if cfgMgr == nil {
		return sectionContent{}, false
	}
	cs, ok := store.CombatSnapshot(uid)
	if !ok || cs == nil || cs.Rogue == nil {
		return sectionContent{}, false
	}
	evID, battleID, ok := game.RogueActiveBattleEventID(cfgMgr, cs.Rogue)
	if !ok || evID != sectionID || battleID <= 0 {
		return sectionContent{}, false
	}
	allWawe := int32(1)
	if b, okB := cfgMgr.GetBattle(battleID); okB && b != nil && len(b.EnemyWave) > 0 {
		allWawe = int32(len(b.EnemyWave))
	}
	log.Printf("[TCP] EnterSection content from RogueeventData: uid=%d event=%d battleId=%d allWawe=%d",
		uid, sectionID, battleID, allWawe)
	return sectionContent{
		curXY:          0,
		points:         nil,
		xys:            nil,
		allWawe:        allWawe,
		currentEventID: 0,
		battleID:       strconv.Itoa(int(battleID)),
		fromConfig:     true,
	}, true
}

// filterAndApplyRogueSquadHP 按 RogueState.Ags 过滤掉已阵亡战姬（HP==0），并将存活战姬残血百分比注入 6001 快照。
func filterAndApplyRogueSquadHP(store *storage.Store, uid int32, snap *combat.SquadInput, squad *pb.BattleSquad) (*combat.SquadInput, *pb.BattleSquad) {
	if store == nil || snap == nil || squad == nil {
		return snap, squad
	}
	cs, ok := store.CombatSnapshot(uid)
	if !ok || cs == nil || cs.Rogue == nil || len(cs.Rogue.Ags) == 0 {
		return snap, squad
	}
	hpByAG := make(map[int32]int32, len(cs.Rogue.Ags))
	for _, a := range cs.Rogue.Ags {
		if a != nil {
			hpByAG[a.AgID] = a.HP
		}
	}
	filteredUnits := make([]*combat.SquadUnitInput, 0, len(snap.Units))
	filteredAGs := make([]*pb.BattleArmorGirl, 0, len(squad.GetArmorGirls()))
	for i, ag := range squad.GetArmorGirls() {
		if ag == nil {
			continue
		}
		guid := ag.GetBase().GetId()
		bag := ag.GetAg()
		if pct, recorded := hpByAG[guid]; recorded {
			if pct <= 0 {
				continue
			}
			if pct < 100 && bag != nil && bag.GetMaxhp() > 0 {
				newHP := int32((int64(bag.GetMaxhp())*int64(pct) + 99) / 100)
				if newHP < 1 {
					newHP = 1
				}
				if newHP > bag.GetMaxhp() {
					newHP = bag.GetMaxhp()
				}
				bag.Hp = proto.Int32(newHP)
			}
		}
		filteredAGs = append(filteredAGs, ag)
		if i < len(snap.Units) && snap.Units[i] != nil {
			u := *snap.Units[i]
			if bag != nil {
				u.HP = bag.GetHp()
			}
			filteredUnits = append(filteredUnits, &u)
		}
	}
	if len(filteredAGs) == 0 || len(filteredUnits) == 0 {
		return nil, nil
	}
	snap.Units = filteredUnits
	squad.ArmorGirls = filteredAGs
	return snap, squad
}

func installRogueModifiersForBattleStart(store *storage.Store, uid int32, engine *combat.CombatEngine) {
	if store == nil || engine == nil {
		return
	}
	cs, ok := store.CombatSnapshot(uid)
	if !ok || cs == nil || cs.Rogue == nil {
		return
	}
	r := cs.Rogue
	bless := make([]combat.RogueBlessInput, 0, len(r.BlessList))
	for _, id := range r.BlessList {
		t := int32(0)
		if r.BlessTypes != nil {
			t = r.BlessTypes[id]
		}
		bless = append(bless, combat.RogueBlessInput{ID: id, Tier: t})
	}
	hpByAG := make(map[int32]int32, len(r.Ags))
	for _, a := range r.Ags {
		if a != nil {
			hpByAG[a.AgID] = a.HP
		}
	}
	combat.InstallRogueCombatModifiers(engine, bless, r.RunCores, hpByAG)
}

func recordRogueBattleEndOutcome(store *storage.Store, uid, eventID, battleID int32, isWin bool, engine *combat.CombatEngine) {
	if store == nil || engine == nil {
		return
	}
	hpMap := combat.CollectRoguePostBattleHPs(engine)
	ags := make([]*model.RogueAGHP, 0, len(hpMap))
	for agID, hp := range hpMap {
		ags = append(ags, &model.RogueAGHP{AgID: agID, HP: hp})
	}
	if err := store.RogueRecordBattleOutcome(uid, &model.RogueBattleOutcome{
		EventID:  eventID,
		BattleID: battleID,
		IsWin:    isWin,
		Ags:      ags,
		Damage:   engine.CollectDamageRecords(),
	}); err != nil {
		log.Printf("[TCP] RogueRecordBattleOutcome failed uid=%d event=%d battle=%d: %v", uid, eventID, battleID, err)
	}
}
