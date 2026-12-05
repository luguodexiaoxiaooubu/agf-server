package config

// t141 敌人/BOSS 原文明示主伤害倍率通道。
//
// 背景（旧批次事实，不是原版规则）：
//   - t34/B14b（config/skill.go applyTextDamageRate）把文案倍率接管范围定为
//     「非被动、skillPos 1..3、玩家家族、非确凿敌方专属」。注释的原话是
//     「敌方家族与敌方专属仍由下面两道闸门拦下（策略 D：仅玩家）」——这是**旧实现范围**。
//   - 用户已明确本任务包含敌人/BOSS：原版敌人技能同样按配表文案结算，不因旧范围继续
//     默认槽位 1.0/1.5/2.2。
//
// 本通道只服务**确凿敌人**（config.skill.go enemySkillSets 的 exclusive 集合：出现在
// EnemyData.admissionSkill 且不出现在任何 ArmorgirlData.skillInfo）：
//   - 共享 id（15004101 / 15500023 等玩家与敌方都用的）不在此列，按玩家通道既有口径走，
//     避免同一 id 两套倍率；
//   - 解析仍用 skilltext.DefaultTable().Lookup（t261 同一套严格锚点与语义拒绝集），
//     无原文/多形态/混合基准/条件不清/后句唯一锚点等一律 fail-open，**不扩大**接受面；
//   - 允许用环境变量 AGF_ENEMY_PRIMARY=0/false/off/disabled 一键回滚到旧槽位倍率。
//
// 等级来源：combat.BuildEnemySkills 用 EnemyAdmissionSkillLevel(=1) 解析
// （combat/skills.go:195-207 的既有实现）。本通道不改等级来源，只改「拿到原文后是否
// 用它替换槽位倍率」这一件事；ResolveSkill 的 level 参数由调用方决定。
//
// 未覆盖（明确保留，不冒充已恢复）：
//   - 首句无「造成 N% 攻击力」锚点的（后句唯一锚点族归 t131）；
//   - 混合基准（攻击力+X% 目标最大生命值等，归 t103）；
//   - 事件/触发语义（回合开始、击杀、受击等，归 t114）；
//   - 具名技能改写（归 t139）；
//   - 多形态（攻城/特种、形态链）与分段不明（归 t179 分流通道）。

import (
	"os"
	"strings"

	"server/skilltext"
)

// EnemyPrimaryNoteDisabledByEnv 是 AGF_ENEMY_PRIMARY 关闭时写入 EnemyPrimaryNote 的原因码。
const EnemyPrimaryNoteDisabledByEnv = "disabled_by_env"

// EnemyPrimaryEnabled 运行期回滚开关：未设置或 true/1/on/enabled 时为开启。
func EnemyPrimaryEnabled() bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv("AGF_ENEMY_PRIMARY")))
	switch v {
	case "0", "false", "off", "no", "disabled":
		return false
	}
	return true
}

func (m *ConfigManager) applyEnemyPrimaryRateLocked(rs *ResolvedSkill) {
	if rs == nil || m == nil {
		return
	}
	if !EnemyPrimaryEnabled() {
		rs.EnemyPrimaryNote = EnemyPrimaryNoteDisabledByEnv
		return
	}
	if rs.TextRateApplied {
		rs.EnemyPrimaryNote = "player_channel_applied"
		return
	}
	if rs.IsPassive || rs.SkillPos < 1 || rs.SkillPos > 3 {
		rs.EnemyPrimaryNote = "slot_out_of_batch"
		return
	}
	if !m.isEnemyExclusiveSkillLocked(rs.OverviewID) {
		rs.EnemyPrimaryNote = "owner_not_enemy"
		return
	}
	pct, reason := skilltext.DefaultTable().Lookup(rs.OverviewID, rs.SkillLevel)
	if reason != "" {
		rs.EnemyPrimaryNote = reason
		return
	}
	if pct <= 0 {
		rs.EnemyPrimaryNote = "non_positive_pct"
		return
	}
	rs.EnemyPrimaryApplied = true
	rs.EnemyPrimaryPct = pct
	rs.TotalRate = pct / 100.0
}
