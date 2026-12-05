package combat

import (
	"regexp"
	"strconv"
	"strings"

	"server/skilltext"
)

// t278：五个觉醒版状态按原文补时长，外加 15003704「速度下降」的错误宿主路由与 15003004「持续恢复」概率。
//
// 依据 t276 裁决（A 时长门 pass / B 3704 路由 pass 附 AWK-P2 缺口 / C 3004 概率条件 pass）：
//
//	15003004 持续恢复 50999804 → 40402154：原文「击杀敌人时，会赋予自身〈持续恢复〉状态，持续 2 回合」⇒ d=2，
//	          状态子句无百分比 ⇒ p=100（现状 35 来自「生命值低于 40%/提高至 4 倍」旁边的数字误抓）。
//	15003304 不可强化 50999605 → 50000271：原文「对全体目标造成〈不可强化〉状态，持续 2 回合」⇒ d=2（p 已 100，不写）。
//	15003604 隐匿 50999505 → 50033250 与 防护罩 50999701 → 40101143：原文同一句「…〈隐匿〉状态和自身 120% 攻击力的
//	          <防护罩状态>，持续 2 回合」⇒ 两者 d=2；同句的〈眩晕〉(50999602→50000201) 原文 d=1 ⇒ **不列入名单**、
//	          保持冻结；伪 itemshow（state 号等于 itemshow 号、BuffstateData 无对应行）不在名单内，不参与绑定。
//	15003704 速度下降 50999209 → 21000031：原文「有 75% 的概率对目标造成〈速度下降〉状态，持续 2 回合」⇒ d=2，
//	          且宿主应为**敌方**（现状 Desc2 无宿主字段，非 debuff ⇒ 兜底挂施法者）⇒ IsDebuff=true 走敌方 liveTargets
//	          与既有抵抗门。概率**保持现状 p=100（双 % 回退）不写**：AWK-P2 缺口——原文 75/75/75/85/85/100/100/100，
//	          与 spec 的 100 分歧**未修**，本任务不擅自修 3704 概率（t276 B 明确要求）。
//
// 边界：
//   - 只写 Duration / Probability / IsDebuff 三项，StateID / HasMods / 目标池 / 段表一概不碰；
//   - 3304「全体目标」宿主范围未定性（t276 §4.3.5）⇒ 不动宿主；3704 击退行动条 30%、多段、CD 延长等 M 项不动；
//   - 段级绑定在本文件自实现（awkStateBindFromText）：t248 的 Batch8DurationFromText 是**句级**的，3604 同一句里
//     眩晕+隐匿+防护罩三条状态会被判歧义；t272 的段级版以「含『持续』」判窗口终点，会被状态名「持续恢复」自身命中，
//     故这里用「持续 N 回合」正则命中作为终点判据。两者都不改：t248 文件与 t272 文件一行未动；
//   - 超等级（无精确等级原文）/分句不唯一 ⇒ 整条 fail-open 保旧；名单置空即回滚，无 env 开关；
//   - 与 2704（t272 的艾莉卡觉醒 S3）是不同技能，不串号；3702 基础版与本名单无关，零波及。

// awkStateRule 一个 itemshow 条目的原文绑定策略。
type awkStateRule struct {
	DurFromText  bool // 取本状态语义段的「持续 N 回合」
	ProbFromText bool // 取本状态语义段的概率（段内无 % ⇒ 100）
	RouteEnemy   bool // true ⇒ IsDebuff=true（敌方 liveTargets + 抵抗门），仅当原文段不是「自身」宿主
}

// awkStateRules 名单：觉醒技能 → itemshow → 策略。清空即回滚。
var awkStateRules = map[int32]map[int32]awkStateRule{
	15003004: {
		50999804: {DurFromText: true, ProbFromText: true}, // 持续恢复：d2 + p100（C）
	},
	15003304: {
		50999605: {DurFromText: true}, // 不可强化：只补 d2（p 已 100）
	},
	15003604: {
		50999505: {DurFromText: true}, // 隐匿：d2
		50999701: {DurFromText: true}, // 防护罩：d2（盾量 0 属 M3，未修）
		// 50999602 眩晕：原文 d=1，**故意不列**（冻结锚）
	},
	15003704: {
		50999209: {DurFromText: true, RouteEnemy: true}, // 速度下降：d2 + 翻敌方；概率不写（AWK-P2）
	},
}

var (
	reAwkPct = regexp.MustCompile("([0-9]+(?:\\.[0-9]+)?)\\s*%")
	// 原文把数字包在富文本里（持续<color=#207cef> 2 </color>回合），数字两侧允许夹标签。
	reAwkDur = regexp.MustCompile("持续(?:\\s*<[^>]*>)*\\s*([0-9]+)(?:\\s*<[^>]*>)*\\s*回合")
)

// awkStateSegments 把原文切成最小语义段：句号/分号/逗号/换行都是边界。
func awkStateSegments(text string) []string {
	fields := strings.FieldsFunc(text, func(r rune) bool {
		return r == '。' || r == '；' || r == ';' || r == '，' || r == '\n'
	})
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		if s := strings.TrimSpace(f); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// awkStateBinding 一个状态在自己语义段窗口内的原文绑定结果。
type awkStateBinding struct {
	Window   string
	Prob     int32 // 窗口内唯一百分比；无百分比 ⇒ 100
	ProbOK   bool
	Dur      int32
	DurOK    bool
	SelfHost bool
}

// awkStateBindFromText 段级绑定：先定位「含状态名且不含提高至」的唯一一段，再向后并到**第一个能让时长正则命中**的段
// （最多 3 段），命中的窗口才算该状态自己的字段范围。
//
// 与 t272 的段级实现同机理但窗口终点判据不同：这里用「持续 N 回合」正则命中，而非「含『持续』二字」——
// 否则像「持续恢复」这种状态名本身含「持续」，窗口会在名称段就停住、读不到后面的回合数（t278 实测踩到）。
func awkStateBindFromText(text, stateName string) awkStateBinding {
	var out awkStateBinding
	name := strings.TrimSpace(stateName)
	if name == "" {
		return out
	}
	segs := awkStateSegments(text)
	idx, hits := -1, 0
	for i, s := range segs {
		if !strings.Contains(s, name) || strings.Contains(s, "提高至") {
			continue
		}
		idx, hits = i, hits+1
	}
	if hits != 1 || idx < 0 {
		return out
	}
	end := idx
	for end < len(segs) && len(reAwkDur.FindAllStringSubmatch(segs[end], -1)) == 0 && end-idx < 3 {
		end++
	}
	if end >= len(segs) {
		end = len(segs) - 1
	}
	out.Window = strings.Join(segs[idx:end+1], "，")
	out.SelfHost = strings.Contains(out.Window, "自身")
	switch pcts := reAwkPct.FindAllStringSubmatch(out.Window, -1); len(pcts) {
	case 0:
		out.Prob = 100
		out.ProbOK = true
	case 1:
		if v, err := strconv.ParseFloat(pcts[0][1], 64); err == nil && v > 0 && v <= 100 {
			out.Prob = int32(v + 0.5)
			out.ProbOK = true
		}
	}
	if durs := reAwkDur.FindAllStringSubmatch(out.Window, -1); len(durs) == 1 {
		if n, err := strconv.Atoi(durs[0][1]); err == nil && n >= 1 && n <= 20 {
			out.Dur = int32(n)
			out.DurOK = true
		}
	}
	return out
}

// batch8AwakeApplyStateGates 觉醒状态静态门（单一出口）。
//
// 先按 t278 的名单写 Duration / IsDebuff（原文语义段绑定），再交 t284 的 P2 数值门写速度下降概率。
// 两段各有独立名单：t278 名单为空/不命中/原文缺失的早退**不影响** P2 执行（P2 自己判名单与原文），
// 反向清空 t284 的 P2 表也不会动到本函数的时长/宿主/路由。
func batch8AwakeApplyStateGates(overviewID, level int32, specs []ActiveBuffSpec) []ActiveBuffSpec {
	out := awkStateApplyDurationRules(overviewID, level, specs)
	return batch8AwakeNumericApplySpeedDownProb(overviewID, level, out)
}

// awkStateApplyDurationRules 是 t278 的静态门本体：按原文语义段写 Duration / IsDebuff（含敌方路由）。
//
// 名单为空或无精确等级原文即原样返回；只写这两个字段，其余一律不碰。
func awkStateApplyDurationRules(overviewID, level int32, specs []ActiveBuffSpec) []ActiveBuffSpec {
	rules := awkStateRules[overviewID]
	if len(rules) == 0 || len(specs) == 0 {
		return specs
	}
	text, ok := skilltext.DescFor(overviewID, level)
	if !ok || strings.TrimSpace(text) == "" {
		batch8ProbWarnOnce("t278-text-failopen", overviewID, level, "无精确等级原文，保旧值")
		return specs
	}
	for i := range specs {
		rule, listed := rules[specs[i].ItemShowID]
		if !listed {
			continue
		}
		name := batch8StateNameForItemshow(specs[i].ItemShowID)
		if name == "" {
			batch8ProbWarnOnce("t278-name-failopen", overviewID, level, "itemshow 名称缺失，保旧值")
			continue
		}
		got := awkStateBindFromText(text, name)
		if !got.DurOK || (rule.ProbFromText && !got.ProbOK) {
			// 告警 key 带状态名：同一 level 多个状态各自可告警一次，不被去重吞掉。
			batch8ProbWarnOnce("t278-bind-"+name, overviewID, level, "状态="+name+" 语义段绑定不唯一，保旧值")
			continue
		}
		if rule.RouteEnemy {
			if got.SelfHost {
				// 防御性：原文若是「自身」宿主，绝不翻成敌方。
				batch8ProbWarnOnce("t278-host-guard", overviewID, level, "状态="+name+" 原文为自身宿主，保持旧宿主")
			} else {
				specs[i].IsDebuff = true
			}
		}
		if rule.ProbFromText {
			specs[i].Probability = got.Prob
		}
		if rule.DurFromText {
			specs[i].Duration = got.Dur
		}
	}
	return specs
}
