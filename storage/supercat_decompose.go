package storage

import (
	"errors"

	"server/model"
	"server/pb"
)

// 4059 分解的存储层失败原因（handler 一律回 errorCode=SysError，客户端只认成败）。
var (
	ErrDecomposeEmpty    = errors.New("decompose: empty id list")
	ErrDecomposeNotFound = errors.New("decompose: cat ball not found")
	ErrDecomposeDup      = errors.New("decompose: duplicated id")
	ErrDecomposeWorn     = errors.New("decompose: cat ball is worn")
	ErrDecomposeLocked   = errors.New("decompose: cat ball is locked")
)

// DecomposeSuperCatBallsFull 同 DecomposeSuperCatBalls，额外返回本次发放后的货币增量切片，供 10011 delta.Currency 使用。
func (s *Store) DecomposeSuperCatBallsFull(uid int32, ids []int32, rewards []*pb.Reward) ([]*model.SuperCatBall, []*pb.PlayerChangeReward, []*model.PlayerItem, error) {
	if len(ids) == 0 {
		return nil, nil, nil, ErrDecomposeEmpty
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	bucket := s.playerSuperCatBalls[uid]
	seen := make(map[int32]struct{}, len(ids))
	balls := make([]*model.SuperCatBall, 0, len(ids))
	for _, id := range ids {
		if id <= 0 {
			return nil, nil, nil, ErrDecomposeNotFound
		}
		if _, dup := seen[id]; dup {
			return nil, nil, nil, ErrDecomposeDup
		}
		seen[id] = struct{}{}
		scb := bucket[id]
		if scb == nil {
			return nil, nil, nil, ErrDecomposeNotFound
		}
		if scb.AgID != 0 {
			return nil, nil, nil, ErrDecomposeWorn
		}
		if scb.Lock {
			return nil, nil, nil, ErrDecomposeLocked
		}
		balls = append(balls, scb)
	}

	for _, scb := range balls {
		delete(bucket, scb.ID)
	}
	var granted []*model.PlayerItem
	var coins []*pb.PlayerChangeReward
	if len(rewards) > 0 {
		// 同锁内发放：货币走 GrantRewardsLocked 的货币分支，道具进背包；
		// 这里只有一次 saveLocked（下方），不会出现“删了没发/发了没删”。
		coins, granted = s.GrantRewardsLocked(uid, rewards)
	}
	s.savePlayerLocked(uid)

	deleted := make([]*model.SuperCatBall, 0, len(balls))
	for _, scb := range balls {
		cpy := *scb
		deleted = append(deleted, &cpy)
	}
	return deleted, coins, granted, nil
}
