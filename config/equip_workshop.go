package config

type EquipRemouldCostConfig struct {
	ID      int32
	Star    int32
	Quality int32
	CostID  int32
}

type EquipRemouldLockCostConfig struct {
	ID      int32
	Star    int32
	LockNum int32
	CostID  int32
}

type EquipRemouldMinValueConfig struct {
	ID       int32
	Prop     string
	MinValue int32
}

type EquipRemouldEnergyConfig struct {
	ID     int32
	ItemID int32
	Energy int32
}

func (m *ConfigManager) EquipRemouldCost(star, quality int32) (*EquipRemouldCostConfig, bool) {
	if m == nil {
		return nil, false
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, row := range m.equipRemouldCosts {
		if row != nil && row.Star == star && row.Quality == quality {
			copy := *row
			return &copy, true
		}
	}
	return nil, false
}

func (m *ConfigManager) EquipRemouldLockCost(star, lockNum int32) (*EquipRemouldLockCostConfig, bool) {
	if m == nil {
		return nil, false
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, row := range m.equipRemouldLockCosts {
		if row != nil && row.Star == star && row.LockNum == lockNum {
			copy := *row
			return &copy, true
		}
	}
	return nil, false
}

func (m *ConfigManager) EquipRemouldMinValue(propEnum int32) (int32, bool) {
	if m == nil {
		return 0, false
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	for prop, enum := range PropStringEnum {
		if enum != propEnum {
			continue
		}
		for _, row := range m.equipRemouldMinValues {
			if row != nil && row.Prop == prop {
				return row.MinValue, true
			}
		}
	}
	return 0, false
}

func (m *ConfigManager) EquipRemouldEnergy(itemID int32) (int32, bool) {
	if m == nil {
		return 0, false
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, row := range m.equipRemouldEnergies {
		if row != nil && row.ItemID == itemID {
			return row.Energy, true
		}
	}
	return 0, false
}
