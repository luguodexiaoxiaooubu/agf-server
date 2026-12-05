package combat

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/json"
	"fmt"
	"sync"
)

//go:embed embedded_combat_rules.json.gz
var embeddedCombatRulesGzip []byte

type embeddedCombatRulesPayload struct {
	Part01Complex      []skillCompactRuleSpec       `json:"part01Complex"`
	Part01Verified     []skillCompactRuleSpec       `json:"part01Verified"`
	Part02Complex      []skillCompactRuleSpec       `json:"part02Complex"`
	Part02Verified     []skillCompactRuleSpec       `json:"part02Verified"`
	Part03Complex      []skillCompactRuleSpec       `json:"part03Complex"`
	Part03Wave2Complex []skillCompactRuleSpec       `json:"part03Wave2Complex"`
	Part03Verified     []skillCompactRuleSpec       `json:"part03Verified"`
	Part04Complex      []skillCompactRuleSpec       `json:"part04Complex"`
	Part04Verified     []skillCompactRuleSpec       `json:"part04Verified"`
	Part01Rows         []skillAllPart01Row          `json:"part01Rows"`
	Part02Authored     []skillAllPart02AuthoredRule `json:"part02Authored"`
	Part02LevelGrid    string                       `json:"part02LevelGrid"`
	Part03Rows         []skillAllPart03Row          `json:"part03Rows"`
}

var (
	embeddedCombatRulesOnce  sync.Once
	embeddedCombatRulesCache embeddedCombatRulesPayload
)

// embeddedCombatRules 解压内嵌战斗纯数据规则表（仅用于包级 var 初始化阶段）。
func embeddedCombatRules() *embeddedCombatRulesPayload {
	embeddedCombatRulesOnce.Do(func() {
		gr, err := gzip.NewReader(bytes.NewReader(embeddedCombatRulesGzip))
		if err != nil {
			panic(fmt.Sprintf("combat: open embedded rules gzip: %v", err))
		}
		defer gr.Close()
		if err := json.NewDecoder(gr).Decode(&embeddedCombatRulesCache); err != nil {
			panic(fmt.Sprintf("combat: decode embedded rules gzip: %v", err))
		}
		if combatSlimMeta {
			stripSlimMetaFromEmbeddedPayload(&embeddedCombatRulesCache)
		}
	})
	return &embeddedCombatRulesCache
}

func init() {
	// 所有包级 var 已消费完毕，释放外层容器切片头以利 GC 回收临时规则spec。
	embeddedCombatRulesCache = embeddedCombatRulesPayload{}
}

func stripSlimMetaFromEmbeddedPayload(p *embeddedCombatRulesPayload) {
	stripSpecs := func(specs []skillCompactRuleSpec) {
		for i := range specs {
			stripSlimMetaFromEffects(specs[i].Effects)
		}
	}
	stripSpecs(p.Part01Complex)
	stripSpecs(p.Part01Verified)
	stripSpecs(p.Part02Complex)
	stripSpecs(p.Part02Verified)
	stripSpecs(p.Part03Complex)
	stripSpecs(p.Part03Wave2Complex)
	stripSpecs(p.Part03Verified)
	stripSpecs(p.Part04Complex)
	stripSpecs(p.Part04Verified)
	for i := range p.Part02Authored {
		stripSlimMetaFromEffects(p.Part02Authored[i].Effects)
	}
}

func stripSlimMetaFromEffects(effects []SkillAllEffect) {
	stripRef := func(s *SkillFWSourceRef) {
		if (s.Kind == SkillFWSrcI18nExact || s.Kind == SkillFWSrcOriginalConfig) && s.State == SkillFWEvVerified {
			s.Path = ""
			s.Version = ""
			s.AdoptedInterpretation = ""
		}
	}
	for i := range effects {
		stripRef(&effects[i].Source)
		stripRef(&effects[i].SummonSource)
	}
}
