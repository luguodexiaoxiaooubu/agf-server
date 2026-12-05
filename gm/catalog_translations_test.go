package gm

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestGMCatalogTranslationsEmptyAndSyntheticReload(t *testing.T) {
	emptyDir := t.TempDir()
	t.Setenv("AGF_CONFIG_DIR", emptyDir)
	t.Setenv("AGF_DATA_DIR", "")
	t.Cleanup(func() {
		ReloadGMCatalogTranslations()
	})

	ReloadGMCatalogTranslations()
	if got := lookupGMCatalogTranslation("synthetic_missing_key"); got != "" {
		t.Fatalf("expected empty translation when missing, got %q", got)
	}

	cfgDir := t.TempDir()
	genDir := filepath.Join(cfgDir, "generated")
	if err := os.MkdirAll(genDir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", genDir, err)
	}
	raw, err := json.Marshal(map[string]string{
		"Synthetic_Item_1": "Synthetic Label",
	})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if err := os.WriteFile(filepath.Join(genDir, "gm_catalog_translations.json"), raw, 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	t.Setenv("AGF_CONFIG_DIR", cfgDir)
	ReloadGMCatalogTranslations()
	if got := lookupGMCatalogTranslation("Synthetic_Item_1"); got != "Synthetic Label" {
		t.Fatalf("expected synthetic label, got %q", got)
	}
}
