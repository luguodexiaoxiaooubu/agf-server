package model

// SubAttr is one attribute of an equipment instance.
type SubAttr struct {
	PropEnum  int32 // 属性枚举，见 config.PropStringEnum。
	PropID    int32 // 词条区间对应的配置行。
	Intensify int32 // 档位 2..5。
	Value     int32
	No        int32 // 客户端排序和去重键。
	Lock      bool  // 强化时原样带回的词条锁定状态。
}

// EquipInst contains the equipment state used by upgrade and conversion operations.
type EquipInst struct {
	ID           int32
	TableID      int32 // 装备配置行 ID。
	AgID         int32 // 持有者 ID，0 表示未穿戴。
	Enhanced     int32 // 强化等级。
	Exp          int32 // 溢出经验。
	SuitID       int32
	Quality      int32
	ExtraQuality int32
	Time         int32
	UpdateTime   string
	IsLock       bool
	MainAttrs    *SubAttr
	ExtraAttrs   []SubAttr // 保留词条的追加顺序。

	// 客户端会用整对象重建装备，强化时须透传以下字段。
	Mark       int32
	Element    int32
	Career     int32
	AwakeAttr  int32
	AwakeLevel int32
}
