// Cmd 11000（Mails / Mails_S2C）与 Cmd 11004（MailPush_S2C）包装，内部委托 Mail.pb.go。
package pb

import (
	"errors"

	"google.golang.org/protobuf/proto"
)

// CmdMailPush CmdID 11004：邮件主动推送。
const CmdMailPush int32 = 11004

// MailParam 邮件动态参数
type MailParam struct {
	Title string // field 1: required string title
	Value string // field 2: required string value
}

// MailInfoItem 单封邮件详细信息
type MailInfoItem struct {
	ID      int32       // field 1: required int32 id
	Type    int32       // field 2: required int32 type (1: system, etc.)
	MailID  int32       // field 3: required int32 mailId (config template id)
	Time    int32       // field 4: optional int32 time
	Params  []MailParam // field 5: repeated Params
	Status  int32       // field 6: required int32 status (0: unread, 1: read, 2: claimed)
	Rewards []*Reward   // field 7: repeated Reward
	Start   int32       // field 8: required int32 start timestamp
	Receive int32       // field 9: optional int32 receive timestamp
}

// MailsRsp == Mails_S2C (CmdID 11000 Rsp)
type MailsRsp struct {
	ErrorCode int32           // field 1: required int32 errorCode
	Mails     []*MailInfoItem // field 2: repeated MailInfo mails
}

// MailPushRsp == MailPush_S2C (CmdID 11004 Push)
type MailPushRsp struct {
	Mails []*MailInfoItem // field 1: repeated MailInfo mails
}

func mailInfoItemToProto(m *MailInfoItem) (*MailInfo, error) {
	if m == nil {
		return nil, errors.New("nil MailInfoItem")
	}
	out := &MailInfo{
		Id:      proto.Int32(m.ID),
		Type:    proto.Int32(m.Type),
		MailId:  proto.Int32(m.MailID),
		Status:  proto.Int32(m.Status),
		Rewards: rewardsToREWARDs(m.Rewards),
		Start:   proto.Int32(m.Start),
	}
	if m.Time > 0 {
		out.Time = proto.Int32(m.Time)
	}
	if len(m.Params) > 0 {
		out.Params = make([]*Params, 0, len(m.Params))
		for _, p := range m.Params {
			out.Params = append(out.Params, &Params{
				Title: proto.String(p.Title),
				Value: proto.String(p.Value),
			})
		}
	}
	if m.Receive > 0 {
		out.Receive = proto.Int32(m.Receive)
	}
	return out, nil
}

func mailInfoItemsToProto(items []*MailInfoItem) ([]*MailInfo, error) {
	if len(items) == 0 {
		return nil, nil
	}
	out := make([]*MailInfo, 0, len(items))
	for _, m := range items {
		pm, err := mailInfoItemToProto(m)
		if err != nil {
			return nil, err
		}
		out = append(out, pm)
	}
	return out, nil
}

// MarshalMailsRsp 编码 Mails_S2C
func MarshalMailsRsp(rsp *MailsRsp) ([]byte, error) {
	if rsp == nil {
		return nil, errors.New("nil MailsRsp")
	}
	mails, err := mailInfoItemsToProto(rsp.Mails)
	if err != nil {
		return nil, err
	}
	return proto.Marshal(&Mails_S2C{
		ErrorCode: proto.Int32(rsp.ErrorCode),
		Mails:     mails,
	})
}

// MarshalMailPushRsp 编码 MailPush_S2C
func MarshalMailPushRsp(push *MailPushRsp) ([]byte, error) {
	if push == nil {
		return nil, errors.New("nil MailPushRsp")
	}
	mails, err := mailInfoItemsToProto(push.Mails)
	if err != nil {
		return nil, err
	}
	return proto.Marshal(&MailPush_S2C{Mails: mails})
}
