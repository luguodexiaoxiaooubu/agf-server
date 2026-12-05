package storage

// t13 任务族（8001 TaskList / 8002 GetTaskReward / 8003 TaskListPush）的
// 「领取 + 发奖 + 累加声望」单锁原子实现。
//
// 【为什么必须自己做一套，而不是复用 ClaimTask + GrantRewards 两步】
// ClaimTask（p0_store.go:272）只把进度置 Claimed，不含奖励；GrantRewardsLocked
// 对 1013..1017 走 default 分支塞进背包（addItemLockedNoSave），而客户端
// Utility.GetItemCount 对 ITEM_TYPE.PRESTIGE(17) 取的是
// PrestigeDataManager.GetTypeNum(item.id) —— 声望条目进背包 = 任务页签声望条
// 永远为 0，且背包里多出 5 个不可用道具。因此发奖必须按 itemID 分流：
//   - 1013..1017（声望）→ addPrestigeLocked；
//   - 1001/1002/1003/1009（货币）→ GrantRewardsLocked 的货币分支；
//   - 其余 → 背包。
//
// 【为什么必须单锁】
// 「标记已领 → 发奖 → 累加声望」若分三次加锁，中途崩溃会留下
// 「已领但没奖」的坏档（玩家永久损失奖励）。本函数全程持写锁，末尾只
// saveLocked 一次，与 CommitIntensify / CommitEquipSale 的既有范式一致。

import (
	mathrand "math/rand"
	"sort"
	"time"

	"server/config"
	"server/model"
	"server/pb"
)

// TaskClaimResult 是 8002 一次领取的完整结果。
type TaskClaimResult struct {
	// Claimed 是本次真正领取成功的任务 id（按请求顺序，去重）。
	Claimed []int32
	// Tasks 是领取后的全量任务进度（按 TaskID 升序值拷贝）——
	// 客户端 MissionDataManager.UpdateMissionData 会用它整表重建，缺项即丢任务。
	Tasks []*model.PlayerTaskProgress
	// Rewards 是本次发放的奖励（含声望条目，供回包与实测断言）。
	Rewards []*pb.Reward
	// Renown 是变更后的全量声望（5 条），供回包 renown 字段。
	Renown []*pb.Renown
}

// ClaimTasks 领取一组任务奖励（8002 的唯一入口）。
//
// 语义：
//   - 只领取 state==CanGet 的任务；其余静默跳过（客户端可能发来已领/未完成的 id，
//     整体失败会让玩家点一次就报错，与客户端「逐条勾选」交互不符）；
//   - 奖励按 TaskData_Xls.rewards 真实发放（t11 重建后该列已存在）；
//   - 声望条目进声望域，货币进货币域，其余进背包；
//   - 返回全量任务与全量声望，供回包直接使用。
//
// ok=false 表示无该玩家（调用方回 SysError）。
func (s *Store) ClaimTasks(uid int32, taskIDs []int32) (*TaskClaimResult, bool) {
	if len(taskIDs) == 0 {
		return &TaskClaimResult{}, true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, found := s.players[uid]; !found {
		return nil, false
	}

	cfg := config.GetConfigManager()
	seen := make(map[int32]bool, len(taskIDs))
	var claimed []int32
	var rewards []*pb.Reward

	for _, id := range taskIDs {
		if id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		bucket := s.playerTasks[uid]
		if bucket == nil {
			continue
		}
		t := bucket[id]
		if t == nil || t.State != model.TaskStateCanGet {
			continue
		}
		var taskCfg *config.TaskConfig
		if cfg != nil {
			taskCfg, _ = cfg.GetTask(id)
		}
		if !config.IsTaskVisibleForClient(taskCfg) {
			continue
		}
		t.State = model.TaskStateClaimed
		t.Cur = t.Max
		t.Time = pb.NextSyncUpdateTimeMS()
		claimed = append(claimed, id)
		if taskCfg != nil {
			rewards = append(rewards, taskRewardsLocked(s, uid, taskCfg.Rewards)...)
		}
	}

	res := &TaskClaimResult{Claimed: claimed, Rewards: rewards}
	res.Tasks = s.taskSnapshotLocked(uid)
	res.Renown = s.renownLocked(uid)
	if len(claimed) > 0 {
		s.savePlayerLocked(uid)
	}
	return res, true
}

// taskRewardsLocked 把一条任务配表的奖励落库并返回 REWARD 列表（调用方持写锁）。
//
// 分流规则见文件头；配表 itemid/rewardnum 任一 <=0 跳过（t11 重建后有少量
// 空奖励行，不能凭空发 0 个道具）。
func taskRewardsLocked(s *Store, uid int32, rows []config.TaskRewardEntry) []*pb.Reward {
	if len(rows) == 0 {
		return nil
	}
	out := make([]*pb.Reward, 0, len(rows))
	for _, r := range rows {
		if r.ItemID <= 0 || r.RewardNum <= 0 {
			continue
		}
		out = append(out, s.grantOneRewardLocked(uid, r.ItemID, r.RewardNum)...)
	}
	return out
}

// grantOneRewardLocked 发放单个奖励条目并生成带完整 ItemshowData 类型/品质/实例扩展字段的
// pb.Reward（调用方持写锁，不 saveLocked）。
//
// 三个分支的判定顺序不可交换：声望 id 与货币 id 值域不相交，但都必须先于
// 背包分支，否则会落进 playerItems。
func (s *Store) grantOneRewardLocked(uid, itemID, count int32) []*pb.Reward {
	if itemID <= 0 || count <= 0 {
		return nil
	}
	cfg := config.GetConfigManager()
	if s.IsPrestigeItem(itemID) {
		s.addPrestigeLocked(uid, itemID, count)
		return []*pb.Reward{buildTypedReward(cfg, itemID, count)}
	}
	var grantOut GrantResult
	rnd := mathrand.New(mathrand.NewSource(time.Now().UnixNano()))
	if s.grantSingleRewardLocked(uid, itemID, count, cfg, rnd, &grantOut) {
		if len(grantOut.Rewards) > 0 {
			return grantOut.Rewards
		}
		return []*pb.Reward{buildTypedReward(cfg, itemID, count)}
	}
	s.addItemLockedNoSave(uid, itemID, count)
	return []*pb.Reward{buildTypedReward(cfg, itemID, count)}
}

// taskSnapshotLocked 是 TaskSnapshot 的持锁版（调用方持读/写锁）。
func (s *Store) taskSnapshotLocked(uid int32) []*model.PlayerTaskProgress {
	bucket := s.playerTasks[uid]
	out := make([]*model.PlayerTaskProgress, 0, len(bucket))
	for _, t := range bucket {
		if t == nil {
			continue
		}
		cp := *t
		out = append(out, &cp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].TaskID < out[j].TaskID })
	return out
}

// renownLocked 把 5 类声望转成客户端 RENOWN（调用方持锁）。
//
// renownId 必须是声望条目 itemID（1013..1017），不是 PrestigeData_Xls 的主键，
// 也不是 type：客户端 PrestigeData:InitData 把它直接当 mPrestigeInfo 的 key，
// 而 UIMissionCtrl 用 type→itemID 映射去查这个 key。
func (s *Store) renownLocked(uid int32) []*pb.Renown {
	bucket := s.ensurePrestigeLocked(uid)
	out := make([]*pb.Renown, 0, len(bucket))
	for _, p := range bucket {
		if p == nil || p.ItemID <= 0 {
			continue
		}
		out = append(out, &pb.Renown{
			RenownId: protoInt32(p.ItemID),
			Num:      protoInt32(p.Num),
			Level:    protoInt32(p.Level),
			Id:       protoInt32(p.ItemID),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].GetRenownId() < out[j].GetRenownId() })
	return out
}

// RenownSnapshot 返回全量声望的客户端投影（8001 首屏用）。
func (s *Store) RenownSnapshot(uid int32) ([]*pb.Renown, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, found := s.players[uid]; !found {
		return nil, false
	}
	return s.renownLocked(uid), true
}

// EnsureTaskChain 把一条任务链上「当前应展示」的节点登记进存档并返回全量进度。
//
// 【为什么要服务端物化链节点】
// TaskData_Xls 的 519 行里 420 个 id 是别的行的 nextTask，构成单链；客户端
// MissionDataManager.GetMissionByType 对 state==ACQUIRED 且 nextTask>0 的任务
// 直接跳过（链式任务已领即隐藏）。若服务端只发「玩家已触达的节点」，新号首屏
// 任务页签会是空的 —— 因为一条进度都还没建。这里在 8001 推送前把每条链的
// 链头物化，玩家完成链头后由 AdvanceTaskProgressLocked 推进，领取后
// nextTask 自然成为下一条要展示的节点。
//
// heads 由调用方按业务类型挑选（例如只挑 type==3 的例行任务）。
func (s *Store) EnsureTaskChain(uid int32, heads []int32) []*model.PlayerTaskProgress {
	if len(heads) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, found := s.players[uid]; !found {
		return nil
	}
	if s.playerTasks == nil {
		s.playerTasks = make(map[int32]map[int32]*model.PlayerTaskProgress)
	}
	bucket := s.playerTasks[uid]
	if bucket == nil {
		bucket = make(map[int32]*model.PlayerTaskProgress)
		s.playerTasks[uid] = bucket
	}
	changed := false
	for _, id := range heads {
		if id <= 0 || bucket[id] != nil {
			continue
		}
		s.ensureTaskLocked(uid, id)
		changed = true
	}
	if changed {
		s.savePlayerLocked(uid)
	}
	return s.taskSnapshotLocked(uid)
}
