package skilltext

import (
	"regexp"
	"strconv"
	"strings"
	"sync"
)

// t227：F-lossamp-condamp 与 F-passive42 的文本参数表（只解析，不消费）。
//
// 伤害主体倍率不重复解析：一律复用 t188 LaterSentencePctFor（同源 stripped 唯一锚）。
// 本文件只补三类余项的逐级参数，全部来自该技能该等级的精确原文（DescFor，
// 不跨级、不回落）：
//   - 受损增幅（15007403）：「自身每损失 1% 生命值，伤害提高 0.5%」（7 级恒定）；
//   - 条件增幅（15014304）：「最多 150% / 2.5 倍时最大」（6 级恒定）；
//   - 具名追加攻击的触发与效果参数（7 被动技能 × 合法级）：节流回合/驱散数/
//     偷取数/净化数/推进量/概率/持续（RANK3/RANK6 条件加成不解析：持有者军衔
//     等级在战斗内无载体映射，见台账 UNKNOWN）。
//
// 失败一律 ok=false（调用方 fail-open：该级不触发/不加成，绝不猜数字）。

var t227NumPat = `(\d+(?:\.\d+)?)`

var (
	reT227LossAmp = regexp.MustCompile(`每损失\s*1\s*%\s*生命值[^。；\n]{0,16}?伤害提高\s*` + t227NumPat + `%`)
	reT227CondCap = regexp.MustCompile(`最多(?:获得)?\s*` + t227NumPat + `%\s*伤害提升`)
	// t21（B03-G05 专武行）：「…伤害提高 0.6%，最多提高 30%」——受损增幅**封顶**的另一措辞。
	// 与上面 reT227CondCap（「最多获得 N% 伤害提升」）句式不同，不能复用。
	reT227LossAmpCap = regexp.MustCompile(`最多(?:使伤害)?提高\s*` + t227NumPat + `\s*%`)
	reT227CondFull   = regexp.MustCompile(`目标最大生命为自身\s*` + t227NumPat + `\s*倍时获得最大提升`)
	reT227Throttle   = regexp.MustCompile(`每\s*` + t227NumPat + `\s*回合可触发`)
	reT227PushAll    = regexp.MustCompile(`推进全体己方目标行动条\s*` + t227NumPat + `%`)
	reT227PushSelf   = regexp.MustCompile(`推进自身行动条\s*` + t227NumPat + `%`)
	reT227CleanSelf  = regexp.MustCompile(`为自身清除\s*` + t227NumPat + `\s*个减益`)
	reT227Steal      = regexp.MustCompile(`偷取目标\s*` + t227NumPat + `\s*个增益`)
	reT227Dispel     = regexp.MustCompile(`清除全体敌方目标\s*` + t227NumPat + `\s*个增益`)
	reT227BurnProb   = regexp.MustCompile(`有\s*` + t227NumPat + `%\s*的概率对目标造成`)
	reT227StateProb  = regexp.MustCompile(`有\s*` + t227NumPat + `%\s*的概率对全体目标造成〈不可强化〉`)
	reT227Knock      = regexp.MustCompile(`有\s*` + t227NumPat + `%\s*的概率击退全体敌方目标行动条\s*` + t227NumPat + `%`)
	reT227StateDur   = regexp.MustCompile(`〈不可强化〉[^。\n]{0,24}?持续\s*` + t227NumPat + `\s*回合`)
	reT227BurnDur    = regexp.MustCompile(`烧伤[^。\n]{0,24}?持续\s*` + t227NumPat + `\s*回合`)
)

// t227LossAmpSkills 受损增幅技能（F-lossamp）：文本恒定 0.5%/1%（7 级逐级核）。
// B03-G05（lane05）：追加黑狐北斗 S1/S3 —— I18n Skilloverview_lv{1..7}Desc_15007501
// 逐级「自身每损失 1% 生命值，伤害提高 0.12%」、15007503 逐级「…提高 0.3%」，
// 与 15007401/15007403 同句式（reT227LossAmp 命中），此前不在名单内 ⇒ 战斗里整条
// 受损增幅从未消费（实测 满血/半血 伤害完全相同）。系数仍只来自原文解析，不在代码写死。
//
// t14 续接：觉醒替换行 15007504（AwakeData id=447 agId=10000075 mainNum={15007503,15007504}，
// 即黑狐北斗 S3 的觉醒替换行）同为「自身每损失 1% 生命值，伤害提高 0.3%」，句式一致，纳入。
//
// **未纳入**的同类专武行（15007511..15007514）：同句系数 0.6%/1%，但后接「最多提高 30%」上限；
// 当前引擎没有该上限的消费点（reT227CondCap 只认「最多获得 N% 伤害提升」句式），
// 直接纳入会在低血量时超额加成 ⇒ 保留 partial，缺项见 lane05 REPORT。
var t227LossAmpSkills = map[int32]bool{
	15007401: true, 15007403: true,
	15007501: true, 15007503: true,
	15007504: true,
	// t21：黑狐北斗 S3 专武替换行（专武 1075 的 milestone after 行 15007511-14）。
	// 逐级「自身每损失 1% 生命值，伤害提高 0.6%，最多提高 30%」——系数与封顶都从原文解析，
	// 封顶消费点见 combat/later_cond_t227.go（t21），代码里不写死数字。
	15007511: true, 15007512: true, 15007513: true, 15007514: true,
	// B28：杏子（10040016）基础 S3 15401603 六级原文「自身每损失 1% 生命值，使伤害提高 1%」
	//（I18n Skilloverview_lv{1..6}Desc_15401603 逐级实核，句式命中 reT227LossAmp；六级均无
	//「最多提高」封顶句）。系数仍只来自原文解析，代码不写死；消费点仍是
	// later_cond_t227.go 的 t227ActiveAmpLocked（本轮不动任何消费点）。
	15401603: true,
	// B30：杏子专武 EW 变体 S3 15401611（EW 1 级起替换 15401603，见 ExclusiveweaponlevellinkData
	// 4016001.skillChange）六级原文同为「自身每损失 1% 生命值，使伤害提高 1%」（I18n
	// Skilloverview_lv{1..6}Desc_15401611 逐级实核，六级均无封顶句）⇒ 同一白名单，只加 id，不动消费点。
	15401611: true,
	// B31：同族 EW 变体 15401612 / 15401613 / 15401614（EW 10/20/30 级起逐级替换）六级原文同句
	//「自身每损失 1% 生命值，使伤害提高 1%」（i18n Skilloverview_lv{1..6}Desc_1540161{2,3,4} 实查，
	// 六级伤害阶梯与 11 完全相同、无封顶句）⇒ 同一白名单，只加 id，不动消费点。
	15401612: true, 15401613: true, 15401614: true,
	// Added per Step 4A audit: exact "自身每损失 1% 生命值，伤害提高 N%[，最多使伤害提高 M%]" clauses
	// without prior lost-HP amp consumers.
	15019801: true, 15019804: true,
	15021501: true, 15021503: true, 15021504: true, 15021506: true, 15021507: true, 15021509: true,
}

// t227CondAmpSkills 条件增幅技能（F-condamp）：150%/2.5 倍（6 级逐级核）。
var t227CondAmpSkills = map[int32]bool{15014303: true, 15014304: true}

// T227ExtraKind 具名追加攻击家族（F-passive42 的 4 种触发/效果组合）。
type T227ExtraKind int

const (
	T227ExtraNone T227ExtraKind = iota
	// T227ExtraBlast 爆裂赋能炮（15000302）：友方群体攻击触发，全伤+推全体+福音。
	T227ExtraBlast
	// T227ExtraPrism 金辉普照（15005302）：自身基础+目标烧伤触发，全伤+自推+烧伤。
	T227ExtraPrism
	// T227ExtraEndow 赋性（15007302/15007304）：敌方非攻击触发，净化+偷取+单伤+自推。
	T227ExtraEndow
	// T227ExtraDelayed 延时爆弹（15020102/15020105/15020106）：敌方非攻击+增益敌
	// 触发，自推+驱散+全伤+不可强化+击退。
	T227ExtraDelayed
)

var t227ExtraKinds = map[int32]T227ExtraKind{
	15000302: T227ExtraBlast,
	15005302: T227ExtraPrism,
	15007302: T227ExtraEndow,
	15007304: T227ExtraEndow,
	// B03-G04 续接：15007311（专武+1）原文与 15007304 同构（净化 2 减益 + 偷取 2 增益 +
	// 单伤 + 自推 20% + 无视分摊），仅数值不同 ⇒ 复用同一族解析，不新建分支。
	15007311: T227ExtraEndow,
	// B03-G04（t23）：15007312/713/714 与 15007311 逐字同构（档位只多「赋予自身…状态」），
	// 复用同一族解析；伤害倍率/节流仍逐档从原文取。
	15007312: T227ExtraEndow,
	15007313: T227ExtraEndow,
	15007314: T227ExtraEndow,
	15020102: T227ExtraDelayed,
	15020105: T227ExtraDelayed,
	15020106: T227ExtraDelayed,
}

// T227ExtraSpec 具名追加攻击的逐级文本参数（伤害倍率除外：见 LaterSentencePctFor）。
type T227ExtraSpec struct {
	Kind T227ExtraKind
	// ThrottleRounds 每 N 回合可触发 1 次；0 = 无节流条款（每满足条件即触发）。
	ThrottleRounds int32
	// PushAllies 爆裂赋能炮：推进全体己方目标行动条（百分比小数，如 0.10）。
	PushAllies float64
	// PushSelf 推进自身行动条（小数；赋性/金辉普照/延时爆弹）。
	PushSelf float64
	// CleanseSelf 触发时为自身清除 N 个减益（赋性）。
	CleanseSelf int32
	// StealCount 偷取目标 N 个增益（赋性）。
	StealCount int32
	// DispelCount 清除全体敌方目标 N 个增益（延时爆弹）。
	DispelCount int32
	// BurnProb/BurnDur 金辉普照：目标烧伤概率（0-100）与持续回合。
	BurnProb int32
	BurnDur  int32
	// IrresistProb/IrresistDur 延时爆弹：不可强化概率与持续回合。
	IrresistProb int32
	IrresistDur  int32
	// KnockProb/KnockPct 延时爆弹：击退概率（0-100）与击退量（小数）。
	KnockProb int32
	KnockPct  float64
	// ShareIgnore 赋性（仅 15007304）：无视伤害分摊。
	ShareIgnore bool
}

func t227PlainText(id, level int32) (string, bool) {
	raw, ok := DescFor(id, level)
	if !ok || strings.TrimSpace(raw) == "" {
		return "", false
	}
	return strings.TrimSpace(StripMarkup(raw)), true
}

func t227FirstFloat(re *regexp.Regexp, text string) (float64, bool) {
	m := re.FindStringSubmatch(text)
	if m == nil {
		return 0, false
	}
	v, err := strconv.ParseFloat(m[1], 64)
	if err != nil || v <= 0 {
		return 0, false
	}
	return v, true
}

func t227FirstInt(re *regexp.Regexp, text string) (int32, bool) {
	v, ok := t227FirstFloat(re, text)
	if !ok {
		return 0, false
	}
	return int32(v), true
}

type t227CacheKey struct {
	tbl   *DescTable
	id    int32
	level int32
}

type t227FloatCached struct {
	val float64
	ok  bool
}

type t227CondAmpCached struct {
	capPct    float64
	fullRatio float64
	ok        bool
}

type t227ExtraCached struct {
	spec T227ExtraSpec
	ok   bool
}

var (
	t227LossAmpCache    sync.Map
	t227LossAmpCapCache sync.Map
	t227CondAmpCache    sync.Map
	t227ExtraCache      sync.Map
)

// LaterLossAmpFor 返回该技能该等级「每损失 1% 生命值」的伤害提高小数（如 0.005）。
func LaterLossAmpFor(id, level int32) (float64, bool) {
	if !t227LossAmpSkills[id] {
		return 0, false
	}
	key := t227CacheKey{tbl: DefaultDescTable(), id: id, level: level}
	if v, hit := t227LossAmpCache.Load(key); hit {
		c := v.(t227FloatCached)
		return c.val, c.ok
	}
	res := t227FloatCached{}
	if text, ok := t227PlainText(id, level); ok {
		if v, ok2 := t227FirstFloat(reT227LossAmp, text); ok2 && v <= 100 {
			res = t227FloatCached{val: v / 100.0, ok: true}
		}
	}
	t227LossAmpCache.Store(key, res)
	return res.val, res.ok
}

// LaterLossAmpCapFor 返回受损增幅的**封顶**小数（原文「最多提高 N%」）；没有该句 ⇒ ok=false。
//
// t21（15007511-14 专武行）：本体是 0.6%/1%HP，但原文同时给封顶 30%。缺封顶会在低血量线性超额
// （损失 90% ⇒ 54% 而非 30%），所以封顶必须由消费点钳制，而不是假装"新机制未证"。
func LaterLossAmpCapFor(id, level int32) (float64, bool) {
	if !t227LossAmpSkills[id] {
		return 0, false
	}
	key := t227CacheKey{tbl: DefaultDescTable(), id: id, level: level}
	if v, hit := t227LossAmpCapCache.Load(key); hit {
		c := v.(t227FloatCached)
		return c.val, c.ok
	}
	res := t227FloatCached{}
	if text, ok := t227PlainText(id, level); ok {
		if v, ok2 := t227FirstFloat(reT227LossAmpCap, text); ok2 && v > 0 && v <= 1000 {
			res = t227FloatCached{val: v / 100.0, ok: true}
		}
	}
	t227LossAmpCapCache.Store(key, res)
	return res.val, res.ok
}

// LaterCondAmpFor 返回该技能该等级条件增幅的（上限小数，满额目标/自身最大生命比）。
// 15014304：上限 1.5（150%），满额比 2.5。
func LaterCondAmpFor(id, level int32) (capPct, fullRatio float64, ok bool) {
	if !t227CondAmpSkills[id] {
		return 0, 0, false
	}
	key := t227CacheKey{tbl: DefaultDescTable(), id: id, level: level}
	if v, hit := t227CondAmpCache.Load(key); hit {
		c := v.(t227CondAmpCached)
		return c.capPct, c.fullRatio, c.ok
	}
	res := t227CondAmpCached{}
	if text, ok1 := t227PlainText(id, level); ok1 {
		if capV, ok2 := t227FirstFloat(reT227CondCap, text); ok2 && capV > 0 && capV <= 1000 {
			if full, ok3 := t227FirstFloat(reT227CondFull, text); ok3 && full > 1 && full <= 100 {
				res = t227CondAmpCached{capPct: capV / 100.0, fullRatio: full, ok: true}
			}
		}
	}
	t227CondAmpCache.Store(key, res)
	return res.capPct, res.fullRatio, res.ok
}

// LaterNamedExtraFor 返回该被动该等级具名追加攻击的触发/效果参数。
// 伤害倍率不在此表内：调用方用 LaterSentencePctFor（t188 同源锚）。
func LaterNamedExtraFor(id, level int32) (T227ExtraSpec, bool) {
	kind, ok := t227ExtraKinds[id]
	if !ok || kind == T227ExtraNone {
		return T227ExtraSpec{}, false
	}
	key := t227CacheKey{tbl: DefaultDescTable(), id: id, level: level}
	if v, hit := t227ExtraCache.Load(key); hit {
		c := v.(t227ExtraCached)
		return c.spec, c.ok
	}
	spec, okParse := parseLaterNamedExtra(id, level, kind)
	t227ExtraCache.Store(key, t227ExtraCached{spec: spec, ok: okParse})
	return spec, okParse
}

func parseLaterNamedExtra(id, level int32, kind T227ExtraKind) (T227ExtraSpec, bool) {
	text, ok := t227PlainText(id, level)
	if !ok {
		return T227ExtraSpec{}, false
	}
	sp := T227ExtraSpec{Kind: kind, ShareIgnore: id == 15007304 || id == 15007311 ||
		id == 15007312 || id == 15007313 || id == 15007314}
	// 节流：有条款则必解析成功（条款存在但数字缺失 = 文本异常，整行 fail-open）。
	if strings.Contains(text, "回合可触发") {
		n, ok := t227FirstInt(reT227Throttle, text)
		if !ok || n <= 0 || n > 99 {
			return T227ExtraSpec{}, false
		}
		sp.ThrottleRounds = n
	}
	switch kind {
	case T227ExtraBlast:
		push, ok := t227FirstFloat(reT227PushAll, text)
		if !ok || push <= 0 || push > 100 {
			return T227ExtraSpec{}, false
		}
		sp.PushAllies = push / 100.0
	case T227ExtraPrism:
		push, ok := t227FirstFloat(reT227PushSelf, text)
		if !ok || push <= 0 || push > 100 {
			return T227ExtraSpec{}, false
		}
		sp.PushSelf = push / 100.0
		if !strings.Contains(text, "烧伤") {
			return T227ExtraSpec{}, false
		}
		prob, ok := t227FirstInt(reT227BurnProb, text)
		if !ok || prob <= 0 || prob > 100 {
			return T227ExtraSpec{}, false
		}
		dur, ok := t227FirstInt(reT227BurnDur, text)
		if !ok || dur <= 0 || dur > 9 {
			return T227ExtraSpec{}, false
		}
		sp.BurnProb, sp.BurnDur = prob, dur
	case T227ExtraEndow:
		cl, ok := t227FirstInt(reT227CleanSelf, text)
		if !ok || cl <= 0 || cl > 9 {
			return T227ExtraSpec{}, false
		}
		st, ok := t227FirstInt(reT227Steal, text)
		if !ok || st <= 0 || st > 9 {
			return T227ExtraSpec{}, false
		}
		push, ok := t227FirstFloat(reT227PushSelf, text)
		if !ok || push <= 0 || push > 100 {
			return T227ExtraSpec{}, false
		}
		sp.CleanseSelf, sp.StealCount, sp.PushSelf = cl, st, push/100.0
	case T227ExtraDelayed:
		push, ok := t227FirstFloat(reT227PushSelf, text)
		if !ok || push <= 0 || push > 100 {
			return T227ExtraSpec{}, false
		}
		disp, ok := t227FirstInt(reT227Dispel, text)
		if !ok || disp <= 0 || disp > 9 {
			return T227ExtraSpec{}, false
		}
		iprob, ok := t227FirstInt(reT227StateProb, text)
		if !ok || iprob <= 0 || iprob > 100 {
			return T227ExtraSpec{}, false
		}
		idur, ok := t227FirstInt(reT227StateDur, text)
		if !ok || idur <= 0 || idur > 9 {
			return T227ExtraSpec{}, false
		}
		m := reT227Knock.FindStringSubmatch(text)
		if m == nil {
			return T227ExtraSpec{}, false
		}
		kp, err1 := strconv.ParseFloat(m[1], 64)
		kv, err2 := strconv.ParseFloat(m[2], 64)
		if err1 != nil || err2 != nil || kp <= 0 || kp > 100 || kv <= 0 || kv > 100 {
			return T227ExtraSpec{}, false
		}
		sp.PushSelf, sp.DispelCount = push/100.0, disp
		sp.IrresistProb, sp.IrresistDur = iprob, idur
		sp.KnockProb, sp.KnockPct = int32(kp), kv/100.0
	}
	return sp, true
}
