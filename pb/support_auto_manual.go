// 手工编解码，来源 Cmd 6031（SetSupportAuto / SetSupportAuto_S2C），勿用 protoc 覆盖
//
// 对应 client_dump/protos/ChatAndBattle.proto:
//
//	message SetSupportAuto { required int32 supportType = 1; required int32 supportEnergy = 2; }
//	message SetSupportAuto_S2C { required int32 supportType = 1; required int32 supportEnergy = 2; }
//
// 客户端 fire-and-forget（t75 §1.2）：无回调注册，S2C 零读取。服务端回
// errorCode 习惯位 + 回显存档值即可（客户端忽略）。
//
// 注意：回包用 SetSupportAuto_S2C 的 supportType/supportEnergy 回显，
// 不复用 errorCode 字段（该 S2C 无 errorCode 字段）。
package pb

import (
	"errors"
	"fmt"

	"google.golang.org/protobuf/encoding/protowire"
)

// SetSupportAutoReq == SetSupportAuto (CmdID 6031 Req)
type SetSupportAutoReq struct {
	SupportType   int32 // field 1: 0=关闭/1=火力/2=浮空/3=设备
	SupportEnergy int32 // field 2: 0=永不/1=达标即放/2=满能量才放
}

// SetSupportAutoRsp == SetSupportAuto_S2C (CmdID 6031 Rsp)
type SetSupportAutoRsp struct {
	SupportType   int32 // field 1: 存档回显
	SupportEnergy int32 // field 2: 存档回显
}

// MarshalSetSupportAutoReq 编码 Req。
func MarshalSetSupportAutoReq(req *SetSupportAutoReq) ([]byte, error) {
	if req == nil {
		return nil, errors.New("nil SetSupportAutoReq")
	}
	b := make([]byte, 0, 8)
	b = protowire.AppendTag(b, 1, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(uint32(req.SupportType)))
	b = protowire.AppendTag(b, 2, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(uint32(req.SupportEnergy)))
	return b, nil
}

// UnmarshalSetSupportAutoReq 解码 Req。
func UnmarshalSetSupportAutoReq(data []byte) (*SetSupportAutoReq, error) {
	req := &SetSupportAutoReq{}
	for len(data) > 0 {
		num, typ, n := protowire.ConsumeTag(data)
		if n < 0 {
			return nil, protowire.ParseError(n)
		}
		data = data[n:]
		if typ != protowire.VarintType {
			m := protowire.ConsumeFieldValue(num, typ, data)
			if m < 0 {
				return nil, protowire.ParseError(m)
			}
			data = data[m:]
			continue
		}
		v, m := protowire.ConsumeVarint(data)
		if m < 0 {
			return nil, protowire.ParseError(m)
		}
		data = data[m:]
		switch num {
		case 1:
			req.SupportType = int32(v)
		case 2:
			req.SupportEnergy = int32(v)
		default:
			return nil, fmt.Errorf("SetSupportAutoReq: unknown field %d", num)
		}
	}
	return req, nil
}

// MarshalSetSupportAutoRsp 编码 Rsp（存档值回显）。
func MarshalSetSupportAutoRsp(rsp *SetSupportAutoRsp) ([]byte, error) {
	if rsp == nil {
		return nil, errors.New("nil SetSupportAutoRsp")
	}
	b := make([]byte, 0, 8)
	b = protowire.AppendTag(b, 1, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(uint32(rsp.SupportType)))
	b = protowire.AppendTag(b, 2, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(uint32(rsp.SupportEnergy)))
	return b, nil
}

// UnmarshalSetSupportAutoRsp 解码 Rsp（测试断言用）。
func UnmarshalSetSupportAutoRsp(data []byte) (*SetSupportAutoRsp, error) {
	rsp := &SetSupportAutoRsp{}
	for len(data) > 0 {
		num, typ, n := protowire.ConsumeTag(data)
		if n < 0 {
			return nil, protowire.ParseError(n)
		}
		data = data[n:]
		if typ != protowire.VarintType {
			return nil, fmt.Errorf("SetSupportAutoRsp field %d: unexpected wire type %d", num, typ)
		}
		v, m := protowire.ConsumeVarint(data)
		if m < 0 {
			return nil, protowire.ParseError(m)
		}
		data = data[m:]
		switch num {
		case 1:
			rsp.SupportType = int32(v)
		case 2:
			rsp.SupportEnergy = int32(v)
		default:
			return nil, fmt.Errorf("SetSupportAutoRsp: unknown field %d", num)
		}
	}
	return rsp, nil
}
