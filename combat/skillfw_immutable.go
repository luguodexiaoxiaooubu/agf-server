package combat

import "server/config"

// SkillFW immutable definition helpers & sealed read-only handle — RULE_MODEL §3 (L0 def).
//
// 所有跨层值类型定义在 skillfw_types.go / skillfw_version.go；本文件负责构造期与读取期深拷贝，
// 以及只读不可变定义包装（无 setter，调用方拿到的切片/指针/嵌套结构均为隔离拷贝）。

// SkillFWCloneSourceRef 深拷贝一条来源引用。
func SkillFWCloneSourceRef(s SkillFWSourceRef) SkillFWSourceRef {
	return s
}

// SkillFWCloneRuleVersion 深拷贝 RuleVersion（含 Provenance 切片）。
func SkillFWCloneRuleVersion(v SkillFWRuleVersion) SkillFWRuleVersion {
	out := v
	if v.Provenance != nil {
		out.Provenance = make([]SkillFWSourceRef, len(v.Provenance))
		copy(out.Provenance, v.Provenance)
	}
	return out
}

// SkillFWClonePayload 深拷贝 Effect Payload（含四轴指针、RawTextNumbers、Mods）。
func SkillFWClonePayload(p SkillFWPayload) SkillFWPayload {
	out := SkillFWPayload{}
	if p.All != nil {
		v := *p.All
		v.Condition = skillAllCloneCondition(v.Condition)
		v.Candidate = skillAllCloneCondition(v.Candidate)
		v.SummonSpecs = append([]config.SummonSpec(nil), p.All.SummonSpecs...)
		if p.All.StateChoices != nil {
			v.StateChoices = append([]int32(nil), p.All.StateChoices...)
		}
		out.All = &v
	}
	if p.Damage != nil {
		v := *p.Damage
		out.Damage = &v
	}
	if p.Gauge != nil {
		v := *p.Gauge
		out.Gauge = &v
	}
	if p.Heal != nil {
		v := *p.Heal
		out.Heal = &v
	}
	if p.Shield != nil {
		v := *p.Shield
		out.Shield = &v
	}
	if p.CP != nil {
		v := *p.CP
		out.CP = &v
	}
	if p.RawTextNumbers != nil {
		out.RawTextNumbers = make([]int32, len(p.RawTextNumbers))
		copy(out.RawTextNumbers, p.RawTextNumbers)
	}
	if p.Mods != nil {
		out.Mods = make([]SkillFWModRef, len(p.Mods))
		copy(out.Mods, p.Mods)
	}
	return out
}

// SkillFWCloneEffectSpec 深拷贝单条 EffectSpec。
func SkillFWCloneEffectSpec(e SkillFWEffectSpec) SkillFWEffectSpec {
	out := e
	out.Payload = SkillFWClonePayload(e.Payload)
	return out
}

// SkillFWCloneDefinition 深拷贝 SkillFWDefinition。
func SkillFWCloneDefinition(d SkillFWDefinition) SkillFWDefinition {
	out := d
	out.RuleVersion = SkillFWCloneRuleVersion(d.RuleVersion)
	if d.Sources != nil {
		out.Sources = make([]SkillFWSourceRef, len(d.Sources))
		copy(out.Sources, d.Sources)
	}
	if d.Conditions != nil {
		out.Conditions = make([]SkillFWConditionSpec, len(d.Conditions))
		copy(out.Conditions, d.Conditions)
	}
	if d.Effects != nil {
		out.Effects = make([]SkillFWEffectSpec, len(d.Effects))
		for i := range d.Effects {
			out.Effects[i] = SkillFWCloneEffectSpec(d.Effects[i])
		}
	}
	if d.Candidates.Effects != nil {
		out.Candidates.Effects = make([]SkillFWEffectKey, len(d.Candidates.Effects))
		copy(out.Candidates.Effects, d.Candidates.Effects)
	}
	if d.Applied.Effects != nil {
		out.Applied.Effects = make([]SkillFWEffectKey, len(d.Applied.Effects))
		copy(out.Applied.Effects, d.Applied.Effects)
	}
	return out
}

// SkillFWCloneEnableDecision 深拷贝一条启用门裁决。
func SkillFWCloneEnableDecision(d SkillFWEnableDecision) SkillFWEnableDecision {
	out := d
	if d.Issues != nil {
		out.Issues = make([]SkillFWIssue, len(d.Issues))
		copy(out.Issues, d.Issues)
	}
	return out
}

// SkillFWCloneFinalBinding 深拷贝 FinalBinding（含 Slots）。
func SkillFWCloneFinalBinding(b SkillFWFinalBinding) SkillFWFinalBinding {
	out := b
	if b.Slots != nil {
		out.Slots = make([]SkillFWSkillKey, len(b.Slots))
		copy(out.Slots, b.Slots)
	}
	return out
}

// SkillFWCloneAssemblyResult 深拷贝单单位装配结果。
func SkillFWCloneAssemblyResult(r SkillFWAssemblyResult) SkillFWAssemblyResult {
	out := r
	out.Final = SkillFWCloneFinalBinding(r.Final)
	if r.Trace != nil {
		out.Trace = make([]SkillFWReplaceEdge, len(r.Trace))
		copy(out.Trace, r.Trace)
	}
	out.Rules = SkillFWCloneRuleVersion(r.Rules)
	return out
}

// SkillFWCloneOwnershipMap 深拷贝归属映射表。
func SkillFWCloneOwnershipMap(m SkillFWOwnershipMap) SkillFWOwnershipMap {
	out := m
	if m.Entries != nil {
		out.Entries = make([]SkillFWOwnershipEntry, len(m.Entries))
		copy(out.Entries, m.Entries)
	}
	return out
}

// SkillFWCloneResolvedLoadout 深拷贝整份装配载荷。
func SkillFWCloneResolvedLoadout(l SkillFWResolvedLoadout) SkillFWResolvedLoadout {
	out := SkillFWResolvedLoadout{
		Ownership: SkillFWCloneOwnershipMap(l.Ownership),
		Rules:     SkillFWCloneRuleVersion(l.Rules),
	}
	if l.Units != nil {
		out.Units = make([]SkillFWAssemblyResult, len(l.Units))
		for i := range l.Units {
			out.Units[i] = SkillFWCloneAssemblyResult(l.Units[i])
		}
	}
	return out
}

// SkillFWCloneBindingChange 深拷贝绑定变化事实。
func SkillFWCloneBindingChange(c SkillFWBindingChange) SkillFWBindingChange {
	out := c
	if c.FromSkillSet != nil {
		out.FromSkillSet = make([]SkillFWSkillKey, len(c.FromSkillSet))
		copy(out.FromSkillSet, c.FromSkillSet)
	}
	if c.ToSkillSet != nil {
		out.ToSkillSet = make([]SkillFWSkillKey, len(c.ToSkillSet))
		copy(out.ToSkillSet, c.ToSkillSet)
	}
	return out
}

// SkillFWImmutableDefinition 不可变技能定义句柄（无任何 Set/Add/Remove 方法）。
// 构造时深拷贝输入，所有访问器均返回深拷贝，支持多 goroutine 并发只读。
type SkillFWImmutableDefinition struct {
	def             SkillFWDefinition
	skillDecision   SkillFWEnableDecision
	effectDecisions []SkillFWEnableDecision
	fieldProvenance map[SkillFWEffectKey][]SkillFWFieldProvenance
	splitStates     map[SkillFWEffectKey]SkillFWSplitState
}

func skillFWNewImmutableDefinition(
	def SkillFWDefinition,
	skillDecision SkillFWEnableDecision,
	effectDecisions []SkillFWEnableDecision,
	fieldProvenance map[SkillFWEffectKey][]SkillFWFieldProvenance,
	splitStates map[SkillFWEffectKey]SkillFWSplitState,
) SkillFWImmutableDefinition {
	var decCopy []SkillFWEnableDecision
	if effectDecisions != nil {
		decCopy = make([]SkillFWEnableDecision, len(effectDecisions))
		for i := range effectDecisions {
			decCopy[i] = SkillFWCloneEnableDecision(effectDecisions[i])
		}
	}
	var fpCopy map[SkillFWEffectKey][]SkillFWFieldProvenance
	if fieldProvenance != nil {
		fpCopy = make(map[SkillFWEffectKey][]SkillFWFieldProvenance, len(fieldProvenance))
		for k, v := range fieldProvenance {
			cp := make([]SkillFWFieldProvenance, len(v))
			copy(cp, v)
			fpCopy[k] = cp
		}
	}
	var splitCopy map[SkillFWEffectKey]SkillFWSplitState
	if splitStates != nil {
		splitCopy = make(map[SkillFWEffectKey]SkillFWSplitState, len(splitStates))
		for k, v := range splitStates {
			splitCopy[k] = v
		}
	}
	return SkillFWImmutableDefinition{
		def:             SkillFWCloneDefinition(def),
		skillDecision:   SkillFWCloneEnableDecision(skillDecision),
		effectDecisions: decCopy,
		fieldProvenance: fpCopy,
		splitStates:     splitCopy,
	}
}

// Key 返回技能键。
func (d SkillFWImmutableDefinition) Key() SkillFWSkillKey {
	return d.def.Key
}

// RuleVersion 返回版本三身份的深拷贝。
func (d SkillFWImmutableDefinition) RuleVersion() SkillFWRuleVersion {
	return SkillFWCloneRuleVersion(d.def.RuleVersion)
}

// Definition 返回 SkillFWDefinition 深拷贝。
func (d SkillFWImmutableDefinition) Definition() SkillFWDefinition {
	return SkillFWCloneDefinition(d.def)
}

// Sources 返回来源引用的深拷贝。
func (d SkillFWImmutableDefinition) Sources() []SkillFWSourceRef {
	if d.def.Sources == nil {
		return nil
	}
	out := make([]SkillFWSourceRef, len(d.def.Sources))
	copy(out, d.def.Sources)
	return out
}

// Conditions 返回条件列表的深拷贝。
func (d SkillFWImmutableDefinition) Conditions() []SkillFWConditionSpec {
	if d.def.Conditions == nil {
		return nil
	}
	out := make([]SkillFWConditionSpec, len(d.def.Conditions))
	copy(out, d.def.Conditions)
	return out
}

// Effects 返回效果列表的深拷贝。
func (d SkillFWImmutableDefinition) Effects() []SkillFWEffectSpec {
	if d.def.Effects == nil {
		return nil
	}
	out := make([]SkillFWEffectSpec, len(d.def.Effects))
	for i := range d.def.Effects {
		out[i] = SkillFWCloneEffectSpec(d.def.Effects[i])
	}
	return out
}

// Effect 返回指定 Slot 效果的深拷贝。
func (d SkillFWImmutableDefinition) Effect(slot uint16) (SkillFWEffectSpec, bool) {
	for i := range d.def.Effects {
		if d.def.Effects[i].Key.Slot == slot {
			return SkillFWCloneEffectSpec(d.def.Effects[i]), true
		}
	}
	return SkillFWEffectSpec{}, false
}

// Candidates 返回候选集的深拷贝。
func (d SkillFWImmutableDefinition) Candidates() SkillFWCandidateSet {
	if d.def.Candidates.Effects == nil {
		return SkillFWCandidateSet{}
	}
	cp := make([]SkillFWEffectKey, len(d.def.Candidates.Effects))
	copy(cp, d.def.Candidates.Effects)
	return SkillFWCandidateSet{Effects: cp}
}

// Applied 返回作者期裁决集的深拷贝。
func (d SkillFWImmutableDefinition) Applied() SkillFWAppliedSet {
	out := SkillFWAppliedSet{DecidedBy: d.def.Applied.DecidedBy}
	if d.def.Applied.Effects != nil {
		out.Effects = make([]SkillFWEffectKey, len(d.def.Applied.Effects))
		copy(out.Effects, d.def.Applied.Effects)
	}
	return out
}

// Decision 返回技能级启用门结果的深拷贝。
func (d SkillFWImmutableDefinition) Decision() SkillFWEnableDecision {
	return SkillFWCloneEnableDecision(d.skillDecision)
}

// EffectDecisions 返回逐效果启用门结果的深拷贝。
func (d SkillFWImmutableDefinition) EffectDecisions() []SkillFWEnableDecision {
	if d.effectDecisions == nil {
		return nil
	}
	out := make([]SkillFWEnableDecision, len(d.effectDecisions))
	for i := range d.effectDecisions {
		out[i] = SkillFWCloneEnableDecision(d.effectDecisions[i])
	}
	return out
}

// FieldProvenance 返回指定效果的字段级来源副本。
func (d SkillFWImmutableDefinition) FieldProvenance(key SkillFWEffectKey) []SkillFWFieldProvenance {
	src := d.fieldProvenance[key]
	if src == nil {
		return nil
	}
	out := make([]SkillFWFieldProvenance, len(src))
	copy(out, src)
	return out
}

// SplitState 返回指定效果在定义期的拆分状态（Q-01）。
func (d SkillFWImmutableDefinition) SplitState(key SkillFWEffectKey) SkillFWSplitState {
	if s, ok := d.splitStates[key]; ok {
		return s
	}
	return SkillFWSplitUnknown
}
