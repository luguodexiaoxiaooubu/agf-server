// Code generated external loader for shop_fashion_tables.
// Data is loaded at runtime from <configDir>/generated/shop_fashion_tables.json(.gz).
package config

import "sync"

// FashionDataEntry corresponds to client_dump/configs_lua/FashionData_Xls.lua.
type FashionDataEntry struct {
	ID            int32
	Name          string
	AgBelonging   int32
	ShowAgID      int32
	ShowAgConnect []int32
	DefaultMark   int32
	FashionType   []int32
	FashionUnlock int32
	UnlockParam   int32
	ShowAvatar    int32
	FashionLive2D int32
	HomePageType  int32
	BGTypeIndex   int32
}

// ShowAgMaxEntry corresponds to client_dump/configs_lua/ShowagmaxData_Xls.lua.
type ShowAgMaxEntry struct {
	ID           int32
	ResUIMaxName string
	PositionX    float64
	PositionY    float64
	Zoom         float64
}

// PaymentDataEntry corresponds to client_dump/configs_lua/PaymentData_Xls.lua.
type PaymentDataEntry struct {
	ID        int32
	GoodsID   string
	GoodsType int32
	FalseCost int32
}

// PaymentWebEntry corresponds to client_dump/configs_lua/PaymentwebData_Xls.lua (0 rows in source).
type PaymentWebEntry struct{ ID int32 }

// PushPackEntry corresponds to client_dump/configs_lua/PushpackData_Xls.lua (0 rows in source).
type PushPackEntry struct{ ID int32 }

// MonthCardTableReward is one reward item inside MonthcardData_Xls.
type MonthCardTableReward struct {
	ItemID    int32
	RewardNum int32
}

// MonthCardDataEntry corresponds to client_dump/configs_lua/MonthcardData_Xls.lua.
type MonthCardDataEntry struct {
	ID          int32
	Type        int32
	Same        []int32
	MaxNum      int32
	BuyReward   []MonthCardTableReward
	DailyType   int32
	DailyReward []MonthCardTableReward
	ExtraNum    []int32
	Time        int32
	PaymentID   int32
	StoreID     int32
	GoodsID     int32
}

// CurrencyExchangeEntry corresponds to client_dump/configs_lua/CurrencyexchangeData_Xls.lua.
type CurrencyExchangeEntry struct {
	ID             int32
	ExchangeType   int32
	CurrencyType   int32
	ExchangeTime   int32
	TargetCurrency int32
	ExchangeRate   int32
	MailType       int32
}

// ItemExchangeDataEntry corresponds to client_dump/configs_lua/ItemexchangeData_Xls.lua.
type ItemExchangeDataEntry struct {
	ID                int32
	ItemID            int32
	TargetItemID      int32
	CostNum           int32
	ExchangeNum       int32
	ExchangeStartTime int32
	MailType          int32
}

// RandomStoreTipEntry corresponds to client_dump/configs_lua/RandomstoretipData_Xls.lua.
type RandomStoreTipEntry struct {
	ID        int32
	GroupID   int32
	Star      int32
	Type      []int32
	SectionID int32
}

var (
	shopFashionMu sync.Mutex

	FashionDataTable             map[int32]*FashionDataEntry
	FashionConnectOwnerTable     map[int32]int32
	FashionConnectCanonicalTable map[int32]int32
	DefaultFashionByBelonging    map[int32]int32
	ShowAgMaxTable               map[int32]*ShowAgMaxEntry
	PaymentDataTable             map[int32]*PaymentDataEntry
	PaymentWebTable              = map[int32]*PaymentWebEntry{} // 0 rows
	PushPackTable                = map[int32]*PushPackEntry{}   // 0 rows
	MonthCardDataTable           map[int32]*MonthCardDataEntry
	CurrencyExchangeTable        map[int32]*CurrencyExchangeEntry
	ItemExchangeDataTable        map[int32]*ItemExchangeDataEntry
	RandomStoreTipTable          map[int32]*RandomStoreTipEntry

	paymentDataSorted       []*PaymentDataEntry
	monthCardDataSorted     []*MonthCardDataEntry
	currencyExchangesSorted []*CurrencyExchangeEntry
)

func init() {
	ReloadShopFashionTables()
}

// ReloadShopFashionTables loads or reloads shop & fashion tables from <configDir>/generated/shop_fashion_tables.json(.gz).
func ReloadShopFashionTables() {
	shopFashionMu.Lock()
	defer shopFashionMu.Unlock()

	var p shopFashionPayload
	LoadGeneratedTable("shop_fashion_tables", &p)

	FashionDataTable = make(map[int32]*FashionDataEntry, len(p.FashionData))
	for i := range p.FashionData {
		e := &p.FashionData[i]
		FashionDataTable[e.ID] = e
	}
	FashionConnectOwnerTable = p.FashionConnectOwner
	if FashionConnectOwnerTable == nil {
		FashionConnectOwnerTable = map[int32]int32{}
	}
	FashionConnectCanonicalTable = p.FashionConnectCanonical
	if FashionConnectCanonicalTable == nil {
		FashionConnectCanonicalTable = map[int32]int32{}
	}
	DefaultFashionByBelonging = p.DefaultFashionByBelong
	if DefaultFashionByBelonging == nil {
		DefaultFashionByBelonging = map[int32]int32{}
	}
	ShowAgMaxTable = make(map[int32]*ShowAgMaxEntry, len(p.ShowAgMax))
	for i := range p.ShowAgMax {
		e := &p.ShowAgMax[i]
		ShowAgMaxTable[e.ID] = e
	}
	PaymentDataTable = make(map[int32]*PaymentDataEntry, len(p.PaymentData))
	for i := range p.PaymentData {
		e := &p.PaymentData[i]
		PaymentDataTable[e.ID] = e
	}
	MonthCardDataTable = make(map[int32]*MonthCardDataEntry, len(p.MonthCardData))
	for i := range p.MonthCardData {
		e := &p.MonthCardData[i]
		MonthCardDataTable[e.ID] = e
	}
	CurrencyExchangeTable = make(map[int32]*CurrencyExchangeEntry, len(p.CurrencyExchange))
	for i := range p.CurrencyExchange {
		e := &p.CurrencyExchange[i]
		CurrencyExchangeTable[e.ID] = e
	}
	ItemExchangeDataTable = make(map[int32]*ItemExchangeDataEntry, len(p.ItemExchangeData))
	for i := range p.ItemExchangeData {
		e := &p.ItemExchangeData[i]
		ItemExchangeDataTable[e.ID] = e
	}
	RandomStoreTipTable = make(map[int32]*RandomStoreTipEntry, len(p.RandomStoreTip))
	for i := range p.RandomStoreTip {
		e := &p.RandomStoreTip[i]
		RandomStoreTipTable[e.ID] = e
	}

	paymentDataSorted = buildSortedNonNilValues(PaymentDataTable, func(v *PaymentDataEntry) int32 { return v.ID })
	monthCardDataSorted = buildSortedNonNilValues(MonthCardDataTable, func(v *MonthCardDataEntry) int32 { return v.ID })
	currencyExchangesSorted = buildSortedNonNilValues(CurrencyExchangeTable, func(v *CurrencyExchangeEntry) int32 { return v.ID })
}

// GetFashionData returns the FashionData_Xls row for id.
func GetFashionData(id int32) (*FashionDataEntry, bool) {
	v, ok := FashionDataTable[id]
	return v, ok && v != nil
}

// FashionBelongingOrConnect resolves agBelonging for a fashion ID or connected showAg ID.
func FashionBelongingOrConnect(id int32) (int32, bool) {
	if v, ok := FashionConnectOwnerTable[id]; ok && v > 0 {
		return v, true
	}
	return 0, false
}

// ResolveFashionOwner resolves the canonical agBelonging tableID for a fashion or connected showAg ID.
func ResolveFashionOwner(id int32) (int32, bool) {
	if owner, ok := FashionBelongingOrConnect(id); ok && owner > 0 {
		return owner, true
	}
	if owner, ok := FashionOwnerOf(id); ok && owner > 0 {
		return owner, true
	}
	if id >= 100000000 {
		return id / 10, true
	}
	return 0, false
}

// CanonicalFashionID maps a connected showAg ID (e.g. 101000161) back to its FashionData ID (100000161).
func CanonicalFashionID(id int32) int32 {
	if _, ok := FashionDataTable[id]; ok {
		return id
	}
	if c, ok := FashionConnectCanonicalTable[id]; ok && c > 0 {
		return c
	}
	return id
}

// DefaultFashionID returns the defaultMark==1 fashion ID for agBelonging.
func DefaultFashionID(agBelonging int32) (int32, bool) {
	v, ok := DefaultFashionByBelonging[agBelonging]
	return v, ok && v > 0
}

// GetShowAgMax returns the ShowagmaxData_Xls row for id.
func GetShowAgMax(id int32) (*ShowAgMaxEntry, bool) {
	v, ok := ShowAgMaxTable[id]
	return v, ok && v != nil
}

// GetPaymentData returns the PaymentData_Xls row for id.
func GetPaymentData(id int32) (*PaymentDataEntry, bool) {
	v, ok := PaymentDataTable[id]
	return v, ok && v != nil
}

// AllPaymentData returns all PaymentData_Xls entries sorted by ID.
func AllPaymentData() []*PaymentDataEntry {
	if len(paymentDataSorted) == len(PaymentDataTable) {
		return cloneSlice(paymentDataSorted)
	}
	return buildSortedNonNilValues(PaymentDataTable, func(v *PaymentDataEntry) int32 { return v.ID })
}

// GetMonthCardData returns the MonthcardData_Xls row by card ID.
func GetMonthCardData(id int32) (*MonthCardDataEntry, bool) {
	v, ok := MonthCardDataTable[id]
	return v, ok && v != nil
}

// GetMonthCardByGoodsID finds a MonthcardData_Xls row by GoodsData ID.
func GetMonthCardByGoodsID(goodsID int32) (*MonthCardDataEntry, bool) {
	if goodsID <= 0 {
		return nil, false
	}
	for _, v := range MonthCardDataTable {
		if v != nil && v.GoodsID == goodsID {
			return v, true
		}
	}
	return nil, false
}

// GetMonthCardByPaymentID finds a MonthcardData_Xls row by PaymentData ID.
func GetMonthCardByPaymentID(paymentID int32) (*MonthCardDataEntry, bool) {
	if paymentID <= 0 {
		return nil, false
	}
	for _, v := range MonthCardDataTable {
		if v != nil && v.PaymentID == paymentID {
			return v, true
		}
	}
	return nil, false
}

// AllMonthCardData returns all MonthcardData_Xls entries sorted by ID.
func AllMonthCardData() []*MonthCardDataEntry {
	if len(monthCardDataSorted) == len(MonthCardDataTable) {
		return cloneSlice(monthCardDataSorted)
	}
	return buildSortedNonNilValues(MonthCardDataTable, func(v *MonthCardDataEntry) int32 { return v.ID })
}

// GetCurrencyExchange returns the CurrencyexchangeData_Xls row by ID.
func GetCurrencyExchange(id int32) (*CurrencyExchangeEntry, bool) {
	v, ok := CurrencyExchangeTable[id]
	return v, ok && v != nil
}

// AllCurrencyExchanges returns all CurrencyexchangeData_Xls rows sorted by ID.
func AllCurrencyExchanges() []*CurrencyExchangeEntry {
	if len(currencyExchangesSorted) == len(CurrencyExchangeTable) {
		return cloneSlice(currencyExchangesSorted)
	}
	return buildSortedNonNilValues(CurrencyExchangeTable, func(v *CurrencyExchangeEntry) int32 { return v.ID })
}

// GetItemExchangeData returns the ItemexchangeData_Xls row by ID.
func GetItemExchangeData(id int32) (*ItemExchangeDataEntry, bool) {
	v, ok := ItemExchangeDataTable[id]
	return v, ok && v != nil
}

// GetRandomStoreTip returns the RandomstoretipData_Xls row by ID.
func GetRandomStoreTip(id int32) (*RandomStoreTipEntry, bool) {
	v, ok := RandomStoreTipTable[id]
	return v, ok && v != nil
}
