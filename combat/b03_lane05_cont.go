package combat

// B03-G05 续接（t14）：两条**机制层**实现，供本组两句原证子句落地，也给 03/04 后续归属钩子复用。
//
// 依据：docs/analysis/skills_parallel_six_batch03_20261114/shared/ATTACK_RESOLUTION.md（t13 公共原证）
// + 本次实查（BuffstateData/ItemshowData/Msg.proto/device Lua/Bufftick）。
//
// ① 15007601 原文「有 N% 概率造成 2 个〈电击〉状态，持续 2 回合」的**数量语义**
//    - 原文数量只在文案里：SkilloverviewData.lvNDesc2 只有一条 itemshow（15007601 L1..L6 全为 50999802），
//      ItemshowData 50999802 与 BuffstateData 50000331 都没有「叠层/计数」列（实查字段全集）。
//    - wire 侧 BUFFSTATEDATABAG 只有 buffstateid/buffduration/buffisnew（Msg.proto:557-561），
//      **没有计数字段** ⇒ 原版要表达「2 个」只能下发 bufflist 两条同 stateid 条目。
//    - 服务端 DOT 结算按实例逐个走（buff_tick.go:253 for _, b := range f.Buffs → automaticStatusDOTDamage），
//      因此两个实例 = 每回合两次「攻击力 30% 伤害、无视 70% 防御」。
//    - 跨次叠层上限原文未给 ⇒ 保守口径：实例数向本次原文数量补齐，不无限叠（多次施放只刷新/补齐）。
//    - 次数型状态（Uses>0）不复制：原文的「个」与「次数」是否同一量纲未证，宁可不动。
//
// ② 具名命中率加成（15007703「「最终黎明」命中率额外提高 50%」）在本 lane **未实装**：
//    攻击命中检定公式与数值单位都缺原证（shared/ATTACK_RESOLUTION.md §1.1/§4），t14 曾以"授予 +
//    判定层读取留痕"占位，但既不改变任何判定也不产生输出，属伪消费者 —— t21 已整段移除
//    （含 B03HitRateGrant/B03GrantHitRate/B03HitRateGrantFor/阶段计数与对应用例）。
//    该子句在 REPORT 明确保持"未生效 / 原关系公式缺证"，不再算已接。

import (
	"regexp"
	"strconv"
	"strings"

	"server/config"
)

var reB03T14CountPrefix = regexp.MustCompile("([0-9]+)\\s*个\\s*[〈「]?\\s*")

// ---- ① 「N 个〈状态〉」 ----

// b03T14MaxSameCastInstances 同次施放允许复制的实例数上限（原文实测最大 2；
// 上限只防配表异常，不参与语义判断）。
const b03T14MaxSameCastInstances = 4

// b03T14StateDisplayName 取状态显示名（BuffstateData.buffItemShow → ItemshowData.name）。
// 原句「2 个〈电击〉」的「电击」就是这行 name（ItemshowData 50999802 name=电击）。
func b03T14StateDisplayName(stateID int32) (string, bool) {
	mgr := config.GetConfigManager()
	if mgr == nil || stateID == 0 {
		return "", false
	}
	st, ok := mgr.GetBuffState(stateID)
	if !ok || st == nil || st.ItemShow == 0 {
		return "", false
	}
	show, ok := mgr.GetItemShow(st.ItemShow)
	if !ok || show == nil {
		return "", false
	}
	name := strings.TrimSpace(show.Name)
	if name == "" {
		return "", false
	}
	return name, true
}

// b03T14CountMatch 匹配「N 个〈name〉」/「N 个name」（原文两种写法都出现：
// I18n 带〈〉，lvNDesc 不带）；使用包级预编译正则避免函数体内编译。
func b03T14CountMatch(text, name string) (int, bool) {
	if text == "" || name == "" {
		return 0, false
	}
	for _, loc := range reB03T14CountPrefix.FindAllStringSubmatchIndex(text, -1) {
		if !strings.HasPrefix(text[loc[1]:], name) {
			continue
		}
		n, err := strconv.Atoi(text[loc[2]:loc[3]])
		if err != nil || n < 2 || n > b03T14MaxSameCastInstances {
			return 0, false
		}
		return n, true
	}
	return 0, false
}

// b03T14StateInstanceCount 该技能该等级原文对 stateID 声明的同次施加个数（>=2 才 ok）。
func b03T14StateInstanceCount(ovID, level, stateID int32) (int, bool) {
	name, ok := b03T14StateDisplayName(stateID)
	if !ok {
		return 0, false
	}
	for _, text := range t144ExactTexts(ovID, level) {
		if n, hit := b03T14CountMatch(text, name); hit {
			return n, true
		}
	}
	return 0, false
}
