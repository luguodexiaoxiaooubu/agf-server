package combat

// t16(H8)：融合族状态的暴击伤害增量（千分比），来源是该状态自身 Itemshow 行的 I18n 原文
// 「北斗的暴击伤害上升50%，该状态不会被视为增益状态」(Itemshow_description_50191310)。
//
// 唯一性：只对 t299FusionStateIDs 里的融合态生效；该状态在 config.BuffModifiersForState 里
// 解析为空（其 Itemshow 自带 description 是「持续被斯默可锁定」，无属性文本，已由
// TestT16H8CritDamageProbe 实测留证）⇒ 不会与配置/被动的 BuffAttrCritMul 重复计一次。
// 恢复：每次按当前 Buffs 现算，状态过期或被显式移除后自然回落到基值，无需记账。

import (
	"server/config"
	"server/skilltext"
)

func t16FusionCritMulDelta(f *CombatFighter) int32 {
	if f == nil || len(f.Buffs) == 0 {
		return 0
	}
	mgr := config.GetConfigManager()
	if mgr == nil {
		return 0
	}
	var delta int32
	var seenBuf [8]int32
	seen := seenBuf[:0]
	for _, b := range f.Buffs {
		if b == nil || !t299FusionStateIDs[b.StateID] {
			continue
		}
		already := false
		for _, sid := range seen {
			if sid == b.StateID {
				already = true
				break
			}
		}
		if already {
			continue
		}
		// 若该 buff 实例的 Mods 已包含 BuffAttrCritMul（例如 BuffSpecFromConfig 从 I18n
		// 解析出 50191310 → +500），effectiveFlatAttrFighter 会直接计入；此处跳过以避免双算为 +1000。
		// 对未填充 Mods 的手工测试夹具仍保留 I18n 回退。
		hasCritMulMod := false
		for _, mod := range b.Mods {
			if mod.Enum == config.BuffAttrCritMul {
				hasCritMulMod = true
				break
			}
		}
		if hasCritMulMod {
			continue
		}
		st, ok := cachedBuffStateConfig(mgr, b.StateID)
		if !ok || st == nil || st.ItemShow == 0 {
			continue
		}
		pct, ok2 := skilltext.CritDamageUpPctByItemShow(st.ItemShow)
		if !ok2 {
			continue
		}
		seen = append(seen, b.StateID)
		delta += int32(pct*10 + 0.5)
	}
	return delta
}
