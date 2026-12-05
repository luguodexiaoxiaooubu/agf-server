package storage

// ============================================================================
// t166 数据采集（battleType=3，觉醒材料本）2005 AwakeningMateria 真实装配
//
// 真源链（全部实测，无臆造）：
//   - 组与阶段顺序：MaterialgroupData_Xls 的 id + leves（3 组，组内 11 关）；
//   - 关卡成员：MaterialData_Xls 的 id 空间（10010..10050）；
//   - 通关状态：存档 PlayerPveState.Materials（SettleBattle 胜利分支经
//     recordMaterialClearLocked 写入，2003 已先做权威判胜）。
//
// 下发形态与目标歼灭（pve_counterfeit_pb.go BuildCounterfeitCopies）同构：
// 每组下发「已通关的连续前缀」+ 紧随其后的当前一关（clear=false）。条目数
// 本身就是解锁到第几阶，多一条/少一条都会让客户端格子状态错位。
// Data采集无时间窗口（MaterialgroupData 无 startTime/endTime 列），Time=0。
// ============================================================================

import (
	"google.golang.org/protobuf/proto"

	"server/config"
	"server/model"
	"server/pb"
)

// BuildAwakeningMateria 组装 2005 的 awakeningMateria（数据采集觉醒材料组）。
//
// 组与阶段顺序完全取自配表 MaterialgroupData_Xls（config.MaterialGroups 返回
// 稳定升序，加载期 validateMaterialTables 已断言 start == leves[0] 且每关有行），
// 不写死任何 id。
func (s *Store) BuildAwakeningMateria(uid int32) *pb.AwakeningMateria {
	s.mu.Lock()
	defer s.mu.Unlock()

	pve, ok := s.playerPveStates[uid]
	if !ok || pve == nil {
		pve = s.initDefaultPveState(uid)
		s.playerPveStates[uid] = pve
	}

	groups := config.GetConfigManager().MaterialGroups()
	out := make([]*pb.MateriaGroup, 0, len(groups))
	for _, g := range groups {
		if g == nil || len(g.Leves) == 0 {
			continue
		}
		// 连续已通关前缀长度。
		expose := 0
		for _, id := range g.Leves {
			if !materialCleared(pve, id) {
				break
			}
			expose++
		}
		// 已通关前缀 + 当前一关（若还有）。
		n := expose
		if expose < len(g.Leves) {
			n = expose + 1
		}
		materia := make([]*pb.Materia, 0, n)
		for i := 0; i < n; i++ {
			materia = append(materia, &pb.Materia{
				Id:      proto.Int32(g.Leves[i]),
				Clear:   proto.Bool(i < expose),
				Display: proto.Int32(1),
			})
		}
		out = append(out, &pb.MateriaGroup{
			Id:        proto.Int32(g.ID),
			StartTime: proto.Int32(0),
			EndTime:   proto.Int32(2000000000),
			Materia:   materia,
		})
	}
	return &pb.AwakeningMateria{MateriaGroup: out, Time: proto.Int32(0)}
}

// materialCleared 判定单关是否已永久通关（nil 安全）。
func materialCleared(pve *model.PlayerPveState, materialID int32) bool {
	if pve == nil || pve.Materials == nil {
		return false
	}
	rec := pve.Materials[materialID]
	return rec != nil && rec.Cleared
}

// recordMaterialClearLocked 在数据采集战斗胜利后记账（调用方持写锁）。
//
// 非数据采集 sectionID（MaterialData 未命中）直接返回 false，零副作用 —— 主线/
// 塔/暗区/活动/目标歼灭的既有记账路径完全不受影响。数据采集无每日次数限制
// （真源 MaterialData 无次数列），故 Cleared 一旦置真即永久保持，重复通关只累加
// PassCount，不会把已解锁的后一关重新锁回去。
func (s *Store) recordMaterialClearLocked(pve *model.PlayerPveState, sectionID int32, now int64) bool {
	if pve == nil || sectionID <= 0 {
		return false
	}
	mat, ok := config.GetConfigManager().GetMaterialCopy(sectionID)
	if !ok || mat == nil {
		return false
	}
	if pve.Materials == nil {
		pve.Materials = make(map[int32]*model.PlayerMaterial)
	}
	rec := pve.Materials[sectionID]
	if rec == nil {
		rec = &model.PlayerMaterial{GroupID: mat.Group, MaterialID: sectionID}
		pve.Materials[sectionID] = rec
	}
	first := !rec.Cleared
	rec.Cleared = true
	rec.ClearTime = now
	rec.PassCount++
	return first
}

// MaterialClearForTest 暴露单关通关记录给 server/tests（t166），只读拷贝。
func (s *Store) MaterialClearForTest(uid int32, materialID int32) *model.PlayerMaterial {
	s.mu.RLock()
	defer s.mu.RUnlock()
	pve := s.playerPveStates[uid]
	if pve == nil || pve.Materials == nil {
		return nil
	}
	rec := pve.Materials[materialID]
	if rec == nil {
		return nil
	}
	cp := *rec
	return &cp
}
