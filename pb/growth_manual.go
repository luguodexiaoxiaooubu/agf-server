// 委托生成结构体，来源 Cmd 4013 / 4015 / 4036 / 4002（ArmorGirlAndEquip.pb.go）。
package pb

import (
	"errors"
	"fmt"

	"google.golang.org/protobuf/proto"
)

// CmdArmorGirlAwake CmdID 4013：战姬觉醒。
const CmdArmorGirlAwake int32 = 4013

// CmdArmorGirlRank CmdID 4015：战姬突破。
const CmdArmorGirlRank int32 = 4015

// CmdArmorGirlUpStarBatch CmdID 4036：战姬升星（唯一通道）。
const CmdArmorGirlUpStarBatch int32 = 4036

// ArmorGirlAwakeReq == ArmorGirlAwake (4013 Req)
type ArmorGirlAwakeReq struct {
	ID int32 // field 1: 战姬实例 id
}

// GetID 访问器。
func (m *ArmorGirlAwakeReq) GetID() int32 {
	if m == nil {
		return 0
	}
	return m.ID
}

// ArmorGirlAwakeRsp == ArmorGirlAwake_s2c (4013 Rsp)
type ArmorGirlAwakeRsp struct {
	ErrorCode int32          // field 1
	Info      *ArmorGirlInfo // field 2: 觉醒后完整对象（updateTime 必须前进）
	ID        int32          // field 3: 回显战姬实例 id（NoviceGuide 用）
}

// ArmorGirlRankReq == ArmorGirlRank (4015 Req)
type ArmorGirlRankReq struct {
	ID       int32   // field 1: 战姬实例 id
	RankList []int32 // field 2: 本次消耗的道具 id 列表（客户端用于 LocalDelete）
}

// GetID 访问器。
func (m *ArmorGirlRankReq) GetID() int32 {
	if m == nil {
		return 0
	}
	return m.ID
}

// GetRankList 访问器。
func (m *ArmorGirlRankReq) GetRankList() []int32 {
	if m == nil {
		return nil
	}
	return m.RankList
}

// ArmorGirlRankRsp == ArmorGirlRank_S2C (4015 Rsp)
type ArmorGirlRankRsp struct {
	ErrorCode int32          // field 1
	Info      *ArmorGirlInfo // field 2: 突破后完整对象
	RankList  []int32        // field 3: 真实被消耗的道具 id
}

// UpStarRequest == ARMORGIRLUPSTARREQUEST
type UpStarRequest struct {
	SourceID int32   // field 1: 目标战姬实例 id
	UsedIDs  []int32 // field 2: 作为狗粮的战姬实例 id
}

// UpStarResponse == ARMORGIRLUPSTARRESPONSE
type UpStarResponse struct {
	Info    *ArmorGirlInfo // field 2: 升星后完整对象
	UsedIDs []int32        // field 3: 真实被吞掉（删除）的实例 id
}

// ArmorGirlUpStarBatchReq == ArmorGirlUpStarBatch (4036 Req)
type ArmorGirlUpStarBatchReq struct {
	Requests []*UpStarRequest // field 1
}

// GetRequests 访问器。
func (m *ArmorGirlUpStarBatchReq) GetRequests() []*UpStarRequest {
	if m == nil {
		return nil
	}
	return m.Requests
}

// ArmorGirlUpStarBatchRsp == ArmorGirlUpStarBatch_S2C (4036 Rsp)
type ArmorGirlUpStarBatchRsp struct {
	ErrorCode int32             // field 1
	Response  []*UpStarResponse // field 2
}

// ---- 解码 ----

// UnmarshalArmorGirlAwakeReq 解析 ArmorGirlAwake。
func UnmarshalArmorGirlAwakeReq(data []byte) (*ArmorGirlAwakeReq, error) {
	out := &ArmorGirlAwakeReq{}
	if len(data) == 0 {
		return out, nil
	}
	var m ArmorGirlAwake
	if err := protoUnmarshalPartial.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("ArmorGirlAwake: %w", err)
	}
	out.ID = m.GetId()
	return out, nil
}

// UnmarshalArmorGirlRankReq 解析 ArmorGirlRank。
func UnmarshalArmorGirlRankReq(data []byte) (*ArmorGirlRankReq, error) {
	out := &ArmorGirlRankReq{}
	if len(data) == 0 {
		return out, nil
	}
	var m ArmorGirlRank
	if err := protoUnmarshalPartial.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("ArmorGirlRank: %w", err)
	}
	out.ID = m.GetId()
	out.RankList = m.RankList
	return out, nil
}

// UnmarshalArmorGirlUpStarBatchReq 解析 ArmorGirlUpStarBatch（嵌套 requests）。
func UnmarshalArmorGirlUpStarBatchReq(data []byte) (*ArmorGirlUpStarBatchReq, error) {
	out := &ArmorGirlUpStarBatchReq{}
	if len(data) == 0 {
		return out, nil
	}
	var m ArmorGirlUpStarBatch
	if err := protoUnmarshalPartial.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("ArmorGirlUpStarBatch: %w", err)
	}
	if len(m.Requests) > 0 {
		out.Requests = make([]*UpStarRequest, 0, len(m.Requests))
		for _, req := range m.Requests {
			out.Requests = append(out.Requests, &UpStarRequest{
				SourceID: req.GetSourceId(),
				UsedIDs:  req.UsedId,
			})
		}
	}
	return out, nil
}

// ---- 编码 ----

// MarshalArmorGirlAwakeRsp 编码 4013 回包。
func MarshalArmorGirlAwakeRsp(rsp *ArmorGirlAwakeRsp) ([]byte, error) {
	if rsp == nil {
		return nil, errors.New("nil ArmorGirlAwakeRsp")
	}
	return proto.Marshal(&ArmorGirlAwakeS2C{
		ErrorCode: proto.Int32(rsp.ErrorCode),
		Info:      rsp.Info,
		Id:        proto.Int32(rsp.ID),
	})
}

// MarshalArmorGirlRankRsp 编码 4015 回包。
func MarshalArmorGirlRankRsp(rsp *ArmorGirlRankRsp) ([]byte, error) {
	if rsp == nil {
		return nil, errors.New("nil ArmorGirlRankRsp")
	}
	return proto.Marshal(&ArmorGirlRank_S2C{
		ErrorCode: proto.Int32(rsp.ErrorCode),
		Info:      rsp.Info,
		RankList:  rsp.RankList,
	})
}

// MarshalArmorGirlUpStarBatchRsp 编码 4036 回包（嵌套 response[]）。
func MarshalArmorGirlUpStarBatchRsp(rsp *ArmorGirlUpStarBatchRsp) ([]byte, error) {
	if rsp == nil {
		return nil, errors.New("nil ArmorGirlUpStarBatchRsp")
	}
	var list []*ArmorGirlUpStarResponse
	for _, one := range rsp.Response {
		if one == nil {
			continue
		}
		list = append(list, &ArmorGirlUpStarResponse{
			Info:   one.Info,
			UsedId: one.UsedIDs,
		})
	}
	return proto.Marshal(&ArmorGirlUpStarBatch_S2C{
		ErrorCode: proto.Int32(rsp.ErrorCode),
		Response:  list,
	})
}

// ---- 4002 ArmorGirlUpStar 单体（与 4036 同规则，单条包装） ----

// ArmorGirlUpStarReq == ArmorGirlUpStar (4002 Req)：sourceId=1，usedId=2 rep。
type ArmorGirlUpStarReq struct {
	SourceID int32
	UsedIDs  []int32
}

// ArmorGirlUpStarRsp == ArmorGirlUpStar_s2c (4002 Rsp)：errorCode=1，info=2，usedId=3 rep。
type ArmorGirlUpStarRsp struct {
	ErrorCode int32
	Info      *ArmorGirlInfo
	UsedIDs   []int32
}

// UnmarshalArmorGirlUpStarReq 解析 4002 请求。
func UnmarshalArmorGirlUpStarReq(data []byte) (*ArmorGirlUpStarReq, error) {
	if len(data) == 0 {
		return &ArmorGirlUpStarReq{}, nil
	}
	var m ArmorGirlUpStar
	if err := protoUnmarshalPartial.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("ArmorGirlUpStar: %w", err)
	}
	return &ArmorGirlUpStarReq{
		SourceID: m.GetSourceId(),
		UsedIDs:  m.UsedId,
	}, nil
}

// MarshalArmorGirlUpStarRsp 编码 4002 回包。
func MarshalArmorGirlUpStarRsp(rsp *ArmorGirlUpStarRsp) ([]byte, error) {
	if rsp == nil {
		return nil, errors.New("nil ArmorGirlUpStarRsp")
	}
	return proto.Marshal(&ArmorGirlUpStarS2C{
		ErrorCode: proto.Int32(rsp.ErrorCode),
		Info:      rsp.Info,
		UsedId:    rsp.UsedIDs,
	})
}
