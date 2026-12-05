package storage

import (
	"fmt"
	"time"
)

// 支援偏好持久化（6031 SetSupportAuto，t76 T1）。
//
// 客户端语义（t75 §1）：Squad.supportType 0=关闭/1=火力/2=浮空/3=设备；
// Squad.supportEnergy 0=永不自发/1=达标即放/2=满能量才放。按账号全局存一份
// （面板是全局配置非按编队；实机证伪再拆）。零值=关闭/永不，老快照缺键
// 即默认关闭，向后兼容。
//
// 下发侧（t76 修正 t75 处方，t80 勘误：6003 MapEvent_S2C 无 squad 字段，仅 6001/6021）：6001/6021 的 squad 是 BattleSquad，
// supportType=3/supportEnergy=4 双树本来就有（ChatAndBattle.proto），
// SquadFormation 不动。详见 buildSquad 填充点。

// SupportTypeRange / SupportEnergyRange 为客户端合法档位（越界钳制）。
const (
	MaxSupportType   = 3
	MaxSupportEnergy = 2
)

// ClampSupportPrefs 将越界偏好钳制到合法档位（客户端只发 0-3/0-2，
// 防篡改包写坏档位；钳制不断连）。
func ClampSupportPrefs(supportType, supportEnergy int32) (int32, int32) {
	if supportType < 0 || supportType > MaxSupportType {
		supportType = 0
	}
	if supportEnergy < 0 || supportEnergy > MaxSupportEnergy {
		supportEnergy = 0
	}
	return supportType, supportEnergy
}

// GetSupportPrefs 读取账号支援偏好（缺玩家返回 0,0）。
func (s *Store) GetSupportPrefs(uid int32) (supportType, supportEnergy int32) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p, ok := s.players[uid]
	if !ok || p == nil {
		return 0, 0
	}
	return p.SupportType, p.SupportEnergy
}

// GetSupportAuto 实现 game.SquadDataSource，返回账号自动支援配置 (supportType, supportEnergy)。
func (s *Store) GetSupportAuto(uid int32) (supportType, supportEnergy int32) {
	return s.GetSupportPrefs(uid)
}

// SetSupportPrefs 写入账号支援偏好（6031）。
func (s *Store) SetSupportPrefs(uid int32, supportType, supportEnergy int32) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.players[uid]
	if !ok || p == nil {
		return fmt.Errorf("player %d not found", uid)
	}
	supportType, supportEnergy = ClampSupportPrefs(supportType, supportEnergy)
	p.SupportType = supportType
	p.SupportEnergy = supportEnergy
	p.UpdatedAt = time.Now().Unix()
	s.savePlayerLocked(uid)
	return nil
}
