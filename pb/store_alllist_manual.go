package pb

import (
	"errors"

	"google.golang.org/protobuf/encoding/protowire"
)

// StoreAllListReq == StoreAllList (CmdID 3005 Req, empty)
type StoreAllListReq struct{}

// StoreAllListRsp == StoreAllList_S2C (CmdID 3005 Rsp)
//
// 客户端权威 PlayerAndMall.proto:330：errorCode=1 required, store=2 repeated STORE。
// STORE 编解码委托 Msg.pb.go（MsgStore / MsgGoods）与 p0_mall_manual.go:MarshalStore。
type StoreAllListRsp struct {
	ErrorCode int32    // field 1
	Stores    []*Store // field 2 repeated
}

func UnmarshalStoreAllListReq(data []byte) (*StoreAllListReq, error) {
	if _, err := ParseFields(data); err != nil {
		return nil, err
	}
	return &StoreAllListReq{}, nil
}

func MarshalStoreAllListRsp(rsp *StoreAllListRsp) ([]byte, error) {
	if rsp == nil {
		return nil, errors.New("nil StoreAllListRsp")
	}
	b := make([]byte, 0, 64)
	b = appendVarintField(b, 1, rsp.ErrorCode)
	for _, s := range rsp.Stores {
		if s == nil {
			continue
		}
		b = appendMessageField(b, 2, MarshalStore(s))
	}
	return b, nil
}

// UnmarshalStoreAllListRsp 完整回读 errorCode(1) 与 repeated STORE(2)。
func UnmarshalStoreAllListRsp(data []byte) (*StoreAllListRsp, error) {
	rsp := &StoreAllListRsp{}
	for len(data) > 0 {
		num, typ, n := protowire.ConsumeTag(data)
		if n < 0 {
			return nil, protowire.ParseError(n)
		}
		data = data[n:]
		switch {
		case num == 1 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(data)
			if m < 0 {
				return nil, protowire.ParseError(m)
			}
			rsp.ErrorCode = int32(v)
			data = data[m:]
		case num == 2 && typ == protowire.BytesType:
			raw, m := protowire.ConsumeBytes(data)
			if m < 0 {
				return nil, protowire.ParseError(m)
			}
			st, err := unmarshalStore(raw)
			if err != nil {
				return nil, err
			}
			rsp.Stores = append(rsp.Stores, st)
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

func unmarshalStore(data []byte) (*Store, error) {
	var m MsgStore
	if err := protoUnmarshalPartial.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	st := &Store{
		ID:            m.GetId(),
		RefreshTimes:  m.GetRefreshTimes(),
		UnixTs:        m.GetUnixTs(),
		RedPoint:      m.GetRedPoint(),
		StartTime:     m.GetStartTime(),
		EndTime:       m.GetEndTime(),
		BonusRate:     m.GetBonusRate(),
		IsBonus:       m.GetIsBonus() != 0,
		SectionIDPool: m.GetSectionIdPool(),
		DbTimes:       m.GetDbTimes(),
		GoldShowType:  m.GetGoldShowType(),
	}
	for _, g := range m.GetGoodsList() {
		if g == nil {
			continue
		}
		st.GoodsList = append(st.GoodsList, &Goods{
			ID:                g.GetId(),
			Position:          g.GetPosition(),
			BuyNum:            g.GetBuyNum(),
			DisCount:          g.GetDisCount(),
			Time:              g.GetTime(),
			PayMent:           g.GetPayMent(),
			Sort:              g.GetSort(),
			GiftIconHide:      g.GetGiftIconHide() != 0,
			GiftSellStartTime: g.GetGiftSellStartTime(),
			GiftType:          g.GetGiftType(),
			EntryNum:          g.GetEntryNum(),
			GoldenEntryNum:    g.GetGoldenEntryNum(),
			QualityLevel:      g.GetQualityLevel(),
			SuitID:            g.GetSuitId(),
			Star:              g.GetStar(),
		})
	}
	return st, nil
}
