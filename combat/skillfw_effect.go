package combat

// SkillFW effect execution — EXECUTION_CONTRACT §§2–3 / SHARED_CONTRACTS §5.3（L3 eff）。
//
// 效果层只做“算与产数据”：读当前状态（只读视图）、判定条件、按声明时点选择目标、
// 按用途轴抽样、用注入公式算四数值轴、产出 StateDelta / EffectResult / 反应请求
// 数据。它不写状态（R-05）、不接触队列（BR-01）、不分配序号（InvocationID/OpSeq/
// 事件 Seq 全由编排侧给与）。
//
// 四条数值轴（damage/gauge/heal/shield）各自独立：逐轴 payload、逐轴来源标签、
// 逐轴注入公式；缺公式即拒绝该轴（无 current_impl 证据不补倍率/基座）。
// 条件、目标、概率三者来源互不替代：条件由注入判定器给出、目标由声明选择器在
// 给定池上筛出、概率由定义 permille 走 BattleRNG 的 trigger 轴。
// 反应只以 SkillFWReactionRequest 数据形式返回，入队/去重/批次由编排侧独占。

// 已登记的结构性目标选择器（池由请求方给出；本层只做方向/数量/去重筛选，
// 不改选主目标、不扩成全体；未知选择器一律拒绝，不猜原版语义）。
const (
	SkillFWSelectorSingleEnemy = "single_enemy"
	SkillFWSelectorAllEnemy    = "all_enemy"
	SkillFWSelectorSingleAlly  = "single_ally"
	SkillFWSelectorAllAlly     = "all_ally"
	SkillFWSelectorSelf        = "self"
)

func skillFWSelectorKnown(kind string) bool {
	switch kind {
	case SkillFWSelectorSingleEnemy, SkillFWSelectorAllEnemy, SkillFWSelectorSingleAlly,
		SkillFWSelectorAllAlly, SkillFWSelectorSelf:
		return true
	}
	return false
}

// SkillFWAxisCalcInput 单目标单轴公式输入（只读）。
type SkillFWAxisCalcInput struct {
	Axis         SkillFWDeltaField
	Requested    int64
	Mods         []SkillFWModRef
	Tag          SkillFWTextTag
	Actor        SkillFWActorRef
	TriggerOwner SkillFWActorRef
	Target       SkillFWActorRef
	TargetView   SkillFWUnitState
}

// SkillFWAxisComputation 公式输出（computed 阶段值与其来源标签）。
type SkillFWAxisComputation struct {
	Computed int64
	Tag      SkillFWTextTag
}

// SkillFWAxisFormula 单轴公式端口。实现归 definition/integration（含 current_impl
// 证据的基座口径）；未注入即拒绝该轴。
type SkillFWAxisFormula func(in SkillFWAxisCalcInput) (SkillFWAxisComputation, []SkillFWIssue)

// SkillFWEffectFormulas 五数值轴公式集合；逐轴独立注入。
type SkillFWEffectFormulas struct {
	Damage SkillFWAxisFormula
	Heal   SkillFWAxisFormula
	Shield SkillFWAxisFormula
	Gauge  SkillFWAxisFormula
	CP     SkillFWAxisFormula
}

func (f SkillFWEffectFormulas) skillFWFor(axis SkillFWDeltaField) SkillFWAxisFormula {
	switch axis {
	case SkillFWFieldDamage:
		return f.Damage
	case SkillFWFieldHeal:
		return f.Heal
	case SkillFWFieldShield:
		return f.Shield
	case SkillFWFieldGauge:
		return f.Gauge
	case SkillFWFieldCP:
		return f.CP
	}
	return nil
}

// SkillFWConditionInput 条件判定输入。State 为只读视图读取器（条件读当前 L4 状态）。
type SkillFWConditionInput struct {
	Actor        SkillFWActorRef
	TriggerOwner SkillFWActorRef
	Target       SkillFWActorRef
	State        SkillFWUnitReader
}

// SkillFWConditionEvaluator 条件判定端口；未登记条件不得当作恒真（R-14）。
type SkillFWConditionEvaluator func(ref SkillFWConditionRef, in SkillFWConditionInput) (SkillFWConditionOutcome, []SkillFWIssue)

// SkillFWReactionProducerFunc 反应请求生产端口（归 definition/integration：具体
// 技能→t35/t60 等 producer 映射目前无证据，未登记即不产反应数据）。
type SkillFWReactionProducerFunc func(eff SkillFWEffectSpec, res SkillFWEffectResult) []SkillFWReactionRequest

// SkillFWUnitReader 状态只读能力（由 state 文件组实现；本层只读）。
type SkillFWUnitReader interface {
	SkillFWUnitView(ref SkillFWActorRef) (SkillFWUnitState, bool)
	SkillFWKillCounts() (enemy, boss int32)
	SkillFWEventCount() int
}

// SkillFWEffectContext 单次效果调用输入；序号与身份均由编排侧给出。
type SkillFWEffectContext struct {
	BattleID           int64
	CastOrSettlementID uint64
	Scope              string
	Origin             SkillFWOriginRef
	Owner              SkillFWOwnership
	Effect             SkillFWEffectSpec
	InvocationID       uint64
	Actor              SkillFWActorRef
	TriggerOwner       SkillFWActorRef
	Pool               []SkillFWActorRef
	State              SkillFWUnitReader
	RNG                *SkillFWBattleRNG
	// PreparedCondition Prepare 对 onCast 条件的单次求值结果（非 nil 即已求值）：
	// 执行期消费同一结果，不二次求值；其他时点保持实时求值。
	PreparedCondition *SkillFWConditionOutcome
}

// SkillFWEffectExecutor 效果执行器（无状态；并发安全由调用方保证单场串行）。
type SkillFWEffectExecutor struct {
	Formulas   SkillFWEffectFormulas
	Conditions SkillFWConditionEvaluator
	Reactions  SkillFWReactionProducerFunc
}

// SkillFWNewEffectExecutor 构造效果执行器。
func SkillFWNewEffectExecutor(formulas SkillFWEffectFormulas, cond SkillFWConditionEvaluator, reactions SkillFWReactionProducerFunc) *SkillFWEffectExecutor {
	return &SkillFWEffectExecutor{Formulas: formulas, Conditions: cond, Reactions: reactions}
}

// skillFWSelectTargets 在给定池上按声明选择器筛出有序目标快照（去重、不扩充）。
func skillFWSelectTargets(spec SkillFWEffectSpec, actor, triggerOwner SkillFWActorRef, pool []SkillFWActorRef) ([]SkillFWActorRef, []SkillFWIssue) {
	if !skillFWSelectorKnown(spec.Targets.Kind) {
		return nil, []SkillFWIssue{SkillFWNewIssue(SkillFWClsValidation, SkillFWCodeUnknownDomain,
			spec.Key, "unregistered target selector "+spec.Targets.Kind, true)}
	}
	if spec.Targets.Kind == SkillFWSelectorSelf {
		self := triggerOwner
		if self == (SkillFWActorRef{}) {
			self = actor
		}
		return []SkillFWActorRef{self}, nil
	}
	if spec.Targets.Kind == SkillFWSelectorSingleEnemy || spec.Targets.Kind == SkillFWSelectorSingleAlly {
		if spec.Targets.Count <= 0 {
			return nil, []SkillFWIssue{SkillFWNewIssue(SkillFWClsValidation, SkillFWCodeUnknownDomain,
				spec.Key, "single-target selector without explicit positive count", true)}
		}
	}
	enemy := spec.Targets.Kind == SkillFWSelectorSingleEnemy || spec.Targets.Kind == SkillFWSelectorAllEnemy
	all := spec.Targets.Kind == SkillFWSelectorAllEnemy || spec.Targets.Kind == SkillFWSelectorAllAlly
	seen := make(map[SkillFWActorRef]bool, len(pool))
	out := make([]SkillFWActorRef, 0, len(pool))
	for _, cand := range pool {
		if SkillFWActorEqual(cand, actor) {
			// 池内自身只在友方选择器下有效；不因方向不符而扩充或改选。
			if enemy {
				continue
			}
		}
		if enemy && cand.Side == actor.Side {
			continue
		}
		if !enemy && cand.Side != actor.Side {
			continue
		}
		if seen[cand] {
			continue
		}
		seen[cand] = true
		out = append(out, cand)
		if !all && int32(len(out)) >= spec.Targets.Count {
			break
		}
	}
	return out, nil
}

// skillFWPayloadAxis 取某轴的声明请求值（逐轴独立，互不替代）。
func skillFWPayloadAxis(p SkillFWPayload, axis SkillFWDeltaField) (int64, bool) {
	switch axis {
	case SkillFWFieldDamage:
		if p.Damage != nil {
			return p.Damage.Value, true
		}
	case SkillFWFieldHeal:
		if p.Heal != nil {
			return p.Heal.Value, true
		}
	case SkillFWFieldShield:
		if p.Shield != nil {
			return p.Shield.Value, true
		}
	case SkillFWFieldGauge:
		if p.Gauge != nil {
			return p.Gauge.Value, true
		}
	case SkillFWFieldCP:
		if p.CP != nil {
			return p.CP.Value, true
		}
	}
	return 0, false
}

// skillFWPayloadAxisTag 逐轴来源标签（D-T6-01：不用技能级派生标签替代逐轴标签）。
func skillFWPayloadAxisTag(e SkillFWEffectSpec, axis SkillFWDeltaField) SkillFWTextTag {
	switch axis {
	case SkillFWFieldDamage:
		return e.Tags.Damage
	case SkillFWFieldHeal:
		return e.Tags.Heal
	case SkillFWFieldShield:
		return e.Tags.Shield
	case SkillFWFieldGauge:
		return e.Tags.Gauge
	case SkillFWFieldCP:
		return e.Tags.CP
	}
	return SkillFWTxtUnknown
}

// skillFWEffectAxisOrder 单效果内多轴的框架顺序（不宣称原版业务顺序；跨效果序由
// 编排侧的 OpSequence 决定，L4 不按类型重排）。
var skillFWEffectAxisOrder = []SkillFWDeltaField{
	SkillFWFieldDamage, SkillFWFieldHeal, SkillFWFieldShield, SkillFWFieldGauge, SkillFWFieldCP,
}

// SkillFWExecuteEffect 执行一次效果调用并返回不可变事实结果。
func (x *SkillFWEffectExecutor) SkillFWExecuteEffect(ctx SkillFWEffectContext) SkillFWEffectResult {
	res := SkillFWEffectResult{
		Effect:       ctx.Effect.Key,
		Owner:        ctx.Owner,
		InvocationID: ctx.InvocationID,
		Actor:        ctx.Actor,
		TriggerOwner: ctx.TriggerOwner,
	}
	if x == nil {
		res.Outcome = SkillFWOutcomeRefused
		res.Issues = append(res.Issues, SkillFWNewIssue(SkillFWClsExecutionRefuse, SkillFWCodeUnknownDomain,
			ctx.Effect.Key, "effect executed without executor/formulas", true))
		return res
	}

	// 1. 目标快照（声明选择器在给定池上筛选；空池记 NoTargets，零目标零 delta）。
	targets, targetIssues := skillFWSelectTargets(ctx.Effect, ctx.Actor, ctx.TriggerOwner, ctx.Pool)
	res.Targets = targets
	res.Issues = append(res.Issues, targetIssues...)
	if skillFWHasBlockingIssue(targetIssues) {
		res.Outcome = SkillFWOutcomeRefused
		return res
	}

	// 2. 条件判定：onCast 时点条件消费 Prepare 的同一次求值结果，不二次求值；
	// 其他时点（default effect_execute）在执行期实时求值。false 不抽概率、无 delta。
	condRef := ctx.Effect.Condition
	if condRef == "" || condRef == SkillFWUnknownDeferred {
		res.Outcome = SkillFWOutcomeRefused
		res.Issues = append(res.Issues, SkillFWNewIssue(SkillFWClsValidation, SkillFWCodeConditionUnreg,
			ctx.Effect.Key, "effect has no registered condition reference (empty is not unconditional)", true))
		return res
	}
	if ctx.Effect.Timing == SkillFWTimingOnCast && ctx.PreparedCondition != nil {
		res.Condition = *ctx.PreparedCondition
		if !res.Condition.Passed {
			res.Outcome = SkillFWOutcomeSkipped
			if res.Condition.Reason == "" {
				res.Condition.Reason = "condition-false"
			}
			return res
		}
	} else {
		if x.Conditions == nil {
			res.Outcome = SkillFWOutcomeRefused
			res.Issues = append(res.Issues, SkillFWNewIssue(SkillFWClsValidation, SkillFWCodeConditionUnreg,
				ctx.Effect.Key, "condition evaluator not injected; condition "+string(condRef)+" cannot be decided", true))
			return res
		}
		var primaryTarget SkillFWActorRef
		if len(targets) != 0 {
			primaryTarget = targets[0]
		}
		condOut, condIssues := x.Conditions(condRef, SkillFWConditionInput{
			Actor:        ctx.Actor,
			TriggerOwner: ctx.TriggerOwner,
			Target:       primaryTarget,
			State:        ctx.State,
		})
		res.Condition = condOut
		res.Issues = append(res.Issues, condIssues...)
		if !condOut.Passed {
			res.Outcome = SkillFWOutcomeSkipped
			if condOut.Reason == "" {
				res.Condition.Reason = "condition-false"
			}
			return res
		}
	}

	// 3. 概率轴（trigger）；false 不产 delta。
	permille := ctx.Effect.Chance.Permille
	if permille != 1000 {
		if permille == 0 {
			res.Outcome = SkillFWOutcomeSkipped
			res.Condition.Reason = "chance-zero"
			return res
		}
		if ctx.RNG == nil {
			res.Outcome = SkillFWOutcomeRefused
			res.Issues = append(res.Issues, SkillFWNewIssue(SkillFWClsExecutionRefuse, SkillFWCodeUnknownDomain,
				ctx.Effect.Key, "chance roll requires the battle RNG; no implicit random source", true))
			return res
		}
		rec, rollIssues := ctx.RNG.SkillFWDraw(SkillFWRollKey{
			BattleID:           ctx.BattleID,
			CastOrSettlementID: ctx.CastOrSettlementID,
			Scope:              ctx.Scope,
			Effect:             ctx.Effect.Key,
			InvocationID:       ctx.InvocationID,
			Axis:               SkillFWRollAxisTrigger,
			Ordinal:            0,
		}, permille, "definition:"+string(ctx.Effect.Tags.Chance))
		res.Issues = append(res.Issues, rollIssues...)
		if skillFWHasBlockingIssue(rollIssues) {
			res.Outcome = SkillFWOutcomeRefused
			return res
		}
		res.RollRefs = append(res.RollRefs, SkillFWRollRef{Key: skillFWRollKeyString(rec.Key), Value: int64(rec.Permille)})
		if !rec.Outcome {
			res.Outcome = SkillFWOutcomeSkipped
			res.Condition.Reason = "chance-missed"
			return res
		}
	}

	// 4. 空目标池：策略由定义传递。abort/fail 明示拒绝 Cast（blocking，不补选目标、
	// 不静默成功）；skip（或未声明，沿用历史默认）记 NoTargets，零目标零 delta。
	if len(targets) == 0 {
		switch ctx.Effect.EmptyPool {
		case SkillFWEmptyPoolAbort, SkillFWEmptyPoolFail:
			res.Outcome = SkillFWOutcomeRefused
			res.Issues = append(res.Issues, SkillFWNewIssue(SkillFWClsExecutionRefuse, SkillFWCodeUnknownDomain,
				ctx.Effect.Key, "empty target pool with "+string(ctx.Effect.EmptyPool)+" policy: cast refused", true))
			return res
		}
		res.Outcome = SkillFWOutcomeSkipped
		res.Issues = append(res.Issues, SkillFWNewIssue(SkillFWClsExecutionRefuse, SkillFWCodeMissingRow,
			ctx.Effect.Key, "empty target pool: no targets, zero delta", false))
		return res
	}

	// 5. 四数值轴逐轴计算（逐轴公式注入；缺公式即拒绝该轴，不补默认倍率）。
	axisRequested := make(map[SkillFWDeltaField]int64, len(skillFWEffectAxisOrder))
	axisComputed := make(map[SkillFWDeltaField]int64, len(skillFWEffectAxisOrder))
	axisTag := make(map[SkillFWDeltaField]SkillFWTextTag, len(skillFWEffectAxisOrder))
	axisRefused := make(map[SkillFWDeltaField]bool, len(skillFWEffectAxisOrder))
	refusedAxisCount := 0
	producedAxisCount := 0
	batchSeq := uint16(0)
	display := "cast:" + skillFWUintString(ctx.CastOrSettlementID)
	if ctx.Scope == SkillFWIdemScopeSettlement {
		display = "settle:" + skillFWUintString(ctx.CastOrSettlementID)
	}
	for _, target := range targets {
		view, _ := ctx.State.SkillFWUnitView(target)
		var lines []SkillFWDeltaLine
		for _, axis := range skillFWEffectAxisOrder {
			requested, has := skillFWPayloadAxis(ctx.Effect.Payload, axis)
			if !has {
				continue
			}
			tag := skillFWPayloadAxisTag(ctx.Effect, axis)
			if _, done := axisRequested[axis]; !done {
				axisRequested[axis] = requested
			}
			formula := x.Formulas.skillFWFor(axis)
			if formula == nil {
				if !axisRefused[axis] {
					axisRefused[axis] = true
					refusedAxisCount++
					res.Issues = append(res.Issues, SkillFWNewIssue(SkillFWClsExecutionRefuse, SkillFWCodeUnknownDomain,
						ctx.Effect.Key, "axis "+string(axis)+" formula requires injection (no current_impl evidence)", true))
				}
				continue
			}
			comp, calcIssues := formula(SkillFWAxisCalcInput{
				Axis:         axis,
				Requested:    requested,
				Mods:         ctx.Effect.Payload.Mods,
				Tag:          tag,
				Actor:        ctx.Actor,
				TriggerOwner: ctx.TriggerOwner,
				Target:       target,
				TargetView:   view,
			})
			res.Issues = append(res.Issues, calcIssues...)
			if skillFWHasBlockingIssue(calcIssues) || comp.Computed < 0 {
				if !axisRefused[axis] {
					axisRefused[axis] = true
					refusedAxisCount++
				}
				continue
			}
			if _, done := axisComputed[axis]; !done {
				axisComputed[axis] = 0
			}
			axisComputed[axis] += comp.Computed
			axisTag[axis] = comp.Tag
			producedAxisCount++
			lines = append(lines, SkillFWDeltaLine{
				Field: axis,
				Op:    SkillFWDeltaAdd,
				Value: comp.Computed,
				Provenance: SkillFWWriteProvenance{
					Ownership:    ctx.Owner,
					Effect:       ctx.Effect.Key,
					InvocationID: ctx.InvocationID,
					Origin:       ctx.Origin,
					Display:      display,
				},
			})
			if axis == SkillFWFieldDamage {
				res.Hits = append(res.Hits, SkillFWHitFact{Target: target, Damage: comp.Computed})
			}
		}
		if len(lines) != 0 {
			res.Deltas = append(res.Deltas, SkillFWStateDelta{
				IdemKey: SkillFWDeltaIdemKey{
					BattleID:           ctx.BattleID,
					CastOrSettlementID: ctx.CastOrSettlementID,
					Scope:              ctx.Scope,
					Effect:             ctx.Effect.Key,
					InvocationID:       ctx.InvocationID,
					Target:             target,
					BatchSeq:           batchSeq,
				},
				Lines: lines,
			})
			batchSeq++
		}
	}
	for _, axis := range skillFWEffectAxisOrder {
		requested, has := axisRequested[axis]
		if !has {
			continue
		}
		tag := axisTag[axis]
		if tag == "" {
			tag = skillFWPayloadAxisTag(ctx.Effect, axis)
		}
		res.Axes = append(res.Axes, SkillFWAxisResult{
			Axis:      axis,
			Requested: requested,
			Computed:  axisComputed[axis],
			Tag:       tag,
		})
	}

	// 6. 反应请求数据（不接触队列；入队/去重/批次归编排）。
	if x.Reactions != nil {
		res.Reactions = append(res.Reactions, x.Reactions(ctx.Effect, res)...)
	}

	switch {
	case producedAxisCount == 0 && refusedAxisCount > 0:
		res.Outcome = SkillFWOutcomeRefused
	case refusedAxisCount > 0:
		res.Outcome = SkillFWOutcomeApplied
		res.Issues = append(res.Issues, SkillFWNewIssue(SkillFWClsExecutionRefuse, SkillFWCodeUnknownDomain,
			ctx.Effect.Key, "one or more axes refused; applied axes kept (recoverable)", false))
	default:
		res.Outcome = SkillFWOutcomeApplied
	}
	return res
}

// ---- 轴阶段补齐（编排在 ApplyDelta 之后调用；纯度量，不写状态） ----

// skillFWCompleteAxisStages 用 ApplyDelta 前后的只读视图补齐 AxisResult 的 applied /
// final 两阶段（requested/computed 由效果层给出）。这是度量而非预填：
//   - Damage：applied = (HP+Shield) 减少量（含护盾吸收），final = 事后 HP；
//   - Heal  ：applied = HP 增加量，final = 事后 HP；
//   - Shield：applied = Shield 增加量，final = 事后 Shield；
//   - Gauge ：applied = computed（行动条千分推进量），final = 事后 Proceeding×1000。
//
// 多目标时按目标求和（AxisResult 无目标字段，逐目标明细见 Hits 与 Deltas）。
func skillFWCompleteAxisStages(res *SkillFWEffectResult, before, after map[SkillFWActorRef]SkillFWUnitState) {
	for i := range res.Axes {
		axis := res.Axes[i]
		var applied, final int64
		for _, t := range res.Targets {
			b, okB := before[t]
			a, okA := after[t]
			if !okB || !okA {
				continue
			}
			switch axis.Axis {
			case SkillFWFieldDamage:
				applied += int64(b.HP+b.Shield) - int64(a.HP+a.Shield)
				final += int64(a.HP)
			case SkillFWFieldHeal:
				applied += int64(a.HP) - int64(b.HP)
				final += int64(a.HP)
			case SkillFWFieldShield:
				applied += int64(a.Shield) - int64(b.Shield)
				final += int64(a.Shield)
			case SkillFWFieldGauge:
				applied += axis.Computed
				final += int64(a.Proceeding * 1000)
			case SkillFWFieldCP:
				applied += axis.Computed
				final += int64(a.CP)
			}
		}
		res.Axes[i].Applied = applied
		res.Axes[i].Final = final
	}
}
