package combat

// SkillFW ports — DETAILED_DESIGN §1.2/§1 (port 组合根叶子) + SHARED_CONTRACTS §§6/8.
//
// 文件组归属：组合根所需的纯类型接口与旧包注入槽。只引用本包 SkillFW 值类型
// 与 stdlib；不 import 任何旧业务包（combat 内同包引用不算跨包依赖），更不
// import network；network 继续只依赖 combat，方向不变。
//
// 未注册即 legacy（D-T6-21）：槽为 nil 时旧路径照常走，不构造任何 skillfw 对象。
//
// 可变实例与行为实现归后续文件组：state 组实现 SkillFWStateWriter 并拥有唯一
// 可变实例；orch/eff/wire/bridge 组实现其余入口。本文件只声明能力契约。

// SkillFWDefinitionSource L0 定义源（只读查询）。
type SkillFWDefinitionSource interface {
	LookupSkill(key SkillFWSkillKey, ver SkillFWRuleVersion) (SkillFWDefinition, bool)
	GateSkill(def SkillFWDefinition) (SkillFWEnableDecision, []SkillFWIssue)
}

// SkillFWStateWriter L4 唯一写能力（实现与可变实例归 state 文件组）。
type SkillFWStateWriter interface {
	ApplyDelta(deltas []SkillFWStateDelta) ([]SkillFWDeltaOutcome, []SkillFWIssue)
	CommitCast(commit SkillFWCastCommit) (SkillFWCommitOutcome, []SkillFWIssue)
	ResolveFatal(in SkillFWFatalInput) SkillFWFatalOutcome
}

// SkillFWCastPrepareFunc orch.Prepare 入口形态（实现归 orch 文件组）。
type SkillFWCastPrepareFunc func(env SkillFWCastEnvelope, loadout SkillFWResolvedLoadout) (SkillFWCastPlan, []SkillFWIssue)

// SkillFWSettlementPrepareFunc 6019 结算入口形态（实现归 orch/eff/state 协作，后续任务给出）。
type SkillFWSettlementPrepareFunc func(env SkillFWSettlementEnvelope, loadout SkillFWResolvedLoadout) (SkillFWOpSequence, []SkillFWIssue)

// SkillFWProjectionFunc wire.Project 入口形态（实现归 wire 文件组）。
type SkillFWProjectionFunc func(ctx SkillFWProjectionContext) []SkillFWIssue

// SkillFWLegacyOwnerFunc 旧路径归属查询（T-A/T-B 路由用，实现归后续任务）。
type SkillFWLegacyOwnerFunc func(key SkillFWEffectKey) (SkillFWOwnership, bool)

var (
	skillFWCastEntry       SkillFWCastPrepareFunc
	skillFWSettlementEntry SkillFWSettlementPrepareFunc
	skillFWProjectionSink  SkillFWProjectionFunc
	skillFWLegacyOwner     SkillFWLegacyOwnerFunc
)

// SkillFWRegisterCastEntry 注册 cast 入口；传 nil 表示退回未注册（legacy）。
func SkillFWRegisterCastEntry(fn SkillFWCastPrepareFunc) {
	skillFWCastEntry = fn
}

// SkillFWRegisterSettlementEntry 注册 settlement 入口；传 nil 表示退回未注册。
func SkillFWRegisterSettlementEntry(fn SkillFWSettlementPrepareFunc) {
	skillFWSettlementEntry = fn
}

// SkillFWRegisterProjectionSink 注册投影入口；传 nil 表示退回未注册。
func SkillFWRegisterProjectionSink(fn SkillFWProjectionFunc) {
	skillFWProjectionSink = fn
}

// SkillFWRegisterLegacyOwner 注册旧路径归属查询；传 nil 表示退回未注册。
func SkillFWRegisterLegacyOwner(fn SkillFWLegacyOwnerFunc) {
	skillFWLegacyOwner = fn
}

// SkillFWCastEntryRegistered / SkillFWSettlementEntryRegistered /
// SkillFWProjectionSinkRegistered / SkillFWLegacyOwnerRegistered：
// 旧包请求路径只检查槽是否已注册。
func SkillFWCastEntryRegistered() bool {
	return skillFWCastEntry != nil
}

func SkillFWSettlementEntryRegistered() bool {
	return skillFWSettlementEntry != nil
}

func SkillFWProjectionSinkRegistered() bool {
	return skillFWProjectionSink != nil
}

func SkillFWLegacyOwnerRegistered() bool {
	return skillFWLegacyOwner != nil
}
