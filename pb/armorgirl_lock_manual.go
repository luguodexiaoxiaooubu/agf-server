// Cmd 4003 ArmorGirlLockOrUnlock 包装，内部委托 ArmorGirlAndEquip.pb.go。
package pb

import (
	"errors"

	"google.golang.org/protobuf/proto"
)

// ArmorGirlLockOrUnlockReq == ArmorGirlLockOrUnlock (CmdID 4003 Req)
type ArmorGirlLockOrUnlockReq struct {
	SourceIDs []int32 // field 1
	Lock      bool    // field 2
	LockSet   bool    // field 2 presence
}

// ArmorGirlLockOrUnlockRsp == ArmorGirlLockOrUnlock_s2c (CmdID 4003 Rsp)
type ArmorGirlLockOrUnlockRsp struct {
	ErrorCode int32   // field 1
	SourceIDs []int32 // field 2
	IsLock    bool    // field 3
}

func MarshalArmorGirlLockOrUnlockReq(req *ArmorGirlLockOrUnlockReq) ([]byte, error) {
	if req == nil {
		return nil, errors.New("nil ArmorGirlLockOrUnlockReq")
	}
	msg := &ArmorGirlLockOrUnlock{
		SourceId: req.SourceIDs,
	}
	if req.LockSet {
		msg.Lock = proto.Bool(req.Lock)
	}
	return proto.Marshal(msg)
}

func UnmarshalArmorGirlLockOrUnlockReq(data []byte) (*ArmorGirlLockOrUnlockReq, error) {
	var m ArmorGirlLockOrUnlock
	if err := proto.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	req := &ArmorGirlLockOrUnlockReq{
		SourceIDs: m.GetSourceId(),
	}
	if m.Lock != nil {
		req.Lock = *m.Lock
		req.LockSet = true
	}
	return req, nil
}

func MarshalArmorGirlLockOrUnlockRsp(rsp *ArmorGirlLockOrUnlockRsp) ([]byte, error) {
	if rsp == nil {
		return nil, errors.New("nil ArmorGirlLockOrUnlockRsp")
	}
	return proto.Marshal(&ArmorGirlLockOrUnlockS2C{
		ErrorCode: proto.Int32(rsp.ErrorCode),
		SourceId:  rsp.SourceIDs,
		IsLock:    proto.Bool(rsp.IsLock),
	})
}

func UnmarshalArmorGirlLockOrUnlockRsp(data []byte) (*ArmorGirlLockOrUnlockRsp, error) {
	var m ArmorGirlLockOrUnlockS2C
	if err := proto.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return &ArmorGirlLockOrUnlockRsp{
		ErrorCode: m.GetErrorCode(),
		SourceIDs: m.GetSourceId(),
		IsLock:    m.GetIsLock(),
	}, nil
}
