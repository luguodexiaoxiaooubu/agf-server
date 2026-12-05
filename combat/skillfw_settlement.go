package combat

// SkillFW settlement orchestration — EXECUTION_CONTRACT §§1/4.2 / SHARED_CONTRACTS §5.2（6019）。
//
// 独立结算与 Cast 并列且不可互转：无 Cast、无 CastCommit、不付技能费用、不设
// 行动标记/CD。逐结算单元（单 DOT/HOT 跳）为独立 Invocation，经 L4 ApplyDelta
// 写入（Scope=settlement，单元级幂等），时钟推进经 SkillFWTickLifecycle。
// 两层幂等分工（IM-01）：本文件按 SettlementID 记整条请求结果（重放返回既有
// 结果、不重推进），单元级重入由 DeltaIdemKey 负责（互不替代）。
//
// 绑定变化（换波/形态/追加）在结算前按序应用：只刷新目标单位 FinalBinding 并
// append 归属（SkillFWRefreshBinding），不重建在途 cast、不产生费用。
// 反应队列与 cast 各自实例：去重窗口以结算作用域为界（t35Seen 本结算内有效）。

// SkillFWSettlementState 结算路径所需状态能力（写门 + 只读视图 + 时钟推进）。
type SkillFWSettlementState interface {
	SkillFWStateWriter
	SkillFWUnitReader
	SkillFWTickLifecycle(phase SkillFWLifecyclePhase, scope []SkillFWActorRef) SkillFWLifecycleOutcome
}

// SkillFWSettlementUnit 单个结算单元（一条 DOT/HOT 跳或一次到期清理）。
type SkillFWSettlementUnit struct {
	Target  SkillFWActorRef
	StateID int32
	Effect  SkillFWEffectKey
	Value   int64
}

// SkillFWSettleReactionFunc 结算单元 → 反应请求数据（producer 映射目前无证据；未注入即不产）。
type SkillFWSettleReactionFunc func(unit SkillFWSettlementUnit, out SkillFWDeltaOutcome) []SkillFWReactionRequest

// SkillFWSettlementDeps 结算编排依赖。
type SkillFWSettlementDeps struct {
	BattleID         int64
	Defs             SkillFWDefinitionSource
	State            SkillFWSettlementState
	ReactionQueues   SkillFWReactionQueueFactory
	ReactionConsumer SkillFWReactionConsumer
	SettleReactions  SkillFWSettleReactionFunc
}

// SkillFWSettlementInput 一次 6019 推进的输入：作用域单位（顺序即执行顺序）与绑
// 定变化事实（由 orch 产生并带 Seq）。
type SkillFWSettlementInput struct {
	Scope   []SkillFWActorRef
	Changes []SkillFWBindingChange
}

// SkillFWSettlementStatus 结算终态。
type SkillFWSettlementStatus string

const (
	SkillFWSettlementApplied  SkillFWSettlementStatus = "applied"
	SkillFWSettlementReplayed SkillFWSettlementStatus = "replayed"
	SkillFWSettlementRefused  SkillFWSettlementStatus = "refused"
	SkillFWSettlementAborted  SkillFWSettlementStatus = "partial_aborted"
)

// SkillFWSettlementUnitOutcome 单结算单元结果。
type SkillFWSettlementUnitOutcome struct {
	Unit         SkillFWSettlementUnit
	InvocationID uint64
	Delta        SkillFWStateDelta
	Outcome      SkillFWDeltaOutcome
}

// SkillFWSettlementResult 一次结算的事实结果。
type SkillFWSettlementResult struct {
	Envelope       SkillFWSettlementEnvelope
	Loadout        SkillFWResolvedLoadout
	BindingChanges []SkillFWBindingChange
	Advanced       SkillFWLifecycleOutcome
	Units          []SkillFWSettlementUnitOutcome
	Reactions      []SkillFWReactionItem
	Status         SkillFWSettlementStatus
	Terminal       SkillFWInvocationTerminal
	Replayed       bool
	Issues         []SkillFWIssue
}

// SkillFWSettlementOrchestrator 结算编排者；单场单实例、串行使用。
type SkillFWSettlementOrchestrator struct {
	deps          SkillFWSettlementDeps
	settlements   map[uint64]SkillFWSettlementResult
	invocationSeq uint64
}

// SkillFWNewSettlementOrchestrator 构造结算编排者。
func SkillFWNewSettlementOrchestrator(deps SkillFWSettlementDeps) *SkillFWSettlementOrchestrator {
	return &SkillFWSettlementOrchestrator{deps: deps, settlements: make(map[uint64]SkillFWSettlementResult)}
}

// SkillFWPrepareSettlement 6019 准备形态：只产出有序操作序列（无 Cast、无费用）。
// 满足 SkillFWSettlementPrepareFunc 形态，供组合根注册。
func (o *SkillFWSettlementOrchestrator) SkillFWPrepareSettlement(env SkillFWSettlementEnvelope, loadout SkillFWResolvedLoadout) (SkillFWOpSequence, []SkillFWIssue) {
	var issues []SkillFWIssue
	issues = append(issues, SkillFWValidateSettlementEnvelope(env)...)
	if !SkillFWSemanticEqual(env.RuleVersion, loadout.Rules) {
		issues = append(issues, SkillFWNewIssue(SkillFWClsValidation, SkillFWCodeUnknownDomain,
			SkillFWEffectKey{}, "settlement version is not the battle-frozen rule version", true))
	}
	if skillFWHasBlockingIssue(issues) {
		return nil, issues
	}
	return nil, nil
}

// SkillFWSettle 执行一次 6019 结算。
func (o *SkillFWSettlementOrchestrator) SkillFWSettle(env SkillFWSettlementEnvelope, loadout SkillFWResolvedLoadout, in SkillFWSettlementInput) (SkillFWSettlementResult, []SkillFWIssue) {
	if rec, ok := o.settlements[env.SettlementID]; ok {
		rec.Replayed = true
		rec.Status = SkillFWSettlementReplayed
		return rec, nil
	}
	res := SkillFWSettlementResult{Envelope: env, Loadout: SkillFWCloneResolvedLoadout(loadout), Status: SkillFWSettlementApplied}
	var issues []SkillFWIssue
	issues = append(issues, SkillFWValidateSettlementEnvelope(env)...)
	if !SkillFWSemanticEqual(env.RuleVersion, loadout.Rules) {
		issues = append(issues, SkillFWNewIssue(SkillFWClsValidation, SkillFWCodeUnknownDomain,
			SkillFWEffectKey{}, "settlement version is not the battle-frozen rule version", true))
	}
	if skillFWHasBlockingIssue(issues) {
		res.Status = SkillFWSettlementRefused
		res.Issues = issues
		return res, issues
	}

	// 作用域：显式作用域优先；缺省退化为本轮推进对象（CurrentActor 缺失即不推进）。
	scope := append([]SkillFWActorRef{}, in.Scope...)
	if len(scope) == 0 {
		if _, ok := o.deps.State.SkillFWUnitView(env.Actor); !ok {
			issues = append(issues, SkillFWNewIssue(SkillFWClsExecutionRefuse, SkillFWCodeMissingRow,
				SkillFWEffectKey{}, "settlement without scope and without a present current actor does not advance", true))
			res.Status = SkillFWSettlementRefused
			res.Issues = issues
			return res, issues
		}
		scope = []SkillFWActorRef{env.Actor}
	}

	// 绑定变化：按序刷新，阻塞即整条不推进（无副作用前拒绝）。
	next := SkillFWCloneResolvedLoadout(loadout)
	for _, change := range in.Changes {
		updated, changeIssues := SkillFWRefreshBinding(next, change, o.deps.Defs)
		issues = append(issues, changeIssues...)
		if skillFWHasBlockingIssue(changeIssues) {
			res.Status = SkillFWSettlementRefused
			res.Issues = issues
			return res, issues
		}
		next = updated
		res.BindingChanges = append(res.BindingChanges, SkillFWCloneBindingChange(change))
	}
	res.Loadout = next

	// 时钟推进：全局回合末相位（先结算后递减的顺序由 state 契约两段式承担）。
	res.Advanced = o.deps.State.SkillFWTickLifecycle(SkillFWPhaseRoundEndTick, scope)
	issues = append(issues, res.Advanced.Issues...)

	// 逐结算单元：DOT/HOT 每跳一条独立 Invocation，Scope=settlement。
	var queue *SkillFWReactionQueue
	if o.deps.ReactionQueues != nil {
		queue = o.deps.ReactionQueues("settle:" + skillFWUintString(env.SettlementID))
	}
	abort := false
	for _, unitRef := range scope {
		if abort {
			break
		}
		view, ok := o.deps.State.SkillFWUnitView(unitRef)
		if !ok {
			issues = append(issues, SkillFWNewIssue(SkillFWClsExecutionRefuse, SkillFWCodeMissingRow,
				SkillFWEffectKey{}, "settlement scope unit not in battle", false))
			continue
		}
		if view.IsDead {
			continue
		}
		batchSeq := uint16(0)
		for _, status := range view.Statuses {
			if status == nil || status.Applied.Value == 0 {
				continue
			}
			unit := SkillFWSettlementUnit{
				Target:  unitRef,
				StateID: status.StateID,
				Effect:  status.Provenance.Effect,
				Value:   status.Applied.Value,
			}
			o.invocationSeq++
			unitKey := SkillFWDeltaIdemKey{
				BattleID:           o.deps.BattleID,
				CastOrSettlementID: env.SettlementID,
				Scope:              SkillFWIdemScopeSettlement,
				Effect:             unit.Effect,
				InvocationID:       o.invocationSeq,
				Target:             unitRef,
				BatchSeq:           batchSeq,
			}
			batchSeq++
			line := SkillFWDeltaLine{
				Field: SkillFWFieldDamage,
				Op:    SkillFWDeltaAdd,
				Value: status.Applied.Value,
				Provenance: SkillFWWriteProvenance{
					Ownership:    SkillFWOwnNew,
					Effect:       unit.Effect,
					InvocationID: o.invocationSeq,
					Origin:       SkillFWOriginRef{Kind: SkillFWOriginSettlement, SettlementID: &env.SettlementID},
					Display:      "settle:" + skillFWUintString(env.SettlementID),
				},
			}
			if status.Applied.Value < 0 {
				line.Field = SkillFWFieldHeal
				line.Value = -status.Applied.Value
			} else {
				// DOT 口径与 state 结算相同：直接 HP 伤害穿盾（穿盾等价性原版未证）。
				line.BypassShield = true
			}
			delta := SkillFWStateDelta{IdemKey: unitKey, Lines: []SkillFWDeltaLine{line}}
			outs, applyIssues := o.deps.State.ApplyDelta([]SkillFWStateDelta{delta})
			issues = append(issues, applyIssues...)
			var outcome SkillFWDeltaOutcome
			if len(outs) != 0 {
				outcome = outs[0]
			}
			res.Units = append(res.Units, SkillFWSettlementUnitOutcome{
				Unit:         unit,
				InvocationID: o.invocationSeq,
				Delta:        delta,
				Outcome:      outcome,
			})
			if queue != nil && o.deps.SettleReactions != nil {
				for _, req := range o.deps.SettleReactions(unit, outcome) {
					if _, enqIssues := queue.SkillFWEnqueue(req, 0); len(enqIssues) != 0 {
						issues = append(issues, enqIssues...)
					}
				}
			}
			if skillFWHasBlockingIssue(applyIssues) ||
				outcome.Terminal == SkillFWTerminalAborted || outcome.Terminal == SkillFWTerminalPartialAbort {
				// 中止终态：保留已写子树，停止剩余单元，不从头重放。
				abort = true
				res.Status = SkillFWSettlementAborted
				res.Terminal = SkillFWTerminalPartialAbort
				issues = append(issues, SkillFWNewIssue(SkillFWClsExecutionRefuse, SkillFWCodeInvocationAborted,
					unit.Effect, "settlement aborted; applied units are kept and not replayed", true))
				break
			}
			if outcome.Status == SkillFWDeltaSkippedDead {
				// 单元致死已发生：剩余状态跳不再结算（防双致命）。
				break
			}
		}
	}

	// 反应批次消费（本结算作用域，copy-clear，不递归）。
	if queue != nil {
		drain, drainIssues := queue.SkillFWDrain(o.skillFWLiveness, o.skillFWConsumeReaction)
		res.Reactions = drain.Consumed
		issues = append(issues, drainIssues...)
	}
	if res.Status == SkillFWSettlementApplied {
		res.Terminal = SkillFWTerminalCompleted
	}
	res.Issues = issues
	o.settlements[env.SettlementID] = res
	return res, issues
}

func (o *SkillFWSettlementOrchestrator) skillFWLiveness(a SkillFWActorRef) bool {
	v, ok := o.deps.State.SkillFWUnitView(a)
	return ok && !v.IsDead
}

func (o *SkillFWSettlementOrchestrator) skillFWConsumeReaction(item *SkillFWReactionItem) (SkillFWReactionStatus, string, []SkillFWReactionRequest) {
	if o.deps.ReactionConsumer == nil {
		return SkillFWReactionSkipped, "consumer-not-registered", nil
	}
	return o.deps.ReactionConsumer(item)
}

// 编译期断言：结算准备入口满足组合根的 SkillFWSettlementPrepareFunc 形态。
var _ SkillFWSettlementPrepareFunc = (*SkillFWSettlementOrchestrator)(nil).SkillFWPrepareSettlement
