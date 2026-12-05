package model

// SkillPlanSlot is one configured position in an automatic skill plan.
type SkillPlanSlot struct {
	SkillPos  int32 `json:"skill_pos"`             // 技能槽位 1=普攻 2=技能 3=必杀
	Condition int32 `json:"select_auto_condition"` // 释放条件 ID（0 = 无条件）
	Priority  int32 `json:"select_auto_priority"`  // 目标选择优先级 1..5（0 = 未配置）
	Index     int32 `json:"index"`                 // 释放优先级序号（升序）
	SkillID   int32 `json:"skill_id"`              // SkilloverviewData 配表 ID
}

// AutoSkillPlan stores an automatic skill plan for one form of a unit.
type AutoSkillPlan struct {
	TableID int32           `json:"table_id"` // AutoSkill.id = 战姬 TableID
	PlanID  int32           `json:"plan_id"`  // AutoSkill.index = 方案序号 1..4
	Change  int32           `json:"change"`   // 战姬变身形态（0 = 默认形态/通用）
	Use     int32           `json:"use"`      // 1 = 玩家当前启用该方案
	Name    string          `json:"name"`     // 方案自定义名（1008 改名）
	Slots   []SkillPlanSlot `json:"skill_config"`
}
