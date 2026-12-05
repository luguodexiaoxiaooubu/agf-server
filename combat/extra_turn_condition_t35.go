package combat

// t35/D1：追加回合的**条件语法**（取代 t39 的「不可求值词黑名单」裸表）。
//
// 为什么必须换：t39 只有一张 10 词的不可求值表，未覆盖「偏斜 / 每进行N次 / RANK /
// 若…处于〈X〉状态」，于是这些句子的条件完全不满足时也落到 default「主语省略=自身」
// 直接下发（t35 实测：15006093/15021703/15016204/15401204/15903802 五技能全部
// extraTurnQueue=[bilibili_7912#1]）。
//
// 三条判定纪律（每条都有语料证据，见 docs/analysis/.../mechanism_d1_d5_impl_v1）：
//  1. **条件词不是黑名单**：「若…暴击」是可求值条件（15005804/15009086 已按 RequireCrit
//     正确工作），把它整词拉黑会造成回归；因此先识别条件族，再判断剩余不可求值词。
//  2. **「同时 / 并 / 之后 / 其后 / 此后」不是条件引入词**：150139xx 族「…同时使自身获得
//     〈追加回合〉」的 若 只管前面的免疫/清减益，追加回合是并列条款；15004785「之后使自身
//     获得追加回合」同理。语料里这两族共 9+ 格，全拉黑会错杀。
//  3. **「形态」不是条件词**：「在攻城形态和特种形态之间切换，并获得追加回合」的形态切换
//     就是技能动作本身；「特种形态下…击杀目标时获得追加回合」的形态是该技能的存在前提
//     （形态→技能的可用性由 SkillsumData.stParam/morph 绑定）。语料 62 格，全拉黑会错杀 14 技能。
//
// 求值失败的处置一律是**不下发**（fail-closed），并登记原因；禁止用 id 白名单兜。

import (
	"strings"

	"server/config"
)

// t35CondKind 一个追加回合条款的附加条件种类。
type t35CondKind int

const (
	// t35CondNone 条款对「发放追加回合」本身没有附加条件（并列/顺序叙述）。
	t35CondNone t35CondKind = iota
	// t35CondUnevaluable 条款有附加条件，但当前没有可求值载体 ⇒ 不得下发。
	t35CondUnevaluable
	t35CondKill
	t35CondTeamDebuff
	t35CondCrit
	t35CondMultiCrit
	// t35CondTargetState 「若攻击后目标处于〈X〉状态」：X 用本技能自己的 Desc2 spec 名解析。
	t35CondTargetState
	// t35CondAllEnemiesDebuffed 「攻击后若全体敌方目标均处于减益状态」。
	t35CondAllEnemiesDebuffed
	// t35CondAnyTargetDebuffMin 「攻击后若有目标减益状态数目大于等于 N 个」。
	t35CondAnyTargetDebuffMin
	// t35CondSelfEnergy 自身能量条件（=N 或比较式）。
	t35CondSelfEnergy
	// t82CondCastDeflected 「本次攻击产生偏斜时」（施放方聚合）：引擎已有偏斜事实，
	// 复用 SkillExecutionResult.DeflectedUnits，**不重掷**（t81 §2.1 A1）。
	t82CondCastDeflected
	// t82CondAllyExtraAttackThreshold 「队友每进行 N 次追加攻击后」：引擎已有追加攻击事件
	// （t60Action{Stageparam:4}），由 t82NoteExtraAttackLocked 在计数事件上发放，
	// **不在施放时**发放（t81 §2.2）。
	t82CondAllyExtraAttackThreshold
)

// t35ExtraTurnRule 解析结果。Conds 为空表示无条件；含 t35CondUnevaluable 表示不可求值。
type t35ExtraTurnRule struct {
	Conds     []t35CondKind
	StateName string // t35CondTargetState 用
	DebuffMin int32  // t35CondAnyTargetDebuffMin 用（原文被掩码时保持 0）
	EnergyOp  string // =, >=, >, <, <=（t35CondSelfEnergy 用）
	EnergyVal int32
	// AdditionThreshold 是「每进行 N 次追加攻击」的 N（掩码/非数字时保持 0 ⇒ 不可求值）。
	AdditionThreshold int32
	// RankNeed 是条款里的 RANK 门（「RANK5后」⇒ 5）；0 表示无 RANK 门。
	// rank 数值不在战斗快照里 ⇒ 该门在生产不可求值（t82RankAtLeast 恒 false）。
	RankNeed int32
	Why      string // 不可求值/无法解析的原因，写日志用
}

func (r t35ExtraTurnRule) has(k t35CondKind) bool {
	for _, c := range r.Conds {
		if c == k {
			return true
		}
	}
	return false
}

// t35GrantPhrases 判定「发放追加回合」的动词短语（按出现位置取最早的一个）。
var t35GrantPhrases = []string{
	"使自身获得〈追加回合", "使自身获得追加回合", "使自身获得追加回合〉",
	"自身获得〈追加回合", "自身获得追加回合",
	"使自身追加回合",
	"赋予自身〈追加回合", "赋予自身追加回合",
	"使目标获得〈追加回合", "使目标获得追加回合",
	"使除自身以外单体己方目标获得〈追加回合", "使除自身以外单体己方目标获得追加回合",
	"使除自身以外1名己方获得追加回合", "使除自身外1名己方获得追加回合",
	"使全体己方获得追加回合", "使全体己方目标获得追加回合",
	"使1名己方获得追加回合",
	// 无主语的「…时获得追加回合」（15006603「击杀目标时获得追加回合」）；
	// 取最早命中，故上面带主语的短语仍优先定位。
	"获得〈追加回合",
	"获得追加回合",
}

// t35GrantIndex 返回条款里「发放追加回合」动词短语的位置（取最早；找不到 -1）。
func t35GrantIndex(clause string) int {
	best := -1
	for _, p := range t35GrantPhrases {
		if i := strings.Index(clause, p); i >= 0 && (best < 0 || i < best) {
			best = i
		}
	}
	return best
}

// t35SequentialMarkers 说明「前面那句与发放是顺序/并列关系，不是条件」。
var t35SequentialMarkers = []string{"之后", "其后", "此后", "同时", "并"}

// t35UnevaluableMarkers 当前没有求值载体的条件词。命中即 fail-closed。
var t35UnevaluableMarkers = []string{
	"偏斜", "每进行", "RANK", "概率", "受到攻击", "命中时", "如果命中",
	"成功添加", "目标身上存在", "行动条为0", "行动条为 0", "回合结束", "每受到", "存在腐蚀", "存在〈腐蚀〉",
}

// t35ParseExtraTurnRule 从「含追加回合的那一句」解析附加条件（纯函数，便于逐条原文断言）。
func t35ParseExtraTurnRule(clause string) t35ExtraTurnRule {
	r := t35ExtraTurnRule{}
	clause = strings.TrimSpace(clause)
	if clause == "" {
		return r
	}
	gi := t35GrantIndex(clause)
	if gi < 0 {
		gi = len(clause)
	}
	pre := clause[:gi]

	// 1) 先认条件族（与发放位置无关的显式条件也要认，例如「击杀目标时获得追加回合」）。
	preLastComma := strings.LastIndexAny(pre, "，,")
	tail := pre
	if preLastComma >= 0 {
		tail = pre[preLastComma+1:]
	}
	tailSeq := false
	for _, m := range t35SequentialMarkers {
		if strings.HasPrefix(strings.TrimSpace(tail), m) {
			tailSeq = true
		}
	}
	// t199：并列词否决只在「无条件引入」时成立。原客户端把条件写成独立小句并以「时，」收尾，
	// 例如 15005804「…触发暴击时，本次攻击暴击伤害增加 50%，并使自身获得〈追加回合〉」——
	// 发放短语前的小句以「并使自身」开头（并列词），但它并列的是**条件句的结果子句**，
	// 条件仍是「触发暴击时」。结构判据（不绑具体措辞）：pre 里存在「时，/时,」则并列词不否决条件。
	if tailSeq && (strings.Contains(pre, "时，") || strings.Contains(pre, "时,")) {
		tailSeq = false
	}

	// 2) t82/D2：先认**引擎已有事件**的两族（t81 已证事件存在，只是没接线），
	//    命中后把这些词从「不可求值扫描」里摘掉，其余用词仍按原纪律 fail-closed：
	//    · 「偏斜」且**不是**「受到攻击产生偏斜」（后者是受击方被动，不走本主动通道）
	//      ⇒ 施放方聚合判定，载体 = 本次施放的真实偏斜事实（DeflectedUnits）；
	//    · 「每进行 N 次追加攻击」且 N 是真实数字 ⇒ 计数事件判定，载体 = Stageparam:4；
	//      N 被掩码/非数字时**不猜**，继续落进下面的不可求值扫描（15021703 的「＿」形态）。
	//    RANK 只在「每进行…追加攻击」分支内被摘除：它的语义由 RankNeed 承载
	//    （rank 数值不在战斗快照 ⇒ 生产恒 fail-closed）；其它句子的 RANK 仍不可求值。
	scanText := pre
	// t334：**偏斜在追加回合通道不可求值**。
	// 原文 15006093「本次攻击产生偏斜时，使自身获得〈追加回合〉」：引擎虽然有偏斜事实
	// （SkillExecutionResult.DeflectedUnits），但本通道从未实现该事实的求值分支，
	// 于是 t82CondCastDeflected 只被解析、无人消费 ⇒ fail-open：BOSS 施放后无条件拿到追加回合
	// （实测 TestT70NaturalD1DeflectBossWave「BOSS 偏斜条件被当成成立：queue=[0_-1#1]」、
	// TestT35D1ExtraTurnGatedByText「ov=15006093 … 追加回合=1 期望=0」）。
	// 偏斜的真实消费在条件事件族（t82 被动偏斜 CD 通路），与本通道无关；
	// 因此这里不摘「偏斜」出扫描集，让它落进下面的不可求值判定（fail-closed 不下发）。
	if strings.Contains(pre, "每进行") && strings.Contains(pre, "追加攻击") {
		if n, ok := t35IntAfter(pre, "每进行"); ok && n > 0 {
			r.Conds = append(r.Conds, t82CondAllyExtraAttackThreshold)
			r.AdditionThreshold = n
			r.RankNeed = t82RankNeedIn(pre)
			scanText = strings.ReplaceAll(scanText, "每进行", "")
			scanText = strings.ReplaceAll(scanText, "RANK", "")
			scanText = strings.ReplaceAll(scanText, "追加攻击", "")
		}
	}
	if len(r.Conds) > 0 {
		// 已由 t82 认出的条款不再重复参与「条件句未识别」判定，但仍要扫剩余不可求值词。
		pre = scanText
	}
	// 3) 不可求值词**先于**条件引入判定扫描：这些词本身就把条款变成「有触发载体才成立」
	//    （受到攻击 / 概率 / 偏斜 / 每进行N次 / RANK …）。例：15002102「受到攻击时增加 5 能量值
	//    并有 10% 的概率使自身获得〈追加回合〉」——它没有任何「若/时，」结构，但显然不能
	//    在主动施放时无条件给追加回合。
	for _, m := range t35UnevaluableMarkers {
		if strings.Contains(pre, m) {
			r.Conds = []t35CondKind{t35CondUnevaluable}
			r.Why = "不可求值条件词:" + m
			return r
		}
	}

	// 3) 条件引入判定：若/当 任意位置，或发放短语前紧贴「…时」/「…后」（末字判定，
	//    排除 之后/其后/此后 三个顺序词）。并列词（同时/并）优先否决。
	intro := false
	if !tailSeq {
		for _, m := range []string{"若", "当"} {
			if strings.Contains(pre, m) {
				intro = true
			}
		}
		// t199：原客户端把条件写成独立小句并以「时，」收尾——15005804「触发暴击时，本次攻击暴击
		// 伤害增加 50%，并使自身获得〈追加回合〉」。条件词由「…时，」引入（不是「若/当」），且
		// 发放短语前的末字是「自身」而不是「时」，旧规则因此漏判成无条件。这里按**结构**认定：
		// pre 里存在「时，/时,」小句即视为条件引入，不绑任何具体措辞。
		if strings.Contains(pre, "时，") || strings.Contains(pre, "时,") {
			intro = true
		}
		p2 := strings.TrimRight(strings.TrimSpace(pre), "，,")
		if strings.HasSuffix(p2, "时") {
			intro = true
		}
		if strings.HasSuffix(p2, "后") {
			seq := false
			for _, s := range []string{"之后", "其后", "此后"} {
				if strings.HasSuffix(p2, s) {
					seq = true
				}
			}
			if !seq {
				intro = true
			}
		}
	}

	if !intro {
		// t82：已由事件族（偏斜/每进行N次）认出的条款不得被「无条件」覆盖。
		if len(r.Conds) == 0 {
			r.Conds = []t35CondKind{t35CondNone}
		}
		return r
	}

	// 3) 识别条件族（只用 pre，避免把发放后的文字当条件）。
	if strings.Contains(pre, "击杀") || strings.Contains(pre, "击败") {
		r.Conds = append(r.Conds, t35CondKill)
	}
	if strings.Contains(pre, "己方目标处于减益") || strings.Contains(pre, "己方目标存在减益") {
		r.Conds = append(r.Conds, t35CondTeamDebuff)
	}
	if strings.Contains(pre, "至少两名目标造成暴击") || strings.Contains(pre, "至少两名目标暴击") {
		r.Conds = append(r.Conds, t35CondMultiCrit)
	} else if strings.Contains(pre, "暴击") {
		r.Conds = append(r.Conds, t35CondCrit)
	}
	if n, ok := t35StateNameIn(pre); ok {
		r.Conds = append(r.Conds, t35CondTargetState)
		r.StateName = n
	}
	if strings.Contains(pre, "全体敌方目标均处于减益") {
		r.Conds = append(r.Conds, t35CondAllEnemiesDebuffed)
	}
	if v, ok := t35IntAfter(pre, "减益状态数目大于等于"); ok {
		r.Conds = append(r.Conds, t35CondAnyTargetDebuffMin)
		r.DebuffMin = v
	}
	if op, v, ok := t35EnergyCondIn(pre); ok {
		r.Conds = append(r.Conds, t35CondSelfEnergy)
		r.EnergyOp, r.EnergyVal = op, v
	}

	if len(r.Conds) == 0 {
		// 有「若/时/后」但认不出任何条件族：同样不得当作无条件发放。
		r.Conds = []t35CondKind{t35CondUnevaluable}
		r.Why = "条件句未识别"
	}
	return r
}

// t35StateNameIn 取「处于〈X〉」/「存在〈X〉」里的 X（去掉标记符号）。
func t35StateNameIn(pre string) (string, bool) {
	for _, anchor := range []string{"处于", "存在"} {
		idx := strings.LastIndex(pre, anchor)
		if idx < 0 {
			continue
		}
		rest := pre[idx+len(anchor):]
		rest = strings.TrimSpace(rest)
		// 形如 〈防御力下降〉状态 / <防御力下降>状态 / 「防御力下降」状态
		open := -1
		var closeCh rune
		for i, ch := range rest {
			switch ch {
			case '〈':
				open, closeCh = i+len(string(ch)), '〉'
			case '<':
				open, closeCh = i+1, '>'
			case '「':
				open, closeCh = i+len(string(ch)), '」'
			}
			if open >= 0 {
				break
			}
		}
		if open < 0 {
			continue
		}
		body := rest[open:]
		if j := strings.IndexRune(body, closeCh); j > 0 {
			name := strings.TrimSpace(body[:j])
			if name != "" {
				return name, true
			}
		}
	}
	return "", false
}

// t35IntAfter 取「<anchor> N」里的 N（跳过全角空格与被掩码的 ＿）。
func t35IntAfter(s, anchor string) (int32, bool) {
	i := strings.Index(s, anchor)
	if i < 0 {
		return 0, false
	}
	v, ok := t35LeadingInt(s[i+len(anchor):])
	return v, ok
}

func t35LeadingInt(s string) (int32, bool) {
	s = strings.TrimLeft(s, " \u3000\t")
	n := int32(0)
	seen := false
	for _, ch := range s {
		if ch < '0' || ch > '9' {
			break
		}
		seen = true
		n = n*10 + (ch - '0')
	}
	return n, seen
}

// t35EnergyCondIn 解析「自身能量为 N」「能量 ≥/>/</≤ N」「能量达到 N」。
func t35EnergyCondIn(pre string) (string, int32, bool) {
	if !strings.Contains(pre, "能量") {
		return "", 0, false
	}
	for _, c := range []struct {
		ops []string
		op  string
	}{
		{[]string{"大于等于", ">=", "≥"}, ">="},
		{[]string{"小于等于", "<=", "≤"}, "<="},
		{[]string{"大于", ">"}, ">"},
		{[]string{"小于", "<"}, "<"},
		{[]string{"为", "达到", "="}, "="},
	} {
		for _, op := range c.ops {
			if i := strings.Index(pre, "能量"+op); i >= 0 {
				if v, ok := t35LeadingInt(pre[i+len("能量")+len(op):]); ok {
					return c.op, v, true
				}
			}
		}
	}
	return "", 0, false
}

// t35ResolveCondStates 把「若…处于〈X〉状态」的 X 解析成 stateID 集合。
//
// 不做全表名索引（配置层没有按名枚举的入口，且同名条目跨分片）；只在本技能**自己的
// Desc2 spec** 里找 ItemshowData.name == X 的那条——这正是原文「攻击后目标处于 X」
// 的自然载体：本技能刚给目标挂的就是 X。找不到 ⇒ 不可求值（返回 nil,false）。
func t35ResolveCondStates(ovID, level int32, name string) ([]int32, bool) {
	if name == "" {
		return nil, false
	}
	mgr := config.GetConfigManager()
	if mgr == nil {
		return nil, false
	}
	seen := map[int32]bool{}
	var out []int32
	for _, sp := range ActiveBuffSpecsForSkill(ovID, level) {
		st, ok := mgr.GetBuffState(sp.StateID)
		if !ok || st == nil || st.ItemShow <= 0 {
			continue
		}
		if is, ok2 := mgr.GetItemShow(st.ItemShow); ok2 && is != nil && strings.TrimSpace(is.Name) == name {
			if !seen[sp.StateID] {
				seen[sp.StateID] = true
				out = append(out, sp.StateID)
			}
		}
	}
	return out, len(out) > 0
}

// t35TargetHoldsAnyState 目标是否持有集合里任一状态。
func t35TargetHoldsAnyState(targets []*CombatFighter, states []int32) bool {
	set := map[int32]bool{}
	for _, s := range states {
		set[s] = true
	}
	for _, tgt := range targets {
		if tgt == nil {
			continue
		}
		for _, b := range tgt.Buffs {
			if b != nil && set[b.StateID] {
				return true
			}
		}
	}
	return false
}

// t35AllFoesDebuffed 全体敌方目标（存活）是否都至少带 1 个减益。
func (e *CombatEngine) t35AllFoesDebuffed(actor *CombatFighter) bool {
	if e == nil || actor == nil {
		return false
	}
	pool := e.Enemies
	if actor.Side == SideEnemy {
		pool = e.Players
	}
	n := 0
	for _, f := range pool {
		if f == nil || f.IsDead {
			continue
		}
		n++
		if t35DebuffCount(f) == 0 {
			return false
		}
	}
	return n > 0
}

// t35AnyFoeDebuffCountAtLeast 是否有敌方目标的减益数量 ≥ min。
func (e *CombatEngine) t35AnyFoeDebuffCountAtLeast(actor *CombatFighter, min int32) bool {
	if e == nil || actor == nil || min <= 0 {
		return false
	}
	pool := e.Enemies
	if actor.Side == SideEnemy {
		pool = e.Players
	}
	for _, f := range pool {
		if f == nil || f.IsDead {
			continue
		}
		if t35DebuffCount(f) >= min {
			return true
		}
	}
	return false
}

// t35DebuffCount 统计目标身上的减益数量（按 BuffstateData.bsType==2，结构化字段口径）。
func t35DebuffCount(f *CombatFighter) int32 {
	if f == nil {
		return 0
	}
	mgr := config.GetConfigManager()
	if mgr == nil {
		return 0
	}
	var n int32
	for _, b := range f.Buffs {
		if b == nil {
			continue
		}
		if st, ok := mgr.GetBuffState(b.StateID); ok && st != nil && st.Type == 2 {
			n++
		}
	}
	return n
}

// t35EnergyCondSatisfied 自身能量条件求值（= / >= / > / < / <=）。
func t35EnergyCondSatisfied(f *CombatFighter, op string, want int32) bool {
	if f == nil {
		return false
	}
	switch op {
	case "=":
		return f.CP == want
	case ">=":
		return f.CP >= want
	case ">":
		return f.CP > want
	case "<":
		return f.CP < want
	case "<=":
		return f.CP <= want
	}
	return false
}
