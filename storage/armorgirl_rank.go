package storage

// ============================================================================
// 战姬实例数据链 rank 归一（Task-Fix-01 / AUDIT 3.3）
//
// 根因：三处生产创建点（store.go CreatePlayer、gacha.go materializeOutcomeLocked、
// pve_settle_drops.go mint）曾把新战姬写成 Rank=1。客户端的激活判定全部是
// "i <= rank"（UIAGRankUpgradeCtrl.lua:741 RefreshNextRank / :476 RefreshRankList，
// 1-based），所以 rank=1 会让第 1 个数据链节点凭空点亮，且
// AGDataManager.CheckStrongMaterialAvailable（:1518-1519 原版规则 rank>0 不可作素材）
// 使这些新战姬立刻不能当升链素材。基线必须是 0（零值）。
//
// 为什么加载期无脑归零是安全的：修复前 4015 把 req.rankList 当【道具 id】校验
// （growth.go 旧 :113-124 PlayerItemCount），客户端送的却是 AG 实例 id
// （RequestCenter.lua:600-607），实际对局中 4015 恒回 4004，不存在真实的升链成果。
// 因此存量 rank 只可能来自那三处硬编码 1 的种子，按 0 归一不会抹掉任何玩家资产。
//
// 与 ag_lock_normalize.go / armorgirl_star.go 完全同构：所有实例进入 store 的路径
// （AddPlayerArmorGirl、applySnapshotLocked、mergeShardLocked）都调用本归一函数
// 并累计计数器。
// ============================================================================

import (
	"log"
	"sync/atomic"

	"server/model"
)

// ArmorGirlRankMax 是战姬数据链（rank）的合法上限。
//
// 依据（全部经 tools/inspect_lua.py 精读闭合 end）：
//   - UIAGRankUpgradeCtrl.lua:394     m_MaxRank = #m_LocalRankData —— 即 AgrankData_Xls
//     该 agId 的行数，实测每 agId 恰好 6 行（num=1..6）⇒ 6；
//   - UIAGRankUpgradeCtrl.lua:360-363 预览文案表覆盖 0..6；
//   - Common/Utility.lua:331          Const.RANK_MAX_LV = 6；
//   - 客户端激活判定是 1-based 的 "i <= rank"（:741 / :476），rank=6 即 6 格全亮。
//
// handler 侧 handler.armorGirlRankMax 必须与本值一致（4002 上限拒绝使用）。
const ArmorGirlRankMax int32 = 6

var armorGirlRankNormalizeCount int64

// NormalizeArmorGirlRank 把 rank 不在合法区间 [0, ArmorGirlRankMax] 的实例夹回
// 合法值；返回是否发生修正。
//
// 以下情形一律【零改动】并返回 false：
//   - ag == nil；
//   - 0 <= ag.Rank <= ArmorGirlRankMax —— 已是合法值，绝不动数值。
//
// 负数按 0 处理；超过上限的脏值夹到上限（客户端 #m_AGRankData 是 6）。
func NormalizeArmorGirlRank(ag *model.ArmorGirl) bool {
	if ag == nil {
		return false
	}
	if ag.Rank >= 0 && ag.Rank <= ArmorGirlRankMax {
		return false
	}
	old := ag.Rank
	if old < 0 {
		ag.Rank = 0
	} else {
		ag.Rank = ArmorGirlRankMax
	}
	atomic.AddInt64(&armorGirlRankNormalizeCount, 1)
	log.Printf("[STORE] normalized armor girl rank out-of-range: uid=%d guid=%d tableId=%d %d -> %d",
		ag.PlayerUID, ag.GUID, ag.TableID, old, ag.Rank)
	return true
}

// ArmorGirlRankSeedReset 把旧的 Rank=1 种子值归 0（一次性存量迁移用）。
//
// 只处理 rank == 1 这一个具体的历史种子值：> 1 理论上只可能来自真实升链，
// 一律不动（保守策略，见 AUDIT 5.2 第二种口径）。返回是否发生修正。
func ArmorGirlRankSeedReset(ag *model.ArmorGirl) bool {
	if ag == nil || ag.Rank != 1 {
		return false
	}
	atomic.AddInt64(&armorGirlRankNormalizeCount, 1)
	log.Printf("[STORE] normalized armor girl rank seed 1 -> 0: uid=%d guid=%d tableId=%d",
		ag.PlayerUID, ag.GUID, ag.TableID)
	ag.Rank = 0
	return true
}

// rankSeedResetMetaValue 把一次性迁移标记编码成 kv_meta 的整数表示（1 已完成 / 0 未执行）。
func rankSeedResetMetaValue(done bool) int64 {
	if done {
		return 1
	}
	return 0
}

// ArmorGirlRankNormalizeCount 返回进程内累计归一成功次数（测试/监控用）。
func ArmorGirlRankNormalizeCount() int64 {
	return atomic.LoadInt64(&armorGirlRankNormalizeCount)
}
