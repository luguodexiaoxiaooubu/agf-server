package combat

// SkillFW cross-layer value types — SHARED_CONTRACTS §§3–6/8, DETAILED_DESIGN §1.2 (L0–L5 def).
//
// 文件组归属：本文件是定义族 / 装配族值 / 请求与提交族 / 效果与事件族 /
// 状态值族 / 致命与投影族纯值类型的唯一声明位置。
//
// 值类型归属 ≠ 实例归属（BR-03）：StatusInstance 等形状在 def（本文件组），
// 其在战斗中的唯一可变实例与写权限归后续 state 文件组（ApplyDelta / WriteTx
// 能力接口见 skillfw_ports.go）；SkillDefinition 等不可变定义不得持有任何
// 战内可变实例字段。

// SkillFWActorRef 战斗内稳定身份；Gen 为单位入场世代（复活复用原 Gen）。
// 与 FinalBinding.BindingGen 正交、禁合并（Q-05 / CB-state-04）。
type SkillFWActorRef struct {
	Side int8
	Pos  int8
	Gen  uint32
}

// SkillFWActorEqual 身份全字段相等。
func SkillFWActorEqual(a, b SkillFWActorRef) bool {
	return a.Side == b.Side && a.Pos == b.Pos && a.Gen == b.Gen
}

// ---- L0 定义族（SHARED_CONTRACTS §3） ----

// SkillFWEffectKind 效果种类；完整分类由 definition 任务细化，本轮只给占位 unknown。
type SkillFWEffectKind string

const SkillFWEffectUnknown SkillFWEffectKind = "unknown"

// SkillFWTargetSelector 目标选择器最小形状。
type SkillFWTargetSelector struct {
	Kind  string
	Count int32
}

// SkillFWConditionRef 条件引用（名字由 definition 任务登记）。
type SkillFWConditionRef string

// SkillFWTiming 时机标记。
type SkillFWTiming string

// SkillFWChancePolicy 概率策略最小形状。
type SkillFWChancePolicy struct {
	Permille int32
}

// SkillFWConditionSpec 空 ≠ 无条件：未登记显式标 EvUnknown（R-14）。
type SkillFWConditionSpec struct {
	Ref      SkillFWConditionRef
	Evidence SkillFWEvidenceState
}

// SkillFWAxisPayload 单轴请求值。
type SkillFWAxisPayload struct {
	Value int64
}

// SkillFWModRef vary ‰ / crit ‱ / cMul ‰ / spd 千（t19 口径，字段含义由 execution 任务细化）。
type SkillFWModRef struct {
	Kind  string
	Value int64
}

// SkillFWPayload 效果载荷。
type SkillFWPayload struct {
	All            *SkillAllEffect // precise authored rule, frozen by the existing registry
	Damage         *SkillFWAxisPayload
	Gauge          *SkillFWAxisPayload
	Heal           *SkillFWAxisPayload
	Shield         *SkillFWAxisPayload
	CP             *SkillFWAxisPayload
	RawTextNumbers []int32
	Mods           []SkillFWModRef
}

// SkillFWEmptyPoolPolicy 空目标池策略：由定义显式传递（编译期 fail-closed，要求声明）。
type SkillFWEmptyPoolPolicy string

const (
	SkillFWEmptyPoolSkip  SkillFWEmptyPoolPolicy = "skip"
	SkillFWEmptyPoolAbort SkillFWEmptyPoolPolicy = "abort"
	SkillFWEmptyPoolFail  SkillFWEmptyPoolPolicy = "fail"
)

// SkillFWEffectSpec 单条效果定义（只读）。
type SkillFWEffectSpec struct {
	Key       SkillFWEffectKey
	Kind      SkillFWEffectKind
	Targets   SkillFWTargetSelector
	Condition SkillFWConditionRef
	Timing    SkillFWTiming
	Chance    SkillFWChancePolicy
	Payload   SkillFWPayload
	Tags      SkillFWAxisTags
	EmptyPool SkillFWEmptyPoolPolicy
	Evidence  SkillFWEvidenceState
}

// SkillFWCandidateSet 候选集；SkillFWAppliedSet 作者期裁决集（运行时只读，R-11）。
type SkillFWCandidateSet struct {
	Effects []SkillFWEffectKey
}

// SkillFWAppliedSet 作者期裁决集，与候选集分列（D-B03）。
type SkillFWAppliedSet struct {
	Effects   []SkillFWEffectKey
	DecidedBy string
}

// SkillFWDefinition 不可变技能定义；不得持有战内可变实例字段。
type SkillFWDefinition struct {
	Key            SkillFWSkillKey
	RuleVersion    SkillFWRuleVersion
	Sources        []SkillFWSourceRef
	DerivedTextTag SkillFWTextTag
	Conditions     []SkillFWConditionSpec
	Effects        []SkillFWEffectSpec
	Candidates     SkillFWCandidateSet
	Applied        SkillFWAppliedSet
}

// ---- L1 装配族值（SHARED_CONTRACTS §4） ----

// SkillFWSourceSlot 存档源；禁止回写（R-09）。
type SkillFWSourceSlot struct {
	OverviewID int32
	Level      int32
}

// SkillFWDisplayRef 展示引用，display_only，不参与战斗资格。
type SkillFWDisplayRef struct {
	ShowID      int32
	SkinShowID  int32
	DisplayOnly bool
}

// SkillFWFinalBinding 最终绑定；BindingGen 为绑定修订号，与 ActorRef.Gen 正交。
type SkillFWFinalBinding struct {
	Main       SkillFWSkillKey
	Slots      []SkillFWSkillKey
	BindingGen uint32
}

// SkillFWReplaceEdge 候选替换边：旧端失效、新端生效、不双授。
type SkillFWReplaceEdge struct {
	From    SkillFWSkillKey
	To      SkillFWSkillKey
	Family  string
	Adopted bool
}

// 绑定变化原因（D-T6-03a）：事实记录，不是控制流。
const (
	SkillFWBindingReasonMorph   = "morph"
	SkillFWBindingReasonSupport = "support_switch"
	SkillFWBindingReasonReplace = "replace"
	SkillFWBindingReasonWave    = "wave"
)

// SkillFWBindingChange 绑定变化事实；由 orch 产生并赋 Seq。
type SkillFWBindingChange struct {
	Actor        SkillFWActorRef
	FromSkillSet []SkillFWSkillKey
	ToSkillSet   []SkillFWSkillKey
	BindingGen   uint32
	Reason       string
	Seq          int64
}

// SkillFWValidateBindingChange 拒绝未登录的原因；两代计数正交，本层不互相比对。
func SkillFWValidateBindingChange(c SkillFWBindingChange) []SkillFWIssue {
	switch c.Reason {
	case SkillFWBindingReasonMorph, SkillFWBindingReasonSupport, SkillFWBindingReasonReplace, SkillFWBindingReasonWave:
		return nil
	}
	return []SkillFWIssue{SkillFWNewIssue(SkillFWClsValidation, SkillFWCodeUnknownDomain, SkillFWEffectKey{}, "unknown binding change reason", true)}
}

// SkillFWOwnership 效果归属。
type SkillFWOwnership string

const (
	SkillFWOwnNew    SkillFWOwnership = "new"
	SkillFWOwnLegacy SkillFWOwnership = "legacy"
)

// SkillFWOwnershipEntry 归属条目；DOT/HOT 每跳沿用既有效应归属，不逐跳追加。
type SkillFWOwnershipEntry struct {
	Effect SkillFWEffectKey
	Owner  SkillFWOwnership
	Reason string
}

// SkillFWOwnershipMap append-only；已冻结条目不修改（R-02）。
type SkillFWOwnershipMap struct {
	FrozenAt string
	Entries  []SkillFWOwnershipEntry
}

// SkillFWAssemblyResult 单单位装配结果（source/display/final 三分，D-B04）。
type SkillFWAssemblyResult struct {
	Actor   SkillFWActorRef
	Source  SkillFWSourceSlot
	Display SkillFWDisplayRef
	Final   SkillFWFinalBinding
	Trace   []SkillFWReplaceEdge
	Rules   SkillFWRuleVersion
}

// SkillFWResolvedLoadout 装配出口。
type SkillFWResolvedLoadout struct {
	Units     []SkillFWAssemblyResult
	Ownership SkillFWOwnershipMap
	Rules     SkillFWRuleVersion
}

// ---- L2 请求边界与提交族（SHARED_CONTRACTS §5.1–5.2） ----

// SkillFWRequestBoundary 请求边界枚举：只有 cast6017 进入 Cast 生命周期。
type SkillFWRequestBoundary string

const (
	SkillFWBoundaryCastRequest    SkillFWRequestBoundary = "cast6017"
	SkillFWBoundaryAutoPreference SkillFWRequestBoundary = "auto6022"
	SkillFWBoundaryRoundAdvance   SkillFWRequestBoundary = "round6019"
	SkillFWBoundarySupport        SkillFWRequestBoundary = "support6028"
	SkillFWBoundaryEnemy          SkillFWRequestBoundary = "enemy"
	SkillFWBoundaryReaction       SkillFWRequestBoundary = "reaction"
)

// SkillFWRNGRef 随机源引用；行为对象 BattleRNG 归 eff，不跨包传。
type SkillFWRNGRef struct {
	Seed   uint64
	Stream string
}

// SkillFWTargetPool 施法目标池。
type SkillFWTargetPool struct {
	Primary    SkillFWActorRef
	Candidates []SkillFWActorRef
}

// SkillFWCastEnvelope 施法请求包。
type SkillFWCastEnvelope struct {
	CastID      uint64
	Actor       SkillFWActorRef
	Boundary    SkillFWRequestBoundary
	Delegated   bool
	Skill       SkillFWSkillKey
	Targets     SkillFWTargetPool
	RuleVersion SkillFWRuleVersion
	RNG         SkillFWRNGRef
}

// SkillFWSettlementEnvelope 6019 独立结算：无 Cast、无 CastCommit、无技能费用。
type SkillFWSettlementEnvelope struct {
	SettlementID uint64
	Boundary     SkillFWRequestBoundary
	Actor        SkillFWActorRef
	Round        int32
	RuleVersion  SkillFWRuleVersion
	IdemScope    string
}

// SkillFWPlannedEffect 每条带归属的计划效果（T-A 同一 cast 内必须全 new 或全 legacy，R-15）。
type SkillFWPlannedEffect struct {
	Effect SkillFWEffectKey
	Owner  SkillFWOwnership
}

// SkillFWCostPlan 代价计划：内容即 CastCommit 的 Lines。
type SkillFWCostPlan struct {
	Lines []SkillFWCommitLine
}

// SkillFWCastPlan orch.Prepare 产物。
type SkillFWCastPlan struct {
	Envelope   SkillFWCastEnvelope
	GatePassed bool
	Effects    []SkillFWPlannedEffect
	Cost       SkillFWCostPlan
	Issues     []SkillFWIssue
	// BusinessRefused 整 cast 业务拒绝（仅 abort/fail 空池策略，提交前作出）：
	// 无副作用、不交回旧路（拒绝不可绕过），与 B2 回退互斥，由拥有者 Prepare 一次判定。
	BusinessRefused bool
	// PreparedConditions onCast 条件在 Prepare 的一次求值结果（存在即已求值）：
	// 执行期消费同一结果，不再二次求值；effect_execute 及其他时点仍在执行期求值。
	PreparedConditions map[SkillFWEffectKey]SkillFWConditionOutcome
}

// SkillFWCommitKind 提交线种类。CPGain 为规则效果性回能，仅 effect 侧。
type SkillFWCommitKind string

const (
	SkillFWCommitCP            SkillFWCommitKind = "CP"
	SkillFWCommitHP            SkillFWCommitKind = "HP"
	SkillFWCommitCD            SkillFWCommitKind = "CD"
	SkillFWCommitActionMark    SkillFWCommitKind = "ActionMark"
	SkillFWCommitSupportEnergy SkillFWCommitKind = "SupportEnergy"
	SkillFWCommitRuleSpecific  SkillFWCommitKind = "RuleSpecific"
	SkillFWCommitCPGain        SkillFWCommitKind = "CPGain"
)

// SkillFWIsCastLevelCommitKind 是否 cast 级费用名目（归 CastCommit，R-01/R-03）。
func SkillFWIsCastLevelCommitKind(k SkillFWCommitKind) bool {
	switch k {
	case SkillFWCommitCP, SkillFWCommitHP, SkillFWCommitCD,
		SkillFWCommitActionMark, SkillFWCommitSupportEnergy, SkillFWCommitRuleSpecific:
		return true
	}
	return false
}

// SkillFWCommitLine 单条提交线。
type SkillFWCommitLine struct {
	Kind   SkillFWCommitKind
	Amount int32
	Source string
}

// SkillFWCastCommit cast 级一次性提交：无论内部多少 effect 都只提交一次（R-01）。
type SkillFWCastCommit struct {
	CastID  uint64
	Lines   []SkillFWCommitLine
	Applied bool
}

// SkillFWCommitOutcome 提交结果。
type SkillFWCommitOutcome struct {
	CastID    uint64
	Applied   bool
	AppliedAt string
}

// SkillFWValidateCastEnvelope 拒绝非 cast6017 边界、非法技能键、无身份版本。
func SkillFWValidateCastEnvelope(env SkillFWCastEnvelope) []SkillFWIssue {
	var out []SkillFWIssue
	if env.Boundary != SkillFWBoundaryCastRequest {
		out = append(out, SkillFWNewIssue(SkillFWClsValidation, SkillFWCodeUnknownDomain, SkillFWEffectKey{Skill: env.Skill}, "cast envelope with non-cast boundary", true))
	}
	out = append(out, SkillFWValidateSkillKey(env.Skill)...)
	out = append(out, SkillFWValidateRuleVersion(env.RuleVersion)...)
	return out
}

// SkillFWValidateSettlementEnvelope 拒绝非 round6019 边界与无身份版本。
// SettlementEnvelope 结构上不携带任何 Cast 字段（与 Cast 不可互转 §5.2）。
func SkillFWValidateSettlementEnvelope(env SkillFWSettlementEnvelope) []SkillFWIssue {
	var out []SkillFWIssue
	if env.Boundary != SkillFWBoundaryRoundAdvance {
		out = append(out, SkillFWNewIssue(SkillFWClsValidation, SkillFWCodeUnknownDomain, SkillFWEffectKey{}, "settlement envelope with non-settlement boundary", true))
	}
	out = append(out, SkillFWValidateRuleVersion(env.RuleVersion)...)
	return out
}

// SkillFWValidateEffectCosts effect 侧只允许规则性资源变化（如 cpGain）；
// cast 级费用名目一律拒绝（NB-02 / R-03）。
func SkillFWValidateEffectCosts(costs []SkillFWCommitLine) []SkillFWIssue {
	var out []SkillFWIssue
	for _, c := range costs {
		if SkillFWIsCastLevelCommitKind(c.Kind) {
			out = append(out, SkillFWNewIssue(SkillFWClsValidation, SkillFWCodeUnknownDomain, SkillFWEffectKey{}, "effect cost carries cast-level commit kind "+string(c.Kind), true))
		}
	}
	return out
}

// SkillFWValidateCastCommit CastCommit 内不得出现 effect 侧回能线。
func SkillFWValidateCastCommit(commit SkillFWCastCommit) []SkillFWIssue {
	var out []SkillFWIssue
	for _, l := range commit.Lines {
		if l.Kind == SkillFWCommitCPGain {
			out = append(out, SkillFWNewIssue(SkillFWClsValidation, SkillFWCodeUnknownDomain, SkillFWEffectKey{}, "cast commit carries effect-side gain line", true))
		}
	}
	return out
}

// ---- L3 逐效果执行结果（SHARED_CONTRACTS §5.3–5.4） ----

// SkillFWEffectOutcome 效果终态。
type SkillFWEffectOutcome string

const (
	SkillFWOutcomeApplied SkillFWEffectOutcome = "applied"
	SkillFWOutcomeRefused SkillFWEffectOutcome = "refused"
	SkillFWOutcomeSkipped SkillFWEffectOutcome = "skipped"
	SkillFWOutcomeReplay  SkillFWEffectOutcome = "replayed"
	SkillFWOutcomeAborted SkillFWEffectOutcome = "aborted"
)

// SkillFWConditionOutcome 条件判定结果。
type SkillFWConditionOutcome struct {
	Passed bool
	Reason string
}

// SkillFWRollRef 随机抽样引用。
type SkillFWRollRef struct {
	Key   string
	Value int64
}

// SkillFWHitFact 命中事实。
type SkillFWHitFact struct {
	Target SkillFWActorRef
	Damage int64
}

// SkillFWAxisResult 四阶段轴结果：不得压平为单值。
type SkillFWAxisResult struct {
	Axis      SkillFWDeltaField
	Requested int64
	Computed  int64
	Applied   int64
	Final     int64
	Tag       SkillFWTextTag
}

// SkillFWReactionRequest 反应请求数据：由 orch 决定入队，eff 不接触队列（BR-01）。
type SkillFWReactionRequest struct {
	Kind         string
	Parent       SkillFWEffectKey
	InvocationID uint64
	CausalKey    string
	Actor        SkillFWActorRef
	Targets      []SkillFWActorRef
	PayloadRef   string
}

// SkillFWEffectResult 单次效果调用事实，构造后只读。
type SkillFWEffectResult struct {
	SourcePath   string // authored effect identity for ordered result axes
	AppliedCount int32  // actual affected status/turn/summon count, never requested count
	Effect       SkillFWEffectKey
	Owner        SkillFWOwnership
	InvocationID uint64
	Actor        SkillFWActorRef
	TriggerOwner SkillFWActorRef
	Targets      []SkillFWActorRef
	Condition    SkillFWConditionOutcome
	RollRefs     []SkillFWRollRef
	Hits         []SkillFWHitFact
	Axes         []SkillFWAxisResult
	Deltas       []SkillFWStateDelta
	Reactions    []SkillFWReactionRequest
	Costs        []SkillFWCommitLine
	Outcome      SkillFWEffectOutcome
	Issues       []SkillFWIssue
}

// SkillFWOpKind 操作种类（L4 单操作内部不变量的实施单位）。
type SkillFWOpKind string

const (
	SkillFWOpDamage      SkillFWOpKind = "Damage"
	SkillFWOpHeal        SkillFWOpKind = "Heal"
	SkillFWOpShield      SkillFWOpKind = "Shield"
	SkillFWOpApplyStatus SkillFWOpKind = "ApplyStatus"
	SkillFWOpDispel      SkillFWOpKind = "Dispel"
	SkillFWOpCleanse     SkillFWOpKind = "Cleanse"
	SkillFWOpGauge       SkillFWOpKind = "Gauge"
	SkillFWOpCD          SkillFWOpKind = "CD"
	SkillFWOpKill        SkillFWOpKind = "Kill"
)

// SkillFWOp 有序操作序列元素；业务顺序由 L2/L3 给出，L4 不得按类型重排（R-17）。
type SkillFWOp struct {
	Seq          uint16
	Kind         SkillFWOpKind
	Effect       SkillFWEffectKey
	InvocationID uint64
	Targets      []SkillFWActorRef
}

// SkillFWOpSequence 有序操作序列。
type SkillFWOpSequence []SkillFWOp

// SkillFWEventRecord 事件记录：不可变、只追加。
type SkillFWEventRecord struct {
	Seq           int64
	CastID        uint64
	Actor         SkillFWActorRef
	TriggerOwner  SkillFWActorRef
	Source        SkillFWEffectKey
	PrimaryTarget SkillFWActorRef
	CurrentTarget SkillFWActorRef
	PreRef        SkillFWSnapshotRef
	PostRef       SkillFWSnapshotRef
	CausalKey     string
	ExecutorID    string
}

// ---- L4 状态值族（SHARED_CONTRACTS §6） ----

// SkillFWDeltaField 状态字段。
type SkillFWDeltaField string

const (
	SkillFWFieldDamage      SkillFWDeltaField = "Damage"
	SkillFWFieldGauge       SkillFWDeltaField = "Gauge"
	SkillFWFieldHeal        SkillFWDeltaField = "Heal"
	SkillFWFieldShield      SkillFWDeltaField = "Shield"
	SkillFWFieldCP          SkillFWDeltaField = "CP"
	SkillFWFieldStatus      SkillFWDeltaField = "Status"
	SkillFWFieldDispel      SkillFWDeltaField = "Dispel"
	SkillFWFieldShorten     SkillFWDeltaField = "Shorten"
	SkillFWFieldShieldStrip SkillFWDeltaField = "ShieldStrip"
)

// SkillFWDeltaOp 增量操作。
type SkillFWDeltaOp string

const (
	SkillFWDeltaAdd    SkillFWDeltaOp = "Add"
	SkillFWDeltaSet    SkillFWDeltaOp = "Set"
	SkillFWDeltaRemove SkillFWDeltaOp = "Remove"
)

// SkillFWDeltaIdemKey 幂等键：cast / settlement 两层分工之一（IM-01）。
type SkillFWDeltaIdemKey struct {
	BattleID           int64
	CastOrSettlementID uint64
	Scope              string
	Effect             SkillFWEffectKey
	InvocationID       uint64
	Target             SkillFWActorRef
	BatchSeq           uint16
}

// 幂等域取值。
const (
	SkillFWIdemScopeCast       = "cast"
	SkillFWIdemScopeSettlement = "settlement"
)

// SkillFWWriteProvenance 写来源（≠ L0 TextTag，D-T6-01 硬隔离）。
type SkillFWWriteProvenance struct {
	Ownership    SkillFWOwnership
	Effect       SkillFWEffectKey
	InvocationID uint64
	Origin       SkillFWOriginRef
	Display      string
}

// SkillFWAppliedPayload 施加期快照最小形状。
type SkillFWAppliedPayload struct {
	Stacks int32
	Value  int64
}

// SkillFWLifetime 存续计数（计数单位由产生语义决定，本类型只做计数）。
type SkillFWLifetime struct {
	Total     int32
	Remaining int32
}

// SkillFWStatusInstance 挂身状态值形状；可变实例归 state 文件组。
type SkillFWStatusInstance struct {
	StateID               int32
	Space                 SkillFWKeySpace
	Source                SkillFWActorRef
	Applied               SkillFWAppliedPayload
	Remaining             SkillFWLifetime
	IsNew                 bool
	SkipFirstTick         bool
	SameCastMultiInstance bool
	ShieldTick            int32
	Uses                  int32
	ApplyIdentity         uint64
	EffectRef             SkillFWEffectPresentationRef
	Provenance            SkillFWWriteProvenance
	ItemShowID            int32
	IsDebuff              bool
	Label                 string
	Mods                  []AttrModifier
	ReplaceMods           bool
	Param1                float32
	SourceAtkSnapshot     int32
	TopUpWant             int32
}

// SkillFWDeltaLine 单行增量。
type SkillFWDeltaLine struct {
	Field        SkillFWDeltaField
	Op           SkillFWDeltaOp
	Value        int64
	Buff         *SkillFWStatusInstance
	EffectRef    SkillFWEffectPresentationRef
	BypassShield bool
	Provenance   SkillFWWriteProvenance
	DispelType   int32
}

// SkillFWStateDelta 单元增量。
type SkillFWStateDelta struct {
	IdemKey SkillFWDeltaIdemKey
	Lines   []SkillFWDeltaLine
}

// SkillFWSnapshotRef 快照引用。
type SkillFWSnapshotRef struct {
	ID uint64
}

// SkillFWDeltaStatus 增量应用状态。
type SkillFWDeltaStatus string

const (
	SkillFWDeltaApplied     SkillFWDeltaStatus = "applied"
	SkillFWDeltaSkippedDead SkillFWDeltaStatus = "skipped_dead"
	SkillFWDeltaRefused     SkillFWDeltaStatus = "refused"
	SkillFWDeltaReplayed    SkillFWDeltaStatus = "replayed"
	SkillFWDeltaAborted     SkillFWDeltaStatus = "partial_aborted"
)

// SkillFWInvocationTerminal 调用终态。
type SkillFWInvocationTerminal string

const (
	SkillFWTerminalCompleted    SkillFWInvocationTerminal = "completed"
	SkillFWTerminalAborted      SkillFWInvocationTerminal = "aborted"
	SkillFWTerminalPartialAbort SkillFWInvocationTerminal = "partial_aborted"
)

// SkillFWDeltaOutcome 增量应用结果。
type SkillFWDeltaOutcome struct {
	Effect        SkillFWEffectKey
	Target        SkillFWActorRef
	Status        SkillFWDeltaStatus
	PreRef        SkillFWSnapshotRef
	PostRef       SkillFWSnapshotRef
	AppliedLines  int
	AppliedSubset []SkillFWDeltaLine
	Terminal      SkillFWInvocationTerminal
	CommandSeq    uint32
}

// SkillFWFatalInput 致命判定输入：用结构化 Origin，不用裸 CastID。
type SkillFWFatalInput struct {
	Origin         SkillFWOriginRef
	InvocationID   uint64
	Source         SkillFWEffectKey
	Target         SkillFWActorRef
	CoreBreak      bool
	ReportDeadUnit bool
}

// SkillFWFatalOutcome 致命判定结果。
type SkillFWFatalOutcome struct {
	WasAlive       bool
	Prevented      bool
	Revived        bool
	StillDead      bool
	CountedKill    bool
	RolledBackKill bool
	EmitDeathEvent bool
}

// SkillFWValidateDeltaIdemKey 拒绝域外 Scope。
func SkillFWValidateDeltaIdemKey(k SkillFWDeltaIdemKey) []SkillFWIssue {
	if k.Scope != SkillFWIdemScopeCast && k.Scope != SkillFWIdemScopeSettlement {
		return []SkillFWIssue{SkillFWNewIssue(SkillFWClsValidation, SkillFWCodeUnknownDomain, k.Effect, "delta idempotency key with unknown scope", true)}
	}
	return nil
}

func skillFWStatusInstanceEqual(a, b *SkillFWStatusInstance) bool {
	if (a == nil) != (b == nil) {
		return false
	}
	if a == nil {
		return true
	}
	if a.StateID != b.StateID || a.Space != b.Space || a.Source != b.Source ||
		a.Applied != b.Applied || a.Remaining != b.Remaining ||
		a.IsNew != b.IsNew || a.SkipFirstTick != b.SkipFirstTick ||
		a.SameCastMultiInstance != b.SameCastMultiInstance || a.ShieldTick != b.ShieldTick ||
		a.Uses != b.Uses || a.ApplyIdentity != b.ApplyIdentity ||
		a.EffectRef != b.EffectRef || a.Provenance != b.Provenance ||
		a.ItemShowID != b.ItemShowID || a.IsDebuff != b.IsDebuff ||
		a.Label != b.Label || a.ReplaceMods != b.ReplaceMods ||
		a.Param1 != b.Param1 || a.SourceAtkSnapshot != b.SourceAtkSnapshot ||
		a.TopUpWant != b.TopUpWant || len(a.Mods) != len(b.Mods) {
		return false
	}
	for i := range a.Mods {
		if a.Mods[i] != b.Mods[i] {
			return false
		}
	}
	return true
}

func skillFWDeltaLineEqual(a, b SkillFWDeltaLine) bool {
	if a.Field != b.Field || a.Op != b.Op || a.Value != b.Value || a.BypassShield != b.BypassShield || a.DispelType != b.DispelType {
		return false
	}
	if a.EffectRef != b.EffectRef {
		return false
	}
	return skillFWStatusInstanceEqual(a.Buff, b.Buff)
}

func skillFWDeltaLinesEqual(a, b []SkillFWDeltaLine) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !skillFWDeltaLineEqual(a[i], b[i]) {
			return false
		}
	}
	return true
}

func skillFWIdemKeyEqual(a, b SkillFWDeltaIdemKey) bool {
	return a.BattleID == b.BattleID &&
		a.CastOrSettlementID == b.CastOrSettlementID &&
		a.Scope == b.Scope &&
		a.Effect == b.Effect &&
		a.InvocationID == b.InvocationID &&
		SkillFWActorEqual(a.Target, b.Target) &&
		a.BatchSeq == b.BatchSeq
}

// SkillFWCheckIdemReplay 幂等三态判定（R-18）：
// 同 key 同 payload → replayed=true；同 key 不同 payload → 契约错误阻塞；key 不同 → (false, nil)。
func SkillFWCheckIdemReplay(recorded, incoming SkillFWStateDelta) (bool, *SkillFWIssue) {
	if !skillFWIdemKeyEqual(recorded.IdemKey, incoming.IdemKey) {
		return false, nil
	}
	if skillFWDeltaLinesEqual(recorded.Lines, incoming.Lines) {
		return true, nil
	}
	issue := SkillFWNewIssue(SkillFWClsValidation, SkillFWCodeIdemKeyMismatch, incoming.IdemKey.Effect, "same idempotency key with different payload", true)
	return false, &issue
}

// ---- L5 投影族值（SHARED_CONTRACTS §8） ----

// SkillFWOriginKind 身份种类。
type SkillFWOriginKind string

const (
	SkillFWOriginCast       SkillFWOriginKind = "cast"
	SkillFWOriginSettlement SkillFWOriginKind = "settlement"
	SkillFWOriginReplay     SkillFWOriginKind = "replay"
)

// SkillFWOriginRef 结构化来源身份：settle 上下文 CastID 必须为 nil。
type SkillFWOriginRef struct {
	Kind         SkillFWOriginKind
	CastID       *uint64
	SettlementID *uint64
	Origin       *SkillFWOriginRef
}

// SkillFWValidateOriginRef 拒绝种类与携带字段不一致的身份。
func SkillFWValidateOriginRef(o SkillFWOriginRef) []SkillFWIssue {
	switch o.Kind {
	case SkillFWOriginCast:
		if o.CastID == nil || o.SettlementID != nil {
			return []SkillFWIssue{SkillFWNewIssue(SkillFWClsValidation, SkillFWCodeUnknownDomain, SkillFWEffectKey{}, "cast origin must carry only cast id", true)}
		}
		return nil
	case SkillFWOriginSettlement:
		if o.SettlementID == nil || o.CastID != nil {
			return []SkillFWIssue{SkillFWNewIssue(SkillFWClsValidation, SkillFWCodeUnknownDomain, SkillFWEffectKey{}, "settlement origin must not carry cast id", true)}
		}
		return nil
	case SkillFWOriginReplay:
		if o.Origin == nil {
			return []SkillFWIssue{SkillFWNewIssue(SkillFWClsValidation, SkillFWCodeUnknownDomain, SkillFWEffectKey{}, "replay origin must point at the replayed origin", true)}
		}
		return nil
	}
	return []SkillFWIssue{SkillFWNewIssue(SkillFWClsValidation, SkillFWCodeUnknownDomain, SkillFWEffectKey{}, "unknown origin kind", true)}
}

// SkillFWBoundaryKind 投影边界。
type SkillFWBoundaryKind string

const (
	SkillFWBoundaryKindCast       SkillFWBoundaryKind = "cast"
	SkillFWBoundaryKindSettlement SkillFWBoundaryKind = "settlement"
	SkillFWBoundaryKindSupport    SkillFWBoundaryKind = "support"
)

// SkillFWStateSnapshot 投影用状态快照最小形状。
type SkillFWStateSnapshot struct {
	Ref        SkillFWSnapshotRef
	CommandSeq uint32
}

// SkillFWCDPair 冷却对。
type SkillFWCDPair struct {
	Skill     SkillFWSkillKey
	Remaining int32
}

// SkillFWStageBag 阶段包最小形状。
type SkillFWStageBag struct {
	StageID int32
	Value   int64
}

// SkillFWOneShotFields 一次性投影字段：按入口、按批次独立实例，禁跨入口复用。
type SkillFWOneShotFields struct {
	TargetHits []SkillFWHitFact
	DeadUnits  []SkillFWActorRef
	AliveList  []SkillFWActorRef
	StagePre   []SkillFWStageBag
	StagePost  []SkillFWStageBag
	Cooldowns  []SkillFWCDPair
	SpawnReg   []SkillFWActorRef
}

// SkillFWProjectionContext 投影上下文。
type SkillFWProjectionContext struct {
	Boundary SkillFWBoundaryKind
	Origin   SkillFWOriginRef
	Batch    []SkillFWEffectResult
	Events   []SkillFWEventRecord
	Snapshot SkillFWStateSnapshot
	OneShot  SkillFWOneShotFields
}
