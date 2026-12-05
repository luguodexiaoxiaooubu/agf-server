package game

import (
	"math"
	mathrand "math/rand"
	"sort"
	"time"

	"google.golang.org/protobuf/proto"

	"server/combat"
	"server/config"
	"server/model"
	"server/pb"
)

const (
	// WorldBossRewardTypeRank 表示积分档位宝箱奖励（客户端 UIWB_BattleSettlementCtrl / UIWB_SweepRewardsCtrl 读取 reward.type == 0）。
	WorldBossRewardTypeRank int32 = 0
	// WorldBossRewardTypeJoin 表示参与挑战固定奖励（客户端 UIWB_SweepRewardsCtrl 读取 reward.type == 1）。
	WorldBossRewardTypeJoin int32 = 1
)

// ComputeWorldBossAddition 严格镜像客户端 UIWB_FormationCtrl.RefreshBonus (:489-537)
// 计算世界 Boss 编队加成百分比：
//   - 有利属性战姬数 * boss.ElementBonus
//   - 满足 bossBonusId1 全职业人数门槛 +50（并在同时满足 bossBonusId2 门槛时额外 +70）
func ComputeWorldBossAddition(cfg *config.ConfigManager, boss *config.WorldBossBossConfig, agTableIDs []int32) int32 {
	if cfg == nil || boss == nil || len(agTableIDs) == 0 {
		return 0
	}

	bonusLen := len(boss.BossBonusID2)
	if len(boss.BossBonusID1) < bonusLen {
		bonusLen = len(boss.BossBonusID1)
	}
	careerTargets := make([]int32, bonusLen)
	for k := 0; k < bonusLen; k++ {
		if cond, ok := config.GetConditionConfig(boss.BossBonusID2[k]); ok && cond != nil && len(cond.Params) >= 1 {
			careerTargets[k] = cond.Params[0]
		}
	}

	elemCount := int32(0)
	careerCounts := make([]int32, bonusLen)
	for _, tableID := range agTableIDs {
		if tableID <= 0 {
			continue
		}
		agCfg, ok := cfg.GetArmorGirl(tableID)
		if !ok || agCfg == nil {
			continue
		}
		if boss.BossElementBonus > 0 && agCfg.Element == boss.BossElementBonus {
			elemCount++
		}
		for k := 0; k < bonusLen; k++ {
			if careerTargets[k] > 0 && agCfg.Career == careerTargets[k] {
				careerCounts[k]++
				break
			}
		}
	}

	addition := elemCount * boss.ElementBonus
	if bonusLen > 0 {
		tier1OK := true
		for k := 0; k < bonusLen; k++ {
			cond, ok := config.GetConditionConfig(boss.BossBonusID1[k])
			if !ok || cond == nil || len(cond.Params) < 2 || careerCounts[k] < cond.Params[1] {
				tier1OK = false
				break
			}
		}
		if tier1OK {
			addition += 50
			tier2OK := true
			for k := 0; k < bonusLen; k++ {
				cond, ok := config.GetConditionConfig(boss.BossBonusID2[k])
				if !ok || cond == nil || len(cond.Params) < 2 || careerCounts[k] < cond.Params[1] {
					tier2OK = false
					break
				}
			}
			if tier2OK {
				addition += 70
			}
		}
	}
	return addition
}

// ComputeWorldBossScore 按伤害与加成百分比计算权威总力得分：floor(hurt * (100 + addition) / 100)。
func ComputeWorldBossScore(hurt int64, addition int32) int32 {
	if hurt <= 0 {
		return 0
	}
	if addition < 0 {
		addition = 0
	}
	scaled := hurt * (100 + int64(addition)) / 100
	if scaled <= 0 {
		return 0
	}
	if scaled > math.MaxInt32 {
		return math.MaxInt32
	}
	return int32(scaled)
}

// WorldBossRewardGrant 表示一条展开后的真实可发放道具与展示分类。
type WorldBossRewardGrant struct {
	DefID int32
	Count int32
	Type  int32
}

func isWorldBossNonStackableReward(cfg *config.ConfigManager, defID int32) bool {
	if cfg == nil || defID <= 0 {
		return false
	}
	if _, ok := cfg.GetEquip(defID); ok {
		return true
	}
	if _, ok := cfg.GetArmorGirl(defID); ok {
		return true
	}
	if scm := config.GetSuperCatManager(); scm != nil {
		if _, ok := scm.GetSuperCatBallConfig(defID); ok {
			return true
		}
	}
	if show, ok := cfg.GetItemShow(defID); ok && show != nil {
		if show.Type == 11 || show.Type == 40 {
			return true
		}
	}
	return false
}

// ExpandWorldBossRewardPool 将 RewardpoolData_Xls 池真实展开为道具明细并按 DefID 合并可堆叠条目：
//   - type==2 固定全发池（如 450005 参与奖 / 450006 赛季名次奖）：池内全部有效行按 count 倍数展开；
//   - 加权随机池（如 450000..450004 分段积分宝箱）：按权重抽 roll count 次；
//   - 不可堆叠实体（装备/战姬/超猫球 或 Itemshow type == 11 || 40）每次掉落保留独立 Count=1 条目，不合并数量。
func ExpandWorldBossRewardPool(cfg *config.ConfigManager, poolID, count, rewardType int32, rnd *mathrand.Rand) []WorldBossRewardGrant {
	if cfg == nil || poolID <= 0 || count <= 0 {
		return nil
	}
	out := make([]WorldBossRewardGrant, 0, 8)
	stackIdx := make(map[int32]int)
	stackTotals := make(map[int32]int64)
	add := func(defID, qty int32) {
		if defID <= 0 || qty <= 0 {
			return
		}
		if isWorldBossNonStackableReward(cfg, defID) {
			for i := int32(0); i < qty; i++ {
				out = append(out, WorldBossRewardGrant{
					DefID: defID,
					Count: 1,
					Type:  rewardType,
				})
			}
			return
		}
		if _, exists := stackIdx[defID]; !exists {
			stackIdx[defID] = len(out)
			out = append(out, WorldBossRewardGrant{
				DefID: defID,
				Count: 0,
				Type:  rewardType,
			})
		}
		stackTotals[defID] += int64(qty)
	}

	if fixedRows, isFixed := cfg.FixedRewardPoolRows(poolID); isFixed {
		for _, row := range fixedRows {
			if row == nil || row.RewardID <= 0 || row.RewardValue <= 0 {
				continue
			}
			total := int64(row.RewardValue) * int64(count)
			if total > math.MaxInt32 {
				total = math.MaxInt32
			}
			add(row.RewardID, int32(total))
		}
	} else {
		if rnd == nil {
			rnd = mathrand.New(mathrand.NewSource(time.Now().UnixNano()))
		}
		for i := int32(0); i < count; i++ {
			row, ok := cfg.RollRewardPool(poolID, rnd)
			if !ok || row == nil || row.RewardID <= 0 || row.RewardValue <= 0 {
				continue
			}
			add(row.RewardID, row.RewardValue)
		}
	}

	for id, idx := range stackIdx {
		total := stackTotals[id]
		if total <= 0 {
			continue
		}
		if total > math.MaxInt32 {
			total = math.MaxInt32
		}
		out[idx].Count = int32(total)
	}
	return out
}

// BuildWorldBossSettleRewards 为单次世界 Boss 战斗或扫荡展开两类真实奖励：
//   - 分段积分宝箱奖（WorldbossrankrewardData -> Type=0）
//   - 参与固定奖励（WorldbossdataData.rewardPoolId/rewardNum -> Type=1）
func BuildWorldBossSettleRewards(cfg *config.ConfigManager, seasonID, point int32, boss *config.WorldBossBossConfig, rnd *mathrand.Rand) []*pb.Reward {
	if cfg == nil {
		return nil
	}
	if rnd == nil {
		rnd = mathrand.New(mathrand.NewSource(time.Now().UnixNano()))
	}
	var out []*pb.Reward
	appendGrants := func(grants []WorldBossRewardGrant) {
		for _, g := range grants {
			if g.DefID <= 0 || g.Count <= 0 {
				continue
			}
			out = append(out, &pb.Reward{
				DefId: proto.Int32(g.DefID),
				Count: proto.Int32(g.Count),
				Type:  proto.Int32(g.Type),
			})
		}
	}

	if tier, ok := cfg.WorldBossRankRewardForPoint(seasonID, point); ok && tier != nil {
		for _, pair := range tier.RewardPairs() {
			appendGrants(ExpandWorldBossRewardPool(cfg, pair[0], pair[1], WorldBossRewardTypeRank, rnd))
		}
	}
	if boss != nil {
		n := len(boss.RewardPoolID)
		if len(boss.RewardNum) < n {
			n = len(boss.RewardNum)
		}
		for i := 0; i < n; i++ {
			appendGrants(ExpandWorldBossRewardPool(cfg, boss.RewardPoolID[i], boss.RewardNum[i], WorldBossRewardTypeJoin, rnd))
		}
	}
	return out
}

// BuildWorldBossTeamSnapshot 为世界 Boss 单支接力小队构造与普通编队同源的战斗快照与 BattleSquad。
// teamIdx 为 0 基队号（对应 Squad.Id = teamIdx + 1）；每个槽位 Position 按 1..4 本地化供引擎站位。
func BuildWorldBossTeamSnapshot(src SquadDataSource, uid int32, team []*model.WorldBossAG, teamIdx int, rejectionEnabled bool) (*combat.SquadInput, *pb.BattleSquad) {
	if src == nil || uid <= 0 || len(team) == 0 {
		return nil, nil
	}
	side := combat.SidePlayerFor(uid)
	allAGs := src.GetPlayerArmorGirls(uid)
	byTable := make(map[int32]*model.ArmorGirl, len(allAGs))
	for _, ag := range allAGs {
		if ag == nil {
			continue
		}
		if _, exists := byTable[ag.TableID]; !exists {
			byTable[ag.TableID] = ag
		}
	}

	sortedTeam := make([]*model.WorldBossAG, 0, len(team))
	for _, slot := range team {
		if slot != nil && slot.TableID > 0 {
			sortedTeam = append(sortedTeam, slot)
		}
	}
	sort.Slice(sortedTeam, func(i, j int) bool {
		return sortedTeam[i].Position < sortedTeam[j].Position
	})

	playerEquips := src.GetPlayerEquips(uid)

	agList := make([]*pb.BattleArmorGirl, 0, len(sortedTeam))
	usedPos := make(map[int32]bool, maxSquadSlots)
	for i, slot := range sortedTeam {
		ag := byTable[slot.TableID]
		if ag == nil {
			continue
		}
		localPos := int32(i + 1)
		if slot.Position > 0 {
			p := ((slot.Position - 1) % maxSquadSlots) + 1
			if !usedPos[p] {
				localPos = p
			}
		}
		for usedPos[localPos] {
			localPos++
		}
		if localPos > maxSquadSlots {
			continue
		}
		usedPos[localPos] = true
		if bag := buildBattleArmorGirl(uid, ag, localPos, side, src, playerEquips); bag != nil {
			agList = append(agList, bag)
		}
	}
	if len(agList) == 0 {
		return nil, nil
	}

	supportType, supportEnergy := src.GetSupportAuto(uid)
	squad := &pb.BattleSquad{
		Id:            proto.Int32(int32(teamIdx + 1)),
		ArmorGirls:    agList,
		SupportType:   proto.Int32(supportType),
		SupportEnergy: proto.Int32(supportEnergy),
	}
	snap, _ := buildSquadSnapshotFromBags(src, uid, 0, squad, rejectionEnabled)
	if snap == nil || len(snap.Units) == 0 {
		return nil, nil
	}
	return snap, squad
}
