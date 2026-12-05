package storage

// 本文件是**测试夹具**用的确定性写入口（与仓库既有 *ForTest 约定一致）。
// 生产 handler/业务代码不得调用。
//
// 为什么需要：t6 起建会（17001）按原版 ItemcostData 66400001 扣 1001×100000 金币。
// 既有单测大量用 storage.NewStore() 直接给 handler 一个裸 uid（无玩家记录、
// 金币为 0），无法再建会。夹具必须显式给玩家建档并备足金币，不能反过来
// 为了测试把「校验扣费」这条业务规则削弱。

import (
	"fmt"
	"time"

	"server/model"
)

// GrantPlayerForTest 保证 uid 存在，并把等级/金币设到给定值。
// 存在则只改 Level/Gold（不覆盖其它存档字段），不存在则建一份最小玩家记录。
func (s *Store) GrantPlayerForTest(uid int32, level int32, gold int64) *model.Player {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().Unix()
	p := s.players[uid]
	if p == nil {
		p = &model.Player{
			UID:         uid,
			AccountID:   fmt.Sprintf("test_acct_%d", uid),
			Name:        fmt.Sprintf("测试%d", uid),
			Level:       level,
			MaxExp:      400,
			Power:       90,
			Gold:        gold,
			Diamond:     1000,
			Icon:        4001,
			HeadFrame:   2000,
			NameCard:    8001,
			CommanderBG: 9001,
			ServerID:    1,
			CreatedAt:   now,
			UpdatedAt:   now,
			// 资料族已拥有列表（与建号种子一致，见 store_player.go）。
			OwnNameCards:    []int32{8001},
			OwnCommanderBGs: []int32{9001, 9003},
			HeadIcons:       []int32{4001},
			HeadIconFrames:  []int32{2000},
			ShowIDs:         []int32{10000001},
		}
		s.players[uid] = p
		s.playerByAccount[p.AccountID] = uid
	} else {
		p.Level = level
		p.Gold = gold
	}
	s.savePlayerLocked(uid)
	return p
}

// ClearProfileOwnedForTest 把资料族四份「已拥有列表」置 nil，模拟**旧存档缺键**。
// 仅测试夹具使用：配合 Save()+NewStore().Load() 验证载入期补齐（t6）。
func (s *Store) ClearProfileOwnedForTest(uid int32) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.players[uid]
	if p == nil {
		return false
	}
	p.OwnNameCards = nil
	p.OwnCommanderBGs = nil
	p.HeadIcons = nil
	p.HeadIconFrames = nil
	s.savePlayerLocked(uid)
	return true
}
