package storage

// ============================================================================
// 养成五件套（4013 觉醒 / 4015 突破 / 4036 升星）的原子提交层。
//
// 设计原则（与 4001 CommitArmorGirlUpLevel 同构）：
//   一把写锁内完成「复核 → 扣道具 → 删除狗粮 → 写回目标战姬 → 落盘」，
//   任一复核失败立即返回失败码且【零改动】。
//
// 为什么不能复用 CommitArmorGirlUpLevel：那个函数只接单个目标 + 金币消耗，
// 4036 是批量（多条 sourceId/usedId），4015 要扣道具而不是金币。
// ============================================================================

import (
	"server/config"
	"server/model"
)

// GrowthCommitResult 是成长类提交结果（storage 不依赖 pb，错误码由 handler 翻译）。
type GrowthCommitResult int

const (
	// GrowthCommitOK 提交成功。
	GrowthCommitOK GrowthCommitResult = iota
	// GrowthCommitTargetMissing 目标战姬不存在。
	GrowthCommitTargetMissing
	// GrowthCommitBadDrop 狗粮非法（不存在 / 重复 / 等于目标 / 已锁定）。
	GrowthCommitBadDrop
	// GrowthCommitDropWearsEquip 狗粮身上还穿着装备（t30/F3）：先经 4005 卸下
	// 再提交，否则删除后装备的 AgID 悬空。
	GrowthCommitDropWearsEquip
	// GrowthCommitLackItem 道具不足。
	GrowthCommitLackItem
	// GrowthCommitFailed 其它失败（参数非法等）。
	GrowthCommitFailed
)

// GrowthCommit 描述一次成长提交。
type GrowthCommit struct {
	// Updates 目标战姬的新状态（GUID 用于定位，整对象替换）。
	Updates []*model.ArmorGirl
	// DropAGs 需要删除的战姬实例 id（升星狗粮）。
	DropAGs []int32
	// ConsumeItems 需要扣除的道具（道具 id → 数量），突破材料走这里。
	ConsumeItems map[int32]int32
	// ConsumeGold 需要扣除的金币（4036 升星按 Systemconfig 99900051 计费）。
	// 与删狗粮同一把锁内校验并扣除，避免「升星成功但没扣钱」。
	ConsumeGold int64
	// TaskEvents 是本次成长提交要向任务系统上报的事件（t29）。
	//
	// 由调用方（handler）指定，因为同一个提交函数服务多个玩法：
	//   4004 技能升级 → TaskCounterAgSkillUp
	//   4036 升星     → TaskCounterAgStarUp
	//   4013 觉醒 / 4015 突破 目前无对应 funType，不传。
	// storage 只负责在**扣料成功之后**把它们记进计数器，不做 funType 翻译 ——
	// 翻译表在 task_counter_map.go，放在这一层会与 handler 口径分叉。
	TaskEvents []TaskEvent
}

// CommitArmorGirlGrowth 单锁原子提交成长结果。
func (s *Store) CommitArmorGirlGrowth(uid int32, c GrowthCommit) GrowthCommitResult {
	if len(c.Updates) == 0 {
		return GrowthCommitFailed
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	list := s.playerArmorGirls[uid]
	byGUID := make(map[int32]int, len(list))
	for i, ag := range list {
		if ag != nil {
			byGUID[ag.GUID] = i
		}
	}

	// ---- 校验阶段（任何失败都在写操作之前返回）----
	drop := make(map[int32]bool, len(c.DropAGs))
	for _, id := range c.DropAGs {
		switch s.checkArmorGirlDropLocked(uid, list, byGUID, 0, id, drop) {
		case armorGirlDropWearsEquip:
			return GrowthCommitDropWearsEquip
		case armorGirlDropInvalid:
			return GrowthCommitBadDrop
		}
	}
	for _, up := range c.Updates {
		if up == nil {
			return GrowthCommitFailed
		}
		_, found := byGUID[up.GUID]
		if !found {
			return GrowthCommitTargetMissing
		}
		if drop[up.GUID] {
			return GrowthCommitBadDrop // 目标不能同时当狗粮
		}
	}
	if c.ConsumeGold > 0 {
		if pl := s.players[uid]; pl == nil || pl.Gold < c.ConsumeGold {
			return GrowthCommitLackItem
		}
	}
	for itemID, need := range c.ConsumeItems {
		if need <= 0 {
			return GrowthCommitFailed
		}
		bucket := s.playerItems[uid]
		if bucket == nil || bucket[itemID] == nil || bucket[itemID].Count < need {
			return GrowthCommitLackItem
		}
	}

	// ---- 写阶段 ----
	if c.ConsumeGold > 0 {
		s.players[uid].Gold -= c.ConsumeGold
	}
	for itemID, need := range c.ConsumeItems {
		bucket := s.playerItems[uid]
		it := bucket[itemID]
		it.Count -= need
		it.UpdateTime = s.nextItemUpdateTimeLocked()
		if it.Count <= 0 {
			delete(bucket, itemID)
		}
	}
	if len(drop) > 0 {
		// 狗粮被吞前先记录其历史最高星级，避免消耗后丢失图鉴/科技树统计。
		s.observeArmorGirlMaxStarsLocked(uid)
		out := make([]*model.ArmorGirl, 0, len(list))
		removedTables := make(map[int32]bool, len(drop))
		for _, ag := range list {
			if ag == nil {
				continue
			}
			if drop[ag.GUID] {
				removedTables[ag.TableID] = true
				continue
			}
			out = append(out, ag)
		}
		s.playerArmorGirls[uid] = out
		s.clearFormationRefsLocked(uid, drop, removedTables)
	}
	for _, up := range c.Updates {
		// 删除狗粮后索引已变，按 GUID 重新定位。
		for i, ag := range s.playerArmorGirls[uid] {
			if ag != nil && ag.GUID == up.GUID {
				s.playerArmorGirls[uid][i] = up
				break
			}
		}
		// 升级/升星/觉醒/数据链/技能全部走这里 ⇒ 战力在此统一同源刷新
		// （handler 回包里的 rsp.Info 就是 up 本身，刷新后天然带上新值）。
		s.refreshCombatLocked(up)
		s.recordArmorGirlMaxStarLocked(uid, up.TableID, up.Star)
	}
	s.observeArmorGirlMaxStarsLocked(uid)
	// 任务事件必须在扣料/删狗粮都成功之后才记：走到这里已经不可能回滚，
	// 记早了会在失败路径上凭空推进任务进度。
	for _, ev := range c.TaskEvents {
		s.recordTaskEventLocked(uid, ev.Key, ev.Delta)
	}
	if c.ConsumeGold > 0 {
		s.recordTaskEventLocked(uid, TaskCounterGoldSpent, int32(c.ConsumeGold))
	}
	if len(c.TaskEvents) > 0 || c.ConsumeGold > 0 {
		s.recomputeTaskProgressLocked(uid)
	}
	s.savePlayerLocked(uid)
	return GrowthCommitOK
}

// ============================================================================
// 战斗结算经验（t11r2/t25）：结算值 + AglevelData 阈值升级。
//
// 数值来源（t25 验收 3）：SettleBattle 的 agExp 入参优先（handler 由 2003
// 请求体透传）；请求体未携带（真实客户端恒发空 protobuf，agExp 恒为 0，
// 见 handler/pve.go HandleSettleAccounts 注释）时，回退到 SectionData 配表
// GirlExp（config.SectionConfig，通关基础数值列）。此处不引入任何硬编码
// 数额。StageData_Xls.hero_exp 在本仓库服务端不存在，无证据不得虚构；
// 本实现【不宣称为原服公式实证】。
// 受领集合与旧实现一致（结算时该 uid 名下全量战姬，含同事务掉落），
// 不扩大、不缩小。
//
// 失败语义诚实声明（t25 验收 5）：t11 之前旧实现失败也按 +150 照发（无升级）；
// t11 起仅胜利发放，失败 AgExp 空列表且战姬存档零改动——这是 t11 引入的
// 行为变更（t10 要求失败严禁分发）。指挥官经验块（Power 扣减/CurExp+100）
// 是既有行为，胜负都走，本任务未改动：同一次失败里指挥官 +100、战姬 0
// 的分野是现状，不是“语义保持”。
// ============================================================================

// applyBattleExpLocked 给单只战姬加战斗经验并按阈值升级，返回本次实际
// 生效的 Num（回包用）。调用方必须持有 s.mu 写锁（SettleBattle 内调用）。
//
// 语义（与 4001 PlanUpLevel / login BuildArmorGirlInfo 同源）：
//   - Level/CurExp/MaxExp 三件套写回；MaxExp 走 AglevelData（满级为 0）。
//   - 实际生效（num>0）时同步刷新 UpdateTime，走与 4001 同一计数器
//     （s.nextArmorGirlUpdateTimeLocked，t25 验收 2），客户端严格大于旧值
//     才刷新（AGDataManager.lua:227）。零改动路径不碰 UpdateTime。
//   - 已达星级上限（Level >= MaxLevel(star)）：截断，零改动，返回 0。
//   - 配表缺失（未知 TableID / 缺 LevelExp 行）：退化为纯累加，不崩溃；
//     该分支只应出现在测试夹具外来表 ID，生产战姬恒有配表。
func (s *Store) applyBattleExpLocked(ag *model.ArmorGirl, add int32) int32 {
	if ag == nil || add <= 0 {
		return 0
	}
	stamp := func() {
		ag.UpdateTime = s.nextArmorGirlUpdateTimeLocked()
	}
	g, err := config.GetAGGrowth()
	if err != nil || g == nil {
		ag.CurExp += add
		stamp()
		return add
	}
	maxLevel := g.MaxLevel(ag.Star)
	if maxLevel <= 0 {
		ag.CurExp += add
		stamp()
		return add
	}
	if ag.Level >= maxLevel {
		return 0
	}
	meta, ok := g.Meta(ag.TableID)
	if !ok || meta == nil {
		ag.CurExp += add
		stamp()
		return add
	}
	lvl := ag.Level
	if lvl < 1 {
		lvl = 1
	}
	total := ag.CurExp + add
	for lvl < maxLevel {
		need, ok := g.LevelExp(meta.Rare, lvl)
		if !ok || need <= 0 {
			break
		}
		if total < need {
			break
		}
		total -= need
		lvl++
	}
	ag.Level = lvl
	ag.CurExp = total
	stamp()
	if lvl >= maxLevel {
		ag.MaxExp = 0
	} else if v, ok := g.LevelExp(meta.Rare, lvl); ok {
		ag.MaxExp = v
	}
	// 等级变了 ⇒ 战力必须同源刷新（CountFightValue 的等级项直接吃 ag.Level）。
	s.refreshCombatLocked(ag)
	return add
}
