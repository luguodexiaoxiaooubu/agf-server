// Cmd 12005 GetActivityTaskReward 包装，内部委托 Activity.pb.go。
package pb

import (
	"errors"
	"fmt"

	"google.golang.org/protobuf/proto"
)

// GetActivityTaskRewardReq == Activity.proto GetActivityTaskReward
type GetActivityTaskRewardReq struct {
	TimeEventID int32   // field 1
	TaskID      []int32 // field 2 repeated
}

// GetActivityTaskRewardRsp == Activity.proto GetActivityTaskReward_S2C
type GetActivityTaskRewardRsp struct {
	ErrorCode int32               // field 1
	Task      []*ActivityTaskInfo // field 2 repeated
	NewTask   []*ActivityTaskInfo // field 3 repeated
	Rewards   []*Reward           // field 4 repeated
}

// UnmarshalGetActivityTaskRewardReq 解码 12005 请求体。
func UnmarshalGetActivityTaskRewardReq(data []byte) (*GetActivityTaskRewardReq, error) {
	var m GetActivityTaskReward
	if err := protoUnmarshalPartial.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return &GetActivityTaskRewardReq{
		TimeEventID: m.GetTimeEventId(),
		TaskID:      m.GetTaskId(),
	}, nil
}

// MarshalGetActivityTaskRewardRsp 编码 12005 回包。
func MarshalGetActivityTaskRewardRsp(rsp *GetActivityTaskRewardRsp) ([]byte, error) {
	if rsp == nil {
		return nil, errors.New("nil GetActivityTaskRewardRsp")
	}
	msg := &GetActivityTaskReward_S2C{
		ErrorCode: proto.Int32(rsp.ErrorCode),
		Rewards:   rewardsToREWARDs(rsp.Rewards),
	}
	for _, t := range rsp.Task {
		if t == nil {
			continue
		}
		pt, err := activityTaskInfoToProto(t)
		if err != nil {
			return nil, fmt.Errorf("marshal task: %w", err)
		}
		msg.Task = append(msg.Task, pt)
	}
	for _, t := range rsp.NewTask {
		if t == nil {
			continue
		}
		pt, err := activityTaskInfoToProto(t)
		if err != nil {
			return nil, fmt.Errorf("marshal newTask: %w", err)
		}
		msg.NewTask = append(msg.NewTask, pt)
	}
	return proto.Marshal(msg)
}

// UnmarshalGetActivityTaskRewardRsp 解码 12005 回包（守护用例与诊断用）。
func UnmarshalGetActivityTaskRewardRsp(data []byte) (*GetActivityTaskRewardRsp, error) {
	var m GetActivityTaskReward_S2C
	if err := protoUnmarshalPartial.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	rsp := &GetActivityTaskRewardRsp{
		ErrorCode: m.GetErrorCode(),
	}
	for _, t := range m.GetTask() {
		rsp.Task = append(rsp.Task, activityTaskInfoFromProto(t))
	}
	for _, t := range m.GetNewTask() {
		rsp.NewTask = append(rsp.NewTask, activityTaskInfoFromProto(t))
	}
	for _, r := range m.GetRewards() {
		rsp.Rewards = append(rsp.Rewards, rewardFromREWARD(r))
	}
	return rsp, nil
}
