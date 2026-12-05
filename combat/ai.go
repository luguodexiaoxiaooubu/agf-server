package combat

import (
	"fmt"
	"log"
	"strings"

	"server/config"
)

// checkStoryTrigger 半血剧情触发器：BOSS 血量首次降到 <=50% 时触发一次
func (e *CombatEngine) checkStoryTrigger(target *CombatFighter) {
	if target == nil || e.StoryTriggered || target.MaxHP <= 0 {
		return
	}
	// 仅 BOSS，且该战斗已配置半血剧情事件
	if !target.IsBoss || e.StoryEventID <= 0 {
		return
	}
	if target.HP*2 > target.MaxHP {
		return
	}
	e.StoryTriggered = true
	e.PendingStory = true
	e.StoryLog = append(e.StoryLog, target.Name)
	log.Printf("[Combat] 半血剧情触发: %s HP=%d/%d (battleId=%d storyEvent=%d)",
		target.Name, target.HP, target.MaxHP, e.BattleID, e.StoryEventID)
}

// ConsumePendingStory 取走一笔待下发的剧情触发
func (e *CombatEngine) ConsumePendingStory() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.PendingStory {
		return false
	}
	e.PendingStory = false
	return true
}

// logSkillLoadout 开战时打印双方技能装载情况，便于实机核对"技能是否与配表一致"
func (e *CombatEngine) logSkillLoadout() {
	e.mu.RLock()
	defer e.mu.RUnlock()
	for _, f := range e.Players {
		parts := make([]string, 0, len(f.SkillListPb))
		for _, s := range f.SkillListPb {
			parts = append(parts, fmt.Sprintf("slot%d:ov=%d,sum=%d,lv=%d,mark=%v",
				s.GetPos(), s.GetSkillovid(), s.GetSumid(), s.GetSkilllv(), s.GetMarklist()))
		}
		log.Printf("[Combat] 战姬装载 %s(pos%d) %d技 %s", f.Name, f.Position, len(parts), strings.Join(parts, " | "))
	}
	for _, f := range e.Enemies {
		parts := make([]string, 0, len(f.SkillListPb))
		for _, s := range f.SkillListPb {
			parts = append(parts, fmt.Sprintf("slot%d:ov=%d,sum=%d", s.GetPos(), s.GetSkillovid(), s.GetSumid()))
		}
		log.Printf("[Combat] 敌人装载 %s(pos%d) %d技 %s", f.Name, f.Position, len(parts), strings.Join(parts, " | "))
	}
}

// EnemyAct 敌人 AI 行动：选招 -> 选目标 -> 结算伤害
func (e *CombatEngine) EnemyAct() *SkillExecutionResult {
	e.mu.Lock()
	defer e.mu.Unlock()

	actor := e.CurrentActor
	if actor == nil || actor.Side != SideEnemy || actor.IsDead {
		return nil
	}
	if IsFighterStunned(actor) {
		log.Printf("[Combat] 敌人 %s 处于眩晕/控制状态无法行动", actor.Name)
		return nil
	}
	sk := ChooseSkillFor(actor)
	if sk == nil {
		log.Printf("[Combat] 敌人 %s 无可用技能", actor.Name)
		return nil
	}
	// t40：目标由真实战斗状态决定（挑衅 > 默认 Boss > 最低 HP% > 首个存活），
	// 不再硬编码位置 1。全体技能仍由 ExecuteSkill 内部按 TargetAmount 展开，
	// 这里的 targetPos 只是单目标锚点 / MainTarget 标记。
	targetPos := e.enemyAITargetPosLocked(actor, sk)
	log.Printf("[Combat] 敌人行动: %s 技能[%d]%s autoOrder=%d rate=%.2f charge=%v cd=%d target=%d",
		actor.Name, sk.SkillPos, sk.Name, sk.AutoOrder, sk.TotalRate, sk.IsCharge, sk.CurrentCD, targetPos)
	// 选招、控制门、目标与执行共享同一写锁；施法必须走不重入的锁内核。
	return e.executeSkillForActorLocked(actor, sk.SkillPos, targetPos, nil, false, false)
}

// enemyAITargetPosLocked 计算敌方 AI 本次技能的目标锚点。
//
// 证据与边界（原始客户端 CombatMainController.lua:2456-2557）：
//   - 挑衅（BuffInfluenceTaunt）优先于任何自动选目标；被挑衅者只能打挑衅来源。
//   - 己方池技能（boxType!=1）选己方当前 HP 百分比最低者；全满血时保持自身。
//   - 敌方池技能（boxType==1）默认分支 = 优先 Boss -> 最低 HP% -> 首个存活。
//   - 客户端 autoTargetPos（手动集火）和 1007 方案里的 per-skill
//     selectAutoPriority 没有服务端权威存档字段，这里不臆造；有方案优先级的
//     玩家自动战斗仍走 autoplan.ChooseTargetsBySelectPriority（1..4 已实现）。
//   - 原始 Lua 没有数值仇恨/威胁表，只有挑衅强制；不能捏造 aggro 概率。
//
// 调用方必须持有 e.mu（至少读锁）。
func (e *CombatEngine) enemyAITargetPosLocked(actor *CombatFighter, sk *CombatSkill) int32 {
	if e == nil || actor == nil || sk == nil {
		return 1
	}
	if taunter := e.tauntSourceLocked(actor); taunter != nil && taunter.Side != actor.Side && !taunter.IsDead {
		return taunter.Position
	}
	// t182：15100207 第 2 句「优先攻击攻击力最高的敌人」是原文点明的**目标挑选**子句，
	// 由共享 targetpicker 承接。优先级：挑衅（原版强制）> 本子句 > 敌方默认分支。
	// 只在敌方池（boxType==1）成立；子句按原文词法判定，不硬编码技能 id。
	if sk.BoxType == 1 && t182SkillTargetsHighestAtkFoe(sk) {
		if best := e.t182HighestAtkFoeLocked(actor); best != nil {
			return best.Position
		}
	}
	if pos, ok := e.phase3bS03EnemyAITargetPosLocked(actor, sk); ok {
		return pos
	}
	if pos, ok := e.wave2T1EnemyAITargetPosLocked(actor, sk); ok {
		return pos
	}
	if pos, ok := e.wave2NpAAITargetPosLocked(actor, sk); ok {
		return pos
	}
	pool := TargetPoolForSkill(sk, actor.Side, actor.Position, e.Players, e.Enemies)
	// defaultAutoPriority == 1401（如 15009682）：优先选择当前〈腐蚀〉层数最多的存活目标；全无腐蚀时回退正常 AI。
	if sk.BoxType == 1 {
		if cfgMgr := config.GetConfigManager(); cfgMgr != nil {
			if ov, ok := cfgMgr.GetSkillOverview(sk.OverviewID); ok && ov != nil && ov.DefaultAutoPriority == 1401 {
				var bestPos int32
				var bestStacks int32
				for _, f := range aliveSortedByPosition(t261MaskHiddenPositions(pool)) {
					if stacks := corrosionStackCount(f); stacks > bestStacks {
						bestStacks = stacks
						bestPos = f.Position
					}
				}
				if bestPos > 0 {
					return bestPos
				}
			}
		}
	}
	// 15904205 / 15904202 / 15904302 的原文明确优先攻击敌方编队一号位。
	if sk.BoxType == 1 && ((sk.OverviewID == 15904205 && sk.SkillLevel == 1) || phase3bS04EnemyTargetsSlot1(sk)) {
		if first := t261MaskHiddenPositions(pool)[1]; first != nil && !first.IsDead {
			return first.Position
		}
	}
	if IsSelfOnlySkill(sk) {
		return actor.Position
	}
	if ExcludesSelfAllySkill(sk) {
		// 初始 101 表示即使非自身存活队友满血也优先选中，仅在无其他存活队友时才回退 actor.Position 占位。
		return lowestHPPercentPos(pool, actor.Position, 101)
	}
	if sk.BoxType != 1 {
		// 初始 100 表示「满血不替换自身」：与 Lua 的 lowestHpPct=1.0 + 严格 < 一致。
		return lowestHPPercentPos(pool, actor.Position, 100)
	}
	// 敌方默认分支：bossEnemyPos -> minHpPctEnemyPos -> firstAlivePos -> 1。
	if pos := firstAliveBossPos(pool); pos > 0 {
		return pos
	}
	return lowestHPPercentPos(pool, 1, 101)
}

// lowestHPPercentPos 返回存活单位中当前 HP 百分比最低者的位置；同百分比按位置升序。
// fallback 在池内无存活单位时返回；initialPct 用于区分「满血也替换」与「满血保留 fallback」。
func lowestHPPercentPos(units map[int32]*CombatFighter, fallback, initialPct int32) int32 {
	bestPos, bestPct := int32(0), initialPct
	for _, u := range aliveSortedByPosition(units) {
		pct := hpPercentOf(u)
		if pct < bestPct {
			bestPos, bestPct = u.Position, pct
		}
	}
	if bestPos > 0 {
		return bestPos
	}
	if fallback > 0 {
		return fallback
	}
	return 1
}

// firstAliveBossPos 返回位置最小的存活 Boss；没有则 0。
func firstAliveBossPos(units map[int32]*CombatFighter) int32 {
	for _, u := range aliveSortedByPosition(units) {
		if u.IsBoss {
			return u.Position
		}
	}
	return 0
}

func aliveSortedByPosition(units map[int32]*CombatFighter) []*CombatFighter {
	if len(units) == 0 {
		return nil
	}
	alive := make([]*CombatFighter, 0, len(units))
	for _, u := range units {
		if u != nil && !u.IsDead {
			alive = append(alive, u)
		}
	}
	for i := 1; i < len(alive); i++ {
		cur := alive[i]
		j := i
		for j > 0 && alive[j-1].Position > cur.Position {
			alive[j] = alive[j-1]
			j--
		}
		alive[j] = cur
	}
	return alive
}

// chooseTargetPosBySelectPriority 是 selectAutoPriority 的确定性目标锚点适配层。
// 敌方 AI 没有该配置来源（见 enemyAITargetPosLocked 注释），故生产路径不传优先级；
// 保留此函数供玩家方案/测试复用已有 ChooseTargetsBySelectPriority 语义。
// actor 传 nil：属性克制类（6/7）在无施法者时退化为位置升序。
func chooseTargetPosBySelectPriority(units map[int32]*CombatFighter, fallback, priority int32) int32 {
	if picked := ChooseTargetsBySelectPriority(units, 1, priority, nil); len(picked) > 0 {
		return picked[0].Position
	}
	return fallback
}

// TickActorCooldowns 回合结束时仅递减指定行动者自身技能冷却（自身行动回合语义）
func (e *CombatEngine) TickActorCooldowns(actor *CombatFighter) {
	if e == nil || actor == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.SkillFWLiveLocked().TickActorCooldownsLocked(actor)
}

// TickRoundCooldowns 回合结束时递减双方技能冷却（全局模式）
func (e *CombatEngine) TickRoundCooldowns() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.SkillFWLiveLocked().TickRoundCooldownsLocked()
}
