package storage

// ============================================================================
// t72 日常作战：压制暗区（DarkArea）的服务端真实计算
//
// 客户端链路（铁律 4 完整边界精读）：
//   - 2005 Pve_S2C.darkAreaGroup 是唯一数据源；
//     client_dump/lua/Data/PveDataManager.lua:173-192 UpdateInfo 里
//     `if #msg.darkAreaGroup > 0` 才写入（nil 时整块赋值，否则按 groupId 匹配
//     再按 levelId 逐层覆盖 state）⇒ 服务端只需下发一组、8 层。
//   - client_dump/lua/Data/PveDataManager.lua:741-762 GetDarkAreaDisplayData
//     过滤 state ~= 2 入 serverData，chapterlevels 收全量升序。
//   - client_dump/lua/UI/UIDarkArea/UIDarkAreaCtrl.lua:131-170 Start：
//     showIndex = #serverData；smallchapterid = chapterlevels[showIndex].levelId
//     ⇒ serverData 为空 => chapterlevels[0] 为 nil => 崩（地雷 B）。
//   - 同文件 :236-360 Clicklevel 与 UIDarkAreaCell.lua:38-136 RefreshCell：
//     index <  #serverData => 已通关（可重复挑战，over 图标）
//     index == #serverData => 当前层（state==0 显示 over，否则「前往作战」）
//     index >  #serverData => 锁定（lockdescription 文案）
//
// 状态语义（t5 修正，2026-11-06 现场 18:16:14 复现后重读客户端三处分支得出）：
//
//	state = 0  该层已通关。客户端按 state==0 判定「已通关」并给出已获得奖励样式。
//	state = 1  当前可挑战层（尚未通关）。客户端在 index==number 且 state!=0 时
//	           显示「前往作战」（I18n qianwangzuozhan）。
//	state = 2  尚未到达（锁定）。GetDarkAreaDisplayData 会把 state==2 整条过滤掉，
//	           只留在 chapterlevels 里参与「index > number」的锁定渲染。
//
// 旧实现把 0/2 的含义写反了（0=未通关、2=已通关），并断言「state==1 客户端任何
// 分支都不特殊处理，服务端绝不发」——这一断言与客户端源码相反，是本任务修掉的
// 根因。证据（全部为客户端明文 Lua，非推测）：
//
//	UIDarkAreaCell.lua:57-96 RefreshCell      index<number -> img_over 亮（已通关）
//	                                          index==number -> state==0 才亮 img_over
//	UIDarkAreaCtrl.lua:263-319 Clicklevel     index>number -> DarkArea_section_lock
//	                                          index<number -> DarkArea_challenge_again
//	                                          index==number -> state==0 也走「再战」，
//	                                                          state!=0 才走「前往作战」
//	UIDarkAreaCtrl.lua:443     ShowReward     darkArea[index].state==0 才按「已获得」
//	                                          样式渲染奖励格
//	UIDarkAreaCtrl.lua:144-166 Start          showIndex = #serverData（= state!=2 的条数），
//	                                          smallchapterid = chapterlevels[showIndex]
//
// 由此推出服务端必须满足的恒等式：state!=2 的条数 == 当前层在 levels 中的 1-based
// 位置。等价说法：levels 前缀中的「已通关层」发 0，紧跟的一层发 1，其余发 2。
// 若按旧实现（通关层发 2、其余发 0），账号 0 层通关时 state!=2 的条数 = 8，
// 客户端 showIndex 直接指到第 8 层，前 7 层全部渲染成「已通关」——这就是
// 2026-11-06 18:16:14 现场 [DARKAREA] cleared=0 却出现「7 层已通关」的原因。
//
// 配表真源（client_dump/lua/Game/Excel/ 的 Lua 表，经 work/_gen 系列脚本
// 重建到 server/data/config/Darkarea*Data_Xls.json，与 Lua 逐行核对一致）：
//   - DarkareagroupData_Xls 全 1 行 {id=1, leves={1..8}, start=1, section=16100510}
//   - DarkareaData_Xls 8 行 {id=1..8, group=1, battleId=28810001..28810008,
//     unlockId=2..9, scene="8019", serverRewardid=780010..780080, enemys=...}
// ============================================================================

import (
	"log"
	"time"

	"google.golang.org/protobuf/proto"
	"server/config"
	"server/model"
	"server/pb"
)

// 暗区层状态（真源见文件头「状态语义」一节：0=已通关，1=当前可挑战，2=锁定）。
const (
	darkAreaStateCleared int32 = 0
	darkAreaStateCurrent int32 = 1
	darkAreaStateLocked  int32 = 2
)

// DarkAreaStateCleared / DarkAreaStateCurrent / DarkAreaStateLocked 对外导出，
// 供测试与外部包引用。
const (
	DarkAreaStateCleared int32 = darkAreaStateCleared
	DarkAreaStateCurrent int32 = darkAreaStateCurrent
	DarkAreaStateLocked  int32 = darkAreaStateLocked

	// DarkAreaStateOpen 是历史遗留别名，取值等于 DarkAreaStateCleared(=0)。
	//
	// 旧实现把 0 当「未通关」，与客户端三处分支相反（见文件头）。保留这个名字
	// 只为不打断 tests/dark_area_t72_test.go 的编译；该测试断言的是旧的错误映射，
	// 需由测试归属方按新语义更新（不在本任务 inScope 内）。
	//
	// Deprecated: 用 DarkAreaStateCleared。
	DarkAreaStateOpen int32 = DarkAreaStateCleared
)

// darkAreaGroupID 是客户端唯一承认的暗区大组 id。
//
// 真源：client_dump/lua/Data/ChapterSectionDataManager.lua:783-785
// GetDungeonsDarkAreaID 返回局部 DarkAreaid（:780 SetDungeonsDarkAreaID 赋值，
// :1234 清 nil），而 UICopyMainCtrl 侧把它当 bigchapterid 传给
// PveDataManager.DarkAreaData(k) 做 groupId 匹配。DarkareagroupData_Xls 全表
// 只有 id=1 一行，故这里直接取配表的首个组 id，不写死常量。
func darkAreaGroupID(cfg *config.ConfigManager) int32 {
	if cfg == nil {
		return 0
	}
	if g, ok := cfg.GetDarkAreaGroup(1); ok && g != nil {
		return g.ID
	}
	// 配表主键不是 1 时退回到 DarkareaData 的最小 group。
	ids := cfg.DarkAreaIDs()
	if len(ids) == 0 {
		return 0
	}
	if d, ok := cfg.GetDarkArea(ids[0]); ok && d != nil {
		return d.Group
	}
	return 0
}

// darkAreaLevelIDs 返回某一暗区组的层 id 列表（按配表 leves 顺序）。
//
// 真源：DarkareagroupData_Xls[group].leves = {1,2,3,4,5,6,7,8}。
// leves 缺失时退回 DarkareaData 里同 group 的层（升序），再不行回空。
func darkAreaLevelIDs(cfg *config.ConfigManager, groupID int32) []int32 {
	if cfg == nil || groupID == 0 {
		return nil
	}
	if g, ok := cfg.GetDarkAreaGroup(groupID); ok && g != nil && len(g.Leves) > 0 {
		return g.Leves
	}
	var out []int32
	for _, id := range cfg.DarkAreaIDs() {
		if d, ok := cfg.GetDarkArea(id); ok && d != nil && d.Group == groupID {
			out = append(out, d.ID)
		}
	}
	return out
}

// ensureDarkAreaLocked 补齐暗区进度结构（nil map / nil 组条目）。
//
// 返回是否发生了改动（调用方据此决定是否落盘）。
// 注意：**不**预填 ClearFloors，新玩家必须 8 层全 0，否则客户端
// serverData 为空、chapterlevels[0] 取 nil 直接崩（地雷 B）。
func (s *Store) ensureDarkAreaLocked(pve *model.PlayerPveState, now int64) bool {
	if pve == nil {
		return false
	}
	cfg := config.GetConfigManager()
	gid := darkAreaGroupID(cfg)
	if gid == 0 {
		return false
	}
	changed := false
	if pve.DarkAreas == nil {
		pve.DarkAreas = map[int32]*model.PlayerDarkArea{}
	}
	da, ok := pve.DarkAreas[gid]
	if !ok || da == nil {
		da = &model.PlayerDarkArea{GroupID: gid, ClearFloors: []int32{}, UpdatedAt: now}
		pve.DarkAreas[gid] = da
		changed = true
	}
	if da.GroupID == 0 {
		da.GroupID = gid
		changed = true
	}
	if da.ClearFloors == nil {
		da.ClearFloors = []int32{}
		changed = true
	}
	return changed
}

// recordDarkAreaClearLocked 在暗区层战斗胜利后记账。
//
// 调用点：SettleBattle 的 isWin 分支，紧跟在 recordSpireClearLocked 之后。
// 暗区层 id（1..8）既不在 MapData_Xls 也不在 SpireData_Xls，普通主线那套
// Chapter/Section 记账完全不适用，必须单独落到 PlayerPveState.DarkAreas。
// 非暗区 sectionID 直接返回 false，零副作用（与 recordSpireClearLocked 同构）。
func (s *Store) recordDarkAreaClearLocked(pve *model.PlayerPveState, sectionID int32, now int64) bool {
	if pve == nil || sectionID == 0 {
		return false
	}
	cfg := config.GetConfigManager()
	if cfg == nil {
		return false
	}
	d, ok := cfg.GetDarkArea(sectionID)
	if !ok || d == nil {
		return false
	}
	gid := d.Group
	if gid == 0 {
		gid = darkAreaGroupID(cfg)
	}
	if gid == 0 {
		return false
	}
	s.ensureDarkAreaLocked(pve, now)
	da := pve.DarkAreas[gid]
	if da == nil {
		return false
	}
	da.ClearFloors = appendUniqueInt32(da.ClearFloors, sectionID)
	da.UpdatedAt = now
	return true
}

// BuildDarkAreaGroup 组装 2005 的 darkAreaGroup。
//
// 只下发一组（groupID=1）、8 层（配表 leves 顺序）。
//
// state 按「账号真实进度」的位置推导（见文件头「状态语义」）：
//
//	0 = 已通关（当前层之前的连续前缀，命中 ClearFloors）
//	1 = 当前可挑战层（第一个未通关层）
//	2 = 尚未到达（锁定）
//
// 关键恒等式：state!=2 的条数必须等于当前层的 1-based 位置，因为客户端
// UIDarkAreaCtrl.lua:144 用 showIndex = #serverData 直接索引 chapterlevels。
// 全通关时把末层夹回 state=1，既避免 chapterlevels[showIndex] 越界
// （旧注释里的「地雷 B」），也不产生空 serverData。
func (s *Store) BuildDarkAreaGroup(uid int32) []*pb.DarkAreaGroupBean {
	s.mu.Lock()
	defer s.mu.Unlock()

	cfg := config.GetConfigManager()
	gid := darkAreaGroupID(cfg)
	levels := darkAreaLevelIDs(cfg, gid)
	if gid == 0 || len(levels) == 0 {
		log.Printf("[DARKAREA] 配表缺失：group=%d levels=%d，2005 darkAreaGroup 回空", gid, len(levels))
		return []*pb.DarkAreaGroupBean{}
	}

	state := s.playerPveStates[uid]
	if state == nil {
		state = s.initDefaultPveState(uid)
		s.playerPveStates[uid] = state
	}
	s.ensureDarkAreaLocked(state, time.Now().Unix())
	cleared := map[int32]bool{}
	if state != nil && state.DarkAreas != nil {
		if da := state.DarkAreas[gid]; da != nil {
			for _, id := range da.ClearFloors {
				cleared[id] = true
			}
		}
	}

	// ---- 按账号真实存档推导「当前层」，再据位置发 0/1/2 ----
	//
	// frontier 是当前可挑战层在 levels 中的 1-based 位置：从第 1 层起连续通关
	// 推进，遇到第一个未通关层即停。
	// 若全部层都已通关（frontier > len(levels)），则所有层（含末层）均已通关：
	// 末层发 0（DarkAreaStateCleared）仍留在 serverData（GetDarkAreaDisplayData
	// 只过滤 state==2），故 #serverData == len(levels)，绝不触发空数组崩溃，
	// 且 UIDarkAreaCell.lua:83 / UIDarkAreaCtrl.lua:292,443 会将末层正确显示为
	// OVER +「再次挑战」+「已获得奖励」。
	frontier := 1
	for frontier <= len(levels) && cleared[levels[frontier-1]] {
		frontier++
	}
	allCleared := frontier > len(levels)
	currentIdx := frontier
	if allCleared {
		currentIdx = len(levels)
	}

	beans := make([]*pb.DarkAreaBean, 0, len(levels))
	clearedCount := 0
	skippedOutOfOrder := 0
	for i, levelID := range levels {
		pos := i + 1
		st := darkAreaStateLocked
		switch {
		case pos < frontier:
			st = darkAreaStateCleared
			clearedCount++
		case pos == frontier:
			st = darkAreaStateCurrent
		case cleared[levelID]:
			// 跳关记录：客户端只按位置渲染，无法表达「后面的层已通关」。保持
			// 锁定并告警，绝不为了「看起来对」而伪造连续进度。
			skippedOutOfOrder++
		}
		beans = append(beans, &pb.DarkAreaBean{
			LevelId: proto.Int32(levelID),
			State:   proto.Int32(st),
		})
	}

	if skippedOutOfOrder > 0 {
		log.Printf("[DARKAREA] uid=%d group=%d 有 %d 层存在非连续通关记录（不在当前层之前的连续前缀内），按锁定下发",
			uid, gid, skippedOutOfOrder)
	}

	log.Printf("[DARKAREA] 2005 darkAreaGroup group=%d levels=%d cleared=%d frontier=%d current=%d",
		gid, len(beans), clearedCount, frontier, levels[currentIdx-1])
	return []*pb.DarkAreaGroupBean{{
		GroupId:  proto.Int32(gid),
		DarkArea: beans,
	}}
}

// IsDarkAreaFloorUnlocked 判断暗区关卡是否已按连续前置顺序解锁（第 1 层恒开放，其余需前置连续通关）。
func (s *Store) IsDarkAreaFloorUnlocked(uid, sectionID int32) bool {
	if s == nil || uid <= 0 || sectionID <= 0 {
		return false
	}
	cfg := config.GetConfigManager()
	if cfg == nil {
		return false
	}
	d, ok := cfg.GetDarkArea(sectionID)
	if !ok || d == nil || d.BattleID <= 0 {
		return false
	}
	gid := d.Group
	if gid == 0 {
		gid = darkAreaGroupID(cfg)
	}
	levels := darkAreaLevelIDs(cfg, gid)
	if len(levels) == 0 {
		return false
	}
	targetPos := 0
	for i, id := range levels {
		if id == sectionID {
			targetPos = i + 1
			break
		}
	}
	if targetPos <= 0 {
		return false
	}
	if targetPos == 1 {
		return true
	}

	s.mu.RLock()
	defer s.mu.RUnlock()
	cleared := map[int32]bool{}
	if state := s.playerPveStates[uid]; state != nil && state.DarkAreas != nil {
		if da := state.DarkAreas[gid]; da != nil {
			for _, id := range da.ClearFloors {
				cleared[id] = true
			}
		}
	}
	frontier := 1
	for frontier <= len(levels) && cleared[levels[frontier-1]] {
		frontier++
	}
	return targetPos <= frontier
}
