package pb

// M04 战姬图鉴社交族 / 装备改属性族，内部委托 Msg.pb.go / ArmorGirlAndEquip.pb.go。

import (
	"errors"
	"fmt"

	"google.golang.org/protobuf/proto"
)

// AgCommentWire 对应 ARMORGIRLCOMMENT（图鉴评论，7 个 required 字段）。
type AgCommentWire struct {
	Comment   string // 1 comment
	Zan       int32  // 2 zan
	IsZan     bool   // 3 isZan（本人是否已赞该条评论）
	Time      int32  // 4 time（发布时刻，秒）
	CommentID string // 5 commentId（服务端生成，客户端点赞/删除的键）
	ID        int32  // 6 id（图鉴战姬表 ID，不是战姬 GUID）
	Name      string // 7 name（评论者昵称）
}

func agCommentToProto(c *AgCommentWire) *ArmorGirlComment {
	if c == nil {
		return nil
	}
	return &ArmorGirlComment{
		Comment:   proto.String(c.Comment),
		Zan:       proto.Int32(c.Zan),
		IsZan:     proto.Bool(c.IsZan),
		Time:      proto.Int32(c.Time),
		CommentId: proto.String(c.CommentID),
		Id:        proto.Int32(c.ID),
		Name:      proto.String(c.Name),
	}
}

// AgZanWire 对应 ARMORGIRLZAN（战姬点赞计数，3 个 required 字段）。
type AgZanWire struct {
	ID    int32 // 1 id（图鉴战姬表 ID）
	Value int32 // 2 value（点赞总数）
	IsZan bool  // 3 isZan（本人是否已赞）
}

func agZanToProto(z *AgZanWire) *ArmorGirlZan {
	if z == nil {
		return nil
	}
	return &ArmorGirlZan{
		Id:    proto.Int32(z.ID),
		Value: proto.Int32(z.Value),
		IsZan: proto.Bool(z.IsZan),
	}
}

// ArmorGirlCommentGetReq 对应 4018 ArmorGirlCommentGet。
type ArmorGirlCommentGetReq struct {
	ID    int32 // 1 id（图鉴战姬表 ID）
	Index int32 // 2 index（分页序号，客户端从 0 递增）
}

// UnmarshalArmorGirlCommentGetReq 解析 4018 请求。
func UnmarshalArmorGirlCommentGetReq(data []byte) (*ArmorGirlCommentGetReq, error) {
	var m ArmorGirlCommentGet
	if err := protoUnmarshalPartial.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	if m.Id == nil {
		return nil, fmt.Errorf("missing required ArmorGirlCommentGet.id")
	}
	return &ArmorGirlCommentGetReq{ID: m.GetId(), Index: m.GetIndex()}, nil
}

// ArmorGirlCommentGetRsp 对应 4018 ArmorGirlCommentGet_S2C。
type ArmorGirlCommentGetRsp struct {
	ErrorCode int32
	Comments  []*AgCommentWire
	Can       int32
	Size      int32
}

// MarshalArmorGirlCommentGetRsp 编码 4018 回包。
func MarshalArmorGirlCommentGetRsp(rsp *ArmorGirlCommentGetRsp) ([]byte, error) {
	if rsp == nil {
		return nil, errors.New("nil ArmorGirlCommentGetRsp")
	}
	var comments []*ArmorGirlComment
	for _, c := range rsp.Comments {
		if c != nil {
			comments = append(comments, agCommentToProto(c))
		}
	}
	out := &ArmorGirlCommentGet_S2C{
		ErrorCode:        proto.Int32(rsp.ErrorCode),
		ArmorGirlComment: comments,
		Size:             proto.Int32(rsp.Size),
	}
	if rsp.Can != 0 {
		out.Can = proto.Int32(rsp.Can)
	}
	return protoMarshalPartial.Marshal(out)
}

// ArmorGirlCommentAddReq 对应 4019 ArmorGirlCommentAdd。
type ArmorGirlCommentAddReq struct {
	ID      int32  // 1 id（图鉴战姬表 ID）
	Comment string // 2 comment
}

// UnmarshalArmorGirlCommentAddReq 解析 4019 请求。
func UnmarshalArmorGirlCommentAddReq(data []byte) (*ArmorGirlCommentAddReq, error) {
	var m ArmorGirlCommentAdd
	if err := protoUnmarshalPartial.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	if m.Id == nil {
		return nil, fmt.Errorf("missing required ArmorGirlCommentAdd.id")
	}
	return &ArmorGirlCommentAddReq{ID: m.GetId(), Comment: m.GetComment()}, nil
}

// ArmorGirlCommentAddRsp 对应 4019 ArmorGirlCommentAdd_S2C。
type ArmorGirlCommentAddRsp struct {
	ErrorCode int32
	Comments  []*AgCommentWire
	Size      int32
}

// MarshalArmorGirlCommentAddRsp 编码 4019 回包。
func MarshalArmorGirlCommentAddRsp(rsp *ArmorGirlCommentAddRsp) ([]byte, error) {
	if rsp == nil {
		return nil, errors.New("nil ArmorGirlCommentAddRsp")
	}
	var comments []*ArmorGirlComment
	for _, c := range rsp.Comments {
		if c != nil {
			comments = append(comments, agCommentToProto(c))
		}
	}
	return proto.Marshal(&ArmorGirlCommentAdd_S2C{
		ErrorCode:        proto.Int32(rsp.ErrorCode),
		ArmorGirlComment: comments,
		Size:             proto.Int32(rsp.Size),
	})
}

// ArmorGirlCommentZanReq 对应 4020 ArmorGirlCommentZan。
type ArmorGirlCommentZanReq struct {
	ID        int32  // 1 id（图鉴战姬表 ID）
	CommentID string // 2 commentId
	Add       bool   // 3 add（true=点赞/false=取消）
}

// UnmarshalArmorGirlCommentZanReq 解析 4020 请求。
func UnmarshalArmorGirlCommentZanReq(data []byte) (*ArmorGirlCommentZanReq, error) {
	var m ArmorGirlCommentZan
	if err := protoUnmarshalPartial.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	if m.Id == nil {
		return nil, fmt.Errorf("missing required ArmorGirlCommentZan.id")
	}
	return &ArmorGirlCommentZanReq{
		ID:        m.GetId(),
		CommentID: m.GetCommentId(),
		Add:       m.GetAdd(),
	}, nil
}

// ArmorGirlCommentZanRsp 对应 4020 ArmorGirlCommentZan_S2C。
type ArmorGirlCommentZanRsp struct {
	ErrorCode int32
	Comment   *AgCommentWire
}

// MarshalArmorGirlCommentZanRsp 编码 4020 回包。
func MarshalArmorGirlCommentZanRsp(rsp *ArmorGirlCommentZanRsp) ([]byte, error) {
	if rsp == nil {
		return nil, errors.New("nil ArmorGirlCommentZanRsp")
	}
	return protoMarshalPartial.Marshal(&ArmorGirlCommentZan_S2C{
		ErrorCode:        proto.Int32(rsp.ErrorCode),
		ArmorGirlComment: agCommentToProto(rsp.Comment),
	})
}

// ArmorGirlZanAddReq 对应 4021 ArmorGirlZanAdd。
type ArmorGirlZanAddReq struct {
	ID  int32 // 1 id（图鉴战姬表 ID）
	Add bool  // 2 add
}

// UnmarshalArmorGirlZanAddReq 解析 4021 请求。
func UnmarshalArmorGirlZanAddReq(data []byte) (*ArmorGirlZanAddReq, error) {
	var m ArmorGirlZanAdd
	if err := protoUnmarshalPartial.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	if m.Id == nil {
		return nil, fmt.Errorf("missing required ArmorGirlZanAdd.id")
	}
	return &ArmorGirlZanAddReq{ID: m.GetId(), Add: m.GetAdd()}, nil
}

// ArmorGirlZanAddRsp 对应 4021 ArmorGirlZanAdd_S2C。
type ArmorGirlZanAddRsp struct {
	ErrorCode int32
	Zan       *AgZanWire
}

// MarshalArmorGirlZanAddRsp 编码 4021 回包。
func MarshalArmorGirlZanAddRsp(rsp *ArmorGirlZanAddRsp) ([]byte, error) {
	if rsp == nil {
		return nil, errors.New("nil ArmorGirlZanAddRsp")
	}
	return protoMarshalPartial.Marshal(&ArmorGirlZanAdd_S2C{
		ErrorCode:    proto.Int32(rsp.ErrorCode),
		ArmorGirlZan: agZanToProto(rsp.Zan),
	})
}

// ArmorGirlZanGetRsp 对应 4022 ArmorGirlZanGet_S2C。
type ArmorGirlZanGetRsp struct {
	ErrorCode int32
	Zans      []*AgZanWire
}

// MarshalArmorGirlZanGetRsp 编码 4022 回包。
func MarshalArmorGirlZanGetRsp(rsp *ArmorGirlZanGetRsp) ([]byte, error) {
	if rsp == nil {
		return nil, errors.New("nil ArmorGirlZanGetRsp")
	}
	var zans []*ArmorGirlZan
	for _, z := range rsp.Zans {
		if z != nil {
			zans = append(zans, agZanToProto(z))
		}
	}
	return proto.Marshal(&ArmorGirlZanGet_S2C{
		ErrorCode:    proto.Int32(rsp.ErrorCode),
		ArmorGirlZan: zans,
	})
}

// ChangeEquipAttrRsp 是 4052/4053 共用的回包形态（errorCode + equip + old）。
type ChangeEquipAttrRsp struct {
	ErrorCode int32
	Equip     *Equip
	Old       *Equip
}

// MarshalChangeEquipAttrRsp 编码 4052/4053 回包。
func MarshalChangeEquipAttrRsp(rsp *ChangeEquipAttrRsp) ([]byte, error) {
	if rsp == nil {
		return nil, errors.New("nil ChangeEquipAttrRsp")
	}
	return proto.Marshal(&ChangeElementAndCareer_S2C{
		ErrorCode: proto.Int32(rsp.ErrorCode),
		Equip:     rsp.Equip,
		Old:       rsp.Old,
	})
}

// ChangeElementAndCareerReq 对应 4052 ChangeElementAndCareer。
type ChangeElementAndCareerReq struct {
	EquipID int32 // 1 equipId
	Element int32 // 2 element
	Career  int32 // 3 career
}

// UnmarshalChangeElementAndCareerReq 解析 4052 请求。
func UnmarshalChangeElementAndCareerReq(data []byte) (*ChangeElementAndCareerReq, error) {
	var m ChangeElementAndCareer
	if err := protoUnmarshalPartial.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	if m.EquipId == nil {
		return nil, fmt.Errorf("missing required ChangeElementAndCareer.equipId")
	}
	return &ChangeElementAndCareerReq{
		EquipID: m.GetEquipId(),
		Element: m.GetElement(),
		Career:  m.GetCareer(),
	}, nil
}

// ChangeAwakeAttrReq 对应 4053 ChangeAwakeAttr。
type ChangeAwakeAttrReq struct {
	EquipID   int32 // 1 equipId
	AwakeAttr int32 // 2 awakeAttr
}

// UnmarshalChangeAwakeAttrReq 解析 4053 请求。
func UnmarshalChangeAwakeAttrReq(data []byte) (*ChangeAwakeAttrReq, error) {
	var m ChangeAwakeAttr
	if err := protoUnmarshalPartial.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	if m.EquipId == nil {
		return nil, fmt.Errorf("missing required ChangeAwakeAttr.equipId")
	}
	return &ChangeAwakeAttrReq{
		EquipID:   m.GetEquipId(),
		AwakeAttr: m.GetAwakeAttr(),
	}, nil
}

// HandBookShowWire 对应 HANDBOOKSHOWBEAN（图鉴展示位）。
type HandBookShowWire struct {
	TableID  int32 // 1 tableId（图鉴战姬表 ID）
	IsShow   bool  // 2 isShow
	ShowTime int32 // 3 showTime
}

// MarshalHandBookShowPush 编码 4037 HandBookShowPush。
func MarshalHandBookShowPush(beans []*HandBookShowWire) ([]byte, error) {
	var list []*HandBookShowBean
	for _, bean := range beans {
		if bean == nil {
			continue
		}
		list = append(list, &HandBookShowBean{
			TableId:  proto.Int32(bean.TableID),
			IsShow:   proto.Bool(bean.IsShow),
			ShowTime: proto.Int32(bean.ShowTime),
		})
	}
	return proto.Marshal(&HandBookShowPush{HandBookShowBean: list})
}

// UnmarshalHandBookShowPush 回读 4037。
func UnmarshalHandBookShowPush(data []byte) ([]*HandBookShowWire, error) {
	var m HandBookShowPush
	if err := protoUnmarshalPartial.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	var out []*HandBookShowWire
	for _, b := range m.HandBookShowBean {
		out = append(out, &HandBookShowWire{
			TableID:  b.GetTableId(),
			IsShow:   b.GetIsShow(),
			ShowTime: b.GetShowTime(),
		})
	}
	return out, nil
}

// MarshalArmorGirlFashionChangePush 编码 4025 ArmorGirlFashionChangePush{repeated ARMORGIRLINFO=1}。
func MarshalArmorGirlFashionChangePush(infos []*ArmorGirlInfo) ([]byte, error) {
	var list []*ArmorGirlInfo
	for _, info := range infos {
		if info != nil {
			list = append(list, info)
		}
	}
	return proto.Marshal(&FashionChangePush{ArmorGirls: list})
}

// MarshalEquipRemouldPush 编码 4048 EquipRemould_S2C_Push{equipId=2, repeated extraAttrs=3}。
func MarshalEquipRemouldPush(equipID int32, extraAttrs []*PropVal) ([]byte, error) {
	var attrs []*PropVal
	for _, p := range extraAttrs {
		if p != nil {
			attrs = append(attrs, p)
		}
	}
	return proto.Marshal(&EquipRemould_S2C_Push{
		EquipId:    proto.Int32(equipID),
		ExtraAttrs: attrs,
	})
}
