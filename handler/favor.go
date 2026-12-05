package handler

import (
	"errors"
	"fmt"
	"log"
	"sort"

	"google.golang.org/protobuf/proto"

	"server/config"
	"server/game"
	"server/model"
	"server/pb"
	"server/storage"
)

const (
	favorErrSuccess      = int32(pb.ErrorEnum_ErrorEnum_Success)
	favorErrSys          = int32(pb.ErrorEnum_ErrorEnum_SysError)
	favorErrAGNull       = int32(pb.ErrorEnum_ErrorEnum_ArmorGirlIsNull)
	favorErrLackMaterial = int32(pb.ErrorEnum_ErrorEnum_ArmorGirlLackOfMaterial)
)

// AddArmorGirlHeartReq corresponds to CmdID 4032 request (AddArmorGirlHeart).
type AddArmorGirlHeartReq struct {
	ID          int32
	Num         int32
	ArmorGirlID int32
	Type        int32 // 1: AG, 2: Support
}

// AddArmorGirlHeartRsp corresponds to CmdID 4032 response (AddArmorGirlHeart_S2C).
// 原始协议（ArmorGirlAndEquip.proto:330-336）：1:errorCode 2:info 3:item 4:levelUp 5:support 6:type。
// levelUp 在原始协议为 int32（0/1），Go 用 bool 承载（线上均为 varint，兼容严格解码），只修复字段号，不改类型以保持兼容。
type AddArmorGirlHeartRsp struct {
	ErrorCode int32
	Info      []byte // raw ArmorGirlInfo bytes (type=1)
	Item      []byte // raw Reward bytes
	LevelUp   bool   // 4:levelUp
	Support   []byte // raw SupportGirl bytes (type=2)
	Type      int32  // 6:type
}

// ArmorGirlHeartItem represents an element in ArmorGirlHeart_S2C_Push (CmdID 4017).
type ArmorGirlHeartItem struct {
	ID      int32
	Value   int32
	LevelUp bool
}

// ArmorGirlHeartPush corresponds to CmdID 4017 push (ArmorGirlHeart_S2C_Push).
type ArmorGirlHeartPush struct {
	ArmorGirlHeart   []*ArmorGirlHeartItem
	SupportGirlHeart []*ArmorGirlHeartItem
}

// UnlockFavorReq corresponds to CmdID 4063 request (UnlcokFavor).
type UnlockFavorReq struct {
	ID int32
}

// UnlockFavorRsp corresponds to CmdID 4063 response (UnlcokFavor_S2C).
type UnlockFavorRsp struct {
	ErrorCode int32
	ArmorGirl []byte // raw ArmorGirlInfo bytes
}

// FavorRemouldReq corresponds to CmdID 4064 request (FavorRemould).
type FavorRemouldReq struct {
	ID   int32
	Type int32
}

// FavorRemouldRsp corresponds to CmdID 4064 response (FavorRemould_S2C).
type FavorRemouldRsp struct {
	ErrorCode int32
	ID        int32
	Type      int32
	FavorProp []*model.FavorProp
}

// FavorRemouldSelectReq corresponds to CmdID 4065 request (FavorRemouldSelect).
type FavorRemouldSelectReq struct {
	ID    int32
	Index int32
}

// FavorRemouldSelectRsp corresponds to CmdID 4065 response (FavorRemouldSelect_S2C).
type FavorRemouldSelectRsp struct {
	ErrorCode int32
	Index     int32
	ArmorGirl []byte // raw ArmorGirlInfo bytes
}

// LockFavorRemouldReq corresponds to CmdID 4066 request (LockFavorRemould).
type LockFavorRemouldReq struct {
	ID      int32
	TableID int32
	IsLock  bool
}

// LockFavorRemouldRsp corresponds to CmdID 4066 response (LockFavorRemould_S2C).
type LockFavorRemouldRsp struct {
	ErrorCode int32
	ID        int32
	TableID   int32
	IsLock    bool
}

// EncodeAddArmorGirlHeartReq encodes AddArmorGirlHeartReq into wire bytes.
func EncodeAddArmorGirlHeartReq(req *AddArmorGirlHeartReq) []byte {
	if req == nil {
		return nil
	}
	buf := pb.NewWireBuf(32)
	buf.Varint(1, int64(req.ID))
	buf.Varint(2, int64(req.Num))
	buf.Varint(3, int64(req.ArmorGirlID))
	buf.Varint(4, int64(req.Type))
	return buf.Bytes()
}

// DecodeAddArmorGirlHeartReq decodes wire bytes into AddArmorGirlHeartReq.
func DecodeAddArmorGirlHeartReq(data []byte) (*AddArmorGirlHeartReq, error) {
	fields, err := pb.ParseFields(data)
	if err != nil {
		return nil, err
	}
	return &AddArmorGirlHeartReq{
		ID:          fields.Int32(1),
		Num:         fields.Int32(2),
		ArmorGirlID: fields.Int32(3),
		Type:        fields.Int32(4),
	}, nil
}

// DecodeAddArmorGirlHeartRsp decodes wire bytes into AddArmorGirlHeartRsp.
func DecodeAddArmorGirlHeartRsp(data []byte) (*AddArmorGirlHeartRsp, error) {
	fields, err := pb.ParseFields(data)
	if err != nil {
		return nil, err
	}
	return &AddArmorGirlHeartRsp{
		ErrorCode: fields.Int32(1),
		Info:      fields.Bytes(2),
		Item:      fields.Bytes(3),
		LevelUp:   fields.Bool(4),
		Support:   fields.Bytes(5),
		Type:      fields.Int32(6),
	}, nil
}

// EncodeAddArmorGirlHeartRsp encodes AddArmorGirlHeartRsp into wire bytes.
func EncodeAddArmorGirlHeartRsp(rsp *AddArmorGirlHeartRsp) []byte {
	if rsp == nil {
		return nil
	}
	buf := pb.NewWireBuf(64 + len(rsp.Info) + len(rsp.Item) + len(rsp.Support))
	buf.Varint(1, int64(rsp.ErrorCode))
	if len(rsp.Info) > 0 {
		buf.Msg(2, rsp.Info)
	}
	if len(rsp.Item) > 0 {
		buf.Msg(3, rsp.Item)
	}
	// 4:levelUp 5:support 6:type，与原始协议一致（bool/int32 线上均为 varint）
	buf.Bool(4, rsp.LevelUp)
	if len(rsp.Support) > 0 {
		buf.Msg(5, rsp.Support)
	}
	buf.Varint(6, int64(rsp.Type))
	return buf.Bytes()
}

// EncodeArmorGirlHeartItem encodes a single ArmorGirlHeart item into wire bytes.
func EncodeArmorGirlHeartItem(item *ArmorGirlHeartItem) []byte {
	if item == nil {
		return nil
	}
	buf := pb.NewWireBuf(16)
	buf.Varint(1, int64(item.ID))
	buf.Varint(2, int64(item.Value))
	buf.Bool(3, item.LevelUp)
	return buf.Bytes()
}

// EncodeArmorGirlHeartPush encodes ArmorGirlHeartPush into wire bytes.
func EncodeArmorGirlHeartPush(push *ArmorGirlHeartPush) []byte {
	if push == nil {
		return nil
	}
	buf := pb.NewWireBuf(32)
	for _, item := range push.ArmorGirlHeart {
		buf.Msg(1, EncodeArmorGirlHeartItem(item))
	}
	for _, item := range push.SupportGirlHeart {
		buf.Msg(2, EncodeArmorGirlHeartItem(item))
	}
	return buf.Bytes()
}

// DecodeArmorGirlHeartPush decodes wire bytes into ArmorGirlHeartPush.
func DecodeArmorGirlHeartPush(data []byte) (*ArmorGirlHeartPush, error) {
	fields, err := pb.ParseFields(data)
	if err != nil {
		return nil, err
	}
	push := &ArmorGirlHeartPush{}
	for _, m := range fields.Msgs(1) {
		sub, err := pb.ParseFields(m)
		if err == nil {
			push.ArmorGirlHeart = append(push.ArmorGirlHeart, &ArmorGirlHeartItem{
				ID:      sub.Int32(1),
				Value:   sub.Int32(2),
				LevelUp: sub.Bool(3),
			})
		}
	}
	for _, m := range fields.Msgs(2) {
		sub, err := pb.ParseFields(m)
		if err == nil {
			push.SupportGirlHeart = append(push.SupportGirlHeart, &ArmorGirlHeartItem{
				ID:      sub.Int32(1),
				Value:   sub.Int32(2),
				LevelUp: sub.Bool(3),
			})
		}
	}
	return push, nil
}

// EncodeUnlockFavorReq encodes UnlockFavorReq into wire bytes.
func EncodeUnlockFavorReq(req *UnlockFavorReq) []byte {
	if req == nil {
		return nil
	}
	buf := pb.NewWireBuf(16)
	buf.Varint(1, int64(req.ID))
	return buf.Bytes()
}

// DecodeUnlockFavorReq decodes wire bytes into UnlockFavorReq.
func DecodeUnlockFavorReq(data []byte) (*UnlockFavorReq, error) {
	fields, err := pb.ParseFields(data)
	if err != nil {
		return nil, err
	}
	return &UnlockFavorReq{
		ID: fields.Int32(1),
	}, nil
}

// DecodeUnlockFavorRsp decodes wire bytes into UnlockFavorRsp.
func DecodeUnlockFavorRsp(data []byte) (*UnlockFavorRsp, error) {
	fields, err := pb.ParseFields(data)
	if err != nil {
		return nil, err
	}
	return &UnlockFavorRsp{
		ErrorCode: fields.Int32(1),
		ArmorGirl: fields.Bytes(2),
	}, nil
}

// EncodeUnlockFavorRsp encodes UnlockFavorRsp into wire bytes.
func EncodeUnlockFavorRsp(rsp *UnlockFavorRsp) []byte {
	if rsp == nil {
		return nil
	}
	buf := pb.NewWireBuf(32 + len(rsp.ArmorGirl))
	buf.Varint(1, int64(rsp.ErrorCode))
	if len(rsp.ArmorGirl) > 0 {
		buf.Msg(2, rsp.ArmorGirl)
	}
	return buf.Bytes()
}

// EncodeFavorRemouldReq encodes FavorRemouldReq into wire bytes.
func EncodeFavorRemouldReq(req *FavorRemouldReq) []byte {
	if req == nil {
		return nil
	}
	buf := pb.NewWireBuf(16)
	buf.Varint(1, int64(req.ID))
	buf.Varint(2, int64(req.Type))
	return buf.Bytes()
}

// DecodeFavorRemouldReq decodes wire bytes into FavorRemouldReq.
func DecodeFavorRemouldReq(data []byte) (*FavorRemouldReq, error) {
	fields, err := pb.ParseFields(data)
	if err != nil {
		return nil, err
	}
	return &FavorRemouldReq{
		ID:   fields.Int32(1),
		Type: fields.Int32(2),
	}, nil
}

// DecodeFavorRemouldRsp decodes wire bytes into FavorRemouldRsp.
func DecodeFavorRemouldRsp(data []byte) (*FavorRemouldRsp, error) {
	fields, err := pb.ParseFields(data)
	if err != nil {
		return nil, err
	}
	rsp := &FavorRemouldRsp{
		ErrorCode: fields.Int32(1),
		ID:        fields.Int32(2),
		Type:      fields.Int32(3),
	}
	for _, raw := range fields.Msgs(4) {
		fp, err := DecodeFavorProp(raw)
		if err == nil && fp != nil {
			rsp.FavorProp = append(rsp.FavorProp, fp)
		}
	}
	return rsp, nil
}

// EncodeFavorRemouldRsp encodes FavorRemouldRsp into wire bytes.
func EncodeFavorRemouldRsp(rsp *FavorRemouldRsp) []byte {
	if rsp == nil {
		return nil
	}
	buf := pb.NewWireBuf(64)
	buf.Varint(1, int64(rsp.ErrorCode))
	buf.Varint(2, int64(rsp.ID))
	buf.Varint(3, int64(rsp.Type))
	for _, fp := range rsp.FavorProp {
		buf.Msg(4, EncodeFavorProp(fp))
	}
	return buf.Bytes()
}

// EncodeFavorRemouldSelectReq encodes FavorRemouldSelectReq into wire bytes.
func EncodeFavorRemouldSelectReq(req *FavorRemouldSelectReq) []byte {
	if req == nil {
		return nil
	}
	buf := pb.NewWireBuf(16)
	buf.Varint(1, int64(req.ID))
	buf.Varint(2, int64(req.Index))
	return buf.Bytes()
}

// DecodeFavorRemouldSelectReq decodes wire bytes into FavorRemouldSelectReq.
func DecodeFavorRemouldSelectReq(data []byte) (*FavorRemouldSelectReq, error) {
	fields, err := pb.ParseFields(data)
	if err != nil {
		return nil, err
	}
	return &FavorRemouldSelectReq{
		ID:    fields.Int32(1),
		Index: fields.Int32(2),
	}, nil
}

// DecodeFavorRemouldSelectRsp decodes wire bytes into FavorRemouldSelectRsp.
func DecodeFavorRemouldSelectRsp(data []byte) (*FavorRemouldSelectRsp, error) {
	fields, err := pb.ParseFields(data)
	if err != nil {
		return nil, err
	}
	return &FavorRemouldSelectRsp{
		ErrorCode: fields.Int32(1),
		Index:     fields.Int32(2),
		ArmorGirl: fields.Bytes(3),
	}, nil
}

// EncodeFavorRemouldSelectRsp encodes FavorRemouldSelectRsp into wire bytes.
func EncodeFavorRemouldSelectRsp(rsp *FavorRemouldSelectRsp) []byte {
	if rsp == nil {
		return nil
	}
	buf := pb.NewWireBuf(32 + len(rsp.ArmorGirl))
	buf.Varint(1, int64(rsp.ErrorCode))
	buf.Varint(2, int64(rsp.Index))
	if len(rsp.ArmorGirl) > 0 {
		buf.Msg(3, rsp.ArmorGirl)
	}
	return buf.Bytes()
}

// EncodeLockFavorRemouldReq encodes LockFavorRemouldReq into wire bytes.
func EncodeLockFavorRemouldReq(req *LockFavorRemouldReq) []byte {
	if req == nil {
		return nil
	}
	buf := pb.NewWireBuf(16)
	buf.Varint(1, int64(req.ID))
	buf.Varint(2, int64(req.TableID))
	buf.Bool(3, req.IsLock)
	return buf.Bytes()
}

// DecodeLockFavorRemouldReq decodes wire bytes into LockFavorRemouldReq.
func DecodeLockFavorRemouldReq(data []byte) (*LockFavorRemouldReq, error) {
	fields, err := pb.ParseFields(data)
	if err != nil {
		return nil, err
	}
	return &LockFavorRemouldReq{
		ID:      fields.Int32(1),
		TableID: fields.Int32(2),
		IsLock:  fields.Bool(3),
	}, nil
}

// DecodeLockFavorRemouldRsp decodes wire bytes into LockFavorRemouldRsp.
func DecodeLockFavorRemouldRsp(data []byte) (*LockFavorRemouldRsp, error) {
	fields, err := pb.ParseFields(data)
	if err != nil {
		return nil, err
	}
	return &LockFavorRemouldRsp{
		ErrorCode: fields.Int32(1),
		ID:        fields.Int32(2),
		TableID:   fields.Int32(3),
		IsLock:    fields.Bool(4),
	}, nil
}

// EncodeLockFavorRemouldRsp encodes LockFavorRemouldRsp into wire bytes.
func EncodeLockFavorRemouldRsp(rsp *LockFavorRemouldRsp) []byte {
	if rsp == nil {
		return nil
	}
	buf := pb.NewWireBuf(32)
	buf.Varint(1, int64(rsp.ErrorCode))
	buf.Varint(2, int64(rsp.ID))
	buf.Varint(3, int64(rsp.TableID))
	buf.Bool(4, rsp.IsLock)
	return buf.Bytes()
}

// EncodeFavorProp encodes model.FavorProp into wire bytes (Msg.proto FAVORPROP).
//
// t84：编码实现已收敛到 game.FavorRemouldWire（同一份 protowire 编码同时服务
// ArmorGirlInfo 字段 31 与 4064/4065 回包的字段 4），此处只保留历史 API 供既有调用点
// 与测试继续使用，避免两份实现漂移。
func EncodeFavorProp(fp *model.FavorProp) []byte {
	return game.FavorRemouldWire(fp)
}

// DecodeFavorProp decodes wire bytes into model.FavorProp.
// FAVORPROP (Msg_pb.lua:2719-2753): index=1(int32), tableId=2(repeated int32), isLock=3(repeated bool).
// 本工程 repeated 数值一律 unpacked（每个元素独立 tag+varint），故 isLock 必须从 vars[3] 读；
// 同时兼容 packed 字节段（bytes[3] 内连排 varint），与 Int32s(2) 的双兼容逻辑一致。
func DecodeFavorProp(data []byte) (*model.FavorProp, error) {
	// t84：解码同样收敛到 game 包（单条 FAVORPROP 消息体）。
	return game.ParseFavorPropWire(data)
}

// EncodeReward encodes Msg.proto Reward for item feedback.
func EncodeReward(defID, count, extral int32, updateTime string) []byte {
	buf := pb.NewWireBuf(32)
	buf.Varint(1, int64(defID))
	buf.Varint(2, int64(count))
	buf.Varint(4, int64(extral))
	if updateTime != "" {
		buf.String(8, updateTime)
	}
	return buf.Bytes()
}

// EncodeSupportGirl encodes Msg.proto SupportGirl.
func EncodeSupportGirl(id, showID, favorability int32) []byte {
	buf := pb.NewWireBuf(16)
	buf.Varint(1, int64(id))
	buf.Varint(2, int64(showID))
	buf.Varint(3, int64(favorability))
	return buf.Bytes()
}

// FavorHandler handles Favorability protocols (4032, 4017, 4063-4066).
type FavorHandler struct {
	store *storage.Store
	cfg   *config.ConfigManager
}

// NewFavorHandler creates a new FavorHandler.
func NewFavorHandler(store *storage.Store, cfg *config.ConfigManager) *FavorHandler {
	return &FavorHandler{
		store: store,
		cfg:   cfg,
	}
}

// BuildArmorGirlInfoBytes serializes ArmorGirl into complete ArmorGirlInfo wire bytes,
// including field 31 (favorRemouldAttrs) encoded as repeated FAVORPROP messages.
func (h *FavorHandler) BuildArmorGirlInfoBytes(uid int32, ag *model.ArmorGirl) ([]byte, error) {
	if ag == nil {
		return nil, nil
	}
	info := buildPlayerArmorGirlInfo(h.store, uid, ag)
	// t84：字段 31（favorRemouldAttrs / FAVORPROP）已由 game.BuildArmorGirlInfo
	// 统一编码进 unknown 段，此处**不得**再追加一次，否则客户端会收到重复词条。
	raw, err := proto.Marshal(info)
	if err != nil {
		return nil, fmt.Errorf("proto.Marshal ArmorGirlInfo failed: %w", err)
	}
	return raw, nil
}

// HandleAddArmorGirlHeart (CmdID 4032) handles adding heart points to AG or SupportGirl.
// Returns (responseBytes, push4017Bytes, error).
func (h *FavorHandler) HandleAddArmorGirlHeart(uid int32, req *AddArmorGirlHeartReq) ([]byte, []byte, error) {
	if req == nil {
		return EncodeAddArmorGirlHeartRsp(&AddArmorGirlHeartRsp{ErrorCode: favorErrSys}), nil, nil
	}
	if req.Num <= 0 {
		return EncodeAddArmorGirlHeartRsp(&AddArmorGirlHeartRsp{ErrorCode: favorErrLackMaterial, Type: req.Type}), nil, nil
	}

	switch req.Type {
	case 1: // ArmorGirl
		ag, levelUp, _, newFavor, remCount, updateTime, err := h.store.AddArmorGirlHeart(uid, req.ArmorGirlID, req.ID, req.Num)
		if err != nil {
			log.Printf("[Favor] AddArmorGirlHeart type=1 uid=%d agId=%d item=%d num=%d err=%v", uid, req.ArmorGirlID, req.ID, req.Num, err)
			ec := favorErrLackMaterial
			if errors.Is(err, storage.ErrAGNotFound) {
				ec = favorErrAGNull
			}
			return EncodeAddArmorGirlHeartRsp(&AddArmorGirlHeartRsp{
				ErrorCode: ec,
				Type:      1,
			}), nil, nil
		}
		agBytes, err := h.BuildArmorGirlInfoBytes(uid, ag)
		if err != nil {
			return EncodeAddArmorGirlHeartRsp(&AddArmorGirlHeartRsp{ErrorCode: favorErrSys, Type: 1}), nil, nil
		}
		itemBytes := EncodeReward(req.ID, req.Num, remCount, updateTime)
		rspBytes := EncodeAddArmorGirlHeartRsp(&AddArmorGirlHeartRsp{
			ErrorCode: favorErrSuccess,
			Info:      agBytes,
			Item:      itemBytes,
			LevelUp:   levelUp,
			Type:      1,
		})
		pushBytes := EncodeArmorGirlHeartPush(&ArmorGirlHeartPush{
			ArmorGirlHeart: []*ArmorGirlHeartItem{
				{
					ID:      ag.TableID,
					Value:   int32(newFavor),
					LevelUp: levelUp,
				},
			},
		})
		return rspBytes, pushBytes, nil

	case 2: // SupportGirl
		sup, levelUp, _, newFavor, remCount, updateTime, err := h.store.AddSupportGirlHeart(uid, req.ArmorGirlID, req.ID, req.Num)
		if err != nil {
			log.Printf("[Favor] AddSupportGirlHeart type=2 uid=%d supId=%d item=%d num=%d err=%v", uid, req.ArmorGirlID, req.ID, req.Num, err)
			ec := favorErrLackMaterial
			if errors.Is(err, storage.ErrSupportNotFound) {
				ec = favorErrAGNull
			}
			return EncodeAddArmorGirlHeartRsp(&AddArmorGirlHeartRsp{
				ErrorCode: ec,
				Type:      2,
			}), nil, nil
		}
		supBytes := EncodeSupportGirl(sup.ID, sup.ShowID, sup.Favorability)
		itemBytes := EncodeReward(req.ID, req.Num, remCount, updateTime)
		rspBytes := EncodeAddArmorGirlHeartRsp(&AddArmorGirlHeartRsp{
			ErrorCode: favorErrSuccess,
			Support:   supBytes,
			Item:      itemBytes,
			LevelUp:   levelUp,
			Type:      2,
		})
		pushBytes := EncodeArmorGirlHeartPush(&ArmorGirlHeartPush{
			SupportGirlHeart: []*ArmorGirlHeartItem{
				{
					ID:      sup.ID,
					Value:   int32(newFavor),
					LevelUp: levelUp,
				},
			},
		})
		return rspBytes, pushBytes, nil

	default:
		return EncodeAddArmorGirlHeartRsp(&AddArmorGirlHeartRsp{ErrorCode: favorErrSys, Type: req.Type}), nil, nil
	}
}

// HandleUnlockFavor (CmdID 4063) unlocks oath ripple for an ArmorGirl.
func (h *FavorHandler) HandleUnlockFavor(uid int32, req *UnlockFavorReq) ([]byte, error) {
	if req == nil || req.ID == 0 {
		return EncodeUnlockFavorRsp(&UnlockFavorRsp{ErrorCode: favorErrSys}), nil
	}
	ag, _, err := h.store.UnlockFavor(uid, req.ID)
	if err != nil {
		log.Printf("[Favor] UnlockFavor uid=%d agId=%d err=%v", uid, req.ID, err)
		ec := favorErrLackMaterial
		if errors.Is(err, storage.ErrAGNotFound) {
			ec = favorErrAGNull
		}
		return EncodeUnlockFavorRsp(&UnlockFavorRsp{ErrorCode: ec}), nil
	}
	agBytes, err := h.BuildArmorGirlInfoBytes(uid, ag)
	if err != nil {
		return EncodeUnlockFavorRsp(&UnlockFavorRsp{ErrorCode: favorErrSys}), nil
	}
	return EncodeUnlockFavorRsp(&UnlockFavorRsp{
		ErrorCode: favorErrSuccess,
		ArmorGirl: agBytes,
	}), nil
}

// HandleFavorRemould (CmdID 4064) rolls new oath ripple candidate props.
func (h *FavorHandler) HandleFavorRemould(uid int32, req *FavorRemouldReq) ([]byte, error) {
	if req == nil || req.ID == 0 {
		return EncodeFavorRemouldRsp(&FavorRemouldRsp{ErrorCode: favorErrSys}), nil
	}
	_, candidateProps, _, err := h.store.FavorRemould(uid, req.ID, req.Type)
	if err != nil {
		log.Printf("[Favor] FavorRemould uid=%d agId=%d type=%d err=%v", uid, req.ID, req.Type, err)
		ec := favorErrLackMaterial
		if errors.Is(err, storage.ErrAGNotFound) {
			ec = favorErrAGNull
		}
		return EncodeFavorRemouldRsp(&FavorRemouldRsp{
			ErrorCode: ec,
			ID:        req.ID,
			Type:      req.Type,
		}), nil
	}
	return EncodeFavorRemouldRsp(&FavorRemouldRsp{
		ErrorCode: favorErrSuccess,
		ID:        req.ID,
		Type:      req.Type,
		FavorProp: candidateProps,
	}), nil
}

// HandleFavorRemouldSelect (CmdID 4065) adopts (index>0) or abandons (index=0) candidate props.
func (h *FavorHandler) HandleFavorRemouldSelect(uid int32, req *FavorRemouldSelectReq) ([]byte, error) {
	if req == nil || req.ID == 0 {
		return EncodeFavorRemouldSelectRsp(&FavorRemouldSelectRsp{ErrorCode: favorErrSys}), nil
	}
	ag, err := h.store.FavorRemouldSelect(uid, req.ID, req.Index)
	if err != nil {
		log.Printf("[Favor] FavorRemouldSelect uid=%d agId=%d index=%d err=%v", uid, req.ID, req.Index, err)
		ec := favorErrSys
		if errors.Is(err, storage.ErrAGNotFound) {
			ec = favorErrAGNull
		}
		return EncodeFavorRemouldSelectRsp(&FavorRemouldSelectRsp{
			ErrorCode: ec,
			Index:     req.Index,
		}), nil
	}
	agBytes, err := h.BuildArmorGirlInfoBytes(uid, ag)
	if err != nil {
		return EncodeFavorRemouldSelectRsp(&FavorRemouldSelectRsp{
			ErrorCode: favorErrSys,
			Index:     req.Index,
		}), nil
	}
	return EncodeFavorRemouldSelectRsp(&FavorRemouldSelectRsp{
		ErrorCode: favorErrSuccess,
		Index:     req.Index,
		ArmorGirl: agBytes,
	}), nil
}

// HandleLockFavorRemould (CmdID 4066) toggles slot lock.
func (h *FavorHandler) HandleLockFavorRemould(uid int32, req *LockFavorRemouldReq) ([]byte, error) {
	if req == nil || req.ID == 0 {
		return EncodeLockFavorRemouldRsp(&LockFavorRemouldRsp{ErrorCode: favorErrSys}), nil
	}
	_, _, err := h.store.LockFavorRemould(uid, req.ID, req.TableID, req.IsLock)
	if err != nil {
		log.Printf("[Favor] LockFavorRemould uid=%d agId=%d tableId=%d isLock=%v err=%v", uid, req.ID, req.TableID, req.IsLock, err)
		ec := favorErrSys
		if errors.Is(err, storage.ErrAGNotFound) {
			ec = favorErrAGNull
		}
		return EncodeLockFavorRemouldRsp(&LockFavorRemouldRsp{
			ErrorCode: ec,
			ID:        req.ID,
			TableID:   req.TableID,
			IsLock:    req.IsLock,
		}), nil
	}
	return EncodeLockFavorRemouldRsp(&LockFavorRemouldRsp{
		ErrorCode: favorErrSuccess,
		ID:        req.ID,
		TableID:   req.TableID,
		IsLock:    req.IsLock,
	}), nil
}

// BuildLoginArmorGirlHeartPush 组装登录全量 4017 ArmorGirlHeartPush 载荷。
// 客户端图鉴好感度仅从 4017 更新（HandbookDataManager.UpdateHeartData）；
// 按战姬 TableID / 支援战姬 ID 聚合最大正好感度，全为 0 时返回 nil。
func BuildLoginArmorGirlHeartPush(uid int32, store *storage.Store) []byte {
	if store == nil || uid <= 0 {
		return nil
	}
	agMax := make(map[int32]int32)
	for _, ag := range store.GetPlayerArmorGirls(uid) {
		if ag == nil || ag.TableID <= 0 || ag.Favorability <= 0 {
			continue
		}
		if ag.Favorability > agMax[ag.TableID] {
			agMax[ag.TableID] = ag.Favorability
		}
	}
	sgMax := make(map[int32]int32)
	for _, sg := range store.GetPlayerSupportGirls(uid) {
		if sg == nil || sg.ID <= 0 || sg.Favorability <= 0 {
			continue
		}
		if sg.Favorability > sgMax[sg.ID] {
			sgMax[sg.ID] = sg.Favorability
		}
	}
	if len(agMax) == 0 && len(sgMax) == 0 {
		return nil
	}
	push := &ArmorGirlHeartPush{
		ArmorGirlHeart:   make([]*ArmorGirlHeartItem, 0, len(agMax)),
		SupportGirlHeart: make([]*ArmorGirlHeartItem, 0, len(sgMax)),
	}
	if len(agMax) > 0 {
		tids := make([]int32, 0, len(agMax))
		for tid := range agMax {
			tids = append(tids, tid)
		}
		sort.Slice(tids, func(i, j int) bool { return tids[i] < tids[j] })
		for _, tid := range tids {
			push.ArmorGirlHeart = append(push.ArmorGirlHeart, &ArmorGirlHeartItem{
				ID:      tid,
				Value:   agMax[tid],
				LevelUp: false,
			})
		}
	}
	if len(sgMax) > 0 {
		sids := make([]int32, 0, len(sgMax))
		for sid := range sgMax {
			sids = append(sids, sid)
		}
		sort.Slice(sids, func(i, j int) bool { return sids[i] < sids[j] })
		for _, sid := range sids {
			push.SupportGirlHeart = append(push.SupportGirlHeart, &ArmorGirlHeartItem{
				ID:      sid,
				Value:   sgMax[sid],
				LevelUp: false,
			})
		}
	}
	return EncodeArmorGirlHeartPush(push)
}
