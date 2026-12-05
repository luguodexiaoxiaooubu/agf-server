package combat

// t225（依据 t214 合同 STATE_CONTRACT.md + t218 审查 STATE_REVIEW.md）：
// 第七批「逐状态概率」与「指定状态持续回合」最小修复门。
//
// 两个 sibling 门，共用同一个子句绑定解析器，但**写字段互不依赖**：
//   1. 概率门：只修 15002503（猛禽的审判）两条状态的概率——防御力下降 70/70/75/75/85/85，
//      宕机 85/85/90/90/100/100。其余 5 个技能的概率已与原文一致，纳入概率门即属误修。
//   2. 时长门：只修 6 个技能的**指定状态**持续回合（掩码缺省 1 → 原文 2）：
//      15002002 攻击力下降 / 15002501 命中率下降 / 15002503 防御力下降(2)+宕机(1) /
//      15002601 烧伤 / 15002603 烧伤+防御力下降 / 15002703 技能干扰。
//
// 为什么必须另起 sibling 门：
//   - 通用解析器 parseActiveProbabilities 只在「百分号个数 == Desc2 条数」或「只有 1 个百分号」
//     时采用，15002503 主动段有 3 个百分号（70/85/30）而 Desc2 有 2 条 ⇒ 整体回退 100/100；
//     parseActiveDurations 的「持续\s*N\s*回合」被 <color> 标签夹住 ⇒ 恒 miss 回退 1。
//     改通用解析器会波及全表（t163 冻结令）。
//   - t122 / t178 / t201 各门都是按「关键词 + 名单」写死的单值广播，无法给同一技能的**两条状态
//     各自绑定各自的概率与持续**（15002503 是双阶梯）。
//
// 取数纪律（t214 §6.1 / t218 R1）：
//   - 只看主动段；富文本标签**只在本文件内**局部剥离（不动 skilltext.MaskNumbers、不做全局
//     StripTags、不动 tick/浮字路径）。
//   - 取数只用 skilltext.DescFor（精确等级），**禁止 DescForNear**：超等级/缺级宁可保旧值。
//   - 条件词只否决**它所命中的那个子句段**，不否决整段（15002501 的「每…」在伤害句里、
//     15002503 的「…时」在清增益句里，若整段拒收这两技能就永远不会生效）。
//   - 状态名来自 ItemshowData.name（防御力下降/宕机/烧伤/攻击力下降/命中率下降/技能干扰），
//     不硬编码 stateID，也不改 itemshow→state 的代表行选择（沿用 active_buffs.go 既有结果）。

import (
	"log"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"server/config"
	"server/skilltext"
)

// batch7ProbSkills 概率门名单（灰度）。置空即整批回滚。
var batch7ProbSkills = map[int32]bool{
	15002503: true, // 猛禽的审判：防御力下降 70/70/75/75/85/85 + 宕机 85/85/90/90/100/100
}

// batch7DurSkills 时长门名单（灰度）。置空即整批回滚；单技能可从名单摘除。
// 注意：15002003（叫醒服务，眩晕 d=1）**刻意不在名单内**——原文就是 1，纳入即误修。
var batch7DurSkills = map[int32]bool{
	15002002: true, // 胡萝卜冲击：攻击力下降 2
	15002501: true, // 鹰爪：命中率下降 2
	15002503: true, // 猛禽的审判：防御力下降 2、宕机 1（原文值，与旧值相同，写入无害）
	15002601: true, // 净化：烧伤 2
	15002603: true, // 处决：烧伤 + 防御力下降 2（联合子句，两状态共用一句）
	15002703: true, // 陨石爆破：技能干扰 2
}

// batch7MaxDuration 与 parseActiveDurations 的上限口径一致。
const batch7MaxDuration = 10

var (
	// reBatch7Tag 只在本文件内剥富文本标签（<color=...>…</color>）。
	reBatch7Tag = regexp.MustCompile(`(?is)</?(?:color(?:=[^>]*)?|b|i|size(?:=[^>]*)?)>`)

	// reBatch7Probability 认「N% 的概率」：小数允许（伤害系数也带小数，但它们后面没有「概率」）。
	// 「的」可选，兼容「50%的概率」与「50% 的概率」。
	reBatch7Probability = regexp.MustCompile("([0-9]+(?:\\.[0-9]+)?)\\s*%\\s*的?\\s*概率")

	// reBatch7Duration 只认「持续 N 回合」（标签已剥）。
	reBatch7Duration = regexp.MustCompile("持续\\s*([0-9]+)\\s*回合")
)

// batch7ConditionalTerms 条件词（t218 R1）。**只否决命中它的子句段**，不否决整段。
var batch7ConditionalTerms = []string{"若", "当", "如果", "每层", "每点", "每", "时"}

// batch7SequenceResetMarkers 顺序重置词：出现后，它前面的条件作用域关闭。
// 证据：15002503「自身处于状态命中上升状态时，清除…，其后对全体敌方目标造成伤害，有 70% 的概率…」
// ——「其后」把「时」的作用域收在前面的清增益动作上，不约束后面的伤害与减益。
var batch7SequenceResetMarkers = []string{"其后", "之后", "随后", "然后"}

// Batch7ClauseBinding 一个状态名在原文里绑定的数值。
type Batch7ClauseBinding struct {
	Probability int32
	Duration    int32
	ProbOK      bool
	DurOK       bool
}

// batch7ActiveSegment 取主动段（首个换行前）并局部剥标签。
func batch7ActiveSegment(text string) string {
	active := text
	if i := strings.Index(active, "\n"); i >= 0 {
		active = active[:i]
	}
	active = reBatch7Tag.ReplaceAllString(active, "")
	return strings.ReplaceAll(active, "\u00a0", " ")
}

// batch7Sentences 按句号/分号切句（不切逗号：15002603「分别有…和…」共用一句）。
func batch7Sentences(active string) []string {
	fields := strings.FieldsFunc(active, func(r rune) bool {
		return r == '。' || r == '；'
	})
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		if strings.TrimSpace(f) != "" {
			out = append(out, f)
		}
	}
	return out
}

// batch7HasConditional 判断一个作用域片段里是否出现条件词。
func batch7HasConditional(scope string) bool {
	for _, w := range batch7ConditionalTerms {
		if strings.Contains(scope, w) {
			return true
		}
	}
	return false
}

// batch7ConditionScope 把概率短语之前的文本裁到「最近一次顺序重置词之后」，
// 只让**真正约束这条概率短语**的条件词参与否决（t218 R1）。
func batch7ConditionScope(prefix string) string {
	cut := 0
	for _, marker := range batch7SequenceResetMarkers {
		if i := strings.LastIndex(prefix, marker); i >= 0 {
			if end := i + len(marker); end > cut {
				cut = end
			}
		}
	}
	return prefix[cut:]
}

// Batch7StateBindingFromText 从主动段原文里按状态名取该状态自己的 (概率, 持续)。
//
// 规则（t214 §6.1）：
//  1. 按 。； 切句，**恰好一句**含该状态名，否则 ok=false（歧义或缺失都 fail-open）；
//  2. 该句内「N% 的概率」若有多处，必须恰好一处其**后续片段**（到下一个逗号/句读为止）
//     含该状态名——这是 15002503「两条概率子句」与 15002603「一个概率两个状态」的区分点；
//  3. 该概率短语的条件作用域（最近重置词之后的前缀）不得含条件词；
//  4. 持续回合 = 概率短语之后、下一条概率短语之前的窗口里唯一的「持续 N 回合」（0<N<=10）；
//     同窗口多个持续值 ⇒ 歧义 fail-open。
func Batch7StateBindingFromText(text, stateName string) (Batch7ClauseBinding, bool) {
	var zero Batch7ClauseBinding
	active := batch7ActiveSegment(text)
	name := strings.TrimSpace(stateName)
	if strings.TrimSpace(active) == "" || name == "" {
		return zero, false
	}
	var hit string
	hits := 0
	for _, s := range batch7Sentences(active) {
		if strings.Contains(s, name) {
			hit = s
			hits++
		}
	}
	if hits != 1 {
		return zero, false
	}

	out := Batch7ClauseBinding{}
	probSpans := reBatch7Probability.FindAllStringSubmatchIndex(hit, -1)
	picked := -1
	for _, span := range probSpans {
		tail := hit[span[1]:]
		if cut := strings.IndexAny(tail, "，；。"); cut >= 0 {
			tail = tail[:cut]
		}
		if !strings.Contains(tail, name) {
			continue
		}
		if batch7HasConditional(batch7ConditionScope(hit[:span[0]])) {
			continue
		}
		if picked >= 0 {
			return zero, false // 同名多处概率 ⇒ 歧义
		}
		picked = span[0]
		raw := hit[span[2]:span[3]]
		v, err := strconv.ParseFloat(raw, 64)
		if err != nil || v <= 0 || v > 100 {
			return zero, false
		}
		out.Probability = int32(v + 0.5)
		if out.Probability <= 0 || out.Probability > 100 {
			return zero, false
		}
		out.ProbOK = true
	}
	if picked < 0 {
		return zero, false
	}

	// 持续回合窗口：本条概率短语之后，到下一条概率短语（若有）为止。
	windowEnd := len(hit)
	for _, span := range probSpans {
		if span[0] > picked {
			windowEnd = span[0]
			break
		}
	}
	start := picked
	for _, span := range probSpans {
		if span[0] == picked {
			start = span[1]
			break
		}
	}
	window := hit[start:windowEnd]
	durs := reBatch7Duration.FindAllStringSubmatch(window, -1)
	if len(durs) == 1 {
		n, err := strconv.Atoi(durs[0][1])
		if err == nil && n > 0 && n <= batch7MaxDuration {
			out.Duration = int32(n)
			out.DurOK = true
		}
	}
	return out, true
}

// Batch7ClauseBindings 解析主动段里**所有**用〈〉标出的状态名各自的绑定值（诊断/测试用）。
func Batch7ClauseBindings(text string) map[string]Batch7ClauseBinding {
	out := make(map[string]Batch7ClauseBinding, 2)
	active := batch7ActiveSegment(text)
	if strings.TrimSpace(active) == "" {
		return out
	}
	for _, name := range batch7StateNamesInText(active) {
		if b, ok := Batch7StateBindingFromText(text, name); ok {
			out[name] = b
		}
	}
	return out
}

// batch7StateNamesInText 取主动段里〈…〉包住的状态名（原文用书名号包状态名）。
func batch7StateNamesInText(active string) []string {
	out := make([]string, 0, 2)
	for {
		i := strings.Index(active, "〈")
		if i < 0 {
			break
		}
		rest := active[i+len("〈"):]
		j := strings.Index(rest, "〉")
		if j < 0 {
			break
		}
		name := strings.TrimSpace(rest[:j])
		if name != "" {
			dup := false
			for _, prev := range out {
				if prev == name {
					dup = true
					break
				}
			}
			if !dup {
				out = append(out, name)
			}
		}
		active = rest[j+len("〉"):]
	}
	return out
}

// batch7FailOpenSeen 让 fail-open 只报一次，避免每次组 spec 刷屏。
var batch7FailOpenSeen sync.Map

func batch7NoteFailOpen(kind string, overviewID, level int32, reason string) {
	key := kind + ":" + strconv.Itoa(int(overviewID)) + ":" + strconv.Itoa(int(level)) + ":" + reason
	if _, loaded := batch7FailOpenSeen.LoadOrStore(key, struct{}{}); loaded {
		return
	}
	log.Printf("[COMBAT] t225 %s fail-open（%s），技能 %d L%d 保留旧值", kind, reason, overviewID, level)
}

// batch7ApplyStateBindings 按状态名把原文的 Probability/Duration 写到对应 spec 上。
//
// 只写命中的条目的这两个字段：不改 StateID / ItemShowID / IsDebuff / HasMods，
// 不改 itemshow→state 的代表行选择，不碰 t38 伪状态垫片、抵抗门、追加回合路径、tick。
func batch7ApplyStateBindings(overviewID, level int32, specs []ActiveBuffSpec) []ActiveBuffSpec {
	if len(specs) == 0 {
		return specs
	}
	needProb := batch7ProbSkills[overviewID]
	needDur := batch7DurSkills[overviewID]
	if !needProb && !needDur {
		return specs
	}
	mgr := config.GetConfigManager()
	if mgr == nil {
		batch7NoteFailOpen("bind", overviewID, level, "配置单例缺失")
		return specs
	}
	text, ok := skilltext.DescFor(overviewID, level)
	if !ok || strings.TrimSpace(text) == "" {
		batch7NoteFailOpen("bind", overviewID, level, "无精确等级文案（禁 near 回落）")
		return specs
	}
	for i := range specs {
		name := ""
		if is, ok := mgr.GetItemShow(specs[i].ItemShowID); ok && is != nil {
			name = strings.TrimSpace(is.Name)
		}
		if name == "" {
			batch7NoteFailOpen("bind", overviewID, level, "spec 无 itemshow 名称")
			continue
		}
		b, ok := Batch7StateBindingFromText(text, name)
		if !ok {
			batch7NoteFailOpen("bind", overviewID, level, "状态名 "+name+" 无唯一子句/歧义")
			continue
		}
		if needProb && b.ProbOK {
			specs[i].Probability = b.Probability
		}
		if needDur && b.DurOK {
			specs[i].Duration = b.Duration
		}
	}
	return specs
}
