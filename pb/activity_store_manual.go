// 12019 ActivityStoreList / 12010 BuyActGoods / 12027 BuyTicketBossTimes 包装，内部委托 Activity.pb.go。
package pb

import (
	"fmt"

	"google.golang.org/protobuf/proto"
)

// ActivityStoreList 是 12019 请求体。
type ActivityStoreList struct {
	GroupIds []int32
}

// GetGroupIds 取值器。
func (m *ActivityStoreList) GetGroupIds() []int32 {
	if m == nil {
		return nil
	}
	return m.GroupIds
}

// UnmarshalActivityStoreList 解析 12019 请求体。
func UnmarshalActivityStoreList(data []byte) (*ActivityStoreList, error) {
	var m PBActivityStoreList
	if err := proto.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return &ActivityStoreList{GroupIds: m.GetGroupId()}, nil
}

// ActivityStoreListS2C 是 12019 响应体。
type ActivityStoreListS2C struct {
	ErrorCode int32
	Stores    []*Store
}

// MarshalActivityStoreListS2C 编码 12019 响应体。
func MarshalActivityStoreListS2C(m *ActivityStoreListS2C) ([]byte, error) {
	if m == nil {
		return nil, fmt.Errorf("nil ActivityStoreListS2C")
	}
	msg := &ActivityStoreList_S2C{
		ErrorCode: proto.Int32(m.ErrorCode),
	}
	for _, s := range m.Stores {
		if ps := storeToProto(s); ps != nil {
			msg.Store = append(msg.Store, ps)
		}
	}
	return proto.Marshal(msg)
}

// BuyActGoods 是 12010 请求体。
type BuyActGoods struct {
	StoreID  int32
	Position int32 // 0 基
	Num      int32
	GoodID   int32
	GroupID  int32
}

func (m *BuyActGoods) GetStoreId() int32 {
	if m == nil {
		return 0
	}
	return m.StoreID
}
func (m *BuyActGoods) GetPosition() int32 {
	if m == nil {
		return 0
	}
	return m.Position
}
func (m *BuyActGoods) GetNum() int32 {
	if m == nil {
		return 0
	}
	return m.Num
}
func (m *BuyActGoods) GetGoodID() int32 {
	if m == nil {
		return 0
	}
	return m.GoodID
}
func (m *BuyActGoods) GetGroupId() int32 {
	if m == nil {
		return 0
	}
	return m.GroupID
}

// UnmarshalBuyActGoods 解析 12010 请求体。
func UnmarshalBuyActGoods(data []byte) (*BuyActGoods, error) {
	var m PBBuyActGoods
	if err := protoUnmarshalPartial.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return &BuyActGoods{
		StoreID:  m.GetStoreId(),
		Position: m.GetPosition(),
		Num:      m.GetNum(),
		GoodID:   m.GetGoodId(),
		GroupID:  m.GetGroupId(),
	}, nil
}

// BuyActGoodsS2C 是 12010 响应体。
type BuyActGoodsS2C struct {
	ErrorCode int32
	StoreID   int32
	Goods     *Goods
	Num       int32
	Rewards   []*Reward
	HasStore  bool
	HasGoods  bool
	HasNum    bool
}

// MarshalBuyActGoodsS2C 编码 12010 响应体。
func MarshalBuyActGoodsS2C(m *BuyActGoodsS2C) ([]byte, error) {
	if m == nil {
		return nil, fmt.Errorf("nil BuyActGoodsS2C")
	}
	msg := &BuyActGoods_S2C{
		ErrorCode: proto.Int32(m.ErrorCode),
		Rewards:   rewardsToREWARDs(m.Rewards),
	}
	if m.HasStore || m.StoreID != 0 {
		msg.StoreId = proto.Int32(m.StoreID)
	}
	if m.HasGoods && m.Goods != nil {
		msg.Goods = goodsToProto(m.Goods)
	}
	if m.HasNum || m.Num != 0 {
		msg.Num = proto.Int32(m.Num)
	}
	return proto.Marshal(msg)
}

// BuyTicketBossTimes 是 12027 请求体。
type BuyTicketBossTimes struct {
	BuyCount  int32
	Type1     int32
	Type2     int32
	Type3     int32
	SectionId int32
}

func (m *BuyTicketBossTimes) GetBuyCount() int32 {
	if m == nil {
		return 0
	}
	return m.BuyCount
}
func (m *BuyTicketBossTimes) GetType1() int32 {
	if m == nil {
		return 0
	}
	return m.Type1
}
func (m *BuyTicketBossTimes) GetType2() int32 {
	if m == nil {
		return 0
	}
	return m.Type2
}
func (m *BuyTicketBossTimes) GetType3() int32 {
	if m == nil {
		return 0
	}
	return m.Type3
}
func (m *BuyTicketBossTimes) GetSectionId() int32 {
	if m == nil {
		return 0
	}
	return m.SectionId
}

// UnmarshalBuyTicketBossTimes 解析 12027 请求体。
func UnmarshalBuyTicketBossTimes(data []byte) (*BuyTicketBossTimes, error) {
	var m PBBuyTicketBossTimes
	if err := protoUnmarshalPartial.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return &BuyTicketBossTimes{
		BuyCount:  m.GetBuyCount(),
		Type1:     m.GetType1(),
		Type2:     m.GetType2(),
		Type3:     m.GetType3(),
		SectionId: m.GetSectionId(),
	}, nil
}

// BuyTicketBossTimesS2C 是 12027 响应体。
type BuyTicketBossTimesS2C struct {
	ErrorCode   int32
	Type1       int32
	Type2       int32
	Type3       int32
	SectionId   int32
	BattleTimes int32
	BuyTimes    int32
	HasType1    bool
	HasType2    bool
	HasType3    bool
	HasSection  bool
	HasBattle   bool
	HasBuy      bool
}

// MarshalBuyTicketBossTimesS2C 编码 12027 响应体。
func MarshalBuyTicketBossTimesS2C(m *BuyTicketBossTimesS2C) ([]byte, error) {
	if m == nil {
		return nil, fmt.Errorf("nil BuyTicketBossTimesS2C")
	}
	msg := &BuyTicketBossTimes_S2C{
		ErrorCode: proto.Int32(m.ErrorCode),
	}
	if m.HasType1 || m.Type1 != 0 {
		msg.Type1 = proto.Int32(m.Type1)
	}
	if m.HasType2 || m.Type2 != 0 {
		msg.Type2 = proto.Int32(m.Type2)
	}
	if m.HasType3 || m.Type3 != 0 {
		msg.Type3 = proto.Int32(m.Type3)
	}
	if m.HasSection || m.SectionId != 0 {
		msg.SectionId = proto.Int32(m.SectionId)
	}
	if m.HasBattle || m.BattleTimes != 0 {
		msg.BattleTimes = proto.Int32(m.BattleTimes)
	}
	if m.HasBuy || m.BuyTimes != 0 {
		msg.BuyTimes = proto.Int32(m.BuyTimes)
	}
	return proto.Marshal(msg)
}
