package config

import (
	"fmt"
	"log"
	"strings"
)

// parseLuaMonthCardRewards parses Lua reward tables like
// `{{itemid=1002,rewardnum=100},{itemid=1009,rewardnum=60}}`.
func parseLuaMonthCardRewards(s string) []MonthCardTableReward {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "{") || !strings.HasSuffix(s, "}") {
		return nil
	}
	inner := strings.TrimSpace(s[1 : len(s)-1])
	if inner == "" {
		return nil
	}
	var out []MonthCardTableReward
	depth := 0
	start := -1
	for i := 0; i < len(inner); i++ {
		switch inner[i] {
		case '{':
			if depth == 0 {
				start = i + 1
			}
			depth++
		case '}':
			if depth > 0 {
				depth--
				if depth == 0 && start >= 0 {
					kv := parseLuaTableKV(inner[start:i])
					itemID := parseLuaInt32(kv["itemid"])
					num := parseLuaInt32(kv["rewardnum"])
					if itemID > 0 && num > 0 {
						out = append(out, MonthCardTableReward{
							ItemID:    itemID,
							RewardNum: num,
						})
					}
					start = -1
				}
			}
		}
	}
	return out
}

// LoadPaymentAndMonthCardTables loads MonthcardData_Xls.lua and PaymentData_Xls.lua under write lock.
func (m *ConfigManager) LoadPaymentAndMonthCardTables(dir string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.loadPaymentAndMonthCardTablesLocked(dir)
}

func (m *ConfigManager) loadPaymentAndMonthCardTablesLocked(dir string) error {
	monthCards := make(map[int32]*MonthCardDataEntry)
	if path := resolveLuaXlsPath(dir, "AGF_MONTHCARD_LUA", "MonthcardData_Xls.lua"); path == "" {
		log.Printf("[CONFIG] MonthcardData_Xls.lua not found in candidates, month cards disabled")
	} else {
		err := scanLuaXlsRows(path, func(keyID int32, kv map[string]string) {
			id := parseLuaInt32(kv["id"])
			if id == 0 {
				id = keyID
			}
			if id <= 0 {
				return
			}
			monthCards[id] = &MonthCardDataEntry{
				ID:          id,
				Type:        parseLuaInt32(kv["type"]),
				Same:        parseLuaIntSlice(kv["same"]),
				MaxNum:      parseLuaInt32(kv["maxNum"]),
				BuyReward:   parseLuaMonthCardRewards(kv["buyReward"]),
				DailyType:   parseLuaInt32(kv["dailyType"]),
				DailyReward: parseLuaMonthCardRewards(kv["dailyReward"]),
				ExtraNum:    parseLuaIntSlice(kv["extraNum"]),
				Time:        parseLuaInt32(kv["time"]),
				PaymentID:   parseLuaInt32(kv["paymentId"]),
				StoreID:     parseLuaInt32(kv["storeId"]),
				GoodsID:     parseLuaInt32(kv["goodsId"]),
			}
		})
		if err != nil {
			return fmt.Errorf("failed to load MonthcardData_Xls.lua (%s): %w", path, err)
		}
		log.Printf("[CONFIG] MonthcardData_Xls loaded: %d rows from %s", len(monthCards), path)
	}

	payments := make(map[int32]*PaymentDataEntry)
	if path := resolveLuaXlsPath(dir, "AGF_PAYMENT_LUA", "PaymentData_Xls.lua"); path == "" {
		log.Printf("[CONFIG] PaymentData_Xls.lua not found in candidates, payments disabled")
	} else {
		err := scanLuaXlsRows(path, func(keyID int32, kv map[string]string) {
			id := parseLuaInt32(kv["id"])
			if id == 0 {
				id = keyID
			}
			if id <= 0 {
				return
			}
			payments[id] = &PaymentDataEntry{
				ID:        id,
				GoodsID:   parseLuaString(kv["goodsId"]),
				GoodsType: parseLuaInt32(kv["goodsType"]),
				FalseCost: parseLuaInt32(kv["falseCost"]),
			}
		})
		if err != nil {
			return fmt.Errorf("failed to load PaymentData_Xls.lua (%s): %w", path, err)
		}
		log.Printf("[CONFIG] PaymentData_Xls loaded: %d rows from %s", len(payments), path)
	}

	m.monthCards = monthCards
	m.payments = payments
	return nil
}

// AllMonthCards returns all MonthcardData_Xls entries sorted by ID ascending.
func (m *ConfigManager) AllMonthCards() []*MonthCardDataEntry {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.sortedStaticCachesReady {
		return cloneSlice(m.monthCardsSorted)
	}
	return buildSortedNonNilValues(m.monthCards, func(v *MonthCardDataEntry) int32 { return v.ID })
}

// GetMonthCard returns the MonthcardData_Xls entry by card ID.
func (m *ConfigManager) GetMonthCard(id int32) (*MonthCardDataEntry, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	cfg, ok := m.monthCards[id]
	return cfg, ok && cfg != nil
}

// GetMonthCardByGoodsID finds a MonthcardData_Xls entry by GoodsData ID.
func (m *ConfigManager) GetMonthCardByGoodsID(goodsID int32) (*MonthCardDataEntry, bool) {
	if goodsID <= 0 {
		return nil, false
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, mc := range m.monthCards {
		if mc != nil && mc.GoodsID == goodsID {
			return mc, true
		}
	}
	return nil, false
}

// GetMonthCardByPaymentID finds a MonthcardData_Xls entry by PaymentData ID.
func (m *ConfigManager) GetMonthCardByPaymentID(paymentID int32) (*MonthCardDataEntry, bool) {
	if paymentID <= 0 {
		return nil, false
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, mc := range m.monthCards {
		if mc != nil && mc.PaymentID == paymentID {
			return mc, true
		}
	}
	return nil, false
}

// AllPayments returns all PaymentData_Xls entries sorted by ID ascending.
func (m *ConfigManager) AllPayments() []*PaymentDataEntry {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.sortedStaticCachesReady {
		return cloneSlice(m.paymentsSorted)
	}
	return buildSortedNonNilValues(m.payments, func(v *PaymentDataEntry) int32 { return v.ID })
}

// GetPayment returns the PaymentData_Xls entry by ID.
func (m *ConfigManager) GetPayment(id int32) (*PaymentDataEntry, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	cfg, ok := m.payments[id]
	return cfg, ok && cfg != nil
}
