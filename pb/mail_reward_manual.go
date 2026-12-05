// Cmd 11002（MailGetReward / MailGetReward_S2C）与 Cmd 11006（DeleteMail / DeleteMail_S2C）包装，内部委托 Mail.pb.go。
package pb

import (
	"errors"
	"fmt"

	"google.golang.org/protobuf/proto"
)

// MailGetRewardReq == MailGetReward (CmdID 11002 Req)
type MailGetRewardReq struct {
	MailIDs []int32 // field 1: repeated int32 mailId
}

// GetMailId 兼容 protoc 风格访问器命名（proto 字段是 mailId）。
func (m *MailGetRewardReq) GetMailId() []int32 {
	if m == nil {
		return nil
	}
	return m.MailIDs
}

// MailGetRewardRsp == MailGetReward_S2C (CmdID 11002 Rsp)
//
// 客户端 OnGetMailRewardCallBack 只读 mailIds（逐个置 status=1）与错误码；
// rewards 不读，但服务端必须照常填 —— 邮件附件展示依赖它。
type MailGetRewardRsp struct {
	ErrorCode  int32     // field 1: required int32 errorCode
	MailIDs    []int32   // field 2: repeated int32 mailIds
	Rewards    []*Reward // field 3: repeated REWARD rewards
	IsFirst    bool      // field 4: optional bool isFirst
	HasIsFirst bool      // field 4 是否出现（编码时用）
}

// DeleteMailReq == DeleteMail (CmdID 11006 Req)，空消息。
type DeleteMailReq struct{}

// DeleteMailRsp == DeleteMail_S2C (CmdID 11006 Rsp)
type DeleteMailRsp struct {
	ErrorCode int32   // field 1: required int32 errorCode
	MailIDs   []int32 // field 2: repeated int32 mailIds
}

// UnmarshalMailGetRewardReq 解析 MailGetReward
func UnmarshalMailGetRewardReq(data []byte) (*MailGetRewardReq, error) {
	out := &MailGetRewardReq{}
	if len(data) == 0 {
		return out, nil
	}
	var m MailGetReward
	if err := proto.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("MailGetReward: %w", err)
	}
	out.MailIDs = m.GetMailId()
	return out, nil
}

// MarshalMailGetRewardRsp 编码 MailGetReward_S2C
func MarshalMailGetRewardRsp(rsp *MailGetRewardRsp) ([]byte, error) {
	if rsp == nil {
		return nil, errors.New("nil MailGetRewardRsp")
	}
	msg := &MailGetReward_S2C{
		ErrorCode: proto.Int32(rsp.ErrorCode),
		MailIds:   rsp.MailIDs,
		Rewards:   rewardsToREWARDs(rsp.Rewards),
	}
	if rsp.HasIsFirst || rsp.IsFirst {
		msg.IsFirst = proto.Bool(rsp.IsFirst)
	}
	return proto.Marshal(msg)
}

// UnmarshalDeleteMailReq 解析 DeleteMail（空包，允许零字节）
func UnmarshalDeleteMailReq(data []byte) (*DeleteMailReq, error) {
	if len(data) == 0 {
		return &DeleteMailReq{}, nil
	}
	var m DeleteMail
	if err := proto.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("DeleteMail: %w", err)
	}
	return &DeleteMailReq{}, nil
}

// MarshalDeleteMailRsp 编码 DeleteMail_S2C
func MarshalDeleteMailRsp(rsp *DeleteMailRsp) ([]byte, error) {
	if rsp == nil {
		return nil, errors.New("nil DeleteMailRsp")
	}
	return proto.Marshal(&DeleteMail_S2C{
		ErrorCode: proto.Int32(rsp.ErrorCode),
		MailIds:   rsp.MailIDs,
	})
}
