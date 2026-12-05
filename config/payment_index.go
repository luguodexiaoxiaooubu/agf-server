package config

import "strings"

const (
	// PaymentDiamondStoreID is StoreData_Xls ID for RMB diamond recharge (固定商城_RMB).
	PaymentDiamondStoreID int32 = 63002002
	// PaymentDiamondGoodsBase is GoodsData_Xls ID base for PaymentData_Xls goodsType=1 (id=1..6 -> 91300001..91300006).
	PaymentDiamondGoodsBase int32 = 91300000
	// PaymentMonthCardStoreID is StoreData_Xls ID for MonthCard store (月卡礼包商店).
	PaymentMonthCardStoreID int32 = 64003001
)

// PaymentProductBinding binds a PaymentData_Xls string product SKU (goodsId)
// to its PaymentDataEntry and corresponding GoodsData_Xls / StoreData_Xls IDs.
type PaymentProductBinding struct {
	Payment *PaymentDataEntry
	GoodsID int32
	StoreID int32
}

// GetPaymentByProductID returns the PaymentData_Xls entry matching PaymentData_Xls.goodsId
// (e.g. "com.bilibili.jubian.item0001").
func (m *ConfigManager) GetPaymentByProductID(productID string) (*PaymentDataEntry, bool) {
	productID = strings.TrimSpace(productID)
	if productID == "" {
		return nil, false
	}
	if m != nil {
		m.mu.RLock()
		for _, p := range m.payments {
			if p != nil && p.GoodsID == productID {
				m.mu.RUnlock()
				return p, true
			}
		}
		hasLoaded := len(m.payments) > 0
		m.mu.RUnlock()
		if hasLoaded {
			return nil, false
		}
	}
	for _, p := range PaymentDataTable {
		if p != nil && p.GoodsID == productID {
			return p, true
		}
	}
	return nil, false
}

// ResolvePaymentGoodsAndStore resolves (goodsID, storeID) for a PaymentDataEntry from MonthcardData_Xls or GoodsData_Xls.
func (m *ConfigManager) ResolvePaymentGoodsAndStore(p *PaymentDataEntry) (goodsID, storeID int32, ok bool) {
	if p == nil || p.ID <= 0 {
		return 0, 0, false
	}
	if m != nil {
		if mc, found := m.GetMonthCardByPaymentID(p.ID); found && mc != nil && mc.GoodsID > 0 {
			sid := mc.StoreID
			if sid <= 0 {
				sid = PaymentMonthCardStoreID
			}
			return mc.GoodsID, sid, true
		}
	} else if mc, found := GetMonthCardByPaymentID(p.ID); found && mc != nil && mc.GoodsID > 0 {
		sid := mc.StoreID
		if sid <= 0 {
			sid = PaymentMonthCardStoreID
		}
		return mc.GoodsID, sid, true
	}

	if p.GoodsType == 1 && p.ID >= 1 && p.ID <= 6 {
		gid := PaymentDiamondGoodsBase + p.ID
		if m != nil {
			if g, found := m.GetGoods(gid); found && g != nil {
				return gid, PaymentDiamondStoreID, true
			}
			m.mu.RLock()
			hasGoods := len(m.goods) > 0
			m.mu.RUnlock()
			if !hasGoods {
				return gid, PaymentDiamondStoreID, true
			}
			return 0, 0, false
		}
		return gid, PaymentDiamondStoreID, true
	}
	return 0, 0, false
}

// ResolvePaymentProduct looks up PaymentData_Xls.goodsId and resolves its PaymentDataEntry, GoodsID, and StoreID.
func (m *ConfigManager) ResolvePaymentProduct(productID string) (*PaymentProductBinding, bool) {
	p, ok := m.GetPaymentByProductID(productID)
	if !ok || p == nil {
		return nil, false
	}
	goodsID, storeID, ok := m.ResolvePaymentGoodsAndStore(p)
	if !ok || goodsID <= 0 || storeID <= 0 {
		return nil, false
	}
	return &PaymentProductBinding{
		Payment: p,
		GoodsID: goodsID,
		StoreID: storeID,
	}, true
}
