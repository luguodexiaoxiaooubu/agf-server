package combat

// t265（依据 t260 分项裁决：F1-base pass / F1-hp 条件 pass / O1-a pass）——
// 恢复两处「服务端概率」：
//
//	F1  15003301（梅瑞狄斯 S1「惘之触腕」）× 50999611（技能干扰，state 40901202）
//	    基础概率按原文逐级 40/40/50/50/60/70/70；
//	    自身生命比例低于 50% 时，强化为 70/70/80/80/90/100/100。
//	O1-a 15003703（希尔雷安 S3）× 50999009（速度上升）
//	    状态子句没有百分比 ⇒ 无条件生效（100）。同句的 40%/50% 属于「推进自身行动条」
//	    另一通道（O1-c 缺证暂停，本文件不碰）。
//
// 为什么需要两个门：
//   - 静态门（batch8ApplyProbabilityGates）在 spec 构建链上按原文基率写 Probability；
//   - 运行时门（batch8ApplyProbabilityRuntime）在**既有掷骰之前**按「施放时自身 HP 快照」
//     换成强化值，让同一次施放仍然只掷一次骰（active_buffs.go 的 rand.Int31n(100) 一处），
//     不新增第二次随机、不动抵抗门（每目标独立，生产 13%）。
//
// 明确不做（t260 §2 + 本任务 Out of scope）：
//   - 不实现 3301 跨技能减 CD（渊牢法则，另列取证）、不实现 O1-b（友方宿主）与 O1-c（行动条）；
//   - 不动 StateID / IsDebuff / Duration / liveTargets / Rates / 段表 / CP / CD / 目标池 / tick；
//   - 2703 / 2704 冻结不动（O2 不在本任务批准范围内）；
//   - 无环境开关：两个名单置空即整批回滚（含运行时 HP 强化）。
//
// 时点声明（推断，非已证）：HP 取「施放同一次技能的起始快照」，原版判定时点**未知**
// （t260 F1-hp 的条件就是这个前提）。该口径只用于 15003301，禁止复用到其他技能。

import (
	"log"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"server/config"
	"server/skilltext"
)

// batch8ProbabilityStates 静态概率门名单：技能 → itemshow → true。
// 只有这两个条目；50999611 / 50999009 的其他使用者（15002703/15002704/15000604）不受影响。
var batch8ProbabilityStates = map[int32]map[int32]bool{
	15003301: {50999611: true},
	15003703: {50999009: true},
}

// batch8SelfHPEmpowerSkills 运行时「自身 HP<50% 强化」名单：只有 15003301（t260 硬限定，禁复用）。
var batch8SelfHPEmpowerSkills = map[int32]bool{
	15003301: true,
}

// batch8HPEmpowerThreshold 原文阈值（「自身生命比例低于 50%」）。
// 解析出的阈值必须恰好等于它，否则视为原文校验不唯一 ⇒ 保旧、不猜。
const batch8HPEmpowerThreshold int32 = 50

// batch8ProbabilityExpect 合同期望值，**只用于「原文与合同分歧」告警**，不参与写入。
var batch8ProbabilityExpect = map[int32]map[int32][2]int32{
	15003301: {
		1: {40, 70}, 2: {40, 70}, 3: {50, 80}, 4: {50, 80}, 5: {60, 90}, 6: {70, 100}, 7: {70, 100},
	},
	15003703: {
		1: {100, 0}, 2: {100, 0}, 3: {100, 0}, 4: {100, 0}, 5: {100, 0},
	},
}

var (
	// reBatch8TextTag 只在本文件内剥富文本标签（不依赖 other task 的 helper）。
	reBatch8TextTag = regexp.MustCompile(`(?is)</?(?:color(?:=[^>]*)?|b|i|size(?:=[^>]*)?)>`)

	// reBatch8ClausePct 子句内的百分比（可能带小数，如 104.1%）。
	reBatch8ClausePct = regexp.MustCompile("([0-9]+(?:\\.[0-9]+)?)\\s*%")

	// reBatch8Empower 强化句「…提高至 N%」。
	reBatch8Empower = regexp.MustCompile("提高至\\s*([0-9]+)\\s*%")

	// reBatch8HPCond 强化条件「…生命比例低于 N%」。
	reBatch8HPCond = regexp.MustCompile("生命比例低于\\s*([0-9]+)\\s*%")
)

// batch8ActiveText 取主动段（首个换行前）并局部剥富文本标签，不改全局 MaskNumbers。
func batch8ActiveText(text string) string {
	active := strings.ReplaceAll(text, "\u00a0", " ")
	if i := strings.Index(active, "\n"); i >= 0 {
		active = active[:i]
	}
	return reBatch8TextTag.ReplaceAllString(active, "")
}

// batch8Clauses 按 。；，、 切子句（比 batch7/batch8 的句级切分更细：
// 15003703 的「伤害…，为全体己方目标赋予〈速度上升〉状态」共处一句，必须切到逗号级
// 才不会把伤害百分比当成增益概率）。
func batch8Clauses(active string) []string {
	fields := strings.FieldsFunc(active, func(r rune) bool {
		switch r {
		case '。', '；', '，', '、':
			return true
		}
		return false
	})
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		if s := strings.TrimSpace(f); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// Batch8StateProbability 一个状态在原文里的概率绑定结果。
type Batch8StateProbability struct {
	Base       int32 // 基础概率（无百分比子句 ⇒ 100）
	Empower    int32 // 强化概率（无强化句 ⇒ 0 且 EmpowerOK=false）
	Threshold  int32 // 强化阈值（原文值，必须等于 batch8HPEmpowerThreshold 才启用）
	BaseOK     bool  // 基础概率是否唯一解析成功
	EmpowerOK  bool  // 强化句与阈值是否都唯一解析成功
	EmpowerRaw string
}

// Batch8StateProbabilityFromText 从主动段原文中按状态名取该状态子句的概率。
//
// 规则（t260 F1-base/F1-hp/O1-a）：
//  1. 逗号级子句里**恰好一个**含状态名且不含「提高至」⇒ 基础子句；含「提高至」的另算强化子句；
//  2. 基础子句里百分比数量：0 个 ⇒ 100（无条件生效）；1 个 ⇒ 该值；多个 ⇒ fail-open；
//  3. 强化子句（可缺）里「提高至 N%」必须唯一；阈值子句里「生命比例低于 N%」必须唯一且等于 50；
//  4. 0 < 概率 <= 100，否则 fail-open。
func Batch8StateProbabilityFromText(text, stateName string) Batch8StateProbability {
	var out Batch8StateProbability
	active := batch8ActiveText(text)
	name := strings.TrimSpace(stateName)
	if strings.TrimSpace(active) == "" || name == "" {
		return out
	}
	var baseClause, empowerClause, condClause string
	baseHits, empowerHits, condHits := 0, 0, 0
	for _, c := range batch8Clauses(active) {
		hasName := strings.Contains(c, name)
		hasEmpower := strings.Contains(c, "提高至")
		if hasName && !hasEmpower {
			baseClause = c
			baseHits++
		}
		if hasName && hasEmpower {
			empowerClause = c
			empowerHits++
		}
		if strings.Contains(c, "生命比例低于") {
			condClause = c
			condHits++
		}
	}
	if baseHits != 1 {
		return out
	}
	pcts := reBatch8ClausePct.FindAllStringSubmatch(baseClause, -1)
	switch len(pcts) {
	case 0:
		out.Base = 100
		out.BaseOK = true
	case 1:
		v, err := strconv.ParseFloat(pcts[0][1], 64)
		if err == nil && v > 0 && v <= 100 {
			out.Base = int32(v + 0.5)
			out.BaseOK = true
		}
	}
	if !out.BaseOK {
		return out
	}
	if empowerHits == 0 {
		return out // O1-a：无强化句（15003703）——只有基础概率
	}
	if empowerHits != 1 || condHits != 1 {
		return out
	}
	ms := reBatch8Empower.FindAllStringSubmatch(empowerClause, -1)
	if len(ms) != 1 {
		return out
	}
	v, err := strconv.ParseFloat(ms[0][1], 64)
	if err != nil || v <= 0 || v > 100 {
		return out
	}
	out.Empower = int32(v + 0.5)
	out.EmpowerRaw = ms[0][1]
	cs := reBatch8HPCond.FindAllStringSubmatch(condClause, -1)
	if len(cs) != 1 {
		return out
	}
	th, err := strconv.Atoi(cs[0][1])
	if err != nil || int32(th) != batch8HPEmpowerThreshold {
		// 原文校验不唯一/阈值不符 ⇒ 不启用强化，保旧（t260：不拼猜测）。
		return out
	}
	out.Threshold = int32(th)
	out.EmpowerOK = true
	return out
}

var batch8ProbWarned sync.Map

func batch8ProbWarnOnce(kind string, overviewID, level int32, msg string) {
	key := kind + ":" + strconv.Itoa(int(overviewID)) + ":" + strconv.Itoa(int(level))
	if _, loaded := batch8ProbWarned.LoadOrStore(key, true); loaded {
		return
	}
	log.Printf("[Combat] t265 %s skill=%d lv=%d %s", kind, overviewID, level, msg)
}

// batch8StateNameForItemshow 取 ItemshowData 名称（按名绑定原文子句的键）。
func batch8StateNameForItemshow(itemShowID int32) string {
	mgr := config.GetConfigManager()
	if mgr == nil {
		return ""
	}
	if is, ok := mgr.GetItemShow(itemShowID); ok && is != nil {
		return strings.TrimSpace(is.Name)
	}
	return ""
}

// batch8ApplyProbabilityGates 静态门：按原文基础概率写 spec.Probability。
// 只写 Probability；StateID / IsDebuff / Duration 一概不碰。名单为空即回滚。
func batch8ApplyProbabilityGates(overviewID, level int32, specs []ActiveBuffSpec) []ActiveBuffSpec {
	if len(specs) == 0 {
		return specs
	}
	listed := batch8ProbabilityStates[overviewID]
	if len(listed) == 0 {
		return specs
	}
	text, ok := skilltext.DescFor(overviewID, level)
	if !ok || strings.TrimSpace(text) == "" {
		batch8ProbWarnOnce("prob-failopen", overviewID, level, "无精确等级原文，保旧值")
		return specs
	}
	for i := range specs {
		if !listed[specs[i].ItemShowID] {
			continue
		}
		name := batch8StateNameForItemshow(specs[i].ItemShowID)
		if name == "" {
			batch8ProbWarnOnce("prob-failopen", overviewID, level, "itemshow 名称缺失，保旧值")
			continue
		}
		got := Batch8StateProbabilityFromText(text, name)
		if !got.BaseOK {
			batch8ProbWarnOnce("prob-failopen", overviewID, level, "状态="+name+" 基础概率子句不唯一，保旧值")
			continue
		}
		if exp, ok := batch8ProbabilityExpect[overviewID][level]; ok && exp[0] != got.Base {
			batch8ProbWarnOnce("prob-divergence", overviewID, level, "状态="+name+" 原文="+itoa32(got.Base)+" 合同="+itoa32(exp[0])+" 取原文")
		}
		specs[i].Probability = got.Base
	}
	return specs
}

// batch8ProbAuditForTest 测试钩子：在既有掷骰**之前**记录将要使用的概率（生产为 nil，零影响）。
var batch8ProbAuditForTest func(overviewID, level, itemShowID, probability int32)

// SetBatch8ProbabilityAuditForTest 安装/清除概率审计钩子；返回还原函数。
func SetBatch8ProbabilityAuditForTest(fn func(overviewID, level, itemShowID, probability int32)) func() {
	prev := batch8ProbAuditForTest
	batch8ProbAuditForTest = fn
	return func() { batch8ProbAuditForTest = prev }
}

// batch8ApplyProbabilityRuntime 运行时门：在**既有概率掷骰之前**按施放时自身 HP 快照
// 把 15003301 的技能干扰概率换成强化值（仅本技能）。不新增随机、不改抵抗门。
func batch8ApplyProbabilityRuntime(actor *CombatFighter, sk *CombatSkill, specs []ActiveBuffSpec) []ActiveBuffSpec {
	if actor == nil || sk == nil || len(specs) == 0 {
		return specs
	}
	listed := batch8ProbabilityStates[sk.OverviewID]
	if len(listed) == 0 {
		return specs
	}
	empowerSkill := batch8SelfHPEmpowerSkills[sk.OverviewID]
	lowHP := false
	if empowerSkill {
		// 严格小于 50%：用整数比，避免 int 截断把「恰好 50%」判成低血。
		lowHP = int64(actor.HP)*100 < int64(actor.MaxHP)*int64(batch8HPEmpowerThreshold)
	}
	for i := range specs {
		if !listed[specs[i].ItemShowID] {
			continue
		}
		if empowerSkill {
			name := batch8StateNameForItemshow(specs[i].ItemShowID)
			if name != "" {
				text, ok := skilltext.DescFor(sk.OverviewID, sk.SkillLevel)
				if ok && strings.TrimSpace(text) != "" {
					got := Batch8StateProbabilityFromText(text, name)
					if got.EmpowerOK {
						if lowHP {
							specs[i].Probability = got.Empower
						} else if got.BaseOK {
							specs[i].Probability = got.Base
						}
					} else if got.BaseOK {
						// 强化句/阈值原文不唯一 ⇒ 只保留基础概率，不猜强化值。
						specs[i].Probability = got.Base
						batch8ProbWarnOnce("empower-failopen", sk.OverviewID, sk.SkillLevel, "状态="+name+" 强化句或阈值不唯一，只用基础概率")
					}
				}
			}
		}
		if fn := batch8ProbAuditForTest; fn != nil {
			fn(sk.OverviewID, sk.SkillLevel, specs[i].ItemShowID, specs[i].Probability)
		}
	}
	return specs
}
