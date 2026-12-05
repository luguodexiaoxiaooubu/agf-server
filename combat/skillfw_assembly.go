package combat

import (
	"fmt"
	"strings"
)

// SkillFW unique loadout assembly exit — ASSEMBLY §§1–5 (L1 asm).
//
// 本文件是唯一装配出口 SkillFWAssembleLoadout 所在位置：
// - source / display / final 严格三分（R-09），Source 不回写，Display 不参与战斗资格；
// - 合法等级按 R2 校验，越界拒绝、不借邻级；
// - 已证替换链（exclusive / awake）旧端失效、新端生效、不双授、成环阻断；
//   RANK（agrank）战斗槽位替换未证（U2）明确拒绝；
// - OwnershipMap 按场冻结（append-only）。

const (
	SkillFWFrozenAtAssembly    = "assembly"
	SkillFWFrozenAtBattleStart = "battleStart"

	SkillFWReplaceFamilyExclusive = "exclusive"
	SkillFWReplaceFamilyAwake     = "awake"
	SkillFWReplaceFamilyAgRank    = "agrank"
)

// SkillFWDisplayInput 展示层装配输入（display_only，永不进入 Final 或资格）。
type SkillFWDisplayInput struct {
	ShowID            int32
	SkinShowID        int32
	RankDisplayShowID int32
}

// SkillFWSlotSourceInput 单个副槽位/被动槽位来源输入。
type SkillFWSlotSourceInput struct {
	Space    SkillFWKeySpace
	Source   SkillFWSourceSlot
	MaxLevel int32
}

// SkillFWUnitLoadoutInput 单单位装配输入（只读快照）。
type SkillFWUnitLoadoutInput struct {
	Actor         SkillFWActorRef
	Source        SkillFWSourceSlot
	SourceSpace   SkillFWKeySpace
	MaxLevel      int32
	SlotInputs    []SkillFWSlotSourceInput
	Display       SkillFWDisplayInput
	ReplaceEdges  []SkillFWReplaceEdge
	UnknownDomain bool
	BindingGen    uint32
}

// SkillFWLoadoutInput 唯一装配出口入参。
type SkillFWLoadoutInput struct {
	FrozenAt string
	Rules    SkillFWRuleVersion
	Defs     SkillFWDefinitionSource
	Units    []SkillFWUnitLoadoutInput
}

// SkillFWReadLoadout 返回装配载荷只读深拷贝快照（L2-L5 经此读，不直接持有可变切片）。
func SkillFWReadLoadout(loadout SkillFWResolvedLoadout) SkillFWResolvedLoadout {
	return SkillFWCloneResolvedLoadout(loadout)
}

// SkillFWReadOwnership 返回冻结归属表只读深拷贝快照。
func SkillFWReadOwnership(loadout SkillFWResolvedLoadout) SkillFWOwnershipMap {
	return SkillFWCloneOwnershipMap(loadout.Ownership)
}

// SkillFWAssembleLoadout 唯一装配出口；按场冻结 Rules 与 OwnershipMap。
func SkillFWAssembleLoadout(in SkillFWLoadoutInput) (SkillFWResolvedLoadout, []SkillFWIssue) {
	var allIssues []SkillFWIssue
	if in.FrozenAt != SkillFWFrozenAtAssembly && in.FrozenAt != SkillFWFrozenAtBattleStart {
		allIssues = append(allIssues, SkillFWNewIssue(
			SkillFWClsValidation,
			SkillFWCodeUnknownDomain,
			SkillFWEffectKey{},
			fmt.Sprintf("invalid FrozenAt %q (must be assembly or battleStart)", in.FrozenAt),
			true,
		))
	}
	allIssues = append(allIssues, SkillFWValidateRuleVersion(in.Rules)...)
	if in.Defs == nil {
		allIssues = append(allIssues, SkillFWNewIssue(
			SkillFWClsValidation,
			SkillFWCodeMissingRow,
			SkillFWEffectKey{},
			"definition source is nil",
			true,
		))
	}
	if skillFWHasBlockingIssue(allIssues) {
		return SkillFWResolvedLoadout{}, allIssues
	}

	frozenRules := SkillFWCloneRuleVersion(in.Rules)
	frozenRules.FrozenAt = in.FrozenAt

	out := SkillFWResolvedLoadout{
		Units: make([]SkillFWAssemblyResult, 0, len(in.Units)),
		Ownership: SkillFWOwnershipMap{
			FrozenAt: in.FrozenAt,
		},
		Rules: frozenRules,
	}

	seenActors := make(map[SkillFWActorRef]bool, len(in.Units))
	seenEffects := make(map[SkillFWEffectKey]bool)

	for _, u := range in.Units {
		if seenActors[u.Actor] {
			allIssues = append(allIssues, SkillFWNewIssue(
				SkillFWClsValidation,
				SkillFWCodeUnknownDomain,
				SkillFWEffectKey{},
				fmt.Sprintf("duplicate actor %+v in loadout input", u.Actor),
				true,
			))
			continue
		}
		seenActors[u.Actor] = true

		// Display 隔离构建（display_only=true，仅人/演出使用，不进 Final）。
		showID := u.Display.ShowID
		if showID == 0 && u.Display.RankDisplayShowID > 0 {
			showID = u.Display.RankDisplayShowID
		}
		displayRef := SkillFWDisplayRef{
			ShowID:      showID,
			SkinShowID:  u.Display.SkinShowID,
			DisplayOnly: true,
		}

		// Source 永不回写，原样保留。
		sourceSlot := u.Source

		var unitTrace []SkillFWReplaceEdge
		var unitPreIssues []SkillFWIssue
		if u.UnknownDomain {
			unitPreIssues = append(unitPreIssues, SkillFWNewIssue(
				SkillFWClsUnknownDeferred,
				SkillFWCodeUnknownDomain,
				SkillFWEffectKey{},
				"unit belongs to unverified/unknown domain",
				true,
			))
		}

		mainKey, mainTrace, mainIssues := skillFWResolveUnitSkill(
			u.SourceSpace, u.Source, u.MaxLevel, u.ReplaceEdges,
		)
		unitTrace = append(unitTrace, mainTrace...)

		slots := make([]SkillFWSkillKey, 0, len(u.SlotInputs))
		slotIssueMap := make(map[SkillFWSkillKey][]SkillFWIssue, len(u.SlotInputs)+1)
		slotIssueMap[mainKey] = append(slotIssueMap[mainKey], unitPreIssues...)
		slotIssueMap[mainKey] = append(slotIssueMap[mainKey], mainIssues...)
		allIssues = append(allIssues, mainIssues...)

		for _, sl := range u.SlotInputs {
			sk, tr, iss := skillFWResolveUnitSkill(
				sl.Space, sl.Source, sl.MaxLevel, u.ReplaceEdges,
			)
			unitTrace = append(unitTrace, tr...)
			slots = append(slots, sk)
			combined := make([]SkillFWIssue, 0, len(unitPreIssues)+len(iss))
			combined = append(combined, unitPreIssues...)
			combined = append(combined, iss...)
			slotIssueMap[sk] = append(slotIssueMap[sk], combined...)
			allIssues = append(allIssues, iss...)
		}
		allIssues = append(allIssues, unitPreIssues...)

		res := SkillFWAssemblyResult{
			Actor:   u.Actor,
			Source:  sourceSlot,
			Display: displayRef,
			Final: SkillFWFinalBinding{
				Main:       mainKey,
				Slots:      slots,
				BindingGen: u.BindingGen,
			},
			Trace: unitTrace,
			Rules: SkillFWCloneRuleVersion(frozenRules),
		}
		out.Units = append(out.Units, res)

		// 冻结该单位 Final 技能集的逐 effect 归属（append-only）。
		orderedSkills := make([]SkillFWSkillKey, 0, 1+len(slots))
		orderedSkills = append(orderedSkills, mainKey)
		orderedSkills = append(orderedSkills, slots...)

		for _, sk := range orderedSkills {
			preIssues := slotIssueMap[sk]
			entries, skillIssues := skillFWFreezeSkillOwnership(sk, frozenRules, in.Defs, preIssues)
			allIssues = append(allIssues, skillIssues...)
			for _, entry := range entries {
				if seenEffects[entry.Effect] {
					continue
				}
				seenEffects[entry.Effect] = true
				out.Ownership.Entries = append(out.Ownership.Entries, entry)
			}
		}
	}

	return SkillFWCloneResolvedLoadout(out), allIssues
}

func skillFWResolveUnitSkill(
	space SkillFWKeySpace,
	src SkillFWSourceSlot,
	maxLevel int32,
	edges []SkillFWReplaceEdge,
) (SkillFWSkillKey, []SkillFWReplaceEdge, []SkillFWIssue) {
	baseKey := SkillFWSkillKey{Space: space, ID: src.OverviewID, Level: src.Level}
	var issues []SkillFWIssue
	issues = append(issues, SkillFWValidateSkillKey(baseKey)...)
	if !SkillFWIsLevelLegal(src.Level, maxLevel) {
		issues = append(issues, SkillFWNewIssue(
			SkillFWClsValidation,
			SkillFWCodeUnknownDomain,
			SkillFWEffectKey{Skill: baseKey},
			fmt.Sprintf("illegal source level %d for maxLevel %d", src.Level, maxLevel),
			true,
		))
		return baseKey, nil, issues
	}

	resolvedKey, trace, chainIssues := skillFWResolveReplaceChain(baseKey, edges)
	issues = append(issues, chainIssues...)
	return resolvedKey, trace, issues
}

func skillFWResolveReplaceChain(
	start SkillFWSkillKey,
	edges []SkillFWReplaceEdge,
) (SkillFWSkillKey, []SkillFWReplaceEdge, []SkillFWIssue) {
	var trace []SkillFWReplaceEdge
	var issues []SkillFWIssue

	// 先校验全部候选边的 Family 域，拒绝未登记家族。
	outgoing := make(map[SkillFWSkillKey][]SkillFWReplaceEdge)
	for _, e := range edges {
		switch e.Family {
		case SkillFWReplaceFamilyExclusive, SkillFWReplaceFamilyAwake, SkillFWReplaceFamilyAgRank:
		default:
			issues = append(issues, SkillFWNewIssue(
				SkillFWClsUnknownDeferred,
				SkillFWCodeUnknownDomain,
				SkillFWEffectKey{Skill: e.From},
				fmt.Sprintf("unknown replace edge family %q", e.Family),
				true,
			))
		}
		outgoing[e.From] = append(outgoing[e.From], e)
	}

	cur := start
	visited := map[SkillFWSkillKey]bool{cur: true}

	for {
		cands := outgoing[cur]
		if len(cands) == 0 {
			break
		}
		var adopted []SkillFWReplaceEdge
		for _, e := range cands {
			if e.Family == SkillFWReplaceFamilyAgRank {
				// RANK 战斗槽位替换 original_unknown（U2）：不得授予 Final 资格。
				rec := e
				rec.Adopted = false
				trace = append(trace, rec)
				if e.Adopted {
					issues = append(issues, SkillFWNewIssue(
						SkillFWClsUnknownDeferred,
						SkillFWCodeUnknownDomain,
						SkillFWEffectKey{Skill: e.From},
						"agrank combat slot replacement is unverified (original_unknown)",
						true,
					))
				}
				continue
			}
			trace = append(trace, e)
			if e.Adopted {
				adopted = append(adopted, e)
			}
		}

		if len(adopted) == 0 {
			break
		}
		if len(adopted) > 1 {
			// 多条激活替换边会导致双授/歧义，阻断并归 legacy。
			issues = append(issues, SkillFWNewIssue(
				SkillFWClsValidation,
				SkillFWCodeReplaceCycle,
				SkillFWEffectKey{Skill: cur},
				fmt.Sprintf("ambiguous multiple adopted replace edges from %+v", cur),
				true,
			))
			return start, trace, issues
		}

		next := adopted[0].To
		issues = append(issues, SkillFWValidateSkillKey(next)...)
		if next.Level <= 0 {
			issues = append(issues, SkillFWNewIssue(
				SkillFWClsValidation,
				SkillFWCodeUnknownDomain,
				SkillFWEffectKey{Skill: next},
				"replace target skill level must be positive",
				true,
			))
		}
		if visited[next] {
			issues = append(issues, SkillFWNewIssue(
				SkillFWClsValidation,
				SkillFWCodeReplaceCycle,
				SkillFWEffectKey{Skill: next},
				fmt.Sprintf("replace chain cycle detected at %+v", next),
				true,
			))
			return start, trace, issues
		}
		visited[next] = true
		cur = next
	}

	return cur, trace, issues
}

func skillFWFreezeSkillOwnership(
	sk SkillFWSkillKey,
	rules SkillFWRuleVersion,
	defs SkillFWDefinitionSource,
	preIssues []SkillFWIssue,
) ([]SkillFWOwnershipEntry, []SkillFWIssue) {
	if len(SkillFWValidateSkillKey(sk)) > 0 || sk.Level <= 0 {
		reason := skillFWJoinIssueCodes(preIssues, string(SkillFWCodeUnknownDomain))
		return []SkillFWOwnershipEntry{{
			Effect: SkillFWEffectKey{Skill: sk, Slot: 0},
			Owner:  SkillFWOwnLegacy,
			Reason: reason,
		}}, nil
	}

	var effDecs []SkillFWEnableDecision
	var gateIssues []SkillFWIssue
	var found bool
	if fg, ok := defs.(skillFWFastGateDefSource); ok {
		var cachedIssues []SkillFWIssue
		_, effDecs, cachedIssues, found = fg.gateRegisteredEffectsReadOnly(sk, rules)
		if len(cachedIssues) > 0 {
			gateIssues = append([]SkillFWIssue(nil), cachedIssues...)
		}
	} else {
		var def SkillFWDefinition
		def, found = defs.LookupSkill(sk, rules)
		if found {
			effDecs, gateIssues = skillFWGateSkillEffects(defs, def)
		}
	}
	if !found {
		miss := SkillFWNewIssue(
			SkillFWClsValidation,
			SkillFWCodeMissingRow,
			SkillFWEffectKey{Skill: sk, Slot: 0},
			"skill definition missing for assembly",
			true,
		)
		combined := append(append([]SkillFWIssue{}, preIssues...), miss)
		return []SkillFWOwnershipEntry{{
			Effect: SkillFWEffectKey{Skill: sk, Slot: 0},
			Owner:  SkillFWOwnLegacy,
			Reason: skillFWJoinIssueCodes(combined, string(SkillFWCodeMissingRow)),
		}}, []SkillFWIssue{miss}
	}

	preBlocked := skillFWHasBlockingIssue(preIssues)
	preReason := skillFWJoinIssueCodes(preIssues, "")

	if len(effDecs) == 0 {
		return []SkillFWOwnershipEntry{{
			Effect: SkillFWEffectKey{Skill: sk, Slot: 0},
			Owner:  SkillFWOwnLegacy,
			Reason: skillFWJoinIssueCodes(append(append([]SkillFWIssue{}, preIssues...), gateIssues...), string(SkillFWCodeMissingRow)),
		}}, gateIssues
	}

	entries := make([]SkillFWOwnershipEntry, 0, len(effDecs))
	for _, dec := range effDecs {
		owner := dec.Owner
		reason := "gate_passed"
		if preBlocked {
			owner = SkillFWOwnLegacy
			reason = preReason
		} else if !dec.Enabled {
			owner = SkillFWOwnLegacy
			reason = skillFWJoinIssueCodes(dec.Issues, string(SkillFWCodeUnknownDomain))
		}
		entries = append(entries, SkillFWOwnershipEntry{
			Effect: dec.Key,
			Owner:  owner,
			Reason: reason,
		})
	}
	return entries, gateIssues
}

func skillFWGateSkillEffects(defs SkillFWDefinitionSource, def SkillFWDefinition) ([]SkillFWEnableDecision, []SkillFWIssue) {
	if egs, ok := defs.(skillFWEffectGateSource); ok {
		return egs.GateEffects(def)
	}
	skillDec, skillIssues := defs.GateSkill(def)
	effDecs, effIssues := SkillFWEnableGateEffects(def)
	mergedAll := skillFWMergeUniqueIssues(skillIssues, effIssues)
	if !skillDec.Enabled && len(skillDec.Issues) > 0 {
		for i := range effDecs {
			for _, si := range skillDec.Issues {
				if si.Key == effDecs[i].Key || si.Key.Slot == 0 && si.Key.Skill == def.Key {
					effDecs[i].Issues = skillFWMergeUniqueIssues(effDecs[i].Issues, []SkillFWIssue{si})
					if si.Blocking {
						effDecs[i].Enabled = false
						effDecs[i].Owner = SkillFWOwnLegacy
					}
				}
			}
		}
	}
	return effDecs, mergedAll
}

func skillFWJoinIssueCodes(issues []SkillFWIssue, fallback string) string {
	var codes []string
	seen := make(map[string]bool)
	for _, iss := range issues {
		if !iss.Blocking {
			continue
		}
		c := string(iss.Code)
		if !seen[c] {
			seen[c] = true
			codes = append(codes, c)
		}
	}
	if len(codes) == 0 {
		return fallback
	}
	return strings.Join(codes, ",")
}
