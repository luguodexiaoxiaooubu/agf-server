package combat

// t97：从**原始技能文案**里解析显式给出的护盾/治疗百分比系数。
//
// 为什么需要本文件（证据边界）：
//   - t28 报告 §5.2「12 个玩家护盾技能文案零百分比」的结论只覆盖 **JSON lvNDesc 通道**
//     （server/data/config/SkilloverviewData_Xls.json 的 lv1Desc..lv6Desc 仅约 52% 非空）。
//   - 原始 I18n 文案（client_dump/configs_lua/I18nData_Xls*.lua，
//     Skilloverview_lvNDesc_<overviewID>）是同一份真源的完整版，明确写有百分比，例如：
//     15006502《青金领域》S2 lv1：「为全体我方目标赋予 60% 自身防御力的〈防护罩〉状态，
//     持续 3 回合。」→ 基准 def、系数 0.60；
//     15004903 校医 S3 lv1：「为全体己方目标恢复 21.2% 自身最大生命值的血量。」
//     → 基准 self_maxhp、系数 0.212。
//   - 该通道在 config.ActiveDescFor 的 I18n 回落下被 skilltext.MaskNumbers 屏蔽数字
//     （config/skill.go:906-915，理由是保护两个未审计的宽正则数字解析器），
//     因此本文件**单独**读取未屏蔽原文（skilltext.DescForNear），不复用 ActiveDescFor。
//
// 有边界（禁止把模糊描述猜成数值）：
//   - 只认「数值% + 基准措辞 + 的〈防护罩〉」或「恢复 + 数值% + 基准措辞 + 血量/生命值」
//     这种紧贴模板，数值与基准之间只允许空白；
//   - 同一技能（同一作用域）解析出**多个不同数值**时视为多效果，整体判为不可用
//     （返回 ok=false），绝不取第一个充数；
//   - 引擎无承载能力的基准（护盾：自身已损失生命值/当前生命值/目标最大生命值；
//     治疗：造成伤害量=by_damage）不产出系数，只打一次性日志；
//   - 结果绝不写入 skillShieldRatios / skillHealRatios（两表必须保持空表，
//     TestT44_ProductionGuards_ZeroMagicNumbers / TestT32ProductionZeroMagicNumbersGuard 守护）。
//
// 回滚：AGF_TEXT_DESC=0 关闭 I18n 文案回落时，本解析器仍会尝试 JSON 文案（无屏蔽），
// 无显式百分比时自然返回 ok=false，行为回落到 t32 之前的「配表无系数」状态。

import (
	"log"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"server/config"
	"server/skilltext"
)

const (
	// t97PctUpperBound 百分比字面值上限（防脏数据；全表显式护盾/治疗百分比实测 ≤ 60）。
	t97PctUpperBound = 300.0

	t97BasisSelfMaxHP = "自身最大生命值"
	t97BasisSelfAtk   = "自身攻击力"
	t97BasisSelfDef   = "自身防御力"
)

var (
	// t97NumPat 非捕获的数值片段：捕获组由各模板显式书写，避免嵌套捕获组错位
	// （heal 模板曾因 t97NumPat 自带括号导致 basis 落到数值组，解析静默失效）。
	t97NumPat = `[0-9]+(?:\.[0-9]+)?`

	// t97ShieldPctRe 护盾显式系数模板：
	//   A) …赋予自身 25% 自身最大生命值的〈防护罩〉…      （数值在基准前）
	//   B) …为目标赋予自身最大生命值 40% 的〈防护罩〉…    （基准在数值前）
	//   C) …赋予自身 60% 攻击力的〈防护罩〉…              （t289：基准措辞省略「自身」，
	//      「自身」在数字前作主语。见 15003604/15001506/15009703/09704/15014104 的 I18n 原文）
	//
	// 三条分支之后都要求「的〈防护罩(状态)?〉」紧贴基准；`攻击力` 必须紧跟数字，
	// 不扩「防御力/最大生命值」的省略式（未取证形态）。比例全部来自原文，不写字面常量。
	t97ShieldPctRe = regexp.MustCompile(
		`(?:(` + t97NumPat + `)\s*%\s*(自身最大生命值|自身攻击力|自身防御力)|(自身最大生命值|自身攻击力|自身防御力)\s*(` + t97NumPat + `)\s*%|(?:自身)?\s*(` + t97NumPat + `)\s*%\s*(攻击力))\s*的\s*〈\s*防护罩(?:状态)?\s*〉`)

	// t97ShieldUnsupportedRe 形态合法但引擎无承载能力的护盾基准（只记日志，不产数值）。
	t97ShieldUnsupportedRe = regexp.MustCompile(
		`(?:(` + t97NumPat + `)\s*%\s*(自身已损失生命值|当前生命值|目标最大生命值|其最大生命值|受治疗目标最大生命值|受到恢复目标最大生命值)|(自身已损失生命值|当前生命值|目标最大生命值|其最大生命值|受治疗目标最大生命值|受到恢复目标最大生命值)\s*(` + t97NumPat + `)\s*%)\s*的\s*〈\s*防护罩\s*〉`)

	// t97HealPctRe 治疗显式系数模板：
	//   …恢复 21.2% 自身最大生命值的血量… / …恢复 10% 目标最大生命值。…
	// 只认「恢复」动词紧贴数值，排除「有 X% 的概率…」「受治疗量 X%」等非基量描述。
	t97HealPctRe = regexp.MustCompile(
		// t16(H2)：补「目标的已损失生命值 / 自身的已损失生命值」两种带「的」的原版措辞
		// （15010002 原文「恢复 30% 目标的已损失生命值的血量」）；长式样在前，避免被短式样截断。
		`恢复\s*(` + t97NumPat + `)\s*%\s*(自身最大生命值|自身攻击力|目标最大生命值|受治疗目标最大生命值|受到恢复目标最大生命值|其最大生命值|目标的已损失生命值|自身的已损失生命值|目标已损失生命值|已损失生命值)`)
)

// t97Cond 条款的触发条件类别（t54）。
//
// 只有「能用现有事件/状态精确表达」的条件才会出现在这里；其余条件前缀
// （时/后/若/击杀时/每/当/受到…）统一按 unsupported 处理：解析器返回 ok=false，
// 从生效路径排除，绝不无条件生效。
type t97Cond int

const (
	t97CondNone               t97Cond = iota // 无条件（原文无触发前缀）
	t97CondActorHPAtLeastHalf                // 若自身生命比例大于等于50%（施放时求值）
	t97CondActorHPBelowHalf                  // 若自身生命比例小于50%（施放时求值）
)

type t97RatioResult struct {
	ratio float64
	// shieldBasis / healBasis 二选一生效（取决于解析入口）。
	shieldBasis     ShieldBasis
	healBasis       HealBasis
	cond            t97Cond
	ok              bool
	unsupported     string // 非空 = 文案形态合法但基准不被承载/条件无承载（日志用）
	exactLevelTotal bool   // I18n exact source AND an approved original skill/level cell
}

// Shield provenance must not alias level 1 and 101. Other text caches retain their key.
type t97ShieldCell struct{ ovID, level int32 }

var (
	t97ShieldCache sync.Map // t97ShieldCell -> t97RatioResult
	t97HealCache   sync.Map
	t97Logged      sync.Map // 日志去重键 -> struct{}
)

func t97CacheKey(ovID, level int32) int64 {
	if level < 0 {
		level = 0
	}
	return int64(ovID)*100 + int64(level%100)
}

// t97TagRe 匹配文案里的富文本标签（<color=#E8700E>…</color>、<b> 等）。
var t97TagRe = regexp.MustCompile("<[^>]*>")

// t97StripTags 去掉富文本标签：I18n/JSON 文案把数值包在 <color=…> 里
// （如 "赋予<color=#BA8800> 60% </color>自身防御力的〈防护罩〉"），
// 不去标签则数值与基准措辞不相邻，紧贴模板无法匹配。
func t97StripTags(s string) string {
	return t97TagRe.ReplaceAllString(s, "")
}

// t97ShieldStateMarkerRe 匹配 I18n 原文里用 **ASCII 尖括号**写的状态名（t289）。
//
// 15003604 / 15001506 / 15014104 等技能的 I18n 把状态名写成 <防护罩状态>，15009703/09704 写成
// <防护罩>状态 —— 真富文本标签（<color=#E8700E>、<b>、</color>）里不会出现「防护罩」三个字，
// 因此「尖括号内含防护罩」是区分状态标记与真标签的充分边界。
var t97ShieldStateMarkerRe = regexp.MustCompile(`<[^<>]*防护罩[^<>]*>`)

// t97ShieldMarkerCanonical 是护罩状态名的规范形（与已有〈防护罩〉原文写法一致）。
const t97ShieldMarkerCanonical = "〈防护罩〉"

// t97ShieldText 把一条原文归一成**护罩取数专用**形态（t289）：
//
//  1. ASCII 状态标记 → 〈防护罩〉（只认尖括号内含「防护罩」的片段）；
//  2. 紧随其后的「状态」二字折叠掉（<防护罩>状态 与 <防护罩状态> 两种写法归一成一个规范形）；
//  3. 再走全局 t97StripTags 剥掉真富文本标签。
//
// 为什么必须「先归一后剥离」：t97TagRe 会把 <防护罩状态> 整段当 HTML 标签删掉，15003604 原文去
// 标签后「防护罩」三个字整个消失，紧贴模板永远不可能命中。
// 边界：本函数**只在护罩路径**使用（t97ShieldSkillTexts）；t97StripTags 的全局语义、
// 治疗链（t97HealPctRe/healTextRatioCondForSkill）与其它措辞判定看到的仍是旧剥离结果。
func t97ShieldText(raw string) string {
	s := t97ShieldStateMarkerRe.ReplaceAllString(raw, t97ShieldMarkerCanonical)
	s = strings.ReplaceAll(s, t97ShieldMarkerCanonical+"状态", t97ShieldMarkerCanonical)
	return t97StripTags(s)
}

// t97RawSkillTexts 返回该技能该等级的**原文**（未去标签、未归一）。
//
// 优先级：真机 I18n（skilltext.DescForNear，未屏蔽）优先；
// 仅当 I18n 缺失或 TextDescEnabled 关闭时，回退配表 JSON（ov.ActiveDescFor）。
func t97RawSkillTexts(ovID, level int32) []string {
	out := make([]string, 0, 1)
	if skilltext.TextDescEnabled() {
		if raw, ok := skilltext.DescForNear(ovID, level); ok && raw != "" {
			out = append(out, raw)
			return out
		}
	}
	if mgr := config.GetConfigManager(); mgr != nil {
		if ov, ok := mgr.GetSkillOverview(ovID); ok && ov != nil {
			if d := ov.ActiveDescFor(level); d != "" {
				out = append(out, d)
			}
		}
	}
	return out
}

// t97SkillTexts 返回该技能该等级可用的原文候选（同一份真源的两条通道，已去标签）。
//
// 行为与 t289 之前逐字一致：raw → t97StripTags → 去重后按顺序交给解析器。
func t97SkillTexts(ovID, level int32) []string {
	raws := t97RawSkillTexts(ovID, level)
	out := make([]string, 0, len(raws))
	for _, raw := range raws {
		clean := t97StripTags(raw)
		dup := false
		for _, prev := range out {
			if prev == clean {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, clean)
		}
	}
	return out
}

// t97ShieldSkillTexts 是护罩取数路径的文案入口（t289）：raw → 状态标记归一 → strip → 去重。
//
// 与 t97SkillTexts 的唯一差别就是多了一步 t97ShieldText 归一；这样 ASCII 标记形态的护罩原文
// 才能进同一条 t97ShieldPctRe，不新增平行解析器。
func t97ShieldSkillTexts(ovID, level int32) []string {
	raws := t97RawSkillTexts(ovID, level)
	out := make([]string, 0, len(raws))
	for _, raw := range raws {
		clean := t97ShieldText(raw)
		dup := false
		for _, prev := range out {
			if prev == clean {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, clean)
		}
	}
	return out
}

// Candidates retain the old order, normalization and first-source deduplication.
// The config getter may combine sources; it never grants exact-I18n permission.
type t97TextSource struct {
	text         string
	i18nExactKey bool
}

func t97ShieldTextSources(ovID, level int32) []t97TextSource {
	out := make([]t97TextSource, 0, 1)
	add := func(raw string, exact bool) {
		if raw == "" {
			return
		}
		clean := t97ShieldText(raw)
		for _, prev := range out {
			if prev.text == clean {
				return
			}
		}
		out = append(out, t97TextSource{text: clean, i18nExactKey: exact})
	}
	if skilltext.TextDescEnabled() {
		if raw, ok := skilltext.DescForNear(ovID, level); ok && raw != "" {
			exact, exactOK := skilltext.DescFor(ovID, level)
			add(raw, exactOK && exact == raw)
			return out
		}
	}
	if mgr := config.GetConfigManager(); mgr != nil {
		if ov, ok := mgr.GetSkillOverview(ovID); ok && ov != nil {
			add(ov.ActiveDescFor(level), false)
		}
	}
	return out
}

// N01/N02 reviewed level totals; only identities are registered, never ratios.
// I18nData_Xls.lua:24829-31,26195-97,26219-21,22343-48,22356-61.
// Current JSON descriptions have no shield percentages. Amount assertions bind
// this adjudication; future text changes require review. Lifetimes are separate.
var t97ShieldExactLevelTotal = map[t97ShieldCell]struct{}{
	// N03, I18nData_Xls.lua:26261-26268 (whole sequencing clauses reviewed).
	{15008102, 1}: {}, {15008102, 2}: {}, {15008102, 3}: {}, {15008102, 4}: {},
	{15008102, 5}: {}, {15008102, 6}: {}, {15008102, 7}: {}, {15008102, 8}: {},
	{15006502, 1}: {}, {15006502, 2}: {}, {15006502, 3}: {},
	{15008002, 1}: {}, {15008002, 2}: {}, {15008002, 3}: {},
	{15008004, 1}: {}, {15008004, 2}: {}, {15008004, 3}: {},
	{15003203, 1}: {}, {15003203, 2}: {}, {15003203, 3}: {},
	{15003203, 4}: {}, {15003203, 5}: {}, {15003203, 6}: {},
	{15003204, 1}: {}, {15003204, 2}: {}, {15003204, 3}: {},
	{15003204, 4}: {}, {15003204, 5}: {}, {15003204, 6}: {},
}

func t97ShieldExactLevelCell(ovID, level int32) bool {
	_, ok := t97ShieldExactLevelTotal[t97ShieldCell{ovID, level}]
	return ok
}

// t97FirstLine 取首行：与 HealBasisForSkill 的文本作用域保持一致（换行后的补充
// 段落常是「被动」描述，属于另一条效果，不参与本次基量解析）。
func t97FirstLine(s string) string {
	if idx := strings.Index(s, "\n"); idx >= 0 {
		s = s[:idx]
	}
	return s
}

// t97ClauseOf 取 match 所在子句（按 。；换行切分）以及 match 在子句内的起点。
// 条件前缀只看**同一子句**：跨句的条件词（如前一句的「每损失1%生命值」）不算条件。
func t97ClauseOf(desc string, start int) (clause string, off int) {
	cut := 0
	// t317/t54：cut 必须推进**该字符的字节长度**。旧写法 i+1 在纯 ASCII 文案上等价，
	// 但中文句号是 3 字节，i+1 会把「。」的剩余字节留在子句开头（实测神乐 15008102
	// 拿到 "之后为…" 这样的半截 UTF-8），条件前缀判定因此读不到「之后」，
	// 护盾比例被整条判为条件不支持 ⇒ 15008102 全 8 级一个护盾都不挂。
	for i, r := range desc[:start] {
		if r == '。' || r == '；' || r == '\n' {
			cut = i + utf8.RuneLen(r)
		}
	}
	tail := desc[start:]
	stop := len(tail)
	for i, r := range tail {
		if r == '。' || r == '；' || r == '\n' {
			stop = i
			break
		}
	}
	return desc[cut : start+stop], start - cut
}

// t97CondOfPrefix 判断条款前缀的条件类别；ok=false 表示该条件没有精确承载（unsupported）。
//
// 只有两种条件能用现有状态在施放时精确求值：若自身生命比例大于等于50% / 小于50%。
// 其余条件（时/后/若/击杀时/每/当/受到/触发/清除/回合结束/处于…）一律按 unsupported
// 排除（解析返回 ok=false），不得无条件生效。
func t97CondOfPrefix(prefix string) (t97Cond, bool) {
	p := strings.NewReplacer(" ", "", "\u3000", "", "\t", "").Replace(prefix)
	if strings.Contains(p, "若自身生命比例大于等于50%") || strings.Contains(p, "若自身生命比例≥50%") {
		return t97CondActorHPAtLeastHalf, true
	}
	if strings.Contains(p, "若自身生命比例小于50%") || strings.Contains(p, "若自身生命比例<50%") {
		return t97CondActorHPBelowHalf, true
	}
	// 逐分句判定：任一分句「以时/后结尾」「以若/当/每开头」或「含击杀」都算条件。
	// 只看分句首尾、不做整段 contains——像 15000602「为全体己方目标清除 1 个减益状态，
	// 为目标恢复 10%…」里的「清除」是效果动词，不是条件；而 15016601
	// 「自身处于烧伤状态时，额外进行一次判定，并为自身恢复 8%…」里的条件虽然不在
	// 紧邻分句，仍属该效果的条件（t54 两轮误判修正）。
	segs := strings.FieldsFunc(p, func(r rune) bool { return r == '，' || r == ',' || r == '；' || r == '：' })
	for _, seg := range segs {
		// 承接连词不是条件：「。之后为全体我方目标赋予 20% 自身最大生命值的〈防护罩〉」里的
		// 「之后」只是把上一个效果接到下一个效果（与 t97IsSequencingClause 同一口径）。
		// 只有分句**以连接词开头**才豁免；「击杀目标后」「受到攻击后」等仍按条件排除。
		if strings.HasPrefix(seg, "之后") || strings.HasPrefix(seg, "随后") || strings.HasPrefix(seg, "其后") {
			continue
		}
		for _, m := range []string{"时", "后", "若", "当", "每", "击杀", "受到", "触发"} {
			if !strings.Contains(seg, m) {
				continue
			}
			// t16（15010003 L1-L7）：**承接连词**不是条件。
			// 原文「为全体己方目标清除 全部 减益状态后，为全体己方目标恢复 35% 自身最大生命值的血量」
			// 里的「…状态后，」只是把上一个**效果**接给下一个效果（客户端只按顺序演两段），
			// 不是治疗的前置条件。判定：该分句以「后」结尾且含效果动词 ⇒ 视为承接，跳过。
			// 「…状态时」「若…」「每…」等仍一律按条件排除（15016601 的烧伤时判据不受影响）。
			if m == "后" && t97IsSequencingClause(seg) {
				continue
			}
			return t97CondNone, false
		}
	}
	return t97CondNone, true
}

// t97IsSequencingClause 判断「…后」分句是不是**承接连词**（前一个效果做完、接着做下一个效果），
// 而不是条件。判据两条同时成立：
//  1. 分句以「后」结尾（"状态后" / "伤害后" / "清除后"）；
//  2. 分句里含效果动词（清除/驱散/造成/恢复/治疗/推进/减少/提升/附加/获得）。
//
// 反例（必须仍判条件）：15016601「自身处于烧伤状态时」以「时」结尾 ⇒ 不进本函数；
// 15012902「目标生命值低于 50% 时，恢复量翻倍」同理按「时」排除。
func t97IsSequencingClause(seg string) bool {
	if !strings.HasSuffix(seg, "后") {
		return false
	}
	// 先排「真条件」：即使以「后」结尾且含效果动词，只要句里出现触发/前置词，
	// 它就不是承接而是条件。典型必须仍被排除的原文：
	//   15006884「自身受到攻击后，若当前生命值低于…，则会清除自身全部减益状态，赋予…〈防护罩〉」；
	//   15004612「自身处于「修罗模式」下受到攻击后，赋予自身 10% 自身已损失生命值的〈防护罩〉」；
	//   15003302「受到攻击后若自身生命值为1，则…恢复自身20%生命值」；
	//   「若成功清除（驱散）后…」这类**成功才生效**的口径同样是条件，
	//   不能因为句子里有「清除」就当成承接（t17 会用这类原句负例复核）。
	for _, c := range []string{"若", "当", "时", "受到", "击杀", "触发", "每", "成功", "概率", "命中", "被"} {
		if strings.Contains(seg, c) {
			return false
		}
	}
	for _, v := range []string{"清除", "驱散", "造成", "恢复", "治疗", "推进", "减少", "提升", "附加", "获得", "赋予"} {
		if strings.Contains(seg, v) {
			return true
		}
	}
	return false
}

// t97CondMet 条件求值（施放时）：actor/target 为冷却路径已有对象，不新造事件。
func t97CondMet(cond t97Cond, actor *CombatFighter, target *CombatFighter) bool {
	switch cond {
	case t97CondNone:
		return true
	case t97CondActorHPAtLeastHalf:
		if actor == nil || actor.MaxHP <= 0 {
			return false
		}
		return actor.HP*2 >= actor.MaxHP
	case t97CondActorHPBelowHalf:
		if actor == nil || actor.MaxHP <= 0 {
			return false
		}
		return actor.HP*2 < actor.MaxHP
	}
	_ = target
	return false
}

// t97ParseRatio 在单个文本里按给定模板抓取显式百分比（t54 两遍版）。
//
// 第一遍：收集**全部**数值（不看条件）——出现两个及以上不同数值一律判歧义，
// 保持 t48 之前「多效果技能不取第一个充数」的语义（如 15012902 的 18%/8%、
// 15401601 的 20%/10%、15010902 的 16%/12%/6%/8%）。
// 第二遍：唯一数值再判条件——前缀条件词（时/后/若/当/每/击杀/受到/触发/清除/
// 回合结束/处于/被）一律 unsupported；前缀是「若自身生命比例大于等于50% / 小于50%」
// 的可精确求值；同子句 match 之后出现 时/后/若/当/翻倍/每（后缀条件）也判 unsupported。
func t97ParseRatio(desc string, re *regexp.Regexp, numberFirst int, basisFirst int) (ratio float64, basis string, cond t97Cond, matched int, ambiguous bool) {
	idx := re.FindAllStringSubmatchIndex(desc, -1)
	if len(idx) == 0 {
		return 0, "", t97CondNone, 0, false
	}
	_ = numberFirst
	_ = basisFirst
	type cand struct {
		v    float64
		b    string
		cond t97Cond
		ok   bool
	}
	cands := make([]cand, 0, len(idx))
	distinct := make(map[float64]string, len(idx))
	for _, m := range idx {
		groups := make([]string, 0, (len(m)-2)/2)
		for i := 0; i < (len(m)-2)/2; i++ {
			s, e := m[2+2*i], m[3+2*i]
			if s >= 0 && e >= s {
				groups = append(groups, desc[s:e])
			} else {
				groups = append(groups, "")
			}
		}
		v, b, ok := t97PickNumBasis(groups)
		if !ok {
			continue
		}
		distinct[v] = b
		clause, off := t97ClauseOf(desc, m[0])
		prefix := ""
		if off > 0 && off <= len(clause) {
			prefix = clause[:off]
		}
		cd, okCond := t97CondOfPrefix(prefix)
		if okCond {
			end := off + (m[1] - m[0])
			if end < len(clause) && t97HasCondSuffix(clause[end:]) {
				okCond = false
			}
		}
		cands = append(cands, cand{v: v, b: b, cond: cd, ok: okCond})
	}
	if len(distinct) == 0 {
		return 0, "", t97CondNone, 0, false
	}
	if len(distinct) > 1 {
		return 0, "", t97CondNone, len(distinct), true
	}
	for _, c := range cands {
		if !c.ok {
			return 0, "", t97CondNone, 1, false
		}
		return c.v / 100.0, c.b, c.cond, 1, false
	}
	return 0, "", t97CondNone, 0, false
}

// t97HasCondSuffix 判断 match 之后的同子句是否带条件修饰（时/后/若/当/翻倍/每）。
// 典型：15012902「为己方单体目标恢复 18% 自身最大生命值的血量，目标生命值低于 50% 时，恢复量翻倍」。
func t97HasCondSuffix(s string) bool {
	s = strings.NewReplacer(" ", "", "　", "", "	", "").Replace(s)
	// t16(H2)：本函数被护盾(t289)与治疗共用，**不改**它的判定域；治疗侧的后缀误伤
	// 在 healTextRatioCondForSkill 里按「已损失生命值」族做定点重试（见该函数）。
	for _, m := range []string{"时", "后", "若", "当", "翻倍", "每"} {
		if strings.Contains(s, m) {
			return true
		}
	}
	return false
}

// t97PickNumBasis 从模板各捕获组里挑出「数值」与「基准措辞」：
// 数值 = 第一个能 ParseFloat 的组；基准 = 第一个含 生命值/攻击力/防御力 的组。
func t97PickNumBasis(groups []string) (float64, string, bool) {
	var v float64
	var basis string
	gotNum := false
	for _, g := range groups {
		if strings.TrimSpace(g) == "" {
			continue
		}
		if !gotNum {
			if f, err := strconv.ParseFloat(strings.TrimSpace(g), 64); err == nil {
				v, gotNum = f, true
				continue
			}
		}
		if basis == "" && (strings.Contains(g, "生命值") || strings.Contains(g, "攻击力") || strings.Contains(g, "防御力")) {
			basis = g
		}
	}
	if !gotNum || v <= 0 || v > t97PctUpperBound || basis == "" {
		return 0, "", false
	}
	return v, basis, true
}

func t97LogOnce(key, format string, args ...interface{}) {
	if _, seen := t97Logged.Load(key); seen {
		return
	}
	t97Logged.Store(key, struct{}{})
	log.Printf(format, args...)
}

// shieldTextRatioCondForSkill 从原始文案解析护盾显式系数与条件（t97/t54）。
// ok=false 表示：无紧贴模板的显式百分比、多值歧义、基准无承载，或条款条件无承载。
func shieldTextRatioCondSourceForSkill(ovID, level int32) t97RatioResult {
	if ovID <= 0 {
		return t97RatioResult{shieldBasis: ShieldBasisMaxHP}
	}
	key := t97ShieldCell{ovID, level}
	if level <= 0 {
		level = 1
	}
	if v, hit := t97ShieldCache.Load(key); hit {
		return v.(t97RatioResult)
	}
	res := t97RatioResult{shieldBasis: ShieldBasisMaxHP}
	unsupported := ""
	// t289：护罩路径用「状态标记归一后」的文案（ASCII <防护罩状态> 才能进同一模板）。
	for _, src := range t97ShieldTextSources(ovID, level) {
		ratio, basis, cond, _, ambiguous := t97ParseRatio(src.text, t97ShieldPctRe, 1, 2)
		if ambiguous {
			t97LogOnce("shield-amb:"+strconv.Itoa(int(ovID))+":"+strconv.Itoa(int(key.level)),
				"[Combat] 护盾文案多值歧义 skill=%d lv=%d：不取任一数值，维持待取证（t97）", ovID, level)
			t97ShieldCache.Store(key, res)
			return res
		}
		if ratio <= 0 {
			if unsupported == "" && t97ShieldUnsupportedRe.MatchString(src.text) {
				unsupported = "unsupported-basis"
			}
			continue
		}
		switch basis {
		case t97BasisSelfMaxHP:
			res.shieldBasis = ShieldBasisMaxHP
		case t97BasisSelfAtk:
			res.shieldBasis = ShieldBasisAtk
		case t97BasisSelfDef:
			res.shieldBasis = ShieldBasisDef
		case "攻击力":
			// t289：受限分支 C 只捕获「攻击力」三个字（原文「自身 120% 攻击力的…」的省略写法），
			// 与既有「自身攻击力」同基准；不引入新基准类型。
			res.shieldBasis = ShieldBasisAtk
		default:
			continue
		}
		res.ratio = ratio
		res.cond = cond
		res.ok = true
		res.exactLevelTotal = src.i18nExactKey && t97ShieldExactLevelCell(key.ovID, key.level)
		t97ShieldCache.Store(key, res)
		return res
	}
	res.unsupported = unsupported
	if unsupported != "" {
		t97LogOnce("shield-unsup:"+strconv.Itoa(int(ovID))+":"+strconv.Itoa(int(key.level)),
			"[Combat] 护盾文案基准无引擎承载 skill=%d lv=%d（如已损失生命值/当前生命值/目标最大生命值）：维持 0", ovID, level)
	}
	t97ShieldCache.Store(key, res)
	return res
}

// Preserve the existing four-value parser interface for other consumers.
func shieldTextRatioCondForSkill(ovID, level int32) (float64, ShieldBasis, t97Cond, bool) {
	res := shieldTextRatioCondSourceForSkill(ovID, level)
	return res.ratio, res.shieldBasis, res.cond, res.ok
}

// shieldTextRatioForSkill 兼容入口：只返回**无条件**条款的系数（条件条款一律 ok=false，
// 由 shieldTextRatioCondForSkill + t97CondMet 在调用方求值，保证不会无条件生效）。
func shieldTextRatioForSkill(ovID, level int32) (float64, ShieldBasis, bool) {
	r, b, cond, ok := shieldTextRatioCondForSkill(ovID, level)
	if !ok || cond != t97CondNone {
		return 0, ShieldBasisMaxHP, false
	}
	return r, b, true
}

// healTextRatioCondForSkill 从原始文案解析治疗显式系数与条件（t97/t54）。
// 作用域 = 首行（与 HealBasisForSkill 一致）；by_damage 基准不产出系数
// （引擎当前以施法者 ATK 充当基量，非真实伤害转化，属未还原口径）。
func healTextRatioCondForSkill(ovID, level int32) (float64, HealBasis, t97Cond, bool) {
	if ovID <= 0 {
		return 0, HealBasisUnspecified, t97CondNone, false
	}
	if level <= 0 {
		level = 1
	}
	key := t97CacheKey(ovID, level)
	if v, hit := t97HealCache.Load(key); hit {
		r := v.(t97RatioResult)
		return r.ratio, r.healBasis, r.cond, r.ok
	}
	res := t97RatioResult{healBasis: HealBasisUnspecified}
	for _, text := range t97SkillTexts(ovID, level) {
		line := t97FirstLine(text)
		// t16(H2)「已损失生命值族」的定点重试已提成 t97HealRatioLine：
		// t179 让 t141 的「当级复算一致」复核走同一函数，避免判定/复核两套口径
		// （两套口径会把 15010002 L2–L4 的原文比例再乘一次配表成长）。
		ratio, basis, cond, ambiguous := t97HealRatioLine(line)
		if ambiguous {
			t97LogOnce("heal-amb:"+strconv.Itoa(int(key)),
				"[Combat] 治疗文案多值歧义 skill=%d lv=%d：不取任一数值，维持待取证（t97）", ovID, level)
			t97HealCache.Store(key, res)
			return res.ratio, res.healBasis, res.cond, false
		}
		if ratio <= 0 {
			continue
		}
		switch basis {
		case t97BasisSelfMaxHP:
			res.healBasis = HealBasisSelfMaxHP
		case t97BasisSelfAtk:
			res.healBasis = HealBasisSelfAtk
		case "目标最大生命值", "受治疗目标最大生命值", "受到恢复目标最大生命值", "其最大生命值":
			res.healBasis = HealBasisTargetMaxHP
		case "已损失生命值", "目标已损失生命值", "目标的已损失生命值", "自身的已损失生命值":
			res.healBasis = HealBasisLostHP
		default:
			continue
		}
		res.ratio = ratio
		res.cond = cond
		res.ok = true
		t97HealCache.Store(key, res)
		return res.ratio, res.healBasis, res.cond, true
	}
	t97HealCache.Store(key, res)
	return res.ratio, res.healBasis, res.cond, false
}

// t97HealRatioLine 对**单行**文案解析治疗显式系数，并在「已损失生命值」族上做定点重试。
//
// 重试规则（来自 t16 H2，逐字保留）：15010002 原文把后续**无关**子句的「后」带进同段
// （「…恢复 30% 目标已损失生命值的血量，为…清除 2 个减益状态后，并推进其行动条 35%」），
// 原句会被后缀条件门整条拒收；此时在**匹配点之后**的第一个逗号处切开再判一次
// （首逗号常出现在「恢复」之前，切了等于丢条款）。含「恢复量/治疗量」的条件治疗
// （15012902）不受影响（它们首子句即含条件）。
//
// 抽成函数的原因（t179）：healTextRatioCondForSkill 用它取当级比例，t141 的
// 「当级/1 级原文复算一致」复核也必须用它——复核若只调 t97ParseRatio 原句，会得到 0/拒收，
// 于是 15010002 L2–L4 被误判「非同源」，11.5%/34.5%/39% 这些已含成长的原文比例
// 又被乘一次配表成长（实测 33.075%/39.675%/50.7%）。判定与复核必须同一口径。
func t97HealRatioLine(line string) (ratio float64, basis string, cond t97Cond, ambiguous bool) {
	ratio, basis, cond, _, ambiguous = t97ParseRatio(line, t97HealPctRe, 1, 2)
	if ambiguous || ratio > 0 || !strings.Contains(line, "已损失生命值") {
		return ratio, basis, cond, ambiguous
	}
	cut := -1
	if idx := t97HealPctRe.FindStringIndex(line); idx != nil {
		if c := strings.Index(line[idx[1]:], "，"); c > 0 {
			cut = idx[1] + c
		}
	}
	if cut > 0 {
		r2, b2, c2, _, amb2 := t97ParseRatio(line[:cut], t97HealPctRe, 1, 2)
		if !amb2 && r2 > 0 {
			ratio, basis, cond = r2, b2, c2
		}
	}
	return ratio, basis, cond, ambiguous
}

// healTextRatioForSkill 兼容入口：只返回**无条件**条款的系数（条件条款一律 ok=false，
// 由 healTextRatioCondForSkill + t97CondMet 在调用方求值，保证不会无条件生效）。
func healTextRatioForSkill(ovID, level int32) (float64, HealBasis, bool) {
	r, b, cond, ok := healTextRatioCondForSkill(ovID, level)
	if !ok || cond != t97CondNone {
		return 0, HealBasisUnspecified, false
	}
	return r, b, true
}

// resetT97TextCacheForTest 清空解析缓存（仅测试使用）。
func resetT97TextCacheForTest() {
	t97ShieldCache.Range(func(k, _ interface{}) bool { t97ShieldCache.Delete(k); return true })
	t97HealCache.Range(func(k, _ interface{}) bool { t97HealCache.Delete(k); return true })
	t97Logged.Range(func(k, _ interface{}) bool { t97Logged.Delete(k); return true })
}
