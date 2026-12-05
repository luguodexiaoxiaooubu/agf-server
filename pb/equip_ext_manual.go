// 委托生成结构体，来源 Cmd 4011 / 4010 / 4009（ArmorGirlAndEquip.pb.go）。
package pb

import (
	"errors"

	"google.golang.org/protobuf/proto"
)

// ---------------------------------------------------------------------------
// 4011 ArmorGirlEquipLock：批量锁定/解锁装备
// ---------------------------------------------------------------------------

// EquipLockEntry == ArmorGirlAndEquip.proto EQUIPLOCK
type EquipLockEntry struct {
	Equip int32 // field 1
	Lock  int32 // field 2：客户端口径 1=锁定，2=解锁（UIEquipIntensifyCtrl.lua:190-199）
}

// EquipLockReq == ArmorGirlAndEquip.proto ArmorGirlEquipLock
type EquipLockReq struct {
	Equip []*EquipLockEntry // field 1 repeated
}

// EquipLockRsp == ArmorGirlAndEquip.proto ArmorGirlEquipLock_s2c
type EquipLockRsp struct {
	ErrorCode int32    // field 1
	Equip     []*Equip // field 2 repeated：变更后的完整装备
}

// LockAction 把协议的 lock 数值翻译成 "是否置锁"。
//
// 客户端只在 1/2 两个值上分派（UIEquipIntensifyCtrl.lua:190-199），其它值视为非法。
func (e *EquipLockEntry) LockAction() (lock bool, ok bool) {
	if e == nil {
		return false, false
	}
	switch e.Lock {
	case 1:
		return true, true
	case 2:
		return false, true
	default:
		return false, false
	}
}

// MarshalEquipLockReq 编码 4011 请求（供单测与回归比对）。
func MarshalEquipLockReq(req *EquipLockReq) ([]byte, error) {
	if req == nil {
		return nil, errors.New("nil EquipLockReq")
	}
	entries := make([]*EquipLock, 0, len(req.Equip))
	for _, e := range req.Equip {
		if e == nil {
			return nil, errors.New("nil EquipLockEntry")
		}
		entries = append(entries, &EquipLock{
			Equip: proto.Int32(e.Equip),
			Lock:  proto.Int32(e.Lock),
		})
	}
	return proto.Marshal(&ArmorGirlEquipLock{Equip: entries})
}

// UnmarshalEquipLockReq 解码 4011 请求。
func UnmarshalEquipLockReq(data []byte) (*EquipLockReq, error) {
	var m ArmorGirlEquipLock
	if err := protoUnmarshalPartial.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	req := &EquipLockReq{}
	if len(m.Equip) > 0 {
		req.Equip = make([]*EquipLockEntry, 0, len(m.Equip))
		for _, e := range m.Equip {
			req.Equip = append(req.Equip, &EquipLockEntry{
				Equip: e.GetEquip(),
				Lock:  e.GetLock(),
			})
		}
	}
	return req, nil
}

// MarshalEquipLockRsp 编码 4011 回包。
func MarshalEquipLockRsp(rsp *EquipLockRsp) ([]byte, error) {
	if rsp == nil {
		return nil, errors.New("nil EquipLockRsp")
	}
	equips := make([]*Equip, 0, len(rsp.Equip))
	for _, eq := range rsp.Equip {
		if eq != nil {
			equips = append(equips, eq)
		}
	}
	return proto.Marshal(&ArmorGirlEquipLockS2C{
		ErrorCode: proto.Int32(rsp.ErrorCode),
		Equip:     equips,
	})
}

// UnmarshalEquipLockRsp 解码 4011 回包（供单测核对）。
func UnmarshalEquipLockRsp(data []byte) (*EquipLockRsp, error) {
	var m ArmorGirlEquipLockS2C
	if err := protoUnmarshalPartial.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return &EquipLockRsp{
		ErrorCode: m.GetErrorCode(),
		Equip:     m.Equip,
	}, nil
}

// ---------------------------------------------------------------------------
// 4010 ArmorGirlEquipSale：出售装备换金币 + 回收材料
// ---------------------------------------------------------------------------

// EquipSaleReq == ArmorGirlAndEquip.proto ArmorGirlEquipSale
type EquipSaleReq struct {
	Equip []int32 // field 1 repeated：待出售的装备实例 id
}

// EquipSaleRsp == ArmorGirlAndEquip.proto ArmorGirlEquipSale_s2c
type EquipSaleRsp struct {
	ErrorCode int32     // field 1
	Reward    []*Reward // field 2 repeated：出售所得（金币 + 回收材料）
	Equip     []int32   // field 3 repeated：已删除的装备实例 id
}

// MarshalEquipSaleReq 编码 4010 请求（供单测）。
func MarshalEquipSaleReq(req *EquipSaleReq) ([]byte, error) {
	if req == nil {
		return nil, errors.New("nil EquipSaleReq")
	}
	return proto.Marshal(&ArmorGirlEquipSale{Equip: req.Equip})
}

// UnmarshalEquipSaleReq 解码 4010 请求（兼容 packed 与 unpacked）。
func UnmarshalEquipSaleReq(data []byte) (*EquipSaleReq, error) {
	var m ArmorGirlEquipSale
	if err := protoUnmarshalPartial.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return &EquipSaleReq{Equip: m.Equip}, nil
}

// MarshalEquipSaleRsp 编码 4010 回包。
func MarshalEquipSaleRsp(rsp *EquipSaleRsp) ([]byte, error) {
	if rsp == nil {
		return nil, errors.New("nil EquipSaleRsp")
	}
	return proto.Marshal(&ArmorGirlEquipSaleS2C{
		ErrorCode: proto.Int32(rsp.ErrorCode),
		Reward:    rewardsToREWARDs(rsp.Reward),
		Equip:     rsp.Equip,
	})
}

// UnmarshalEquipSaleRsp 解码 4010 回包（供单测核对）。
func UnmarshalEquipSaleRsp(data []byte) (*EquipSaleRsp, error) {
	var m ArmorGirlEquipSaleS2C
	if err := protoUnmarshalPartial.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	var rewards []*Reward
	if len(m.Reward) > 0 {
		rewards = make([]*Reward, 0, len(m.Reward))
		for _, rw := range m.Reward {
			rewards = append(rewards, rewardFromREWARD(rw))
		}
	}
	return &EquipSaleRsp{
		ErrorCode: m.GetErrorCode(),
		Reward:    rewards,
		Equip:     m.Equip,
	}, nil
}

// ---------------------------------------------------------------------------
// 4009 ArmorGirlEquipRecast：重铸装备主属性/副词条（仅支持重铸，4041 重构独立）
// ---------------------------------------------------------------------------

// EquipRecastReq == ArmorGirlAndEquip.proto ArmorGirlEquipRecast
type EquipRecastReq struct {
	Equip int32 // field 1
}

// EquipRecastRsp == ArmorGirlAndEquip.proto ArmorGirlEquipRecast_s2c
type EquipRecastRsp struct {
	ErrorCode int32  // field 1
	Equip     *Equip // field 2
}

// MarshalEquipRecastReq 编码 4009 请求（供单测）。
func MarshalEquipRecastReq(req *EquipRecastReq) ([]byte, error) {
	if req == nil {
		return nil, errors.New("nil EquipRecastReq")
	}
	return proto.Marshal(&ArmorGirlEquipRecast{Equip: proto.Int32(req.Equip)})
}

// UnmarshalEquipRecastReq 解码 4009 请求。
func UnmarshalEquipRecastReq(data []byte) (*EquipRecastReq, error) {
	var m ArmorGirlEquipRecast
	if err := protoUnmarshalPartial.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return &EquipRecastReq{Equip: m.GetEquip()}, nil
}

// MarshalEquipRecastRsp 编码 4009 回包。
func MarshalEquipRecastRsp(rsp *EquipRecastRsp) ([]byte, error) {
	if rsp == nil {
		return nil, errors.New("nil EquipRecastRsp")
	}
	return proto.Marshal(&ArmorGirlEquipRecastS2C{
		ErrorCode: proto.Int32(rsp.ErrorCode),
		Equip:     rsp.Equip,
	})
}

// UnmarshalEquipRecastRsp 解码 4009 回包（供单测核对）。
func UnmarshalEquipRecastRsp(data []byte) (*EquipRecastRsp, error) {
	var m ArmorGirlEquipRecastS2C
	if err := protoUnmarshalPartial.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return &EquipRecastRsp{
		ErrorCode: m.GetErrorCode(),
		Equip:     m.Equip,
	}, nil
}
