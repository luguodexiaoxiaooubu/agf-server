package combat

// SkillFW version / source / identity contract — SHARED_CONTRACTS §2, DETAILED_DESIGN §1.2 (L0 def).
//
// 文件组归属：RuleVersion 三身份 / SourceRef / EvidenceState / TextTag / AxisTags
// 唯一声明位置。版本相等唯一判据是 SemanticIdentity（R-16）；日期只进 Display，
// 不进身份；短 digest 不作无碰撞承诺。

// SkillFWEvidenceState 证据状态。
type SkillFWEvidenceState string

const (
	SkillFWEvVerified SkillFWEvidenceState = "verified"
	SkillFWEvAdopted  SkillFWEvidenceState = "adopted"
	SkillFWEvUnknown  SkillFWEvidenceState = "unknown"
	SkillFWEvNone     SkillFWEvidenceState = "none"
)

// SkillFWSourceKind 来源种类。
type SkillFWSourceKind string

const (
	SkillFWSrcOriginalConfig SkillFWSourceKind = "original_config"
	SkillFWSrcDeviceLua      SkillFWSourceKind = "device_lua"
	SkillFWSrcI18nExact      SkillFWSourceKind = "i18n_exact"
	SkillFWSrcCurrentImpl    SkillFWSourceKind = "current_impl"
	SkillFWSrcHistorical     SkillFWSourceKind = "historical_report"
)

// SkillFWSourceRef 单条依据引用；未取到的哈希显式记 "unknown"（R-08）。
type SkillFWSourceRef struct {
	Kind                  SkillFWSourceKind
	Path                  string
	Hash                  string
	Version               string
	ExtractionTime        string
	ModifiedStatus        string
	ConflictAdjudication  string
	AdoptedInterpretation string
	State                 SkillFWEvidenceState
}

// SkillFWRuleVersion 版本三身份：Display 仅人读，SemanticIdentity 是唯一相等判据，
// CacheKey == SemanticIdentity。FrozenAt 取值 battleStart | assembly。
type SkillFWRuleVersion struct {
	DisplayName      string
	SemanticIdentity string
	CacheKey         string
	Provenance       []SkillFWSourceRef
	FrozenAt         string
}

// SkillFWSemanticEqual 版本相等 ⇔ SemanticIdentity 相等（R-16）。
// 空身份永不相等：无身份的版本不能命中任何缓存。
func SkillFWSemanticEqual(a, b SkillFWRuleVersion) bool {
	return a.SemanticIdentity != "" && a.SemanticIdentity == b.SemanticIdentity
}

// SkillFWValidateRuleVersion 拒绝无身份的版本（进冻结 / 绑定比较前必须有身份）。
func SkillFWValidateRuleVersion(v SkillFWRuleVersion) []SkillFWIssue {
	if v.SemanticIdentity == "" {
		return []SkillFWIssue{SkillFWNewIssue(SkillFWClsValidation, SkillFWCodeUnknownDomain, SkillFWEffectKey{}, "rule version without semantic identity", true)}
	}
	return nil
}

// SkillFWTextTag 逐轴文本 / 数值来源标签（D-T6-01：以 effect 逐轴为主，技能级只派生）。
type SkillFWTextTag string

const (
	SkillFWTxtExplicit          SkillFWTextTag = "text_explicit"
	SkillFWTxtImplDefault100    SkillFWTextTag = "impl_default_100"
	SkillFWTxtImplDefault1      SkillFWTextTag = "impl_default_1"
	SkillFWTxtOverride          SkillFWTextTag = "override"
	SkillFWTxtFrozenSpecialGate SkillFWTextTag = "frozen_special_gate"
	SkillFWTxtUnknown           SkillFWTextTag = "unknown"
	SkillFWTxtNone              SkillFWTextTag = "none"
)

// SkillFWAxisTags 逐轴来源标签；不得压成单个 Tag（CB-definition-01）。
type SkillFWAxisTags struct {
	Damage    SkillFWTextTag
	Gauge     SkillFWTextTag
	Heal      SkillFWTextTag
	Shield    SkillFWTextTag
	CP        SkillFWTextTag
	Chance    SkillFWTextTag
	Duration  SkillFWTextTag
	Condition SkillFWTextTag
}
