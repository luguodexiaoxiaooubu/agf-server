package game

import (
	"log"

	"server/config"
	"server/pb"
)

// EquipIntensifyCritRate 返回 4006 回包 rare 的配置取值。
func EquipIntensifyCritRate() int32 {
	value, ok := config.GetConfigManager().IntensifyCritRate()
	if !ok {
		log.Printf("[EQUIP] SystemconfigData_Xls[99900080].data4 missing: rare 无合法取值")
		return 0
	}
	return value
}

// BuildEquipIntensifyRsp 构造 4006 回包，并统一填充配置中的 rare。
func BuildEquipIntensifyRsp(errorCode int32, equip *pb.Equip, consumed []int32) *pb.EquipIntensifyRsp {
	return &pb.EquipIntensifyRsp{
		ErrorCode: errorCode,
		Equip:     equip,
		Rare:      EquipIntensifyCritRate(),
		Equips:    consumed,
	}
}
