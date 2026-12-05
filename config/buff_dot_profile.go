package config

// ── t6：DOT 逐跳口径的数据化真源（U1/U6 解除阻塞后建立） ────────────────────
//
// 【为什么要有这个文件】
//
//	改前 combat/buff_tick.go 的 automaticStatusDOTDamage 只认三个写死的
//	BuffstateData id（50000311 腐蚀 / 50000351 烧伤 / 50000331 电击），
//	其余同族状态一律落到「无数值 ⇒ 0 伤害 + 一次性日志」。
//	用 t6 扩展后的 tools/query_config.py 做全表映射后发现：bsInfluence 属
//	10001/10002/10003 的 DOT 状态共 8 个 (bsInfluence, buffItemShow) 族、
//	277/309 行落在三个常量之外，其中两族的原文口径与常量不同：
//	  10001 + Itemshow 50999806「怜悯」：回合开始时，造成目标**当前生命值18%**的伤害
//	  10002 + Itemshow 50451110「裂电激雷」：回合开始时，造成**攻击力45%**的伤害
//	证据：docs/analysis/complete_skill_repair_v2/numeric/U6_DOT_HOT_FAMILY.csv
//	（脚本 tools/scan_buff_mapping.py，输入 BuffstateData/ItemshowData 哈希见
//	 U1U6_SUMMARY.json）。族常量只作现状描述、不作定案 —— 定案一律读本文件的
//	「状态自己的 Itemshow 原文」。
//
// 【边界】
//
//   - 只处理 DOT（10001/10002/10003）。HOT（10004）的 Itemshow 50999804
//     「回合开始时恢复生命值」**不含任何百分比**，BuffeffectData 也没有回血量列，
//     因此 HOT 逐跳量仍无从取值（保持 0 + 未知，绝不猜）。
//   - 解析不出（无原文/无百分比/非「回合开始时」前缀）时返回 false，
//     调用方回落到既有常量分支，行为与改前一致（fail-open）。
//   - 数值单位：Permille = 文案百分比 × 10（与项目既有千分比刻度一致）。
//   - 取整仍沿用 int32 截断（实现选择，不是原版口径；见 t5 §3）。

import (
	"regexp"
	"strconv"
	"strings"
)

// DOTBasis 是逐跳伤害的基量口径。
type DOTBasis int32

const (
	DOTBasisUnknown DOTBasis = iota
	// DOTBasisTargetMaxHP：目标最大生命值（腐蚀 50999801「目标最大生命值5%」）。
	DOTBasisTargetMaxHP
	// DOTBasisCurrentHP：目标当前生命值（怜悯 50999806「当前生命值18%」，逐跳按当期血量）。
	DOTBasisCurrentHP
	// DOTBasisAtk：施加者攻击力快照（电击/烧伤「攻击力N%」）。
	DOTBasisAtk
)

// String 便于日志与测试断言。
func (b DOTBasis) String() string {
	switch b {
	case DOTBasisTargetMaxHP:
		return "target_max_hp"
	case DOTBasisCurrentHP:
		return "current_hp"
	case DOTBasisAtk:
		return "atk"
	}
	return "unknown"
}

// DOTProfile 是一个 DOT 状态的逐跳口径（真源=该状态 BuffstateData.buffItemShow 的 Itemshow 原文）。
type DOTProfile struct {
	StateID    int32
	ItemShow   int32
	Basis      DOTBasis
	Permille   int32 // 百分比 × 10（5% ⇒ 50，18% ⇒ 180，45% ⇒ 450）
	IgnoreDef  int32 // 无视防御千分比（「无视70%的防御力」⇒ 700；0 表示未声明）
	IgnoreCut  bool  // 原文含「无视减伤状态」⇒ 不吃受伤减轻
	PerTurn    bool  // 原文以「回合开始时」声明逐跳（唯一被接受的形态）
	SourceText string
}

var (
	dotPctRe     = regexp.MustCompile("([0-9]+(?:\\.[0-9]+)?)%")
	dotIgnoreDef = regexp.MustCompile("无视([0-9]+(?:\\.[0-9]+)?)%的防御")
)

// dotBasisCandidates 按「最右出现者胜」挑选基量词，避免「目标最大生命值」被「最大生命值」抢先。
var dotBasisCandidates = []struct {
	word  string
	basis DOTBasis
}{
	{"目标最大生命值", DOTBasisTargetMaxHP},
	{"自身最大生命值", DOTBasisTargetMaxHP},
	{"最大生命值", DOTBasisTargetMaxHP},
	{"当前生命值", DOTBasisCurrentHP},
	{"自身攻击力", DOTBasisAtk},
	{"攻击力", DOTBasisAtk},
}

// DOTProfileForState 解析某状态（BuffstateData.id）的 DOT 逐跳口径。
//
// 返回 false 的情形（都表示「本条没有可用的原版数值」，不是加载失败）：
// 状态不存在 / 非 10001-10003 族 / buffItemShow==0 / Itemshow 缺行 /
// 描述为空 / 不以「回合开始时」声明 / 百分比前没有任何基量词。
func (m *ConfigManager) DOTProfileForState(stateID int32) (DOTProfile, bool) {
	if m == nil {
		return DOTProfile{}, false
	}
	def, ok := m.GetBuffState(stateID)
	if !ok || def == nil || def.ItemShow == 0 {
		return DOTProfile{}, false
	}
	switch def.Influence {
	case 10001, 10002, 10003: // 腐蚀 / 电击 / 烧伤（HOT 10004 无百分比，不在此列）
	default:
		return DOTProfile{}, false
	}
	desc := ""
	if i18nDesc, okI18n := itemShowDescFromI18n(def.ItemShow); okI18n && i18nDesc != "" {
		desc = i18nDesc
	} else if show, okShow := m.GetItemShow(def.ItemShow); okShow && show != nil {
		desc = show.Description
	}
	if desc == "" {
		return DOTProfile{}, false
	}
	prof, ok := ParseDOTProfileDescription(desc)
	if !ok {
		return DOTProfile{}, false
	}
	prof.StateID = stateID
	prof.ItemShow = def.ItemShow
	return prof, true
}

// ParseDOTProfileDescription 从 Itemshow 描述里抽逐跳口径（纯函数，便于表驱动测试）。
func ParseDOTProfileDescription(desc string) (DOTProfile, bool) {
	text := strings.TrimSpace(strings.ReplaceAll(desc, "\n", " "))
	if text == "" {
		return DOTProfile{}, false
	}
	prof := DOTProfile{SourceText: text}
	// 逐跳声明：只接受「回合开始时 …」这一种形态（施加时的一次性伤害不在此列）。
	if !strings.HasPrefix(text, "回合开始时") {
		return DOTProfile{}, false
	}
	prof.PerTurn = true

	loc := dotPctRe.FindStringSubmatchIndex(text)
	if loc == nil {
		return DOTProfile{}, false
	}
	prefix := text[:loc[0]]
	bestIdx := -1
	for _, c := range dotBasisCandidates {
		if i := strings.LastIndex(prefix, c.word); i > bestIdx {
			bestIdx = i
			prof.Basis = c.basis
		}
	}
	if bestIdx < 0 || prof.Basis == DOTBasisUnknown {
		return DOTProfile{}, false
	}
	pct, err := strconv.ParseFloat(text[loc[2]:loc[3]], 64)
	if err != nil || pct <= 0 {
		return DOTProfile{}, false
	}
	prof.Permille = int32(pct*10 + 0.5)

	if strings.Contains(text, "无视减伤") {
		prof.IgnoreCut = true
	}
	if md := dotIgnoreDef.FindStringSubmatch(text); md != nil {
		if v, err := strconv.ParseFloat(md[1], 64); err == nil && v > 0 && v <= 100 {
			prof.IgnoreDef = int32(v*10 + 0.5)
		}
	}
	return prof, true
}
