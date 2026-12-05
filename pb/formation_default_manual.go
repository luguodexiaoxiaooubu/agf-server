// 委托生成结构体，来源 Cmd 1005（ArmorGirlAndEquip.pb.go: FormationDefault / FormationDefault_S2C）。
package pb

import (
	"errors"

	"google.golang.org/protobuf/proto"
)

// FormationDefaultReq == FormationDefault (CmdID 1005 Req)
type FormationDefaultReq struct {
	SquadID int32 // field 1: required int32 squadId
}

// FormationDefaultRsp == FormationDefault_S2C (CmdID 1005 Rsp)
type FormationDefaultRsp struct {
	ErrorCode int32 // field 1: required int32 errorCode (ErrorEnum_Success = 9)
}

// MarshalFormationDefaultReq 编码 Req: field 1 squadId。
func MarshalFormationDefaultReq(req *FormationDefaultReq) ([]byte, error) {
	if req == nil {
		return nil, errors.New("nil FormationDefaultReq")
	}
	return proto.Marshal(&FormationDefault{SquadId: proto.Int32(req.SquadID)})
}

// UnmarshalFormationDefaultReq 解码 Req。
func UnmarshalFormationDefaultReq(data []byte) (*FormationDefaultReq, error) {
	var m FormationDefault
	if err := protoUnmarshalPartial.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return &FormationDefaultReq{SquadID: m.GetSquadId()}, nil
}

// MarshalFormationDefaultRsp 编码 Rsp: field 1 errorCode。
func MarshalFormationDefaultRsp(rsp *FormationDefaultRsp) ([]byte, error) {
	if rsp == nil {
		return nil, errors.New("nil FormationDefaultRsp")
	}
	return proto.Marshal(&FormationDefault_S2C{ErrorCode: proto.Int32(rsp.ErrorCode)})
}

// UnmarshalFormationDefaultRsp 解码 Rsp。
func UnmarshalFormationDefaultRsp(data []byte) (*FormationDefaultRsp, error) {
	var m FormationDefault_S2C
	if err := protoUnmarshalPartial.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return &FormationDefaultRsp{ErrorCode: m.GetErrorCode()}, nil
}
