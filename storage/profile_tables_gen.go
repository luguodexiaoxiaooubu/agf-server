// Code generated external loader for profile_tables.
// Data is loaded at runtime from <configDir>/generated/profile_tables.json(.gz).
package storage

import (
	"sync"

	"server/config"
)

type PhysicalconversionRow struct {
	ItemID        int32 `json:"itemID"`
	Cost          int32 `json:"cost"`
	Specifi       int32 `json:"specifi"`
	ExchangeLimit int32 `json:"exchangeLimit"`
}

type ItemexchangeRow struct {
	ItemID       int32 `json:"itemID"`
	TargetItemID int32 `json:"targetItemID"`
	CostNum      int32 `json:"costNum"`
	ExchangeNum  int32 `json:"exchangeNum"`
}

type ItemCostPair struct {
	ItemID  int32 `json:"itemID"`
	CostNum int32 `json:"costNum"`
}

type ItemcostRow struct {
	ItemCost  []ItemCostPair `json:"itemCost"`
	MoneyCost []ItemCostPair `json:"moneyCost"`
}

type ExperienceRow struct {
	Parameter []int32        `json:"parameter"`
	Rewards   []ItemCostPair `json:"rewards"`
}

type profileTablesPayload struct {
	PhysicalConversion    map[int32]PhysicalconversionRow `json:"physicalConversion"`
	ItemExchange          map[int32]ItemexchangeRow       `json:"itemExchange"`
	ItemComposite         map[int32]int32                 `json:"itemComposite"`
	ItemCost              map[int32]ItemcostRow           `json:"itemCost"`
	ExperienceTaskRewards map[int32][]ItemCostPair        `json:"experienceTaskRewards"`
	ExperienceTable       map[int32]ExperienceRow         `json:"experienceTable"`
}

var (
	profileTablesMu sync.Mutex

	PhysicalconversionTable = map[int32]PhysicalconversionRow{}
	ItemexchangeTable       = map[int32]ItemexchangeRow{}
	ItemcompositeTable      = map[int32]int32{}
	ItemcostTable           = map[int32]ItemcostRow{}
	ExperiencetaskRewards   = map[int32][]ItemCostPair{}
	ExperienceTable         = map[int32]ExperienceRow{}
)

func init() {
	ReloadProfileTables()
}

// ReloadProfileTables loads or reloads profile tables from <configDir>/generated/profile_tables.json(.gz).
func ReloadProfileTables() {
	profileTablesMu.Lock()
	defer profileTablesMu.Unlock()

	var p profileTablesPayload
	config.LoadGeneratedTable("profile_tables", &p)

	if p.PhysicalConversion != nil {
		PhysicalconversionTable = p.PhysicalConversion
	} else {
		PhysicalconversionTable = map[int32]PhysicalconversionRow{}
	}
	if p.ItemExchange != nil {
		ItemexchangeTable = p.ItemExchange
	} else {
		ItemexchangeTable = map[int32]ItemexchangeRow{}
	}
	if p.ItemComposite != nil {
		ItemcompositeTable = p.ItemComposite
	} else {
		ItemcompositeTable = map[int32]int32{}
	}
	if p.ItemCost != nil {
		ItemcostTable = p.ItemCost
	} else {
		ItemcostTable = map[int32]ItemcostRow{}
	}
	if p.ExperienceTaskRewards != nil {
		ExperiencetaskRewards = p.ExperienceTaskRewards
	} else {
		ExperiencetaskRewards = map[int32][]ItemCostPair{}
	}
	if p.ExperienceTable != nil {
		ExperienceTable = p.ExperienceTable
	} else {
		ExperienceTable = map[int32]ExperienceRow{}
	}
}
