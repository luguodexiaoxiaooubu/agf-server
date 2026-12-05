// 委托生成结构体，来源 Cmd 4004 / 4005（ArmorGirlAndEquip.pb.go / PlayerAndMall.pb.go）。
package pb

import (
	"errors"

	"google.golang.org/protobuf/proto"
)

// CmdArmorGirlUpSkill CmdID 4004：战姬技能升级。
const CmdArmorGirlUpSkill int32 = 4004

// CmdArmorGirlWearAndTearEquip CmdID 4005：战姬穿戴/卸下装备。
const CmdArmorGirlWearAndTearEquip int32 = 4005

// ArmorGirlUpSkillReq == ArmorGirlUpSkill (4004 Req)
type ArmorGirlUpSkillReq struct {
	ID      int32 // field 1: 战姬实例 id
	SkillID int32 // field 2: 技能 id
}

// GetID 返回战姬实例 id。
func (r *ArmorGirlUpSkillReq) GetID() int32 {
	if r == nil {
		return 0
	}
	return r.ID
}

// GetSkillID 返回技能 id。
func (r *ArmorGirlUpSkillReq) GetSkillID() int32 {
	if r == nil {
		return 0
	}
	return r.SkillID
}

// ArmorGirlSkillInfo == ARMORGIRLSKILL
type ArmorGirlSkillInfo struct {
	ID         int32  // field 1: skillId（当前新等级对应配置 id）
	Level      int32  // field 2: 技能等级
	UpdateTime string // field 3: 更新时间戳（字符串，可空）
}

// ArmorGirlUpSkillRsp == ArmorGirlUpSkill_s2c (4004 Rsp)
type ArmorGirlUpSkillRsp struct {
	ErrorCode int32               // field 1
	ID        int32               // field 2: 战姬实例 id
	Skill     *ArmorGirlSkillInfo // field 3: 升级后的技能对象
}

// ArmorGirlWearAndTearEquipReq == ArmorGirlWearAndTearEquip (4005 Req)
type ArmorGirlWearAndTearEquipReq struct {
	ID     int32   // field 1: 战姬实例 id
	Equips []int32 // field 2: 6 槽装备实例 id 数组（0 表示空槽）
}

// GetID 返回战姬实例 id。
func (r *ArmorGirlWearAndTearEquipReq) GetID() int32 {
	if r == nil {
		return 0
	}
	return r.ID
}

// GetEquips 返回装备槽位数组。
func (r *ArmorGirlWearAndTearEquipReq) GetEquips() []int32 {
	if r == nil {
		return nil
	}
	return r.Equips
}

// ArmorGirlWearAndTearEquipRsp == ArmorGirlWearAndTearEquip_s2c (4005 Rsp)
type ArmorGirlWearAndTearEquipRsp struct {
	ErrorCode int32            // field 1
	Info      []*ArmorGirlInfo // field 2
	Equips    []*Equip         // field 3
}

// UnmarshalArmorGirlUpSkillReq 解析 4004 请求。
func UnmarshalArmorGirlUpSkillReq(data []byte) (*ArmorGirlUpSkillReq, error) {
	req := &ArmorGirlUpSkillReq{}
	if len(data) == 0 {
		return req, nil
	}
	var m ArmorGirlUpSkill
	if err := protoUnmarshalPartial.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	req.ID = m.GetId()
	req.SkillID = m.GetSkillId()
	return req, nil
}

// UnmarshalArmorGirlWearAndTearEquipReq 解析 4005 请求。
func UnmarshalArmorGirlWearAndTearEquipReq(data []byte) (*ArmorGirlWearAndTearEquipReq, error) {
	req := &ArmorGirlWearAndTearEquipReq{}
	if len(data) == 0 {
		return req, nil
	}
	var m ArmorGirlWearAndTearEquip
	if err := protoUnmarshalPartial.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	req.ID = m.GetId()
	req.Equips = m.Equips
	return req, nil
}

// MarshalArmorGirlUpSkillRsp 序列化 4004 回包。
func MarshalArmorGirlUpSkillRsp(rsp *ArmorGirlUpSkillRsp) ([]byte, error) {
	if rsp == nil {
		return nil, errors.New("pb: nil ArmorGirlUpSkillRsp")
	}
	out := &ArmorGirlUpSkillS2C{
		ErrorCode: proto.Int32(rsp.ErrorCode),
	}
	if rsp.ID != 0 {
		out.Id = proto.Int32(rsp.ID)
	}
	if rsp.Skill != nil {
		sk := &ArmorGirlSkill{
			Id:    proto.Int32(rsp.Skill.ID),
			Level: proto.Int32(rsp.Skill.Level),
		}
		if rsp.Skill.UpdateTime != "" {
			sk.UpdateTime = proto.String(rsp.Skill.UpdateTime)
		}
		out.Skill = sk
	}
	return protoMarshalPartial.Marshal(out)
}

// MarshalArmorGirlWearAndTearEquipRsp 序列化 4005 回包。
func MarshalArmorGirlWearAndTearEquipRsp(rsp *ArmorGirlWearAndTearEquipRsp) ([]byte, error) {
	if rsp == nil {
		return nil, errors.New("pb: nil ArmorGirlWearAndTearEquipRsp")
	}
	infos := make([]*ArmorGirlInfo, 0, len(rsp.Info))
	for _, info := range rsp.Info {
		if info != nil {
			infos = append(infos, info)
		}
	}
	equips := make([]*Equip, 0, len(rsp.Equips))
	for _, e := range rsp.Equips {
		if e != nil {
			equips = append(equips, e)
		}
	}
	return proto.Marshal(&ArmorGirlWearAndTearEquipS2C{
		ErrorCode: proto.Int32(rsp.ErrorCode),
		Info:      infos,
		Equips:    equips,
	})
}
