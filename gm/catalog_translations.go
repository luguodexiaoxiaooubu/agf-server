// Code generated external loader for gm_catalog_translations.
// Data is loaded at runtime from <configDir>/generated/gm_catalog_translations.json(.gz).
package gm

import (
	"sync"

	"server/config"
)

var (
	gmCatalogTranslationsMu sync.RWMutex
	gmCatalogTranslations   = map[string]string{}
)

func init() {
	ReloadGMCatalogTranslations()
}

// ReloadGMCatalogTranslations loads or reloads GM catalog translation overrides
// from <configDir>/generated/gm_catalog_translations.json(.gz).
func ReloadGMCatalogTranslations() {
	var loaded map[string]string
	ok := config.LoadGeneratedTable("gm_catalog_translations", &loaded)

	gmCatalogTranslationsMu.Lock()
	defer gmCatalogTranslationsMu.Unlock()
	if ok && loaded != nil {
		gmCatalogTranslations = loaded
	} else {
		gmCatalogTranslations = map[string]string{}
	}
}

func lookupGMCatalogTranslation(key string) string {
	gmCatalogTranslationsMu.RLock()
	val := gmCatalogTranslations[key]
	gmCatalogTranslationsMu.RUnlock()
	return val
}
