package config

// t13 四系统（补给 / 任务 / 日常作战 / 规划训练）与通行证的活动族配置。
//
// 本文件逐表登记「客户端消费点 → 服务端职责」，全部由 server/data/config
// 下的 Lua 重建 JSON 加载（t11 补给/日常/训练/声望族 + t17 通行证三表）。
//
//  1. ExperienceData_Xls（1 行）—— 规划训练主表（10028 ExperiencePush）
//     客户端 ExperienceDataManager.lua:46-72 读 msg.experience[i].stage 后
//     用 xls.stage_name[stageIndex] 显示关卡名（:216-222 GetStageData）。
//     parameter 是 6 档训练点数阈值（[20,50,70,100,130,150]），reward 与之
//     一一对应（:240-266 GetExperienceRedPoint 按 score 比对 m_RewardList）。
//     unlock 是各阶段的解锁前置训练任务 id（[0,1135,1236,1340,1430]），
//     所以 stage=1 恒解锁，stage>1 需要对应 unlock 任务已领取。
//  2. ExperiencetaskData_Xls（74 行）—— 训练任务链（单链 1120→1440）。
//     taskOrder 是客户端排序键（"01".."74"），beforeTask/nextTask 构成链；
//     服务端只为每个经验表下发「链头 + 已解锁节点」，见 handler/experience.go。
//  3. DarkareaData_Xls（8 行）—— 日常作战「压制暗区」1..8 关。
//     客户端 MapPreLoadControl.lua:563-564 与 MapDataControl.lua:695 对
//     mapType == EnumBattle.DarkArea(11) 的 section 直接取 .scene / .battleId，
//     不走 MapData_Xls。因此 6001 EnterSection 必须能识别这 8 个 sectionId
//     并给出配表 battleId(28810001..8) 与 scene("8019")，否则退化成序章布局。
//  4. PrestigebuffData_Xls（58 行）—— 声望等级增益表（按 10000 分比步长计算 5 类声望效果）。
//  5. PrestigeData_Xls（60 行）—— 5 类声望 × 12 级。type→itemID 映射
//     1→1013 / 2→1014 / 3→1015 / 4→1016 / 5→1017，与 ItemshowData 的
//     声望条目一致；8001 TaskListPush 的 RENOWN.renownId 必须填 itemID
//     （客户端 Utility.GetItemCount 对 ITEM_TYPE.PRESTIGE 走
//     PrestigeDataManager.GetTypeNum(item.id)），num/level 由累计声望反推，
//     满级判据 upgradeNeed == -1。
//  6. EventpassgroupData_Xls（1 行）/ EventpassData_Xls（3 行）/
//     EventpasslevelData_Xls（60 行）—— 通行证（12014 的 PASSPORT(2) 配置）。
//     客户端 UIPassportCtrl.lua:68-72 直接 config.bg1 无 nil 守卫，
//     m_PassportData 只能由 12014 Push 填充 ⇒ 必须下发。
//     bg1/bg2/bg3 由 group 的 passBg/adBg/passBanner 映射（t17 核定）。

import (
	"fmt"
	"path/filepath"
	"sort"
)

// ExperienceConfig 对应 ExperienceData_Xls（规划训练主表，1 行）。
type ExperienceConfig struct {
	ID int32 `json:"id"`
	// Unlock 是各阶段解锁所需的前置训练任务 id（stage 1..N，0 表示无条件）。
	Unlock LooseIntList `json:"unlock"`
	// Parameter 是训练点数阈值（升序），与 Reward 一一对应。
	Parameter LooseIntList `json:"parameter"`
	// Reward 是按阈值档位的奖励（客户端 reward_show 与之同序）。
	Reward []EventTaskReward `json:"reward"`
	// StageName 是各阶段展示名（本地化 key）。
	StageName []string `json:"stage_name"`
}

// ExperienceTaskConfig 对应 ExperiencetaskData_Xls（训练任务链，74 行）。
type ExperienceTaskConfig struct {
	ID         int32             `json:"id"`
	FunType    int32             `json:"funType"`
	Parameter  LooseIntList      `json:"parameter"`
	TaskOrder  string            `json:"taskOrder"`
	Title      string            `json:"title"`
	Rewards    []EventTaskReward `json:"rewards"`
	BeforeTask int32             `json:"beforeTask"`
	NextTask   int32             `json:"nextTask"`
	JumpType   int32             `json:"jumpType"`
	Page       int32             `json:"page"`
	JumpParam  int32             `json:"jumpParam"`
	JumpParam2 int32             `json:"jumpParam2"`
}

// DarkAreaConfig 对应 DarkareaData_Xls（压制暗区 8 关）。
type DarkAreaConfig struct {
	ID        int32        `json:"id"`
	Group     int32        `json:"group"`
	EnterCost LooseIntList `json:"enterCost"`
	Power     int32        `json:"power"`
	Title     string       `json:"title"`
	EnTitle   string       `json:"enTitle"`
	// LockDescription / UnlockID 是解锁条件（1 关无条件，2..8 需前置）。
	LockDescription string `json:"lockdescription"`
	UnlockID        int32  `json:"unlockId"`
	// Scene / BattleID 是客户端进图真源（不走 MapData_Xls）。
	Scene       string       `json:"scene"`
	BattleID    int32        `json:"battleId"`
	Enemys      LooseIntList `json:"enemys"`
	BossDisplay int32        `json:"bossDisplay"`
}

// DarkAreaGroupConfig 对应 DarkareagroupData_Xls（1 行）。
type DarkAreaGroupConfig struct {
	ID      int32        `json:"id"`
	Note    string       `json:"note"`
	Leves   LooseIntList `json:"leves"`
	Section int32        `json:"section"`
}

// PrestigeConfig 对应 PrestigeData_Xls（5 类声望 × 12 级）。
type PrestigeConfig struct {
	ID          int32  `json:"id"`
	ItemID      int32  `json:"itemID"`
	Type        int32  `json:"type"`
	Lv          int32  `json:"lv"`
	UpgradeNeed int32  `json:"upgradeNeed"`
	ResName     string `json:"resName"`
	RoleName    string `json:"roleName"`
	Line        string `json:"line"`
	Buff        int32  `json:"buff"`
}

// PrestigeBuffConfig 对应 PrestigebuffData_Xls（58 行）。
type PrestigeBuffConfig struct {
	ID    int32  `json:"id"`
	Name  string `json:"name"`
	Desc  string `json:"desc"`
	Param int32  `json:"param"`
}

// EventPassGroupConfig 对应 EventpassgroupData_Xls（1 行）。
type EventPassGroupConfig struct {
	ID int32 `json:"id"`
	// Note 是组展示名：t17 重建的 JSON 没有该列（EventpassgroupData_Xls.lua 真源
	// 亦无 note 字段），保留空串；ACTIVITYCONFIG.name 是 required string，
	// handler 侧用组 id 拼一个可读名兜底。
	Note         string       `json:"note"`
	ContainPass  LooseIntList `json:"containPass"`
	PassTask     int32        `json:"passTask"`
	ExpID        int32        `json:"expId"`
	CoinID       int32        `json:"coinId"`
	OpenTime     int64        `json:"openTime"`
	EndTime      int64        `json:"endTime"`
	PassBg       string       `json:"passBg"`
	AdBg         string       `json:"adBg"`
	PassBanner   string       `json:"passBanner"`
	PassRewardBg string       `json:"passRewardBg"`
	// t74：新版通行证（M26 310000s）所需的列。EventpassgroupData_Xls.json 里
	// 本就有 levelCost(66300612 升级道具) / passbuyStore(66000001 购买商品) /
	// passStore(63000016 兑换商店)，310007 GetPassNewGroupConfig_S2C 直接映射。
	LevelCost    int32        `json:"levelCost"`
	PassbuyStore int32        `json:"passbuyStore"`
	PassStore    LooseIntList `json:"passStore"`
	// OfflineCycle 非 nil 表示本组已按 t17「离线复刻周期」改写过
	// OpenTime/EndTime（原运营周期早已过期，用户明确授权按新周期离线开放）。
	// 该字段只存在于内存，不参与 JSON 编解码，配置表文件保持原样。
	OfflineCycle *OfflinePassCycle `json:"-"`
}

// EventPassConfig 对应 EventpassData_Xls（3 行：免费 + 两种高级）。
type EventPassConfig struct {
	ID            int32  `json:"id"`
	PassTitle     string `json:"passTitle"`
	PassType      int32  `json:"passType"`
	PassIcon      string `json:"passIcon"`
	PurchaseCost  int32  `json:"purchaseCost"`
	CashCost      int32  `json:"cashCost"`
	PassID        int32  `json:"passId"`
	PassGoodsID   int32  `json:"passGoodsId"`
	ExtraMoney    int32  `json:"extraMoney"`
	ExpPromote    int32  `json:"expPromote"`
	AchieveLevels int32  `json:"achieveLevels"`
	BelongPass    int32  `json:"belongPass"`
	// PurchaseReward 是购买通行证附赠奖励：t17 重建的 JSON 里**没有**这一列
	// （EventpassData_Xls.lua 真源也只有 12 列，见 work/_gen_passport.py），
	// 因此保持空切片，客户端 PASS 面板对空 repeated 字段安全。
	PurchaseReward []EventTaskReward `json:"purchaseReward"`
}

// EventPassLevelConfig 对应 EventpasslevelData_Xls（60 行）。
type EventPassLevelConfig struct {
	ID         int32             `json:"id"`
	LevelNum   int32             `json:"levelNum"`
	PassLevel  string            `json:"passLevel"`
	BelongPass int32             `json:"belongPass"`
	RequireExp int32             `json:"requireExp"`
	WetherBest int32             `json:"wetherBest"`
	Reward     []EventTaskReward `json:"reward"`
}

func (m *ConfigManager) loadT13TablesAndIndexes(actualDir string) error {
	tabs := []error{
		loadHomeTable(filepath.Join(actualDir, "ExperienceData_Xls.json"), &m.experienceConfigs, "ExperienceData_Xls", 1),
		loadHomeTable(filepath.Join(actualDir, "ExperiencetaskData_Xls.json"), &m.experienceTasks, "ExperiencetaskData_Xls", 70),
		loadHomeTable(filepath.Join(actualDir, "DarkareaData_Xls.json"), &m.darkAreas, "DarkareaData_Xls", 8),
		loadHomeTable(filepath.Join(actualDir, "DarkareagroupData_Xls.json"), &m.darkAreaGroups, "DarkareagroupData_Xls", 1),
		loadHomeTable(filepath.Join(actualDir, "PrestigeData_Xls.json"), &m.prestiges, "PrestigeData_Xls", 60),
		loadHomeTable(filepath.Join(actualDir, "PrestigebuffData_Xls.json"), &m.prestigeBuffs, "PrestigebuffData_Xls", 58),
		loadHomeTable(filepath.Join(actualDir, "EventpassgroupData_Xls.json"), &m.eventPassGroups, "EventpassgroupData_Xls", 1),
		loadHomeTable(filepath.Join(actualDir, "EventpassData_Xls.json"), &m.eventPasses, "EventpassData_Xls", 3),
		loadHomeTable(filepath.Join(actualDir, "EventpasslevelData_Xls.json"), &m.eventPassLevels, "EventpasslevelData_Xls", 60),
	}
	for _, err := range tabs {
		if err != nil {
			return err
		}
	}

	// 反查索引 1：声望 itemID -> 该类型的全部等级行（按 lv 升序）。
	// 8001 的 RENOWN.renownId 用 itemID（见文件头 §5），反推等级需按 lv 遍历。
	m.prestigeByItemID = make(map[int32][]*PrestigeConfig, len(m.prestiges))
	for _, row := range m.prestiges {
		if row == nil {
			continue
		}
		m.prestigeByItemID[row.ItemID] = append(m.prestigeByItemID[row.ItemID], row)
	}
	for id := range m.prestigeByItemID {
		rows := m.prestigeByItemID[id]
		sort.Slice(rows, func(i, j int) bool { return rows[i].Lv < rows[j].Lv })
	}

	// 反查索引 2：训练任务链头（beforeTask == 0）。10028 的 experience 必须从
	// 链头开始逐级解锁，链头缺失会让训练面板恒空。
	m.experienceChainHeads = m.experienceChainHeads[:0]
	for _, row := range m.experienceTasks {
		if row == nil || row.BeforeTask != 0 {
			continue
		}
		m.experienceChainHeads = append(m.experienceChainHeads, row.ID)
	}
	sort.Slice(m.experienceChainHeads, func(i, j int) bool { return m.experienceChainHeads[i] < m.experienceChainHeads[j] })
	if len(m.experienceTasks) > 0 && len(m.experienceChainHeads) == 0 {
		return fmt.Errorf("ExperiencetaskData_Xls 没有 beforeTask==0 的链头（Lua 重建对账失败）")
	}

	// 反查索引 3：通行证组 -> 其下 pass 明细 id（containPass 顺序）。
	m.eventPassIDsByGroup = make(map[int32][]int32, len(m.eventPassGroups))
	for _, g := range m.eventPassGroups {
		if g == nil {
			continue
		}
		ids := make([]int32, 0, len(g.ContainPass))
		for _, id := range g.ContainPass {
			ids = append(ids, id)
		}
		m.eventPassIDsByGroup[g.ID] = ids
	}

	// 新版通行证族（Battlepassnew* 四表）加载。
	return m.loadBattlePassNewConfigs(actualDir)
}

func (m *ConfigManager) applyAllOfflinePassCyclesLocked(actualDir string) error {
	// 通行证族：过期组按 "old:<id>" / "new:<id>" 分键套用 v2 离线复刻周期（t17 / S-P1-1）。
	// 放在索引构建之后，保证 12014/15000/310007 等所有消费方读到的都是同一份生效窗口且互不覆盖。
	// LoadAllConfigs 已持有 m.mu 写锁，必须走不再加锁的内部入口。
	if err := m.applyOfflinePassCyclesLocked(actualDir); err != nil {
		return err
	}
	if err := m.applyOfflineBattlePassNewCyclesLocked(actualDir); err != nil {
		return err
	}
	return nil
}

// GetExperienceConfig 返回训练主表行。
func (m *ConfigManager) GetExperienceConfig(id int32) (*ExperienceConfig, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	row, ok := m.experienceConfigs[id]
	return row, ok && row != nil
}

// ExperienceConfigIDs 返回训练主表主键升序。
func (m *ConfigManager) ExperienceConfigIDs() []int32 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.sortedStaticCachesReady {
		return cloneSlice(m.experienceConfigIDsSorted)
	}
	return buildSortedNonNilKeys(m.experienceConfigs)
}

// GetExperienceTask 返回训练任务行。
func (m *ConfigManager) GetExperienceTask(id int32) (*ExperienceTaskConfig, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	row, ok := m.experienceTasks[id]
	return row, ok && row != nil
}

// ExperienceChainHeads 返回训练任务链头（beforeTask==0）升序。
func (m *ConfigManager) ExperienceChainHeads() []int32 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]int32, len(m.experienceChainHeads))
	copy(out, m.experienceChainHeads)
	return out
}

// GetDarkArea 返回压制暗区关卡行（sectionId 1..8）。
func (m *ConfigManager) GetDarkArea(id int32) (*DarkAreaConfig, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	row, ok := m.darkAreas[id]
	return row, ok && row != nil
}

// DarkAreaIDs 返回暗区关卡升序。
func (m *ConfigManager) DarkAreaIDs() []int32 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.sortedStaticCachesReady {
		return cloneSlice(m.darkAreaIDsSorted)
	}
	return buildSortedNonNilKeys(m.darkAreas)
}

// GetDarkAreaGroup 返回暗区分组行。
func (m *ConfigManager) GetDarkAreaGroup(id int32) (*DarkAreaGroupConfig, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	row, ok := m.darkAreaGroups[id]
	return row, ok && row != nil
}

// PrestigeItemIDs 返回 5 类声望的 itemID 升序（1013..1017）。
func (m *ConfigManager) PrestigeItemIDs() []int32 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.sortedStaticCachesReady {
		return cloneSlice(m.prestigeItemIDsSorted)
	}
	return buildSortedPrestigeItemIDs(m.prestigeByItemID)
}

// PrestigeLevelsForItem 返回某类声望的 12 级行（按 lv 升序）。
func (m *ConfigManager) PrestigeLevelsForItem(itemID int32) []*PrestigeConfig {
	m.mu.RLock()
	defer m.mu.RUnlock()
	rows := m.prestigeByItemID[itemID]
	out := make([]*PrestigeConfig, len(rows))
	copy(out, rows)
	return out
}

// PrestigeLevelFor 按累计声望值反推等级（1..12）与当前级内进度。
//
// 语义与客户端 UIMissionCtrl.lua:661-700 一致：逐级累加 upgradeNeed 作为
// 升到下一级的阈值，满级（upgradeNeed == -1）后不再升。
func (m *ConfigManager) PrestigeLevelFor(itemID, num int32) (level int32, cur int32) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	rows := m.prestigeByItemID[itemID]
	if len(rows) == 0 {
		return 1, num
	}
	remain := num
	for _, row := range rows {
		if row.UpgradeNeed < 0 {
			// 满级：全部剩余声望都算在当前级。
			return row.Lv, remain
		}
		if row.UpgradeNeed == 0 {
			continue
		}
		if remain < row.UpgradeNeed {
			return row.Lv, remain
		}
		remain -= row.UpgradeNeed
	}
	last := rows[len(rows)-1]
	return last.Lv, remain
}

// TaskTypeCardActivity 对应客户端 CONST.MISSION_TYPE.Activity = 10（翻牌子活动任务）。
const TaskTypeCardActivity int32 = 10

// cardActivityOpenForTest 仅供 tests/server 打开 type=10 任务可见/可领门的测试开关；
// 生产恒为 false（下述 IsCardActivityOpen 的 fail-closed 语义不变）。
var cardActivityOpenForTest bool

// SetCardActivityOpenForTest 仅供 server/tests 使用：临时打开翻牌活动任务的可见性，
// 返回恢复闭包（t.Cleanup/defer 调用还原），严禁生产路径调用。
func SetCardActivityOpenForTest(open bool) func() {
	prev := cardActivityOpenForTest
	cardActivityOpenForTest = open
	return func() { cardActivityOpenForTest = prev }
}

// IsCardActivityOpen 报告推广/翻牌子活动（PROMOTION_TYPE.Card_ACTIVITY = 15）是否开启。
// 19001/19004 翻牌活动当前未开启，活动任务（type=10，如 110001..110007）不向客户端下发、
// 也不可领取，避免客户端第 5 页签隐藏却在主界面亮起幽灵红点。
func IsCardActivityOpen() bool {
	return cardActivityOpenForTest
}

// IsTaskVisibleForClient 报告指定任务在当前活动开启状态下是否应对客户端可见与可领。
func IsTaskVisibleForClient(cfg *TaskConfig) bool {
	if cfg == nil {
		return true
	}
	if cfg.Type == TaskTypeCardActivity && !IsCardActivityOpen() {
		return false
	}
	return true
}

// 5 类声望条目（PrestigeData_Xls.itemID）与对应 PrestigebuffData_Xls 效果口径。
const (
	PrestigeItemEquipCritProb int32 = 1013 // type=1: 装备强化额外经验值概率 +0.5%..5% (104001..104011)
	PrestigeItemAGBattleExp   int32 = 1014 // type=2: 战姬战斗经验 +1%..10% (103001..103011)
	PrestigeItemPowerLimit    int32 = 1015 // type=3: 能源最大容量 +2..20 (101001..101011)
	PrestigeItemBattleGold    int32 = 1016 // type=4: 战斗获得资金 +1%..10% (105001..105011)
	PrestigeItemEquipExp      int32 = 1017 // type=5: 装备强化经验 +1%..10% (102001..102011)
)

// PrestigeBuffBonusBps 按声望条目与当前等级查 PrestigeData_Xls.buff -> PrestigebuffData_Xls，
// 返回以万分比（10000 = 100%；对 1015 为点数×10000）计的总增益值。
// Lv1（xx001「无增益」）返回 0；Lv2..Lv11 随档位线性递增，Lv12 沿用 Lv11 满级档。
func (m *ConfigManager) PrestigeBuffBonusBps(itemID, level int32) int32 {
	if m == nil || itemID <= 0 || level <= 1 {
		return 0
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	rows := m.prestigeByItemID[itemID]
	if len(rows) == 0 {
		return 0
	}
	var buffID int32
	for _, row := range rows {
		if row != nil && row.Lv == level {
			buffID = row.Buff
			break
		}
	}
	if buffID <= 0 {
		if last := rows[len(rows)-1]; last != nil && level > last.Lv {
			buffID = last.Buff
		}
	}
	if buffID <= 0 {
		return 0
	}
	steps := (buffID % 100) - 1
	if steps <= 0 {
		return 0
	}
	// Lv11 行（xx011）在配表中 param=0，单档步长存放在同族 Lv1..Lv10（取 xx002 或当前行）。
	var stepParam int32
	if curBuff := m.prestigeBuffs[buffID]; curBuff != nil && curBuff.Param > 0 {
		stepParam = curBuff.Param
	} else {
		lv2ID := (buffID/100)*100 + 2
		if lv2Buff := m.prestigeBuffs[lv2ID]; lv2Buff != nil && lv2Buff.Param > 0 {
			stepParam = lv2Buff.Param
		}
	}
	if stepParam <= 0 {
		return 0
	}
	return steps * stepParam
}

// PrestigePowerLimitBonus 返回 1015 声望等级对应的能源最大容量增量（+0..+20）。
func (m *ConfigManager) PrestigePowerLimitBonus(level int32) int32 {
	bps := m.PrestigeBuffBonusBps(PrestigeItemPowerLimit, level)
	if bps <= 0 {
		return 0
	}
	return bps / 10000
}

// ExperienceStageTaskIDs 返回训练阶段 stage（1 基）包含的任务 id（taskOrder 升序）。
//
// 【阶段划分的真源与口径（实测对账通过）】
//
//	ExperienceData_Xls[1].unlock = {0, 1135, 1236, 1340, 1430}
//
// unlock 的长度 = 阶段数（5）。unlock[i] 是第 i+1 阶段的**上界链尾**，
// 而 unlock[i] **本阶段的下界是 unlock[i-1]（含）之后**：
//
//	stage 1: id ∈ (0, 1135]   → 16 条（1120..1135）
//	stage 2: id ∈ (1135,1236] → 17 条（1220..1236）
//	stage 3: id ∈ (1236,1340] → 20 条（1320..1340，1323 缺行）
//	stage 4: id ∈ (1340,1430] → 11 条（1420..1430）
//	stage 5: id ∈ (1430, +∞)  → 10 条（1431..1440）
//
// 合计 16+17+20+11+10 = 74 = ExperiencetaskData_Xls 全表行数，
// 且各阶段严格互斥（每个 id 只属于一个 stage，守护用例
// TestExperiencePushTaskChainContinuous 会断言这一点）。
//
// 【为什么用 id 区间而不是 nextTask 顺链】
// 表里有数据缺口（1236→1320 之间整个 1237..1319 段缺失，且 1323 单独缺行），
// 顺链会在缺口处断掉、把后续任务全丢；用 id 区间只依赖 unlock 一列，
// 与客户端 ExperienceDataManager.GetStageLock/BuildStage 的口径一致。
func (m *ConfigManager) ExperienceStageTaskIDs(expID int32) [][]int32 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	cfg, ok := m.experienceConfigs[expID]
	if !ok || cfg == nil || len(cfg.Unlock) == 0 {
		return nil
	}
	bounds := cfg.Unlock
	if len(m.experienceTasks) == 0 {
		return nil
	}
	out := make([][]int32, 0, len(bounds))
	for i := range bounds {
		lo := bounds[i] // 本阶段闭区间下界（含）
		hi := int32(0)  // 上界（含）；0 表示无上界（末阶段）
		if i+1 < len(bounds) {
			hi = bounds[i+1]
		} else {
			// 末阶段：上界取全表最大 id，保证不漏行。
			for id := range m.experienceTasks {
				if id > hi {
					hi = id
				}
			}
		}
		var ids []int32
		for id, row := range m.experienceTasks {
			if row == nil {
				continue
			}
			if id <= lo || id > hi {
				continue
			}
			ids = append(ids, id)
		}
		sort.Slice(ids, func(a, b int) bool {
			return m.experienceTasks[ids[a]].TaskOrder < m.experienceTasks[ids[b]].TaskOrder
		})
		out = append(out, ids)
	}
	return out
}

// ExperienceTaskChain 返回从链头到链尾的完整任务序（10028 的 tasks 顺序真源）。
func (m *ConfigManager) ExperienceTaskChain(headID int32) []int32 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	seen := make(map[int32]bool, len(m.experienceTasks))
	out := make([]int32, 0, 32)
	for id := headID; id > 0 && !seen[id]; {
		row, ok := m.experienceTasks[id]
		if !ok || row == nil {
			break
		}
		seen[id] = true
		out = append(out, id)
		id = row.NextTask
	}
	return out
}

// EventPassGroupIDs 返回通行证组主键升序。
func (m *ConfigManager) EventPassGroupIDs() []int32 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.eventPassGroupIDsLocked()
}

// eventPassGroupIDsLocked 返回通行证组主键升序；调用方必须已经持有 m.mu。
func (m *ConfigManager) eventPassGroupIDsLocked() []int32 {
	if m.sortedStaticCachesReady {
		return cloneSlice(m.eventPassGroupIDsSorted)
	}
	out := make([]int32, 0, len(m.eventPassGroups))
	for id, row := range m.eventPassGroups {
		if row != nil {
			out = append(out, id)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func snapshotEventPassGroup(row *EventPassGroupConfig) *EventPassGroupConfig {
	if row == nil {
		return nil
	}
	snapshot := *row
	if row.ContainPass != nil {
		snapshot.ContainPass = append(LooseIntList(nil), row.ContainPass...)
	}
	if row.PassStore != nil {
		snapshot.PassStore = append(LooseIntList(nil), row.PassStore...)
	}
	if row.OfflineCycle != nil {
		cycle := *row.OfflineCycle
		snapshot.OfflineCycle = &cycle
	}
	return &snapshot
}

// GetEventPassGroup 返回通行证组行。
func (m *ConfigManager) GetEventPassGroup(id int32) (*EventPassGroupConfig, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	row, ok := m.eventPassGroups[id]
	if !ok || row == nil {
		return nil, false
	}
	return snapshotEventPassGroup(row), true
}

// GetEventPass 返回通行证明细行。
func (m *ConfigManager) GetEventPass(id int32) (*EventPassConfig, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	row, ok := m.eventPasses[id]
	return row, ok && row != nil
}

// AllEventPasses 返回全部通行证明细行（按 id 升序）。
//
// 用途：通行证商店 66000001 的货源只能由 EventpassData 的 passGoodsId /
// extraMoney 显式给出（GoodsData 里没有 store 列），见
// server/handler/store_shelf_source.go。
func (m *ConfigManager) AllEventPasses() []*EventPassConfig {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.sortedStaticCachesReady {
		return cloneSlice(m.eventPassesSorted)
	}
	return buildSortedNonNilValues(m.eventPasses, func(v *EventPassConfig) int32 { return v.ID })
}

// EventPassIDsForGroup 返回某组下的 pass 明细 id（containPass 顺序）。
func (m *ConfigManager) EventPassIDsForGroup(groupID int32) []int32 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	ids := m.eventPassIDsByGroup[groupID]
	out := make([]int32, len(ids))
	copy(out, ids)
	return out
}

// EventPassLevelsForPass 返回某通行证的等级奖励行（按 levelNum 升序）。
func (m *ConfigManager) EventPassLevelsForPass(passID int32) []*EventPassLevelConfig {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.sortedStaticCachesReady {
		return cloneSlice(m.eventPassLevelsByPass[passID])
	}
	rows := make([]*EventPassLevelConfig, 0, 20)
	for _, row := range m.eventPassLevels {
		if row == nil || row.BelongPass != passID {
			continue
		}
		rows = append(rows, row)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].LevelNum < rows[j].LevelNum })
	return rows
}
