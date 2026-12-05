package storage

// ============================================================================
// t6 战斗四域（PVP / 世界 Boss / RTA / 肉鸽）存档访问器
//
// 【为什么不改 snapshot.go / sqlite.go / shard.go】
// 四域状态挂在 model.Player.Combat（见 model/combat_state.go 的说明），
// Player 本来就在既有快照通道里整体 JSON 落库，因此这里只需要一个持写锁、
// 惰性初始化、结束即 saveLocked 的访问器，不需要任何新域注册。
//
// 【锁纪律】与 WithHomeState 完全同构：写锁内改内存 + saveLocked，返回深拷贝
// 供 handler 层编码回包，避免 handler 持锁做序列化。
// ============================================================================

import (
	"errors"
	mathrand "math/rand"
	"sort"
	"time"

	"server/config"
	"server/model"
	"server/pb"
)

// ErrCombatPlayerNotFound 表示该 uid 当前没有玩家记录（登录前或测试夹具）。
var ErrCombatPlayerNotFound = errors.New("storage: combat player not found")

// ensureCombatLocked 惰性初始化四域状态容器。调用者必须持有写锁。
func ensureCombatLocked(p *model.Player) *model.CombatState {
	if p.Combat == nil {
		p.Combat = &model.CombatState{}
	}
	return p.Combat
}

// EnsurePVPLocked 惰性初始化 PVP 块。调用者必须持写锁。
func EnsurePVPLocked(p *model.Player) *model.PVPState {
	c := ensureCombatLocked(p)
	if c.PVP == nil {
		c.PVP = &model.PVPState{Week: &model.PVPStats{}, Best: &model.PVPStats{}}
	}
	if c.PVP.Week == nil {
		c.PVP.Week = &model.PVPStats{}
	}
	if c.PVP.Best == nil {
		c.PVP.Best = &model.PVPStats{}
	}
	return c.PVP
}

// EnsureWorldBossLocked 惰性初始化世界 Boss 块。调用者必须持写锁。
func EnsureWorldBossLocked(p *model.Player) *model.WorldBossState {
	c := ensureCombatLocked(p)
	if c.WorldBoss == nil {
		c.WorldBoss = &model.WorldBossState{}
	}
	return c.WorldBoss
}

// EnsureRTALocked 惰性初始化 RTA 块。调用者必须持写锁。
func EnsureRTALocked(p *model.Player) *model.RTAState {
	c := ensureCombatLocked(p)
	if c.RTA == nil {
		c.RTA = &model.RTAState{}
	}
	return c.RTA
}

// EnsureRogueLocked 惰性初始化肉鸽块。调用者必须持写锁。
func EnsureRogueLocked(p *model.Player) *model.RogueState {
	c := ensureCombatLocked(p)
	if c.Rogue == nil {
		c.Rogue = &model.RogueState{}
	}
	return c.Rogue
}

// WithCombat 在写锁内对四域状态就地变更并落盘，返回变更后的深拷贝。
//
// fn 为 nil 时只读（仍返回深拷贝）。fn 返回错误则不落盘、错误原样上抛——
// 这样 handler 里的「校验失败不写档」语义天然成立，不会出现半写。
func (s *Store) WithCombat(uid int32, fn func(*model.CombatState, *model.Player) error) (*model.CombatState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	player := s.players[uid]
	if player == nil {
		return nil, ErrCombatPlayerNotFound
	}
	ensureCombatLocked(player)
	if fn != nil {
		if err := fn(player.Combat, player); err != nil {
			return nil, err
		}
		player.UpdatedAt = time.Now().Unix()
		s.savePlayerLocked(uid)
	}
	return cloneCombatState(player.Combat), nil
}

// CombatSnapshot 返回四域状态深拷贝（只读，不落盘）。
func (s *Store) CombatSnapshot(uid int32) (*model.CombatState, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p, ok := s.players[uid]
	if !ok || p == nil {
		return nil, false
	}
	return cloneCombatState(p.Combat), true
}

// cloneCombatState 深拷贝四域状态，避免 handler 编码时与写路径共享底层数组。
func cloneCombatState(in *model.CombatState) *model.CombatState {
	if in == nil {
		return nil
	}
	out := &model.CombatState{}
	if in.PVP != nil {
		v := *in.PVP
		v.DefendSet = append([]*model.PVPFormationSlot(nil), in.PVP.DefendSet...)
		v.Enemies = append([]*model.PVPEnemy(nil), in.PVP.Enemies...)
		v.History = append([]*model.PVPHistory(nil), in.PVP.History...)
		v.ClaimedRankIDs = append([]int32(nil), in.PVP.ClaimedRankIDs...)
		if in.PVP.Week != nil {
			w := *in.PVP.Week
			v.Week = &w
		}
		if in.PVP.Best != nil {
			w := *in.PVP.Best
			v.Best = &w
		}
		out.PVP = &v
	}
	if in.WorldBoss != nil {
		out.WorldBoss = cloneWorldBossState(in.WorldBoss)
	}
	if in.RTA != nil {
		v := *in.RTA
		v.BanList = append([]int32(nil), in.RTA.BanList...)
		v.IntDatas = append([]int32(nil), in.RTA.IntDatas...)
		out.RTA = &v
	}
	if in.Rogue != nil {
		out.Rogue = cloneRogueState(in.Rogue)
	}
	return out
}

func cloneInt32Int32Map(in map[int32]int32) map[int32]int32 {
	if in == nil {
		return nil
	}
	out := make(map[int32]int32, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func cloneInt32Int32SliceMap(in map[int32][]int32) map[int32][]int32 {
	if in == nil {
		return nil
	}
	out := make(map[int32][]int32, len(in))
	for k, v := range in {
		out[k] = append([]int32(nil), v...)
	}
	return out
}

// ============================================================================
// t6 跨玩家只读聚合（PVP 镜像对手 / 世界 Boss 排行）
//
// 【为什么放在本文件】storage 没有 AllPlayers/Players() 公开枚举接口，
// 而 PVP 的「镜像」与世界 Boss 的排行榜本质上都要遍历全部玩家存档。
// 这里只做**只读**聚合（RLock 内组行、返回深拷贝），不新增域、不改
// snapshot.go / sqlite.go / shard.go 等公共文件，与 SpireProgressRows
// （storage/gap_store.go:252）的做法一致。
// ============================================================================

// PVPDefenderRow 是一条 PVP 防守镜像（其他玩家的防守编队 + 段位信息）。
//
// 只有**真正设置过防守编队**（Combat.PVP.DefendSet 非空）的玩家才会出现在
// 结果里：没有防守阵容的玩家在客户端面板上无可展示内容，编造一套会直接
// 变成「假对手」。Score 取该玩家存档真值，不做任何推断。
type PVPDefenderRow struct {
	PlayerCardSnapshot
	Score     int32
	Wins      int32
	Defend    int32
	Formation []*model.PVPFormationSlot
}

// AllPlayerUIDs 返回当前加载的所有有效玩家 UID 升序快照（只读）。
func (s *Store) AllPlayerUIDs() []int32 {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	uids := make([]int32, 0, len(s.players))
	for uid, p := range s.players {
		if p != nil && uid > 0 {
			uids = append(uids, uid)
		}
	}
	s.mu.RUnlock()
	sort.Slice(uids, func(i, j int) bool { return uids[i] < uids[j] })
	return uids
}

// PVPDefenderRows 返回除 excludeUID 之外所有设置过防守编队的玩家（按分数降序）。
func (s *Store) PVPDefenderRows(excludeUID int32) []PVPDefenderRow {
	s.mu.RLock()
	rows := make([]PVPDefenderRow, 0, len(s.players))
	for uid, p := range s.players {
		if p == nil || uid == excludeUID || p.Combat == nil || p.Combat.PVP == nil {
			continue
		}
		pvp := p.Combat.PVP
		if len(pvp.DefendSet) == 0 {
			continue
		}
		rows = append(rows, PVPDefenderRow{
			PlayerCardSnapshot: cardOf(p),
			Score:              pvp.Score,
			Wins:               pvp.Wins,
			Defend:             pvp.Defend,
			Formation:          append([]*model.PVPFormationSlot(nil), pvp.DefendSet...),
		})
	}
	s.mu.RUnlock()

	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].Score != rows[j].Score {
			return rows[i].Score > rows[j].Score
		}
		return rows[i].UID < rows[j].UID
	})
	return rows
}

// WorldBossRankRow 是一条世界 Boss 排行条目。
//
// ownMaxScore / ownWeekScore / ownSeasonScore 三者分开搬运，绝不互相顶替：
// 客户端 WorldBossDataManager.SetRankData（:170）会分别展示三张榜。
// 三项全 0 的玩家不上榜（未挑战过 = 没有成绩，不伪造 0 分条目）。
type WorldBossRankRow struct {
	PlayerCardSnapshot
	SeasonID       int32
	OwnMaxScore    int32
	OwnWeekScore   int32
	OwnSeasonScore int32
	BattleCount    int32
	MaxHitAddition int32
	LastTeam       []*model.WorldBossAG
	MaxHitTeam     []*model.WorldBossAG
	Logs           []*model.WorldBossLog
}

// WorldBossRankRows 返回某赛季下所有有成绩的玩家（按 ownMaxScore 降序）。
//
// seasonID == 0 表示「不筛赛季」（取全部有成绩的玩家），供赛季表缺失时的降级路径用；
// 调用方应优先传真实赛季 id。
func (s *Store) WorldBossRankRows(seasonID int32) []WorldBossRankRow {
	s.mu.RLock()
	rows := make([]WorldBossRankRow, 0, len(s.players))
	for _, p := range s.players {
		if p == nil || p.Combat == nil || p.Combat.WorldBoss == nil {
			continue
		}
		wb := p.Combat.WorldBoss
		if wb.OwnMaxScore <= 0 && wb.OwnWeekScore <= 0 && wb.OwnSeasonScore <= 0 {
			continue
		}
		if seasonID != 0 && wb.SeasonID != 0 && wb.SeasonID != seasonID {
			continue
		}
		rows = append(rows, WorldBossRankRow{
			PlayerCardSnapshot: cardOf(p),
			SeasonID:           wb.SeasonID,
			OwnMaxScore:        wb.OwnMaxScore,
			OwnWeekScore:       wb.OwnWeekScore,
			OwnSeasonScore:     wb.OwnSeasonScore,
			BattleCount:        wb.BattleCount,
			MaxHitAddition:     wb.MaxHitAddition,
			LastTeam:           cloneWorldBossAGSlice(wb.LastTeam),
			MaxHitTeam:         cloneWorldBossAGSlice(wb.MaxHitTeam),
			Logs:               append([]*model.WorldBossLog(nil), wb.Logs...),
		})
	}
	s.mu.RUnlock()

	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].OwnMaxScore != rows[j].OwnMaxScore {
			return rows[i].OwnMaxScore > rows[j].OwnMaxScore
		}
		return rows[i].UID < rows[j].UID
	})
	return rows
}

// WorldBossTeamOf 返回某玩家世界 Boss 最近一次出战阵容（220004 GetRankTeamInfo 用）。
//
// 只读他人存档的只读视图：没有记录即 ok=false，handler 如实回空阵容。
func (s *Store) WorldBossTeamOf(uid int32) ([]*model.WorldBossAG, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p := s.players[uid]
	if p == nil || p.Combat == nil || p.Combat.WorldBoss == nil || len(p.Combat.WorldBoss.LastTeam) == 0 {
		return nil, false
	}
	return append([]*model.WorldBossAG(nil), p.Combat.WorldBoss.LastTeam...), true
}

// PVPRankRow 是一条竞技场排行条目（13004 PvPRank 用）。
//
// 与 PVPDefenderRows 的区别：上榜不要求设置过防守编队 —— 排行榜看的是打过的
// 分数（pvp.Score）。从未参与过竞技场（Score 与 Attack 均为 0）的玩家不上榜，
// 避免伪造 0 分名次。
type PVPRankRow struct {
	PlayerCardSnapshot
	Score int32
	Wins  int32
	// Formation 是防守编队快照（可为空：未设置过防守编队的玩家依然可以上榜）。
	Formation []*model.PVPFormationSlot
}

// PVPRankRows 返回全服竞技场排行（分数降序、UID 升序），最多 limit 条（<=0 不限）。
//
// 只读聚合，与 SpireProgressRows 同构：RLock 内遍历 s.players 组行后排序，
// 不写任何存档。
func (s *Store) PVPRankRows(limit int) []PVPRankRow {
	s.mu.RLock()
	rows := make([]PVPRankRow, 0, len(s.players))
	for _, p := range s.players {
		if p == nil || p.Combat == nil || p.Combat.PVP == nil {
			continue
		}
		pvp := p.Combat.PVP
		if pvp.Score == 0 && pvp.Attack == 0 {
			continue // 从没参与过竞技场：不上榜
		}
		rows = append(rows, PVPRankRow{
			PlayerCardSnapshot: cardOf(p),
			Score:              pvp.Score,
			Wins:               pvp.Wins,
			Formation:          append([]*model.PVPFormationSlot(nil), pvp.DefendSet...),
		})
	}
	s.mu.RUnlock()

	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].Score != rows[j].Score {
			return rows[i].Score > rows[j].Score
		}
		return rows[i].UID < rows[j].UID
	})
	if limit > 0 && len(rows) > limit {
		rows = rows[:limit]
	}
	return rows
}

func cloneWorldBossAGSlice(in []*model.WorldBossAG) []*model.WorldBossAG {
	if len(in) == 0 {
		return nil
	}
	out := make([]*model.WorldBossAG, 0, len(in))
	for _, a := range in {
		if a == nil {
			continue
		}
		cp := *a
		out = append(out, &cp)
	}
	return out
}

func cloneWorldBossState(in *model.WorldBossState) *model.WorldBossState {
	if in == nil {
		return nil
	}
	v := *in
	v.LastTeam = cloneWorldBossAGSlice(in.LastTeam)
	v.MaxHitTeam = cloneWorldBossAGSlice(in.MaxHitTeam)
	if len(in.Logs) > 0 {
		v.Logs = make([]*model.WorldBossLog, 0, len(in.Logs))
		for _, l := range in.Logs {
			if l == nil {
				continue
			}
			cp := *l
			cp.Team = cloneWorldBossAGSlice(l.Team)
			v.Logs = append(v.Logs, &cp)
		}
	}
	if len(in.ActiveTeams) > 0 {
		v.ActiveTeams = make([][]*model.WorldBossAG, len(in.ActiveTeams))
		for i, team := range in.ActiveTeams {
			v.ActiveTeams[i] = cloneWorldBossAGSlice(team)
		}
	}
	return &v
}

var wbCSTZone = time.FixedZone("CST", 8*3600)

// WorldBossDailyResetKey 返回以北京时间 05:00 为日切线的业务日期串。
func WorldBossDailyResetKey(now int64) string {
	return time.Unix(now, 0).In(wbCSTZone).Add(-5 * time.Hour).Format("2006-01-02")
}

// ApplyWorldBossDailyResetLocked 在持写锁期间按 05:00 CST 幂等重置每日挑战次数为 dailyCap（默认 5）。
// 禁止以 BattleCount==0 判定迁移：仅比较 DailyResetDate 是否已切到当日。
func ApplyWorldBossDailyResetLocked(wb *model.WorldBossState, dailyCap int32, now int64) bool {
	if wb == nil {
		return false
	}
	if dailyCap <= 0 {
		dailyCap = 5
	}
	key := WorldBossDailyResetKey(now)
	if wb.DailyResetDate == key {
		return false
	}
	wb.DailyResetDate = key
	wb.BattleCount = dailyCap
	wb.SweepCount = 0
	return true
}

// CommitWorldBossSweep 在单一写锁内原子完成扫荡前置校验、05:00 日切迁移、
// ItemcostData[69000002]（1075×10 + 1009×30 乘以 sweepCount）真实扣费、
// BattleCount 递减、周/赛季积分与 Boss 经验累加，以及 14 域奖励入包。
func (s *Store) CommitWorldBossSweep(
	uid int32,
	sweepCount int32,
	dailyCap int32,
	now int64,
	seasonID, bossID, weekStart int32,
	scorePerSweep, teamExpPerSweep int32,
	costs []config.ItemCostEntry,
	rewards []*pb.Reward,
	cfg *config.ConfigManager,
) (*model.WorldBossState, *GrantResult, pb.ErrorEnum, error) {
	if sweepCount <= 0 {
		return nil, nil, pb.ErrorEnum_ErrorEnum_FAIL, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	player := s.players[uid]
	if player == nil {
		return nil, nil, pb.ErrorEnum_ErrorEnum_FAIL, ErrCombatPlayerNotFound
	}
	wb := EnsureWorldBossLocked(player)
	ApplyWorldBossDailyResetLocked(wb, dailyCap, now)

	if wb.OwnMaxScore <= 0 {
		return cloneWorldBossState(wb), nil, pb.ErrorEnum_ErrorEnum_WorldBossSweepNoScore, nil
	}
	if wb.BattleCount < sweepCount {
		return cloneWorldBossState(wb), nil, pb.ErrorEnum_ErrorEnum_WorldBossCountLimit, nil
	}

	// 前置校验所有费用（任一不足零改动）
	for _, cost := range costs {
		if cost.ItemID <= 0 || cost.CostNum <= 0 {
			continue
		}
		total64 := int64(cost.CostNum) * int64(sweepCount)
		if total64 <= 0 || total64 > int64(1<<31-1) {
			return cloneWorldBossState(wb), nil, pb.ErrorEnum_ErrorEnum_InsufficientToConsume, nil
		}
		if !s.hasCurrencyAtLocked(uid, cost.ItemID, total64, now) {
			if cost.ItemID == pb.CoinStrength {
				return cloneWorldBossState(wb), nil, pb.ErrorEnum_ErrorEnum_NoPower, nil
			}
			return cloneWorldBossState(wb), nil, pb.ErrorEnum_ErrorEnum_InsufficientToConsume, nil
		}
	}

	// 原子扣费
	for _, cost := range costs {
		if cost.ItemID <= 0 || cost.CostNum <= 0 {
			continue
		}
		total64 := int64(cost.CostNum) * int64(sweepCount)
		total := int32(total64)
		if !s.deductCurrencyAtLocked(uid, cost.ItemID, total64, now) {
			if cost.ItemID == pb.CoinStrength {
				return cloneWorldBossState(wb), nil, pb.ErrorEnum_ErrorEnum_NoPower, nil
			}
			return cloneWorldBossState(wb), nil, pb.ErrorEnum_ErrorEnum_InsufficientToConsume, nil
		}
		s.recordCurrencySpendTaskLocked(uid, cost.ItemID, total)
	}

	if seasonID > 0 {
		wb.SeasonID = seasonID
	}
	if bossID > 0 {
		wb.BossID = bossID
	}
	if weekStart > 0 && wb.WeekStart != weekStart {
		wb.WeekStart = weekStart
		wb.OwnWeekScore = 0
	}
	wb.BattleCount -= sweepCount
	wb.SweepCount += sweepCount
	totalScore := int64(scorePerSweep) * int64(sweepCount)
	if totalScore > 0 {
		if int64(wb.OwnWeekScore)+totalScore > int64(1<<31-1) {
			wb.OwnWeekScore = 1<<31 - 1
		} else {
			wb.OwnWeekScore += int32(totalScore)
		}
		if int64(wb.OwnSeasonScore)+totalScore > int64(1<<31-1) {
			wb.OwnSeasonScore = 1<<31 - 1
		} else {
			wb.OwnSeasonScore += int32(totalScore)
		}
	}
	if teamExpPerSweep > 0 {
		wb.Exp += teamExpPerSweep * sweepCount
	}

	// 14 域分发奖励
	grantRes := &GrantResult{}
	rnd := mathrand.New(mathrand.NewSource(now))
	for _, rw := range rewards {
		if rw == nil || rw.GetDefId() <= 0 || rw.GetCount() <= 0 {
			continue
		}
		s.grantSingleRewardLocked(uid, rw.GetDefId(), rw.GetCount(), cfg, rnd, grantRes)
	}
	s.RecordWorldBossSweepLocked(uid, sweepCount)
	player.UpdatedAt = time.Now().Unix()
	s.savePlayerLocked(uid)
	return cloneWorldBossState(wb), grantRes, pb.Err_Success, nil
}
