package storage

// ============================================================================
// t69 章节星数宝箱：初始化 / 多章补齐 / 奖励读表
//
// 判定链（数据真源见 server/config/chapter_chest.go 头注释）：
//   ChapterchestData_Xls.starLevel      -> ChestStatus.RequiredStar（阈值）
//   ChapterchestData_Xls.boxReward[]    -> pb.Reward（奖励，读表不硬编码）
//   ChapterData_chapterChest[chapterID] -> 本章持有哪些宝箱
//
// 三条铁律：
//   1. **禁止幻影 id**：旧实现写死 100101/100102/100103 与「1001/1002/1003 +
//      81001001..3」两套 id。前者在配表里根本不存在；后者把活动族错挂第 1 章
//      （G4）。现在一切 id 只来自配置层，配表缺失即返回空 map。
//   2. **逐章独立状态**：同一 chestID 在多个章节里各有一份状态（上游数据
//      1001-1003 被 8 章共享），因此 Chests 必须挂在 PlayerChapter 上，
//      绝不能做成全局单份。
//   3. **奖励必须入库**：通过 GrantRewardsLocked（货币进账 / 道具进背包）。
// ============================================================================

import (
	"errors"
	"sort"
	"time"

	"server/config"
	"server/model"
	"server/pb"

	"google.golang.org/protobuf/proto"
)

// 宝箱领取的可判别错误：handler 据此回不同 errorCode，测试据此断言具体分支。
var (
	ErrChestNotFound       = errors.New("chest not found in chapter")
	ErrChestAlreadyClaimed = errors.New("chest already claimed")
	ErrChestStarNotEnough  = errors.New("chapter star count not enough")
)

// currencyItemIDs 是「走货币账户而非背包」的道具 id（与 GrantRewardsLocked 同源）。
func isCurrencyItem(id int32) bool {
	switch id {
	case pb.CoinGold, pb.CoinDiamond, pb.CoinVDiamond, pb.CoinStrength, pb.CoinSkipTicket:
		return true
	}
	return false
}

// initChapterChests 按配置构建该章的宝箱状态表。
//
// 配表未加载 / 该章无归属时返回空 map（**不写幻影 id**）。返回的 map 每次都是
// 新实例，调用方可直接挂到 PlayerChapter 上。
func initChapterChests(chapterID int32) map[int32]*model.ChapterChestStatus {
	out := make(map[int32]*model.ChapterChestStatus)
	cfg := config.GetConfigManager()
	if cfg == nil {
		return out
	}
	for _, chestID := range cfg.ChapterChestIDsForChapter(chapterID) {
		def, ok := cfg.GetChapterChest(chestID)
		if !ok || def.StarLevel <= 0 {
			continue
		}
		out[chestID] = &model.ChapterChestStatus{
			ChestID:      chestID,
			RequiredStar: def.StarLevel,
			IsClaimed:    false,
		}
	}
	return out
}

// ensureChapterChestsLocked 让某章的 Chests 与配置对齐：
//   - 补齐缺失的宝箱（旧快照没这些条目）；
//   - 刷新 RequiredStar（阈值以配表为准，不在存档里冻结历史值）；
//   - **保留 IsClaimed**（已领取状态不可回退）；
//   - 剔除幻影 id（旧存档里 81001001..3 之类错挂条目）。
//
// 调用方必须已持写锁。
func ensureChapterChestsLocked(ch *model.PlayerChapter) bool {
	if ch == nil {
		return false
	}
	want := initChapterChests(ch.ChapterID)
	changed := false
	if ch.Chests == nil {
		ch.Chests = make(map[int32]*model.ChapterChestStatus)
		changed = true
	}
	// 剔除不在配表归属里的条目（幻影 id / 活动族错挂）
	for id := range ch.Chests {
		if _, ok := want[id]; !ok {
			delete(ch.Chests, id)
			changed = true
		}
	}
	for id, def := range want {
		cur, ok := ch.Chests[id]
		if !ok {
			ch.Chests[id] = def
			changed = true
			continue
		}
		if cur.RequiredStar != def.RequiredStar {
			cur.RequiredStar = def.RequiredStar
			changed = true
		}
		if cur.ChestID != id {
			cur.ChestID = id
			changed = true
		}
	}
	return changed
}

// ensureChapterLocked 取或建某章进度（含宝箱），用于 G3「第 2 章起初始化正确」。
//
// 章节的存在性只由 ChapterData_Xls（config.ChapterIDs）决定：脏 id 会让客户端
// ChapterData_Xls.GetExcelData(id).sections 直接 nil 索引崩溃（见 buildChapterInfo）。
func (s *Store) ensureChapterLocked(pve *model.PlayerPveState, chapterID int32) *model.PlayerChapter {
	if pve.Chapters == nil {
		pve.Chapters = make(map[int32]*model.PlayerChapter)
	}
	if ch, ok := pve.Chapters[chapterID]; ok && ch != nil {
		ensureChapterChestsLocked(ch)
		return ch
	}
	now := time.Now().Unix()
	ch := &model.PlayerChapter{
		ChapterID:     chapterID,
		StarCount:     0,
		Chests:        initChapterChests(chapterID),
		Sections:      make(map[int32]*model.PlayerSection),
		LastSectionID: 0,
		IsNew:         false,
		UpdatedAt:     now,
	}
	pve.Chapters[chapterID] = ch
	return ch
}

// alignExistingChapterChestsLocked 把**已存在的**章节的宝箱表与配表对齐（G3 的
// 存档侧部分）。
//
// 为什么不「按配表全集预建 34 章」：章节进度一旦存在就会被
// handler.currentChapterID 当成「玩家当前章」（取 id 最大者），从而让合成首关
// 漂到高编号章节，客户端 34 章全 open ⇒ UIChapter → UISection 切换卡死；
// 同时 2008 载荷会从 594B 涨到 1344B，突破 chapter_push_size_test 的 800B 预算。
//
// 因此章节记录**按需创建**（有进度 / 领取宝箱时才建），本函数只负责把已有
// 记录里的宝箱列与配表对齐。调用方必须已持写锁。
func (s *Store) alignExistingChapterChestsLocked(pve *model.PlayerPveState) bool {
	if pve == nil {
		return false
	}
	changed := false
	for _, ch := range pve.Chapters {
		if ch == nil {
			continue
		}
		if ensureChapterChestsLocked(ch) {
			changed = true
		}
	}
	return changed
}

// chestRewards 按配表把 boxReward 转成 pb.Reward（读表，绝不硬编码）。
//
// Type 口径沿用本仓库既有约定：货币类 id → 1，道具类 → 2。
// （客户端 UIBattleSettlement/背包按 id 查 ItemshowData，Type 仅用于分拣展示。）
func chestRewards(chestID int32) []*pb.Reward {
	cfg := config.GetConfigManager()
	if cfg == nil {
		return nil
	}
	def, ok := cfg.GetChapterChest(chestID)
	if !ok || len(def.BoxReward) == 0 {
		return nil
	}
	out := make([]*pb.Reward, 0, len(def.BoxReward))
	for _, rw := range def.BoxReward {
		if rw == nil || rw.ItemID <= 0 || rw.RewardNum <= 0 {
			continue
		}
		typ := int32(2)
		if isCurrencyItem(rw.ItemID) {
			typ = 1
		}
		out = append(out, &pb.Reward{
			DefId: proto.Int32(rw.ItemID),
			Count: proto.Int32(rw.RewardNum),
			Type:  proto.Int32(typ),
		})
	}
	return out
}

// chestStates 输出该章宝箱的 pb 状态（0 未达成 / 1 可领 / 2 已领）。
//
// 状态口径与 BuildChapterInfoPB 完全一致：以 ch.StarCount 对 RequiredStar 判定，
// 保证 2007 回包与 2008 章节树的宝箱状态同源（客户端两处都会渲染）。
func chestStates(ch *model.PlayerChapter) []*pb.ChestInfo {
	if ch == nil {
		return nil
	}
	ids := make([]int32, 0, len(ch.Chests))
	for id := range ch.Chests {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	out := make([]*pb.ChestInfo, 0, len(ids))
	for _, id := range ids {
		c := ch.Chests[id]
		state := int32(0)
		if c.IsClaimed {
			state = 2
		} else if ch.StarCount >= c.RequiredStar {
			state = 1
		}
		out = append(out, &pb.ChestInfo{
			ChestId: proto.Int32(id),
			State:   proto.Int32(state),
		})
	}
	return out
}
