package storage

import (
	"fmt"
	"time"

	"server/model"
)

// GetPlayerSupportGirls returns the support AG inventory of a player.
//
// 返回值是 SupportagData_Xls 主键语义（不是 GUID），showId 取自
// SupportagData_Xls.showAG，必须命中 ShowagData_Xls，客户端才能解析 showAgXls。
func (s *Store) GetPlayerSupportGirls(uid int32) []*model.SupportGirl {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.playerSupportGirls[uid]
}

// GetPlayerFormations returns formations of a player
func (s *Store) GetPlayerFormations(uid int32) []*model.Formation {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.playerFormations[uid]
}

// GetPlayerDIYGroups returns DIY groups of a player
func (s *Store) GetPlayerDIYGroups(uid int32) []*model.DIYGroup {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.playerDIYGroups[uid]
}

// AddPlayerFormation 追加一个编队（测试/后续编队编辑复用）。
func (s *Store) AddPlayerFormation(uid int32, f *model.Formation) {
	if f == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.playerFormations[uid] = append(s.playerFormations[uid], f)
	s.savePlayerLocked(uid)
}

// SetDefaultFormation sets the player's active default formation squadId
func (s *Store) SetDefaultFormation(uid int32, squadID int32) error {
	if squadID <= 0 {
		return fmt.Errorf("invalid default formation squadID %d", squadID)
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	p, ok := s.players[uid]
	if !ok || p == nil {
		return fmt.Errorf("player %d not found", uid)
	}
	p.DefaultFormation = squadID
	p.UpdatedAt = time.Now().Unix()
	s.savePlayerLocked(uid)
	return nil
}

// AddPlayerDIYGroup 追加一个主界面看板配置（测试/后续编辑复用）。
func (s *Store) AddPlayerDIYGroup(uid int32, g *model.DIYGroup) {
	if g == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.playerDIYGroups[uid] = append(s.playerDIYGroups[uid], g)
	s.savePlayerLocked(uid)
}
