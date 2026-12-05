package combat

// t248（依据 t241 §2 批准合同 + R1–R7）——第八批「指定状态持续回合」与「两处错误宿主」最小修复。
//
// 只做两件事，且两件事各自独立（sibling 门，互不依赖）：
//
//	D2 时长门：把四个技能里**指定状态**的原文「持续 N 回合」写回该状态自己的 spec.Duration。
//	   15003602 速度上升→2；15003603 隐匿→2、眩晕→1（原文即 1，同值写入，保持回归锚）；
//	   15003702 速度下降→2；15003703 速度上升→2。**Probability 一个字节都不碰**。
//	D3 路由门：只把两对（技能 × itemshow）的 IsDebuff 翻成 true，让状态从「错误宿主＝施法者」
//	   回到 applyActiveSkillBuffsLocked 的 debuff 分支（recipients=liveTargets、抵抗门照常）：
//	   15003301×50999611（技能干扰 40901202）、15003702×50999209（速度下降 21000031）。
//	   代表状态 ID / liveTargets / 抵抗旧链 / 概率 / 时长一律不动（t241 §2 D3）。
//
// 明确不做（t241 §3 + 本任务 Out of scope）：
//   - 不动 itemshow 全局语义（50999009 被 15000604/15002704/15003703 共用 ⇒ 时长门按技能名单设范围）；
//   - 不切代表状态行、不改 BuildSkillListPb、不动 Rates/目标池/段表/tick/概率；
//   - 不实现 15003301 的 HP<50% 条件概率与 40%→70% 阶梯（F1 另立任务），其生产概率仍恒 100；
//   - 不修 15003703 的落点（原文全体己方 vs 现有仅自身）与概率 40/50（O1 另立任务），本任务只改其时长；
//   - 不波及 15002703/15002704 共用 50999611 的 O2 疑点；
//   - 不加环境开关：两个名单置空即整批回滚（t241 R5）。

import (
	"log"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"server/config"
	"server/skilltext"
)

// batch8DurationSkills 时长门名单：技能 → 状态名 → 合同期望持续（仅用于「原文与合同分歧」告警，
// 真正写入的值一律取原文，避免名单成为第二套业务真相）。
var batch8DurationSkills = map[int32]map[string]int32{
	15003602: {"速度上升": 2},
	15003603: {"隐匿": 2, "眩晕": 1},
	15003702: {"速度下降": 2},
	15003703: {"速度上升": 2},
}

// batch8DebuffRoutes 路由门名单：技能 → itemshow → 强制 IsDebuff（只有这两对，别处一律不生效）。
var batch8DebuffRoutes = map[int32]map[int32]bool{
	15003301: {50999611: true}, // 技能干扰 40901202（bsType=0，旧逻辑误挂施法者）
	15003702: {50999209: true}, // 速度下降 21000031（bsType=0，同上）
}

// batch8MaxDuration 与 parseActiveDurations / batch7MaxDuration 的上限口径一致。
const batch8MaxDuration = 10

var (
	// reBatch8Tag 只在本文件内剥富文本标签（<color=...>…</color>），不改全局 MaskNumbers。
	reBatch8Tag = regexp.MustCompile(`(?is)</?(?:color(?:=[^>]*)?|b|i|size(?:=[^>]*)?)>`)

	// reBatch8Duration 只认「持续 N 回合」（标签已剥）。
	reBatch8Duration = regexp.MustCompile("持续\\s*([0-9]+)\\s*回合")
)

// batch8ActiveSegment 取主动段（首个换行前）并局部剥标签。被动段不参与（t241 §2）。
func batch8ActiveSegment(text string) string {
	active := text
	if i := strings.Index(active, "\n"); i >= 0 {
		active = active[:i]
	}
	active = reBatch8Tag.ReplaceAllString(active, "")
	return strings.ReplaceAll(active, "\u00a0", " ")
}

// batch8Sentences 按句号/分号切句（不切逗号，保留 15003603「X；Y」两句的独立性）。
func batch8Sentences(active string) []string {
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

// Batch8DurationFromText 从主动段原文里按状态名取该状态自己的「持续 N 回合」。
//
// 规则（t241 R1/R5）：
//  1. 按 。； 切句，**恰好一句**含该状态名，否则 ok=false（缺失/歧义都 fail-open 保旧值）；
//  2. 该句内「持续 N 回合」必须**恰好一处**，否则 fail-open（多值即歧义，不猜）；
//  3. 0 < N <= batch8MaxDuration。
//
// 说明：15003603 的眩晕（对目标）与隐匿（为自身）落在不同分句，按名绑定天然区分，
// 不需要位置绑定，也不整段拒收（t241 R1）。
func Batch8DurationFromText(text, stateName string) (int32, bool) {
	active := batch8ActiveSegment(text)
	name := strings.TrimSpace(stateName)
	if strings.TrimSpace(active) == "" || name == "" {
		return 0, false
	}
	var hit string
	hits := 0
	for _, s := range batch8Sentences(active) {
		if strings.Contains(s, name) {
			hit = s
			hits++
		}
	}
	if hits != 1 {
		return 0, false
	}
	ms := reBatch8Duration.FindAllStringSubmatch(hit, -1)
	if len(ms) != 1 {
		return 0, false
	}
	n, err := strconv.Atoi(ms[0][1])
	if err != nil || n <= 0 || n > batch8MaxDuration {
		return 0, false
	}
	return int32(n), true
}

// batch8Warned 一次性告警去重（fail-open / 原文与合同分歧），避免每发刷屏。
var batch8Warned sync.Map

func batch8WarnOnce(kind string, overviewID, level int32, msg string) {
	key := kind + ":" + strconv.Itoa(int(overviewID)) + ":" + strconv.Itoa(int(level))
	if _, loaded := batch8Warned.LoadOrStore(key, true); loaded {
		return
	}
	log.Printf("[Combat] t248 %s skill=%d lv=%d %s", kind, overviewID, level, msg)
}

// batch8ApplyStateGates 在 batch7ApplyStateBindings 之后统一接线（t241 §2：接在 batch7 后）。
//
// 两个名单各自独立：任一门 fail-open 只保该门旧值，另一门照常生效（同 batch6/batch7 口径）。
func batch8ApplyStateGates(overviewID, level int32, specs []ActiveBuffSpec) []ActiveBuffSpec {
	if len(specs) == 0 {
		return specs
	}
	durNames := batch8DurationSkills[overviewID]
	routes := batch8DebuffRoutes[overviewID]
	if len(durNames) == 0 && len(routes) == 0 {
		return specs
	}

	// D3 路由门：只翻 IsDebuff。此时代表状态行已经选好（stateID 冻结），
	// 分支在内层 applyActiveSkillBuffsLocked 里按 spec.IsDebuff 选 liveTargets。
	if len(routes) > 0 {
		for i := range specs {
			if routes[specs[i].ItemShowID] && !specs[i].IsDebuff {
				specs[i].IsDebuff = true
			}
		}
	}

	// D2 时长门：只写 Duration，来源是**该技能该等级的 I18n 原文**（精确等级，不走 near 回落）。
	if len(durNames) > 0 {
		mgr := config.GetConfigManager()
		if mgr == nil {
			batch8WarnOnce("duration-skip", overviewID, level, "config manager 为空，保旧值")
			return specs
		}
		text, ok := skilltext.DescFor(overviewID, level)
		if !ok || strings.TrimSpace(text) == "" {
			// 超等级 / 缺条目：一律保旧值（t241 R5）。
			batch8WarnOnce("duration-failopen", overviewID, level, "无精确等级原文，保旧值")
			return specs
		}
		for i := range specs {
			name := ""
			if is, ok := mgr.GetItemShow(specs[i].ItemShowID); ok && is != nil {
				name = strings.TrimSpace(is.Name)
			}
			want, listed := durNames[name]
			if !listed || name == "" {
				continue
			}
			d, ok := Batch8DurationFromText(text, name)
			if !ok {
				batch8WarnOnce("duration-failopen", overviewID, level, "状态="+name+" 子句绑定失败，保旧值 d="+itoa32(specs[i].Duration))
				continue
			}
			if d != want {
				// 原文与合同期望分歧：以原文为准（名单不是第二套业务真相），只告警一次。
				batch8WarnOnce("duration-divergence", overviewID, level, "状态="+name+" 原文="+itoa32(d)+" 合同="+itoa32(want)+" 取原文")
			}
			specs[i].Duration = d
		}
	}
	return specs
}
