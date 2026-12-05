package combat

import (
	"fmt"
	"strconv"

	"server/config"
)

// part03 精确级规则表。
//
// 本区补单句解析器缺失的驱散，并精确接管丢失不屈条件的旧多句生产者。
// TestSkillAllPart03NoDuplicateProducer 只排除单句解析器与敌方专属路径；
// 15022001 的旧 multi 必须由共享按两条完整冻结效果选择性让出。
//   - 「解除…增益状态」：通用文本链路 combat/control_dispel.go 的
//     ParseDispelSpecFromDesc 只认「解除/驱散强化…/个强化状态…」等旧短语
//     与「清除/移除/消除+增益/减益」补语，「解除全体目标 N 个增益状态」
//     两个分支都不命中 ⇒ IsDispel=false；敌方通道
//     combat/enemy_status_t199.go 只服务确凿敌方专属且敌方施法者，
//     本区两技能均为玩家侧（15014103 玩家战姬 / 15016804 觉醒形态玩家侧），
//     门禁恒 false。因此这 13 格此前**一条增益都没被解除**，
//     由本表以 Dispel 逐格落地。见 docs/design/skill_framework_20261114/
//     ALL_SKILLS_PART03.md §3。
//   - 既有正确效果（普通伤害、Desc2 状态、护盾/治疗/行动条/冷却的
//     文本推导通道）不重复登记：它们已由 skillfw_live_* 的原生产者在
//     同一帧消费，本表不发布第二份。
//   - 概率句：15014103 的解除自带句内精确概率（50/60/70 逐级，与同句后续
//     状态概率同值但各自独立），由共享精确千分比掷骰逐目标独立
//     判定，不借邻级；15016804 的解除句无概率词（Chance=1000 是
//     「原文无条件」而非未证默认100%）。
//
// 证据纪律：Source.Path 指向精确等级的精确 I18n 键
// （Skilloverview_lv<N>Desc_<overview>，与survey03 SEMANTIC text_source=i18n 一致）；
// AdoptedInterpretation 保存去空格逐字子句（测试按去空格包含复核），
// 数字只从该子句读出。时点由原文语序决定：解除句在伤害句之后
// 、状态句之前 ⇒ after-hit（HitStep 之后、ApplyStep 旧状态之前）。
const (
	skillAllPart03I18nVersion    = "work/device_lua_all I18n exact key index 2026-11-14 (survey03 SOURCE_MANIFEST)"
	skillAllPart03ImmortalClause = "自身处于不屈状态时，额外进行1次解除增益状态的判定"
)

// skillAllPart03I18nEvidence 指向某等级 JSON lvNDesc 为空时的唯一原文：
// 该等级的精确 I18n 键。键与数值都绑定到该行，永不替换为邻级。
func skillAllPart03I18nEvidence(overview, level int32, clause string) SkillFWSourceRef {
	return SkillFWSourceRef{
		Kind:           SkillFWSrcI18nExact,
		Path:           "Skilloverview_lv" + strconv.Itoa(int(level)) + "Desc_" + strconv.Itoa(int(overview)) + ":" + clause,
		Hash:           "unknown",
		Version:        skillAllPart03I18nVersion,
		ModifiedStatus: "unknown",
		State:          SkillFWEvVerified,
	}
}

// skillAllPart03Row = 一条有原文句的精确级效果作者输入。
type skillAllPart03Row struct {
	Overview int32
	Level    int32
	Clause   string // 去空格逐字原文子句（去标签后），用于台账与测试复核
	Phase    string
	Audience string
	Action   SkillFWOpKind
	Count    int   // Dispel 个数；原文明确 N 个则为 N（本表只收明确个数）
	Chance   int32 // 句内精确概率（千分比）；无概率词则 1000表示原文无条件
}

func (r skillAllPart03Row) effect() SkillAllEffect {
	e := SkillAllEffect{
		Source:    skillAllPart03I18nEvidence(r.Overview, r.Level, r.Clause),
		Phase:     r.Phase,
		Audience:  r.Audience,
		Condition: SkillAllCondition{Subject: "self", Kind: "always"},
		Chance:    r.Chance,
		Action:    r.Action,
		Count:     r.Count,
	}
	if r.Overview == 15022001 {
		e.Replaces = "active-dispel-multi"
	}
	return e
}

// skillAllPart03Rows 是有原文证据的逐级效果；同一技能的不同等级各占一行，不借邻级。
// 15022001 六格各含基础驱散＋不屈条件追加的第二个同概率 effect。
// 两条均单体 selected、Count1、Chance50/50/60/60/75/75；
// 条件按 has-immortal 状态类别，独立 slot 保证第二次判定独立。
var skillAllPart03Rows = embeddedCombatRules().Part03Rows

// skillAllPart03Table 按精确键冻结作者输入；重复键是施工错误。
var skillAllPart03Table = func() map[SkillFWSkillKey]SkillAllRule {
	out := make(map[SkillFWSkillKey]SkillAllRule, len(skillAllPart03Rows))
	for _, row := range skillAllPart03Rows {
		key := SkillFWSkillKey{Space: SkillFWSpaceSkillOverview, ID: row.Overview, Level: row.Level}
		entry := out[key]
		if entry.Effects == nil {
			entry = SkillAllRule{Effects: []SkillAllEffect{}}
		}
		entry.Effects = append(entry.Effects, row.effect())
		if row.Overview == 15022001 {
			// 同一解除判定的条件追加：另一个 effect/slot 独立掷骰。
			// 不屈按共享真实 influence 判定，不绑定某个具体状态 ID。
			extra := row.effect()
			extra.Source = skillAllPart03I18nEvidence(row.Overview, row.Level, skillAllPart03ImmortalClause)
			extra.Condition = SkillAllCondition{Subject: "self", Kind: "has-immortal"}
			entry.Effects = append(entry.Effects, extra)
		}
		out[key] = entry
	}
	for _, row := range skillAllPart03Rows {
		if row.Count != 1 && row.Count != 2 {
			panic(fmt.Sprintf("part03 row %d lv%d has no explicit count %d (want 1 or 2)", row.Overview, row.Level, row.Count))
		}
		if row.Phase != "after-hit" {
			panic(fmt.Sprintf("part03 row %d lv%d unsupported phase %s", row.Overview, row.Level, row.Phase))
		}
		if row.Audience != "enemies" && row.Audience != "selected" {
			panic(fmt.Sprintf("part03 row %d lv%d unsupported audience %s", row.Overview, row.Level, row.Audience))
		}
		if row.Action != SkillFWOpDispel {
			panic(fmt.Sprintf("part03 row %d lv%d unsupported action %v", row.Overview, row.Level, row.Action))
		}
		if row.Chance < 1 || row.Chance > 1000 {
			panic(fmt.Sprintf("part03 row %d lv%d chance %d out of range", row.Overview, row.Level, row.Chance))
		}
	}
	// 15002585 L1：原配置 lv1Desc 的独立末句，不受前两条状态概率管辖。
	// t103 的向前条件门会拒绝；l03Milvis 只接 15002503；未证授予使 t156 不接管。
	// 仅定义明确效果，不新增任何技能授予，也不为缺倍率的伤害填数。
	for _, enemy := range []bool{false, true} {
		key := SkillFWLiveSkillKey(enemy, 15002585, 1)
		out[key] = SkillAllRule{Effects: []SkillAllEffect{{
			Source: SkillFWSourceRef{
				Kind: SkillFWSrcOriginalConfig,
				Path: "server/data/config/SkilloverviewData_Xls.json#15002585:lv1Desc:推进自身行动条20%",
				Hash: "unknown", Version: "query_config.py --shards 2026-11-15 exact id 15002585",
				ModifiedStatus: "unknown", AdoptedInterpretation: "推进自身行动条20%", State: SkillFWEvVerified,
			},
			Phase: "after-action", Audience: "self",
			Condition: SkillAllCondition{Subject: "self", Kind: "always"},
			Chance:    1000, Action: SkillFWOpGauge,
			Value: SkillAllValue{Basis: "flat", Numerator: 200, Denominator: 1},
		}}}
	}
	// 15105699「强力射击」L1（原表 lv1Desc 两句，lv1Desc2 为空）。两句的消费者归属已逐点核过：
	//   - 「击退目标行动条15%」**已有唯一消费者**：skilltext.EnemyKnockFor
	//     （skilltext/gauge_cooldown_t113.go:398-405 → t113ParseKind "knock" :308-341，
	//     前置词「击退+行动条」字面命中）经 combat/gauge_cooldown_t113.go:132-153 在技能帧里
	//     逐敌 addProceeding(-0.15) 结算（帧内 call 点 skillfw_live_reactions.go:321）。
	//     ⇒ 本条规则**绝不**再加 Gauge 效果，否则同一句会双击退。
	//   - 「之后解除目标2个增益状态」**无消费者**：通用 ParseDispelSpecFromDesc
	//     （control_dispel.go:379-400）只认「强化/弱化状态」+解除/驱散/净化 或 清除/移除/消除+
	//     增益/减益，本句措辞不在词表；生产唯一调用 text_derived_t52.go:78-80 传的是
	//     ov.ActiveDescFor() 的掩码展示串；t67DispelSpecForActor（text_derived_t67.go:164-214）
	//     无本行分支；t199 门（enemy_status_t199.go:89-98）要求 IsEnemyExclusiveSkill，
	//     而 15105699 在 ArmorgirlData 10060056 的 skillInfo 里 ⇒ 恒 false。
	// 故本区只补「解除 2 个增益」这一真缺句。阶段取 **after-action** 以守住原文句序
	// 「击退…之后解除」：计划的 op 序列是 Open→PreDispel→(特殊)→Hit(+after-hit 展开)→
	// Resource→Apply(+after-state)→CDReset→**Observer(Slot8，t113 击退在这里结算)→
	// AfterCast(+after-action 展开)**（skillfw_live_cast.go:613-627 与 :655-678），
	// 即 after-hit 的 typed 效果会跑在 t113 击退**之前**，只有 after-action 落在击退之后。
	// 数量原文明确为 2 ⇒ Count=2；原文无概率词 ⇒ Chance=1000。
	// 不新增授予、不填伤害倍率、不把已消费的击退再实现一遍（否则双发）。
	for _, enemy := range []bool{false, true} {
		key := SkillFWLiveSkillKey(enemy, 15105699, 1)
		out[key] = SkillAllRule{Effects: []SkillAllEffect{{
			Source: SkillFWSourceRef{
				Kind: SkillFWSrcOriginalConfig,
				Path: "server/data/config/SkilloverviewData_Xls.json#15105699:lv1Desc:之后解除目标2个增益状态",
				Hash: "unknown", Version: "query_config.py --shards 2026-11-15 exact id 15105699",
				ModifiedStatus: "unknown", AdoptedInterpretation: "之后解除目标2个增益状态", State: SkillFWEvVerified,
			},
			Phase: "after-action", Audience: "enemies",
			Condition: SkillAllCondition{Subject: "self", Kind: "always"},
			Chance:    1000, Action: SkillFWOpDispel, Count: 2,
		}}}
	}
	// 15401313「眼镜晓美焰2技能专武20级」/ 15401314「眼镜晓美焰2技能专武30级」：同一句自身状态，
	// 分别由专武 4013 的 lv20 / lv30 档授予
	// （ExclusiveweaponlevellinkData:4013020 level=20 skillChange=[15401312,15401313]；
	//  4013030 level=30 skillChange=[15401313,15401314]）：
	// 「赋予自身〈状态命中上升〉状态，持续 1 回合，其后对全体敌方目标造成 X% 攻击力的伤害，…」
	//
	// 归属核对（真缺，不是 literal=0 推缺）：
	//   - 本行 Desc2 只有 50999209,50999609（速度下降/束缚），**不含** 50999010 ⇒ 通用链
	//     ActiveBuffSpecsForSkill（active_buffs.go:580）不会产出「状态命中上升」；
	//   - server/**/*.go 中 15401313 零 literal；全仓「赋予自身〈」的文本消费者逐条看过都是逐族白名单
	//     （b03_lane05_weapon.go:257 b03W05OwnedSkills 只服务 15007613/14、15007811-14；engine_skill.go:141
	//     的〈免疫〉门只认该原文；itemshow_state_t327.go 只做 Desc2 items→state 反查），没有一条覆盖本行；
	//   - 原文句序要求状态**先于**伤害（「…持续 1 回合，其后对全体敌方目标造成…」）⇒ phase=before-hit，
	//     与冻结展开点 skillfw_live_cast.go:658（before-hit typed）先于 :660 HitStep 一致。
	// 状态身份：ItemshowData:50999010「状态命中上升」按 BuffstateData.buffItemShow 反查 15 行，全为
	// bsInfluence=10 / buff_effup / 无 Mods；代表行取 50000389（最小 id，与 event_round_t225.go:123
	// 的 t225StAccUp 同值）。持续回合=原文逐级 1；原文无概率词 ⇒ Chance=1000。
	// 不新增授予、不填伤害倍率、不碰已由 Desc2 消费的速度下降/束缚。
	for _, ov := range []int32{15401313, 15401314} {
		for lv := int32(1); lv <= 6; lv++ {
			key := SkillFWSkillKey{Space: SkillFWSpaceSkillOverview, ID: ov, Level: lv}
			out[key] = SkillAllRule{Effects: []SkillAllEffect{{
				Source:    skillAllPart03I18nEvidence(ov, lv, "赋予自身〈状态命中上升〉状态，持续1回合"),
				Phase:     "before-hit",
				Audience:  "self",
				Condition: SkillAllCondition{Subject: "self", Kind: "always"},
				Chance:    1000,
				Action:    SkillFWOpApplyStatus,
				StateID:   50000389,
				Duration:  1,
			}}}
		}
	}
	return out
}()

// skillAllPart03CommandRule 两个 L1 全军突击变体有相同效果，但原文分别用
// 进度条/行动条与不同分句；不把相邻级或相邻技能的原句借给本行。
// 代表状态只取本行原 Desc2 的实际生产 spec，选择性替换该 spec 的错误全友受众。
func skillAllPart03CommandRule(key SkillFWSkillKey) (SkillAllRule, bool) {
	if key.Level != 1 || (key.Space != SkillFWSpaceSkillOverview && key.Space != SkillFWSpaceEnemy) {
		return SkillAllRule{}, false
	}
	var gaugeClause, extraClause string
	switch key.ID {
	case 15108806:
		gaugeClause = "推进除自身外全体己方目标进度条30%"
		extraClause = "同时为自身追加1回合"
	case 15108899:
		gaugeClause = "推进除自身外的己方目标行动条30%"
		extraClause = "并为自身追加1回合"
	default:
		return SkillAllRule{}, false
	}
	stateID := int32(0)
	for _, spec := range ActiveBuffSpecsForSkill(key.ID, key.Level) {
		if spec.ItemShowID == 50999001 {
			stateID = spec.StateID
			break
		}
	}
	if stateID == 0 {
		return SkillAllRule{}, false
	}
	source := func(clause string) SkillFWSourceRef {
		return SkillFWSourceRef{Kind: SkillFWSrcOriginalConfig,
			Path: "server/data/config/SkilloverviewData_Xls.json#" + itoa32(key.ID) + ":lv1Desc:" + clause,
			Hash: "unknown", Version: "query_config.py --shards 2026-11-15 exact L1",
			ModifiedStatus: "unknown", AdoptedInterpretation: clause, State: SkillFWEvVerified}
	}
	return SkillAllRule{Effects: []SkillAllEffect{
		{Source: source(gaugeClause), Phase: "after-hit", Audience: "other-allies", Condition: SkillAllCondition{Subject: "self", Kind: "always"}, Chance: 1000, Action: SkillFWOpGauge, Value: SkillAllValue{Basis: "flat", Numerator: 300, Denominator: 1}},
		{Source: source("赋予自身攻击力上升状态，持续1回合"), Phase: "after-state", Audience: "self", Condition: SkillAllCondition{Subject: "self", Kind: "always"}, Chance: 1000, Action: SkillFWOpApplyStatus, StateID: stateID, Duration: 1, Replaces: "active-state:" + itoa32(stateID)},
		{Source: source(extraClause), Phase: "after-action", Audience: "self", Condition: SkillAllCondition{Subject: "self", Kind: "always"}, Chance: 1000, Action: SkillFWOpExtraTurn, Count: 1},
	}}, true
}

// skillAllPart03CorrosionRule 原文“对各目标均有75%”要求每目标独立判定；
// 旧 t173 只认“各自”，否则每施法一个骰。本区仅接管本行两个状态生产者。
func skillAllPart03CorrosionRule(key SkillFWSkillKey) (SkillAllRule, bool) {
	if key.ID != 15200493 || key.Level != 1 || (key.Space != SkillFWSpaceSkillOverview && key.Space != SkillFWSpaceEnemy) {
		return SkillAllRule{}, false
	}
	byItem := map[int32]int32{}
	for _, spec := range ActiveBuffSpecsForSkill(key.ID, key.Level) {
		byItem[spec.ItemShowID] = spec.StateID
	}
	clause := "对各目标均有75%概率造成命中率下降和腐蚀状态，持续2回合"
	rule := SkillAllRule{}
	for _, item := range []int32{50999214, 50999801} {
		state := byItem[item]
		if state == 0 {
			return SkillAllRule{}, false
		}
		rule.Effects = append(rule.Effects, SkillAllEffect{
			Source: SkillFWSourceRef{Kind: SkillFWSrcOriginalConfig, Path: "server/data/config/SkilloverviewData_Xls.json#15200493:lv1Desc:" + clause + ":item=" + itoa32(item), Hash: "unknown", Version: "query_config.py --shards 2026-11-15 exact L1", ModifiedStatus: "unknown", AdoptedInterpretation: clause, State: SkillFWEvVerified},
			Phase:  "after-state", Audience: "enemies", Condition: SkillAllCondition{Subject: "self", Kind: "always"},
			Chance: 750, ChanceGroup: "accuracy-down-and-corrosion", Action: SkillFWOpApplyStatus,
			StateID: state, Duration: 2, Debuff: true, Replaces: "active-state:" + itoa32(state),
		})
	}
	return rule, true
}

// skillAllPart03Blocked 保留不发布新 typed 定义且仍缺授予证据的条目。
// 工程消费者已经闭环的情况必须写明，不能把授予未知冒成效果未实现。
// 全量台账见 docs/design/skill_framework_20261114/ALL_SKILLS_PART03.csv。
// ---------------------------------------------------------------------------
// 115000012 / 115000014：受击后生命为 1 的整组（A1，用 t29 的 hp-equals-points 接口）
//
// 原句（去标签逐字）：
//
//	012 I18nData_Xls_1.lua:34829「自身不会死亡，在受到技能攻击后自身生命为1时，
//	    解除自身全部减益状态，赋予自身眩晕状态，持续1回合，恢复自身全部生命值。」
//	014 I18nData_Xls_1.lua:34835「自身不会死亡，在受到技能攻击后自身生命为1时，
//	    解除自身全部增益及减益状态，清空3技能冷却进度，赋予自身眩晕状态，
//	    持续1回合，恢复自身全部生命值。」
//
// 触发（captain 明确口径）：event=hit + ownerRole=target（自己是受击方）与 attack 合取，
// 再判 hp-equals-points(Value=1)；不写 own-attack/after-cast。该谓词读该次真实结算后的
// 权威 Fighter.HP（含既有 Influence 5004 的 1HP 回滚），不是 hp-below/hp-at-most 的千分比。
//
// 顺序严格按原句：012 清减益→（眩晕）→满HP；014 清增益→清减益→清空第3技能CD→（眩晕）→满HP。
// 「清空3技能冷却进度」用 SkillFWOpCD/CDMode=reset/CDSlot=3：执行时清零该 fighter 冻结的
// actual slot 3 持有技能，不用 SkillPos 推默认索引，也不清其它 key（skillall_shared.go:136-149）。
//
// 眩晕载体：用原统一眩晕 canonical 行 50000201（bsType2 / bsInfluence 5102 / bsIcon debuff_stun /
// buffItemShow 50999602，Itemshow 50999602 名称即「眩晕」）。**原精确 source**（captain 直读原 Lua）：
// client_dump/configs_lua/BuffstateData_Xls.lua:100 id=50000201 Type=2 Influence=5102 ItemShow=50999602
// icon=debuff_stun、Sustain=7000402；I18n 的 Itemshow_name_50999602 与 buffstate_text_50999602 均为「眩晕」。
// 该行无技能私有参数（只有表现层 bsAddEffect/bsSustainEffect），故可作原通用载体；Duration=1 只取本行原句。
// 以下代码侧同源消费点用于证明不是“看着像 stun 就选”：
//
//	control_dispel.go:14（5102 = 眩晕 debuff_stun，如 50000201）、event_round_t225.go:126 t225StStun、
//	hero_batch02_lane06.go:45（15004403/4 的 Desc2 50999602 → 50000201）、itemshow_state_t327.go:17
//	（50999602 是 50000201 的 buffItemShow）、named_counter_t78.go:31（t78StunStateID 与 t214 冻结锚 50000201 同源）。
//
// 该行只有 bsAddEffect 7000302 / bsSustainEffect 7000402（表现层），无任何技能私有参数；
// 持续回合数仍只取本行 exact 原句「持续1回合」，不借邻级、不默认。
// 「自身不会死亡」由既有 Influence 5004 原生通道消费，本规则不重复实现。
const (
	skillAllPart03LastStandClause012 = "自身不会死亡，在受到技能攻击后自身生命为1时，解除自身全部减益状态，赋予自身眩晕状态，持续1回合，恢复自身全部生命值。"
	skillAllPart03LastStandClause014 = "自身不会死亡，在受到技能攻击后自身生命为1时，解除自身全部增益及减益状态，清空3技能冷却进度，赋予自身眩晕状态，持续1回合，恢复自身全部生命值。"
	// skillAllPart03StunState 是原统一〈眩晕〉Buffstate 行（见上方 canonical 证据链）。
	skillAllPart03StunState int32 = 50000201
)

func skillAllPart03LastStandRule(key SkillFWSkillKey) (SkillAllRule, bool) {
	if key.Level != 1 || (key.Space != SkillFWSpaceSkillOverview && key.Space != SkillFWSpaceEnemy) {
		return SkillAllRule{}, false
	}
	var clause string
	switch key.ID {
	case 115000012:
		clause = skillAllPart03LastStandClause012
	case 115000014:
		clause = skillAllPart03LastStandClause014
	default:
		return SkillAllRule{}, false
	}
	source := func(part string) SkillFWSourceRef {
		return SkillFWSourceRef{
			Kind:                  SkillFWSrcI18nExact,
			Path:                  "Skilloverview_lv1Desc_" + itoa32(key.ID) + ":" + part,
			Hash:                  "unknown",
			Version:               skillAllPart03I18nVersion,
			ModifiedStatus:        "unknown",
			AdoptedInterpretation: clause,
			State:                 SkillFWEvVerified,
		}
	}
	cond := SkillAllCondition{Subject: "self", Kind: "hp-equals-points", Value: 1,
		And: &SkillAllCondition{Subject: "self", Kind: "attack"}}
	effect := func(part string, action SkillFWOpKind) SkillAllEffect {
		return SkillAllEffect{Source: source(part), Phase: "event", Event: "hit", OwnerRole: "target",
			Audience: "self", Condition: cond, Chance: 1000, Action: action}
	}
	var effects []SkillAllEffect
	if key.ID == 115000014 {
		// 「解除自身全部增益及减益状态」：增益 typ1 与减益 typ2 是两条不同执行路径
		// （skillall_shared.go:130-135），按原句先增益后减益各一条，Count=-1 表示全部。
		gain := effect("解除自身全部增益及减益状态", SkillFWOpDispel)
		gain.Count = -1
		debuff := effect("解除自身全部增益及减益状态", SkillFWOpCleanse)
		debuff.Count = -1
		cd := effect("清空3技能冷却进度", SkillFWOpCD)
		cd.CDMode = "reset"
		cd.CDSlot = 3
		effects = append(effects, gain, debuff, cd)
	} else {
		debuff := effect("解除自身全部减益状态", SkillFWOpCleanse)
		debuff.Count = -1
		effects = append(effects, debuff)
	}
	// 原句「赋予自身眩晕状态，持续1回合」：canonical 眩晕行 50000201，Duration 取本句原值 1。
	stun := effect("赋予自身眩晕状态，持续1回合", SkillFWOpApplyStatus)
	stun.StateID = skillAllPart03StunState
	stun.Duration = 1
	stun.Debuff = true
	effects = append(effects, stun)
	heal := effect("恢复自身全部生命值", SkillFWOpHeal)
	heal.Value = SkillAllValue{Basis: "actor-maxhp", Numerator: 1, Denominator: 1}
	effects = append(effects, heal)
	return SkillAllRule{Effects: effects}, true
}

var skillAllPart03Blocked = map[int32]string{
	15004684: "t20已精确接既有t225受击计数与live hit挂点，N从本格原文取8，不借085的4；真实50046310修罗1回合/Type0天然无视不可强化与不可解除。core共享正式门已验证7次无态/第8次有态；本区不再添加第二套typed计数或状态。工程缺件已关闭，授予边仍未证，不宣称全技能/用户验收",
}

// skillAllPart03Residual 是已部分落地的句子：本表只补缺失的驱散句，其余句仍由
// 既有通道消费（见台账）。
var skillAllPart03Residual = map[int32]string{
	15002585: "独立20%自推行动条已补after-action self Gauge200，两空间分开冻结而不授予；双状态(防降100%/2回合、宕机70%/1回合)保留ActiveBuffSpecs精确消费者；伤害原文无倍率，授予边仍未知，两者不得由Gauge门通过推成全技能还原",
	15014103: "伤害与〈命中率下降〉2回合仍走既有 skillfw_live 编译通道（verified damage + adopted status），本表只补缺失的逐目标驱散；顺序：伤害→驱散（本表 after-hit）→状态（既有 Apply）",
	15016804: "本表已补无条件驱散2个；原阈值175/140、概率750/750/850/850/1000/1000、眩晕1/防降2已证。原条件冰冻未证真实载体：Desc2只有冰凝1109/眩晕5102/防降，t85五层转眩晕，不得冒冰冻；AND/speed-below/applied-state共享接口已落盘但未授权猜状态。另2次冰凝不命中旧N个多实例解析，保持独立缺件，不称这些子句已消费",
	15022001: "六格各落基础Count1与不屈追加Count1两独立同概率效果（50/50/60/60/75/75，after-hit/selected）；has-immortal按真实Influence5004；active-dispel-multi仅两条精确冻结效果完整时接管旧multi，既有伤害/状态保留",
}

// ---- t33 原语接线：A2 独立周期时钟 / B TransferStatus / C 源作用域寿命 ----
// 证据口径：原文逐条冻结在 skillAllPart03PrimitiveClause；数值只取原文（10%=100、5%=50、
// 状态抗性 4%=40、暴击率 12%=1200，刻度同 config.BuffModifier PerMille），不从 20001/20101
// 标记反推；「受行动条减少效果降低 3%」当前无 consumer，本区不接。

var skillAllPart03PrimitiveClause = map[int32]string{
	115000021: "自身每受到5次攻击后，推进自身行动条20%；在场每经过5回合，提升自身攻击10%、速度5%、受行动条减少效果降低3%。",
	115000022: "敌方回合结束时，推进自身行动条5%；在场每经过6回合，提升自身攻击10%、速度5%、受行动条减少效果降低3%、状态抗性提升4%。",
	115000023: "在场每5个角色回合结束，推进自身行动条15%；在场每经过6回合，提升自身攻击10%、速度5%、受行动条减少效果降低3%、状态抗性提升4%。",
	115000024: "自身每2次回合结束时，为自身清除2个减益状态；在场每经过5回合，提升自身攻击10%、速度5%、受行动条减少效果降低3%。",
	115000025: "自身每2次回合开始时，为自身清除1个减益状态；在场每经过6回合，提升自身攻击10%、速度5%、受行动条减少效果降低3%、状态抗性提升4%。",
	115000026: "在场每7个回合结束净化自身2减益；在场每6回合自身攻击10%/速度5%/受行动条减少效果降低3%/状态抗性4%。",
	115000031: "自身每受到5次攻击后，推进自身行动条20%；在场每经过5回合，提升自身攻击10%、速度5%、受行动条减少效果降低3%；自身每2次回合结束时，为自身清除2个减益状态。",
	115000032: "敌方回合结束时，推进自身行动条5%；在场每经过6回合，提升自身攻击10%、速度5%、受行动条减少效果降低3%、状态抗性提升4%；自身每2次回合开始时，为自身清除1个减益状态。",
	115000033: "在场每7个回合结束时，为自身清除2个减益状态；在场每经过6回合，提升自身攻击10%、速度5%、受行动条减少效果降低3%、状态抗性提升4%；在场每5个角色回合结束，推进自身行动条15%。",
	115000034: "自身每受到5次攻击后，推进自身行动条20%；敌方每4个回合结束时，为自身清除1个减益状态；每受到5次攻击后，提升自身攻击10%、速度5%、受行动条减少效果降低3%、状态抗性提升4%。",
	115000035: "敌方回合结束时，推进自身行动条5%；自身每2次回合开始时，为自身清除1个减益状态；每受到8次攻击后，提升自身攻击15%、状态抗性提升6%。",
	115000036: "在场每5角色回合结束自推15%；自身每2次回合结束净化2；在场每6回合自身攻击10%/速度5%/受行动条减少效果降低3%/状态抗性4%。",
	15004384:  "对全体敌方目标造成伤害，根据目标已损失生命值增加伤害，将自身的弱化效果转移给全体敌方目标。",
	15009584:  "对单体敌方目标造成伤害，若目标存在增益状态则会追加使用「冲天拳」，将目标附带的全部增益状态转移至自身。",
	15009087:  "若自身攻击未发生暴击，则增加自身暴击率12%，发生暴击后清除。",
}

func skillAllPart03PrimitiveSource(id int32, part string) SkillFWSourceRef {
	return SkillFWSourceRef{
		Kind:                  SkillFWSrcI18nExact,
		Path:                  "Skilloverview_lv1Desc_" + itoa32(id) + ":" + part,
		Hash:                  "unknown",
		Version:               skillAllPart03I18nVersion,
		ModifiedStatus:        "unknown",
		AdoptedInterpretation: skillAllPart03PrimitiveClause[id],
		State:                 SkillFWEvVerified,
	}
}

// skillAllPart03EventEffect 是周期时钟句的公共外壳。事件名、owner 匹配和
// TriggerClock 必须由原文分别冻结；是否真正结算由 t33 的 Period 门决定。
func skillAllPart03EventEffect(id int32, part, event, ownerRole string, action SkillFWOpKind) SkillAllEffect {
	return SkillAllEffect{
		Source:    skillAllPart03PrimitiveSource(id, part),
		Phase:     "event",
		Event:     event,
		OwnerRole: ownerRole,
		Audience:  "self",
		Condition: SkillAllCondition{Subject: "self", Kind: "always"},
		Chance:    1000,
		Action:    action,
	}
}

func skillAllPart03DerivedAttr(e SkillAllEffect, tag string, attr int32, numerator int64, period int32, clock string) SkillAllEffect {
	e.ApplyTag = tag
	e.AttrEnum = attr
	e.Value = SkillAllValue{Basis: "flat", Numerator: numerator, Denominator: 1}
	e.Period = period
	e.TriggerClock = clock
	return e
}

func skillAllPart03FieldAttr(id int32, part, tag string, attr int32, numerator int64, period int32) SkillAllEffect {
	return skillAllPart03DerivedAttr(
		skillAllPart03EventEffect(id, part, "turn-end", "any", SkillFWOpDeriveAttr),
		tag, attr, numerator, period, "field-turn-end",
	)
}

// skillAllPart03ClockRule 接狂暴强度 1 的独立周期句。每个钟一条独立效果
// （各自 EffectKey），不合并成“每 N round”。021-025 与 031-035 只由
// EnemyData.admissionSkill 授予，故只接受 enemy space；026/036 保持既有双空间兼容。
func skillAllPart03ClockRule(key SkillFWSkillKey) (SkillAllRule, bool) {
	if key.Level != 1 || (key.Space != SkillFWSpaceSkillOverview && key.Space != SkillFWSpaceEnemy) {
		return SkillAllRule{}, false
	}
	enemyOnly := key.ID >= 115000021 && key.ID <= 115000025 ||
		key.ID >= 115000031 && key.ID <= 115000035
	if enemyOnly && key.Space != SkillFWSpaceEnemy {
		return SkillAllRule{}, false
	}
	if key.ID < 115000021 || key.ID > 115000036 || key.ID >= 115000027 && key.ID <= 115000030 {
		return SkillAllRule{}, false
	}
	var effects []SkillAllEffect
	switch key.ID {
	case 115000021:
		tagPrefix := itoa32(key.ID)
		effects = append(effects,
			skillAllPart03FieldAttr(key.ID, "每经过5回合，提升自身攻击10%", tagPrefix+"-atk", config.BuffAttrAtkVary, 100, 5),
			skillAllPart03FieldAttr(key.ID, "每经过5回合，提升自身速度5%", tagPrefix+"-spd", config.BuffAttrSpdVary, 50, 5),
			skillAllPart03FieldAttr(key.ID, "每经过5回合，受行动条减少效果降低3%", tagPrefix+"-knock", SkillAllAttrGaugeKnockReduce, 3, 5),
		)
	case 115000022:
		gauge := skillAllPart03EventEffect(key.ID, "敌方回合结束时，推进自身行动条5%", "turn-end", "actor-enemy", SkillFWOpGauge)
		gauge.Value = SkillAllValue{Basis: "flat", Numerator: 50, Denominator: 1}
		effects = append(effects, gauge)
		tagPrefix := itoa32(key.ID)
		effects = append(effects,
			skillAllPart03FieldAttr(key.ID, "每经过6回合，提升自身攻击10%", tagPrefix+"-atk", config.BuffAttrAtkVary, 100, 6),
			skillAllPart03FieldAttr(key.ID, "每经过6回合，提升自身速度5%", tagPrefix+"-spd", config.BuffAttrSpdVary, 50, 6),
			skillAllPart03FieldAttr(key.ID, "每经过6回合，受行动条减少效果降低3%", tagPrefix+"-knock", SkillAllAttrGaugeKnockReduce, 3, 6),
			skillAllPart03FieldAttr(key.ID, "每经过6回合，提升自身状态抗性4%", tagPrefix+"-res", config.BuffAttrRes, 40, 6),
		)
	case 115000023:
		gauge := skillAllPart03EventEffect(key.ID, "在场每5个角色回合结束，推进自身行动条15%", "turn-end", "any", SkillFWOpGauge)
		gauge.Value = SkillAllValue{Basis: "flat", Numerator: 150, Denominator: 1}
		gauge.Period = 5
		gauge.TriggerClock = "field-turn-end"
		effects = append(effects, gauge)
		tagPrefix := itoa32(key.ID)
		effects = append(effects,
			skillAllPart03FieldAttr(key.ID, "每经过6回合，提升自身攻击10%", tagPrefix+"-atk", config.BuffAttrAtkVary, 100, 6),
			skillAllPart03FieldAttr(key.ID, "每经过6回合，提升自身速度5%", tagPrefix+"-spd", config.BuffAttrSpdVary, 50, 6),
			skillAllPart03FieldAttr(key.ID, "每经过6回合，受行动条减少效果降低3%", tagPrefix+"-knock", SkillAllAttrGaugeKnockReduce, 3, 6),
			skillAllPart03FieldAttr(key.ID, "每经过6回合，提升自身状态抗性4%", tagPrefix+"-res", config.BuffAttrRes, 40, 6),
		)
	case 115000024:
		cleanse := skillAllPart03EventEffect(key.ID, "自身每2次回合结束时，为自身清除2个减益状态", "turn-end", "actor", SkillFWOpCleanse)
		cleanse.Count = 2
		cleanse.Period = 2
		cleanse.TriggerClock = "owner-turn-end"
		effects = append(effects, cleanse)
		tagPrefix := itoa32(key.ID)
		effects = append(effects,
			skillAllPart03FieldAttr(key.ID, "每经过5回合，提升自身攻击10%", tagPrefix+"-atk", config.BuffAttrAtkVary, 100, 5),
			skillAllPart03FieldAttr(key.ID, "每经过5回合，提升自身速度5%", tagPrefix+"-spd", config.BuffAttrSpdVary, 50, 5),
			skillAllPart03FieldAttr(key.ID, "每经过5回合，受行动条减少效果降低3%", tagPrefix+"-knock", SkillAllAttrGaugeKnockReduce, 3, 5),
		)
	case 115000025:
		cleanse := skillAllPart03EventEffect(key.ID, "自身每2次回合开始时，为自身清除1个减益状态", "turn-start", "actor", SkillFWOpCleanse)
		cleanse.Count = 1
		cleanse.Period = 2
		cleanse.TriggerClock = "owner-turn-start"
		effects = append(effects, cleanse)
		tagPrefix := itoa32(key.ID)
		effects = append(effects,
			skillAllPart03FieldAttr(key.ID, "每经过6回合，提升自身攻击10%", tagPrefix+"-atk", config.BuffAttrAtkVary, 100, 6),
			skillAllPart03FieldAttr(key.ID, "每经过6回合，提升自身速度5%", tagPrefix+"-spd", config.BuffAttrSpdVary, 50, 6),
			skillAllPart03FieldAttr(key.ID, "每经过6回合，受行动条减少效果降低3%", tagPrefix+"-knock", SkillAllAttrGaugeKnockReduce, 3, 6),
			skillAllPart03FieldAttr(key.ID, "每经过6回合，提升自身状态抗性4%", tagPrefix+"-res", config.BuffAttrRes, 40, 6),
		)
	case 115000026:
		cleanse := skillAllPart03EventEffect(key.ID, "每7个回合结束净化自身2减益", "turn-end", "any", SkillFWOpCleanse)
		cleanse.Count = 2
		cleanse.Period = 7
		cleanse.TriggerClock = "global-turn-end"
		effects = append(effects, cleanse)
	case 115000031:
		tagPrefix := itoa32(key.ID)
		effects = append(effects,
			skillAllPart03FieldAttr(key.ID, "每经过5回合，提升自身攻击10%", tagPrefix+"-atk", config.BuffAttrAtkVary, 100, 5),
			skillAllPart03FieldAttr(key.ID, "每经过5回合，提升自身速度5%", tagPrefix+"-spd", config.BuffAttrSpdVary, 50, 5),
			skillAllPart03FieldAttr(key.ID, "每经过5回合，受行动条减少效果降低3%", tagPrefix+"-knock", SkillAllAttrGaugeKnockReduce, 3, 5),
		)
		cleanse := skillAllPart03EventEffect(key.ID, "自身每2次回合结束时，为自身清除2个减益状态", "turn-end", "actor", SkillFWOpCleanse)
		cleanse.Count = 2
		cleanse.Period = 2
		cleanse.TriggerClock = "owner-turn-end"
		effects = append(effects, cleanse)
	case 115000032:
		gauge := skillAllPart03EventEffect(key.ID, "敌方回合结束时，推进自身行动条5%", "turn-end", "actor-enemy", SkillFWOpGauge)
		gauge.Value = SkillAllValue{Basis: "flat", Numerator: 50, Denominator: 1}
		effects = append(effects, gauge)
		tagPrefix := itoa32(key.ID)
		effects = append(effects,
			skillAllPart03FieldAttr(key.ID, "每经过6回合，提升自身攻击10%", tagPrefix+"-atk", config.BuffAttrAtkVary, 100, 6),
			skillAllPart03FieldAttr(key.ID, "每经过6回合，提升自身速度5%", tagPrefix+"-spd", config.BuffAttrSpdVary, 50, 6),
			skillAllPart03FieldAttr(key.ID, "每经过6回合，受行动条减少效果降低3%", tagPrefix+"-knock", SkillAllAttrGaugeKnockReduce, 3, 6),
			skillAllPart03FieldAttr(key.ID, "每经过6回合，提升自身状态抗性4%", tagPrefix+"-res", config.BuffAttrRes, 40, 6),
		)
		cleanse := skillAllPart03EventEffect(key.ID, "自身每2次回合开始时，为自身清除1个减益状态", "turn-start", "actor", SkillFWOpCleanse)
		cleanse.Count = 1
		cleanse.Period = 2
		cleanse.TriggerClock = "owner-turn-start"
		effects = append(effects, cleanse)
	case 115000033:
		cleanse := skillAllPart03EventEffect(key.ID, "在场每7个回合结束时，为自身清除2个减益状态", "turn-end", "any", SkillFWOpCleanse)
		cleanse.Count = 2
		cleanse.Period = 7
		cleanse.TriggerClock = "field-turn-end"
		effects = append(effects, cleanse)
		tagPrefix := itoa32(key.ID)
		effects = append(effects,
			skillAllPart03FieldAttr(key.ID, "每经过6回合，提升自身攻击10%", tagPrefix+"-atk", config.BuffAttrAtkVary, 100, 6),
			skillAllPart03FieldAttr(key.ID, "每经过6回合，提升自身速度5%", tagPrefix+"-spd", config.BuffAttrSpdVary, 50, 6),
			skillAllPart03FieldAttr(key.ID, "每经过6回合，受行动条减少效果降低3%", tagPrefix+"-knock", SkillAllAttrGaugeKnockReduce, 3, 6),
			skillAllPart03FieldAttr(key.ID, "每经过6回合，提升自身状态抗性4%", tagPrefix+"-res", config.BuffAttrRes, 40, 6),
		)
		gauge := skillAllPart03EventEffect(key.ID, "在场每5个角色回合结束，推进自身行动条15%", "turn-end", "any", SkillFWOpGauge)
		gauge.Value = SkillAllValue{Basis: "flat", Numerator: 150, Denominator: 1}
		gauge.Period = 5
		gauge.TriggerClock = "field-turn-end"
		effects = append(effects, gauge)
	case 115000034:
		cleanse := skillAllPart03EventEffect(key.ID, "敌方每4个回合结束时，为自身清除1个减益状态", "turn-end", "actor-enemy", SkillFWOpCleanse)
		cleanse.Count = 1
		cleanse.Period = 4
		cleanse.TriggerClock = "opponent-turn-end"
		effects = append(effects, cleanse)
	case 115000035:
		gauge := skillAllPart03EventEffect(key.ID, "敌方回合结束时，推进自身行动条5%", "turn-end", "actor-enemy", SkillFWOpGauge)
		gauge.Value = SkillAllValue{Basis: "flat", Numerator: 50, Denominator: 1}
		effects = append(effects, gauge)
		cleanse := skillAllPart03EventEffect(key.ID, "自身每2次回合开始时，为自身清除1个减益状态", "turn-start", "actor", SkillFWOpCleanse)
		cleanse.Count = 1
		cleanse.Period = 2
		cleanse.TriggerClock = "owner-turn-start"
		effects = append(effects, cleanse)
	case 115000036:
		gauge := skillAllPart03EventEffect(key.ID, "每5角色回合结束自推15%", "turn-end", "any", SkillFWOpGauge)
		gauge.Value = SkillAllValue{Basis: "flat", Numerator: 150, Denominator: 1}
		gauge.Period = 5
		gauge.TriggerClock = "global-turn-end"
		effects = append(effects, gauge)
		selfCleanse := skillAllPart03EventEffect(key.ID, "自身每2次回合结束净化2", "turn-end", "actor", SkillFWOpCleanse)
		selfCleanse.Count = 2
		selfCleanse.Period = 2
		selfCleanse.TriggerClock = "owner-turn-end"
		effects = append(effects, selfCleanse)
	}
	if key.ID == 115000026 || key.ID == 115000036 {
		tagPrefix := itoa32(key.ID)
		effects = append(effects,
			skillAllPart03DerivedAttr(skillAllPart03EventEffect(key.ID, "每6回合自身攻击10%", "turn-end", "any", SkillFWOpDeriveAttr), tagPrefix+"-atk", config.BuffAttrAtkVary, 100, 6, "global-turn-end"),
			skillAllPart03DerivedAttr(skillAllPart03EventEffect(key.ID, "每6回合自身速度5%", "turn-end", "any", SkillFWOpDeriveAttr), tagPrefix+"-spd", config.BuffAttrSpdVary, 50, 6, "global-turn-end"),
			skillAllPart03DerivedAttr(skillAllPart03EventEffect(key.ID, "每6回合自身状态抗性4%", "turn-end", "any", SkillFWOpDeriveAttr), tagPrefix+"-res", config.BuffAttrRes, 40, 6, "global-turn-end"),
			// 「受行动条减少效果降低 3%」：t38 的 engine_timeline.go:245 真实 consumer 读派生账本的
			// SkillAllAttrGaugeKnockReduce 轴（原比例刻度，3% 记 3，由 consumer ×10 转千分比并封顶 1000‰）。
			skillAllPart03DerivedAttr(skillAllPart03EventEffect(key.ID, "每6回合受行动条减少效果降低3%", "turn-end", "any", SkillFWOpDeriveAttr), tagPrefix+"-knock", SkillAllAttrGaugeKnockReduce, 3, 6, "global-turn-end"),
		)
	}
	return SkillAllRule{Effects: effects}, true
}

// skillAllPart03TransferRule 接 15004384 / 15009584 的转移句。
// Count 是冻结的作者解释（共享层不从原文反推）：15004384 原文只说“转移给全体敌方目标”，
// 未给个数，故按“按敌人顺序每人最多 1 条”冻结为 Count=1，全体由 Audience 表达；
// 15009584 原文“全部增益”直接给全量，Count=-1。
// 15009584 的「冲天拳」named reaction 仍缺 ReactionStage∈[2,4] 原证，本函数不接反应。
func skillAllPart03TransferRule(key SkillFWSkillKey) (SkillAllRule, bool) {
	if key.Level != 1 || (key.Space != SkillFWSpaceSkillOverview && key.Space != SkillFWSpaceEnemy) {
		return SkillAllRule{}, false
	}
	if key.ID != 15004384 && key.ID != 15009584 {
		return SkillAllRule{}, false
	}
	if key.ID == 15004384 {
		e := SkillAllEffect{
			Source:       skillAllPart03PrimitiveSource(key.ID, "将自身的弱化效果转移给全体敌方目标"),
			Phase:        "after-hit",
			Audience:     "enemies",
			Condition:    SkillAllCondition{Subject: "self", Kind: "always"},
			Chance:       1000,
			Action:       SkillFWOpTransferStatus,
			TransferFrom: "self",
			TransferKind: "debuff",
			Count:        1,
		}
		return SkillAllRule{Effects: []SkillAllEffect{e}}, true
	}
	e := SkillAllEffect{
		Source:       skillAllPart03PrimitiveSource(key.ID, "将目标附带的全部增益状态转移至自身"),
		Phase:        "after-hit",
		Audience:     "self",
		Condition:    SkillAllCondition{Subject: "selected", Kind: "has-buff"},
		Chance:       1000,
		Action:       SkillFWOpTransferStatus,
		TransferFrom: "primary",
		TransferKind: "buff",
		Count:        -1,
	}
	return SkillAllRule{Effects: []SkillAllEffect{e}}, true
}

// skillAllPart03AtkUpRule 接 15200495 的**两句**原文：“受到攻击后，为队友赋予攻击力上升，
// 在下次攻击后解除。”授予与解除是同一来源身份的两端（同一 ApplyTag），不是两个状态。
//
// 原表绑定（tools/query_config.py 只读查询，未改配表）：
//   - SkilloverviewData 15200495：isPassive=1/skillPos=0/maxLevel=1/lv1Desc2=50999001；
//   - BuffstateData 50000001：bsType=1/bsInfluence=1/buffItemShow=50999001/bsIcon=buff_atkup
//     —— 这才是〈攻击力上升〉的真实状态行，授予只能用它；
//   - ItemshowData 50999001：name=“攻击力上升”、description=“攻击力上升50%”
//     （I18nData_Xls.lua:11713 Itemshow_description_50999001）；
//   - 幅度：该状态没有数值列，50% 是原表描述文本，由 config.BuffModifiersForState
//     （config/buff_modifier.go:336，buffItemShow→ItemshowData.description）解析成
//     atkVary=500‰ ⇒ 真实 +50%。故 50% 是**原表数值**，不是 Go 注释口径，本区不硬编码倍率。
//   - 同号不同表：BuffstateData **50999001** 是另一行（bsInfluence=5001/无敌/
//     buffItemShow=50999501），与 Itemshow 50999001 只是数字相同，绝不能拿它当 StateID。
//   - bsAddEffect=7000101 在 BuffeffectData 导出里查无此行，不作幅度依据（本规则也不需要）。
//
// 寿命“在下次攻击后解除”按受益者作用域：解除是 StateSource=tagged-holder 的 RemoveStatus，
// 只认这条规则自己打的 tag，且在受益者**自己的下一次攻击** after-cast（event.Attack 门）时清；
// 纯辅助/治疗施法（Plan.Attack=false）不提前清，创建该实例的那次施法不自耗（共享层 CreatedCast 判定）。
// 生产者在受益者攻击前阵亡时能否执行，取决于共享执行端的 dead-owner 放行
// （skillall_shared.go 的 owner.IsDead 提前返回），该项由 core 统一处理，本区不改共享文件。
const skillAllPart03AtkUpTag = "s15200495-atkup"

// skillAllPart03AtkUpClause 是 15200495 两句原文的完整串。该技能已由 AtkUpRule 正式发布
// （B01 落地），因此不再登记进 skillAllPart03PrimitiveClause 从句表：否则同一个 ID 会同时以
// 「已发布 typed 规则」和「待补从句」两种身份出现，台账无论取哪一侧都会被判不一致。
// 来源口径不变（仍是 I18n 精确源、hash/version 同全表），只是归属到本规则自己。
const skillAllPart03AtkUpClause = "受到攻击后，为队友赋予攻击力上升，在下次攻击后解除。"

// skillAllPart03AtkUpSource 给 AtkUpRule 的两句提供同形状来源（AdoptedInterpretation 取整句）。
func skillAllPart03AtkUpSource(part string) SkillFWSourceRef {
	return SkillFWSourceRef{
		Kind:                  SkillFWSrcI18nExact,
		Path:                  "Skilloverview_lv1Desc_15200495:" + part,
		Hash:                  "unknown",
		Version:               skillAllPart03I18nVersion,
		ModifiedStatus:        "unknown",
		AdoptedInterpretation: skillAllPart03AtkUpClause,
		State:                 SkillFWEvVerified,
	}
}

func skillAllPart03AtkUpRule(key SkillFWSkillKey) (SkillAllRule, bool) {
	if key.Level != 1 || (key.Space != SkillFWSpaceSkillOverview && key.Space != SkillFWSpaceEnemy) {
		return SkillAllRule{}, false
	}
	if key.ID != 15200495 {
		return SkillAllRule{}, false
	}
	grant := SkillAllEffect{
		Source:    skillAllPart03AtkUpSource("受到攻击后，为队友赋予攻击力上升"),
		Phase:     "event",
		Event:     "hit",
		OwnerRole: "target",
		Audience:  "other-allies",
		Condition: SkillAllCondition{Subject: "self", Kind: "always"},
		Chance:    1000,
		Action:    SkillFWOpApplyStatus,
		StateID:   50000001,
		ApplyTag:  skillAllPart03AtkUpTag,
	}
	remove := SkillAllEffect{
		Source:      skillAllPart03AtkUpSource("在下次攻击后解除"),
		Phase:       "event",
		Event:       "after-cast",
		OwnerRole:   "actor-other-ally",
		Audience:    "event-actor",
		Condition:   SkillAllCondition{Subject: "self", Kind: "attack"},
		Chance:      1000,
		Action:      SkillFWOpRemoveStatus,
		StateSource: "tagged-holder",
		ApplyTag:    skillAllPart03AtkUpTag,
		Count:       -1,
	}
	return SkillAllRule{Effects: []SkillAllEffect{grant, remove}}, true
}

// skillAllPart03AppendCastRule 接 15910701 的第三句：“若除自身外己方目标全部死亡则追加攻击1次。”
//
// 原表绑定（tools/query_config.py 只读；未改配表）：
//   - SkilloverviewData 15910701（batch02 前 server/combat 全树 grep 无 producer）：
//     isPassive=0 / skillPos=1 / maxLevel=1 / targetNum=1 / cost=0 / cpGain=0 /
//     lv1Desc2=50999802 / level1=[11910701]；lv1Desc 逐字「…对单体敌方目标造成伤害，
//     对目标造成电击状态，持续1回合。若除自身外己方目标全部死亡则追加攻击1次。」
//   - 11910701 是 **SkillsumData** 行（skillType=1/boxType=1/targetOnly=1/targetAmount=1/
//     floorBranch=13910701），不是新技能；12200710 是 **SkillshowData** 行（note=阵线之鹰atk1、
//     aniName=atk_1、additionEffect/fireEvt/appendEvt 全是演出字段），也不是新技能。
//     SkillbranchData 13910701={Skills:[12200710],SkillsSeg:[1]} 只是 sum 的分支**演出**映射 ⇒
//     “追加攻击”是**同一原技能 15910701 再执行一次**，不是执行 12200710 这个演出 id。
//   - 电击 = ItemshowData 50999802（回合开始造成攻击力30%伤害、无视70%防御）；
//     真实 Buffstate 行由既有 Desc2/ActiveBuffSpecs 通道按 itemshow 选择，本区不新造 state。
//
// 条件侧：“除自身外己方目标全部死亡”用共享已冻结谓词 other-ally-alive-count-below=1
// （skillall_values.go:71-83：只数**同 side、当前存活、排除自身**的 roster，不是初始槽位记忆）。
// 解释边界：空 roster（己方只有自身）⇒ count=0<1 ⇒ 字面为真；原表/原句没有空队用例，
// 本区按字面取真并在此记录，不为此新造谓词、也不改 skillall_values.go。
//
// 执行侧：追加的是**同一原技能的完整 native cast**，由 core 的 AppendCast 薄接口执行，
// 落在既有 extra-action 域（isExtraAction：不收费/不写 CD/不充能/不递归，
// skillfw_live_cast.go:302-329、819-880），投影为 ADDITION 段（Stageparam=4）；
// 明确**不是** ExtraTurn、不是裸伤害、不是计数占位。
func skillAllPart03AppendCastRule(key SkillFWSkillKey) (SkillAllRule, bool) {
	if key.Level != 1 || (key.Space != SkillFWSpaceSkillOverview && key.Space != SkillFWSpaceEnemy) {
		return SkillAllRule{}, false
	}
	if key.ID != 15910701 {
		return SkillAllRule{}, false
	}
	appendCast := SkillAllEffect{
		Source:      skillAllPart03PrimitiveSource(key.ID, "若除自身外己方目标全部死亡则追加攻击1次"),
		Phase:       "after-state",
		Audience:    "primary",
		Condition:   SkillAllCondition{Subject: "self", Kind: "other-ally-alive-count-below", Value: 1},
		Chance:      1000,
		Action:      SkillFWOpAppendCast,
		AppendSkill: SkillFWLiveSkillKey(key.Space == SkillFWSpaceEnemy, key.ID, key.Level),
		Count:       1,
		AppendStage: 4,
	}
	return SkillAllRule{Effects: []SkillAllEffect{appendCast}}, true
}

// skillAllPart03CritLifetimeRule 接 15009087：未暴击则叠一层来源作用域的暴击率 +12%，
// 暴击后只清这一层。lv1Passive 50090807/50090809 实测 bsInfluence=20101、无任何数值列，
// 故数值只取原文，不挂假 BuffstateData、不造 StateID。
func skillAllPart03CritLifetimeRule(key SkillFWSkillKey) (SkillAllRule, bool) {
	if key.Level != 1 || (key.Space != SkillFWSpaceSkillOverview && key.Space != SkillFWSpaceEnemy) {
		return SkillAllRule{}, false
	}
	if key.ID != 15009087 {
		return SkillAllRule{}, false
	}
	gain := SkillAllEffect{
		Source:    skillAllPart03PrimitiveSource(key.ID, "未暴击增加暴击率12%"),
		Phase:     "event",
		Event:     "hit",
		OwnerRole: "actor",
		Audience:  "self",
		Condition: SkillAllCondition{Subject: "self", Kind: "not-critical"},
		Chance:    1000,
		Action:    SkillFWOpDeriveAttr,
		ApplyTag:  "s15009087-crit",
		AttrEnum:  config.BuffAttrCrit,
		Value:     SkillAllValue{Basis: "flat", Numerator: 1200, Denominator: 1},
	}
	clear := SkillAllEffect{
		Source:    skillAllPart03PrimitiveSource(key.ID, "发生暴击后清除"),
		Phase:     "event",
		Event:     "hit",
		OwnerRole: "actor",
		Audience:  "self",
		Condition: SkillAllCondition{Subject: "self", Kind: "critical"},
		Chance:    1000,
		Action:    SkillFWOpClearDerived,
		ApplyTag:  "s15009087-crit",
	}
	return SkillAllRule{Effects: []SkillAllEffect{gain, clear}}, true
}
