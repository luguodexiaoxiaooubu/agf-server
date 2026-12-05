package pb

// 手工编解码：3001 StoreList / 3003 StoreRefresh。
//
// 为什么手写：protoc 生成物里这两条命令的 message 都没生成（STORE / GOODS
// 只被引用、没有 message 声明，见 p0_mall_manual.go 头注释），字段号逐字取自
// client_dump/protos/PlayerAndMall.proto：
//
//	message StoreList { required int32 storeId = 1; }
//	message StoreList_S2C { required int32 errorCode = 1; optional STORE store = 2; }
//	message StoreRefresh { required int32 storeId = 1; }
//	message StoreRefresh_S2C { required int32 errorCode = 1; optional STORE store = 2; }
//
// STORE 的编码复用 p0_mall_manual.go 的 MarshalStore（含 goodsList 字段 4）。

// StoreListReq 是 3001 请求体。
type StoreListReq struct {
	StoreID int32
}

// GetStoreId 兼容客户端命名（proto 字段名 storeId）。
func (m *StoreListReq) GetStoreId() int32 {
	if m == nil {
		return 0
	}
	return m.StoreID
}

// StoreListRsp 是 3001 回包。
type StoreListRsp struct {
	ErrorCode int32
	Store     *Store
}

// StoreRefreshReq 是 3003 请求体。
type StoreRefreshReq struct {
	StoreID int32
}

// GetStoreId 兼容客户端命名。
func (m *StoreRefreshReq) GetStoreId() int32 {
	if m == nil {
		return 0
	}
	return m.StoreID
}

// StoreRefreshRsp 是 3003 回包（结构与 3001 回包同构）。
type StoreRefreshRsp struct {
	ErrorCode int32
	Store     *Store
}

// UnmarshalStoreListReq 解 3001 请求（委托 Activity.pb.go StoreList）。
func UnmarshalStoreListReq(data []byte) (*StoreListReq, error) {
	var m StoreList
	if err := protoUnmarshalPartial.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return &StoreListReq{StoreID: m.GetStoreId()}, nil
}

// UnmarshalStoreRefreshReq 解 3003 请求。
func UnmarshalStoreRefreshReq(data []byte) (*StoreRefreshReq, error) {
	f, err := ParseFields(data)
	if err != nil {
		return nil, err
	}
	return &StoreRefreshReq{StoreID: f.Int32Or(1, 0)}, nil
}

// MarshalStoreListRsp 编 3001 回包。
func MarshalStoreListRsp(m *StoreListRsp) ([]byte, error) {
	b := NewWireBuf(128)
	b.Varint(1, int64(m.ErrorCode))
	if m.Store != nil {
		b.Msg(2, MarshalStore(m.Store))
	}
	return b.Bytes(), nil
}

// MarshalStoreRefreshRsp 编 3003 回包。
func MarshalStoreRefreshRsp(m *StoreRefreshRsp) ([]byte, error) {
	b := NewWireBuf(128)
	b.Varint(1, int64(m.ErrorCode))
	if m.Store != nil {
		b.Msg(2, MarshalStore(m.Store))
	}
	return b.Bytes(), nil
}
