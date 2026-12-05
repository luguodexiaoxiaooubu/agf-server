// 委托生成结构体，来源 Cmd 4042 / 4051（ArmorGirlAndEquip.pb.go）。
package pb

import (
	"errors"

	"google.golang.org/protobuf/proto"
)

// MarkEquipReq == ArmorGirlAndEquip.proto MarkEquip
type MarkEquipReq struct {
	EquipID   []int32 // field 1：装备实例 id 数组
	EquipMark []int32 // field 2：与 EquipID 逐位对应的标记值（客户端只发 0/1）
}

// MarkEquipRsp == ArmorGirlAndEquip.proto MarkEquip_S2C
type MarkEquipRsp struct {
	ErrorCode int32    // field 1
	Equip     []*Equip // field 2 repeated：变更后的完整装备
}

// MarshalMarkEquipReq 编码 4042 请求。
func MarshalMarkEquipReq(req *MarkEquipReq) ([]byte, error) {
	if req == nil {
		return nil, errors.New("nil MarkEquipReq")
	}
	return proto.Marshal(&MarkEquip{
		EquipId:   req.EquipID,
		EquipMark: req.EquipMark,
	})
}

// UnmarshalMarkEquipReq 解码 4042 请求，兼容 packed 编码。
func UnmarshalMarkEquipReq(data []byte) (*MarkEquipReq, error) {
	var m MarkEquip
	if err := protoUnmarshalPartial.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return &MarkEquipReq{
		EquipID:   m.EquipId,
		EquipMark: m.EquipMark,
	}, nil
}

// MarshalMarkEquipRsp 编码 4042 回包。
func MarshalMarkEquipRsp(rsp *MarkEquipRsp) ([]byte, error) {
	if rsp == nil {
		return nil, errors.New("nil MarkEquipRsp")
	}
	for _, e := range rsp.Equip {
		if e == nil {
			return nil, errors.New("nil Equip in 4042 rsp")
		}
	}
	return proto.Marshal(&MarkEquip_S2C{
		ErrorCode: proto.Int32(rsp.ErrorCode),
		Equip:     rsp.Equip,
	})
}

// UnmarshalMarkEquipRsp 解码 4042 回包（测试与抓包比对用）。
func UnmarshalMarkEquipRsp(data []byte) (*MarkEquipRsp, error) {
	var m MarkEquip_S2C
	if err := protoUnmarshalPartial.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return &MarkEquipRsp{
		ErrorCode: m.GetErrorCode(),
		Equip:     m.Equip,
	}, nil
}

// ============================================================================
// 4051 EquipAwake（ArmorGirlAndEquip.proto:519-530）
// ============================================================================

// EquipAwakeReq == ArmorGirlAndEquip.proto EquipAwake
type EquipAwakeReq struct {
	EquipID   int32 // field 1
	Element   int32 // field 2
	Career    int32 // field 3
	AwakeAttr int32 // field 4
}

// EquipAwakeRsp == ArmorGirlAndEquip.proto EquipAwake_S2C
// old 是觉醒前快照（客户端用它对播放升级动画），必须与 equip 相互独立。
type EquipAwakeRsp struct {
	ErrorCode int32  // field 1
	Equip     *Equip // field 2：觉醒后的完整装备
	Old       *Equip // field 3：觉醒前的完整装备
}

// MarshalEquipAwakeReq 编码 4个必填 varint 字段。
func MarshalEquipAwakeReq(req *EquipAwakeReq) ([]byte, error) {
	if req == nil {
		return nil, errors.New("pb: nil EquipAwakeReq")
	}
	return proto.Marshal(&EquipAwake{
		EquipId:   proto.Int32(req.EquipID),
		Element:   proto.Int32(req.Element),
		Career:    proto.Int32(req.Career),
		AwakeAttr: proto.Int32(req.AwakeAttr),
	})
}

// UnmarshalEquipAwakeReq 解码 4051 请求。
func UnmarshalEquipAwakeReq(data []byte) (*EquipAwakeReq, error) {
	var m EquipAwake
	if err := protoUnmarshalPartial.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return &EquipAwakeReq{
		EquipID:   m.GetEquipId(),
		Element:   m.GetElement(),
		Career:    m.GetCareer(),
		AwakeAttr: m.GetAwakeAttr(),
	}, nil
}

// MarshalEquipAwakeRsp 编码 4051 回包（equip/old 走已生成的 EQUIP 编码）。
func MarshalEquipAwakeRsp(rsp *EquipAwakeRsp) ([]byte, error) {
	if rsp == nil {
		return nil, errors.New("pb: nil EquipAwakeRsp")
	}
	return proto.Marshal(&EquipAwake_S2C{
		ErrorCode: proto.Int32(rsp.ErrorCode),
		Equip:     rsp.Equip,
		Old:       rsp.Old,
	})
}

// UnmarshalEquipAwakeRsp 解码 4051 回包（测试与抓包比对用）。
func UnmarshalEquipAwakeRsp(data []byte) (*EquipAwakeRsp, error) {
	var m EquipAwake_S2C
	if err := protoUnmarshalPartial.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return &EquipAwakeRsp{
		ErrorCode: m.GetErrorCode(),
		Equip:     m.Equip,
		Old:       m.Old,
	}, nil
}
