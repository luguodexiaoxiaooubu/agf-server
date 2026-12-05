package config

// ============================================================================
// t69 章节星数宝箱（CmdID 2007 GetChestReward / 2008 ChapterListPush 的宝箱列）
//
// 真源纪律：server/data/config 下这两张表由 work/_gen_chapterchest.py 从
// client_dump/lua/Game/Excel/*.lua **按 Lua 重建**（t45 抽取截断教训：旧导出
// JSON 的 ChapterData_Xls 连 chapterChest 列都丢了，不可作为归属真源）。
//
// 表一 ChapterchestData_Xls.json —— 宝箱本体（72 行）
//   { id, note, starLevel, boxReward:[{itemid,rewardnum}], desc }
//   族分布（实测）：normal 18(1001-1053) / hard 18(2011-2053)
//                   activity-81 30(81001xxx) / activity-82 6(8200xxxx)
//
// 表二 ChapterData_chapterChest.json —— 章节 -> 宝箱 id 归属（34 章 102 引用）
//   为什么单独出表：server/data/config/ChapterData_Xls.json 是旧导出物，
//   **chapterChest 列在导出时丢失**，按它现算归属永远得到空集合。
//
// 两条铁律级事实（由数据坐实，勿凭直觉改）：
//   1. **归属按章节族共享**：34 章只引用 36 个唯一宝箱，1001-1003 被 8 章共享，
//      而每章在客户端是独立面板、独立领取 ⇒ 服务端必须**逐章持有独立状态**
//      （同一 chestID 在不同章节里可以各领一次，这不是 bug，是上游数据形态）。
//   2. **活动族 36 行不挂任何章节**：8100/8200 两族在 Lua ChapterData.chapterChest
//      里零引用（生成脚本已硬对账）。它们属于活动章系统（尚未实现），
//      G4 要求不挂任何章节；本文件用 validate 把「活动箱混入归属表」变成
//      fail-fast，防止回归。
// ============================================================================

import (
	"encoding/json"
	"fmt"
	"log"
	"path/filepath"
	"strconv"
)

// ChestRewardConfig 是 boxReward 的单条奖励。
type ChestRewardConfig struct {
	ItemID    int32 `json:"itemid"`
	RewardNum int32 `json:"rewardnum"`
}

// ChapterChestConfig 对应 ChapterchestData_Xls 的一行。
type ChapterChestConfig struct {
	ID        int32                `json:"id"`
	Note      string               `json:"note"`
	StarLevel int32                `json:"starLevel"`
	BoxReward []*ChestRewardConfig `json:"boxReward"`
	Desc      string               `json:"desc"`
}

// IsActivityChest 判定活动族宝箱（8100xxxx / 8200xxxx）。
//
// 依据实测族分布：活动两族 id 前缀为 81001xxx / 8200xxxx，而主线族是
// 4 位短 id（1001-2053）。G4 明确活动族不挂章节，这里作为唯一判据。
func IsActivityChest(chestID int32) bool {
	return chestID >= 81000000 && chestID < 83000000
}

func (m *ConfigManager) loadChapterChestTablesLocked(dir string) error {
	var chests map[int32]*ChapterChestConfig
	if err := loadJSONMap(filepath.Join(dir, "ChapterchestData_Xls.json"), &chests); err != nil {
		return fmt.Errorf("failed to load ChapterchestData: %w", err)
	}
	if len(chests) == 0 {
		return fmt.Errorf("ChapterchestData is empty: chapter star chest has no ground truth")
	}

	// 归属表：缺失即 fail-fast。G3「第 2 章起章节状态初始化正确」完全依赖它，
	// 静默降级会让 2 章以后的所有宝箱凭空消失（正是本次要修的缺陷形态）。
	//
	// 注意：本表是「章节 -> [宝箱 id] 列表」，值不是结构体指针，因此不能复用
	// loadJSONMap（其签名是 *map[int32]*T），这里直接解码。
	linkPath := filepath.Join(dir, "ChapterData_chapterChest.json")
	links := make(map[int32][]int32, 64)
	if _, err := streamJSONTopObject(linkPath, func(k string, dec *json.Decoder) error {
		var ids []int32
		if err := dec.Decode(&ids); err != nil {
			return err
		}
		id, convErr := strconv.ParseInt(k, 10, 32)
		if convErr != nil {
			return nil
		}
		links[int32(id)] = ids
		return nil
	}); err != nil {
		return fmt.Errorf("failed to load ChapterData_chapterChest: %w", err)
	}
	if len(links) == 0 {
		return fmt.Errorf("ChapterData_chapterChest is empty: chest ownership has no ground truth")
	}

	// ---- 归属表不变量校验（任一违反即 fail-fast） ----
	for chID, ids := range links {
		for _, cid := range ids {
			if _, ok := chests[cid]; !ok {
				return fmt.Errorf("chapter %d references unknown chest %d (归属表与宝箱本体不同源)", chID, cid)
			}
			// G4：活动族绝不允许挂章节。上游数据当前满足，这里把回归变成启动失败。
			if IsActivityChest(cid) {
				return fmt.Errorf("activity chest %d must not be attached to chapter %d (G4)", cid, chID)
			}
		}
	}

	m.chapterChests = chests
	m.chapterChestLinks = links

	activity := 0
	for id := range m.chapterChests {
		if IsActivityChest(id) {
			activity++
		}
	}
	log.Printf("[CONFIG] ChapterchestData 加载 %d 行（章节归属 %d 章 / 活动族未挂章节 %d 行）",
		len(m.chapterChests), len(m.chapterChestLinks), activity)
	return nil
}

// GetChapterChest 按 id 取宝箱定义。
func (m *ConfigManager) GetChapterChest(chestID int32) (*ChapterChestConfig, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	c, ok := m.chapterChests[chestID]
	return c, ok
}

// ChapterChestIDsForChapter 返回该章归属的宝箱 id（升序）。
//
// 未登记的章节返回 nil（调用方必须允许空 —— 活动章等尚无归属）。
func (m *ConfigManager) ChapterChestIDsForChapter(chapterID int32) []int32 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	ids := m.chapterChestLinks[chapterID]
	if len(ids) == 0 {
		return nil
	}
	out := make([]int32, len(ids))
	copy(out, ids)
	return out
}

// ChapterChestRowCount 返回宝箱本体行数（守护测试对账 72）。
func (m *ConfigManager) ChapterChestRowCount() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.chapterChests)
}

// ChapterChestLinkCount 返回带归属的章节数（守护测试对账 34）。
func (m *ConfigManager) ChapterChestLinkCount() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.chapterChestLinks)
}
