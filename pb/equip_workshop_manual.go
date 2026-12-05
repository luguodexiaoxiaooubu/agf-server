package pb

// 委托生成结构体，来源 Cmd 4046 / 4047 / 4049（ArmorGirlAndEquip.pb.go）；
// 4008 EquipBackpackExpansion 原型缺失于 PlayerAndMall.proto，保留轻量 wire 编码。

import (
	"fmt"

	"google.golang.org/protobuf/proto"
)

type EquipRemouldReq struct {
	EquipId int32
	PropId  []int32
}
type EquipRemouldRsp struct {
	ErrorCode  int32
	EquipId    int32
	ExtraAttrs []*PropVal
	Energy     int32
}
type EquipRemouldChoiceReq struct {
	EquipId     int32
	KeepOrApply int32
}
type EquipRemouldChoiceRsp struct {
	ErrorCode   int32
	Equip       *Equip
	KeepOrApply int32
}
type EquipRemouldFullEnergyReq struct {
	EquipId int32
	PropId  int32
}
type EquipRemouldFullEnergyRsp struct {
	ErrorCode  int32
	EquipId    int32
	ExtraAttrs []*PropVal
	Equip      *Equip
	Energy     int32
}
type EquipBackpackExpansionReq struct{ Times int32 }
type EquipBackpackExpansionRsp struct {
	ErrorCode int32
	Size      int32
}

func UnmarshalEquipRemouldReq(data []byte) (*EquipRemouldReq, error) {
	var m EquipRemould
	if err := proto.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return &EquipRemouldReq{EquipId: m.GetEquipId(), PropId: m.PropId}, nil
}

func MarshalEquipRemouldReq(v *EquipRemouldReq) ([]byte, error) {
	if v == nil {
		return nil, fmt.Errorf("nil EquipRemould")
	}
	return proto.Marshal(&EquipRemould{
		EquipId: proto.Int32(v.EquipId),
		PropId:  v.PropId,
	})
}

func MarshalEquipRemouldRsp(v *EquipRemouldRsp) ([]byte, error) {
	if v == nil {
		return nil, fmt.Errorf("nil EquipRemould_S2C")
	}
	for _, attr := range v.ExtraAttrs {
		if attr == nil {
			return nil, fmt.Errorf("nil PROPVAL")
		}
	}
	return proto.Marshal(&EquipRemould_S2C{
		ErrorCode:  proto.Int32(v.ErrorCode),
		EquipId:    proto.Int32(v.EquipId),
		ExtraAttrs: v.ExtraAttrs,
		Energy:     proto.Int32(v.Energy),
	})
}

func UnmarshalEquipRemouldRsp(data []byte) (*EquipRemouldRsp, error) {
	var m EquipRemould_S2C
	if err := proto.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return &EquipRemouldRsp{
		ErrorCode:  m.GetErrorCode(),
		EquipId:    m.GetEquipId(),
		ExtraAttrs: m.ExtraAttrs,
		Energy:     m.GetEnergy(),
	}, nil
}

func UnmarshalEquipRemouldChoiceReq(data []byte) (*EquipRemouldChoiceReq, error) {
	var m EquipRemouldChoice
	if err := proto.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return &EquipRemouldChoiceReq{
		EquipId:     m.GetEquipId(),
		KeepOrApply: m.GetKeepOrApply(),
	}, nil
}

func MarshalEquipRemouldChoiceReq(v *EquipRemouldChoiceReq) ([]byte, error) {
	if v == nil {
		return nil, fmt.Errorf("nil EquipRemouldChoice")
	}
	return proto.Marshal(&EquipRemouldChoice{
		EquipId:     proto.Int32(v.EquipId),
		KeepOrApply: proto.Int32(v.KeepOrApply),
	})
}

func MarshalEquipRemouldChoiceRsp(v *EquipRemouldChoiceRsp) ([]byte, error) {
	if v == nil {
		return nil, fmt.Errorf("nil EquipRemouldChoice_S2C")
	}
	return proto.Marshal(&EquipRemouldChoice_S2C{
		ErrorCode:   proto.Int32(v.ErrorCode),
		Equip:       v.Equip,
		KeepOrApply: proto.Int32(v.KeepOrApply),
	})
}

func UnmarshalEquipRemouldChoiceRsp(data []byte) (*EquipRemouldChoiceRsp, error) {
	var m EquipRemouldChoice_S2C
	if err := proto.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return &EquipRemouldChoiceRsp{
		ErrorCode:   m.GetErrorCode(),
		Equip:       m.Equip,
		KeepOrApply: m.GetKeepOrApply(),
	}, nil
}

func UnmarshalEquipRemouldFullEnergyReq(data []byte) (*EquipRemouldFullEnergyReq, error) {
	var m EquipRemouldFullEnergy
	if err := proto.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return &EquipRemouldFullEnergyReq{
		EquipId: m.GetEquipId(),
		PropId:  m.GetPropId(),
	}, nil
}

func MarshalEquipRemouldFullEnergyReq(v *EquipRemouldFullEnergyReq) ([]byte, error) {
	if v == nil {
		return nil, fmt.Errorf("nil EquipRemouldFullEnergy")
	}
	return proto.Marshal(&EquipRemouldFullEnergy{
		EquipId: proto.Int32(v.EquipId),
		PropId:  proto.Int32(v.PropId),
	})
}

func MarshalEquipRemouldFullEnergyRsp(v *EquipRemouldFullEnergyRsp) ([]byte, error) {
	if v == nil {
		return nil, fmt.Errorf("nil EquipRemouldFullEnergy_S2C")
	}
	for _, attr := range v.ExtraAttrs {
		if attr == nil {
			return nil, fmt.Errorf("nil PROPVAL")
		}
	}
	return proto.Marshal(&EquipRemouldFullEnergy_S2C{
		ErrorCode:  proto.Int32(v.ErrorCode),
		EquipId:    proto.Int32(v.EquipId),
		ExtraAttrs: v.ExtraAttrs,
		Equip:      v.Equip,
		Energy:     proto.Int32(v.Energy),
	})
}

func UnmarshalEquipRemouldFullEnergyRsp(data []byte) (*EquipRemouldFullEnergyRsp, error) {
	var m EquipRemouldFullEnergy_S2C
	if err := proto.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return &EquipRemouldFullEnergyRsp{
		ErrorCode:  m.GetErrorCode(),
		EquipId:    m.GetEquipId(),
		ExtraAttrs: m.ExtraAttrs,
		Equip:      m.Equip,
		Energy:     m.GetEnergy(),
	}, nil
}

func UnmarshalEquipBackpackExpansionReq(data []byte) (*EquipBackpackExpansionReq, error) {
	f, err := ParseFields(data)
	if err != nil {
		return nil, err
	}
	if !f.Has(1) {
		return nil, fmt.Errorf("EquipBackpackExpansion missing required times")
	}
	return &EquipBackpackExpansionReq{Times: f.Int32(1)}, nil
}

func MarshalEquipBackpackExpansionReq(v *EquipBackpackExpansionReq) ([]byte, error) {
	if v == nil {
		return nil, fmt.Errorf("nil EquipBackpackExpansion")
	}
	return NewWireBuf(8).Varint(1, int64(v.Times)).Bytes(), nil
}

func MarshalEquipBackpackExpansionRsp(v *EquipBackpackExpansionRsp) ([]byte, error) {
	if v == nil {
		return nil, fmt.Errorf("nil EquipBackpackExpansion_S2C")
	}
	return NewWireBuf(16).Varint(1, int64(v.ErrorCode)).Varint(2, int64(v.Size)).Bytes(), nil
}

func UnmarshalEquipBackpackExpansionRsp(data []byte) (*EquipBackpackExpansionRsp, error) {
	f, err := ParseFields(data)
	if err != nil {
		return nil, err
	}
	if !f.Has(1) {
		return nil, fmt.Errorf("EquipBackpackExpansion_S2C missing required errorCode")
	}
	return &EquipBackpackExpansionRsp{
		ErrorCode: f.Int32(1),
		Size:      f.Int32(2),
	}, nil
}
