package storage

import (
	"math/bits"

	"server/model"
)

const maxSectionRecommendTeams = 10

// recordSectionRecommendTeamLocked 在玩家实际胜利通关关卡后，记录本场真实出战编队快照，
// 每个 (sectionID, battleType) 最多保留最近 10 名不同玩家的真实通关阵容（不造假阵容）。
// 调用方必须已持 s.mu 写锁。
func (s *Store) recordSectionRecommendTeamLocked(uid, sectionID, battleType, squadID, starBits int32, now int64) bool {
	if uid <= 0 || sectionID <= 0 {
		return false
	}
	p := s.players[uid]
	if p == nil {
		return false
	}
	targetSquad := squadID
	if targetSquad <= 0 {
		targetSquad = p.DefaultFormation
	}
	var form *model.Formation
	for _, f := range s.playerFormations[uid] {
		if f != nil && f.SquadID == targetSquad {
			form = f
			break
		}
	}
	if form == nil {
		for _, f := range s.playerFormations[uid] {
			if f != nil && f.SquadID == p.DefaultFormation {
				form = f
				break
			}
		}
	}
	if form == nil && len(s.playerFormations[uid]) > 0 {
		form = s.playerFormations[uid][0]
	}

	agByGUID := make(map[int32]*model.ArmorGirl, len(s.playerArmorGirls[uid]))
	for _, ag := range s.playerArmorGirls[uid] {
		if ag != nil && ag.GUID > 0 {
			agByGUID[ag.GUID] = ag
		}
	}

	var agInfos []*model.RecommendAGRecord
	var teamCombat int32
	weapons := s.playerArmorGirlWeapons[uid]
	if form != nil {
		for idx, slot := range form.Slots {
			if slot == nil || slot.ArmorGirlGUID <= 0 {
				continue
			}
			ag := agByGUID[slot.ArmorGirlGUID]
			if ag == nil {
				continue
			}
			pos := slot.Position
			if pos <= 0 {
				pos = int32(idx + 1)
			}
			exclWeapon := int32(0)
			if w := weapons[ag.GUID]; w != nil && w.WeaponID > 0 {
				exclWeapon = 1
			}
			agInfos = append(agInfos, &model.RecommendAGRecord{
				TableID:    ag.TableID,
				Level:      ag.Level,
				Star:       ag.Star,
				Tech:       ag.AwakeLevel,
				ExclWeapon: exclWeapon,
				Position:   pos,
			})
			teamCombat += ag.Combat
		}
	}
	if len(agInfos) == 0 {
		return false
	}

	sectionStar := int32(bits.OnesCount32(uint32(starBits & 7)))
	rec := &model.RecommendTeamRecord{
		UID:         uid,
		BattleType:  battleType,
		SectionStar: sectionStar,
		TeamCombat:  teamCombat,
		Weight:      0,
		IsAuto:      0,
		AGInfos:     agInfos,
		Heat:        0,
		Time:        int32(now),
	}

	if s.sectionRecommendTeams == nil {
		s.sectionRecommendTeams = make(map[int32][]*model.RecommendTeamRecord)
	}
	prev := s.sectionRecommendTeams[sectionID]
	otherTypes := make([]*model.RecommendTeamRecord, 0, len(prev))
	sameType := make([]*model.RecommendTeamRecord, 0, len(prev)+1)
	for _, item := range prev {
		if item == nil {
			continue
		}
		if item.BattleType != battleType {
			otherTypes = append(otherTypes, item)
			continue
		}
		if item.UID == uid {
			continue
		}
		sameType = append(sameType, item)
	}
	sameType = append(sameType, rec)
	if len(sameType) > maxSectionRecommendTeams {
		sameType = sameType[len(sameType)-maxSectionRecommendTeams:]
	}
	merged := make([]*model.RecommendTeamRecord, 0, len(otherTypes)+len(sameType))
	merged = append(merged, otherTypes...)
	merged = append(merged, sameType...)
	s.sectionRecommendTeams[sectionID] = merged
	s.markGlobalDirtyLocked()
	return true
}

// GetSectionRecommendTeamsByType 返回指定 (sectionID, battleType) 的推荐编队列表。
// 当 battleType > 0 时按玩法类型隔离（彻底避免暗区 1..8 与猫球 1..3 撞号）；
// 对非暗区/非猫球且 sectionID > 8 的历史旧记录（BattleType==0）保留向后兼容读取。
func (s *Store) GetSectionRecommendTeamsByType(sectionID, battleType int32) []*model.RecommendTeamRecord {
	if sectionID <= 0 {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	list := s.sectionRecommendTeams[sectionID]
	if len(list) == 0 {
		return nil
	}
	allowLegacyZero := battleType > 0 && battleType != BattleTypeDarkArea && battleType != BattleTypeCatBall && sectionID > 8
	// 最新通关排在前面（逆序输出），与排行榜/推荐习惯一致。
	out := make([]*model.RecommendTeamRecord, 0, len(list))
	for i := len(list) - 1; i >= 0; i-- {
		src := list[i]
		if src == nil {
			continue
		}
		if battleType > 0 {
			if src.BattleType > 0 {
				if src.BattleType != battleType {
					continue
				}
			} else if !allowLegacyZero {
				continue
			}
		}
		cp := *src
		cp.AGInfos = make([]*model.RecommendAGRecord, 0, len(src.AGInfos))
		for _, ag := range src.AGInfos {
			if ag == nil {
				continue
			}
			agCp := *ag
			cp.AGInfos = append(cp.AGInfos, &agCp)
		}
		out = append(out, &cp)
	}
	return out
}
