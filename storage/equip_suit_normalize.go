package storage

// ============================================================================
// 装备实例套装 id 归一（t25，仓库卡死根因修复）
//
// 根因（详见 docs/agent_cache/module_notes/warehouse_backpack_crash_t24.md）：
// 客户端 Utility.FilterEquip（Common/Utility.lua:13069-13157）在 :13095 直接做
//
//	local suitIndex = EquipsuitData_Xls.GetExcelData(data.equip.suitId).displayOrder
//
// 没有任何 nil 守卫。EquipsuitData_Xls 只有 1201~1219（无 0 行），因此实例
// suitId=0 或任何非法值时 GetExcelData 返回 nil，紧接着 ":6546: attempt to
// index a nil value" 抛 LuaException —— 它发生在 _MainPanelShiftStep2 →
// ContrlInit 的【协程 PCall】里（不在 UpdateBeat 的 pcall 内），所以：
//  1. 仓库面板渲染中断，:_CheckClickMask/_CloseUIInterludePanel 被跳过；
//  2. paneldata.isopen 已置 true 且无人复位 → OpenPanel 在 :1230 直接 return，
//     仓库【再也打不开】（"硬卡死"的真正机制，不是主线程死锁）。
//
// 同一崩点有 5 个调用方（UIBackpackCtrl 仓库 / UIEquipBagCtrl 装备背包 /
// UIEquipChangeCtrl 更换 / UIAGInfo_EquipDIYCtrl DIY / UIMultipleOnHookEndCtrl
// 多倍挂机结算），所以这是"一件坏装备炸五个界面"的通用缺陷。
//
// 服务端约定：持久化/内存中的装备实例 suitId 必须命中 EquipsuitData_Xls。
// 所有实例进入 store 的路径（AddEquip、存档 Load 的 applySnapshotLocked /
// mergeShardLocked）都调用本归一函数，并累计 warning —— 与 armorgirl_star.go
// 的战姬星级归一（task-14）完全同构。
//
// 【不丢弃、不过滤】归一失败（配表本身没有可用 suitId，如序章件 41414142 /
// 41414143 / 41414144 的 suitId 是空列表）时只报信并保持原值，与
// equip_store.go:warnUndisplayableWorn 的纪律一致：过滤只会把上游数据问题
// 藏起来。真正该拒绝的是"新铸造"，见 pve_settle_drops.go 的源头守卫。
// ============================================================================

import (
	"log"
	"sync/atomic"

	"server/config"
	"server/model"
)

var equipSuitNormalizeCount int64

// NormalizeEquipSuitID 把 suitId 不合法的装备实例修正为配表
// EquiplistData_Xls[tableId].suitId[0]；返回是否发生修正。
//
// 以下情形一律【零改动】并返回 false：
//   - e == nil；
//   - cfg == nil / 配表未加载 —— "无从判断"不等于"非法"（storage 的 Load 在
//     main.go:45 早于任何 config 调用执行，绝不能凭空判定）；
//   - cfg.GetEquipSuit(e.SuitID) 命中 —— 合法实例幂等，绝不改数值。
//
// 修正候选必须是 EquiplistData 的 suitId[0]，且它本身要在 EquipsuitData_Xls
// 里命中（防止配表自引用坏值）；否则记一条 error 日志并保持原值。
func NormalizeEquipSuitID(e *model.PlayerEquip, cfg *config.ConfigManager) bool {
	if e == nil || cfg == nil || !cfg.IsLoaded() {
		return false
	}
	if _, ok := cfg.GetEquipSuit(e.SuitID); ok {
		return false
	}
	old := e.SuitID
	if def, ok := cfg.GetEquip(e.TableID); ok && def != nil && len(def.SuitID) > 0 {
		candidate := def.SuitID[0]
		if _, ok := cfg.GetEquipSuit(candidate); ok {
			atomic.AddInt64(&equipSuitNormalizeCount, 1)
			log.Printf("[STORE] normalized equip suitId -> EquiplistData.suitId[0]: equip=%d tableId=%d agid=%d oldSuitId=%d newSuitId=%d",
				e.ID, e.TableID, e.AgID, old, candidate)
			e.SuitID = candidate
			return true
		}
	}
	// 无值可归（配表 suitId 为空 / tableId 不在 EquiplistData）：只报信不丢弃。
	log.Printf("[STORE] equip suitId 无法归一（配表无可用 suitId）: equip=%d tableId=%d agid=%d suitId=%d",
		e.ID, e.TableID, e.AgID, old)
	return false
}

// EquipSuitNormalizeCount 返回进程内累计归一成功次数（测试/监控用）。
func EquipSuitNormalizeCount() int64 {
	return atomic.LoadInt64(&equipSuitNormalizeCount)
}

// MintDropEquipForTest 暴露 mintDropEquipLocked 供跨包用例验证源头守卫（t25-B）。
//
// 与 SetSnapshotPathForTest / ArmorGirlStarNormalizeCount 同属测试支撑面：
// 生产代码不得调用（铸装只经 SettleBattle → buildSettleDropsLocked）。
func (s *Store) MintDropEquipForTest(uid, tableID int32) *model.PlayerEquip {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mintDropEquipLocked(uid, config.GetConfigManager(), tableID, nil)
}
