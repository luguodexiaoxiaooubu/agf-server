package storage

// ============================================================================
// 战姬实例星级归一（task-14）
//
// 根因：客户端 AGDataManager.InitXlsData（AGDataManager.lua:124~128）只给
// m_agMaxLvDic 建 1..N 的键；AGDataManager.lua:1256 用 star 去查，
// star==0 时得到 nil，随后比较 nil 直接 LuaException（猫球卡渲染崩溃）。
//
// 服务端约定：持久化/内存中的战姬实例 star 必须 >= 1。所有实例进入 store
// 的路径（AddPlayerArmorGirl、存档 Load）都调用本归一函数，并累计 warning。
// ============================================================================

import (
	"log"
	"sync/atomic"

	"server/model"
)

var armorGirlStarNormalizeCount int64

// NormalizeArmorGirlStar 把 star < 1 的实例修正为 1；返回是否发生修正。
func NormalizeArmorGirlStar(ag *model.ArmorGirl) bool {
	if ag == nil || ag.Star >= 1 {
		return false
	}
	atomic.AddInt64(&armorGirlStarNormalizeCount, 1)
	log.Printf("[STORE] normalized armor girl star<1 -> 1: uid=%d guid=%d tableId=%d oldStar=%d",
		ag.PlayerUID, ag.GUID, ag.TableID, ag.Star)
	ag.Star = 1
	return true
}

// ArmorGirlStarNormalizeCount 返回进程内累计修正次数（测试/监控用）。
func ArmorGirlStarNormalizeCount() int64 {
	return atomic.LoadInt64(&armorGirlStarNormalizeCount)
}
