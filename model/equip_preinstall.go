package model

// EquipPreinstall 一套装备预设（客户端 EquipPreinstallData）。
//
// 语义对齐 client_dump/lua/Data/EquipPreinstallData.lua:Create/InitData：
// id<=0 为临时/未入库哨兵（SetEquipPreinstall 直接丢弃 id==0，见
// EquipPreinstallDataManager.lua:27-38）；equips 为装备实例 id 列表，入库时经
// ChechAddEquips 过滤未知 id；name/top/time 原样透传。
// 一键穿戴复用 4005（UIAGInfo_EquipDIYCtrl.OnClick_IsUsePanelStart 直接调
// SendMsg_WearAndTear(m_AgId, preinstall.equips)），故本对象不含归属字段。
type EquipPreinstall struct {
	ID     int32   `json:"id"`
	Equips []int32 `json:"equips"`
	Name   string  `json:"name"`
	Top    int32   `json:"top"`
	Time   int32   `json:"time"`
}
