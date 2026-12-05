package combat

import "fmt"

// SkillFW fatal kernel — 唯一致命结算入口（R-11 / Q-07）。
//
// 所有致死路径（直接命中、DOT/HOT、HP 自耗代价）都经本文件收口：先护盾
// 吸收（delta 侧，见 skillfw_delta.go），HP 归零后只由 skillFWKillLocked
// 裁决一次。单次跃迁锁保证同一单位一次倒下只记一次击杀、多跳 DOT 第二
// 跳在预检即跳过，绝不双计、绝不双发死亡事件。
//
// 不屈（5004）/ 急救（5002）/ 核心破坏阻复活：锚定当前实现
// buff_tick.go / kill_count_t12.go 的已证行为（5004 保 buff 不移除、5002
// 按 MaxHP 30% 下限 1 拉起并消耗、核心破坏先于急救落位即阻断），不是新编
// 原版值；具名致命预防链等其余原文特例未证，显式不实现。

const (
	// skillFWStatusUnyielding 通用不屈态（当前实现 bsInfluence 5004）。
	skillFWStatusUnyielding = int32(5004)
	// skillFWStatusEmergency 通用急救态（当前实现 bsInfluence 5002）。
	skillFWStatusEmergency = int32(5002)
)

// skillFWFindStatusLocked 按 StateID 取挂身态下标。调用方须已持锁。
func skillFWFindStatusLocked(u *SkillFWUnitState, stateID int32) int {
	for i, s := range u.Statuses {
		if s != nil && s.StateID == stateID {
			return i
		}
	}
	return -1
}

// skillFWKillLocked 执行一次致命裁决。调用方须已持锁，且单位 HP 已归零。
// 已死亡单位直接返回，不重计数、不追加事件（防双致命）。
func (b *SkillFWBattleState) skillFWKillLocked(u *SkillFWUnitState, coreBreak bool, reportDead bool, source SkillFWEffectKey) SkillFWFatalOutcome {
	if u.IsDead {
		return SkillFWFatalOutcome{WasAlive: false, StillDead: true}
	}
	pre := b.skillFWNextSnapLocked()
	u.HP = 0
	u.IsDead = true
	b.enemyKills++
	if u.IsBoss {
		b.bossKills++
	}
	if coreBreak {
		u.CoreBroken = true
	}
	out := SkillFWFatalOutcome{WasAlive: true, CountedKill: true, StillDead: true}
	if skillFWFindStatusLocked(u, skillFWStatusUnyielding) >= 0 {
		u.HP = 1
		u.IsDead = false
		out.Prevented = true
		out.StillDead = false
	} else if !u.CoreBroken {
		if idx := skillFWFindStatusLocked(u, skillFWStatusEmergency); idx >= 0 {
			reviveHP := u.MaxHP * 30 / 100
			if reviveHP < 1 {
				reviveHP = 1
			}
			u.HP = reviveHP
			u.IsDead = false
			u.Statuses = append(append([]*SkillFWStatusInstance{}, u.Statuses[:idx]...), u.Statuses[idx+1:]...)
			b.skillFWSyncShieldLocked(u)
			out.Revived = true
			out.StillDead = false
		}
	}
	if !u.IsDead {
		b.enemyKills--
		if u.IsBoss {
			b.bossKills--
		}
		if b.enemyKills < 0 {
			b.enemyKills = 0
		}
		if b.bossKills < 0 {
			b.bossKills = 0
		}
		out.CountedKill = false
		out.RolledBackKill = true
		return out
	}
	out.EmitDeathEvent = reportDead
	if reportDead {
		post := b.skillFWNextSnapLocked()
		b.eventSeq++
		b.events = append(b.events, SkillFWEventRecord{
			Seq:           b.eventSeq,
			Source:        source,
			PrimaryTarget: u.Ref,
			CurrentTarget: u.Ref,
			PreRef:        pre,
			PostRef:       post,
			CausalKey:     fmt.Sprintf("fatal:%d", b.eventSeq),
			ExecutorID:    "state",
		})
	}
	return out
}

// ResolveFatal 实现 SkillFWStateWriter.ResolveFatal。
// Origin 非法或目标不在场时 fail-closed：不改任何状态，返回零值结果。
func (b *SkillFWBattleState) ResolveFatal(in SkillFWFatalInput) SkillFWFatalOutcome {
	b.mu.Lock()
	defer b.mu.Unlock()
	if issues := SkillFWValidateOriginRef(in.Origin); len(issues) != 0 {
		return SkillFWFatalOutcome{}
	}
	u, ok := b.units[in.Target]
	if !ok {
		return SkillFWFatalOutcome{}
	}
	if u.IsDead {
		return SkillFWFatalOutcome{WasAlive: false, StillDead: true}
	}
	if u.HP > 0 {
		return SkillFWFatalOutcome{WasAlive: true, StillDead: false}
	}
	return b.skillFWKillLocked(u, in.CoreBreak, in.ReportDeadUnit, in.Source)
}

// SkillFWRevive 战后 / 技能级复活独立入口（尸体拉起，不走致命回滚，击杀
// 统计保留）。复用原 ref（Gen 不变），要求目标已死亡且未被核心破坏。
func (b *SkillFWBattleState) SkillFWRevive(target SkillFWActorRef, hp int32) (bool, []SkillFWIssue) {
	b.mu.Lock()
	defer b.mu.Unlock()
	u, ok := b.units[target]
	if !ok {
		return false, []SkillFWIssue{
			SkillFWNewIssue(SkillFWClsValidation, SkillFWCodeMissingRow, SkillFWEffectKey{}, "revive target not in battle", true),
		}
	}
	if !u.IsDead {
		return false, []SkillFWIssue{
			SkillFWNewIssue(SkillFWClsExecutionRefuse, SkillFWCodeInvocationAborted, SkillFWEffectKey{}, "revive on living unit", true),
		}
	}
	if u.CoreBroken {
		return false, []SkillFWIssue{
			SkillFWNewIssue(SkillFWClsExecutionRefuse, SkillFWCodeInvocationAborted, SkillFWEffectKey{}, "revive blocked by core break", true),
		}
	}
	if hp < 1 {
		return false, []SkillFWIssue{
			SkillFWNewIssue(SkillFWClsValidation, SkillFWCodeUnknownDomain, SkillFWEffectKey{}, "revive with non-positive hp", true),
		}
	}
	if hp > u.MaxHP {
		hp = u.MaxHP
	}
	pre := b.skillFWNextSnapLocked()
	u.HP = hp
	u.IsDead = false
	post := b.skillFWNextSnapLocked()
	b.eventSeq++
	b.events = append(b.events, SkillFWEventRecord{
		Seq:           b.eventSeq,
		PrimaryTarget: u.Ref,
		CurrentTarget: u.Ref,
		PreRef:        pre,
		PostRef:       post,
		CausalKey:     fmt.Sprintf("revive:%d", b.eventSeq),
		ExecutorID:    "state",
	})
	return true, nil
}
