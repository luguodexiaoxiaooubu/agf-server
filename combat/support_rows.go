package combat

// t15：支援技能行的**消费点登记表**（SupportagData 31 行 → 28 个唯一 overviewID）。
//
// 为什么需要它：旧实现只按 note 后缀消费部分行（浮空组只取 note 恰好以「_攻击」结尾
// 的那行，见 config.SupportFloatingAttackSkill），其余行既无消费点、也无任何地方
// 记录「为什么不消费」——于是「16 行无消费点」既不能算已修、也不能算缺口。
// 本表把**每一条 SupportagData 行**映射到「消费点」或「登记原因」，由
// TestFullSkillActors 静态断言全覆盖（配表新增行而未登记会让测试失败）。
//
// 数值口径（t5 C7/C8 裁决，必须原样遵守）：
//   - 火力支援的**伤害数值**来自 support_ops.go 的 TODO-DEVICE-CALIB 假设系数
//     （0.60/0.08/0.35）。配表侧 SupportagData / SupportfirepoweragData 均无伤害
//     系数列，技能文案只有「根据我方全体攻击力的总合及目标的最大生命值计算伤害」，
//     没有百分比 ⇒ **无原版数值来源**，不得据本表反推、也不得编造替代公式。
//     本表登记的"已消费"仅指该行的 skillid/sumid/branch 进 wire 与演出身份。
//   - type3（设备型支援）服务端无战斗 stage 通道（t250 只实现 type1/type2）⇒ 登记未消费。
//   - 离场演出行（15700103/15700104 等，非 SupportagData 主键）在客户端
//     CombatSupportBase.lua:99-137 置 Active=false，且设备版 Lua 未取得（U6）
//     ⇒ 按 t5 C8 走"登记"分支，不接入。

// SupportRowDisposition 描述一条支援行的处置方式。
type SupportRowDisposition struct {
	// OverviewID 是 SupportagData.overviewID。
	OverviewID int32
	// Kind 是 supportType：1 火力 / 2 浮空 / 3 设备。
	Kind int32
	// Note 是 SupportagData.note 原文。
	Note string
	// Consumed 为 true 表示服务端有明确消费点。
	Consumed bool
	// ConsumedBy 是消费点，或未消费的具体原因（不得写空）。
	ConsumedBy string
}

// supportRowRegistry 是「支援行 → 处置」的唯一登记处（31 行 SupportagData → 28 个 overviewID）。
var supportRowRegistry = []SupportRowDisposition{
	// ——— supportType=1 火力（15 个 overviewID）———
	{15600199, 1, "重装兔梅尔", true, "support_ops.go:buildSupportFirepowerBagLocked（skillid 身份；伤害数值无配表来源 TODO-DEVICE-CALIB）"},
	{15600299, 1, "红爪莱德", true, "support_ops.go:buildSupportFirepowerBagLocked（同上）"},
	{15600399, 1, "武装巨人提诺诺 / 女王蜂（21000003、21000004 同 overview）", true, "support_ops.go:buildSupportFirepowerBagLocked + applySupportTinono399SpeedDownLocked（无视抗性速度下降 1 回合）"},
	{15600181, 1, "肉鸽支援战姬-梅尔基础技能", true, "support_ops.go:supportStrikeStageLocked + applySupportRogueFirepowerEffectsLocked（30%穿防/60%攻/全队必杀CD-1）"},
	{15600182, 1, "肉鸽支援战姬-梅尔强化1型", true, "support_ops.go:supportStrikeStageLocked + applySupportRogueFirepowerEffectsLocked（必杀CD-2，强化攻击再-1）"},
	{15600183, 1, "肉鸽支援战姬-梅尔强化2型", true, "support_ops.go:supportStrikeStageLocked + applySupportRogueFirepowerEffectsLocked + ConsumeSupportNextSkillDmgBonusLocked（CD-1+下非普攻+50%/+100%，主控待接engine_skill钩子）"},
	{15600184, 1, "肉鸽支援战姬-梅尔强化3型", true, "support_ops.go:supportStrikeStageLocked + applySupportRogueFirepowerEffectsLocked + TriggerSupportNextSkillPostLocked（CD-1+下非普攻后清1减益回10%血，主控待接engine_skill钩子）"},
	{15600281, 1, "肉鸽支援战姬-红爪基础技能", true, "support_ops.go:supportStrikeStageLocked + applySupportRogueFirepowerEffectsLocked（120%攻+全体状态命中上升2t）"},
	{15600282, 1, "肉鸽支援战姬-红爪强化1型", true, "support_ops.go:supportStrikeStageLocked + applySupportRogueFirepowerEffectsLocked（+攻击力上升2t）"},
	{15600283, 1, "肉鸽支援战姬-红爪强化2型", true, "support_ops.go:supportStrikeStageLocked + applySupportRogueFirepowerEffectsLocked（最高攻盟友挂烧伤1t/烧伤重置2t）"},
	{15600284, 1, "肉鸽支援战姬-红爪强化3型", true, "support_ops.go:supportStrikeStageLocked + applySupportRogueFirepowerEffectsLocked（最高攻盟友挂电击2t/电击感染额外电击2t）"},
	{15600381, 1, "肉鸽支援战姬-提诺诺基础技能", true, "support_ops.go:supportStrikeStageLocked + applySupportRogueFirepowerEffectsLocked（80%攻+全体回30%maxHP）"},
	{15600382, 1, "肉鸽支援战姬-提诺诺强化1型", true, "support_ops.go:supportStrikeStageLocked + applySupportRogueFirepowerEffectsLocked（80%攻+全体回45%maxHP）"},
	{15600383, 1, "肉鸽支援战姬-提诺诺强化2型", true, "support_ops.go:supportStrikeStageLocked + applySupportRogueFirepowerEffectsLocked（清1减益+回30%maxHP）"},
	{15600384, 1, "肉鸽支援战姬-提诺诺强化3型", true, "support_ops.go:supportStrikeStageLocked + applySupportRogueFirepowerEffectsLocked（回20%maxHP+1次限次无敌）"},

	// ——— supportType=2 浮空（10 个 overviewID）———
	{15700101, 2, "猎犬蕾拉（入场行；周期攻击行 = 同组 note=_攻击 的 15700102）", true, "support_ops.go:applySupportAuraLocked（supportAuraStates 22000011/22000012）+ floatingStrikeStageLocked"},
	{15700201, 2, "沉默鸦瑞文 / 航空母舰（入场行；周期攻击行 = 15700202）", true, "support_ops.go:applySupportAuraLocked（22000021/22000022）+ floatingStrikeStageLocked"},
	{15700181, 2, "肉鸽支援战姬-蕾拉基础技能", true, "floatingStrikeStageLocked（同组 note=_攻击 行负责周期攻击）"},
	{15700182, 2, "肉鸽支援战姬-蕾拉强化1型", true, "floatingStrikeStageLocked（同上）"},
	{15700183, 2, "肉鸽支援战姬-蕾拉强化2型", true, "floatingStrikeStageLocked（同上）"},
	{15700184, 2, "肉鸽支援战姬-蕾拉强化3型", true, "floatingStrikeStageLocked（同上）"},
	{15700281, 2, "肉鸽支援战姬-瑞文基础技能", true, "floatingStrikeStageLocked（同上）"},
	{15700282, 2, "肉鸽支援战姬-瑞文强化1型", true, "floatingStrikeStageLocked（同上）"},
	{15700283, 2, "肉鸽支援战姬-瑞文强化2型", true, "floatingStrikeStageLocked（同上）"},
	{15700284, 2, "肉鸽支援战姬-瑞文强化3型", true, "floatingStrikeStageLocked（同上）"},

	// ——— supportType=3 设备（3 个 overviewID）———
	{15500101, 3, "应急立场守望者（SupportassistagData.enterSkillovID）", true, "support_ops.go:armSupportGuardLocked + buildSupportEffectStageLocked + supportDamageImmuneLocked + supportImmunityLocked（1 回合无敌+免疫）"},
	{15500201, 3, "防护立场护卫者", true, "support_ops.go:armSupportGuardLocked + buildSupportEffectStageLocked + supportDamageImmuneLocked（2 回合无敌）"},
	{15500301, 3, "免疫立场免疫者 / 丝线蜘蛛（23000003、23000004 同 overview）", true, "support_ops.go:armSupportGuardLocked + buildSupportEffectStageLocked + supportImmunityLocked（2 回合免疫）"},
}

// SupportRowDispositions 返回登记表副本（只读用途，避免调用方改动包级状态）。
func SupportRowDispositions() []SupportRowDisposition {
	out := make([]SupportRowDisposition, len(supportRowRegistry))
	copy(out, supportRowRegistry)
	return out
}

// SupportRowRegistered 判断某个 overviewID 是否已在登记表里（消费或登记原因）。
func SupportRowRegistered(overviewID int32) bool {
	for _, d := range supportRowRegistry {
		if d.OverviewID == overviewID {
			return true
		}
	}
	return false
}

// SupportRowsUnconsumed 返回已登记但无消费点的 overviewID（供账本与测试核对）。
func SupportRowsUnconsumed() []int32 {
	var out []int32
	for _, d := range supportRowRegistry {
		if !d.Consumed {
			out = append(out, d.OverviewID)
		}
	}
	return out
}
