// Cmd 4023/4040/4041/4039 包装，内部委托 ArmorGirlAndEquip.pb.go。
package pb

import (
	"errors"

	"google.golang.org/protobuf/proto"
)

type EquipPreinstall struct {
	ID     int32
	Equips []int32
	Name   string
	Top    int32
	Time   int32
}

type EquipComposeReq struct {
	Master  int32
	Slave   int32
	Type    int32
	Inherit bool
}

type EquipComposeRsp struct {
	ErrorCode int32
	Equip     *Equip
}

type AddEquipPreinstallReq struct {
	Preinstall *EquipPreinstall
}

type AddEquipPreinstallRsp struct {
	ErrorCode  int32
	Preinstall *EquipPreinstall
}

type RemoveEquipPreinstallReq struct {
	ID int32
}

type RemoveEquipPreinstallRsp struct {
	ErrorCode int32
	ID        int32
}

type EquipPreinstallPush struct {
	Preinstalls []*EquipPreinstall
	Size        int32
}

func equipPreinstallToProto(p *EquipPreinstall) *PBEquipPreinstall {
	if p == nil {
		return nil
	}
	return &PBEquipPreinstall{
		Id:     proto.Int32(p.ID),
		Equips: p.Equips,
		Name:   proto.String(p.Name),
		Top:    proto.Int32(p.Top),
		Time:   proto.Int32(p.Time),
	}
}

func equipPreinstallFromProto(p *PBEquipPreinstall) *EquipPreinstall {
	if p == nil {
		return nil
	}
	return &EquipPreinstall{
		ID:     p.GetId(),
		Equips: p.GetEquips(),
		Name:   p.GetName(),
		Top:    p.GetTop(),
		Time:   p.GetTime(),
	}
}

func UnmarshalEquipComposeReq(data []byte) (*EquipComposeReq, error) {
	req := &EquipComposeReq{}
	if len(data) == 0 {
		return req, nil
	}
	var m EquipCompose
	if err := protoUnmarshalPartial.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	req.Master = m.GetEquipMaster()
	req.Slave = m.GetEquipSlave()
	req.Type = m.GetType()
	req.Inherit = m.GetInherit()
	return req, nil
}

func MarshalEquipComposeRsp(rsp *EquipComposeRsp) ([]byte, error) {
	if rsp == nil {
		return nil, errors.New("nil EquipComposeRsp")
	}
	return proto.Marshal(&EquipCompose_S2C{
		ErrorCode: proto.Int32(rsp.ErrorCode),
		Equip:     rsp.Equip,
	})
}

func UnmarshalAddEquipPreinstallReq(data []byte) (*AddEquipPreinstallReq, error) {
	req := &AddEquipPreinstallReq{}
	if len(data) == 0 {
		return req, nil
	}
	var m AddEquipPreinstall
	if err := protoUnmarshalPartial.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	req.Preinstall = equipPreinstallFromProto(m.EquipPreinstall)
	return req, nil
}

func MarshalAddEquipPreinstallRsp(rsp *AddEquipPreinstallRsp) ([]byte, error) {
	if rsp == nil {
		return nil, errors.New("nil AddEquipPreinstallRsp")
	}
	return proto.Marshal(&AddEquipPreinstall_S2C{
		ErrorCode:       proto.Int32(rsp.ErrorCode),
		EquipPreinstall: equipPreinstallToProto(rsp.Preinstall),
	})
}

func UnmarshalRemoveEquipPreinstallReq(data []byte) (*RemoveEquipPreinstallReq, error) {
	req := &RemoveEquipPreinstallReq{}
	if len(data) == 0 {
		return req, nil
	}
	var m RemoveEquipPreinstall
	if err := protoUnmarshalPartial.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	req.ID = m.GetId()
	return req, nil
}

func MarshalRemoveEquipPreinstallRsp(rsp *RemoveEquipPreinstallRsp) ([]byte, error) {
	if rsp == nil {
		return nil, errors.New("nil RemoveEquipPreinstallRsp")
	}
	msg := &RemoveEquipPreinstall_S2C{
		ErrorCode: proto.Int32(rsp.ErrorCode),
	}
	if rsp.ID != 0 {
		msg.Id = proto.Int32(rsp.ID)
	}
	return proto.Marshal(msg)
}

func MarshalEquipPreinstallPush(push *EquipPreinstallPush) ([]byte, error) {
	if push == nil {
		return nil, errors.New("nil EquipPreinstallPush")
	}
	msg := &EquipPreinstall_S2C_Push{
		Size: proto.Int32(push.Size),
	}
	for _, p := range push.Preinstalls {
		if pp := equipPreinstallToProto(p); pp != nil {
			msg.EquipPreinstalls = append(msg.EquipPreinstalls, pp)
		}
	}
	return proto.Marshal(msg)
}
