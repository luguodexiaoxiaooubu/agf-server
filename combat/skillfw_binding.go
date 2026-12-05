package combat

import "fmt"

// SkillFW in-battle binding refresh — ASSEMBLY §§2/4–5, SHARED_CONTRACTS §4 (L1 asm).
//
// 绑定刷新只更新目标单位的 FinalBinding 并对新增效果 append OwnershipMap：
// - 不回写 Source，不碰 Display，不改 Rules（版本与 FrozenAt 保持按场冻结）；
// - 不修改既有 OwnershipMap 条目（append-only, R-02）；
// - 不重建在途 Cast、不产生 CastCommit/ActionMark/CD 变更（D-T6-03a）。

// SkillFWRefreshBinding 应用 orch 产出的绑定变化事实，返回新深拷贝载荷与本次校验 Issue。
func SkillFWRefreshBinding(
	loadout SkillFWResolvedLoadout,
	change SkillFWBindingChange,
	defs SkillFWDefinitionSource,
) (SkillFWResolvedLoadout, []SkillFWIssue) {
	var issues []SkillFWIssue
	issues = append(issues, SkillFWValidateBindingChange(change)...)
	issues = append(issues, SkillFWValidateRuleVersion(loadout.Rules)...)
	if defs == nil {
		issues = append(issues, SkillFWNewIssue(
			SkillFWClsValidation,
			SkillFWCodeMissingRow,
			SkillFWEffectKey{},
			"definition source is nil",
			true,
		))
	}
	if len(change.ToSkillSet) == 0 {
		issues = append(issues, SkillFWNewIssue(
			SkillFWClsValidation,
			SkillFWCodeUnknownDomain,
			SkillFWEffectKey{},
			"binding change ToSkillSet must not be empty",
			true,
		))
	}
	for _, sk := range change.ToSkillSet {
		issues = append(issues, SkillFWValidateSkillKey(sk)...)
		if sk.Level <= 0 {
			issues = append(issues, SkillFWNewIssue(
				SkillFWClsValidation,
				SkillFWCodeUnknownDomain,
				SkillFWEffectKey{Skill: sk},
				"binding target skill level must be positive",
				true,
			))
		}
	}
	if skillFWHasBlockingIssue(issues) {
		return SkillFWCloneResolvedLoadout(loadout), issues
	}

	next := SkillFWCloneResolvedLoadout(loadout)

	unitIdx := -1
	for i := range next.Units {
		if SkillFWActorEqual(next.Units[i].Actor, change.Actor) {
			unitIdx = i
			break
		}
	}

	if unitIdx >= 0 {
		curFinal := next.Units[unitIdx].Final
		curSet := skillFWFlattenFinalBinding(curFinal)
		if !skillFWSkillSetsEqual(curSet, change.FromSkillSet) {
			issues = append(issues, SkillFWNewIssue(
				SkillFWClsValidation,
				SkillFWCodeUnknownDomain,
				SkillFWEffectKey{},
				"binding change FromSkillSet does not match unit current Final binding",
				true,
			))
			return SkillFWCloneResolvedLoadout(loadout), issues
		}
		if change.Reason != SkillFWBindingReasonWave && change.BindingGen <= curFinal.BindingGen {
			issues = append(issues, SkillFWNewIssue(
				SkillFWClsValidation,
				SkillFWCodeUnknownDomain,
				SkillFWEffectKey{},
				fmt.Sprintf("binding generation %d must advance past %d", change.BindingGen, curFinal.BindingGen),
				true,
			))
			return SkillFWCloneResolvedLoadout(loadout), issues
		}
		if change.BindingGen < curFinal.BindingGen {
			issues = append(issues, SkillFWNewIssue(
				SkillFWClsValidation,
				SkillFWCodeUnknownDomain,
				SkillFWEffectKey{},
				fmt.Sprintf("binding generation %d must not regress below %d", change.BindingGen, curFinal.BindingGen),
				true,
			))
			return SkillFWCloneResolvedLoadout(loadout), issues
		}
	} else if len(change.FromSkillSet) > 0 {
		issues = append(issues, SkillFWNewIssue(
			SkillFWClsValidation,
			SkillFWCodeMissingRow,
			SkillFWEffectKey{},
			"binding change references unknown actor with non-empty FromSkillSet",
			true,
		))
		return SkillFWCloneResolvedLoadout(loadout), issues
	}

	var slots []SkillFWSkillKey
	if len(change.ToSkillSet) > 1 {
		slots = make([]SkillFWSkillKey, len(change.ToSkillSet)-1)
		copy(slots, change.ToSkillSet[1:])
	}
	newFinal := SkillFWFinalBinding{
		Main:       change.ToSkillSet[0],
		Slots:      slots,
		BindingGen: change.BindingGen,
	}

	if unitIdx >= 0 {
		next.Units[unitIdx].Final = newFinal
	} else {
		next.Units = append(next.Units, SkillFWAssemblyResult{
			Actor:   change.Actor,
			Display: SkillFWDisplayRef{DisplayOnly: true},
			Final:   newFinal,
			Rules:   SkillFWCloneRuleVersion(next.Rules),
		})
	}

	// OwnershipMap 严格 append-only：仅追加尚未冻结的新 EffectKey（R-02）。
	existingEffects := make(map[SkillFWEffectKey]bool, len(next.Ownership.Entries))
	for _, entry := range next.Ownership.Entries {
		existingEffects[entry.Effect] = true
	}

	for _, sk := range change.ToSkillSet {
		entries, skillIssues := skillFWFreezeSkillOwnership(sk, next.Rules, defs, nil)
		issues = append(issues, skillIssues...)
		for _, entry := range entries {
			if existingEffects[entry.Effect] {
				continue
			}
			existingEffects[entry.Effect] = true
			next.Ownership.Entries = append(next.Ownership.Entries, entry)
		}
	}

	return SkillFWCloneResolvedLoadout(next), issues
}

func skillFWFlattenFinalBinding(b SkillFWFinalBinding) []SkillFWSkillKey {
	if b.Main == (SkillFWSkillKey{}) && len(b.Slots) == 0 {
		return nil
	}
	out := make([]SkillFWSkillKey, 0, 1+len(b.Slots))
	if b.Main != (SkillFWSkillKey{}) {
		out = append(out, b.Main)
	}
	out = append(out, b.Slots...)
	return out
}

func skillFWSkillSetsEqual(a, b []SkillFWSkillKey) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
