package storage

import (
	mathrand "math/rand"

	"server/config"
	"server/model"
	"server/pb"

	"google.golang.org/protobuf/proto"
)

// BuildRegionalExploration 根据玩家迷宫通关记录与 MazegroupData_Xls 装配 2005 RegionalExploration。
//
// 客户端 UIMazeChapterCtrl & RegionalDataManager 语义：
//   - mazaGroup 按大章节顺序仅下发已解锁组（组2 需通关 group.Pass == 16200103）；
//   - 组内 maza 仅包含已解锁关卡：已通关 completion=100，当前可打前沿关 completion=0；
//   - 组 completion = 组内关卡完成度平均值（sum(completion) / len(Leves)）。
func (s *Store) BuildRegionalExploration(uid int32) *pb.RegionalExploration {
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := &pb.RegionalExploration{
		MazaGroup: []*pb.MazaGroup{},
	}
	cfg := config.GetConfigManager()
	if cfg == nil {
		return out
	}
	groups := cfg.AllMazeGroups()
	if len(groups) == 0 {
		return out
	}

	var mazes map[int32]*model.PlayerMaze
	if pve := s.playerPveStates[uid]; pve != nil {
		mazes = pve.Mazes
	}

	for _, g := range groups {
		if g == nil || g.ID <= 0 {
			continue
		}
		if g.Pass > 0 {
			passRec := mazes[g.Pass]
			if passRec == nil || passRec.Completion < 100 {
				continue
			}
		}

		mazaList := make([]*pb.Maza, 0, len(g.Leves))
		totalComp := int32(0)
		prevCleared := true
		for idx, stageID := range g.Leves {
			if stageID <= 0 {
				continue
			}
			rec := mazes[stageID]
			cleared := rec != nil && rec.Completion >= 100
			unlocked := idx == 0 || prevCleared
			if cleared {
				mazaList = append(mazaList, &pb.Maza{
					Id:         proto.Int32(stageID),
					Completion: proto.Int32(100),
				})
				totalComp += 100
				prevCleared = true
				continue
			}
			if unlocked {
				mazaList = append(mazaList, &pb.Maza{
					Id:         proto.Int32(stageID),
					Completion: proto.Int32(0),
				})
			}
			prevCleared = false
		}

		groupComp := int32(0)
		if len(g.Leves) > 0 {
			groupComp = totalComp / int32(len(g.Leves))
		}
		out.MazaGroup = append(out.MazaGroup, &pb.MazaGroup{
			Id:         proto.Int32(g.ID),
			Completion: proto.Int32(groupComp),
			Maza:       mazaList,
		})
	}
	return out
}

// recordMazeClearLocked 在战斗胜利结算（2003）时持久化迷宫关卡通关状态。
// 非 MazeData_Xls 关卡直接返回 false，零副作用。调用方须持 s.mu 写锁。
func (s *Store) recordMazeClearLocked(pve *model.PlayerPveState, sectionID int32, now int64) bool {
	if pve == nil || sectionID <= 0 {
		return false
	}
	cfg := config.GetConfigManager()
	if cfg == nil {
		return false
	}
	if _, ok := cfg.GetMaze(sectionID); !ok {
		return false
	}
	if pve.Mazes == nil {
		pve.Mazes = make(map[int32]*model.PlayerMaze)
	}
	rec := pve.Mazes[sectionID]
	if rec == nil {
		rec = &model.PlayerMaze{
			MazeID: sectionID,
		}
		pve.Mazes[sectionID] = rec
	}
	rec.MazeID = sectionID
	rec.Completion = 100
	if rec.ClearedAt == 0 {
		rec.ClearedAt = now
	}
	return true
}

// buildMazeSettleDropsLocked 按 MazeData.ServerRewardID（RewardpoolData）结算迷宫掉落；
// 当原版 ServerRewardID 为空时严格 fail-closed 返回空掉落，绝不凭空造奖。
func (s *Store) buildMazeSettleDropsLocked(uid, sectionID int32, maze *config.MazeConfig, cfg *config.ConfigManager, rnd *mathrand.Rand) settleDrops {
	out := settleDrops{}
	if maze == nil || cfg == nil || len(maze.ServerRewardID) == 0 {
		return out
	}
	appendRow := func(row *config.RewardPoolConfig) {
		if row == nil || row.RewardID <= 0 || row.RewardValue <= 0 {
			return
		}
		rw := buildTypedReward(cfg, row.RewardID, row.RewardValue)
		rw.Type = proto.Int32(2)
		out.rewards = append(out.rewards, rw)
		out.itemIDs = append(out.itemIDs, rw)
	}
	// 当前 Mazegroup/MazeData_Xls 6 关 serverRewardid 全空；若后续配表补充则优先按 type==2 固定池全发，其余走 RollRewardPool。
	for _, poolID := range maze.ServerRewardID {
		if poolID <= 0 {
			continue
		}
		if fixedRows, isFixed := cfg.FixedRewardPoolRows(poolID); isFixed {
			for _, row := range fixedRows {
				appendRow(row)
			}
			continue
		}
		row, ok := cfg.RollRewardPool(poolID, rnd)
		if !ok || row == nil || row.RewardID <= 0 || row.RewardValue <= 0 {
			continue
		}
		appendRow(row)
	}
	return out
}
