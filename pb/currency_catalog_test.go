package pb

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestCurrencyCatalogEmptyAndSyntheticReload(t *testing.T) {
	emptyDir := t.TempDir()
	t.Setenv("AGF_CONFIG_DIR", emptyDir)
	t.Setenv("AGF_DATA_DIR", "")
	t.Cleanup(func() {
		ReloadCurrencyCatalog()
	})

	ReloadCurrencyCatalog()
	if len(AllCurrencyIDs) != 0 || len(ExtraCurrencyIDs) != 0 || IsCurrencyDataID(990001) {
		t.Fatalf("expected empty currency catalog on missing external file")
	}

	cfgDir := t.TempDir()
	genDir := filepath.Join(cfgDir, "generated")
	if err := os.MkdirAll(genDir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", genDir, err)
	}
	raw, err := json.Marshal(currencyCatalogPayload{
		AllCurrencyIDs:   []int32{1004, 990001, 990002},
		ExtraCurrencyIDs: []int32{990001, 990002},
	})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if err := os.WriteFile(filepath.Join(genDir, "currency_catalog.json"), raw, 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	t.Setenv("AGF_CONFIG_DIR", cfgDir)
	ReloadCurrencyCatalog()
	if !IsCurrencyDataID(990001) || !IsCurrencyDataID(990002) || IsCurrencyDataID(990999) {
		t.Fatalf("unexpected IsCurrencyDataID results after reload")
	}
	if len(AllCurrencyIDs) != 3 || len(ExtraCurrencyIDs) != 2 {
		t.Fatalf("unexpected catalog slices: all=%v extra=%v", AllCurrencyIDs, ExtraCurrencyIDs)
	}
}
