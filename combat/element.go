package combat

import "server/config"

// B10-0 / t21: 元素关系与 BULLSEYEENUM 骨架。
//
// 本文件提供 DmgType 常量、元素克制开关与偏斜/重击纯函数；偏斜与必闪均通过 DmgType=2 (DmgTypeDodge)
// 上线缆，由服务端内部 TargetHit.Dodged / IsDodged() 区分。
const (
	DmgTypeOrdinary int32 = 1
	DmgTypeDodge    int32 = 2
	DmgTypeCrit     int32 = 3
	DmgTypeThump    int32 = 4
)

// featureElementBeats 是元素克制运行期总开关（t36 起默认 **开启**）。
//
// 为什么默认开：原版客户端 HelpData 100101/100102 逐字给出三属性环与克制效果
// （优势 +10% 伤害/+15% 暴击率；劣势 50% 偏斜、−25% 伤害、不附加效果），
// 且有 4 条战斗条件（15006030/15006094「技能偏斜时」、15006182「技能未偏斜时」、
// 15192604「技能目标有克制的敌人」）与属性减伤三族（20/21/22）背书 ⇒ 原版是开着的。
// t21 的 `false` 只是「未接线骨架」占位，不是原版依据（t33 已核）。
//
// 保留变量是为了留一个**运维 kill switch**（SetFeatureElementBeatsForTest 只在测试里翻转），
// 生产代码不得在非测试路径关闭它。
var featureElementBeats = true

// SetFeatureElementBeatsForTest 只用于测试翻转开关，返回恢复函数。
// 生产代码不得调用，也不得据此启用伤害逻辑。
func SetFeatureElementBeatsForTest(enabled bool) func() {
	old := featureElementBeats
	featureElementBeats = enabled
	return func() { featureElementBeats = old }
}

// ElementBeats 返回元素克制关系：1 -> 2 -> 3 -> 1。
// 克制返回 1，被克返回 -1，同属性/非法值返回 0。绝不产生倍率或概率。
func ElementBeats(atkElement, defElement int32) int {
	beats := map[int32]int32{1: 2, 2: 3, 3: 1}
	next, ok := beats[atkElement]
	if !ok || next != defElement {
		if prev, reverseOK := beats[defElement]; reverseOK && prev == atkElement {
			return -1
		}
		return 0
	}
	return 1
}

// FeatureElementBeatsEnabledForTest 暴露默认关闭状态，供测试断言。
// 生产代码不得用它启用战斗逻辑。
func FeatureElementBeatsEnabledForTest() bool { return featureElementBeats }

// buffStateInfluenceUnweakness 是「无懈」（influence 5009）的语义键。文案逐字：
// BuffstateData 50999032 / 50999059 / 50102823 → ItemshowData_Xls_1 50999508
// 「不受属性克制影响」。t26/B-3 只用它抑制「克制关系」本身，不产生任何倍率，
// 也不构成免伤：生产伤害链在元素克制未开张（featureElementBeats=false）时对它无感。
const buffStateInfluenceUnweakness int32 = 5009

// fighterIgnoresElementBeats 判断单位是否处于「无懈」（influence 5009）状态。
// 只读 Buffs + 配表，无锁、无副作用；nil/死亡/未知配表行一律 false。
func fighterIgnoresElementBeats(f *CombatFighter) bool {
	if f == nil || f.IsDead {
		return false
	}
	mgr := config.GetConfigManager()
	if mgr == nil {
		return false
	}
	for _, b := range f.Buffs {
		if b == nil {
			continue
		}
		cfg, ok := mgr.GetBuffState(b.StateID)
		if !ok || cfg == nil {
			continue
		}
		if cfg.Influence == buffStateInfluenceUnweakness {
			return true
		}
	}
	return false
}

// ElementBeatsFor 在 ElementBeats 之上叠加「无懈」抑制：防御方持有 influence 5009
// 时克制关系视为 0（既不被克制也不克制），其余情况与 ElementBeats 完全一致。
// 它刻意只返回 -1/0/1（关系），不返回倍率——倍率属未取证未知项，禁止在此臆造。
func ElementBeatsFor(atk, def *CombatFighter, atkElement, defElement int32) int {
	if fighterIgnoresElementBeats(def) {
		return 0
	}
	_ = atk
	return ElementBeats(atkElement, defElement)
}

// ---- t36：克制/偏斜的真实接入点（数值来自客户端 HelpData 100102 逐字） ----
//
// 「当使用优势属性进行攻击时，攻击所产生的伤害量将提升10%，暴击率提升15%。」
// 「当使用劣势属性进行攻击时敌方将会有50%的几率偏斜该次攻击。偏斜造成的伤害降低25%，
//
//	且攻击所携带的效果将无法附加，战斗中造成偏斜的伤害将以灰色数字体现在外显数字当中。」
//
// 灰字表现依据设备 Lua（CombatRoleUIBase.lua:526-532 & mt.lua:409-411）：客户端 `DmgType == 2`
// 使用 `DODGEHEAD = 'pic_zd_resistance0'` 灰色数字图集；因此偏斜下发 `DmgType = DmgTypeDodge (2)`
// 且 `FinalValue > 0`，并在服务端内部通过 `TargetHit.Dodged = false` 与 0 伤必闪（`Dodged = true`）拆耦。
const (
	// ElementAdvantageDamagePermille 优势方伤害乘区：×1.10（千分比 1100）。
	ElementAdvantageDamagePermille int32 = 1100
	// ElementAdvantageCritBasisPoints 优势方暴击率加成：+1500 万分比（+15%）。
	ElementAdvantageCritBasisPoints int32 = 1500
	// ElementDeflectChancePercent 劣势方被偏斜概率：50%。
	ElementDeflectChancePercent int32 = 50
	// ElementDeflectDamagePermille 偏斜后伤害乘区：×0.75（即 −25%）。
	ElementDeflectDamagePermille int32 = 750
)

// elementRelationFor 返回本次攻击的属性关系：1 克制、-1 被克、0 无关。
// 组成：总开关 + ElementBeatsFor（其中已叠加「防御方持 5009 无懈 → 关系归零」）。
// 任一单位缺 element（0/非法值）时返回 0 —— 序章试用队与无 element 的敌人不受影响。
func elementRelationFor(actor, target *CombatFighter) int {
	if !featureElementBeats || actor == nil || target == nil {
		return 0
	}
	// t320 保留防御方判定；15014002/15014004 原句「不受克制关系影响」
	// 未限定攻防，双方持有且已启用该被动时关系归零，其余沿用旧路径。
	if t320IgnoresElementCounter(target) ||
		skillAllPart04IgnoresElementCounter(actor) || skillAllPart04IgnoresElementCounter(target) ||
		enemyPassiveIgnoresElementCounter(actor) || enemyPassiveIgnoresElementCounter(target) ||
		superCatIgnoresElementCounter(actor, target) {
		return 0
	}
	return ElementBeatsFor(actor, target, actor.Element, target.Element)
}

// elementAdvantageMultiplier 优势方伤害乘区（1.10）；elementDeflectMultiplier 偏斜伤害乘区（0.75）。
func elementAdvantageMultiplier() float64 {
	return float64(ElementAdvantageDamagePermille) / 1000.0
}

func elementDeflectMultiplier() float64 {
	return float64(ElementDeflectDamagePermille) / 1000.0
}

// Test hooks for the fixed and adjusted deflection paths.
var (
	elementDeflectRoller         func() bool
	elementDeflectRollerCustom   bool
	elementDeflectPermilleRoller func(permille int32) bool
)

// SetElementDeflectRollForTest 只供测试替换掷骰结果，返回恢复函数。生产代码不得调用。
func SetElementDeflectRollForTest(fn func() bool) func() {
	old := elementDeflectRoller
	oldCustom := elementDeflectRollerCustom
	elementDeflectRoller = fn
	elementDeflectRollerCustom = fn != nil
	return func() {
		elementDeflectRoller = old
		elementDeflectRollerCustom = oldCustom
	}
}

// SetElementDeflectPermilleRollForTest 供测试按千分比拦截偏斜掷骰（含回避/命中率修正路径）。
func SetElementDeflectPermilleRollForTest(fn func(permille int32) bool) func() {
	old := elementDeflectPermilleRoller
	elementDeflectPermilleRoller = fn
	return func() { elementDeflectPermilleRoller = old }
}

func elementDeflectPermilleOverride(permille int32) (outcome bool, known bool) {
	if permille <= 0 {
		return false, true
	}
	if permille >= 1000 {
		return true, true
	}
	if elementDeflectPermilleRoller != nil {
		return elementDeflectPermilleRoller(permille), true
	}
	if elementDeflectRollerCustom && elementDeflectRoller != nil {
		return elementDeflectRoller(), true
	}
	return false, false
}

// ---- t41：重击（数值来自客户端 HelpData 100401「重击判定」逐字） ----
//
// 原文（work/device_lua_all/HelpData_Xls.lua:17，记录 id=100401，content[2] title="重击判定"）：
//
//	desc2「重击：当攻击技能没有发动暴击时，将会有25%的几率发动重击，属性相克时重击率将会上升到75%。」
//	desc3「发生重击时，该次攻击的伤害量将会提升30%，在战斗中将会以较大的字体进行显示。」
//
// 同一记录 content[3] title="偏斜判定" desc3 另有：
//
//	「当该次攻击被偏斜时，造成的伤害将会被降低25%，不会触发暴击和重击，
//	 技能附加的大部分弱化效果也不会触发。」
//
// 「较大字体」在客户端就是 dmgtype==4：CombatRoleUIBase.lua:512-518 SetShowNumber
// 的 numbertype==4 分支取 CONST.COMBATNUMBERCONFIG.HEAVYHEAD/HEAVYCONFIG（普通=1、
// 闪避=2、暴击=3、重击=4、治疗≥5），与 CombatActorBase.lua:76 注释一致。
const (
	// HeavyStrikeBasePermille 未暴击、非相克时的重击率：25%（千分比 250）。
	HeavyStrikeBasePermille int32 = 250
	// HeavyStrikeAdvantagePermille 属性相克（优势方）时的重击率：75%（千分比 750）。
	HeavyStrikeAdvantagePermille int32 = 750
	// HeavyStrikeDamagePermille 重击伤害乘区：+30% ⇒ ×1.30（千分比 1300）。
	HeavyStrikeDamagePermille int32 = 1300
)

// heavyStrikeChancePermille 按属性关系给出重击率（千分比）：
// 关系为 1（优势/属性相克）⇒ 750，其余（无关系、被克、无属性、5009 无懈归零）⇒ 250。
// 口径说明：帮助原文是「没有发动暴击时」的条件概率，本函数只在暴击未成立时被调用，
// 因此这里返回的就是条件概率本身，不再二次折算。
func heavyStrikeChancePermille(elementRelation int) int32 {
	if elementRelation == 1 {
		return HeavyStrikeAdvantagePermille
	}
	return HeavyStrikeBasePermille
}

// heavyStrikeMultiplier 重击伤害乘区（1.30）。
func heavyStrikeMultiplier() float64 {
	return float64(HeavyStrikeDamagePermille) / 1000.0
}

// heavyStrikeRoller overrides the battle's heavy-strike draw in tests.
var heavyStrikeRoller func(int32) bool

// SetHeavyStrikeRollForTest 只供测试替换重击掷骰（默认恒 false/true 或记录入参），
// 返回恢复函数。生产代码不得调用：25%/75% 是帮助原文要求保留的真实随机。
func SetHeavyStrikeRollForTest(fn func(chancePermille int32) bool) func() {
	old := heavyStrikeRoller
	heavyStrikeRoller = fn
	return func() { heavyStrikeRoller = old }
}
