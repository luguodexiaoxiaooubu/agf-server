package combat

import (
	"server/skilltext"
)

// hero-batch05 SP克拉丽丝 T351 真队列改造（与 skill_fire_extension_t351.go 同族独占）。
//
// 背景：旧 T351AfterAttackLocked 用 singleHitDamageLocked 定价 + t60Action append，
// 伤害只入队不即时落血、且每目标拆一条 action（AoE 动画被拆散）。按主控指令改成：
// 真 profile 进入 t35 队列（executeSkillWithOverrideLocked 统一执行 HP/护盾/暴击/死亡/状态），
// 主 hit 路径按 T351DamageMultiplierForSkill 挂每减益放大，追加不再手算 t60。
// extra 不得递归触发主动 afterattack：由主控在 isExtraAction 域内不调 afterattack 保证，
// 本文件 T351AfterActiveAttackLocked 自带 isExtra 熔断。

// T351ExtensionProfile 追加攻击真 profile：IsPassive=false（走主动伤害链），
// 但保留原持有技能的 OverviewID（含 302/305-310 家族区分）/ Branch / Sum / 段表，
// 总倍率 74.2%（TextRate 口径，SkillDamageMultiplier 直接消费），目标全体敌方。
func T351ExtensionProfile(holder *CombatFighter) (*CombatSkill, int32) {
	if holder == nil {
		return nil, 0
	}
	hs, ok := T351HoldsFireExtension(holder)
	if !ok {
		return nil, 0
	}
	slot, _ := h05FireExtensionSlot(holder, hs.OverviewID)
	if slot == 0 {
		return nil, 0
	}
	return &CombatSkill{
		OverviewID: hs.OverviewID, SkillLevel: hs.SkillLevel, SkillPos: 2,
		IsPassive: false, TargetAmount: -1, BoxType: 1,
		Rates: hs.Rates, TotalRate: skilltext.FireExtensionBaseRatePct() / 100.0,
		TextRateApplied: true, TextRatePct: skilltext.FireExtensionBaseRatePct(),
		SumID: hs.SumID, BranchID: hs.BranchID, CPGain: hs.CPGain,
	}, slot
}

// h05FireExtensionSlot 按 overview 定位持有槽位（与 T351HoldsFireExtension 同一持有语义）。
func h05FireExtensionSlot(holder *CombatFighter, ovID int32) (int32, *CombatSkill) {
	for _, slot := range t114SortedSlots(holder) {
		if sk := holder.Skills[slot]; sk != nil && sk.OverviewID == ovID {
			return slot, sk
		}
	}
	return 0, nil
}

// T351DamageMultiplierForSkill 主 hit 路径统一放大契约（主控在段初 eDef 快照/伤害乘区挂载）：
// 301/302/305-310 系每减益 +15%，303/304 系每减益 +20%，其余技能返回 1。
// n 取 t35DebuffCount（bsType==2 结构化口径，与 T351ExtensionRate 同源）。
func T351DamageMultiplierForSkill(sk *CombatSkill, target *CombatFighter) float64 {
	if sk == nil {
		return 1
	}
	var per float64
	switch sk.OverviewID {
	case 15019301, 15019302, 15019305, 15019306, 15019307, 15019308, 15019309, 15019310:
		per = skilltext.FireExtensionPerDebuffPct() / 100.0
	case 15019303, 15019304:
		per = 0.20
	default:
		return 1
	}
	if target == nil {
		return 1
	}
	return 1 + per*float64(t35DebuffCount(target))
}

// T351OnActive310PostAttackLocked 310 自身主动施放后：三条件成立则重置爆裂核心 + 自推 35%。
// hook 点（主控）：engine_skill.go 主动攻击结算后置（isExtraAction=false 域，T351AfterActiveAttackLocked 调用点之后）。
func (e *CombatEngine) T351OnActive310PostAttackLocked(actor *CombatFighter, sk *CombatSkill, res *SkillExecutionResult) {
	if e == nil || actor == nil || sk == nil || sk.OverviewID != t351SkillRank6 {
		return
	}
	if !e.t351TripleCondLocked(actor) {
		return
	}
	e.t351ResetBurstCoreLocked(actor, res)
}

// ---------- SP克拉丽丝 S1 15019301 ----------

const h05SPClariceS1 int32 = 15019301

// h05SPClariceDominionState〈塞壬支配〉载体：BuffstateData 50193320（bsType=0、bsInfluence=5110、
// buffItemShow=50193320、bsIcon=debuff_death；I18n Itemshow_name_50193320 / buffstate_text_50193320
// = 「塞壬支配」）。同一行同时是 15019304 的 Desc2 第三项。
const h05SPClariceDominionState int32 = 50193320

// H05SPClariceSuppressAssist S1 不触发援助攻击（原文"不会触发援助攻击"）。
// hook 点（主控）：engine_skill.go 援助分支（t125SuppressAssist 同一条件位）。
func H05SPClariceSuppressAssist(sk *CombatSkill) bool {
	return sk != nil && sk.OverviewID == h05SPClariceS1
}

// H05SPClariceS1DowntimeLocked S1：攻击后若目标生命比例低于 70%，额外进行一次宕机判定。
// 概率与本级基础判定同值，持续 1 回合；本段不解除宕机由 T351KeepsDowntime 保证。
// hook 点（主控）：engine_skill.go 15019301 伤害落定之后（目标存活时）。
func (e *CombatEngine) H05SPClariceS1DowntimeLocked(actor, target *CombatFighter, level int32) bool {
	if e == nil || actor == nil || target == nil || target.IsDead {
		return false
	}
	maxHP := target.EffectiveMaxHP()
	if maxHP <= 0 || target.HP*10 >= maxHP*7 {
		return false
	}
	p, ok := skilltext.H05SPClariceS1DowntimeProb(level)
	if !ok {
		return false
	}
	return e.T351ApplyStateLocked(actor, target, t351StateDown, p, false)
}

// ---------- 3 技能科技 3 / 支配体变体 15019304（t19） ----------

// H05SPClariceS3PayloadOwns 15019304 的 Desc2 中〈塞壬支配〉由本文件完整句条件落点，
// 通用通道必须跳过该项：原文有「目标处于眩晕状态且处于 3 个或以上减益状态时」前置条件，
// 通用循环会无条件落子（且 5110 属无 Mods 语义状态，本会被「主动BUFF缺口」跳过）。
// 其余 Desc2 项（宕机 50999601）条件与原文一致，继续走通用通道。
func H05SPClariceS3PayloadOwns(ovID, itemShow int32) bool {
	return ovID == t351BurstCoreRank && itemShow == h05SPClariceDominionState
}

// H05SPClariceDominionLocked 15019304「目标处于眩晕状态且处于 3 个或以上减益状态时，
// 无视抗性、无视免疫状态对目标造成〈塞壬支配〉」（I18n_1:31398-31403，六级同句）。
//
// 口径：
//   - 眩晕按 bsInfluence==5102 判定（宕机 5101 不算：原文两条分别是「处于宕机」与「处于眩晕」，
//     只有后者带支配句）；
//   - 减益数按 t35DebuffCount（bsType==2 结构化口径，与 303/304 的每减益增伤同源）；
//   - 「无视抗性」= 跳过 t68FixedResistBlocks + debuffResisted（ignoreResist=true）；
//   - 「无视免疫状态」：50193320 的 BuffstateData 行为 bsType=0、bsInfluence=5110，
//     不在 applyBuffLocked 免疫门拦截集合（Type 2/4 与控制类）内，故现有门本就不拦；
//     该结论由变体用例（目标持〈免疫〉仍落子）实测确认，不额外加未使用的绕过开关。
//
// 持续：原文未写该状态的持续回合（Desc2 亦无持续句），沿用通用 Desc2 解析值；
// 消费：依据 I18nData_Xls.lua:11693 Itemshow_description_50193320（「强制目标立即退场」）与
// BuffstateData 50193320（bsInfluence=5110, bsIcon=debuff_death），施加成功时由 spClariceForceExitLocked
// 执行强制立即退场；未证实边界（IsBoss /〈不屈〉/〈急救〉是否豁免 5110）如实记为未知。
func (e *CombatEngine) H05SPClariceDominionLocked(actor *CombatFighter, targets []*CombatFighter, ovID, level int32) int {
	if e == nil || actor == nil || ovID != t351BurstCoreRank || level < 1 || level > 6 {
		return 0
	}
	stateID, ok := h05SpecStateID(ovID, level, h05SPClariceDominionState)
	if !ok {
		return 0
	}
	dur := int32(1)
	for _, sp := range ActiveBuffSpecsForSkill(ovID, level) {
		if sp.ItemShowID == h05SPClariceDominionState && sp.Duration > 0 {
			dur = sp.Duration
			break
		}
	}
	n := 0
	for _, t := range targets {
		if t == nil || t.IsDead {
			continue
		}
		if !h05HasStun(t) || t35DebuffCount(t) < 3 {
			continue
		}
		if e.h05ApplyStateLocked(actor, t, stateID, 100, dur, true) {
			e.spClariceForceExitLocked(t)
			n++
		}
	}
	return n
}
