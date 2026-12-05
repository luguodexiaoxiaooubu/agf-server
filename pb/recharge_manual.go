// Cmd 10116（EndRecharge / EndRecharge_S2C）包装，内部委托 PlayerAndMall.pb.go。
package pb

import (
	"google.golang.org/protobuf/proto"
)

// EndRechargeReq 对应客户端 EndRecharge（只有一个必填订单号）。
type EndRechargeReq struct {
	OutTradeNo string
}

// UnmarshalEndRechargeReq 解析 10116 请求体：只取 field 1（string outTradeNo），
// 其余字段（未来扩展）一律忽略，不报错。
func UnmarshalEndRechargeReq(body []byte) (*EndRechargeReq, error) {
	var m EndRecharge
	if err := protoUnmarshalPartial.Unmarshal(body, &m); err != nil {
		return nil, err
	}
	return &EndRechargeReq{OutTradeNo: m.GetOutTradeNo()}, nil
}

// MarshalEndRechargeS2C 编码 10116 回包。
//
// info 是**已编码好的** PlayerChangeInfo_S2C 载荷（pb.MarshalPlayerChangeInfo 的输出），
// 由调用方决定内容；即使没有任何变化也要传一个非 nil 的空包。
func MarshalEndRechargeS2C(errorCode int32, outTradeNo string, status int32, rewards []*Reward, info []byte) ([]byte, error) {
	msg := &EndRecharge_S2C{
		ErrorCode: proto.Int32(errorCode),
		Status:    proto.Int32(status),
		Rewards:   rewardsToREWARDs(rewards),
	}
	if outTradeNo != "" {
		msg.OutTradeNo = proto.String(outTradeNo)
	}
	if info != nil {
		pci := &PlayerChangeInfo_S2C{}
		if err := protoUnmarshalPartial.Unmarshal(info, pci); err == nil {
			msg.Info = pci
		}
	}
	return proto.Marshal(msg)
}
