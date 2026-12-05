package storage

import (
	"errors"
	"fmt"
	"math/rand"
	"time"

	"server/config"
	"server/model"
)

// t80-S2/S3：抽卡池状态服务端权威 + 抽奖引擎。
//
// 客户端语义（CardPoolDataMananger.lua:349-417 SetSingleCardPoolTable /
// 677-723 GetAllCardPoolData，t78 档案 §0-§2）：
//   - 池状态（times/score/free/freeTen/firstTen/history/...）全部服务端下发；
//   - 服务端空表时客户端自建全池默认：status=1/free=1/freeTen=1/endTime=-1/
//     firstTen=1/freeForLife=1/freeStartTime=0/freeEndTime=2147483647；
//     服务端种子值与该默认逐项对齐（客户端覆盖式拷贝，缺字段即沿用默认）。
//   - 概率与保底客户端零逻辑：r/sr/ur 万分比 + UP 权重 +
//     specialCharacterProtect 全部按 CardpoolData_Xls 直译掷骰；
//     t4 补：CardPool.star5 系服务端权威当前 5 星概率（整数百分比，
//     UIDrawCardCtrl.lua:1303 与基础值比较展示加成），按 I18n
//     Cardpool_5Star_Probability_Tips「50次招募后每次招募增加2%」
//     渐进：连续未出 5 星达 50 抽后，每抽 +200bp（+2%），10000bp 封顶
//     （第 99 抽必出 5 星）；命中 5 星清零回基础。Star5Pity 为连续
//     未出 5 星计数（持久化，不下发）。旧存档 Star5 曾记计数器，
//     以 Star5V 版本标记归一（见 gachaStateLocked）。
//
// 直译假设与 OPEN（详见 docs/AGFREVIVAL/t80-gacha-open.md）：
//   A1 档位映射 r->rare3/sr->rare4/ur->rare5（rare1/2 无池指向，抽不到是配表事实）；
//   A2 第二套万分比（Probability2）触发条件不明，恒用第一套；
//   A3 UP 命中率 = UPcharacterWeight[0]/10000（万分比惯例），多 UP 按权重比；
//   A4 保底 specialCharacterProtect=N：第 N 次仍未出 specialCharacter 则强制出，
//      命中即清零（计数口径按字面直译）；
//   A5 普通池十连只接受 ticket0；poolType 4/6/8 的十连入口在专用券不足时，
//      按 goods[2] 的 costId/costAmount 扣真实定价（含钻石或活动代币）；
//   A6 score 每 paid 抽 +1（7003 兑换的唯一来源；accrual 规则 OPEN）；
//   A7 重复 AG 照样物化实例（官方口径：重复即多一只、可退役/分解；t239 起），
//      IsNew 只决定客户端「NEW」角标，不再决定是否入包；
//   A8 新 AG Star=rare（与初始三星 rare3 一致），IsLock=false；
//   A9 extract 只存不算（180 池 -1，7 池 10/50，语义不明）。

// 抽奖错误（handler 映射为 7002/7003 errorCode，调用方可用 errors.Is 判定）。
var (
	ErrGachaPoolNotFound        = errors.New("gacha pool not found")
	ErrGachaBadCount            = errors.New("gacha count must be 1 or 10")
	ErrGachaNoFunds             = errors.New("gacha insufficient cost")
	ErrGachaNoTierPool          = errors.New("gacha tier has no armor girls")
	ErrGachaNotSelection        = errors.New("gacha pool is not a selection pool")
	ErrGachaResultFull          = errors.New("gacha selection result is full")
	ErrGachaBadSelect           = errors.New("gacha selection index out of range")
	ErrGachaStepAlreadyClaimed  = errors.New("gacha step reward already claimed")
	ErrGachaStepThresholdNotMet = errors.New("gacha step threshold not met")
	ErrGachaStepInvalidPool     = errors.New("gacha step does not match pool")
)

// GachaDrawCandidate 是一次 7007 特殊抽的候选快照（7008 确认前暂不发 AG 入包）。
// 下发为 Card_pb.Result{times, agId[], selected, five}：times=累计抽数快照
// （order），agId=[候选 AG 表 ID]（单抽恒 1 个），selected=是否已被 7008
// 选中，five=Tier>=5?1:0（UIDrawInfoCtrl:1004/1011/1042/1048 five>0 高亮）。
// IsNew 取抽时 owned 快照；7008 确认时按当时 roster 重算（防跨池重入）。
type GachaDrawCandidate struct {
	Order     int32 `json:"order"`
	AGTableID int32 `json:"ag_table_id"`
	Tier      int32 `json:"tier"`
	IsNew     bool  `json:"is_new"`
	Selected  bool  `json:"selected"`
}

// GachaCurrencyEntry 是一次抽卡消耗的货币/道具（对应 HISTORY.currency）。
type GachaCurrencyEntry struct {
	ID  int32 `json:"id"`
	Num int32 `json:"num"`
}

// GachaHistoryEntry 是一次抽卡（单抽或十连）的历史存档。
// 下发时拼成 Card_pb.HISTORY{currency, reward, time}。
type GachaHistoryEntry struct {
	Currency []GachaCurrencyEntry `json:"currency,omitempty"`
	Rewards  []GachaRewardEntry   `json:"rewards"`
	Time     int64                `json:"time"`
}

// GachaRewardEntry 是一条结果展示（对应 REWARD{defId,count,isNew}，纯展示）。
type GachaRewardEntry struct {
	DefID int32 `json:"def_id"`
	Count int32 `json:"count"`
	IsNew bool  `json:"is_new"`
}

// GachaPoolState 是一池的服务端权威状态（uid->poolID 一份）。
// 下发字段与 Card_pb.CardPool 逐项对应；PityCount/LastDailyTen/FirstFreeTenUsed
// 系服务端扩展（不下发，保底与免费十连的权威记忆）。
type GachaPoolState struct {
	PoolID               int32               `json:"pool_id"`
	Score                int32               `json:"score"`
	RuleScore            int32               `json:"rule_score"`
	Status               int32               `json:"status"`
	Times                int32               `json:"times"`
	Extract              int32               `json:"extract"`
	History              []GachaHistoryEntry `json:"history"`
	Free                 int32               `json:"free"`
	FreeTen              int32               `json:"free_ten"`
	EndTime              int32               `json:"end_time"`
	FirstTen             bool                `json:"first_ten"`
	SpecialCharacter     int32               `json:"special_character"`
	FreeForLife          int32               `json:"free_for_life"`
	Star5                int32               `json:"star5"`
	GachaAmount          int32               `json:"gacha_amount"`
	Gachanum1            int32               `json:"gachanum1"`
	Gachanum2            int32               `json:"gachanum2"`
	Ssrnum               int32               `json:"ssrnum"`
	StepNum              int32               `json:"step_num"`
	StepPool             int32               `json:"step_pool"`
	ScoreChangeRewardIds []int32             `json:"score_change_reward_ids,omitempty"`
	FreeStartTime        int32               `json:"free_start_time"`
	FreeEndTime          int32               `json:"free_end_time"`
	StartTime            int32               `json:"start_time"`
	// t4：Star5 系下发用当前 5 星概率（整数百分比，非计数器；
	// UIDrawCardCtrl.lua:1303 与基础 ur/(r+sr+ur)*100 比较展示加成）。
	// Star5Pity 系连续未出 5 星抽数（old Star5 计数器存档以 Star5V 归一）。
	Star5Pity int32 `json:"star5_pity"`
	Star5V    int32 `json:"star5_v"`
	Star4Pity int32 `json:"star4_pity"`
	// 特殊池候选（7007 写入 / 7008 确认清空，下发 CardPool.result field 16）。
	Result []GachaDrawCandidate `json:"result,omitempty"`
	// 服务端扩展（不下发）。
	PityCount        int32  `json:"pity_count"`
	LastDailyTen     string `json:"last_daily_ten"`
	FirstFreeTenUsed bool   `json:"first_free_ten_used"`
	// FreeForLifeV 标记 FreeForLife 口径版本：0=旧档（全池占位 1，从未消费），
	// 1=现口径（仅池 1 新手教学单抽拥有 1 次免费并必出零四 10000007）。
	FreeForLifeV int32 `json:"free_for_life_v,omitempty"`
}

const (
	// 1-10 通关招募教学（guideId=8，NoviceguideData_Xls[8] / Utility.NGFunc_27001 /
	// NoviceguidedialogData_Xls 27001-27006 & 17001-17003）：
	// 客户端强制选中池 1 常规招募，依赖 freeForLife>=1 发起单抽并进入「狐狸」零四（10000007）
	// 强化与穿装备教学；若非 10000007 或无免费次数会直接卡死引导。
	tutorialGachaPoolID     int32 = 1
	tutorialGachaZeroFourID int32 = 10000007
	pool1RookieShinobuID    int32 = 10000043 // 池 1「前10次招募必出[风魔]忍」
	gachaFreeForLifeVersion int32 = 1
)

// seedGachaState 播种一池（t80 §2 修订版）。
//
// Free/FreeTen 恒为 0：全表 187 池 free=0、freeTen=None（176×(0,None,0) +
// 11×(0,None,1)），客户端 GetAllCardPoolData 的 free=1/freeTen=1 只是无数据
// 占位。每日免费十连走 DailyTenFree 日期门（11 池），首日免费走 FirstFreeTen
// 一次门；FirstTen=true 仅回显用。仅池 1（常规招募）播种 FreeForLife=1 供 1-10
// 招募教学首次免费单抽必出「狐狸」零四（10000007），其余池 FreeForLife=0。
func seedGachaState(poolID int32) *GachaPoolState {
	freeForLife := int32(0)
	if poolID == tutorialGachaPoolID {
		freeForLife = 1
	}
	st := &GachaPoolState{
		PoolID:       poolID,
		Status:       1,
		Free:         0,
		FreeTen:      0,
		EndTime:      -1,
		FirstTen:     true,
		FreeForLife:  freeForLife,
		FreeForLifeV: gachaFreeForLifeVersion,
		FreeEndTime:  2147483647,
		History:      []GachaHistoryEntry{},
	}
	// extract 是配表种子（只存不算，A9）：播种即带上，抽后不再动。
	// times 纯运行时累计，播种为 0。
	// t4：Star5 播种即基础概率百分比（客户端以此减基础值展示加成，
	// 未抽时加成为 0）；Star5V=1 标记已归一。
	if cfg, ok := config.GetConfigManager().GetCardpool(poolID); ok {
		st.Extract = cfg.Extract
		st.Star5 = star5BasePercent(cfg)
		st.Star5V = 1
	}
	if stepRows := config.GetStepGachaGroupRows(poolID); len(stepRows) > 0 {
		st.StepPool = stepRows[0].ID
	}
	return st
}

func stepGachaStepID(poolID, stepNum int32) int32 {
	rows := config.GetStepGachaGroupRows(poolID)
	if len(rows) == 0 {
		return 0
	}
	total := int32(0)
	for _, row := range rows {
		if row.DrawCountNeeded > 0 {
			total += row.DrawCountNeeded
		}
	}
	if total <= 0 {
		return 0
	}
	pos := stepNum % total
	if pos < 0 {
		pos = 0
	}
	if pos == 0 {
		if stepNum == 0 {
			return rows[0].ID
		}
		return rows[len(rows)-1].NextID
	}
	cumulative := int32(0)
	for _, row := range rows {
		if row.DrawCountNeeded <= 0 {
			continue
		}
		cumulative += row.DrawCountNeeded
		if pos < cumulative {
			return row.ID
		}
	}
	return rows[len(rows)-1].NextID
}

func normalizeStepGachaCursor(st *GachaPoolState, poolID int32) {
	if st == nil {
		return
	}
	if st.StepPool > 0 {
		if row, ok := config.GetStepGachaContent(st.StepPool); ok && row.StepGroup == poolID {
			return
		}
	}
	if stepID := stepGachaStepID(poolID, st.StepNum); stepID > 0 {
		st.StepPool = stepID
	}
}

// normalizeFreeForLife 幂等迁移旧存档的 FreeForLife 占位值：
//   - 已迁移（FreeForLifeV >= 1）不再改动（即使用完归 0 也绝不重发）；
//   - 旧档非池 1 一律清零（消除其它卡池永久「首次免费」角标与红点）；
//   - 旧档池 1 若从未抽过（Gachanum1==0 && Times==0）保留 1 次教学免费，否则归 0。
func normalizeFreeForLife(st *GachaPoolState, poolID int32) {
	if st == nil || st.FreeForLifeV >= gachaFreeForLifeVersion {
		return
	}
	if poolID == tutorialGachaPoolID && st.Gachanum1 == 0 && st.Times == 0 {
		st.FreeForLife = 1
	} else {
		st.FreeForLife = 0
	}
	st.FreeForLifeV = gachaFreeForLifeVersion
}

func copyGachaPoolState(st *GachaPoolState) *GachaPoolState {
	copyState := *st
	copyState.Result = append([]GachaDrawCandidate(nil), st.Result...)
	copyState.ScoreChangeRewardIds = append([]int32(nil), st.ScoreChangeRewardIds...)
	copyState.History = append([]GachaHistoryEntry(nil), st.History...)
	for index := range copyState.History {
		copyState.History[index].Currency = append([]GachaCurrencyEntry(nil), st.History[index].Currency...)
		copyState.History[index].Rewards = append([]GachaRewardEntry(nil), st.History[index].Rewards...)
	}
	return &copyState
}

func (s *Store) setGachaStateLocked(uid, poolID int32, state *GachaPoolState) {
	if s.playerGacha == nil {
		s.playerGacha = make(map[int32]map[int32]*GachaPoolState)
	}
	if s.playerGacha[uid] == nil {
		s.playerGacha[uid] = make(map[int32]*GachaPoolState)
	}
	s.playerGacha[uid][poolID] = state
}

// PlayerItemCopy 返回道具的只读拷贝（10011 items 夹层用）。
func (s *Store) PlayerItemCopy(uid, id int32) (*model.PlayerItem, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	list, ok := s.playerItems[uid]
	if !ok {
		return nil, false
	}
	for _, it := range list {
		if it == nil || it.ID != id {
			continue
		}
		cp := *it
		return &cp, true
	}
	return nil, false
}

// SetGachaPityForTest 直接设置保底计数（仅测试用；生产路径不用）。
// 与 SetSnapshotPathForTest 同式：给守护测试 deterministically 触发保底的抓手。
func (s *Store) SetGachaPityForTest(uid, poolID, n int32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.gachaStateLocked(uid, poolID).PityCount = n
}

// SetGachaStar5PityForTest 直接设置 5 星渐进保底计数（仅测试用；
// 与 SetGachaPityForTest 同式，给守护测试确定性触发保底阶梯的抓手）。
func (s *Store) SetGachaStar5PityForTest(uid, poolID, n int32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.gachaStateLocked(uid, poolID).Star5Pity = n
	s.syncGroupPityLocked(uid, poolID)
}

// SetGachaStar4PityForTest 直接设置 4 星保底计数（仅测试用）。
func (s *Store) SetGachaStar4PityForTest(uid, poolID, n int32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.gachaStateLocked(uid, poolID).Star4Pity = n
}

// SetGachaAmountForTest 直接设置累计抽卡次数（仅测试用）。
func (s *Store) SetGachaAmountForTest(uid, poolID, n int32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.gachaStateLocked(uid, poolID).GachaAmount = n
}

func gachaGroupID(poolID int32) int32 {
	if cfg, ok := config.GetConfigManager().GetCardpool(poolID); ok && cfg != nil && cfg.InheritType > 0 {
		return cfg.InheritType
	}
	return -poolID
}

func normPity(n int32) int32 {
	if n < 0 {
		return 0
	}
	return n
}

func (s *Store) groupPityLocked(uid, poolID int32) int32 {
	gid := gachaGroupID(poolID)
	m := s.playerGacha[uid]
	if m == nil {
		return 0
	}
	if gid <= 0 {
		if st, ok := m[poolID]; ok && st != nil {
			if st.Star5V == 0 {
				return 0
			}
			return normPity(st.Star5Pity)
		}
		return 0
	}
	best := int32(0)
	found := false
	for pid, st := range m {
		if st == nil {
			continue
		}
		cfg, ok := config.GetConfigManager().GetCardpool(pid)
		if !ok || cfg == nil || cfg.InheritType != gid {
			continue
		}
		p := int32(0)
		if st.Star5V != 0 {
			p = normPity(st.Star5Pity)
		}
		if !found || p > best {
			best = p
			found = true
		}
	}
	if !found {
		return 0
	}
	return best
}

func (s *Store) syncGroupPityLocked(uid, srcPoolID int32) {
	gid := gachaGroupID(srcPoolID)
	if gid <= 0 {
		return
	}
	src := s.gachaStateLocked(uid, srcPoolID)
	p := src.Star5Pity
	v := src.Star5V
	// t77组同步补建：缺失 peer 建态——只写共享保底三字段（Star5Pity/Star5V/Star5），
	// 不碰各池独有免费次数、step 进度及其他状态；建态走 gachaStateLocked 统一播种。
	// F4/t82 组保底语义：组内镜像写（last-draw-wins）。写侧必须能向下传播出货清零
	// （5 星后源池 Star5Pity=0，T29 FiveStarResetsGroup 要求全组归零），故不能一律
	// max——max 写会锁死高位、证伪于既有重置测试。读侧 groupPityLocked 取 max 仅为
	// legacy/分歧态的防御性收敛，不写回（见 G3 守护）。正常生产每次抽后即镜像，
	// 全组恒相等，max==镜像值。
	cms := config.GetConfigManager()
	for _, pid := range cms.CardpoolIDs() {
		if pid == srcPoolID {
			continue
		}
		c, ok := cms.GetCardpool(pid)
		if !ok || c == nil || c.InheritType != gid {
			continue
		}
		if _, ok := s.playerGacha[uid][pid]; ok {
			continue
		}
		dst := s.gachaStateLocked(uid, pid)
		dst.Star5Pity = p
		dst.Star5V = v
		dst.Star5 = star5DisplayPercent(c, normPity(p))
	}
	for pid := range s.playerGacha[uid] {
		if pid == srcPoolID {
			continue
		}
		cfg, ok := config.GetConfigManager().GetCardpool(pid)
		if !ok || cfg == nil || cfg.InheritType != gid {
			continue
		}
		dst := s.gachaStateLocked(uid, pid)
		dst.Star5Pity = p
		dst.Star5V = v
		dst.Star5 = star5DisplayPercent(cfg, normPity(p))
	}
	src.Star5 = star5DisplayPercent(configMustCardpool(srcPoolID), normPity(p))
}

func configMustCardpool(poolID int32) *config.CardpoolConfig {
	if cfg, ok := config.GetConfigManager().GetCardpool(poolID); ok {
		return cfg
	}
	return &config.CardpoolConfig{}
}

func (s *Store) GetGachaGroupPity(uid, poolID int32) int32 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.groupPityLocked(uid, poolID)
}

func (s *Store) GetGachaGroupDisplay(uid, poolID int32) (int32, int32) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p := s.groupPityLocked(uid, poolID)
	if cfg, ok := config.GetConfigManager().GetCardpool(poolID); ok && cfg != nil {
		return p, star5DisplayPercent(cfg, p)
	}
	return p, 0
}

// star5BasePercent 取池基础 5 星概率（整数百分比；ur=200→2，ur=250→2）。
// 与客户端 UIDrawCardCtrl.lua:1299 口径一致：ur/(r+sr+ur)*100（恒 10000）。
func star5BasePercent(cfg *config.CardpoolConfig) int32 {
	return cfg.UrProb / 100
}

// star5UrEffBp 取本次掷骰 effective 5 星万分比（t4 渐进保底）：
// misses 为本次掷骰前连续未出 5 星数；misses>=50 后每抽 +200bp，封顶 10000
// （I18n Cardpool_5Star_Probability_Tips「50次招募后每次招募增加2%」）。
// 第 51 抽起 +2%，第 99 抽必出（ur=200 口径）。
func star5UrEffBp(cfg *config.CardpoolConfig, misses int32) int32 {
	ur := int32(cfg.UrProb)
	if misses >= 50 {
		ur += (misses - 50 + 1) * 200
		if ur > 10000 {
			ur = 10000
		}
	}
	return ur
}

// star5DisplayPercent 取下次掷骰对应下发 star5（整数百分比，向下取整；
// 174 个 ur=200 池精确（2/4/6…），13 个 ur=250 池向下取整，不虚增加成）。
func star5DisplayPercent(cfg *config.CardpoolConfig, missesNext int32) int32 {
	return star5UrEffBp(cfg, missesNext) / 100
}

// GetGachaState 取池状态（不存在即按客户端默认播种；只读快照）。
// t4：读路径同样归一旧档 Star5 计数器（只归一拷贝，不写回；写路径由
// gachaStateLocked 落盘归一）。
func (s *Store) GetGachaState(uid, poolID int32) *GachaPoolState {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if m := s.playerGacha[uid]; m != nil {
		if st, ok := m[poolID]; ok && st != nil {
			cp := *copyGachaPoolState(st)
			normalizeStepGachaCursor(&cp, poolID)
			normalizeFreeForLife(&cp, poolID)
			if cp.Star5V == 0 {
				if cfg, ok := config.GetConfigManager().GetCardpool(poolID); ok {
					cp.Star5Pity = 0
					cp.Star5 = star5BasePercent(cfg)
				}
				cp.Star5V = 1
			}
			// F3/t82：组权威投影——读路径取组内 max 做 legacy/缺失态防御收敛
			// （正常生产 invariant 下全组相等，max 即镜像值）。
			gp := s.groupPityLocked(uid, poolID)
			cp.Star5Pity = gp
			cp.Star5V = 1
			if cfg2, ok2 := config.GetConfigManager().GetCardpool(poolID); ok2 && cfg2 != nil {
				cp.Star5 = star5DisplayPercent(cfg2, gp)
			}
			applyFreeTenDisplay(&cp, poolID, s.CheckGachaPoolOpen(poolID, gachaClock()) == nil)
			return &cp
		}
	}
	seed := seedGachaState(poolID)
	applyFreeTenDisplay(seed, poolID, s.CheckGachaPoolOpen(poolID, gachaClock()) == nil)
	return seed
}

// gachaStateLocked 取或播种（调用方必须持写锁）。
func (s *Store) gachaStateLocked(uid, poolID int32) *GachaPoolState {
	if s.playerGacha == nil {
		s.playerGacha = make(map[int32]map[int32]*GachaPoolState)
	}
	m := s.playerGacha[uid]
	if m == nil {
		m = make(map[int32]*GachaPoolState)
		s.playerGacha[uid] = m
	}
	st := m[poolID]
	if st == nil {
		st = seedGachaState(poolID)
		m[poolID] = st
	}
	normalizeFreeForLife(st, poolID)
	// t4 归一：t80 时代 Star5 曾记 5 星计数器；Star5V==0 即旧档，
	// pity 从 0 起算、Star5 回基础概率（旧计数不可辨识，丢弃认罚）。
	if st.Star5V == 0 {
		if cfg, ok := config.GetConfigManager().GetCardpool(poolID); ok {
			st.Star5Pity = 0
			st.Star5 = star5BasePercent(cfg)
		}
		st.Star5V = 1
	}
	return st
}

// GachaDrawOutcome 是一抽的结果。
type GachaDrawOutcome struct {
	Tier      int32 // 3=r 4=sr 5=ur（= rare 档）
	AGTableID int32
	IsNew     bool
	IsUP      bool
	Pity      bool // 保底强制触发
}

// GachaDrawResult 是一次抽卡（1 或 10 抽）的完整结果。
type GachaDrawResult struct {
	PoolID               int32
	Count                int32
	Outcomes             []GachaDrawOutcome
	MintedAGs            []*model.ArmorGirl // 本次物化的全部实例（含重复，t239）
	FreeSingle           bool               // 消耗了免费单抽
	FreeTen              bool               // 消耗了免费十连（freeTen/每日/首rapid任一）
	TicketID             int32              // 消耗的券 id（免费则为 0）
	TicketCount          int32
	Diamond              int32 // 消耗的钻石（券不足走钻石时）
	State                *GachaPoolState
	SpecialCurrencyID    int32
	SpecialCurrencyCount int32
	StepGrant            *GrantResult
	StepItemIDs          []int32
	StepMintedAGs        []*model.ArmorGirl
}

func isTenFreeDateActive(cfg *config.CardpoolConfig, now int64) bool {
	if cfg == nil || len(cfg.TenFreeDate) < 2 {
		return true
	}
	start, end := int64(cfg.TenFreeDate[0]), int64(cfg.TenFreeDate[1])
	if start <= 0 && end <= 0 {
		return true
	}
	if start > 0 && now < start {
		return false
	}
	if end > 0 && now > end {
		return false
	}
	return true
}

// applyFreeTenDisplay 把“当前可用的免费十连”折进快照显示位（t44 路径B）。
//
// 客户端三处十连入口（UIDrawCardCtrl.lua:2669/:2925、UIDrawInfoCtrl.lua:149）守卫
// “GetCoin(ticket0)>=num0 或 freeTen>=1”，freeTen 系池快照直抄（CardPoolDataMananger
// SetSingleCardPoolTable:373）。服务端此前 FreeTen 恒 0，导致 DailyTenFree/FirstFreeTen
// 池在客户端永远不显示免费十连（消耗门 DrawCards 里是对的，显示门是错的）。
//
// 此处只改显示不改权威计数：未开放池及 tenFreeDate 窗口外一律保持 0，防止幻影红点。
func applyFreeTenDisplay(cp *GachaPoolState, poolID int32, open bool) {
	if cp == nil {
		return
	}
	if !open {
		cp.FreeTen = 0
		cp.Free = 0
		return
	}
	if cp.FreeTen > 0 {
		return
	}
	cfg, ok := config.GetConfigManager().GetCardpool(poolID)
	if !ok || cfg == nil {
		return
	}
	if cfg.DailyTenFree == 1 && isTenFreeDateActive(cfg, gachaClock()) && cp.LastDailyTen != todayStr() {
		cp.FreeTen = 1
		return
	}
	if cfg.FirstFreeTen == 1 && !cp.FirstFreeTenUsed {
		cp.FreeTen = 1
	}
}

// todayStr 返回 YYYY-MM-DD（每日免费十连口径）。
func todayStr() string { return config.NowCST().Format("2006-01-02") }

// DrawCards 执行一次抽卡（n=1 单抽，n=10 十连），全程持写锁，原子完成
// 扣费+掷骰+入包+状态推进。rnd 由调用方注入（生产用时间种子，
// 测试用固定种子保证统计抽样可复现）。
func (s *Store) DrawCards(uid, poolID int32, n int, rnd *rand.Rand) (*GachaDrawResult, error) {
	if n != 1 && n != 10 {
		return nil, ErrGachaBadCount
	}
	if rnd == nil {
		return nil, fmt.Errorf("gacha rnd is nil")
	}
	cfg, ok := config.GetConfigManager().GetCardpool(poolID)
	if !ok || cfg == nil {
		return nil, ErrGachaPoolNotFound
	}
	if n == 1 && cfg.PoolType == 4 {
		return nil, ErrGachaBadCount
	}
	// t77：时间门接线——免费次数/扣费/保底/奖励等一切状态修改之前，
	// 复用既有谓词严格边界（poolOpenAt），时钟走生产 gachaClock()。
	if err := s.CheckGachaPoolOpen(poolID, gachaClock()); err != nil {
		return nil, err
	}
	// 扣费前验档：任一档位无人可抽即失败（配置数据问题，不扣费）。
	mgr := config.GetConfigManager()
	for _, tier := range []int32{3, 4, 5} {
		if len(mgr.PoolTierArmorGirlIDs(poolID, tier)) == 0 {
			return nil, ErrGachaNoTierPool
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.players[uid]; !ok {
		return nil, fmt.Errorf("player %d not found", uid)
	}
	st := seedGachaState(poolID)
	if current := s.playerGacha[uid][poolID]; current != nil {
		st = copyGachaPoolState(current)
	}
	normalizeFreeForLife(st, poolID)
	st.Star5Pity = s.groupPityLocked(uid, poolID)
	st.Star5V = 1
	st.Star5 = star5DisplayPercent(cfg, st.Star5Pity)

	// ---- 扣费（普通池按票；step/hit-at-once 按 goods[2] 兜底）----
	res := &GachaDrawResult{PoolID: poolID, Count: int32(n)}
	tutorialFree := false
	if n == 1 {
		if st.FreeForLife > 0 {
			st.FreeForLife--
			res.FreeSingle = true
			if poolID == tutorialGachaPoolID {
				tutorialFree = true
			}
		} else if st.Free > 0 {
			st.Free--
			res.FreeSingle = true
		} else if cost, ok := s.consumeGachaCostLocked(uid, cfg, 1); !ok {
			return nil, ErrGachaNoFunds
		} else {
			res.TicketID, res.TicketCount, res.Diamond = cost.ticketID, cost.ticketCount, cost.diamond
		}
		st.Gachanum1++
	} else {
		if st.FreeTen > 0 {
			st.FreeTen--
			res.FreeTen = true
		} else if cfg.DailyTenFree == 1 && isTenFreeDateActive(cfg, gachaClock()) && st.LastDailyTen != todayStr() {
			st.LastDailyTen = todayStr()
			res.FreeTen = true
		} else if cfg.FirstFreeTen == 1 && !st.FirstFreeTenUsed {
			st.FirstFreeTenUsed = true
			res.FreeTen = true
		} else if cost, ok := s.consumeGachaCostLocked(uid, cfg, 10); !ok {
			return nil, ErrGachaNoFunds
		} else {
			res.TicketID, res.TicketCount, res.Diamond = cost.ticketID, cost.ticketCount, cost.diamond
		}
		st.Gachanum2 += 10
	}
	normalizeStepGachaCursor(st, poolID)
	// ---- 逐抽掷骰 ----
	owned := make(map[int32]bool)
	for _, ag := range s.playerArmorGirls[uid] {
		if ag != nil {
			owned[ag.TableID] = true
		}
	}
	nowMS := time.Now().UnixMilli()
	nowStr := fmt.Sprintf("%d", nowMS)
	nowS := time.Now().Unix() // t86：历史 time 下发秒级（客户端 os.date + int32 字段）
	gotShinobu := poolID == tutorialGachaPoolID && pool1HasShinobu(st)
	hasFiveInBatch := false
	var histRewards []GachaRewardEntry
	for i := 0; i < n; i++ {
		drawSeq := st.Times + int32(i) + 1
		var oc GachaDrawOutcome
		if tutorialFree && i == 0 {
			oc = s.tutorialZeroFourOutcomeLocked(cfg, st, owned)
		} else if poolID == tutorialGachaPoolID && st.FirstTen && !gotShinobu && drawSeq == 10 {
			oc = s.rookieShinobuOutcomeLocked(cfg, st, owned)
		} else if cfg.PoolType == 6 && n == 10 && i == n-1 && !hasFiveInBatch {
			oc = s.rollOneLockedWithForcedTier(cfg, st, owned, 5, rnd)
		} else {
			oc = s.rollOneLocked(cfg, st, owned, rnd)
		}
		if oc.AGTableID == pool1RookieShinobuID {
			gotShinobu = true
		}
		if oc.Tier >= 5 {
			hasFiveInBatch = true
		}
		res.Outcomes = append(res.Outcomes, oc)
		if oc.Tier >= 4 {
			st.Ssrnum++
		}
		// t4：Star5 系下发概率（rollOneLocked 内刷新），此处不再计数++。
		if !res.FreeSingle && !res.FreeTen {
			st.Score++ // A6：paid 抽才攒积分
		}
		histRewards = append(histRewards, GachaRewardEntry{DefID: oc.AGTableID, Count: 1, IsNew: oc.IsNew})
		// t239：重复也物化（每抽都进包），IsNew 只决定客户端 NEW 角标。
		if ag := s.materializeOutcomeLocked(uid, oc, nowMS, nowStr); ag != nil {
			owned[oc.AGTableID] = true
			res.MintedAGs = append(res.MintedAGs, ag)
		}
	}
	if n == 10 || (poolID == tutorialGachaPoolID && st.FirstTen && (st.Times+int32(n) >= 10 || gotShinobu)) {
		st.FirstTen = false
	}

	// 历史记录（单抽 1 条带 1 reward，十连 1 条带 10 reward）：
	// 客户端 UIDrawCardCtrl.lua:3639-3665 以 #reward > 1 识别十连记录，
	// 且必须携带消耗的 currency（单抽 1 或十连 10，免费为 0），否则客户端界面报错。
	var histCurrency []GachaCurrencyEntry
	if res.FreeSingle || res.FreeTen {
		costID := int32(1018)
		if len(cfg.Ticket) > 0 {
			costID = cfg.Ticket[0]
		}
		if n == 10 && len(cfg.Ticket0) > 0 {
			costID = cfg.Ticket0[0]
		}
		histCurrency = append(histCurrency, GachaCurrencyEntry{ID: costID, Num: 0})
	} else if res.TicketID > 0 && res.TicketCount > 0 {
		histCurrency = append(histCurrency, GachaCurrencyEntry{ID: res.TicketID, Num: res.TicketCount})
	} else if res.Diamond > 0 {
		histCurrency = append(histCurrency, GachaCurrencyEntry{ID: 1002, Num: res.Diamond})
	}
	st.History = append(st.History, GachaHistoryEntry{
		Currency: histCurrency,
		Rewards:  histRewards,
		Time:     nowS,
	})
	if len(st.History) > 200 {
		st.History = st.History[len(st.History)-200:]
	}

	// 招募副产物发放（AG入伍书等，CardpoolData.specialCurrency）：
	if cfg.SpecialCurrency > 0 {
		s.addItemLockedNoSave(uid, cfg.SpecialCurrency, int32(n))
		res.SpecialCurrencyID = cfg.SpecialCurrency
		res.SpecialCurrencyCount = int32(n)
	}

	s.setGachaStateLocked(uid, poolID, st)
	s.syncGroupPityLocked(uid, poolID)
	st.Times += int32(n)
	st.GachaAmount += int32(n)

	// StepGacha 步进推进与阶段奖励发放（来源：StepgachacontentData_Xls）。
	if stepRows := config.GetStepGachaGroupRows(poolID); len(stepRows) > 0 {
		allStep := int32(0)
		for _, sr := range stepRows {
			allStep += sr.DrawCountNeeded
		}
		if allStep > 0 {
			beforeStep := st.StepNum
			st.StepNum += int32(n)
			cfgMgr := config.GetConfigManager()
			grantOut := &GrantResult{}
			agCountBefore := len(s.playerArmorGirls[uid])
			for curStep := beforeStep + 1; curStep <= st.StepNum; curStep++ {
				mod := curStep % allStep
				if mod == 0 {
					mod = allStep
				}
				cum := int32(0)
				for _, sr := range stepRows {
					cum += sr.DrawCountNeeded
					if mod == cum {
						if sr.RewardItemID > 0 && sr.RewardCount > 0 {
							if s.grantSingleRewardLocked(uid, sr.RewardItemID, sr.RewardCount, cfgMgr, rnd, grantOut) {
								res.StepItemIDs = append(res.StepItemIDs, sr.RewardItemID)
							}
						}
						st.StepPool = sr.NextID
						break
					}
				}
			}
			if agCountAfter := len(s.playerArmorGirls[uid]); agCountAfter > agCountBefore {
				res.StepMintedAGs = append(res.StepMintedAGs, s.playerArmorGirls[uid][agCountBefore:]...)
			}
			res.StepGrant = grantOut
		}
	}

	s.savePlayerLocked(uid)
	res.State = copyGachaPoolState(st)
	return res, nil
}

// materializeOutcomeLocked 把一次掷骰结果落为一只 AG 实例（重复照落，t239）。
// 调用方持写锁；与 DrawCards 旧内联逻辑逐行一致（t88 抽出供 7008 复用）。
func (s *Store) materializeOutcomeLocked(uid int32, oc GachaDrawOutcome, nowMS int64, nowStr string) *model.ArmorGirl {
	ag := &model.ArmorGirl{
		GUID:       s.allocAGUID(),
		PlayerUID:  uid,
		TableID:    oc.AGTableID,
		Star:       oc.Tier, // A8
		Level:      1,
		CurExp:     0,
		MaxExp:     100,
		Rank:       0,     // 数据链基线 0（同 CreatePlayer；客户端 i <= rank 判定）
		IsLock:     false, // A8
		GetTime:    nowMS,
		UpdateTime: nowStr,
		Equips:     []int32{0, 0, 0, 0, 0, 0},
	}
	if agCfg, ok := config.GetConfigManager().GetArmorGirl(oc.AGTableID); ok && agCfg != nil {
		ag.FashionID = agCfg.ShowAG
		for _, sid := range agCfg.SkillInfo {
			ag.Skills = append(ag.Skills, &model.ArmorGirlSkill{ID: sid, Level: 1, UpdateTime: nowStr})
		}
	}
	s.playerArmorGirls[uid] = append(s.playerArmorGirls[uid], ag)
	// 创建路径统一算战力：7002/7008 回包与 10011 都直接读 ag.Combat。
	s.refreshCombatLocked(ag)
	s.unlockAGHandbookLocked(uid, ag.TableID, false)
	return ag
}

// GachaSpecialResult 是一次 7007 特殊抽的结果（授奖递延到 7008）。
type GachaSpecialResult struct {
	PoolID      int32
	Candidate   GachaDrawCandidate
	FreeSingle  bool
	TicketID    int32
	TicketCount int32
	Diamond     int32
	State       *GachaPoolState
}

// DrawSpecial 执行一次 7007 特殊池单抽：扣费口径与 7002 单抽同源
// （免费单抽→券→钻石，fail-closed），掷骰/保底/积分/历史与 7002 单抽一致，
// 但新 AG 暂不入包——候选写入 st.Result，7008 确认后才发（t88 S4-S6）。
// 守卫：非自选池（SpecialGachaCount<=0）拒绝；result 已满（>=cap）拒绝。
func (s *Store) DrawSpecial(uid, poolID int32, rnd *rand.Rand) (*GachaSpecialResult, error) {
	if rnd == nil {
		return nil, fmt.Errorf("gacha rnd is nil")
	}
	cfg, ok := config.GetConfigManager().GetCardpool(poolID)
	if !ok || cfg == nil {
		return nil, ErrGachaPoolNotFound
	}
	if cfg.SpecialGachaCount <= 0 {
		return nil, ErrGachaNotSelection
	}
	// t77：时间门接线（同 DrawCards 口径，免费单抽同样受门约束）。
	if err := s.CheckGachaPoolOpen(poolID, gachaClock()); err != nil {
		return nil, err
	}
	mgr := config.GetConfigManager()
	for _, tier := range []int32{3, 4, 5} {
		if len(mgr.PoolTierArmorGirlIDs(poolID, tier)) == 0 {
			return nil, ErrGachaNoTierPool
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.players[uid]; !ok {
		return nil, fmt.Errorf("player %d not found", uid)
	}
	st := seedGachaState(poolID)
	if current := s.playerGacha[uid][poolID]; current != nil {
		st = copyGachaPoolState(current)
	}
	normalizeFreeForLife(st, poolID)
	if int32(len(st.Result)) >= cfg.SpecialGachaCount {
		return nil, ErrGachaResultFull
	}
	st.Star5Pity = s.groupPityLocked(uid, poolID)
	st.Star5V = 1
	st.Star5 = star5DisplayPercent(cfg, st.Star5Pity)
	res := &GachaSpecialResult{PoolID: poolID}
	if st.Free > 0 {
		st.Free--
		res.FreeSingle = true
	} else if cost, ok := s.consumeGachaCostLocked(uid, cfg, 1); !ok {
		return nil, ErrGachaNoFunds
	} else {
		res.TicketID, res.TicketCount, res.Diamond = cost.ticketID, cost.ticketCount, cost.diamond
	}
	st.Gachanum1++
	owned := make(map[int32]bool)
	for _, ag := range s.playerArmorGirls[uid] {
		if ag != nil {
			owned[ag.TableID] = true
		}
	}
	nowS := time.Now().Unix() // 秒级（与 7002 同）
	oc := s.rollOneLocked(cfg, st, owned, rnd)
	if oc.Tier >= 4 {
		st.Ssrnum++
	}
	// t4：Star5 系下发概率（rollOneLocked 内刷新），此处不再计数++。
	if !res.FreeSingle {
		st.Score++ // A6：paid 抽才攒积分（7007 同 7002）
	}
	var histCurrency []GachaCurrencyEntry
	if res.FreeSingle {
		costID := int32(1018)
		if len(cfg.Ticket) > 0 {
			costID = cfg.Ticket[0]
		}
		histCurrency = append(histCurrency, GachaCurrencyEntry{ID: costID, Num: 0})
	} else if res.TicketID > 0 && res.TicketCount > 0 {
		histCurrency = append(histCurrency, GachaCurrencyEntry{ID: res.TicketID, Num: res.TicketCount})
	} else if res.Diamond > 0 {
		histCurrency = append(histCurrency, GachaCurrencyEntry{ID: 1002, Num: res.Diamond})
	}
	st.History = append(st.History, GachaHistoryEntry{
		Currency: histCurrency,
		Rewards:  []GachaRewardEntry{{DefID: oc.AGTableID, Count: 1, IsNew: oc.IsNew}},
		Time:     nowS,
	})
	if len(st.History) > 200 {
		st.History = st.History[len(st.History)-200:]
	}
	st.Times++
	st.GachaAmount++
	cand := GachaDrawCandidate{
		Order:     st.Times,
		AGTableID: oc.AGTableID,
		Tier:      oc.Tier,
		IsNew:     oc.IsNew,
		Selected:  false,
	}
	st.Result = append(st.Result, cand)
	s.setGachaStateLocked(uid, poolID, st)
	s.syncGroupPityLocked(uid, poolID)
	res.Candidate = cand
	s.savePlayerLocked(uid)
	res.State = copyGachaPoolState(st)
	return res, nil
}

// ConfirmSpecial 执行 7008 选择确认（index 1-based，对应 CurrentSelect）。
// 校验通过后：选中条目标记、按确认时 roster 重算 IsNew 物化 AG（跨池重入
// 安全）、result 清空（不清则池恒满、客户端门控永拒=砖池，服务端权威重置）。
// 重复候选（IsNew=false）确认后照样落一只实例（t239 起与 7002 一致），
// isNew 只回给 7008 回包决定 NEW 角标。
func (s *Store) ConfirmSpecial(uid, poolID, index int32) (*model.ArmorGirl, bool, *GachaPoolState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.players[uid]; !ok {
		return nil, false, nil, fmt.Errorf("player %d not found", uid)
	}
	st := s.gachaStateLocked(uid, poolID)
	if len(st.Result) == 0 || index < 1 || index > int32(len(st.Result)) {
		return nil, false, nil, ErrGachaBadSelect
	}
	cand := st.Result[index-1]
	cand.Selected = true
	owned := make(map[int32]bool)
	for _, ag := range s.playerArmorGirls[uid] {
		if ag != nil {
			owned[ag.TableID] = true
		}
	}
	nowMS := time.Now().UnixMilli()
	nowStr := fmt.Sprintf("%d", nowMS)
	oc := GachaDrawOutcome{
		Tier:      cand.Tier,
		AGTableID: cand.AGTableID,
		IsNew:     !owned[cand.AGTableID], // 确认时重算
		IsUP:      false,
	}
	ag := s.materializeOutcomeLocked(uid, oc, nowMS, nowStr)
	st.Result = nil // 权威重置：下一轮自选可重新累计
	s.savePlayerLocked(uid)
	return ag, oc.IsNew, copyGachaPoolState(st), nil
}
