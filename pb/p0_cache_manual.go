// 手工编解码，来源 Cmd 10031（GetPlayerCache / GetPlayerCache_S2C）
//
// 对应 client_dump/protos/PlayerAndMall.proto:621-636:
//
//	message GetPlayerCache { required int32 uid = 1; }
//	message ArmorGirlSmaple {            // 客户端拼写就是 Smaple，勿改
//	    required int32 tableId = 1;
//	    required int32 level = 2;
//	    required int32 star = 3;
//	    required int32 awake = 4;
//	}
//	message GetPlayerCache_S2C {
//	    required int32 errorCode = 1;
//	    repeated ARMORGIRLSMAPLE girls = 2;
//	}
package pb

import (
	"errors"
	"fmt"
)

// ArmorGirlSmaple 战姬缓存条目（客户端拼写 Smaple 保持原样）。
type ArmorGirlSmaple struct {
	TableID int32 // field 1: required int32 tableId
	Level   int32 // field 2: required int32 level
	Star    int32 // field 3: required int32 star
	Awake   int32 // field 4: required int32 awake
}

// GetPlayerCacheReq == GetPlayerCache (CmdID 10031 Req)
type GetPlayerCacheReq struct {
	UID int32 // field 1: required int32 uid
}

// GetUID 兼容 protoc 风格访问器。
func (m *GetPlayerCacheReq) GetUID() int32 {
	if m == nil {
		return 0
	}
	return m.UID
}

// GetPlayerCacheRsp == GetPlayerCache_S2C (CmdID 10031 Rsp)
//
// 客户端主回调 DataManager.OnGetPlayCacheCallBack 只判 errorCode，但 9 处
// UI 级回调直接读 girls 渲染对方阵容，因此 girls 必须真实填充。
type GetPlayerCacheRsp struct {
	ErrorCode int32              // field 1: required int32 errorCode
	Girls     []*ArmorGirlSmaple // field 2: repeated ArmorGirlSmaple girls
}

// UnmarshalGetPlayerCacheReq 解析 GetPlayerCache
func UnmarshalGetPlayerCacheReq(data []byte) (*GetPlayerCacheReq, error) {
	out := &GetPlayerCacheReq{}
	if len(data) == 0 {
		return out, nil
	}
	f, err := ParseFields(data)
	if err != nil {
		return nil, fmt.Errorf("GetPlayerCache: %w", err)
	}
	out.UID = f.Int32(1)
	return out, nil
}

// MarshalGetPlayerCacheRsp 编码 GetPlayerCache_S2C
func MarshalGetPlayerCacheRsp(rsp *GetPlayerCacheRsp) ([]byte, error) {
	if rsp == nil {
		return nil, errors.New("nil GetPlayerCacheRsp")
	}
	b := NewWireBuf(64 + 16*len(rsp.Girls))
	b.Varint(1, int64(rsp.ErrorCode))
	for _, g := range rsp.Girls {
		if g == nil {
			continue
		}
		sub := NewWireBuf(16)
		sub.Varint(1, int64(g.TableID))
		sub.Varint(2, int64(g.Level))
		sub.Varint(3, int64(g.Star))
		sub.Varint(4, int64(g.Awake))
		b.Msg(2, sub.Bytes())
	}
	return b.Bytes(), nil
}
