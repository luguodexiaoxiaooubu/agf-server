// Cmd 12028（CheckActivityReplay / CheckActivityReplay_S2C）包装，内部委托 Activity.pb.go。
package pb

import (
	"errors"

	"google.golang.org/protobuf/proto"
)

// CmdCheckActivityReplay CmdID 12028：查询常驻活动（活动回放）页签状态。
const CmdCheckActivityReplay int32 = 12028

// CheckActivityReplayReq == CheckActivityReplay (CmdID 12028 Req)
type CheckActivityReplayReq struct{}

// CheckActivityReplayRsp == CheckActivityReplay_S2C (CmdID 12028 Rsp)
type CheckActivityReplayRsp struct {
	ErrorCode   int32   // field 1: errorCode (ErrorEnum_Success = 9)
	Can         bool    // field 2: can（true 才切到常驻活动页签）
	RedPointIds []int32 // field 3: repeated int32 红点活动 id
	CompleteIds []int32 // field 4: repeated int32 已完成活动 id
}

// UnmarshalCheckActivityReplayReq 解码 Req：空消息，未知字段一律跳过。
func UnmarshalCheckActivityReplayReq(data []byte) (*CheckActivityReplayReq, error) {
	var m CheckActivityReplay
	if err := proto.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return &CheckActivityReplayReq{}, nil
}

// MarshalCheckActivityReplayRsp 编码 Rsp: field 1 errorCode, field 2 can,
// field 3 redPointIds, field 4 completeIds。
func MarshalCheckActivityReplayRsp(rsp *CheckActivityReplayRsp) ([]byte, error) {
	if rsp == nil {
		return nil, errors.New("nil CheckActivityReplayRsp")
	}
	return proto.Marshal(&CheckActivityReplay_S2C{
		ErrorCode:   proto.Int32(rsp.ErrorCode),
		Can:         proto.Bool(rsp.Can),
		RedPointIds: rsp.RedPointIds,
		CompleteIds: rsp.CompleteIds,
	})
}

// UnmarshalCheckActivityReplayRsp 解码 Rsp（守护用例与诊断用）。
func UnmarshalCheckActivityReplayRsp(data []byte) (*CheckActivityReplayRsp, error) {
	var m CheckActivityReplay_S2C
	if err := proto.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return &CheckActivityReplayRsp{
		ErrorCode:   m.GetErrorCode(),
		Can:         m.GetCan(),
		RedPointIds: m.GetRedPointIds(),
		CompleteIds: m.GetCompleteIds(),
	}, nil
}
