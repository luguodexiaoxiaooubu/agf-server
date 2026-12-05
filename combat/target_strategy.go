package combat

import "sort"

// TargetPriority 自动战斗「目标优先级策略」（t5）。
//
// 字段来源（t2 取证 docs/agent_cache/module_notes/autobattle_persistence_strategy_forensics.md）：
//   - 客户端 AutoConf.bossFilter（client_dump/protos/Msg.proto:700 "optional int32 bossFilter = 2"；
//     战斗内由 6032 SetAutoConfBoss 的 AutoConf.bossFilter 下发，PlayerAndMall.proto:603）；
//   - 取值：0/缺省 = 不介入；1 = 优先头目（Boss/精英）；2 = 优先傀儡群（非 Boss 小兵）。
//
// 「头目」的服务端既有判定只有 CombatFighter.IsBoss（types.go:225 "BOSS 单位（EnemyData.isElite == 2）"，
// 由 engine.go:360 isBoss := eCfg.IsElite == 2 填充），本文件不引入新的 boss 判定来源。
//
// 优先级次序（同一 rank 内仍以位置升序为唯一确定性次序，与客户端 marklist 同序）：
//   - 头目优先：rank0 = IsBoss 的存活单位（位置升序） → rank1 = 其余存活单位（位置升序）
//   - 傀儡优先：rank0 = 非 IsBoss 的存活单位（位置升序） → rank1 = IsBoss 的存活单位（位置升序）
//   - 不介入：全部 rank0，即既有 ChooseTargets 的位置升序（行为完全不变）。
//
// 明确**不**实现的客户端规则（避免臆造行为）：
//   - 客户端 CombatMainController.lua:2456-2557 的 HP%/最大生命排序（selectAutoPriority 1~4）
//     服务端历来未实现，本策略只在同 rank 内保留位置升序，不引入生命值排序；
//   - bossOnly（必杀仅在 Boss 战释放）属于技能门控而非目标选择，不在本策略范围（归技能策略任务）；
//   - 玩家手选集火目标（6017 selectIndex 路径）不受本策略影响，仍由客户端 targetPos 决定。
type TargetPriority int32

const (
	// TargetPriorityNone 不介入：等价于既有 ChooseTargets 的位置升序（老存档缺键/默认值）。
	TargetPriorityNone TargetPriority = 0
	// TargetPriorityBoss 优先头目：AutoConf.bossFilter == 1。
	TargetPriorityBoss TargetPriority = 1
	// TargetPriorityMinion 优先傀儡群：AutoConf.bossFilter == 2。
	TargetPriorityMinion TargetPriority = 2
)

// TargetPriorityFromBossFilter 把协议字段 AutoConf.bossFilter 归一成策略枚举。
// 非 1/2 的取值一律按「不介入」处理（与客户端 UI 的 0/1/2 三态一致，且保证旧协议行为不变）。
func TargetPriorityFromBossFilter(bossFilter int32) TargetPriority {
	switch bossFilter {
	case 1:
		return TargetPriorityBoss
	case 2:
		return TargetPriorityMinion
	default:
		return TargetPriorityNone
	}
}

// BossFilter 是 TargetPriorityFromBossFilter 的逆映射，供持久层/回包使用。
func (p TargetPriority) BossFilter() int32 {
	switch p {
	case TargetPriorityBoss:
		return 1
	case TargetPriorityMinion:
		return 2
	default:
		return 0
	}
}

// targetPriorityRank 返回单位在给定策略下的优先级名次（0 更优先）。
//
// 不介入策略对任何单位都给 0，因此排序退化为纯位置升序 —— 这是与
// ChooseTargets 保持等价的构造性保证（TestChooseTargetsByPriorityNoneMatchesLegacy 锁定）。
func targetPriorityRank(u *CombatFighter, prio TargetPriority) int {
	switch prio {
	case TargetPriorityBoss:
		if u != nil && u.IsBoss {
			return 0
		}
		return 1
	case TargetPriorityMinion:
		if u != nil && u.IsBoss {
			return 1
		}
		return 0
	default:
		return 0
	}
}

// orderedAliveByPriority 返回按策略名次 + 位置升序排好的存活单位。
//
// 既有规则原样保留：nil 单位与 IsDead 单位一律跳过（与 ChooseTargets 的
// "if u == nil || u.IsDead { continue }" 同规则）；全灭时返回空切片
// （调用方沿用既有 fallback：目标池为空 -> 保持 targetPos=1 / 己方技能用自身位置）。
func orderedAliveByPriority(units map[int32]*CombatFighter, prio TargetPriority) []*CombatFighter {
	type entry struct {
		pos  int32
		rank int
		u    *CombatFighter
	}
	list := make([]entry, 0, len(units))
	for pos, u := range units {
		if u == nil || u.IsDead {
			continue
		}
		list = append(list, entry{pos: pos, rank: targetPriorityRank(u, prio), u: u})
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].rank != list[j].rank {
			return list[i].rank < list[j].rank
		}
		return list[i].pos < list[j].pos
	})
	out := make([]*CombatFighter, 0, len(list))
	for _, it := range list {
		out = append(out, it.u)
	}
	return out
}

// ChooseTargetsByPriority 是 ChooseTargets 的策略版：同一份「按位置下标选目标」语义，
// 只是把候选顺序按 TargetPriority 的名次分组，再取前 amount 个。
//
// amount 语义与 ChooseTargets 完全一致：amount == -1（或 <= 0）= 全部存活单位；
// amount > 0 = 依策略次序取前 amount 个。排序键为 (rank, 位置升序)，无随机、无时间依赖，
// 因此输出对同一输入恒定（deterministic）。
func ChooseTargetsByPriority(units map[int32]*CombatFighter, amount int32, prio TargetPriority) []*CombatFighter {
	out := orderedAliveByPriority(units, prio)
	if amount > 0 && int32(len(out)) > amount {
		out = out[:amount]
	}
	return out
}
