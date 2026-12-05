package pb

// 委托生成结构体，来源 Cmd 4059 / 4060 / 4061 / 4062（ArmorGirlAndEquip.pb.go）。

import (
	"errors"

	"google.golang.org/protobuf/proto"
)

// MarshalSuperCatBallDecomposeReq 编码 4059 请求：id=1(repeated int32)。
func MarshalSuperCatBallDecomposeReq(ids []int32) ([]byte, error) {
	return proto.Marshal(&SuperCatBallDecompose{Id: ids})
}

// UnmarshalSuperCatBallDecomposeReq 解码 4059 请求，兼容 packed 编码。
func UnmarshalSuperCatBallDecomposeReq(data []byte) ([]int32, error) {
	var m SuperCatBallDecompose
	if err := protoUnmarshalPartial.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return m.Id, nil
}

// MarshalSuperCatBallDecomposeRsp 编码 4059 回包：errorCode=1, rewards=2(REWARD), usedId=3。
func MarshalSuperCatBallDecomposeRsp(errorCode int32, rewards []*Reward, usedIDs []int32) ([]byte, error) {
	for _, r := range rewards {
		if r == nil {
			return nil, errors.New("nil Reward in 4059 rsp")
		}
	}
	return proto.Marshal(&SuperCatBallDecompose_S2C{
		ErrorCode: proto.Int32(errorCode),
		Rewards:   rewardsToREWARDs(rewards),
		UsedId:    usedIDs,
	})
}

// UnmarshalSuperCatBallDecomposeRsp 解码 4059 回包（供单测核对）。
func UnmarshalSuperCatBallDecomposeRsp(data []byte) (int32, []*Reward, []int32, error) {
	var m SuperCatBallDecompose_S2C
	if err := protoUnmarshalPartial.Unmarshal(data, &m); err != nil {
		return 0, nil, nil, err
	}
	var rewards []*Reward
	for _, rw := range m.Rewards {
		rewards = append(rewards, rewardFromREWARD(rw))
	}
	return m.GetErrorCode(), rewards, m.UsedId, nil
}

// ============================================================================
// 4060 SuperCatBallLock
// ============================================================================

func MarshalSuperCatBallLockReq(id int32) ([]byte, error) {
	return proto.Marshal(&SuperCatBallLock{Id: proto.Int32(id)})
}

func UnmarshalSuperCatBallLockReq(data []byte) (int32, error) {
	var m SuperCatBallLock
	if err := protoUnmarshalPartial.Unmarshal(data, &m); err != nil {
		return 0, err
	}
	return m.GetId(), nil
}

func MarshalSuperCatBallLockRsp(errorCode int32) ([]byte, error) {
	return proto.Marshal(&SuperCatBallLock_S2C{ErrorCode: proto.Int32(errorCode)})
}

func UnmarshalSuperCatBallLockRsp(data []byte) (int32, error) {
	var m SuperCatBallLock_S2C
	if err := protoUnmarshalPartial.Unmarshal(data, &m); err != nil {
		return 0, err
	}
	return m.GetErrorCode(), nil
}

// ============================================================================
// 4061 SuperCatBallMark
// ============================================================================

func MarshalSuperCatBallMarkReq(id int32) ([]byte, error) {
	return proto.Marshal(&SuperCatBallMark{Id: proto.Int32(id)})
}

func UnmarshalSuperCatBallMarkReq(data []byte) (int32, error) {
	var m SuperCatBallMark
	if err := protoUnmarshalPartial.Unmarshal(data, &m); err != nil {
		return 0, err
	}
	return m.GetId(), nil
}

func MarshalSuperCatBallMarkRsp(errorCode int32) ([]byte, error) {
	return proto.Marshal(&SuperCatBallMark_S2C{ErrorCode: proto.Int32(errorCode)})
}

func UnmarshalSuperCatBallMarkRsp(data []byte) (int32, error) {
	var m SuperCatBallMark_S2C
	if err := protoUnmarshalPartial.Unmarshal(data, &m); err != nil {
		return 0, err
	}
	return m.GetErrorCode(), nil
}

// ============================================================================
// 4062 SuperCatBallHangarExpansion
// ============================================================================

func MarshalSuperCatBallHangarExpansionReq(times int32) ([]byte, error) {
	return proto.Marshal(&SuperCatBallHangarExpansion{Times: proto.Int32(times)})
}

func UnmarshalSuperCatBallHangarExpansionReq(data []byte) (int32, error) {
	var m SuperCatBallHangarExpansion
	if err := protoUnmarshalPartial.Unmarshal(data, &m); err != nil {
		return 0, err
	}
	return m.GetTimes(), nil
}

func MarshalSuperCatBallHangarExpansionRsp(errorCode, size int32) ([]byte, error) {
	return proto.Marshal(&SuperCatBallHangarExpansion_S2C{
		ErrorCode: proto.Int32(errorCode),
		Size:      proto.Int32(size),
	})
}

func UnmarshalSuperCatBallHangarExpansionRsp(data []byte) (int32, int32, error) {
	var m SuperCatBallHangarExpansion_S2C
	if err := protoUnmarshalPartial.Unmarshal(data, &m); err != nil {
		return 0, 0, err
	}
	return m.GetErrorCode(), m.GetSize(), nil
}
