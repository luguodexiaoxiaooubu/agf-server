// Cmd 4006（ArmorGirlEquipIntensify / ArmorGirlEquipIntensify_s2c）包装，内部委托 PlayerAndMall.pb.go。
package pb

import (
	"errors"

	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
)

// CmdEquipIntensify CmdID 4006：装备强化。
const CmdEquipIntensify int32 = 4006

// EquipIntensifyReq == ArmorGirlEquipIntensify (CmdID 4006 Req)
type EquipIntensifyReq struct {
	Equip  int32   // field 1: 被强化装备实例 id
	Equips []int32 // field 2: 材料装备实例 id
	Stones []int32 // field 3: 材料强化石 id
}

// EquipIntensifyRsp == ArmorGirlEquipIntensify_s2c (CmdID 4006 Rsp)
type EquipIntensifyRsp struct {
	ErrorCode int32   // field 1: ErrorDefine（ErrorEnum_Success = 9）
	Equip     *Equip  // field 2: 强化后的完整装备（语义上必填）
	Rare      int32   // field 3: 暴击档，取自 EquipIntensifyCritRate()
	Equips    []int32 // field 4: 已消耗、需客户端删除的装备实例 id
}

func appendVarintField(b []byte, num protowire.Number, v int32) []byte {
	b = protowire.AppendTag(b, num, protowire.VarintType)
	return protowire.AppendVarint(b, uint64(int64(v)))
}

func appendMessageField(b []byte, num protowire.Number, payload []byte) []byte {
	b = protowire.AppendTag(b, num, protowire.BytesType)
	return protowire.AppendBytes(b, payload)
}

// MarshalEquipIntensifyReq 编码 Req：field 1/2/3（unpacked）。
func MarshalEquipIntensifyReq(req *EquipIntensifyReq) ([]byte, error) {
	if req == nil {
		return nil, errors.New("nil EquipIntensifyReq")
	}
	return proto.Marshal(&ArmorGirlEquipIntensify{
		Equip:  proto.Int32(req.Equip),
		Equips: req.Equips,
		Stones: req.Stones,
	})
}

// UnmarshalEquipIntensifyReq 解码 Req：field 1 varint，field 2/3 repeated int32。
func UnmarshalEquipIntensifyReq(data []byte) (*EquipIntensifyReq, error) {
	var m ArmorGirlEquipIntensify
	if err := protoUnmarshalPartial.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return &EquipIntensifyReq{
		Equip:  m.GetEquip(),
		Equips: m.GetEquips(),
		Stones: m.GetStones(),
	}, nil
}

// MarshalEquipIntensifyRsp 编码 Rsp：field 1/2/3/4。
func MarshalEquipIntensifyRsp(rsp *EquipIntensifyRsp) ([]byte, error) {
	if rsp == nil {
		return nil, errors.New("nil EquipIntensifyRsp")
	}
	return proto.Marshal(&ArmorGirlEquipIntensifyS2C{
		ErrorCode: proto.Int32(rsp.ErrorCode),
		Equip:     rsp.Equip,
		Rare:      proto.Int32(rsp.Rare),
		Equips:    rsp.Equips,
	})
}

// UnmarshalEquipIntensifyRsp 解码 Rsp。
func UnmarshalEquipIntensifyRsp(data []byte) (*EquipIntensifyRsp, error) {
	var m ArmorGirlEquipIntensifyS2C
	if err := protoUnmarshalPartial.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return &EquipIntensifyRsp{
		ErrorCode: m.GetErrorCode(),
		Equip:     m.Equip,
		Rare:      m.GetRare(),
		Equips:    m.GetEquips(),
	}, nil
}
