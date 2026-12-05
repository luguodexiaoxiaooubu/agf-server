// 手工编解码，来源 Cmd 10017（GetHandbook / GetHandbook_S2C）、
// Cmd 10018（GetHandbookPush → GetHandbook_S2C_Push）与 Cmd 10121（UnlockHandbook /
// UnlockHandbook_S2C）。
//
// 对应 client_dump/protos/PlayerAndMall.proto:680-694 与 Msg.proto:410：
//
//	message UnlockHandbook { repeated int32 handbookId = 1; }
//	message UnlockHandbook_S2C { optional int32 errorCode = 1; }
//	message GetHandbook_S2C {
//	    optional int32 errorCode = 1;
//	    repeated HANDBOOKGROUP handbook = 2;
//	}
//	message GetHandbook_S2C_Push { repeated HANDBOOKGROUP handbook = 1; }
//	message HandbookGroup { optional int32 id = 1; optional int32 time = 2; }
//
// ⚠ 客户端注册表里 **10017 没有回调**，只有 10018 GetHandbookPush →
// DataManager.OnGetHandbookPush → HandbookDataManager.UpdateData。因此 10017
// 的回包体必须与 10018 推送体同源同构（同一份组装逻辑）。
package pb

import (
	"errors"
	"fmt"
)

// CmdHandbookPush CmdID 10018：图鉴推送（10017 的真实消费入口）。
const CmdHandbookPush int32 = 10018

// GetHandbookRsp == GetHandbook_S2C (CmdID 10017 Rsp)
type GetHandbookRsp struct {
	ErrorCode int32            // field 1: optional int32 errorCode
	Handbook  []*HandbookGroup // field 2: repeated HANDBOOKGROUP handbook
}

// UnlockHandbookReq == UnlockHandbook (CmdID 10121 Req)
type UnlockHandbookReq struct {
	HandbookIDs []int32 // field 1: repeated int32 handbookId
}

// GetHandbookId 兼容 protoc 风格访问器（proto 字段名 handbookId）。
func (m *UnlockHandbookReq) GetHandbookId() []int32 {
	if m == nil {
		return nil
	}
	return m.HandbookIDs
}

// UnlockHandbookRsp == UnlockHandbook_S2C (CmdID 10121 Rsp)，只有错误码。
type UnlockHandbookRsp struct {
	ErrorCode int32 // field 1: optional int32 errorCode
}

// UnmarshalUnlockHandbookReq 解析 UnlockHandbook
func UnmarshalUnlockHandbookReq(data []byte) (*UnlockHandbookReq, error) {
	out := &UnlockHandbookReq{}
	if len(data) == 0 {
		return out, nil
	}
	f, err := ParseFields(data)
	if err != nil {
		return nil, fmt.Errorf("UnlockHandbook: %w", err)
	}
	out.HandbookIDs = f.Int32s(1)
	return out, nil
}

// marshalHandbookGroups 编码 repeated HANDBOOKGROUP（field num 由调用方指定：
// 10017 回包是 2，10018 推送是 1）。
func marshalHandbookGroups(b *WireBuf, num int32, groups []*HandbookGroup) error {
	for _, g := range groups {
		if g == nil {
			continue
		}
		sub := NewWireBuf(16)
		sub.Varint(1, int64(g.GetId()))
		if g.GetTime() != 0 {
			sub.Varint(2, int64(g.GetTime()))
		}
		b.Msg(num, sub.Bytes())
	}
	return nil
}

// MarshalGetHandbookRsp 编码 10017 回包（GetHandbook_S2C）。
func MarshalGetHandbookRsp(rsp *GetHandbookRsp) ([]byte, error) {
	if rsp == nil {
		return nil, errors.New("nil GetHandbookRsp")
	}
	b := NewWireBuf(64 + 8*len(rsp.Handbook))
	b.Varint(1, int64(rsp.ErrorCode))
	if err := marshalHandbookGroups(b, 2, rsp.Handbook); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// MarshalHandbookPush 编码 10018 推送体（GetHandbook_S2C_Push，field 1）。
func MarshalHandbookPush(groups []*HandbookGroup) ([]byte, error) {
	b := NewWireBuf(64 + 8*len(groups))
	if err := marshalHandbookGroups(b, 1, groups); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// MarshalUnlockHandbookRsp 编码 10121 回包（UnlockHandbook_S2C）。
func MarshalUnlockHandbookRsp(rsp *UnlockHandbookRsp) ([]byte, error) {
	if rsp == nil {
		return nil, errors.New("nil UnlockHandbookRsp")
	}
	b := NewWireBuf(8)
	b.Varint(1, int64(rsp.ErrorCode))
	return b.Bytes(), nil
}
