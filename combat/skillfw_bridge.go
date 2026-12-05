package combat

// SkillFW bridge — 唯一适配层（DETAILED_DESIGN §1 bridge 行、§2 入口适配图、D-T6-21 组合根）。
//
// 文件组归属：本文件是适配层的唯一实现位置。职责与边界：
//  1. 把旧请求的原始事实（6017 四字段）经注入的翻译器变成新引擎请求，串起
//     定义查询 → 冻结装配载荷 → 编排（Prepare/Commit/Execute）→ 状态写门 → 投影；
//  2. 四个端口形态（prepare/settlement/投影/归属查询）由本文件组装，交由组合根注册；
//     未注册即旧路，本文件不自行注册任何全局槽；
//  3. 回退边界只有 B2：prepare 之前/未提交时整 cast 交回旧路（旧路自付其费）；已提交后
//     一律不回退、不重放（R-04），由 LegacyFallback=false 与 blocking issue 表达；
//  4. 不新建第二套模型：编排/状态/投影全部来自已完成文件组，本文件只做依赖组装与
//     结果归一；不读配表、不 import network、不 import pb。
//
// 未证缺口（如实上报，不补值）：
//  - 一次性投影字段：TargetHits/DeadUnits/Snapshot 取本链路真实来源（效果事实合计、
//    战后死亡视图、状态头最新已签发引用）；Cooldowns/SpawnReg/Stage* 在新链路无可映射
//    来源（槽位→技能键映射未证、无召唤源），如实留空；
//  - 6019 结算不在此服务（6019 仍走旧路），结算投影缺结算单元命中事实；
//  - 6018 协议字节由注入的 Push 构造器给出，未实现前生产不可启用（见 main 侧 bootstrap）。

// SkillFWBridgeCastRequest 旧 6017 请求的原始事实（不解释业务含义）。
type SkillFWBridgeCastRequest struct {
	BattleID    int64
	CastID      uint64
	AgID        int32
	UseIndex    int32
	SelectIndex int32
	Round       int32
	Delegated   bool
}

// SkillFWRequestTranslator 原始请求事实 → 新引擎请求（离线夹具/后续任务注入；
// 未注入即拒绝接管，不造默认映射）。
type SkillFWRequestTranslator func(req SkillFWBridgeCastRequest) (SkillFWCastEnvelope, []SkillFWIssue)

// SkillFWPushBuilderFunc 投影 → 下行推送字节（6018 形状映射归协议侧；未注入即不能接管 6017）。
type SkillFWPushBuilderFunc func(proj SkillFWWireProjection) ([]byte, []SkillFWIssue)

// SkillFWBridgeCastOutcome 一次 6017 接管的事实结果。
type SkillFWBridgeCastOutcome struct {
	Executed       bool
	Replayed       bool
	Aborted        bool
	LegacyFallback bool
	Push           []byte
	Result         SkillFWCastResult
	Projection     SkillFWWireProjection
	Issues         []SkillFWIssue
}

// SkillFWBridgeRunner 旧包可见的执行槽形态；未注册即旧路。
type SkillFWBridgeRunner interface {
	SkillFWServeCast(req SkillFWBridgeCastRequest) SkillFWBridgeCastOutcome
	SkillFWCastReady() bool
}

// SkillFWBridgeDeps 适配层依赖（全部显式注入；构造期只校验实现链路必需的项）。
type SkillFWBridgeDeps struct {
	BattleID         int64
	Defs             SkillFWDefinitionSource
	State            *SkillFWBattleState
	RNG              *SkillFWBattleRNG
	Formulas         SkillFWEffectFormulas
	Conditions       SkillFWConditionEvaluator
	Reactions        SkillFWReactionProducerFunc
	Economy          SkillFWEconomySource
	ReactionQueues   SkillFWReactionQueueFactory
	ReactionConsumer SkillFWReactionConsumer
	Loadout          SkillFWResolvedLoadout

	// Translate 与 Push 缺失不阻止构造（可只用于结算/装配），但 SkillFWCastReady 为 false，
	// 旧入口不会把 6017 交给本适配层。
	Translate   SkillFWRequestTranslator
	Push        SkillFWPushBuilderFunc
	LegacyOwner SkillFWLegacyOwnerFunc
}

// SkillFWValidateBridgeDeps 构造期前置：编排链路的必需实现缺失即拒绝，不造默认值。
func SkillFWValidateBridgeDeps(d SkillFWBridgeDeps) []SkillFWIssue {
	key := SkillFWEffectKey{}
	var out []SkillFWIssue
	if d.Defs == nil {
		out = append(out, SkillFWNewIssue(SkillFWClsValidation, SkillFWCodeMissingRow, key, "bridge requires a definition source", true))
	}
	if d.State == nil {
		out = append(out, SkillFWNewIssue(SkillFWClsValidation, SkillFWCodeMissingRow, key, "bridge requires a battle state (unique write gate)", true))
	}
	if d.RNG == nil {
		out = append(out, SkillFWNewIssue(SkillFWClsValidation, SkillFWCodeMissingRow, key, "bridge requires a battle RNG", true))
	}
	if d.Economy == nil {
		out = append(out, SkillFWNewIssue(SkillFWClsValidation, SkillFWCodeMissingRow, key, "bridge requires a cast economy source", true))
	}
	return out
}

// SkillFWBridge 单场单实例适配器（串行使用）。
type SkillFWBridge struct {
	deps           SkillFWBridgeDeps
	cast           *SkillFWCastOrchestrator
	settle         *SkillFWSettlementOrchestrator
	lastProjection SkillFWWireProjection
	hasProjection  bool
}

// SkillFWNewBridge 构造适配层：依赖缺失即拒绝（返回 nil bridge）。
func SkillFWNewBridge(d SkillFWBridgeDeps) (*SkillFWBridge, []SkillFWIssue) {
	if issues := SkillFWValidateBridgeDeps(d); len(issues) != 0 {
		return nil, issues
	}
	executor := SkillFWNewEffectExecutor(d.Formulas, d.Conditions, d.Reactions)
	b := &SkillFWBridge{deps: d}
	b.cast = SkillFWNewCastOrchestrator(SkillFWCastDeps{
		BattleID:         d.BattleID,
		Defs:             d.Defs,
		State:            d.State,
		Economy:          d.Economy,
		Executor:         executor,
		RNG:              d.RNG,
		ReactionQueues:   d.ReactionQueues,
		ReactionConsumer: d.ReactionConsumer,
	})
	b.settle = SkillFWNewSettlementOrchestrator(SkillFWSettlementDeps{
		BattleID:         d.BattleID,
		Defs:             d.Defs,
		State:            d.State,
		ReactionQueues:   d.ReactionQueues,
		ReactionConsumer: d.ReactionConsumer,
	})
	return b, nil
}

// SkillFWCastReady 6017 可否交给本适配层：需要原始请求翻译器与推送构造器；
// 缺失即旧路（生产默认路径），不构造任何新对象。
func (b *SkillFWBridge) SkillFWCastReady() bool {
	return b != nil && b.deps.Translate != nil && b.deps.Push != nil
}

// SkillFWPortBindings 供组合根注册的四个端口形态；未注册即 legacy（D-T6-21）。
func (b *SkillFWBridge) SkillFWPortBindings() SkillFWPortBindings {
	return SkillFWPortBindings{
		CastEntry:       b.cast.SkillFWPrepare,
		SettlementEntry: b.settle.SkillFWPrepareSettlement,
		ProjectionSink:  b.skillFWProjectionSink,
		LegacyOwner:     b.deps.LegacyOwner,
	}
}

// skillFWProjectionSink 端口投影形态（无返回值）：执行投影并保留最后一份供审计/发包。
func (b *SkillFWBridge) skillFWProjectionSink(ctx SkillFWProjectionContext) []SkillFWIssue {
	proj := SkillFWWireProject(ctx)
	b.lastProjection = proj
	b.hasProjection = true
	return proj.Issues
}

// SkillFWLastProjection 返回最近一次投影（只读拷贝意图由调用方保证单场串行）。
func (b *SkillFWBridge) SkillFWLastProjection() (SkillFWWireProjection, bool) {
	return b.lastProjection, b.hasProjection
}

// SkillFWServeCast 6017 接管：prepare（无副作用）→ 唯一提交 → 逐效果执行 → 投影 → 推送字节。
func (b *SkillFWBridge) SkillFWServeCast(req SkillFWBridgeCastRequest) SkillFWBridgeCastOutcome {
	out := SkillFWBridgeCastOutcome{}
	if b.deps.Translate == nil {
		out.LegacyFallback = true
		out.Issues = []SkillFWIssue{SkillFWNewIssue(SkillFWClsLegacyFallback, SkillFWCodeUnknownDomain,
			SkillFWEffectKey{}, "6017 request translator not injected; whole cast stays legacy", false)}
		return out
	}
	env, trIssues := b.deps.Translate(req)
	out.Issues = append(out.Issues, trIssues...)
	if skillFWHasBlockingIssue(trIssues) {
		out.LegacyFallback = true
		return out
	}

	// 单次调用编排器（R3-condition-snapshot，t15/t17）：重放查询与 Prepare→Commit→
	// Execute 唯一归编排器；独立预 Prepare 会使同一 onCast 条件被求值两次（翻转条件
	// 在同 CastID 重放时被再次拒绝），此处不再单独 Prepare。
	res, resIssues := b.cast.SkillFWCast(env, b.deps.Loadout)
	out.Result = res
	out.Issues = append(out.Issues, resIssues...)
	if res.Replayed {
		// 请求层幂等命中：不产新投影，由调用方重发缓存回包（R-19）。
		out.Replayed = true
		return out
	}
	if res.Plan.BusinessRefused {
		// 整 cast 业务拒绝（R3）：提交前、无副作用；不交回旧路，
		// 由调用方按 aborted 回错误 ACK（拒绝不可绕过）。
		out.Aborted = true
		return out
	}
	if !res.Committed {
		// B2：仅未提交（提交前、无副作用）才交回旧路（旧路自带门控与付费）。
		// 已提交的执行中止（blocking 终态）不得回旧路重放，由后续 skillFWBridgeAborted
		// 归一为 Aborted（t18 F2）。
		out.LegacyFallback = true
		return out
	}
	out.Executed = true
	castID := env.CastID
	out.Projection = SkillFWWireProject(b.skillFWPortContext(SkillFWBoundaryKindCast,
		SkillFWOriginRef{Kind: SkillFWOriginCast, CastID: &castID}, res))
	out.Issues = append(out.Issues, out.Projection.Issues...)
	out.Aborted = skillFWBridgeAborted(res)
	if out.Aborted {
		return out
	}
	if skillFWHasBlockingIssue(out.Projection.Issues) {
		// 提交后投影阻塞：归一为 aborted，不回旧路、不伪成功。
		out.Aborted = true
		return out
	}
	if b.deps.Push != nil {
		push, pushIssues := b.deps.Push(out.Projection)
		out.Issues = append(out.Issues, pushIssues...)
		if skillFWHasBlockingIssue(pushIssues) {
			// Push 构造器阻塞：归一为 aborted，丢弃推送字节。
			out.Aborted = true
			return out
		}
		if len(push) == 0 {
			// 已提交却无推送字节：归一为 aborted，不伪成功。
			out.Aborted = true
			out.Issues = append(out.Issues, SkillFWNewIssue(SkillFWClsExecutionRefuse,
				SkillFWCodeUnknownDomain, SkillFWEffectKey{},
				"push builder returned no bytes for a committed cast", true))
			return out
		}
		out.Push = push
	}
	return out
}

// SkillFWServeSettlement 结算路径直通（6019 目前仍走旧路；离线夹具验证编排可用）。
func (b *SkillFWBridge) SkillFWServeSettlement(env SkillFWSettlementEnvelope, in SkillFWSettlementInput) (SkillFWSettlementResult, []SkillFWIssue) {
	return b.settle.SkillFWSettle(env, b.deps.Loadout, in)
}

// skillFWPortContext 组装投影上下文：逻辑命中来自效果事实；一次性表现字段在旧链路，
// 本适配层不伪造（表现段按真实来源填充，见下）。
func (b *SkillFWBridge) skillFWPortContext(boundary SkillFWBoundaryKind, origin SkillFWOriginRef, res SkillFWCastResult) SkillFWProjectionContext {
	ctx := SkillFWProjectionContext{
		Boundary: boundary,
		Origin:   origin,
		Batch:    res.Effects,
		Events:   res.Events,
	}
	seen := make(map[SkillFWActorRef]bool)
	for _, eff := range res.Effects {
		ctx.OneShot.TargetHits = append(ctx.OneShot.TargetHits, eff.Hits...)
		for _, t := range eff.Targets {
			if seen[t] {
				continue
			}
			seen[t] = true
			if v, ok := b.deps.State.SkillFWUnitView(t); ok {
				if v.IsDead {
					ctx.OneShot.DeadUnits = append(ctx.OneShot.DeadUnits, t)
				}
			}
		}
	}
	ref, cmd := b.deps.State.SkillFWHead()
	ctx.Snapshot = SkillFWStateSnapshot{Ref: ref, CommandSeq: cmd}
	return ctx
}

// skillFWBridgeAborted 提交后出现中止终态（CastAborting）事实。
func skillFWBridgeAborted(res SkillFWCastResult) bool {
	for _, issue := range res.Issues {
		if issue.Blocking && issue.Code == SkillFWCodeInvocationAborted {
			return true
		}
	}
	return false
}

var (
	skillFWBridgeRunner SkillFWBridgeRunner
)

// SkillFWRegisterBridge 组合根发布执行槽；传 nil 表示退回未注册（旧路）。
func SkillFWRegisterBridge(runner SkillFWBridgeRunner) { skillFWBridgeRunner = runner }

// SkillFWRegisteredBridge 旧入口读取执行槽；nil 即旧路，不构造任何对象。
func SkillFWRegisteredBridge() SkillFWBridgeRunner { return skillFWBridgeRunner }

// 编译期断言：适配层与编排者满足组合根的注册形态。
var (
	_ SkillFWCastPrepareFunc       = (*SkillFWCastOrchestrator)(nil).SkillFWPrepare
	_ SkillFWSettlementPrepareFunc = (*SkillFWSettlementOrchestrator)(nil).SkillFWPrepareSettlement
	_ SkillFWProjectionFunc        = (*SkillFWBridge)(nil).skillFWProjectionSink
	_ SkillFWBridgeRunner          = (*SkillFWBridge)(nil)
)
