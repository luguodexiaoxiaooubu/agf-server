// Cmd 12018 GetActivityList 包装，内部委托 Activity.pb.go（GetActivityList / GetActivityList_S2C）。
package pb

import (
	"errors"
	"fmt"

	"google.golang.org/protobuf/proto"
)

// GetActivityListReq == Activity.proto GetActivityList (Cmd 12018)
type GetActivityListReq struct {
	ActivityID []int32 // field 1 repeated
}

// GetActivityListRsp == Activity.proto GetActivityList_S2C (Cmd 12018)
type GetActivityListRsp struct {
	ErrorCode int32            // field 1
	Activity  []*ActivityGroup // field 2 repeated
}

// MarshalGetActivityListReq 编码 12018 请求。
func MarshalGetActivityListReq(req *GetActivityListReq) ([]byte, error) {
	if req == nil {
		return nil, errors.New("nil GetActivityListReq")
	}
	return proto.Marshal(&GetActivityList{ActivityId: req.ActivityID})
}

// UnmarshalGetActivityListReq 解码 12018 请求。
// 同时兼容 packed 与 unpacked 两种线格式。
func UnmarshalGetActivityListReq(data []byte) (*GetActivityListReq, error) {
	var m GetActivityList
	if err := proto.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return &GetActivityListReq{ActivityID: m.GetActivityId()}, nil
}

// MarshalGetActivityListRsp 编码 12018 回包。
func MarshalGetActivityListRsp(rsp *GetActivityListRsp) ([]byte, error) {
	if rsp == nil {
		return nil, errors.New("nil GetActivityListRsp")
	}
	msg := &GetActivityList_S2C{
		ErrorCode: proto.Int32(rsp.ErrorCode),
	}
	for _, act := range rsp.Activity {
		if act == nil {
			continue
		}
		pbAct, err := activityGroupToProto(act)
		if err != nil {
			return nil, fmt.Errorf("marshal ActivityGroup: %w", err)
		}
		msg.Activity = append(msg.Activity, pbAct)
	}
	return proto.Marshal(msg)
}

// UnmarshalGetActivityListRsp 解码 12018 回包。
func UnmarshalGetActivityListRsp(data []byte) (*GetActivityListRsp, error) {
	var m GetActivityList_S2C
	if err := protoUnmarshalPartial.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	rsp := &GetActivityListRsp{
		ErrorCode: m.GetErrorCode(),
	}
	for _, pbAct := range m.GetActivity() {
		rsp.Activity = append(rsp.Activity, activityGroupFromProto(pbAct))
	}
	return rsp, nil
}
