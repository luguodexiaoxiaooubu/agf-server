// 1002/1004 编队名与出战编队替换委托 ArmorGirlAndEquip.pb.go（FormationName / FormationReplace）；
// 1006/1008 自动战斗技能方案顶层消息缺失于 PlayerAndMall.proto，保留轻量 wire 编码。
package pb

import (
	"fmt"

	"google.golang.org/protobuf/proto"
)

// FormationNameReq == FormationName (1002 Req)。
type FormationNameReq struct {
	SquadID   int32  // field 1
	SquadName string // field 2
}

// UnmarshalFormationNameReq 解析 1002 Req。
func UnmarshalFormationNameReq(data []byte) (*FormationNameReq, error) {
	out := &FormationNameReq{}
	if len(data) == 0 {
		return out, nil
	}
	var m FormationName
	if err := protoUnmarshalPartial.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("FormationName: %w", err)
	}
	out.SquadID = m.GetSquadId()
	out.SquadName = m.GetSquadName()
	return out, nil
}

// MarshalFormationNameRsp 编码 1002 Rsp（单队快照；snapshot 可为 nil 即不带）。
func MarshalFormationNameRsp(errorCode int32, snapshot *SquadFormation) ([]byte, error) {
	return proto.Marshal(&FormationName_S2C{
		ErrorCode:      proto.Int32(errorCode),
		SquadFormation: snapshot,
	})
}

// FormationSlotReq == ARMORGIRLFORMATION 单槽（1004 Req 嵌套）。
type FormationSlotReq struct {
	Position       int32 // field 1
	ArmorGirlID    int32 // field 2：战姬实例 GUID（SetSquadData :105 语义）
	IsMain         bool  // field 3
	AutoSkillIndex int32 // field 4
}

// FormationSquadReq == SQUADFORMATION 单队（1004 Req 嵌套）。
type FormationSquadReq struct {
	SquadID   int32               // field 1
	SquadName string              // field 2（客户端恒空，服务端保名，见 storage）
	Slots     []*FormationSlotReq // field 3
	Assist    []int32             // field 4（好友助战 ID，原样透传）
}

// FormationReplaceReq == FormationReplace (1004 Req)。
type FormationReplaceReq struct {
	Squads []*FormationSquadReq // field 1 repeated
}

// UnmarshalFormationReplaceReq 解析 1004 Req（含嵌套编队/槽位）。
func UnmarshalFormationReplaceReq(data []byte) (*FormationReplaceReq, error) {
	out := &FormationReplaceReq{}
	if len(data) == 0 {
		return out, nil
	}
	var m FormationReplace
	if err := protoUnmarshalPartial.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("FormationReplace: %w", err)
	}
	for _, s := range m.SquadFormation {
		sq := &FormationSquadReq{
			SquadID:   s.GetSquadId(),
			SquadName: s.GetSquadName(),
			Assist:    s.Assist,
		}
		for _, ag := range s.ArmorGirlSet {
			sq.Slots = append(sq.Slots, &FormationSlotReq{
				Position:       ag.GetPosition(),
				ArmorGirlID:    ag.GetArmorGirlId(),
				IsMain:         ag.GetIsMain(),
				AutoSkillIndex: ag.GetAutoSkillIndex(),
			})
		}
		out.Squads = append(out.Squads, sq)
	}
	return out, nil
}

// MarshalFormationReplaceRsp 编码 1004 Rsp（所涉编队全量快照，成功/失败均带）。
func MarshalFormationReplaceRsp(errorCode int32, snapshots []*SquadFormation) ([]byte, error) {
	var list []*SquadFormation
	for _, s := range snapshots {
		if s != nil {
			list = append(list, s)
		}
	}
	return proto.Marshal(&FormationReplace_S2C{
		ErrorCode:      proto.Int32(errorCode),
		SquadFormation: list,
	})
}

// GetAgAutoSkillReq == GetAgAutoSkillC2S (1006 Req)。
type GetAgAutoSkillReq struct {
	AgTableID int32 // field 1：战姬表 ID
}

// UnmarshalGetAgAutoSkillReq 解析 1006 Req。
func UnmarshalGetAgAutoSkillReq(data []byte) (*GetAgAutoSkillReq, error) {
	out := &GetAgAutoSkillReq{}
	if len(data) == 0 {
		return out, nil
	}
	f, err := ParseFields(data)
	if err != nil {
		return nil, fmt.Errorf("GetAgAutoSkill: %w", err)
	}
	out.AgTableID = f.Int32(1)
	return out, nil
}

// AutoSkillEntry 1006 回包单条目。
type AutoSkillEntry struct {
	ID          int32 // field 1：战姬表 ID
	Index       int32 // field 2：预设序号（1-4）
	SkillConfig []*SkillConfig
	Change      int32  // field 4：0=未自定义
	Use         int32  // field 5：该计划是否启用
	Name        string // field 6：预设名（默认空串）
}

// MarshalGetAgAutoSkillRsp 编码 1006 Rsp。
func MarshalGetAgAutoSkillRsp(errorCode, agTableID int32, entries []*AutoSkillEntry) ([]byte, error) {
	b := NewWireBuf(128)
	b.Varint(1, int64(errorCode))
	b.Varint(2, int64(agTableID))
	for _, e := range entries {
		if e == nil {
			continue
		}
		sub := NewWireBuf(32)
		sub.Varint(1, int64(e.ID))
		sub.Varint(2, int64(e.Index))
		for _, sc := range e.SkillConfig {
			if sc == nil {
				continue
			}
			raw, err := proto.Marshal(sc)
			if err != nil {
				return nil, fmt.Errorf("GetAgAutoSkill skillConfig: %w", err)
			}
			sub.Msg(3, raw)
		}
		sub.Varint(4, int64(e.Change))
		sub.Varint(5, int64(e.Use))
		if e.Name != "" {
			sub.String(6, e.Name)
		}
		b.Msg(3, sub.Bytes())
	}
	return b.Bytes(), nil
}

// SetAgAutoSkillIndexNameReq == SetAgAutoSkillIndexNameC2S (1008 Req，全 optional)。
type SetAgAutoSkillIndexNameReq struct {
	AgTableID int32  // field 1
	Index     int32  // field 2
	IndexName string // field 3
}

// UnmarshalSetAgAutoSkillIndexNameReq 解析 1008 Req。
func UnmarshalSetAgAutoSkillIndexNameReq(data []byte) (*SetAgAutoSkillIndexNameReq, error) {
	out := &SetAgAutoSkillIndexNameReq{}
	if len(data) == 0 {
		return out, nil
	}
	f, err := ParseFields(data)
	if err != nil {
		return nil, fmt.Errorf("SetAgAutoSkillIndexName: %w", err)
	}
	out.AgTableID = f.Int32(1)
	out.Index = f.Int32(2)
	out.IndexName = f.String(3)
	return out, nil
}

// MarshalSetAgAutoSkillIndexNameRsp 编码 1008 Rsp（仅 errorCode）。
func MarshalSetAgAutoSkillIndexNameRsp(errorCode int32) ([]byte, error) {
	b := NewWireBuf(8)
	b.Varint(1, int64(errorCode))
	return b.Bytes(), nil
}
