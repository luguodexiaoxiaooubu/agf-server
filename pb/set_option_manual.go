// 手工编解码，来源 Cmd 10019（SetOption / SetOption_S2C），勿用 protoc 覆盖
//
// 对应 client_dump/protos/PlayerAndMall.proto:
//
//	message SetOption { repeated Option option = 1; }
//	message SetOption_S2C { required int32 errorCode = 1; }
//
// 复用 PlayerAndMall.pb.go 已生成的 Option 结构体。
package pb

import (
	"errors"
	"fmt"

	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
)

// SetOptionReq == SetOption (CmdID 10019 Req)
type SetOptionReq struct {
	Options []*Option // field 1: repeated Option
}

// SetOptionRsp == SetOption_S2C (CmdID 10019 Rsp)
type SetOptionRsp struct {
	ErrorCode int32 // field 1: ErrorCode (ErrorEnum_Success = 9)
}

// MarshalSetOptionReq 编码 Req: field 1 repeated Option (message)。
func MarshalSetOptionReq(req *SetOptionReq) ([]byte, error) {
	if req == nil {
		return nil, errors.New("nil SetOptionReq")
	}
	b := make([]byte, 0, 32)
	for _, opt := range req.Options {
		if opt != nil {
			raw, err := proto.Marshal(opt)
			if err != nil {
				return nil, fmt.Errorf("marshal Option: %w", err)
			}
			b = appendMessageField(b, 1, raw)
		}
	}
	return b, nil
}

// UnmarshalSetOptionReq 解码 Req。
func UnmarshalSetOptionReq(data []byte) (*SetOptionReq, error) {
	req := &SetOptionReq{}
	for len(data) > 0 {
		num, typ, n := protowire.ConsumeTag(data)
		if n < 0 {
			return nil, protowire.ParseError(n)
		}
		data = data[n:]
		switch num {
		case 1:
			if typ != protowire.BytesType {
				return nil, fmt.Errorf("field 1 (option): unexpected wire type %d", typ)
			}
			raw, m := protowire.ConsumeBytes(data)
			if m < 0 {
				return nil, protowire.ParseError(m)
			}
			opt := &Option{}
			if err := proto.Unmarshal(raw, opt); err != nil {
				return nil, fmt.Errorf("unmarshal Option: %w", err)
			}
			req.Options = append(req.Options, opt)
			data = data[m:]
		default:
			m := protowire.ConsumeFieldValue(num, typ, data)
			if m < 0 {
				return nil, protowire.ParseError(m)
			}
			data = data[m:]
		}
	}
	return req, nil
}

// MarshalSetOptionRsp 编码 Rsp: field 1 errorCode。
func MarshalSetOptionRsp(rsp *SetOptionRsp) ([]byte, error) {
	if rsp == nil {
		return nil, errors.New("nil SetOptionRsp")
	}
	b := make([]byte, 0, 8)
	b = appendVarintField(b, 1, rsp.ErrorCode)
	return b, nil
}

// UnmarshalSetOptionRsp 解码 Rsp。
func UnmarshalSetOptionRsp(data []byte) (*SetOptionRsp, error) {
	rsp := &SetOptionRsp{}
	for len(data) > 0 {
		num, typ, n := protowire.ConsumeTag(data)
		if n < 0 {
			return nil, protowire.ParseError(n)
		}
		data = data[n:]
		switch num {
		case 1:
			if typ != protowire.VarintType {
				return nil, fmt.Errorf("field 1 (errorCode): unexpected wire type %d", typ)
			}
			v, m := protowire.ConsumeVarint(data)
			if m < 0 {
				return nil, protowire.ParseError(m)
			}
			rsp.ErrorCode = int32(v)
			data = data[m:]
		default:
			m := protowire.ConsumeFieldValue(num, typ, data)
			if m < 0 {
				return nil, protowire.ParseError(m)
			}
			data = data[m:]
		}
	}
	return rsp, nil
}
