package pb

// CmdID 4054 ItemResolve（深研素材出售）编解码，内部委托 ArmorGirlAndEquip.pb.go。

import (
	"fmt"

	"google.golang.org/protobuf/proto"
)

// ItemResolveInfo 对应客户端 RESOLVEINFO 元素。
type ItemResolveInfo struct {
	ID    int32
	Count int32
}

// ItemResolveRsp 对应客户端 ItemResolve_S2C。
type ItemResolveRsp struct {
	ErrorCode int32
	Rewards   []*Reward
}

// MarshalItemResolveReq 编码 4054 请求。
func MarshalItemResolveReq(infos []ItemResolveInfo) ([]byte, error) {
	if len(infos) == 0 {
		return nil, fmt.Errorf("ItemResolve 请求为空")
	}
	list := make([]*ResolveInfo, 0, len(infos))
	for i, info := range infos {
		if info.ID <= 0 || info.Count <= 0 {
			return nil, fmt.Errorf("ItemResolve 第 %d 条非法 id=%d count=%d", i, info.ID, info.Count)
		}
		list = append(list, &ResolveInfo{
			Id:    proto.Int32(info.ID),
			Count: proto.Int32(info.Count),
		})
	}
	return proto.Marshal(&ItemResolve{ResolveInfo: list})
}

// UnmarshalItemResolveReq 解析 4054 请求：ItemResolve.resolveInfo (field 1)。
func UnmarshalItemResolveReq(data []byte) ([]ItemResolveInfo, error) {
	if len(data) == 0 {
		return nil, fmt.Errorf("ItemResolve 请求为空")
	}
	var m ItemResolve
	if err := proto.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	if len(m.ResolveInfo) == 0 {
		return nil, fmt.Errorf("ItemResolve 缺少 resolveInfo")
	}
	out := make([]ItemResolveInfo, 0, len(m.ResolveInfo))
	for _, item := range m.ResolveInfo {
		out = append(out, ItemResolveInfo{
			ID:    item.GetId(),
			Count: item.GetCount(),
		})
	}
	return out, nil
}

// MarshalItemResolveRsp 编码 4054 回包。
func MarshalItemResolveRsp(v *ItemResolveRsp) ([]byte, error) {
	if v == nil {
		return nil, fmt.Errorf("nil ItemResolve_S2C")
	}
	for i, r := range v.Rewards {
		if r == nil {
			return nil, fmt.Errorf("ItemResolve_S2C rewards[%d] 为 nil", i)
		}
	}
	return proto.Marshal(&ItemResolve_S2C{
		ErrorCode: proto.Int32(v.ErrorCode),
		Rewards:   rewardsToREWARDs(v.Rewards),
	})
}

// UnmarshalItemResolveRsp 解析 4054 回包。
func UnmarshalItemResolveRsp(data []byte) (*ItemResolveRsp, error) {
	var m ItemResolve_S2C
	if err := proto.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	var rewards []*Reward
	if len(m.Rewards) > 0 {
		rewards = make([]*Reward, 0, len(m.Rewards))
		for _, rw := range m.Rewards {
			rewards = append(rewards, rewardFromREWARD(rw))
		}
	}
	return &ItemResolveRsp{
		ErrorCode: m.GetErrorCode(),
		Rewards:   rewards,
	}, nil
}
