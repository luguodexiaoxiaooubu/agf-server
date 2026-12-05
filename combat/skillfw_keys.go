package combat

// SkillFW keys / namespace contract — SHARED_CONTRACTS §1, DETAILED_DESIGN §1.2 (L0 def).
//
// 文件组归属：本文件是 KeySpace / SkillKey / EffectKey / EffectPresentationRef 的
// 唯一声明位置；同包其他 skillfw_* 文件只引用，不重复声明。
// 同值不同命名空间禁合并（C1 / R-07）：裸 int32 禁止跨层传递。

// SkillFWKeySpace 显式命名空间。取值即原版表域（R-07）。
type SkillFWKeySpace string

const (
	SkillFWSpaceSkillOverview SkillFWKeySpace = "skilloverview"
	SkillFWSpaceSkillSum      SkillFWKeySpace = "skillsum"
	SkillFWSpaceSkillBranch   SkillFWKeySpace = "skillbranch"
	SkillFWSpaceSkillShow     SkillFWKeySpace = "skillshow"
	SkillFWSpaceBuffState     SkillFWKeySpace = "buffstate"
	SkillFWSpaceBuffEffect    SkillFWKeySpace = "buffeffect"
	SkillFWSpaceBuffSever     SkillFWKeySpace = "buffsever"
	SkillFWSpaceItemShow      SkillFWKeySpace = "itemshow"
	SkillFWSpaceCombatEffect  SkillFWKeySpace = "combateffect"
	SkillFWSpaceAgRank        SkillFWKeySpace = "agrank"
	SkillFWSpaceEnemy         SkillFWKeySpace = "enemy"
	SkillFWSpaceBattle        SkillFWKeySpace = "battle"
	SkillFWSpaceWave          SkillFWKeySpace = "wave"
	SkillFWSpaceSection       SkillFWKeySpace = "section"
	SkillFWSpaceSupport       SkillFWKeySpace = "support"
	SkillFWSpaceExclusiveWpn  SkillFWKeySpace = "exclusiveweapon"
)

func skillFWSpaceKnown(s SkillFWKeySpace) bool {
	switch s {
	case SkillFWSpaceSkillOverview, SkillFWSpaceSkillSum, SkillFWSpaceSkillBranch,
		SkillFWSpaceSkillShow, SkillFWSpaceBuffState, SkillFWSpaceBuffEffect,
		SkillFWSpaceBuffSever, SkillFWSpaceItemShow, SkillFWSpaceCombatEffect,
		SkillFWSpaceAgRank, SkillFWSpaceEnemy, SkillFWSpaceBattle,
		SkillFWSpaceWave, SkillFWSpaceSection, SkillFWSpaceSupport,
		SkillFWSpaceExclusiveWpn:
		return true
	}
	return false
}

// SkillFWSkillKey 技能键：空间 + 表内 ID + 等级。
type SkillFWSkillKey struct {
	Space SkillFWKeySpace
	ID    int32
	Level int32
}

// SkillFWEffectKey 定义编译产物内序号；不宣称等于原版效果条数（U1）。
type SkillFWEffectKey struct {
	Skill SkillFWSkillKey
	Slot  uint16
}

// SkillFWEffectPresentationRef 本次结果 / 演出用的效果 ID，必须带 KeySpace，禁裸 int32。
type SkillFWEffectPresentationRef struct {
	Space SkillFWKeySpace
	ID    int32
}

// SkillFWValidateSkillKey 拒绝未知命名空间与无行号引用。
// Level 越界归 asm 装配期按 R2 归一（maxLevel<=0 → 1，不借邻级），本层不裁决。
func SkillFWValidateSkillKey(k SkillFWSkillKey) []SkillFWIssue {
	if !skillFWSpaceKnown(k.Space) {
		return []SkillFWIssue{SkillFWNewIssue(SkillFWClsValidation, SkillFWCodeNamespaceMix, SkillFWEffectKey{Skill: k}, "unknown key space", true)}
	}
	if k.ID <= 0 {
		return []SkillFWIssue{SkillFWNewIssue(SkillFWClsValidation, SkillFWCodeMissingRow, SkillFWEffectKey{Skill: k}, "skill id without a row", true)}
	}
	return nil
}

// SkillFWValidateEffectPresentationRef 拒绝空间混用与非法取值。
// buffeffect 允许伪效果 -1..-4 或正数发生 ID；itemshow / combateffect 只接受正数 ID。
func SkillFWValidateEffectPresentationRef(r SkillFWEffectPresentationRef) []SkillFWIssue {
	key := SkillFWEffectKey{}
	switch r.Space {
	case SkillFWSpaceBuffEffect:
		if r.ID == 0 || r.ID < -4 {
			return []SkillFWIssue{SkillFWNewIssue(SkillFWClsValidation, SkillFWCodeNamespaceMix, key, "buffeffect id out of range", true)}
		}
		return nil
	case SkillFWSpaceItemShow, SkillFWSpaceCombatEffect:
		if r.ID <= 0 {
			return []SkillFWIssue{SkillFWNewIssue(SkillFWClsValidation, SkillFWCodeNamespaceMix, key, "presentation id must be positive", true)}
		}
		return nil
	}
	return []SkillFWIssue{SkillFWNewIssue(SkillFWClsValidation, SkillFWCodeNamespaceMix, key, "unknown presentation space", true)}
}
