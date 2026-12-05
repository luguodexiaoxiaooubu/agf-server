package combat

// Part02 passive/event effects that are evidenced by original text but are NOT
// authored as SkillAll event rules, because their trigger needs a lifecycle or
// gate semantic the frozen shared event surface does not own:
//
//   - hit / after-cast / turn-end are the only shared event phases, and they
//     deliberately have no per-turn cap, no "after N other actions" counter, no
//     reaction-rate field and no conditional extra-debuff rider.
//   - skillAllCondition has always/hp-below/hp-at-most/cp-at-least/has-state/
//     lacks-state/landed/critical/normal-action only; there is no
//     "has any gain" / "random N of M allies" / "target count of one debuff".
//
// Each entry is evidence for a precise merge request to core (t7), never a
// replacement for the current consumer and never a fabricated event rule. The
// engineering test asserts that every entry names a part02 overview, that the
// quoted clause is non-empty and that the file stays complete for the audited
// families below.
type skillAllPart02EventGap struct {
	Overview int32
	Level    string // exact level or level range as stated by the original rows
	Clause   string // verbatim original text (stripped of colour tags)
	Need     string // exact missing capability / time point
	Current  string // existing consumer that keeps running today
	Evidence SkillFWSourceRef
}

var skillAllPart02EventGaps = []skillAllPart02EventGap{
	{
		Overview: 15003784, Level: "1",
		Clause:   "受到攻击使自身生命值下降到最大生命值的50%以下时，进行一次反击，这个效果本次战斗只会发动一次。",
		Need:     "t21 original source leaves exact < vs <= / crossing semantics and the actual counter action unproved; hp-at-most(500) and a guessed normal attack are not equivalent. Battle trigger limit exists, but no counter may be authored from those missing facts",
		Current:  "t21 excluded t16 Dawn (15007785 only), t320 (15904704 only), t35/t12/t296 regex and t60 attribute Counter for this exact clause; no once-per-battle consumer proved",
		Evidence: skillAllPart02ConfigEvidence(15003784, 1, "受到攻击使自身生命值下降到最大生命值的50%以下时，进行一次反击，这个效果本次战斗只会发动一次"),
	},
	{
		Overview: 15104704, Level: "1",
		Clause:   "受到攻击时，推进全体己方目标行动条10%。每回合最多触发1次。",
		Need:     "CLOSED 2026-11-15 (t4): t216-side yield landed (SkillAllOwnsT216HitAllyPushLocked frozen-def check, 15104704 typed hit/target/allies round-cap rule wins); real-cast green foe/foe2 0.40, second-hit blocked, replay and rule-less-victim negatives pass.",
		Current:  "combat/trigger_onhit_t12.go style hit handler tables (current_impl)",
		Evidence: skillAllPart02ConfigEvidence(15104704, 1, "受到攻击时，推进全体己方目标行动条10%。每回合最多触发1次"),
	},
	{
		Overview: 15017202, Level: "1-6",
		Clause:   "自身受到攻击后若仍处于增益状态，推进全体目标行动条 8%",
		Need:     "t21 exact per-level gauge [80,80,110,110,110,150]permille verified; active owner needs t20 observer. Original 全体目标 audience remains unproved; do not assume allies. Gain prerequisite applies 02/04/13/14 but not 11/12",
		Current:  "t21 exact function/regex inspection excluded the proposed t296 producer; typed observation awaits the shared t20 facts, not a new fabricated grant",
		Evidence: skillAllPart02I18nEvidence(15017202, 1, "自身受到攻击后若仍处于增益状态，推进全体目标行动条 8%"),
	},
	{
		Overview: 15017213, Level: "1-6",
		Clause:   "除自身外友方目标受到单体攻击时，推进自身行动条 10% 。",
		Need:     "CLOSED 2026-11-15 (t4): implemented as typed event effect (OwnerRole target-other-ally, design-single, self Gauge flat 100, Chance 1000) in skillAllPart02ComputedEffects; covered by TestSkillAllPart02OtherAllySingleHitSelfPush. 15017214 same clause implemented with it.",
		Current:  "typed rule (current_impl); original t296 pushes victim and stays excluded",
		Evidence: skillAllPart02I18nEvidence(15017213, 1, "除自身外友方目标受到单体攻击时，推进自身行动条 10%"),
	},
	{
		Overview: 15019319, Level: "1",
		Clause:   "获得被动能力，除自身外的友方目标攻击后，若有处于宕机状态的敌方目标，则推进自身行动条 15% 。",
		Need:     "after-cast event on an ally + existence check of a state on the enemy side (shared condition is subject-bound, not existential across a side)",
		Current:  "combat/skill_fire_extension_t351.go (current_impl)",
		Evidence: skillAllPart02I18nEvidence(15019319, 1, "除自身外的友方目标攻击后，若有处于宕机状态的敌方目标，则推进自身行动条 15%"),
	},
	{
		Overview: 15017694, Level: "1",
		Clause:   "自身受到攻击后，为除自身外全体友军赋予状态命中上升、状态抵抗上升、暴击率上升和免疫状态中的1种，持续2回合，该效果每2回合只能发生1次",
		Need:     "resume batch part02 (2026-11-15): typed hit/target/other-allies StateChoices grant, Duration 2, TriggerClock round Cooldown 2 (cap from the last successful grant; the Period-2 form is unusable because the packed round clock makes skillAllPeriodDue due on every execution inside one round — skillall_states.go:140-186), IDs via representativeStateForItemShowWithHint (50999010/50999011/50999003/50999503); no old t296 coverage for this sentence; behaviour gate still pending the resume window; accept only on green",
		Current:  "combat/attacked_events_t296.go style tables (current_impl)",
		Evidence: skillAllPart02I18nEvidence(15017694, 1, "自身受到攻击后，为除自身外全体友军赋予状态命中上升、状态抵抗上升、暴击率上升和免疫状态中的1种，持续2回合，该效果每2回合只能发生1次"),
	},
	{
		Overview: 15015502, Level: "1-6",
		Clause:   "自身反击率提升 30% ，受到暴击攻击时，有 100% 概率 反击 ；反击时使用「威压统治」进行反击。",
		Need:     "counter-attack rate field + critical-hit gate + named counter skill; shared Reaction action is authored on cast/after phases, not on a counter-rate modifier",
		Current:  "combat/boundary_f7f8_t35.go (stage 2/3/4 counter domain, current_impl)",
		Evidence: skillAllPart02I18nEvidence(15015502, 1, "自身反击率提升 30% ，受到暴击攻击时，有 100% 概率 反击"),
	},
	{
		Overview: 15006906, Level: "1",
		Clause:   "援护攻击概率提升7%。追击、援护攻击和反击时，使用「决斗狂热」进行攻击。",
		Need:     "assist-rate modifier + named skill substitution during extra actions (支援/援护 slot owned by the existing support pool)",
		Current:  "combat/support_ops.go / t35 extra-action domain (current_impl)",
		Evidence: skillAllPart02ConfigEvidence(15006906, 1, "援护攻击概率提升7%。追击、援护攻击和反击时，使用「决斗狂热」进行攻击"),
	},
	{
		Overview: 15010202, Level: "1-6",
		Clause:   "每成功添加 1 个〈烧伤〉状态，推进自身行动条 25% 。",
		Need:     "per-success gauge is implemented: exact same-cell burn StateID, real Application Seq/source count ×250 permille; the separate total-2/4 random instance distribution remains unresolved and must not be counted as per-recipient 2/4",
		Current:  "skillAllPart02ComputedEffects / TestSkillAllPart02BurnAppliedCountRealCast and DeflectedNegative passed; original b03T14TopUpStateInstancesLocked still supplies per-recipient instances (not the original global random total)",
		Evidence: skillAllPart02I18nEvidence(15010202, 1, "每成功添加 1 个〈烧伤〉状态，推进自身行动条 25%"),
	},
	{
		Overview: 15013801, Level: "1-6",
		Clause:   "若目标不处于增益状态，则推进自身行动条5/5/6/6/8/8%；若目标处于增益状态，则有75/75/85/85/100/100%的概率解除全体目标 1 个增益状态。",
		Need:     "CLOSED 2026-11-28 (user-authorized calibration): self-push (!has-buff) + primary-target 1-buff dispel (has-buff) authored in skillAllPart02ComputedEffects case 15013801 (after-action, mutually exclusive), with remaining living enemies dispelled via skills_full_mod_part02.go:15013801.",
		Current:  "typed rule (current_impl: skillall_part02.go + skills_full_mod_part02.go)",
		Evidence: skillAllPart02I18nEvidence(15013801, 1, "若目标不处于增益状态，则推进自身行动条5%，若目标处于增益状态则有75%的概率解除全体目标1个增益状态"),
	},
	{
		Overview: 15017603, Level: "1-6",
		Clause:   "击退行动条 15%",
		Need:     "NOT a missing phase: the old producer already exists (skilltext.EnemyKnockFor via reactions:314 t113ApplyCastGaugeCooldown, gauge_cooldown_t113.go:132-145). core is authorised to take over ONLY through the explicit cast-enemy-knock token, matching the same frozen key, verified source, flat negative value, original k and audience. This region must not author the same knockback again.",
		Current:  "t113 EnemyKnockFor (skillfw_live_reactions.go:314 / gauge_cooldown_t113.go:132-145). Old window 0.5→0.35→0.19999999 was two producers stacking (t113 -150 + this region's then-active typed -150); the earlier after-action 0.5 reading was bsInfluence 5109 <束缚> immunity (real gate log ActiveSpec state 50080320 resisted), not a phase miss.",
		Evidence: skillAllPart02I18nEvidence(15017603, 1, "击退行动条 15%"),
	},
	{
		Overview: 15017674, Level: "1",
		Clause:   "击退全体目标行动条 15%",
		Need:     "same disposition as 15017603: the clause is consumed statically by skilltext.EnemyKnockFor (exact overview+level key, gauge_cooldown_t113.go:132-145); no separate real-cast trace for this overview exists yet, so the takeover condition is static only",
		Current:  "skilltext.EnemyKnockFor (static code consumption verified, no separate unit run for this overview)",
		Evidence: skillAllPart02I18nEvidence(15017674, 1, "击退全体目标行动条 15%"),
	},
	{
		Overview: 15200195, Level: "1",
		Clause:   "当乐器傀儡进行攻击时，减少“第三乐章”技能冷却回合。",
		Need:     "named held-key CD reduction with two open facts. (a) Owner: <第三乐章> is proven at skillPos=3 of 15200193 (主线竖琴师atk3) and 15980102 (讨伐竖琴师atk3) only; 15200194 is skillPos=1 / 第二乐章 and must NOT be listed as a 第三乐章 owner (t19 correction). (b) Amount: the original 15200195 sentence does not state how many turns are reduced, so CD-1 must NOT be assumed. (c) Trigger attribution of 乐器傀儡 to the caster side is still unproven.",
		Current:  "no per-skill CD consumer for the 第三乐章 slot today (current_impl)",
		Evidence: skillAllPart02ConfigEvidence(15200195, 1, "当乐器傀儡进行攻击时，减少“第三乐章”技能冷却回合"),
	},
	{
		Overview: 15980402, Level: "1",
		Clause:   "当自身被攻击时，减少「恩赐」的冷却时间1回合。",
		Need:     "CLOSED 2026-11-15 (t4): single gate green (exit0/2.151s); accept. ((a) active holder observes own hit, (b) OpCD named held-key via CDSkill=key, decrement via CDMode adjust flat -1 per skillall_shared.go:203). No native match (t296 S6 needs the two-part 15008302 sentence; t173 is cast-time; reT311DeflCD is deflect-gated). Siblings 15200492/15200493/15980421-27 do not carry this clause (verified I18n lv1Desc). Only clause 2 of lv1Desc authored; cast damage/stun and full-CD counter stay in native domain. Covered by TestSkillAllPart02SelfHitNamedCDRealCast.",
		Current:  "no per-skill CD consumer for the 恩赐 slot today (current_impl)",
		Evidence: skillAllPart02ConfigEvidence(15980402, 1, "当自身被攻击时，减少「恩赐」的冷却时间1回合"),
	},
	{
		Overview: 15004904, Level: "1-7",
		Clause:   "为自己以外的单体己方目标恢复生命值，清除目标全部减益状态，并随机为目标赋予1-2个随机增益状态。",
		Need:     "random STATE draw is still unproven, not merely unimplemented: Itemshow 50049210 can prove the candidate NAME set, but the exact buffstate ids / magnitudes / durations, the 1-or-2 draw distribution and the with/without-replacement weighting are NOT evidenced, so no rule may be authored from same-name global representative rows. Evidence gathering continues on the original rows.",
		Current:  "adopted Desc2 carrier applies only the fixed lvNDesc2 set (50049210); cleanse/heal consumers must be verified before any further authoring (current_impl)",
		Evidence: skillAllPart02ConfigEvidence(15004904, 1, "为自己以外的单体己方目标恢复生命值，清除目标全部减益状态，并随机为目标赋予1-2个随机增益状态"),
	},
	{
		Overview: 15008582, Level: "1",
		Clause:   "解除目标2个减益状态，赋予目标暴击率上升状态和攻击力上升状态，持续2回合。",
		Need:     "CLOSED 2026-11-21: ally-side 2-debuff cleanse is already handled by enemy_status_t199.go (t199ParseDispel targetType=2 count=2) and the two gain states (50999001, 50999003) are carried by lv1Desc2; verified by TestFullSkillEnemyStatus199TableCoverage and TestSkillAllPart02AllyCleanseRealCast.",
		Current:  "enemy_status_t199.go + Desc2 carrier (current_impl)",
		Evidence: skillAllPart02ConfigEvidence(15008582, 1, "解除目标2个减益状态，赋予目标暴击率上升状态和攻击力上升状态，持续2回合"),
	},
	{
		Overview: 15016103, Level: "1-3",
		Clause:   "则重置「御龙车」的冷却时间。",
		Need:     "CLOSED 2026-11-15 (t4): implemented as typed after-hit effect on its own key (Audience self, selected hp-positive AND attack, CDSkill exact held key, CDMode reset) in skillAllPart02ComputedEffects; covered by TestSkillAllPart02YulongcheResetRealCast. Owner proven (t19): Armorgirl 10000161.skillInfo=[15016101,15016102,15016103] skill 3. The remaining original sentences (branding, debuff extension, other-skill CD extension) stay with their own consumers.",
		Current:  "typed rule (current_impl)",
		Evidence: skillAllPart02ConfigEvidence(15016103, 1, "则重置「御龙车」的冷却时间"),
	},
}
