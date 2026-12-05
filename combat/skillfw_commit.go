package combat

import (
	"fmt"
	"strings"
)

// SkillFW commit gate — CastCommit 唯一费用提交点（R-01 / R-03）。
//
// 同一 CastID 只提交一次：同载荷重调返回已存结果，不重复扣费；不同载荷
// 返回 idem_key_payload_mismatch 阻塞错误，原账保留。CastCommit 内出现
// effect 侧 CPGain 线直接拒绝（SkillFWValidateCastCommit）。费用行按原序
// 逐行落地，不按种类重排（R-17 在 L4 的含义是单操作内部不变量，本门按
// 提交原序执行即满足）。
//
// 费用行 Source 约定（本实现口径，非原版规则）：
//   - CP / HP / ActionMark / SupportEnergy / RuleSpecific：Source 自由文本；
//   - CD：Source 必须为 "cd:<slot>"，<slot> 为技能槽位，落实到该槽 CurrentCD。
// 金额一律为非负量级；负金额视为结构错误，整单不应用、不落账。

// skillFWCommitLinesEqual 比较两次提交的费用载荷是否完全一致。
func skillFWCommitLinesEqual(a, b []SkillFWCommitLine) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Kind != b[i].Kind || a[i].Amount != b[i].Amount || a[i].Source != b[i].Source {
			return false
		}
	}
	return true
}

// skillFWParseCDSlot 解析 "cd:<slot>"。ok 为 false 表示 Source 不合约定。
func skillFWParseCDSlot(source string) (slot int32, ok bool) {
	if !strings.HasPrefix(source, "cd:") {
		return 0, false
	}
	var v int
	if _, err := fmt.Sscanf(source, "cd:%d", &v); err != nil || v < 0 {
		return 0, false
	}
	return int32(v), true
}

// CommitCast 实现 SkillFWStateWriter.CommitCast。
func (b *SkillFWBattleState) CommitCast(commit SkillFWCastCommit) (SkillFWCommitOutcome, []SkillFWIssue) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if issues := SkillFWValidateCastCommit(commit); len(issues) != 0 {
		return SkillFWCommitOutcome{CastID: commit.CastID}, issues
	}
	if rec, dup := b.commits[commit.CastID]; dup {
		if skillFWCommitLinesEqual(rec.Commit.Lines, commit.Lines) {
			return rec.Outcome, nil
		}
		return SkillFWCommitOutcome{CastID: commit.CastID}, []SkillFWIssue{
			SkillFWNewIssue(SkillFWClsValidation, SkillFWCodeIdemKeyMismatch, SkillFWEffectKey{}, "same cast with different commit payload", true),
		}
	}
	for _, l := range commit.Lines {
		if l.Amount < 0 {
			return SkillFWCommitOutcome{CastID: commit.CastID}, []SkillFWIssue{
				SkillFWNewIssue(SkillFWClsValidation, SkillFWCodeUnknownDomain, SkillFWEffectKey{}, "commit line with negative amount", true),
			}
		}
		if l.Kind == SkillFWCommitCD {
			if _, ok := skillFWParseCDSlot(l.Source); !ok {
				return SkillFWCommitOutcome{CastID: commit.CastID}, []SkillFWIssue{
					SkillFWNewIssue(SkillFWClsValidation, SkillFWCodeUnknownDomain, SkillFWEffectKey{}, "cd commit line without cd:<slot> source", true),
				}
			}
		}
	}

	actor, bound := b.castActors[commit.CastID]
	if !bound {
		out := SkillFWCommitOutcome{CastID: commit.CastID, Applied: true, AppliedAt: "ledger-only:no-actor-binding"}
		b.commits[commit.CastID] = skillFWCommitRecord{Commit: commit, Outcome: out}
		return out, nil
	}
	u, ok := b.units[actor]
	if !ok {
		return SkillFWCommitOutcome{CastID: commit.CastID}, []SkillFWIssue{
			SkillFWNewIssue(SkillFWClsValidation, SkillFWCodeMissingRow, SkillFWEffectKey{}, "commit actor not in battle", true),
		}
	}

	for _, l := range commit.Lines {
		switch l.Kind {
		case SkillFWCommitCP:
			u.CP -= l.Amount
			if u.CP < 0 {
				u.CP = 0
			}
		case SkillFWCommitHP:
			u.HP -= l.Amount
			if u.HP <= 0 {
				u.HP = 0
				b.skillFWKillLocked(u, false, true, SkillFWEffectKey{})
			}
		case SkillFWCommitCD:
			slot, _ := skillFWParseCDSlot(l.Source)
			u.SkillCD[slot] = l.Amount
		case SkillFWCommitActionMark:
			u.ActedThisRound = true
		case SkillFWCommitSupportEnergy:
			b.supportEnergy -= l.Amount
			if b.supportEnergy < 0 {
				b.supportEnergy = 0
			}
		case SkillFWCommitRuleSpecific:
			// 规则特定费只落账，不解释数值语义。
		}
	}
	out := SkillFWCommitOutcome{CastID: commit.CastID, Applied: true, AppliedAt: "battle-state"}
	b.commits[commit.CastID] = skillFWCommitRecord{Commit: commit, Outcome: out}
	return out, nil
}
