package combat

// SkillAllPart03Rules 是 part03 的唯一入口：只按精确 (namespace, overview, level)
// 返回本区作者输入，其它键一律 false（不借邻级、不合并敌方/技能空间）。
// 无授予条目的规则定义不装备任何单位；两命名空间各自显式登记，授予证据仍独立保留。
// 输入 CombatSkill 是静态深拷贝；本函数不读战内 HP/CP/BUFF、不初始化随机、无副作用。
func SkillAllPart03Rules(key SkillFWSkillKey, sk CombatSkill) (SkillAllRule, bool) {
	// PART03 bulk exact-level conditional status group. The existing dispel table
	// and this conditional status rule both belong to the same skill, so combine
	// their separately owned effects in the single part03 provider entry.
	if cond, ok := skillsBulkPart03PhoenixConditionRule(key, sk); ok {
		if base, exists := skillAllPart03Table[key]; exists {
			merged := base
			merged.Effects = append(append([]SkillAllEffect(nil), base.Effects...), cond.Effects...)
			return merged, true
		}
		return cond, true
	}
	if key.ID == 15200493 {
		return skillAllPart03CorrosionRule(key)
	}
	if key.ID == 15108806 || key.ID == 15108899 {
		return skillAllPart03CommandRule(key)
	}
	if key.ID == 115000012 || key.ID == 115000014 {
		return skillAllPart03LastStandRule(key)
	}
	// t33 原语接线：A2 独立周期时钟、B TransferStatus、C 源作用域寿命。
	if rule, ok := skillAllPart03ClockRule(key); ok {
		return rule, true
	}
	if rule, ok := skillAllPart03TransferRule(key); ok {
		return rule, true
	}
	if rule, ok := skillAllPart03CritLifetimeRule(key); ok {
		return rule, true
	}
	// 15910701（batch02）：除自身外己方目标全部死亡时，同一原技能追加攻击 1 次。
	if rule, ok := skillAllPart03AppendCastRule(key); ok {
		return rule, true
	}
	// 15200495：授予（受击→队友攻击上升）与解除（受益者下次攻击后按 tag+holder 作用域清）同一规则两条效果。
	if rule, ok := skillAllPart03AtkUpRule(key); ok {
		return rule, true
	}
	rule, ok := skillAllPart03Table[key]
	if !ok {
		return SkillAllRule{}, false
	}
	return rule, true
}

func init() {
	SkillAllRegisterPartition("part03", SkillAllPart03Rules)
}

// skillAllPart03Keys 返回本区已注册的精确键（稳定顺序由行表构造保证），
// 供台账导出与测试枚举使用；不参与生产路径。
func skillAllPart03Keys() []SkillFWSkillKey {
	out := make([]SkillFWSkillKey, 0, len(skillAllPart03Rows))
	for _, row := range skillAllPart03Rows {
		out = append(out, SkillFWSkillKey{Space: SkillFWSpaceSkillOverview, ID: row.Overview, Level: row.Level})
	}
	// 15910701（batch02）由 lead 定向同步台账后登记：ALL_SKILLS_PART03.csv overview:15910701
	// verdict=authored_new（status=partial_appendcast_authored_pending_gate）。仅作者规则已接，
	// 共享 AppendCast 执行器与工程门仍待；不因此宣称整技能完成。
	// 15105699（batch07）：只补真缺的「解除2个增益」一句（after-action/Dispel Count2）；
	// 同句「击退15%」已由 skilltext.EnemyKnockFor/t113 唯一消费，本区不重复、不加 Gauge。
	for _, id := range []int32{15002585, 15105699, 15108806, 15108899, 15200493, 115000012, 115000014,
		115000026, 115000036, 15004384, 15009584, 15009087, 15200495, 15910701} {
		out = append(out, SkillFWLiveSkillKey(false, id, 1), SkillFWLiveSkillKey(true, id, 1))
	}
	// 115000021-115000025 / 115000031-115000035：服务端 EnemyData.admissionSkill 是唯一直接授予边，
	// 调查台账的 owner=no_direct_owner/indirect 也不存在玩家技能引用，因此只登记
	// enemy space；不凭同族 026/036 的兼容键给玩家侧造 owner。
	for _, id := range []int32{115000021, 115000022, 115000023, 115000024, 115000025,
		115000031, 115000032, 115000033, 115000034, 115000035} {
		out = append(out, SkillFWLiveSkillKey(true, id, 1))
	}
	// 15401313（batch14）/ 15401314（batch15）：只补真缺的自身状态句「赋予自身〈状态命中上升〉状态，持续 1 回合」
	// （before-hit/self/ApplyStatus 50000389/持续 1）。授予证据：ExclusiveweaponlevellinkData
	// 4013020（level=20）skillChange=[15401312,15401313]；4013030（level=30）skillChange=[15401313,15401314]。
	// 只登记 overview 空间 L1-L6：两个 ID 在敌方空间都没有授予证据，不登记 enemy（避免造幽灵键）；
	// 同技能的伤害/〈速度下降〉/〈束缚〉仍由既有 Desc2 通道消费 ⇒ 台账只能记 authored_new/仅 self 句 partial，
	// 不因此宣称整个技能完成。
	for _, ov := range []int32{15401313, 15401314} {
		for lv := int32(1); lv <= 6; lv++ {
			out = append(out, SkillFWLiveSkillKey(false, ov, lv))
		}
	}
	return out
}
