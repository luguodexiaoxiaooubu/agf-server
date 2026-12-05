package main

import (
	"log"

	"server/combat"
	"server/config"
)

// t5 production bootstrap: live runtime is the production backend (no global
// last-battle bridge). Gates are closed by real config evidence, not boolean
// flips: definitions compile, economy rows, actor/stage identity and push
// builders all come from production sources.

func skillFWProbeFighters() ([]*combat.CombatFighter, bool) {
	mgr := config.GetConfigManager()
	if mgr == nil {
		return nil, false
	}
	var agID int32
	var ps map[int32]*combat.CombatSkill
	for _, id := range []int32{10010001, 10010004, 10000041, 10010002} {
		if ag, ok := mgr.GetArmorGirl(id); ok && ag != nil && len(ag.SkillInfo) > 0 {
			levels := make([]int32, len(ag.SkillInfo))
			for i := range levels {
				levels[i] = 1
			}
			if m := combat.BuildAGSkills(id, levels); len(m) > 0 {
				agID = id
				ps = m
				break
			}
		}
	}
	var enemyID int32
	var es map[int32]*combat.CombatSkill
	for _, id := range []int32{20530906, 2001, 2002, 20700041} {
		if en, ok := mgr.GetEnemy(id); ok && en != nil {
			if m := combat.BuildEnemySkills(id); len(m) > 0 {
				enemyID = id
				es = m
				break
			}
		}
	}
	if agID == 0 || enemyID == 0 {
		return nil, false
	}
	p := &combat.CombatFighter{ID: agID, Side: combat.SidePlayerFor(100004), Position: 1, HP: 500, MaxHP: 500, CP: 100, BaseCP: 100, Skills: ps}
	foe := &combat.CombatFighter{ID: enemyID, Side: combat.SideEnemy, Position: 1, HP: 800, MaxHP: 800, Skills: es}
	return []*combat.CombatFighter{p, foe}, true
}

func skillFWCompileProbe(unavailableCode, emptyCode combat.SkillFWIssueCode, unavailableMsg, emptyMsg string) (combat.SkillFWCompileOutput, []combat.SkillFWIssue, bool) {
	fighters, ok := skillFWProbeFighters()
	if !ok {
		return combat.SkillFWCompileOutput{}, []combat.SkillFWIssue{
			combat.SkillFWNewIssue(combat.SkillFWClsValidation, unavailableCode, combat.SkillFWEffectKey{}, unavailableMsg, true),
		}, false
	}
	out, cost, gain, _, issues := combat.SkillFWLiveCompileFighters(fighters)
	if len(out.Defs) == 0 {
		issues = append(issues, combat.SkillFWNewIssue(combat.SkillFWClsValidation, emptyCode, combat.SkillFWEffectKey{}, emptyMsg, true))
		return out, issues, false
	}
	econ := combat.SkillFWNewLiveEconomy(cost, gain)
	for k := range cost {
		_, econIssues := econ.SkillFWEconomy(k, k.Level)
		issues = append(issues, econIssues...)
	}
	return out, issues, true
}

func SkillFWGateIssues() []combat.SkillFWIssue {
	_, issues, _ := skillFWCompileProbe(
		combat.SkillFWCodeSpecialGateFrozen,
		combat.SkillFWCodeSpecialGateFrozen,
		"production probe fighters unavailable",
		"production definitions failed to compile",
	)
	return issues
}

func SkillFWProductionRegistration() (*combat.SkillFWBridge, []combat.SkillFWIssue) {
	out, issues, ok := skillFWCompileProbe(
		combat.SkillFWCodeUnknownDomain,
		combat.SkillFWCodeUnknownDomain,
		"production probe unavailable",
		"production definitions unavailable",
	)
	if !ok {
		return nil, issues
	}
	reg := combat.NewSkillFWRegistry()
	issues = append(issues, reg.Register(out)...)
	if combat.SkillFWHasBlockingIssue(issues) {
		return nil, issues
	}
	return nil, issues
}

func SkillFWEnableProduction() (*combat.SkillFWBridge, []combat.SkillFWIssue) {
	out, issues, ok := skillFWCompileProbe(
		combat.SkillFWCodeSpecialGateFrozen,
		combat.SkillFWCodeSpecialGateFrozen,
		"production probe fighters unavailable",
		"production definitions failed to compile",
	)
	if !ok || combat.SkillFWHasBlockingIssue(issues) {
		return nil, issues
	}
	reg := combat.NewSkillFWRegistry()
	issues = append(issues, reg.Register(out)...)
	return nil, issues
}

func skillFWEnableProductionWith(gate func() []combat.SkillFWIssue, register func() (*combat.SkillFWBridge, []combat.SkillFWIssue)) (*combat.SkillFWBridge, []combat.SkillFWIssue) {
	issues := append([]combat.SkillFWIssue(nil), gate()...)
	if combat.SkillFWHasBlockingIssue(issues) {
		return nil, issues
	}
	bridge, implIssues := register()
	issues = append(issues, implIssues...)
	if combat.SkillFWHasBlockingIssue(issues) {
		return nil, issues
	}
	return bridge, issues
}

func skillfwBootstrap() bool {
	bridge, issues := SkillFWEnableProduction()
	if combat.SkillFWHasBlockingIssue(issues) {
		for _, issue := range issues {
			if issue.Blocking {
				log.Printf("[SKILLFW] production not ready: %d issues, first=%s/%s %s", len(issues), issue.Class, issue.Code, issue.Detail)
				break
			}
		}
		return false
	}
	if len(issues) != 0 {
		log.Printf("[SKILLFW] production ready with %d nonblocking issues", len(issues))
	}
	if bridge != nil {
		log.Printf("[SKILLFW] production live runtime ready (unexpected bridge present)")
	} else {
		log.Printf("[SKILLFW] production live runtime ready: registry/economy/loadout installed per battle, no global bridge")
	}
	return true
}

func SkillFWBootstrapOffline(deps combat.SkillFWBridgeDeps) (*combat.SkillFWBridge, *combat.SkillFWPortRegistry, []combat.SkillFWIssue) {
	bridge, issues := combat.SkillFWNewBridge(deps)
	if len(issues) != 0 {
		return nil, nil, issues
	}
	registry := combat.SkillFWNewPortRegistry()
	if _, bindIssues := registry.Bind(bridge.SkillFWPortBindings()); len(bindIssues) != 0 {
		return nil, nil, bindIssues
	}
	return bridge, registry, nil
}

func SkillFWBootstrapOfflineInstall(deps combat.SkillFWBridgeDeps) (*combat.SkillFWBridge, []combat.SkillFWIssue) {
	bridge, registry, issues := SkillFWBootstrapOffline(deps)
	if len(issues) != 0 {
		return nil, issues
	}
	combat.SkillFWInstallPorts(registry.Snapshot())
	combat.SkillFWRegisterBridge(bridge)
	return bridge, nil
}

func SkillFWBootstrapReset() {
	combat.SkillFWRegisterBridge(nil)
	combat.SkillFWInstallPorts(combat.SkillFWPortSnapshot{})
}
