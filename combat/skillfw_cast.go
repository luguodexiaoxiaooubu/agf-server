package combat

// SkillFW cast orchestration — EXECUTION_CONTRACT §1 / DETAILED_DESIGN §4.1（L2 orch）。
//
// Prepare（无副作用、不抽运行 RNG）→ Commit（唯一一次 CastCommit）→ Execute（逐
// 效果稳定顺序，逐效果 ApplyDelta）→ Finalize（事件事实与投影上下文交 L5）。
//
// 本文件独占：InvocationID/事件 Seq/OpSequence 序号、提交时点、反应入队与批次
// 消费、中止判定。效果层只产数据。费用只经 CastCommit 一次落地（R-01/R-03），
// 提交后禁止整 cast 回退 legacy（R-04：FallbackToLegacy 在已提交后返回阻塞
// legacy_entry_reentered）。
//
// 绑定快照按场冻结：Prepare 只认 loadout.Rules 身份与单位冻结 FinalBinding；
// 在途 cast 的执行不读实时绑定（D-T6-03a 绑定变化不重建在途 cast）。

// SkillFWCastState cast 路径所需状态能力（写门 + 只读视图 + 费用归属绑定 + 支援池）。
type SkillFWCastState interface {
	SkillFWStateWriter
	SkillFWUnitReader
	SkillFWNoteCastActor(castID uint64, actor SkillFWActorRef)
	SkillFWSupportEnergy() int32
}

// SkillFWCastEconomy cast 级代价与 effect 级规则收益（数据来源归 definition/integration）。
type SkillFWCastEconomy struct {
	Cost []SkillFWCommitLine
	Gain []SkillFWCommitLine
}

// SkillFWEconomySource 按技能取经济口径；未注入即拒绝（不补默认费用）。
type SkillFWEconomySource func(key SkillFWSkillKey, level int32) (SkillFWCastEconomy, []SkillFWIssue)

// SkillFWReactionQueueFactory 按去重作用域构造队列（cast/settlement 各自实例）。
type SkillFWReactionQueueFactory func(scope string) *SkillFWReactionQueue

// SkillFWReactionConsumer 反应消费执行者（具体反应执行映射目前无证据；未注册即
// 记 skipped/consumer-not-registered，不由框架伪造执行）。
type SkillFWReactionConsumer func(item *SkillFWReactionItem) (SkillFWReactionStatus, string, []SkillFWReactionRequest)

// SkillFWCastDeps cast 编排依赖（全部显式注入；nil 即拒绝，不造默认值）。
type SkillFWCastDeps struct {
	BattleID         int64
	Defs             SkillFWDefinitionSource
	State            SkillFWCastState
	Economy          SkillFWEconomySource
	Executor         *SkillFWEffectExecutor
	RNG              *SkillFWBattleRNG
	ReactionQueues   SkillFWReactionQueueFactory
	ReactionConsumer SkillFWReactionConsumer
}

// SkillFWCastResult 一次 cast 生命周期的事实结果（构造后只读）。
type SkillFWCastResult struct {
	Envelope       SkillFWCastEnvelope
	Plan           SkillFWCastPlan
	Commit         SkillFWCastCommit
	CommitOutcome  SkillFWCommitOutcome
	Committed      bool
	LegacyFallback bool
	Replayed       bool
	Effects        []SkillFWEffectResult
	Ops            SkillFWOpSequence
	Events         []SkillFWEventRecord
	Reactions      []SkillFWReactionItem
	Gains          []SkillFWCommitLine
	Issues         []SkillFWIssue
}

// SkillFWCastOrchestrator cast 生命周期编排者；单场单实例、串行使用。
type SkillFWCastOrchestrator struct {
	deps          SkillFWCastDeps
	casts         map[uint64]SkillFWCastResult
	invocationSeq uint64
	eventSeq      int64
	events        []SkillFWEventRecord
	queues        map[uint64]*SkillFWReactionQueue
}

// SkillFWNewCastOrchestrator 构造 cast 编排者。
func SkillFWNewCastOrchestrator(deps SkillFWCastDeps) *SkillFWCastOrchestrator {
	return &SkillFWCastOrchestrator{
		deps:   deps,
		casts:  make(map[uint64]SkillFWCastResult),
		queues: make(map[uint64]*SkillFWReactionQueue),
	}
}

// SkillFWEvents 返回累计事件事实（只读深拷贝）。
func (o *SkillFWCastOrchestrator) SkillFWEvents() []SkillFWEventRecord {
	out := make([]SkillFWEventRecord, len(o.events))
	copy(out, o.events)
	return out
}

// SkillFWInvocationCount 返回本场已签发的 InvocationID 数（编排独占序号）。
func (o *SkillFWCastOrchestrator) SkillFWInvocationCount() uint64 { return o.invocationSeq }

// SkillFWReactionQueueFor 返回该 cast 的反应队列（不存在则按工厂新建）。
func (o *SkillFWCastOrchestrator) SkillFWReactionQueueFor(castID uint64) *SkillFWReactionQueue {
	if q, ok := o.queues[castID]; ok {
		return q
	}
	if o.deps.ReactionQueues == nil {
		return nil
	}
	q := o.deps.ReactionQueues("cast:" + skillFWUintString(castID))
	o.queues[castID] = q
	return q
}

// skillFWCastFindUnit 在冻结装配里按身份找单位。
func skillFWCastFindUnit(loadout SkillFWResolvedLoadout, actor SkillFWActorRef) (SkillFWAssemblyResult, bool) {
	for _, u := range loadout.Units {
		if SkillFWActorEqual(u.Actor, actor) {
			return u, true
		}
	}
	return SkillFWAssemblyResult{}, false
}

// skillFWCastBindingContains 冻结 FinalBinding 是否含该技能（主技能或已生效副槽）。
func skillFWCastBindingContains(b SkillFWFinalBinding, key SkillFWSkillKey) bool {
	if b.Main == key {
		return true
	}
	for _, s := range b.Slots {
		if s == key {
			return true
		}
	}
	return false
}

// skillFWEffectSpecByKey 从定义里取指定效果。
func skillFWEffectSpecByKey(def SkillFWDefinition, key SkillFWEffectKey) (SkillFWEffectSpec, bool) {
	for _, e := range def.Effects {
		if e.Key == key {
			return e, true
		}
	}
	return SkillFWEffectSpec{}, false
}

// SkillFWPrepare 实现 cast 准备（无副作用、无运行随机）。满足 SkillFWCastPrepareFunc 形态。
func (o *SkillFWCastOrchestrator) SkillFWPrepare(env SkillFWCastEnvelope, loadout SkillFWResolvedLoadout) (SkillFWCastPlan, []SkillFWIssue) {
	plan := SkillFWCastPlan{Envelope: env}
	var issues []SkillFWIssue
	issues = append(issues, SkillFWValidateCastEnvelope(env)...)
	unit, found := skillFWCastFindUnit(loadout, env.Actor)
	if !found {
		issues = append(issues, SkillFWNewIssue(SkillFWClsValidation, SkillFWCodeMissingRow,
			SkillFWEffectKey{Skill: env.Skill}, "cast actor is not in the frozen loadout", true))
	}
	if !SkillFWSemanticEqual(env.RuleVersion, loadout.Rules) {
		issues = append(issues, SkillFWNewIssue(SkillFWClsValidation, SkillFWCodeUnknownDomain,
			SkillFWEffectKey{Skill: env.Skill}, "cast version is not the battle-frozen rule version", true))
	}
	if found && !skillFWCastBindingContains(unit.Final, env.Skill) {
		issues = append(issues, SkillFWNewIssue(SkillFWClsValidation, SkillFWCodeUnknownDomain,
			SkillFWEffectKey{Skill: env.Skill}, "skill is not in the frozen final binding of the actor", true))
	}
	var def SkillFWDefinition
	if o.deps.Defs == nil {
		issues = append(issues, SkillFWNewIssue(SkillFWClsValidation, SkillFWCodeMissingRow,
			SkillFWEffectKey{Skill: env.Skill}, "definition source not injected", true))
	} else if d, ok := o.deps.Defs.LookupSkill(env.Skill, loadout.Rules); ok {
		def = d
	} else {
		issues = append(issues, SkillFWNewIssue(SkillFWClsValidation, SkillFWCodeMissingRow,
			SkillFWEffectKey{Skill: env.Skill}, "skill definition missing for the frozen version", true))
	}
	if skillFWHasBlockingIssue(issues) {
		plan.Issues = issues
		return plan, issues
	}

	// 逐效果归属（R-15：同一 cast 内必须全 new 或全 legacy）。
	owner := make(map[SkillFWEffectKey]SkillFWOwnership, len(def.Effects))
	for _, e := range loadout.Ownership.Entries {
		if e.Effect.Skill == env.Skill {
			owner[e.Effect] = e.Owner
		}
	}
	newCount, legacyCount := 0, 0
	for _, eff := range def.Effects {
		own, ok := owner[eff.Key]
		if !ok {
			issues = append(issues, SkillFWNewIssue(SkillFWClsValidation, SkillFWCodeMissingRow,
				eff.Key, "effect ownership is not frozen in the loadout", true))
			continue
		}
		plan.Effects = append(plan.Effects, SkillFWPlannedEffect{Effect: eff.Key, Owner: own})
		switch own {
		case SkillFWOwnNew:
			newCount++
		case SkillFWOwnLegacy:
			legacyCount++
		default:
			issues = append(issues, SkillFWNewIssue(SkillFWClsValidation, SkillFWCodeUnknownDomain,
				eff.Key, "frozen ownership is neither new nor legacy", true))
		}
	}
	if newCount > 0 && legacyCount > 0 {
		issues = append(issues, SkillFWNewIssue(SkillFWClsValidation, SkillFWCodeOwnershipMixed,
			SkillFWEffectKey{Skill: env.Skill}, "cast mixes new and legacy effect ownership (R-15)", true))
	}
	if skillFWHasBlockingIssue(issues) {
		plan.Issues = issues
		return plan, issues
	}
	if legacyCount > 0 {
		// B2：提交前整 cast 保持 legacy（新路径不提交、不执行、不抽样；旧路径自付其费）。
		plan.GatePassed = false
		issues = append(issues, SkillFWNewIssue(SkillFWClsLegacyFallback, SkillFWCodeUnknownDomain,
			SkillFWEffectKey{Skill: env.Skill}, "frozen ownership is legacy: whole cast stays on the legacy path", false))
		plan.Issues = issues
		return plan, issues
	}

	// onCast 条件一次求值（R3-condition-snapshot）：Prepare 以提交前状态、按执行期
	// 相同输入求值并记入 plan.PreparedConditions；执行期消费同一结果，不在费用前后
	// 二次求值。effect_execute 及其他时点不在此求值，仍由执行期按其语义求值。
	plan.PreparedConditions = o.skillFWPrepareCastConditions(env, def, plan)

	// 空池整 cast 业务拒绝（R3，t8/t11/t12 审查证据）：仅 abort/fail 明示策略；
	// 可判定性取上段同一次求值结果（onCast + 确定概率 + 条件成立），不在费用前后
	// 重复判定；其余交执行期按原语义处理——条件不成立即跳过（Recoverable）。
	for _, pe := range plan.Effects {
		spec, found := skillFWEffectSpecByKey(def, pe.Effect)
		if !found {
			continue
		}
		if spec.EmptyPool != SkillFWEmptyPoolAbort && spec.EmptyPool != SkillFWEmptyPoolFail {
			continue
		}
		if spec.Timing != SkillFWTimingOnCast {
			continue
		}
		if spec.Chance.Permille != 1000 {
			continue
		}
		targets, selIssues := skillFWSelectTargets(spec, env.Actor, env.Actor, env.Targets.Candidates)
		issues = append(issues, selIssues...)
		if len(targets) != 0 || skillFWHasBlockingIssue(selIssues) {
			continue
		}
		cond, decided := plan.PreparedConditions[pe.Effect]
		if !decided || !cond.Passed {
			continue
		}
		issues = append(issues, SkillFWNewIssue(SkillFWClsExecutionRefuse, SkillFWCodeUnknownDomain,
			pe.Effect, "empty target pool with "+string(spec.EmptyPool)+" policy: whole cast refused before commit", true))
		plan.Issues = issues
		plan.BusinessRefused = true
		return plan, issues
	}

	// cast 级经济口径（唯一一次提交的内容）。
	if o.deps.Economy == nil {
		issues = append(issues, SkillFWNewIssue(SkillFWClsValidation, SkillFWCodeUnknownDomain,
			SkillFWEffectKey{Skill: env.Skill}, "cast economy requires injection (cost/cpGain source)", true))
		plan.Issues = issues
		return plan, issues
	}
	econ, econIssues := o.deps.Economy(env.Skill, env.Skill.Level)
	issues = append(issues, econIssues...)
	draft := SkillFWCastCommit{CastID: env.CastID, Lines: append([]SkillFWCommitLine{}, econ.Cost...)}
	issues = append(issues, SkillFWValidateCastCommit(draft)...)
	if skillFWHasBlockingIssue(issues) {
		plan.Issues = issues
		return plan, issues
	}
	plan.Cost = SkillFWCostPlan{Lines: append([]SkillFWCommitLine{}, econ.Cost...)}

	// 资源可行性：只读视图判定，不改状态。
	view, ok := o.deps.State.SkillFWUnitView(env.Actor)
	if !ok {
		issues = append(issues, SkillFWNewIssue(SkillFWClsValidation, SkillFWCodeMissingRow,
			SkillFWEffectKey{Skill: env.Skill}, "cast actor not present in battle state", true))
		plan.Issues = issues
		return plan, issues
	}
	for _, line := range econ.Cost {
		switch line.Kind {
		case SkillFWCommitCP:
			if line.Amount > view.CP {
				issues = append(issues, SkillFWNewIssue(SkillFWClsExecutionRefuse, SkillFWCodeUnknownDomain,
					SkillFWEffectKey{Skill: env.Skill}, "cast cost exceeds available CP", true))
			}
		case SkillFWCommitHP:
			if line.Amount >= view.HP {
				issues = append(issues, SkillFWNewIssue(SkillFWClsExecutionRefuse, SkillFWCodeUnknownDomain,
					SkillFWEffectKey{Skill: env.Skill}, "cast HP cost would zero the actor (self-kill rule unproven)", true))
			}
		case SkillFWCommitSupportEnergy:
			if line.Amount > o.deps.State.SkillFWSupportEnergy() {
				issues = append(issues, SkillFWNewIssue(SkillFWClsExecutionRefuse, SkillFWCodeUnknownDomain,
					SkillFWEffectKey{Skill: env.Skill}, "cast cost exceeds support energy pool", true))
			}
		}
	}
	if skillFWHasBlockingIssue(issues) {
		plan.Issues = issues
		return plan, issues
	}
	plan.GatePassed = true
	plan.Issues = issues
	return plan, issues
}

// skillFWPrepareCastConditions 在 Prepare 对全部 onCast 效果条件求值一次（拥有者
// 唯一求值点）：unconditional 直接成立；其余经注入求值器以提交前状态、按执行期
// 相同输入判定（目标取已解析池首，空池取零值）。求值器缺失、有任何求值 issue 即
// 不可判定（不记入，交执行期按原语义处理）。选择器阻塞同样不记入——执行期仍按
// 原语义拒绝，不在此追加 issue。
func (o *SkillFWCastOrchestrator) skillFWPrepareCastConditions(env SkillFWCastEnvelope, def SkillFWDefinition, plan SkillFWCastPlan) map[SkillFWEffectKey]SkillFWConditionOutcome {
	out := make(map[SkillFWEffectKey]SkillFWConditionOutcome, len(plan.Effects))
	for _, pe := range plan.Effects {
		spec, found := skillFWEffectSpecByKey(def, pe.Effect)
		if !found || spec.Timing != SkillFWTimingOnCast {
			continue
		}
		targets, selIssues := skillFWSelectTargets(spec, env.Actor, env.Actor, env.Targets.Candidates)
		if skillFWHasBlockingIssue(selIssues) {
			continue
		}
		if cond, decided := o.skillFWEvalCastCondition(spec, targets, env); decided {
			out[pe.Effect] = cond
		}
	}
	return out
}

// skillFWEvalCastCondition 按执行期相同的输入判定一次 onCast 条件，供 Prepare 唯一
// 求值点使用：unconditional 直接成立；其余须经注入求值器判定；求值器缺失或任何
// 求值 issue 即不可判定，交执行期处理。
func (o *SkillFWCastOrchestrator) skillFWEvalCastCondition(spec SkillFWEffectSpec, targets []SkillFWActorRef, env SkillFWCastEnvelope) (SkillFWConditionOutcome, bool) {
	if spec.Condition == SkillFWCondUnconditional {
		return SkillFWConditionOutcome{Passed: true, Reason: "unconditional"}, true
	}
	if o.deps.Executor == nil || o.deps.Executor.Conditions == nil {
		return SkillFWConditionOutcome{}, false
	}
	var primary SkillFWActorRef
	if len(targets) != 0 {
		primary = targets[0]
	}
	cond, condIssues := o.deps.Executor.Conditions(spec.Condition, SkillFWConditionInput{
		Actor:        env.Actor,
		TriggerOwner: env.Actor,
		Target:       primary,
		State:        o.deps.State,
	})
	if len(condIssues) != 0 {
		return SkillFWConditionOutcome{}, false
	}
	return cond, true
}

// skillFWOpKindForEffect 效果种类 → 操作种类。未登记映射的效果种类返回空串并记
// 非阻断 Issue（不伪造 Op 语义）。
func skillFWOpKindForEffect(kind SkillFWEffectKind) (SkillFWOpKind, bool) {
	switch kind {
	case SkillFWEffectDamage:
		return SkillFWOpDamage, true
	case SkillFWEffectHeal:
		return SkillFWOpHeal, true
	case SkillFWEffectShield:
		return SkillFWOpShield, true
	case SkillFWEffectGauge:
		return SkillFWOpGauge, true
	case SkillFWEffectStatus:
		return SkillFWOpApplyStatus, true
	case SkillFWEffectDispel:
		return SkillFWOpDispel, true
	}
	return "", false
}

// SkillFWNominalOps 生成有序操作序列（序号与目标池快照由编排独占；效果层不产序号）。
func (o *SkillFWCastOrchestrator) SkillFWNominalOps(def SkillFWDefinition, plan SkillFWCastPlan) (SkillFWOpSequence, []SkillFWIssue) {
	var issues []SkillFWIssue
	seq := make(SkillFWOpSequence, 0, len(plan.Effects))
	for i, pe := range plan.Effects {
		spec, ok := skillFWEffectSpecByKey(def, pe.Effect)
		if !ok {
			issues = append(issues, SkillFWNewIssue(SkillFWClsValidation, SkillFWCodeMissingRow,
				pe.Effect, "planned effect missing from definition", true))
			continue
		}
		opKind, mapped := skillFWOpKindForEffect(spec.Kind)
		if !mapped {
			issues = append(issues, SkillFWNewIssue(SkillFWClsUnknownDeferred, SkillFWCodeUnknownDomain,
				pe.Effect, "no registered op kind for effect kind "+string(spec.Kind), false))
		}
		seq = append(seq, SkillFWOp{
			Seq:     uint16(i + 1),
			Kind:    opKind,
			Effect:  pe.Effect,
			Targets: append([]SkillFWActorRef{}, plan.Envelope.Targets.Candidates...),
		})
	}
	return seq, issues
}

// nextInvocation 签发下一个 InvocationID（编排独占序号）。
func (o *SkillFWCastOrchestrator) nextInvocation() uint64 {
	o.invocationSeq++
	return o.invocationSeq
}

// skillFWSnapshotViews 取一组单位的只读视图（缺口即缺失，不补零值）。
func (o *SkillFWCastOrchestrator) skillFWSnapshotViews(refs []SkillFWActorRef) map[SkillFWActorRef]SkillFWUnitState {
	out := make(map[SkillFWActorRef]SkillFWUnitState, len(refs))
	for _, r := range refs {
		if v, ok := o.deps.State.SkillFWUnitView(r); ok {
			out[r] = v
		}
	}
	return out
}

func (o *SkillFWCastOrchestrator) skillFWLiveness(a SkillFWActorRef) bool {
	v, ok := o.deps.State.SkillFWUnitView(a)
	return ok && !v.IsDead
}

func (o *SkillFWCastOrchestrator) skillFWConsumeReaction(item *SkillFWReactionItem) (SkillFWReactionStatus, string, []SkillFWReactionRequest) {
	if o.deps.ReactionConsumer == nil {
		// 反应执行映射目前无证据：只记未消费，不由框架伪造反应效果。
		return SkillFWReactionSkipped, "consumer-not-registered", nil
	}
	return o.deps.ReactionConsumer(item)
}

// skillFWApplyGain 把规则性 CPGain 经唯一写门落到施法者 CP（调用方须保证该效果
// 已 applied；重放走 cast 整条已存结果，不重复调用）。非 CPGain 收益无状态映射，
// 只保留在 Costs 记账并附非阻断说明。
func (o *SkillFWCastOrchestrator) skillFWApplyGain(res *SkillFWCastResult, gainIdx int, gains []SkillFWCommitLine) {
	eff := &res.Effects[gainIdx]
	for _, g := range gains {
		if g.Kind != SkillFWCommitCPGain {
			res.Issues = append(res.Issues, SkillFWNewIssue(SkillFWClsUnknownDeferred, SkillFWCodeUnknownDomain,
				eff.Effect, "economy gain kind "+string(g.Kind)+" has no state mapping; recorded in costs only", false))
			continue
		}
		inv := o.nextInvocation()
		castID := res.Envelope.CastID
		key := SkillFWDeltaIdemKey{
			BattleID:           o.deps.BattleID,
			CastOrSettlementID: castID,
			Scope:              SkillFWIdemScopeCast,
			Effect:             eff.Effect,
			InvocationID:       inv,
			Target:             res.Envelope.Actor,
		}
		d := SkillFWStateDelta{IdemKey: key, Lines: []SkillFWDeltaLine{{
			Field: SkillFWFieldCP,
			Op:    SkillFWDeltaAdd,
			Value: int64(g.Amount),
			Provenance: SkillFWWriteProvenance{
				Ownership:    eff.Owner,
				Effect:       eff.Effect,
				InvocationID: inv,
				Origin:       SkillFWOriginRef{Kind: SkillFWOriginCast, CastID: &castID},
				Display:      "cast:" + skillFWUintString(castID),
			},
		}}}
		_, applyIssues := o.deps.State.ApplyDelta([]SkillFWStateDelta{d})
		res.Issues = append(res.Issues, applyIssues...)
		eff.Deltas = append(eff.Deltas, d)
	}
}

// SkillFWCast 执行完整 cast 生命周期（prepare → commit → effects → facts）。
func (o *SkillFWCastOrchestrator) SkillFWCast(env SkillFWCastEnvelope, loadout SkillFWResolvedLoadout) (SkillFWCastResult, []SkillFWIssue) {
	if rec, ok := o.casts[env.CastID]; ok {
		rec.Replayed = true
		return rec, nil
	}
	plan, issues := o.SkillFWPrepare(env, loadout)
	res := SkillFWCastResult{Envelope: env, Plan: plan}
	res.Issues = append(res.Issues, issues...)
	if skillFWHasBlockingIssue(issues) {
		// 提交前拒绝：无副作用，不落 cast 记录（允许重算）。BusinessRefused
		//（整 cast 业务拒绝）不交回旧路，由网关按 aborted 回错误 ACK；其余
		// B2 拒绝由调用方按 LegacyFallback 处理。
		return res, res.Issues
	}
	if !plan.GatePassed {
		res.LegacyFallback = true
		o.casts[env.CastID] = res
		return res, res.Issues
	}
	def, ok := o.deps.Defs.LookupSkill(env.Skill, loadout.Rules)
	if !ok {
		res.Issues = append(res.Issues, SkillFWNewIssue(SkillFWClsValidation, SkillFWCodeMissingRow,
			SkillFWEffectKey{Skill: env.Skill}, "skill definition disappeared between prepare and execute", true))
		return res, res.Issues
	}
	ops, opIssues := o.SkillFWNominalOps(def, plan)
	res.Issues = append(res.Issues, opIssues...)

	// 唯一提交点（R-01）：无论几个效果，只提交一次。
	commit := SkillFWCastCommit{CastID: env.CastID, Lines: append([]SkillFWCommitLine{}, plan.Cost.Lines...)}
	o.deps.State.SkillFWNoteCastActor(env.CastID, env.Actor)
	outcome, commitIssues := o.deps.State.CommitCast(commit)
	res.Commit, res.CommitOutcome = commit, outcome
	res.Issues = append(res.Issues, commitIssues...)
	if skillFWHasBlockingIssue(commitIssues) {
		return res, res.Issues
	}
	res.Committed = outcome.Applied

	queue := o.SkillFWReactionQueueFor(env.CastID)
	opIdx := 0
	abort := false
	for i := range plan.Effects {
		if abort {
			break
		}
		pe := plan.Effects[i]
		spec, found := skillFWEffectSpecByKey(def, pe.Effect)
		if !found {
			res.Issues = append(res.Issues, SkillFWNewIssue(SkillFWClsValidation, SkillFWCodeMissingRow,
				pe.Effect, "planned effect missing from definition", true))
			abort = true
			break
		}
		inv := o.nextInvocation()
		if opIdx < len(ops) && ops[opIdx].Effect == pe.Effect {
			ops[opIdx].InvocationID = inv
			opIdx++
		}
		var prepared *SkillFWConditionOutcome
		if cond, ok := res.Plan.PreparedConditions[pe.Effect]; ok {
			c := cond
			prepared = &c
		}
		eff := o.deps.Executor.SkillFWExecuteEffect(SkillFWEffectContext{
			BattleID:           o.deps.BattleID,
			CastOrSettlementID: env.CastID,
			Scope:              SkillFWIdemScopeCast,
			Origin:             SkillFWOriginRef{Kind: SkillFWOriginCast, CastID: &env.CastID},
			Owner:              pe.Owner,
			Effect:             spec,
			InvocationID:       inv,
			Actor:              env.Actor,
			TriggerOwner:       env.Actor,
			Pool:               env.Targets.Candidates,
			State:              o.deps.State,
			RNG:                o.deps.RNG,
			PreparedCondition:  prepared,
		})
		pre := o.skillFWSnapshotViews(eff.Targets)
		outs, applyIssues := o.deps.State.ApplyDelta(eff.Deltas)
		post := o.skillFWSnapshotViews(eff.Targets)
		skillFWCompleteAxisStages(&eff, pre, post)
		res.Issues = append(res.Issues, applyIssues...)
		res.Issues = append(res.Issues, eff.Issues...)
		var preRef, postRef SkillFWSnapshotRef
		if len(outs) != 0 {
			preRef = outs[0].PreRef
			postRef = outs[len(outs)-1].PostRef
		}
		var primary, current SkillFWActorRef
		if len(eff.Targets) != 0 {
			primary = eff.Targets[0]
			current = eff.Targets[len(eff.Targets)-1]
		}
		o.eventSeq++
		ev := SkillFWEventRecord{
			Seq:           o.eventSeq,
			CastID:        env.CastID,
			Actor:         env.Actor,
			TriggerOwner:  env.Actor,
			Source:        pe.Effect,
			PrimaryTarget: primary,
			CurrentTarget: current,
			PreRef:        preRef,
			PostRef:       postRef,
			CausalKey:     "cast:" + skillFWUintString(env.CastID) + ":effect:" + skillFWUintString(uint64(pe.Effect.Slot)),
			ExecutorID:    "orch",
		}
		o.events = append(o.events, ev)
		res.Events = append(res.Events, ev)
		if queue != nil {
			for _, req := range eff.Reactions {
				if _, enqIssues := queue.SkillFWEnqueue(req, 0); len(enqIssues) != 0 {
					res.Issues = append(res.Issues, enqIssues...)
				}
			}
		}
		res.Effects = append(res.Effects, eff)
		if skillFWHasBlockingIssue(applyIssues) || skillFWHasBlockingIssue(eff.Issues) {
			// CastAborting（R3，t8 审查证据）：效果执行或增量应用返回 blocking 时，
			// 停止后续效果与收益；已发生副作用保留，不回滚；禁止重放父 cast。
			abort = true
			res.Issues = append(res.Issues, SkillFWNewIssue(SkillFWClsExecutionRefuse, SkillFWCodeInvocationAborted,
				pe.Effect, "cast aborted after a blocked effect; applied effects are kept and not replayed", true))
		}
	}
	res.Ops = ops

	// 反应批次消费（copy-clear；消费中新入队项留待下一批，不递归）。
	if queue != nil {
		drain, drainIssues := queue.SkillFWDrain(o.skillFWLiveness, o.skillFWConsumeReaction)
		res.Reactions = drain.Consumed
		res.Issues = append(res.Issues, drainIssues...)
	}

	// 规则性回能属 effect 侧（不进 CastCommit）：记账到首个 applied 效果；
	// CPGain 行经 ApplyDelta 落到施法者 CP/资源值（R-05 唯一写门；cast 整条重放
	// 时走已存结果，不重复增益）。无 applied 效果或中途中止时只记账不落地。
	if !abort && o.deps.Economy != nil {
		if econ, econIssues := o.deps.Economy(env.Skill, env.Skill.Level); len(econ.Gain) != 0 {
			res.Issues = append(res.Issues, econIssues...)
			res.Gains = append([]SkillFWCommitLine{}, econ.Gain...)
			for i := range res.Effects {
				if res.Effects[i].Outcome == SkillFWOutcomeApplied {
					res.Effects[i].Costs = append(res.Effects[i].Costs, res.Gains...)
					o.skillFWApplyGain(&res, i, econ.Gain)
					break
				}
			}
		}
	}
	o.casts[env.CastID] = res
	return res, res.Issues
}

// SkillFWFallbackToLegacy 实现 B2/B3/B4 回退边界：仅当该 cast 尚无副作用时允许整
// cast 交 legacy；已提交后一律阻塞拒绝（legacy_entry_reentered，R-04）。
func (o *SkillFWCastOrchestrator) SkillFWFallbackToLegacy(castID uint64) []SkillFWIssue {
	rec, held := o.casts[castID]
	if !held {
		return nil
	}
	if rec.Committed {
		return []SkillFWIssue{SkillFWNewIssue(SkillFWClsExecutionRefuse, SkillFWCodeLegacyReentered,
			SkillFWEffectKey{Skill: rec.Envelope.Skill}, "cast already committed; whole-cast legacy replay is forbidden", true)}
	}
	return nil
}

// 编译期断言：cast 准备入口满足组合根的 SkillFWCastPrepareFunc 形态（注册由 main/组合根完成，
// 本文件组不注册全局槽位；未注册即 legacy）。
var _ SkillFWCastPrepareFunc = (*SkillFWCastOrchestrator)(nil).SkillFWPrepare
