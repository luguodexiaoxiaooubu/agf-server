package skilltext

// t113:行动条(友方推进/敌方击退)与冷却(敌方延长)的严格原文消费,补 t103 之外的
// 无条件主动施放时部分.
//
// 【范围】只处理“本次主动施放、无条件、无概率、无随机、无事件”的条款:
//  - 友方推进:推进全体己方/己方全体/全体友方 N% 行动条(例 15000302 L1 10%)
//  - 敌方击退:击退目标/全体敌方 N% 行动条(例 15019103 L1 20%)
//  - 敌方延长:延长目标/全体目标所有技能冷却 N 回合(例 15011502 L1 3 回合,
//    15019103 L1 1 回合,15901807 L1 1 回合,15006703/04 Lx 1/2 回合)
// 【不处理】事件/条件/概率/随机一律 UNKNOWN,不猜:
// 暴击时/击杀时/倒下时/受击时/回合开始/开始战斗/强化技能/存在〈状态〉/
// 概率/随机/分别有 N% 的概率/随机 1 名/若/当/一天刃(具名事件,归 114/生命周期).
// 【量纲】行动条 amount=N/100(满条=1.0),与 addProceedingLocked/[0,1] 钳制、
// proceedingEffectID=51158241(beInfluence=1, Param1=绝对值)、客户端
// CombatActorBase.lua:1403-1404/1452-1467(math.min(1,procevalue))同量纲.
// 冷却 N 回合直接加到 CurrentCD(只改 CurrentCD,不碰 Cooldown/InitCD 配表常量),
// 下发走 buildCdlistEntry+CooldownUpdates(cdlist),与 t47/t50/appendCastCooldownLocked 同通道.
// 【防双加】自身推进(推进自身)仍走 t103,不在本文件解析(显式拒绝,避免与
// t103SelfGaugePush 双重累加);Desc2/itemshow 授予的状态载体不在此消费.
// 【严格门】精确等级 Lookup(无 Near,超等级/无文案直接不可用);同一 (skill,level)
// 内出现两个不同百分比/回合数则整行不接管;百分比 (0,100],冷却 1..10.

import (
	"regexp"
	"strconv"
	"strings"
	"sync"
)

var (
	// t16(H4)：作用域补「其他友军/其它友军」——15010003「推进自身行动条 50%，推进其他友军行动条 15%」
	// 的后半句原文即此措辞（旧作用域表无此词 ⇒ 实测 AllyPushFor ok=false）。
	t113AllyPushRe  = regexp.MustCompile(`推进\s*(其他友军|其它友军|全体己方|全部己方|己方全体|全体友方|友方全体|全体我方|全部我方|我方全体|己方|友方|我方)(目标)?\s*([0-9]+(?:\.[0-9]+)?)\s*%\s*(?:的\s*)?行动条`)
	t113AllyPushReB = regexp.MustCompile(`推进\s*(其他友军|其它友军|全体己方|全部己方|己方全体|全体友方|友方全体|全体我方|全部我方|我方全体|己方|友方|我方)(目标)?\s*行动条\s*([0-9]+(?:\.[0-9]+)?)\s*%`)
	// t16(G3/G4)：动词谱系补「减少/降低」、作用域补「其」。原文实测四例：
	//   15100804「并击退其行动条50%」、15910401「并击退其行动条30%」——「其行动条N%」序；
	//   15103207「并使其减少20%行动条」——「使其减少N%行动条」序；
	//   15910402「并使减少目标行动条30%」——「减少目标行动条N%」序。
	// 四条都无概率、无条件、无封顶，落在本文件的严格范围内；不新增第二套解析器。
	t113KnockRe    = regexp.MustCompile(`(?:击退|减少|降低)\s*((?:全体敌方|全部敌方|敌方全体|敌方全部|全体|全部|敌方|单体.{0,6}?|其)(?:目标)?|目标)?\s*([0-9]+(?:\.[0-9]+)?)\s*%\s*(?:的\s*)?行动条`)
	t113KnockReB   = regexp.MustCompile(`(?:击退|减少|降低)\s*((?:全体敌方|全部敌方|敌方全体|敌方全部|全体|全部|敌方|单体.{0,6}?|其)(?:目标)?|目标)?\s*行动条\s*([0-9]+(?:\.[0-9]+)?)\s*%`)
	t113CDExtendRe = regexp.MustCompile(`(?:延长|增加)\s*(?:随机\s*\d+\s*名)?\s*(目标|全体目标|全体敌方|敌方)?\s*(?:所有技能|全部技能|技能)?\s*冷却时间\s*([0-9]+)\s*回合`)
	t113CDReduceRe = regexp.MustCompile(`(?:缩短|减少).{0,12}?冷却时间\s*([0-9]+)\s*回合`)
)

var t113Cache sync.Map

type t113CacheKey struct {
	tbl   *DescTable
	ovID  int32
	level int32
	kind  string
}

type t113Result struct {
	pct   float64
	n     int32
	scope string
	ok    bool
}

func t113LookupRaw(ovID, level int32) (string, bool) {
	if ovID <= 0 || level <= 0 {
		return "", false
	}
	raw, ok := DefaultDescTable().Lookup(ovID, level)
	if !ok || strings.TrimSpace(raw) == "" {
		return "", false
	}
	return StripMarkup(raw), true
}

func t113SegHasGaugeCap(seg string) bool {
	for _, w := range []string{"最多", "至多", "上限", "每"} {
		if strings.Contains(seg, w) {
			return true
		}
	}
	return false
}

func t113HasProbRandom(s string) bool {
	for _, w := range []string{"概率", "随机", "分别有"} {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

// t113StripFalseTime 去掉必然含“时/后”的非条件词,避免单字误杀
// (“冷却时间”“持续”“同时”“暂时”“即时”都是非条件;“其后/之后/随后/后再”是施放时序).
func t113StripFalseTime(s string) string {
	r := s
	for _, w := range []string{"冷却时间", "持续", "同时", "暂时", "即时", "时之", "其后", "之后", "随后", "后再", "行动条"} {
		r = strings.ReplaceAll(r, w, "")
	}
	return r
}

// t113SegCond 段级条件:只看效果所在小段,同样先 strip.存在/成功/具名「在效果同段即条件.
func t113SegCond(seg string) bool {
	if t113HasProbRandom(seg) {
		return true
	}
	for _, w := range []string{"存在", "成功", "「"} {
		if strings.Contains(seg, w) {
			return true
		}
	}
	return statHasCondition(t113StripFalseTime(seg))
}

// F1 上下文继承规则(句子传染的精确替代):条件只在其所在段及向前辖域内生效.
//   - 前段含未消耗条件词(成功/若/当/存在/受到/击杀/暴击/触发/概率/随机/使用…后/每…)
//     ⇒ 其辖域覆盖其后各段,匹配落在其后即整个技能不接管(事件归 owner).
//   - 后段含条件词但同时引用 gauge 效果(推进/击退/行动条/冷却/翻倍)⇒ 回溯管辖匹配.
//   - 后段条件词不引用 gauge(例如烧伤概率)⇒ 与本次施放时序无关,不连坐.
//   - 每 N 点属性使伤害提高类是自足缩放子句,不向前辖域(15003601/15006703 类).
var t113ScopeFwd = []string{"成功", "若", "当", "存在", "受到", "受击", "击杀", "暴击", "触发", "命中时", "概率", "随机", "使用「", "一天刃", "目标身上", "回合开始", "回合结束", "开始战斗", "强化技能", "除自身外"}
var t113HitEnsureRe = regexp.MustCompile(`命中时必定[^，；。]*`)

var t113UseAfterRe = regexp.MustCompile(`(使用|释放|施放|攻击|死亡|阵亡|倒下).{0,4}后`)

var t113ScaleRe = regexp.MustCompile(`每\s*[0-9]*\s*点?(速度|能量|生命|攻击|防御|最大生命).{0,12}(提高|增加|提升)`)

// t113ScopeBlocked 匹配文本 m0 所在句内是否被它段条件管辖.true=调用方跳过该句.
// kind 决定后段回溯的 gauge 引用族（self/ally:推进系；knock:击退系；cdext:冷却系）.
func t113KindRefs(kind string) []string {
	switch kind {
	case "cdext":
		return []string{"冷却", "延长", "增加", "效果翻倍", "生效"}
	case "knock":
		return []string{"击退", "减少", "降低", "行动条", "效果翻倍", "生效"}
	default:
		return []string{"推进", "行动条", "效果翻倍", "生效"}
	}
}

func t113ScopeBlocked(s, m0, kind string) bool {
	segs := statSplitSegments(s)
	idx := -1
	for i, seg := range segs {
		if strings.Contains(seg, m0) {
			idx = i
			break
		}
	}
	if idx < 0 {
		return true
	}
	joint := ""

	for _, ps := range segs[:idx] {
		joint += t113StripFalseTime(ps) + " "
	}
	p := t113ScaleRe.ReplaceAllString(joint, "")
	p = t113HitEnsureRe.ReplaceAllString(p, "")
	for _, w := range t113ScopeFwd {
		if strings.Contains(p, w) {
			return true
		}
	}
	if t113UseAfterRe.MatchString(p) || strings.Contains(p, "每") {
		return true
	}
	if statHasCondition(p) {
		return true
	}

	rest := ""
	for _, fs := range segs[idx+1:] {
		f := t113StripFalseTime(fs)
		f = t113HitEnsureRe.ReplaceAllString(f, "")
		rest += f + " "
		hasCond := false
		for _, w := range t113ScopeFwd {
			if strings.Contains(f, w) {
				hasCond = true
				break
			}
		}
		if !hasCond && (t113UseAfterRe.MatchString(f) || strings.Contains(f, "每")) {
			hasCond = true
		}
		if !hasCond && statHasCondition(f) {
			hasCond = true
		}
		if !hasCond {
			for _, w := range []string{"最多", "至多", "上限"} {
				if strings.Contains(f, w) {
					hasCond = true
					break
				}
			}
		}
		if hasCond {
			for _, w := range t113KindRefs(kind) {
				if strings.Contains(f, w) {
					return true
				}
			}
		}
	}
	restCond := false
	for _, w := range t113ScopeFwd {
		if strings.Contains(rest, w) {
			restCond = true
			break
		}
	}
	if !restCond && (t113UseAfterRe.MatchString(rest) || strings.Contains(rest, "每")) {
		restCond = true
	}
	if !restCond && statHasCondition(rest) {
		restCond = true
	}
	if !restCond {
		for _, w := range []string{"最多", "至多", "上限"} {
			if strings.Contains(rest, w) {
				restCond = true
				break
			}
		}
	}
	if restCond {
		for _, w := range t113KindRefs(kind) {
			if strings.Contains(rest, w) {
				return true
			}
		}
	}
	return false
}

// F6 全体目标歧义消解:敌方字样且无己方字样⇒全体敌人;己方指向或双方皆无⇒未知.
func t113EnemyScope(s, target string) (string, bool) {
	if strings.Contains(target, "敌方") {
		return "all_enemies", true
	}
	if strings.Contains(target, "全体") || strings.Contains(target, "全部") {
		// F6: bare 全体/全部-target needs enemy wording and no self-side wording.
		if strings.Contains(s, "敌方") && !strings.Contains(s, "己方") && !strings.Contains(s, "我方") && !strings.Contains(s, "友方") {
			return "all_enemies", true
		}
		return "", false
	}
	if target == "目标" || target == "" {
		// 目标-anaphora: damage clause already scoped all enemies.
		for _, w := range []string{"全体敌方", "敌方全体", "全部敌方", "敌方全部"} {
			if strings.Contains(s, w) {
				return "all_enemies", true
			}
		}
	}
	return "cast_targets", true
}

func t113ParseKind(ovID, level int32, kind string) (pct float64, n int32, scope string, ok bool) {
	if ovID <= 0 || level <= 0 {
		return 0, 0, "", false
	}
	ck := t113CacheKey{tbl: DefaultDescTable(), ovID: ovID, level: level, kind: kind}
	if v, okLoad := t113Cache.Load(ck); okLoad {
		res := v.(t113Result)
		return res.pct, res.n, res.scope, res.ok
	}
	pct, n, scope, ok = t113ParseKindUncached(ovID, level, kind)
	t113Cache.Store(ck, t113Result{pct: pct, n: n, scope: scope, ok: ok})
	return pct, n, scope, ok
}

func t113ParseKindUncached(ovID, level int32, kind string) (pct float64, n int32, scope string, ok bool) {
	raw, has := t113LookupRaw(ovID, level)
	if !has {
		return 0, 0, "", false
	}
	found := 0
	var gotPct float64
	var gotN int32
	var gotScope string
sentLoop:
	for _, sent := range statSplitSentences(raw) {
		s := strings.TrimSpace(sent)
		if s == "" {
			continue
		}
		switch kind {
		case "ally":
			if !strings.Contains(s, "推进") || !strings.Contains(s, "行动条") {
				continue
			}
			if strings.Contains(s, "除自身外") {
				continue
			}
			for _, re := range []*regexp.Regexp{t113AllyPushRe, t113AllyPushReB} {
				for _, m := range re.FindAllStringSubmatch(s, -1) {
					seg := statSegmentAt(s, m[0])
					if strings.Contains(seg, "自身") {
						return 0, 0, "", false
					}
					if t113SegHasGaugeCap(seg) || t113SegCond(seg) {
						return 0, 0, "", false
					}
					if t113ScopeBlocked(s, m[0], "ally") {
						continue sentLoop
					}
					v, err := strconv.ParseFloat(m[3], 64)
					if err != nil || v <= 0 || v > 100 {
						return 0, 0, "", false
					}
					if found > 0 && v != gotPct {
						return 0, 0, "", false
					}
					gotPct = v
					// 「其他友军」= 除施法者外的友军，与「全体己方/全体友方」区分（后者含施法者）。
					if strings.Contains(m[1], "其他") || strings.Contains(m[1], "其它") {
						gotScope = "other_allies"
					} else {
						gotScope = "all_allies"
					}
					found++
				}
			}
		case "knock":
			// t16(G3/G4)：句级前置词表同步扩到「减少/降低」——15103207「并使其减少20%行动条」、
			// 15910402「并使减少目标行动条30%」不含「击退」二字，旧前置词会把它们整句跳过（实测 ok=false）。
			if !(strings.Contains(s, "击退") || strings.Contains(s, "减少") || strings.Contains(s, "降低")) || !strings.Contains(s, "行动条") {
				continue
			}
			if strings.Contains(s, "除自身外") {
				continue
			}
			for _, re := range []*regexp.Regexp{t113KnockRe, t113KnockReB} {
				for _, m := range re.FindAllStringSubmatch(s, -1) {
					seg := statSegmentAt(s, m[0])
					if t113SegHasGaugeCap(seg) || t113SegCond(seg) {
						return 0, 0, "", false
					}
					if t113ScopeBlocked(s, m[0], "knock") {
						continue sentLoop
					}
					v, err := strconv.ParseFloat(m[2], 64)
					if err != nil || v <= 0 || v > 100 {
						return 0, 0, "", false
					}
					if found > 0 && v != gotPct {
						return 0, 0, "", false
					}
					gotPct = v
					sc, ok := t113EnemyScope(s, m[1])
					if !ok {
						return 0, 0, "", false
					}
					gotScope = sc
					found++
				}
			}
		case "cdext":
			if !strings.Contains(s, "冷却时间") {
				continue
			}
			if !(strings.Contains(s, "延长") || strings.Contains(s, "增加")) {
				continue
			}
			if strings.Contains(s, "除自身外") {
				continue
			}
			for _, m := range t113CDExtendRe.FindAllStringSubmatch(s, -1) {
				seg := statSegmentAt(s, m[0])
				if t113CDReduceRe.MatchString(seg) {
					return 0, 0, "", false
				}
				if t113SegHasGaugeCap(seg) || t113SegCond(seg) {
					return 0, 0, "", false
				}
				if t113ScopeBlocked(s, m[0], "cdext") {
					continue sentLoop
				}
				v, err := strconv.Atoi(m[2])
				if err != nil || v < 1 || v > 10 {
					return 0, 0, "", false
				}
				if found > 0 && int32(v) != gotN {
					return 0, 0, "", false
				}
				gotN = int32(v)
				sc, ok := t113EnemyScope(s, m[1])
				if !ok {
					return 0, 0, "", false
				}
				gotScope = sc
				found++
			}
		}
	}
	if found == 0 {
		return 0, 0, "", false
	}
	if kind == "cdext" {
		return 0, gotN, gotScope, true
	}
	return gotPct / 100.0, 0, gotScope, true
}

// ---------------------------------------------------------------------------
// N14-A：最低速度目标的独立击退原子（exact 15110002/L1）
//
// 原句 I18nData_Xls_1.lua:6405 Skilloverview_lv1Desc_15110002：
//   「对全体敌方目标造成伤害，根据目标速度增加伤害，减少速度最低的目标行动条 10%。」
//
// 为什么通用 t113KnockRe 拿不到：该正则的作用域族是
// 全体敌方/全部敌方/敌方全体/敌方全部/全体/全部/敌方/单体…/其/目标，
// 而本句的作用域词是「速度最低的」，三条 knock 正则全部 miss ⇒ EnemyKnockFor ok=false，
// 现网对 15110002 的这 10% 是**静默缺失**（不是错值）。故这里用显式 exact 键新增
// selector，不改通用正则（改通用族会外溢到全部 knock 技能，无法定界）。
//
// 【只取这一原子】「造成伤害」「根据目标速度增加伤害」两项原版换算系数/时点均 unknown，
// 本函数不从 SkillsSeg 推基础倍率，也不造速度权重；只回答「谁 -10%」这一条原子。
//
// 【无池】本函数是**纯 parser**：只读原文、只回 selector 名与比例，不接触任何
// CombatFighter / CombatEngine，因此对「池空/全灭」不表态。池的选取与空池语义
// 完全归 combat 侧的 t113LowestSpdFoe（见 combat/gauge_cooldown_t113.go）。
//
// selector 名语义（仅名字约定，实现在 combat）：
//   - lowest_spd：敌对存活池中 EffectiveSpd **最低**的唯一一个目标；
// ---------------------------------------------------------------------------

// N14LowestSpdKnockOverviewID / N14LowestSpdKnockLevel 是本原子唯一的 exact 键。
// 非法等级（≠1）一律 ok=false，不借 L1、不落在 LookupNear 上。
const (
	N14LowestSpdKnockOverviewID int32 = 15110002
	N14LowestSpdKnockLevel      int32 = 1
)

// n14LowestSpdClauseRe 只在本 exact 句上校验「减少速度最低的目标行动条 N%」原文形态，
// 保证百分比确实来自该子句而不是邻近数字。
var n14LowestSpdClauseRe = regexp.MustCompile(`减少\s*速度最低的?\s*目标\s*行动条\s*([0-9]+(?:\.[0-9]+)?)\s*%`)

// LowestSpdKnockFor 返回「减少速度最低目标行动条 N%」的 N/100 与选择器 lowest_spd。
//
// 仅 exact 15110002/L1 生效；其它 overview/等级直接 false（不回落、不近似）。
func LowestSpdKnockFor(ovID, level int32) (float64, string, bool) {
	if ovID != N14LowestSpdKnockOverviewID || level != N14LowestSpdKnockLevel {
		return 0, "", false
	}
	raw, has := t113LookupRaw(ovID, level)
	if !has {
		return 0, "", false
	}
	m := n14LowestSpdClauseRe.FindStringSubmatch(raw)
	if m == nil {
		// 原文形态变化 ⇒ 不接管，交回 unknown，不猜。
		return 0, "", false
	}
	// 反例守卫：出现概率/随机/每…点 等条件或缩放措辞时整句不接管，
	// 与 t113 通用族的严格门同口径（本句原版为无条件主动施放）。
	seg := statSegmentAt(raw, m[0])
	if t113SegHasGaugeCap(seg) || t113SegCond(seg) {
		return 0, "", false
	}
	v, err := strconv.ParseFloat(m[1], 64)
	if err != nil || v <= 0 || v > 100 {
		return 0, "", false
	}
	return v / 100.0, "lowest_spd", true
}

// AllyPushFor 全体己方推进 N% 行动条(量纲 0..1).t103 自身推进不在此返回.
func AllyPushFor(ovID, level int32) (float64, string, bool) {
	pct, _, scope, ok := t113ParseKind(ovID, level, "ally")
	if !ok {
		return 0, "", false
	}
	return pct, scope, true
}

// EnemyKnockFor 击退 N% 行动条.scope=cast_targets|all_enemies.
func EnemyKnockFor(ovID, level int32) (float64, string, bool) {
	pct, _, scope, ok := t113ParseKind(ovID, level, "knock")
	if !ok {
		return 0, "", false
	}
	return pct, scope, true
}

// EnemyCDExtendFor 延长敌方冷却 N 回合.scope=cast_targets|all_enemies.
func EnemyCDExtendFor(ovID, level int32) (int32, string, bool) {
	_, n, scope, ok := t113ParseKind(ovID, level, "cdext")
	if !ok {
		return 0, "", false
	}
	return n, scope, true
}
