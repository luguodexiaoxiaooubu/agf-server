package skilltext

import (
	"regexp"
	"strconv"
	"strings"
	"sync"
)

var (
	reVerifiedActiveDamage = regexp.MustCompile(`(?:对?(?:敌方?(?:单体|全体|随机)?|单体敌方|全体敌方|随机)?敌方?目标)?造成\s*(?:(?:多段总计|多段|共计|总计)\s*)?([0-9]+(?:\.[0-9]+)?)\s*%\s*(?:(?:自身)?攻击力)?(?:的)?伤害`)
	reVerifiedHybridPlus   = regexp.MustCompile(`([0-9]+(?:\.[0-9]+)?)\s*%\s*(?:自身)?攻击力\s*\+`)
	reVerifiedTrailerSplit = regexp.MustCompile(`(?:被动能力[:：]|获得被动(?:能力)?[:：，,]|「[^」]+」[:：]|(?:反击|追加攻击|追击)时使?用|RANK[0-9]+\s*后)`)
	verifiedPrimaryCache   sync.Map // int64(id)*1000 + int64(level) -> float64 (0 if rejected)
)

type verifiedPrimaryKey struct {
	tbl   *DescTable
	id    int32
	level int32
}

// VerifiedPrimaryDamagePctFor returns the exact-level unambiguous active primary
// "% ATK damage" rate for skills missed by DefaultTable().Lookup (for example, when
// a pre-attack cleanse/dispel clause precedes the damage clause, or when a heal/shield/
// pierce clause sits in the same sentence). It never reads near-levels, never handles
// hybrid "+ maxHP/def/targetHP" formulas, and leaves DefaultTable()/t188/t261 intact.
func VerifiedPrimaryDamagePctFor(id, level int32) (float64, bool) {
	if id <= 0 || level <= 0 {
		return 0, false
	}
	if _, ok := rateOverrideT261(id, level); ok {
		return 0, false
	}
	key := verifiedPrimaryKey{tbl: DefaultDescTable(), id: id, level: level}
	if v, hit := verifiedPrimaryCache.Load(key); hit {
		pct := v.(float64)
		return pct, pct > 0
	}

	pct := parseVerifiedPrimaryDamagePct(id, level)
	verifiedPrimaryCache.Store(key, pct)
	return pct, pct > 0
}

func parseVerifiedPrimaryDamagePct(id, level int32) float64 {
	raw, ok := DescFor(id, level)
	if !ok || raw == "" {
		return 0
	}
	plain := StripMarkup(raw)
	if plain == "" {
		return 0
	}
	if st := StatScaleFor(id, level); st.Applied || st.SelfHPMixedText {
		return 0
	}
	if th := TargetHPMixedFor(id, level); th.Applied {
		return 0
	}
	if sp := SplitDamagePercents(id, level); sp.Reason == "" {
		return 0
	}

	// Cut off passive appendices and quoted sub-skill definitions before matching.
	activeHead := plain
	if loc := reVerifiedTrailerSplit.FindStringIndex(activeHead); loc != nil {
		activeHead = activeHead[:loc[0]]
	}
	if reVerifiedHybridPlus.MatchString(activeHead) {
		return 0
	}

	var matched []float64
	for _, sent := range splitSentences(activeHead) {
		for _, sub := range strings.FieldsFunc(sent, func(r rune) bool { return r == '；' || r == ';' }) {
			sub = strings.TrimSpace(sub)
			if sub == "" {
				continue
			}
			// Reject conditional / triggered / split-target damage clauses (must belong to main cast).
			if strings.Contains(sub, "追加攻击") || strings.Contains(sub, "追击") ||
				strings.Contains(sub, "反击") || strings.Contains(sub, "引爆") ||
				strings.Contains(sub, "主目标外") {
				continue
			}
			idxs := reVerifiedActiveDamage.FindAllStringSubmatchIndex(sub, -1)
			for _, idx := range idxs {
				if idx[0] >= 0 {
					prefix := sub[:idx[0]]
					if strings.Contains(prefix, "若") || strings.Contains(prefix, "如果") {
						continue
					}
				}
				val, err := strconv.ParseFloat(sub[idx[2]:idx[3]], 64)
				if err != nil || val <= 0 || val > 1000 {
					continue
				}
				matched = append(matched, val)
			}
		}
	}
	if len(matched) != 1 {
		return 0
	}
	return matched[0]
}
