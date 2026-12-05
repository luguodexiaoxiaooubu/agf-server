// Code generated external loader for currency_catalog.
// Data is loaded at runtime from <configDir>/generated/currency_catalog.json(.gz).
package pb

import (
	"compress/gzip"
	"encoding/json"
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// CoinCommanderExp 是 1004 指挥官经验（服务端路由至 Player.CurExp/Level）。
const CoinCommanderExp int32 = 1004

// CoinSkipTicket is the 1603 Counterfeit Copies skip ticket.
const (
	CoinSkipTicket int32 = 1603
	// CoinWeeklyBossSample is the 1072 currency mirror for the existing item-ledger balance.
	CoinWeeklyBossSample int32 = 1072
)

type currencyCatalogPayload struct {
	AllCurrencyIDs   []int32 `json:"allCurrencyIDs"`
	ExtraCurrencyIDs []int32 `json:"extraCurrencyIDs"`
}

var (
	currencyCatalogMu          sync.RWMutex
	currencyCatalogMissingOnce sync.Once

	// AllCurrencyIDs 是 CurrencyData_Xls 货币主键（升序，由外部 generated/currency_catalog 加载）。
	AllCurrencyIDs = []int32{}
	// ExtraCurrencyIDs 是除具名字段与 1004 指挥官经验之外的扩展货币主键（升序）。
	ExtraCurrencyIDs = []int32{}
	currencyIDSet    = map[int32]struct{}{}
)

func init() {
	ReloadCurrencyCatalog()
}

func currencyConfigDirCandidates() []string {
	var out []string
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		for _, existing := range out {
			if existing == p {
				return
			}
		}
		out = append(out, p)
	}
	if envCfg := strings.TrimSpace(os.Getenv("AGF_CONFIG_DIR")); envCfg != "" {
		add(envCfg)
	}
	if envData := strings.TrimSpace(os.Getenv("AGF_DATA_DIR")); envData != "" {
		add(filepath.Join(envData, "config"))
	}
	if exe, err := os.Executable(); err == nil && exe != "" {
		exeDir := filepath.Dir(exe)
		add(filepath.Join(exeDir, "data", "config"))
		if filepath.Base(exeDir) == "build" {
			add(filepath.Join(filepath.Dir(exeDir), "data", "config"))
		}
	}
	add(filepath.Join("data", "config"))
	add(filepath.Join("server", "data", "config"))
	add(filepath.Join("..", "data", "config"))
	add(filepath.Join("..", "..", "data", "config"))
	add(filepath.Join("..", "server", "data", "config"))
	return out
}

func loadExternalCurrencyCatalog() (currencyCatalogPayload, bool) {
	var p currencyCatalogPayload
	for _, cfgDir := range currencyConfigDirCandidates() {
		genDir := filepath.Join(cfgDir, "generated")
		for _, spec := range []struct {
			ext  string
			gzip bool
		}{
			{ext: ".json.gz", gzip: true},
			{ext: ".json", gzip: false},
		} {
			path := filepath.Join(genDir, "currency_catalog"+spec.ext)
			f, err := os.Open(path)
			if err != nil {
				if errors.Is(err, os.ErrNotExist) {
					continue
				}
				log.Printf("[PB] failed to open external currency_catalog (%s): %v", path, err)
				return currencyCatalogPayload{}, false
			}
			var r io.Reader = f
			var gr *gzip.Reader
			if spec.gzip {
				gr, err = gzip.NewReader(f)
				if err != nil {
					_ = f.Close()
					log.Printf("[PB] failed to load external currency_catalog (%s): %v", path, err)
					return currencyCatalogPayload{}, false
				}
				r = gr
			}
			decErr := json.NewDecoder(r).Decode(&p)
			if gr != nil {
				_ = gr.Close()
			}
			_ = f.Close()
			if decErr != nil {
				log.Printf("[PB] failed to load external currency_catalog (%s): %v", path, decErr)
				return currencyCatalogPayload{}, false
			}
			return p, true
		}
	}
	currencyCatalogMissingOnce.Do(func() {
		log.Printf("[PB] external generated table currency_catalog not found under <configDir>/generated/; using empty currency catalog")
	})
	return currencyCatalogPayload{}, false
}

// ReloadCurrencyCatalog loads or reloads currency ID catalogs from <configDir>/generated/currency_catalog.json(.gz).
func ReloadCurrencyCatalog() {
	p, ok := loadExternalCurrencyCatalog()

	currencyCatalogMu.Lock()
	defer currencyCatalogMu.Unlock()

	if !ok {
		AllCurrencyIDs = []int32{}
		ExtraCurrencyIDs = []int32{}
		currencyIDSet = map[int32]struct{}{}
		return
	}
	allCopy := make([]int32, len(p.AllCurrencyIDs))
	copy(allCopy, p.AllCurrencyIDs)
	extraCopy := make([]int32, len(p.ExtraCurrencyIDs))
	copy(extraCopy, p.ExtraCurrencyIDs)

	idSet := make(map[int32]struct{}, len(allCopy))
	for _, id := range allCopy {
		idSet[id] = struct{}{}
	}
	AllCurrencyIDs = allCopy
	ExtraCurrencyIDs = extraCopy
	currencyIDSet = idSet
}

// IsCurrencyDataID 报告 id 是否存在于外部加载的 CurrencyData_Xls 货币主键集合中。
func IsCurrencyDataID(id int32) bool {
	currencyCatalogMu.RLock()
	_, ok := currencyIDSet[id]
	currencyCatalogMu.RUnlock()
	return ok
}
