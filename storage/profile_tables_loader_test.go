package storage

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestProfileTablesEmptyFallbackAndSyntheticReload(t *testing.T) {
	emptyDir := t.TempDir()
	t.Setenv("AGF_CONFIG_DIR", emptyDir)
	t.Setenv("AGF_DATA_DIR", "")
	t.Cleanup(func() {
		ReloadProfileTables()
	})

	ReloadProfileTables()
	if PhysicalconversionTable == nil || ItemexchangeTable == nil || ItemcompositeTable == nil ||
		ItemcostTable == nil || ExperiencetaskRewards == nil || ExperienceTable == nil {
		t.Fatalf("expected all profile tables to be non-nil empty maps on fallback")
	}
	if len(PhysicalconversionTable) != 0 || len(ExperienceTable) != 0 {
		t.Fatalf("expected empty profile tables when generated file is absent")
	}

	cfgDir := t.TempDir()
	genDir := filepath.Join(cfgDir, "generated")
	if err := os.MkdirAll(genDir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", genDir, err)
	}
	payload := profileTablesPayload{
		PhysicalConversion: map[int32]PhysicalconversionRow{
			1: {ItemID: 990010, Cost: 1, Specifi: 60, ExchangeLimit: -1},
		},
		ItemExchange: map[int32]ItemexchangeRow{
			99: {ItemID: 990011, TargetItemID: 990012, CostNum: 2, ExchangeNum: 5},
		},
		ItemComposite: map[int32]int32{990013: 990014},
		ItemCost: map[int32]ItemcostRow{
			990014: {ItemCost: []ItemCostPair{{ItemID: 990015, CostNum: 3}}},
		},
		ExperienceTaskRewards: map[int32][]ItemCostPair{
			9901: {{ItemID: 990016, CostNum: 4}},
		},
		ExperienceTable: map[int32]ExperienceRow{
			1: {Parameter: []int32{10, 20}, Rewards: []ItemCostPair{{ItemID: 990017, CostNum: 1}}},
		},
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}
	if err := os.WriteFile(filepath.Join(genDir, "profile_tables.json"), raw, 0o644); err != nil {
		t.Fatalf("write payload: %v", err)
	}

	t.Setenv("AGF_CONFIG_DIR", cfgDir)
	ReloadProfileTables()

	if row, ok := PhysicalconversionTable[1]; !ok || row.ItemID != 990010 {
		t.Fatalf("unexpected PhysicalconversionTable[1]: %+v ok=%v", row, ok)
	}
	if row, ok := ItemexchangeTable[99]; !ok || row.TargetItemID != 990012 {
		t.Fatalf("unexpected ItemexchangeTable[99]: %+v ok=%v", row, ok)
	}
	if ItemcompositeTable[990013] != 990014 {
		t.Fatalf("unexpected ItemcompositeTable[990013]: %d", ItemcompositeTable[990013])
	}
	if cost := ItemcostTable[990014]; len(cost.ItemCost) != 1 || cost.ItemCost[0].CostNum != 3 {
		t.Fatalf("unexpected ItemcostTable[990014]: %+v", cost)
	}
	if rewards := ExperiencetaskRewards[9901]; len(rewards) != 1 || rewards[0].ItemID != 990016 {
		t.Fatalf("unexpected ExperiencetaskRewards[9901]: %+v", rewards)
	}
	if exp := ExperienceTable[1]; len(exp.Parameter) != 2 || exp.Parameter[1] != 20 {
		t.Fatalf("unexpected ExperienceTable[1]: %+v", exp)
	}
}
