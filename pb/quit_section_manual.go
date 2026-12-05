// 手工编解码，来源 Cmd 6008（QuitSection / QuitSection_S2C），勿用 protoc 覆盖
//
// 对应 client_dump/protos/ChatAndBattle.proto:265-270：
//
//	message QuitSection { }                                    // Req：客户端发空 body
//	message QuitSection_S2C { required int32 errorCode = 1; }  // Rsp
//
// 沿用 set_option_manual.go 的同款风格（服务端无 protoc，手写编解码），
// 复用本包 equip_intensify_manual.go:71 的 appendVarintField。
package pb

import (
	"errors"
	"fmt"

	"google.golang.org/protobuf/encoding/protowire"
)

// Cmd_QuitSection 是 CmdID 6008：战斗中从系统菜单「撤退」退出地图。
//
// 命名沿用 constants.go 的 Cmd_* 别名风格（pb.Cmd_FightStart 等同款）。
// 类型必须是 CmdEnum：tcp_server.go 的 `switch pkt.MsgID` 以 pb.CmdEnum 为分支值，
// 直接用无类型整数常量会编译失败（mismatched types int32 and pb.CmdEnum）。
const Cmd_QuitSection CmdEnum = CmdEnum_CmdEnum_QuitSection // 6008

// QuitSectionReq == QuitSection（协议体无字段）。
type QuitSectionReq struct{}

// QuitSectionRsp == QuitSection_S2C。
type QuitSectionRsp struct {
	ErrorCode int32 // field 1: errorCode（pb.Err_Success = 9）
}

// GetErrorCode 与 protoc 生成物的同形访问器（nil 安全），便于调用侧统一写法。
func (r *QuitSectionRsp) GetErrorCode() int32 {
	if r == nil {
		return 0
	}
	return r.ErrorCode
}

// UnmarshalQuitSectionReq 解码 Req。客户端下发的是空 body，未知字段一律跳过。
//
// 虽然当前没有字段，仍然保留解析而不是直接丢包：客户端若在后续版本追加字段，
// 服务端不会因为「不认识 tag」而崩，行为仍是「受理退出」。
func UnmarshalQuitSectionReq(data []byte) (*QuitSectionReq, error) {
	for len(data) > 0 {
		num, typ, n := protowire.ConsumeTag(data)
		if n < 0 {
			return nil, protowire.ParseError(n)
		}
		data = data[n:]
		m := protowire.ConsumeFieldValue(num, typ, data)
		if m < 0 {
			return nil, protowire.ParseError(m)
		}
		data = data[m:]
	}
	return &QuitSectionReq{}, nil
}

// MarshalQuitSectionRsp 编码 Rsp: field 1 errorCode。
func MarshalQuitSectionRsp(rsp *QuitSectionRsp) ([]byte, error) {
	if rsp == nil {
		return nil, errors.New("nil QuitSectionRsp")
	}
	b := make([]byte, 0, 8)
	b = appendVarintField(b, 1, rsp.ErrorCode)
	return b, nil
}

// UnmarshalQuitSectionRsp 解码 Rsp（守护测试断言 errorCode 用）。
func UnmarshalQuitSectionRsp(data []byte) (*QuitSectionRsp, error) {
	rsp := &QuitSectionRsp{}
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
