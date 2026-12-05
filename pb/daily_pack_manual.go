// Cmd 12017 DailyPackPush 包装，内部委托 Activity.pb.go（PBDailyPackReward / PBDailyPackPush）。
package pb

import (
	"errors"

	"google.golang.org/protobuf/proto"
)

// DailyPackReward 是 DAILYPACKREWARD 的线格式载体。
//
// 指针字段用于区分「未设置」与「设置为 0」：needOpen / nextGetTime / GetTime /
// overDays 全是 proto2 optional，未设置时客户端读到 nil，不会触发任何分支。
type DailyPackReward struct {
	NeedOpen    *bool
	ID          int32
	Rewards     []*RewardWire
	NextGetTime *int32
	GetTime     *int32
	EndTime     int32
	OverDays    *int32
}

// DailyPackPush 是 DailyPackPush 的线格式载体（field 1 repeated）。
type DailyPackPush struct {
	DailyPackReward []*DailyPackReward
}

func dailyPackRewardToProto(w *DailyPackReward) *PBDailyPackReward {
	if w == nil {
		w = &DailyPackReward{}
	}
	out := &PBDailyPackReward{
		NeedOpen:    w.NeedOpen,
		Id:          proto.Int32(w.ID),
		NextGetTime: w.NextGetTime,
		GetTime:     w.GetTime,
		EndTime:     proto.Int32(w.EndTime),
		OverDays:    w.OverDays,
	}
	for _, rw := range w.Rewards {
		out.Rewards = append(out.Rewards, rewardWireToREWARD(rw))
	}
	return out
}

func dailyPackRewardFromProto(p *PBDailyPackReward) *DailyPackReward {
	if p == nil {
		return &DailyPackReward{}
	}
	out := &DailyPackReward{
		NeedOpen:    p.NeedOpen,
		ID:          p.GetId(),
		NextGetTime: p.NextGetTime,
		GetTime:     p.GetTime,
		EndTime:     p.GetEndTime(),
		OverDays:    p.OverDays,
	}
	for _, rw := range p.GetRewards() {
		out.Rewards = append(out.Rewards, rewardWireFromREWARD(rw))
	}
	return out
}

// MarshalDailyPackPush 编码 12017 DailyPackPush。
func MarshalDailyPackPush(push *DailyPackPush) ([]byte, error) {
	if push == nil {
		return nil, errors.New("nil DailyPackPush")
	}
	msg := &PBDailyPackPush{}
	for _, r := range push.DailyPackReward {
		if r == nil {
			continue
		}
		msg.DailyPackReward = append(msg.DailyPackReward, dailyPackRewardToProto(r))
	}
	return proto.Marshal(msg)
}

// UnmarshalDailyPackPush 解出 DailyPackPush（测试与自校验用）。
func UnmarshalDailyPackPush(data []byte) (*DailyPackPush, error) {
	var p PBDailyPackPush
	if err := protoUnmarshalPartial.Unmarshal(data, &p); err != nil {
		return nil, err
	}
	push := &DailyPackPush{}
	for _, r := range p.GetDailyPackReward() {
		push.DailyPackReward = append(push.DailyPackReward, dailyPackRewardFromProto(r))
	}
	return push, nil
}
