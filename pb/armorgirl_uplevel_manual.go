// Cmd 4001（ArmorGirlUpLevel / ArmorGirlUpLevel_s2c）包装，内部委托 PlayerAndMall.pb.go。
package pb

import (
	"errors"

	"google.golang.org/protobuf/proto"
)

// CmdArmorGirlUpLevel CmdID 4001：战姬升级。
const CmdArmorGirlUpLevel int32 = 4001

// ArmorGirlUpLevelReq == ArmorGirlUpLevel (CmdID 4001 Req)
type ArmorGirlUpLevelReq struct {
	SourceID int32   // field 1: 被升级的战姬实例 id
	UsedIDs  []int32 // field 2: 作为材料消耗的战姬实例 id
}

// ArmorGirlUpLevelRsp == ArmorGirlUpLevel_s2c (CmdID 4001 Rsp)
type ArmorGirlUpLevelRsp struct {
	ErrorCode int32          // field 1: ErrorDefine（ErrorEnum_Success = 9）
	Info      *ArmorGirlInfo // field 2: 升级后的完整战姬对象
	UsedIDs   []int32        // field 3: 真实被消耗的实例 id
	Rate      int32          // field 4: 经验暴击倍率（0 = 不暴击，>1 = 暴击）
}

// MarshalArmorGirlUpLevelReq 编码 Req：field 1 varint，field 2 repeated int32（unpacked）。
func MarshalArmorGirlUpLevelReq(req *ArmorGirlUpLevelReq) ([]byte, error) {
	if req == nil {
		return nil, errors.New("nil ArmorGirlUpLevelReq")
	}
	return proto.Marshal(&ArmorGirlUpLevel{
		SourceId: proto.Int32(req.SourceID),
		UsedId:   req.UsedIDs,
	})
}

// UnmarshalArmorGirlUpLevelReq 解码 Req。
func UnmarshalArmorGirlUpLevelReq(data []byte) (*ArmorGirlUpLevelReq, error) {
	var m ArmorGirlUpLevel
	if err := protoUnmarshalPartial.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return &ArmorGirlUpLevelReq{
		SourceID: m.GetSourceId(),
		UsedIDs:  m.GetUsedId(),
	}, nil
}

// MarshalArmorGirlUpLevelRsp 编码 Rsp：field 1/2/3/4。
func MarshalArmorGirlUpLevelRsp(rsp *ArmorGirlUpLevelRsp) ([]byte, error) {
	if rsp == nil {
		return nil, errors.New("nil ArmorGirlUpLevelRsp")
	}
	return proto.Marshal(&ArmorGirlUpLevelS2C{
		ErrorCode: proto.Int32(rsp.ErrorCode),
		Info:      rsp.Info,
		UsedId:    rsp.UsedIDs,
		Rate:      proto.Int32(rsp.Rate),
	})
}

// UnmarshalArmorGirlUpLevelRsp 解码 Rsp。
func UnmarshalArmorGirlUpLevelRsp(data []byte) (*ArmorGirlUpLevelRsp, error) {
	var m ArmorGirlUpLevelS2C
	if err := protoUnmarshalPartial.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return &ArmorGirlUpLevelRsp{
		ErrorCode: m.GetErrorCode(),
		Info:      m.Info,
		UsedIDs:   m.GetUsedId(),
		Rate:      m.GetRate(),
	}, nil
}
