package combat

// SkillFW issue contract — SHARED_CONTRACTS §7, DETAILED_DESIGN §1.2 (L0 def).
//
// 文件组归属：IssueClass / IssueCode / Issue / EnableDecision / UnknownDeferred
// 唯一声明位置。缺证一律显式取 SkillFWUnknownDeferred，不用零值冒充（R-08）。

// SkillFWUnknownDeferred 缺证显式值。
const SkillFWUnknownDeferred = "unknown"

// SkillFWIssueClass 错误分类。
type SkillFWIssueClass string

const (
	SkillFWClsValidation      SkillFWIssueClass = "ValidationIssue"
	SkillFWClsExecutionRefuse SkillFWIssueClass = "ExecutionRefusal"
	SkillFWClsLegacyFallback  SkillFWIssueClass = "LegacyFallback"
	SkillFWClsUnknownDeferred SkillFWIssueClass = "UnknownDeferred"
)

// SkillFWIssueCode 错误码（v2 定版 §7）。
type SkillFWIssueCode string

const (
	SkillFWCodeNamespaceMix       SkillFWIssueCode = "namespace_mixed"
	SkillFWCodeMissingRow         SkillFWIssueCode = "referenced_row_missing"
	SkillFWCodeNoText             SkillFWIssueCode = "text_source_none"
	SkillFWCodeConditionUnreg     SkillFWIssueCode = "condition_not_registered"
	SkillFWCodeChanceMasked       SkillFWIssueCode = "chance_masked_by_default"
	SkillFWCodeCandidateAsApplied SkillFWIssueCode = "candidate_used_as_applied"
	SkillFWCodeSpecialGateFrozen  SkillFWIssueCode = "special_gate_unverified"
	SkillFWCodeReplaceCycle       SkillFWIssueCode = "replace_chain_cycle"
	SkillFWCodeUnknownDomain      SkillFWIssueCode = "unknown_domain"
	SkillFWCodeIdemKeyMismatch    SkillFWIssueCode = "idem_key_payload_mismatch"
	SkillFWCodeInvocationAborted  SkillFWIssueCode = "invocation_aborted"
	SkillFWCodeOwnershipMixed     SkillFWIssueCode = "ownership_mixed_in_cast"
	SkillFWCodeLegacyReentered    SkillFWIssueCode = "legacy_entry_reentered"
)

// SkillFWIssue 跨层错误与未知项。
type SkillFWIssue struct {
	Class    SkillFWIssueClass
	Code     SkillFWIssueCode
	Key      SkillFWEffectKey
	Detail   string
	Source   string
	Blocking bool
}

// SkillFWNewIssue 构造一条 Issue。Blocking 由调用方按契约节决定。
func SkillFWNewIssue(class SkillFWIssueClass, code SkillFWIssueCode, key SkillFWEffectKey, detail string, blocking bool) SkillFWIssue {
	return SkillFWIssue{Class: class, Code: code, Key: key, Detail: detail, Blocking: blocking}
}

// SkillFWEnableDecision L0 门控结果（asm 只读引用）。
type SkillFWEnableDecision struct {
	Key     SkillFWEffectKey
	Enabled bool
	Owner   SkillFWOwnership
	Issues  []SkillFWIssue
}
