package combat

import (
	"sort"
	"sync"
	"sync/atomic"
)

// t272: 15007602 (银河协同式神) 的原文追加条款。
//
// i18n Skilloverview_lvNDesc_15007602:
//   有 85/90/100% 概率造成电击状态，持续 2 回合。
//   若攻击后目标处于电击状态，则追加使用银月缭乱(15007601)。
//   追加攻击时，电击状态触发概率提高至 100%。
//
// 触发点: executeSkillLocked 尾部 (命中与状态施加都已完成, !isExtraAction),
// 与既有追击/额外行动同域, 因此反击/援助/追加本身不会再触发本追加 (不递归).
// 追加上下文通过 t35ExtraReq.t272ForceShock100 在 executeExtraSkillStageLocked 内按引擎作用域开启,
// 只在该上下文内把 50000331 概率取原文 100%,
// 普通施放 (15007602 的 85/90/100, 15007682 的 75, 手放 15007601 的 35/40/50) 不变.

const (
	t272FollowSkill int32 = 15007601
	t272ShockState  int32 = 50000331
)

// t272TriggerSkills：触发追加的具名技能集合。
// 基础 15007602 + 专武替换行 15007611..15007614（ExclusiveweaponlevellinkData skillChange 链
// {15007604,15007611}→{15007611,15007612}→…，均为白狐银河 S2 的合法玩家替换行）；这些行原文
// 仍写「若攻击后目标处于〈电击〉状态，则追加使用「银月缭乱」。追加攻击时，〈电击〉触发概率提高至 100%」
// （I18n Skilloverview_lv1Desc_15007611/15007614 实查），因此同一实现覆盖，不另立分支。
var t272TriggerSkills = map[int32]bool{
	15007602: true,
	15007611: true,
	15007612: true,
	15007613: true,
	15007614: true,
}

var (
	t272FollowUpMu     sync.RWMutex
	t272FollowUpScopes = map[*CombatEngine]int{}
	t272FollowUpCount  int32
)

func (e *CombatEngine) t272EnterForceShock100() func() {
	if e == nil {
		return func() {}
	}
	t272FollowUpMu.Lock()
	t272FollowUpScopes[e]++
	t272FollowUpMu.Unlock()
	return func() {
		t272FollowUpMu.Lock()
		if cur := t272FollowUpScopes[e] - 1; cur <= 0 {
			delete(t272FollowUpScopes, e)
		} else {
			t272FollowUpScopes[e] = cur
		}
		t272FollowUpMu.Unlock()
	}
}

func (e *CombatEngine) t272IsForceShock100() bool {
	if e == nil {
		return false
	}
	t272FollowUpMu.RLock()
	active := t272FollowUpScopes[e] > 0
	t272FollowUpMu.RUnlock()
	return active
}

func t272FollowUpCountSnapshot() int32 {
	return atomic.LoadInt32(&t272FollowUpCount)
}

func t272RecordFollowUp() {
	atomic.AddInt32(&t272FollowUpCount, 1)
}

// t272ForceShock100 在追加施放上下文里把电击概率提到原文 100%。
func t272ForceShock100(specs []ActiveBuffSpec, followUp bool) []ActiveBuffSpec {
	if !followUp {
		return specs
	}
	for i := range specs {
		if specs[i].StateID == t272ShockState {
			specs[i].Probability = 100
		}
	}
	return specs
}

// t272ExtraShockFollowUpLocked 攻击后检查目标当前是否处于电击, 是则追加一次银月缭乱。
func (e *CombatEngine) t272ExtraShockFollowUpLocked(actor *CombatFighter, sk *CombatSkill) {
	if e == nil || !t35IsAlive(actor) || sk == nil || sk.IsPassive || !t272TriggerSkills[sk.OverviewID] {
		return
	}
	idx, ok := t272FollowSkillIndex(actor)
	if !ok {
		return
	}
	pool := TargetPoolForBoxType(sk.BoxType, actor.Side, e.Players, e.Enemies)
	positions := make([]int32, 0, len(pool))
	for pos := range pool {
		positions = append(positions, pos)
	}
	sort.Slice(positions, func(i, j int) bool { return positions[i] < positions[j] })
	var target *CombatFighter
	for _, pos := range positions {
		f := pool[pos]
		// t292：IsDead 由唯一的死亡写入点在结算期落地，同一施放内被击杀的目标此刻可能仍是 HP<=0/未标死，
		// 两种都按「已死」跳过（死亡目标不吃状态，也不该被追加）。
		if f == nil || f.IsDead || f.HP <= 0 || !t272HasShock(f) {
			continue
		}
		target = f
		break
	}
	if target == nil {
		return
	}
	t272FollowUpLocked(e, actor, idx, target)
}

// t272FollowUpLocked 将一次追加施放排入 t35 额外行动队列（调用方已持有 e.mu）。
func t272FollowUpLocked(e *CombatEngine, actor *CombatFighter, idx int32, target *CombatFighter) {
	e.t35RunExtraLocked(t35ExtraReq{
		actor:             actor.ID,
		actorRef:          t35ActorRefForEngineLocked(e, actor),
		actorRefRequired:  true,
		slot:              idx,
		targetPos:         target.Position,
		stageparam:        4,
		key:               t35EventKey("t272:shock-follow", actor.ID, target.ID),
		t272ForceShock100: true,
	})
}

func t272HasShock(f *CombatFighter) bool {
	for _, b := range f.Buffs {
		if b != nil && b.StateID == t272ShockState {
			return true
		}
	}
	return false
}

func t272FollowSkillIndex(actor *CombatFighter) (int32, bool) {
	for idx, s := range actor.Skills {
		if s != nil && s.OverviewID == t272FollowSkill {
			return idx, true
		}
	}
	return 0, false
}
