package pb

// 委托生成结构体，来源 Cmd 4016 / 4026 / 4027 / 4028 / 4029 / 4033 / 4035（ArmorGirlAndEquip.pb.go）；
// 4007 HangarExpansion 原型缺失于 PlayerAndMall.proto，保留轻量 wire 编码。

import (
	"fmt"

	"google.golang.org/protobuf/proto"
)

type HangarExpansionReq struct{ Times int32 }

type HangarExpansionRsp struct {
	ErrorCode int32
	Size      int32
}

func UnmarshalHangarExpansionReq(data []byte) (*HangarExpansionReq, error) {
	f, err := ParseFields(data)
	if err != nil {
		return nil, err
	}
	if !f.Has(1) {
		return nil, fmt.Errorf("HangarExpansion missing required times")
	}
	return &HangarExpansionReq{Times: f.Int32(1)}, nil
}

func MarshalHangarExpansionReq(v *HangarExpansionReq) ([]byte, error) {
	if v == nil {
		return nil, fmt.Errorf("nil HangarExpansion")
	}
	return NewWireBuf(8).Varint(1, int64(v.Times)).Bytes(), nil
}

func MarshalHangarExpansionRsp(v *HangarExpansionRsp) ([]byte, error) {
	if v == nil {
		return nil, fmt.Errorf("nil HangarExpansion_S2C")
	}
	return NewWireBuf(16).Varint(1, int64(v.ErrorCode)).Varint(2, int64(v.Size)).Bytes(), nil
}

func UnmarshalHangarExpansionRsp(data []byte) (*HangarExpansionRsp, error) {
	f, err := ParseFields(data)
	if err != nil {
		return nil, err
	}
	if !f.Has(1) {
		return nil, fmt.Errorf("HangarExpansion_S2C missing required errorCode")
	}
	return &HangarExpansionRsp{
		ErrorCode: f.Int32(1),
		Size:      f.Int32(2),
	}, nil
}

// ============================================================================
// 4016 ArmorGirlSale（战姬出售/分解）
// ============================================================================

// ArmorGirlSaleReq 是 4016 请求：saleArmorGirl 为战姬实例 id（ArmorGirl.GUID）。
type ArmorGirlSaleReq struct{ AGIDs []int32 }

// ArmorGirlSaleRsp 是 4016 回包。
type ArmorGirlSaleRsp struct {
	ErrorCode int32
	Rewards   []*Reward
	AGIDs     []int32
}

func UnmarshalArmorGirlSaleReq(data []byte) (*ArmorGirlSaleReq, error) {
	var m ArmorGirlSale
	if err := protoUnmarshalPartial.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	if len(m.SaleArmorGirl) == 0 {
		return nil, fmt.Errorf("ArmorGirlSale missing saleArmorGirl")
	}
	return &ArmorGirlSaleReq{AGIDs: m.SaleArmorGirl}, nil
}

func MarshalArmorGirlSaleReq(v *ArmorGirlSaleReq) ([]byte, error) {
	if v == nil {
		return nil, fmt.Errorf("nil ArmorGirlSale")
	}
	return proto.Marshal(&ArmorGirlSale{SaleArmorGirl: v.AGIDs})
}

func MarshalArmorGirlSaleRsp(v *ArmorGirlSaleRsp) ([]byte, error) {
	if v == nil {
		return nil, fmt.Errorf("nil ArmorGirlSale_S2C")
	}
	return proto.Marshal(&ArmorGirlSale_S2C{
		ErrorCode:     proto.Int32(v.ErrorCode),
		Reward:        rewardsToREWARDs(v.Rewards),
		SaleArmorGirl: v.AGIDs,
	})
}

func UnmarshalArmorGirlSaleRsp(data []byte) (*ArmorGirlSaleRsp, error) {
	var m ArmorGirlSale_S2C
	if err := proto.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	var rewards []*Reward
	for _, rw := range m.Reward {
		rewards = append(rewards, rewardFromREWARD(rw))
	}
	return &ArmorGirlSaleRsp{
		ErrorCode: m.GetErrorCode(),
		Rewards:   rewards,
		AGIDs:     m.SaleArmorGirl,
	}, nil
}

// ============================================================================
// 4026 ArmorGirlChangeFashion（更换时装）
// ============================================================================

// ArmorGirlChangeFashionReq 是 4026 请求：armorGirlId 为战姬实例 id（ArmorGirl.GUID）。
type ArmorGirlChangeFashionReq struct {
	ArmorGirlID int32
	FashionID   int32
}

// ArmorGirlChangeFashionRsp 是 4026 回包。
type ArmorGirlChangeFashionRsp struct {
	ErrorCode int32
	ArmorGirl *ArmorGirlInfo
}

func UnmarshalArmorGirlChangeFashionReq(data []byte) (*ArmorGirlChangeFashionReq, error) {
	var m ArmorGirlChangeFashion
	if err := protoUnmarshalPartial.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	if m.ArmorGirlId == nil {
		return nil, fmt.Errorf("ArmorGirlChangeFashion missing required armorGirlId")
	}
	return &ArmorGirlChangeFashionReq{
		ArmorGirlID: m.GetArmorGirlId(),
		FashionID:   m.GetFashionId(),
	}, nil
}

func MarshalArmorGirlChangeFashionReq(v *ArmorGirlChangeFashionReq) ([]byte, error) {
	if v == nil {
		return nil, fmt.Errorf("nil ArmorGirlChangeFashion")
	}
	m := &ArmorGirlChangeFashion{ArmorGirlId: proto.Int32(v.ArmorGirlID)}
	if v.FashionID != 0 {
		m.FashionId = proto.Int32(v.FashionID)
	}
	return proto.Marshal(m)
}

func MarshalArmorGirlChangeFashionRsp(v *ArmorGirlChangeFashionRsp) ([]byte, error) {
	if v == nil {
		return nil, fmt.Errorf("nil ArmorGirlChangeFashion_S2C")
	}
	return proto.Marshal(&ArmorGirlChangeFashion_S2C{
		ErrorCode: proto.Int32(v.ErrorCode),
		ArmorGirl: v.ArmorGirl,
	})
}

func UnmarshalArmorGirlChangeFashionRsp(data []byte) (*ArmorGirlChangeFashionRsp, error) {
	var m ArmorGirlChangeFashion_S2C
	if err := proto.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return &ArmorGirlChangeFashionRsp{
		ErrorCode: m.GetErrorCode(),
		ArmorGirl: m.ArmorGirl,
	}, nil
}

// ============================================================================
// 4029 ArmorGirlReturn（战姬重置）
// ============================================================================

// ArmorGirlReturnReq 是 4029 请求。
type ArmorGirlReturnReq struct {
	ArmorGirlID int32
	Confirm     int32
}

// ArmorGirlReturnRsp 是 4029 回包。
type ArmorGirlReturnRsp struct {
	ErrorCode          int32
	ReturnedArmorGirls []*ArmorGirlInfo
	Rewards            []*Reward
	Confirm            int32
}

func UnmarshalArmorGirlReturnReq(data []byte) (*ArmorGirlReturnReq, error) {
	var m ArmorGirlReturn
	if err := protoUnmarshalPartial.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	if m.GetArmorGirlId() == 0 {
		return nil, fmt.Errorf("ArmorGirlReturn missing armorGirlId")
	}
	return &ArmorGirlReturnReq{
		ArmorGirlID: m.GetArmorGirlId(),
		Confirm:     m.GetConfirm(),
	}, nil
}

func MarshalArmorGirlReturnReq(v *ArmorGirlReturnReq) ([]byte, error) {
	if v == nil {
		return nil, fmt.Errorf("nil ArmorGirlReturn")
	}
	m := &ArmorGirlReturn{ArmorGirlId: proto.Int32(v.ArmorGirlID)}
	if v.Confirm != 0 {
		m.Confirm = proto.Int32(v.Confirm)
	}
	return proto.Marshal(m)
}

func MarshalArmorGirlReturnRsp(v *ArmorGirlReturnRsp) ([]byte, error) {
	if v == nil {
		return nil, fmt.Errorf("nil ArmorGirlReturn_S2C")
	}
	var infos []*ArmorGirlInfo
	for _, info := range v.ReturnedArmorGirls {
		if info != nil {
			infos = append(infos, info)
		}
	}
	m := &ArmorGirlReturn_S2C{
		ErrorCode:          proto.Int32(v.ErrorCode),
		ReturnedArmorGirls: infos,
		Rewards:            rewardsToREWARDs(v.Rewards),
	}
	if v.Confirm != 0 {
		m.Confirm = proto.Int32(v.Confirm)
	}
	return proto.Marshal(m)
}

func UnmarshalArmorGirlReturnRsp(data []byte) (*ArmorGirlReturnRsp, error) {
	var m ArmorGirlReturn_S2C
	if err := proto.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	var rewards []*Reward
	for _, rw := range m.Rewards {
		rewards = append(rewards, rewardFromREWARD(rw))
	}
	return &ArmorGirlReturnRsp{
		ErrorCode:          m.GetErrorCode(),
		ReturnedArmorGirls: m.ReturnedArmorGirls,
		Rewards:            rewards,
		Confirm:            m.GetConfirm(),
	}, nil
}

// ============================================================================
// 4028 ArmorGirlRankReturn（数据链重置/返还）
// ============================================================================

// ArmorGirlRankReturnReq 是 4028 请求。
type ArmorGirlRankReturnReq struct {
	ArmorGirlID int32
	Confirm     int32
}

// RankReturnArmorGirl 是 4028 回包中的单条返还素材（RANKRETURNARMORGIRL）。
type RankReturnArmorGirl struct {
	Type             int32
	ArmorGirlTableID int32
	ArmorGirlInfo    *ArmorGirlInfo
}

// ArmorGirlRankReturnRsp 是 4028 回包。
type ArmorGirlRankReturnRsp struct {
	ErrorCode          int32
	ArmorGirl          *ArmorGirlInfo
	ReturnedArmorGirls []*RankReturnArmorGirl
}

// ============================================================================
// CmdID 4027 ArmorGirlSkillIntensifyReturn（技能重置/返还）
// ============================================================================

// ArmorGirlSkillIntensifyReturnReq 是 4027 请求（无 confirm）。
type ArmorGirlSkillIntensifyReturnReq struct {
	ArmorGirlID int32
	SkillID     int32
}

// ArmorGirlSkillIntensifyReturnRsp 是 4027 回包。
type ArmorGirlSkillIntensifyReturnRsp struct {
	ErrorCode           int32
	ArmorGirl           *ArmorGirlInfo
	Reward              []*Reward
	Cost                []*Reward
	ArmorGirlRepository *ArmorGirlRepository
}

func UnmarshalArmorGirlSkillIntensifyReturnReq(data []byte) (*ArmorGirlSkillIntensifyReturnReq, error) {
	var m ArmorGirlSkillIntensifyReturn
	if err := protoUnmarshalPartial.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	if m.GetArmorGirlId() == 0 || m.GetSkillId() == 0 {
		return nil, fmt.Errorf("ArmorGirlSkillIntensifyReturn missing armorGirlId/skillId")
	}
	return &ArmorGirlSkillIntensifyReturnReq{
		ArmorGirlID: m.GetArmorGirlId(),
		SkillID:     m.GetSkillId(),
	}, nil
}

func MarshalArmorGirlSkillIntensifyReturnReq(v *ArmorGirlSkillIntensifyReturnReq) ([]byte, error) {
	if v == nil {
		return nil, fmt.Errorf("nil ArmorGirlSkillIntensifyReturn")
	}
	return proto.Marshal(&ArmorGirlSkillIntensifyReturn{
		ArmorGirlId: proto.Int32(v.ArmorGirlID),
		SkillId:     proto.Int32(v.SkillID),
	})
}

func MarshalArmorGirlSkillIntensifyReturnRsp(v *ArmorGirlSkillIntensifyReturnRsp) ([]byte, error) {
	if v == nil {
		return nil, fmt.Errorf("nil ArmorGirlSkillIntensifyReturn_S2C")
	}
	return proto.Marshal(&ArmorGirlSkillIntensifyReturn_S2C{
		ErrorCode:           proto.Int32(v.ErrorCode),
		ArmorGirl:           v.ArmorGirl,
		Reward:              rewardsToREWARDs(v.Reward),
		Cost:                rewardsToREWARDs(v.Cost),
		ArmorGirlRepository: v.ArmorGirlRepository,
	})
}

func UnmarshalArmorGirlSkillIntensifyReturnRsp(data []byte) (*ArmorGirlSkillIntensifyReturnRsp, error) {
	var m ArmorGirlSkillIntensifyReturn_S2C
	if err := proto.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	var rewards, costs []*Reward
	for _, rw := range m.Reward {
		rewards = append(rewards, rewardFromREWARD(rw))
	}
	for _, c := range m.Cost {
		costs = append(costs, rewardFromREWARD(c))
	}
	return &ArmorGirlSkillIntensifyReturnRsp{
		ErrorCode:           m.GetErrorCode(),
		ArmorGirl:           m.ArmorGirl,
		Reward:              rewards,
		Cost:                costs,
		ArmorGirlRepository: m.ArmorGirlRepository,
	}, nil
}

func UnmarshalArmorGirlRankReturnReq(data []byte) (*ArmorGirlRankReturnReq, error) {
	var m ArmorGirlRankReturn
	if err := protoUnmarshalPartial.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	if m.GetArmorGirlId() == 0 {
		return nil, fmt.Errorf("ArmorGirlRankReturn missing armorGirlId")
	}
	return &ArmorGirlRankReturnReq{
		ArmorGirlID: m.GetArmorGirlId(),
		Confirm:     m.GetConfirm(),
	}, nil
}

func MarshalArmorGirlRankReturnReq(v *ArmorGirlRankReturnReq) ([]byte, error) {
	if v == nil {
		return nil, fmt.Errorf("nil ArmorGirlRankReturn")
	}
	m := &ArmorGirlRankReturn{ArmorGirlId: proto.Int32(v.ArmorGirlID)}
	if v.Confirm != 0 {
		m.Confirm = proto.Int32(v.Confirm)
	}
	return proto.Marshal(m)
}

func MarshalArmorGirlRankReturnRsp(v *ArmorGirlRankReturnRsp) ([]byte, error) {
	if v == nil {
		return nil, fmt.Errorf("nil ArmorGirlRankReturn_S2C")
	}
	var list []*PBRankReturnArmorGirl
	for _, item := range v.ReturnedArmorGirls {
		if item == nil {
			continue
		}
		list = append(list, &PBRankReturnArmorGirl{
			Type:             proto.Int32(item.Type),
			ArmorGirlTableId: proto.Int32(item.ArmorGirlTableID),
			ArmorGirlInfo:    item.ArmorGirlInfo,
		})
	}
	return proto.Marshal(&ArmorGirlRankReturn_S2C{
		ErrorCode:          proto.Int32(v.ErrorCode),
		ArmorGirl:          v.ArmorGirl,
		ReturnedArmorGirls: list,
	})
}

func UnmarshalArmorGirlRankReturnRsp(data []byte) (*ArmorGirlRankReturnRsp, error) {
	var m ArmorGirlRankReturn_S2C
	if err := proto.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	var list []*RankReturnArmorGirl
	for _, item := range m.ReturnedArmorGirls {
		list = append(list, &RankReturnArmorGirl{
			Type:             item.GetType(),
			ArmorGirlTableID: item.GetArmorGirlTableId(),
			ArmorGirlInfo:    item.ArmorGirlInfo,
		})
	}
	return &ArmorGirlRankReturnRsp{
		ErrorCode:          m.GetErrorCode(),
		ArmorGirl:          m.ArmorGirl,
		ReturnedArmorGirls: list,
	}, nil
}

// ============================================================================
// CmdID 4033 TechTreeGetReward（科技树星级奖励领取）
// ============================================================================

// TechTreeGetRewardReq 是 4033 请求：id = TechtreeData_Xls.id，
// TechTreeRewardID = TechtreestarrewardData_Xls.id（必须属于该树 starRewards）。
type TechTreeGetRewardReq struct {
	ID               int32
	TechTreeRewardID int32
}

// TechTreeGetRewardRsp 是 4033 回包：Rewards 只含本次真实发放的 rewardnum。
type TechTreeGetRewardRsp struct {
	ErrorCode int32
	Rewards   []*Reward
}

// UnmarshalTechTreeGetRewardReq 解析 4033 请求（两字段均为 required）。
func UnmarshalTechTreeGetRewardReq(data []byte) (*TechTreeGetRewardReq, error) {
	var m TechTreeGetReward
	if err := protoUnmarshalPartial.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	if m.GetId() == 0 || m.GetTechTreeRewardId() == 0 {
		return nil, fmt.Errorf("TechTreeGetReward missing required id/techTreeRewardId")
	}
	return &TechTreeGetRewardReq{
		ID:               m.GetId(),
		TechTreeRewardID: m.GetTechTreeRewardId(),
	}, nil
}

// MarshalTechTreeGetRewardRsp 编码 4033 回包（field1 errorCode + field2 重复 REWARD）。
func MarshalTechTreeGetRewardRsp(v *TechTreeGetRewardRsp) ([]byte, error) {
	if v == nil {
		return nil, fmt.Errorf("TechTreeGetReward_S2C is nil")
	}
	return proto.Marshal(&TechTreeGetReward_S2C{
		ErrorCode: proto.Int32(v.ErrorCode),
		Rewards:   rewardsToREWARDs(v.Rewards),
	})
}

// ============================================================================
// CmdID 4035 GetTechTree（科技树查询）
// ============================================================================

// GetTechTreeRsp 是 4035 回包：TechTreeInfo 为玩家真实进度（未领取时两个列表均为空）。
type GetTechTreeRsp struct {
	ErrorCode    int32
	TechTreeInfo *TechTreeInfo
}

// MarshalGetTechTreeRsp 编码 4035 回包（field1 errorCode + field2 TECHTREEINFO）。
func MarshalGetTechTreeRsp(v *GetTechTreeRsp) ([]byte, error) {
	if v == nil {
		return nil, fmt.Errorf("GetTechTree_S2C is nil")
	}
	return protoMarshalPartial.Marshal(&GetTechTree_S2C{
		ErrorCode:    proto.Int32(v.ErrorCode),
		TechTreeInfo: v.TechTreeInfo,
	})
}

// MarshalTechTreeInfoPush 编码 4038 TechTree_S2C_Push（body 直接就是 TECHTREEINFO）。
func MarshalTechTreeInfoPush(info *TechTreeInfo) ([]byte, error) {
	if info == nil {
		return nil, fmt.Errorf("TechTreeInfo push payload is nil")
	}
	return proto.Marshal(info)
}
