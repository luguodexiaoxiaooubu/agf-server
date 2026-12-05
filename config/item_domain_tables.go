// Code generated external loader for item_domain_tables.
// Data is loaded at runtime from <configDir>/generated/item_domain_tables.json(.gz).
package config

import "sync"

// OptionGiftConfig 对应 OptiongiftData_Xls。
type OptionGiftConfig struct {
	ID             int32   `json:"id"`
	Type           int32   `json:"type"` // 0=不可重复选同 RewardID；1=可重复选
	BuyRewardID    int32   `json:"buyRewardID"`
	BuyRewardCount int32   `json:"buyRewardCount"`
	OptionReward   []int32 `json:"optionReward"` // 每个槽位对应的 RewardpoolData.rewardPool
}

var (
	itemDomainMu sync.RWMutex

	// OptionGiftTable 为自选礼包规则。
	OptionGiftTable = map[int32]OptionGiftConfig{}
	// FashionOwnerTable 映射 FashionData_Xls 皮肤 id → agBelonging。
	FashionOwnerTable = map[int32]int32{}
	// AvatarIDs 为头像 id 列表。
	AvatarIDs []int32
	// AvatarFrameIDs 为头像框 id 列表。
	AvatarFrameIDs []int32
	// NamecardIDs 为名片 id 列表。
	NamecardIDs []int32
	// CommanderBGIDs 为指挥官背景 id 列表。
	CommanderBGIDs []int32
	// FurnishingIDs 为家具单品 id 列表。
	FurnishingIDs []int32
	// FurnitureSuitPieces 映射含 pointdefaultId 的家具套装 → 组成该套装的家具单品列表。
	FurnitureSuitPieces = map[int32][]int32{}

	avatarIDSet      = map[int32]struct{}{}
	avatarFrameIDSet = map[int32]struct{}{}
	namecardIDSet    = map[int32]struct{}{}
	commanderBGIDSet = map[int32]struct{}{}
	furnishingIDSet  = map[int32]struct{}{}
)

func init() {
	ReloadItemDomainTables()
}

// ReloadItemDomainTables loads or reloads item domain tables from <configDir>/generated/item_domain_tables.json(.gz).
func ReloadItemDomainTables() {
	itemDomainMu.Lock()
	defer itemDomainMu.Unlock()

	var p itemDomainPayload
	LoadGeneratedTable("item_domain_tables", &p)

	if p.OptionGift != nil {
		OptionGiftTable = p.OptionGift
	} else {
		OptionGiftTable = map[int32]OptionGiftConfig{}
	}
	if p.FashionOwner != nil {
		FashionOwnerTable = p.FashionOwner
	} else {
		FashionOwnerTable = map[int32]int32{}
	}
	AvatarIDs = append([]int32(nil), p.AvatarIDs...)
	AvatarFrameIDs = append([]int32(nil), p.AvatarFrameIDs...)
	NamecardIDs = append([]int32(nil), p.NamecardIDs...)
	CommanderBGIDs = append([]int32(nil), p.CommanderBGIDs...)
	FurnishingIDs = append([]int32(nil), p.FurnishingIDs...)
	if p.FurnitureSuitPieces != nil {
		FurnitureSuitPieces = p.FurnitureSuitPieces
	} else {
		FurnitureSuitPieces = map[int32][]int32{}
	}

	avatarIDSet = makeInt32Set(AvatarIDs)
	avatarFrameIDSet = makeInt32Set(AvatarFrameIDs)
	namecardIDSet = makeInt32Set(NamecardIDs)
	commanderBGIDSet = makeInt32Set(CommanderBGIDs)
	furnishingIDSet = makeInt32Set(FurnishingIDs)
}

// GetOptionGift 查询 OptiongiftData_Xls（返回副本 OptionReward）。
func GetOptionGift(id int32) (OptionGiftConfig, bool) {
	itemDomainMu.RLock()
	v, ok := OptionGiftTable[id]
	itemDomainMu.RUnlock()
	if !ok {
		return OptionGiftConfig{}, false
	}
	v.OptionReward = append([]int32(nil), v.OptionReward...)
	return v, true
}

// FashionOwnerOf 返回皮肤在客户端 m_AgSkinData 的归属战姬 id。
func FashionOwnerOf(fashionID int32) (int32, bool) {
	itemDomainMu.RLock()
	v, ok := FashionOwnerTable[fashionID]
	itemDomainMu.RUnlock()
	return v, ok && v > 0
}

func makeInt32Set(vals []int32) map[int32]struct{} {
	m := make(map[int32]struct{}, len(vals))
	for _, v := range vals {
		m[v] = struct{}{}
	}
	return m
}

func IsAvatarID(id int32) bool {
	itemDomainMu.RLock()
	_, ok := avatarIDSet[id]
	itemDomainMu.RUnlock()
	return ok
}

func IsAvatarFrameID(id int32) bool {
	itemDomainMu.RLock()
	_, ok := avatarFrameIDSet[id]
	itemDomainMu.RUnlock()
	return ok
}

func IsNamecardID(id int32) bool {
	itemDomainMu.RLock()
	_, ok := namecardIDSet[id]
	itemDomainMu.RUnlock()
	return ok
}

func IsCommanderBGID(id int32) bool {
	itemDomainMu.RLock()
	_, ok := commanderBGIDSet[id]
	itemDomainMu.RUnlock()
	return ok
}

func IsFurnishingID(id int32) bool {
	itemDomainMu.RLock()
	_, ok := furnishingIDSet[id]
	itemDomainMu.RUnlock()
	return ok
}
