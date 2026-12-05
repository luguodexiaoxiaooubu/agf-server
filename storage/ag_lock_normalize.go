package storage

// ============================================================================
// 战姬实例锁定标记归一（t66，t61 repair-round-2）
//
// 根因：CreatePlayer 种子曾把两名初始战姬（table_id 10000001 妮欧 /
// 10000011 布鲁）写成 IsLock=true（t61 已把种子改为 false：
// store.go CreatePlayer），而已落盘的老分片仍持有 is_lock=true。
// 客户端读到 isLock=true 即显示锁图标且拒绝强化/进阶。
//
// 服务端约定：这两个 table_id 的 is_lock=true 一律视为种子污染，
// 加载期一次性归一为 false。范围圈定种子爆炸半径：
// 其他 table_id 的 is_lock=true 视为用户主动锁，一律不动。
// 所有实例进入 store 的路径（AddPlayerArmorGirl、存档 Load 的
// applySnapshotLocked / mergeShardLocked）都调用本归一函数，并累计
// 计数器 —— 与 armorgirl_star.go 的星级归一、
// equip_suit_normalize.go 的 suitId 归一完全同构。
// ============================================================================

import (
	"log"
	"sync/atomic"

	"server/model"
)

var armorGirlLockNormalizeCount int64

// NormalizeArmorGirlLock 把种子污染战姬的 is_lock=true 归一为 false；
// 返回是否发生修正。
//
// 以下情形一律【零改动】并返回 false：
//   - ag == nil；
//   - !ag.IsLock —— 未锁定实例幂等，绝不动数值；
//   - ag.TableID 不在 {10000001, 10000011} —— 非种子战姬的
//     is_lock=true 视为用户主动锁，绝不误伤。
func NormalizeArmorGirlLock(ag *model.ArmorGirl) bool {
	if ag == nil || !ag.IsLock {
		return false
	}
	switch ag.TableID {
	case 10000001, 10000011:
	default:
		return false
	}
	atomic.AddInt64(&armorGirlLockNormalizeCount, 1)
	log.Printf("[STORE] normalized armor girl is_lock=true -> false (t61 seed): uid=%d guid=%d tableId=%d",
		ag.PlayerUID, ag.GUID, ag.TableID)
	ag.IsLock = false
	return true
}

// ArmorGirlLockNormalizeCount 返回进程内累计归一成功次数（测试/监控用）。
func ArmorGirlLockNormalizeCount() int64 {
	return atomic.LoadInt64(&armorGirlLockNormalizeCount)
}

func starterLockNormalizedMetaValue(done bool) int64 {
	if done {
		return 1
	}
	return 0
}
