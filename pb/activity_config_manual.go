// Cmd 12014 ActivityConfigsPush 包装，内部委托 Activity.pb.go / Pass.pb.go。
package pb

import (
	"errors"

	"google.golang.org/protobuf/proto"
)

// ActivitySignReward == Activity.proto SIGNREWARD(:212-218)
type ActivitySignReward struct {
	ID          int32     // field 1 required
	SignID      int32     // field 2 required
	Note        string    // field 3 optional
	Description string    // field 4 optional
	Rewards     []*Reward // field 5 repeated REWARD
}

// ActivityConfig == Activity.proto ACTIVITYCONFIG(:220-240)
type ActivityConfig struct {
	ID           int32                 // field 1 required
	Name         string                // field 2 required
	IsOpen       int32                 // field 3 required
	OpenTime     int32                 // field 4 required
	OverTime     int32                 // field 5 required
	ActivityType int32                 // field 6 required
	Title        string                // field 7 optional
	Sort         int32                 // field 8 optional
	TemplateID   int32                 // field 9 optional
	SignReward   []*ActivitySignReward // field 10 repeated SIGNREWARD
	PassConfig   []*ActivityPassConfig // field 14 repeated PASSCONFIG
	Bg1          string                // field 15 optional
	Bg2          string                // field 16 optional
	Bg3          string                // field 17 optional
	Bg4          string                // field 18 optional
	TitleSet     bool                  // field 7 presence
	SortSet      bool                  // field 8 presence
	TemplateSet  bool                  // field 9 presence
	Bg1Set       bool                  // field 15 presence
	Bg2Set       bool                  // field 16 presence
	Bg3Set       bool                  // field 17 presence
	Bg4Set       bool                  // field 18 presence
}

// ActivityPassConfig == Pass.proto PASSCONFIG(:94-106)
type ActivityPassConfig struct {
	ID                  int32                      // field 1 required
	PassTitle           string                     // field 2 required
	PassType            int32                      // field 3 required
	PassIcon            string                     // field 4 required
	PurchaseCost        int32                      // field 5 required
	ExtraMoney          int32                      // field 6 required
	ExpPromote          int32                      // field 7 required
	AchieveLevels       int32                      // field 8 required
	PurchaseReward      []*Reward                  // field 9 repeated REWARD
	PassLevelReward     []*ActivityPassLevelReward // field 10 repeated PASSLEVELREWARD
	PurchaseRewardTitle string                     // field 11 optional
	PurchaseTitleSet    bool                       // field 11 presence
}

// ActivityPassLevelReward == Pass.proto PASSLEVELREWARD(:80-92)
type ActivityPassLevelReward struct {
	ID         int32     // field 1 required
	PassLevel  string    // field 2 required
	BelongPass int32     // field 3 required
	RequireExp int32     // field 4 required
	WetherBest int32     // field 5 required
	Rewards    []*Reward // field 6 repeated REWARD
	LevelNum   int32     // field 7 required
}

// ActivityConfigsS2C == Activity.proto ActivityConfigs_S2C(:242-245)
type ActivityConfigsS2C struct {
	ErrorCode      int32             // field 1 required
	ActivityConfig []*ActivityConfig // field 2 repeated ACTIVITYCONFIG
}

// 客户端 CONST.ACTIVITY_TYPE（client_dump/lua/Common/CONST.lua:1385-1389）。
const (
	ActivityTypeSignin   int32 = 1
	ActivityTypePassport int32 = 2
	ActivityTypeDrawcard int32 = 6
)

// 客户端 CONST.SIGN_TYPE（client_dump/lua/Common/CONST.lua:1391-1406）。
const (
	SignTypeSeven  int32 = 1
	SignTypeThirty int32 = 2
)

func activitySignRewardToProto(r *ActivitySignReward) (*SignReward, error) {
	if r == nil {
		return nil, errors.New("nil ActivitySignReward")
	}
	out := &SignReward{
		Id:      proto.Int32(r.ID),
		SignId:  proto.Int32(r.SignID),
		Rewards: rewardsToREWARDs(r.Rewards),
	}
	if r.Note != "" {
		out.Note = proto.String(r.Note)
	}
	if r.Description != "" {
		out.Description = proto.String(r.Description)
	}
	return out, nil
}

func activitySignRewardFromProto(r *SignReward) *ActivitySignReward {
	if r == nil {
		return &ActivitySignReward{}
	}
	out := &ActivitySignReward{
		ID:          r.GetId(),
		SignID:      r.GetSignId(),
		Note:        r.GetNote(),
		Description: r.GetDescription(),
	}
	for _, rw := range r.GetRewards() {
		out.Rewards = append(out.Rewards, rewardFromREWARD(rw))
	}
	return out
}

func activityPassLevelRewardToProto(l *ActivityPassLevelReward) (*PBPassLevelReward, error) {
	if l == nil {
		return nil, errors.New("nil ActivityPassLevelReward")
	}
	return &PBPassLevelReward{
		Id:         proto.Int32(l.ID),
		PassLevel:  proto.String(l.PassLevel),
		BelongPass: proto.Int32(l.BelongPass),
		RequireExp: proto.Int32(l.RequireExp),
		WetherBest: proto.Int32(l.WetherBest),
		Rewards:    rewardsToREWARDs(l.Rewards),
		LevelNum:   proto.Int32(l.LevelNum),
	}, nil
}

func activityPassLevelRewardFromProto(l *PBPassLevelReward) *ActivityPassLevelReward {
	if l == nil {
		return &ActivityPassLevelReward{}
	}
	out := &ActivityPassLevelReward{
		ID:         l.GetId(),
		PassLevel:  l.GetPassLevel(),
		BelongPass: l.GetBelongPass(),
		RequireExp: l.GetRequireExp(),
		WetherBest: l.GetWetherBest(),
		LevelNum:   l.GetLevelNum(),
	}
	for _, rw := range l.GetRewards() {
		out.Rewards = append(out.Rewards, rewardFromREWARD(rw))
	}
	return out
}

func activityPassConfigToProto(p *ActivityPassConfig) (*PassConfig, error) {
	if p == nil {
		return nil, errors.New("nil ActivityPassConfig")
	}
	out := &PassConfig{
		Id:             proto.Int32(p.ID),
		PassTitle:      proto.String(p.PassTitle),
		PassType:       proto.Int32(p.PassType),
		PassIcon:       proto.String(p.PassIcon),
		PurchaseCost:   proto.Int32(p.PurchaseCost),
		ExtraMoney:     proto.Int32(p.ExtraMoney),
		ExpPromote:     proto.Int32(p.ExpPromote),
		AchieveLevels:  proto.Int32(p.AchieveLevels),
		PurchaseReward: rewardsToREWARDs(p.PurchaseReward),
	}
	for _, lr := range p.PassLevelReward {
		if lr == nil {
			continue
		}
		plr, err := activityPassLevelRewardToProto(lr)
		if err != nil {
			return nil, err
		}
		out.PassLevelReward = append(out.PassLevelReward, plr)
	}
	if p.PurchaseTitleSet {
		out.PurchaseRewardTitle = proto.String(p.PurchaseRewardTitle)
	}
	return out, nil
}

func activityPassConfigFromProto(p *PassConfig) *ActivityPassConfig {
	if p == nil {
		return &ActivityPassConfig{}
	}
	out := &ActivityPassConfig{
		ID:            p.GetId(),
		PassTitle:     p.GetPassTitle(),
		PassType:      p.GetPassType(),
		PassIcon:      p.GetPassIcon(),
		PurchaseCost:  p.GetPurchaseCost(),
		ExtraMoney:    p.GetExtraMoney(),
		ExpPromote:    p.GetExpPromote(),
		AchieveLevels: p.GetAchieveLevels(),
	}
	for _, rw := range p.GetPurchaseReward() {
		out.PurchaseReward = append(out.PurchaseReward, rewardFromREWARD(rw))
	}
	for _, lr := range p.GetPassLevelReward() {
		out.PassLevelReward = append(out.PassLevelReward, activityPassLevelRewardFromProto(lr))
	}
	if p.PurchaseRewardTitle != nil {
		out.PurchaseRewardTitle, out.PurchaseTitleSet = *p.PurchaseRewardTitle, true
	}
	return out
}

func activityConfigToProto(c *ActivityConfig) (*PBActivityConfig, error) {
	if c == nil {
		return nil, errors.New("nil ActivityConfig")
	}
	out := &PBActivityConfig{
		Id:           proto.Int32(c.ID),
		Name:         proto.String(c.Name),
		IsOpen:       proto.Int32(c.IsOpen),
		OpenTime:     proto.Int32(c.OpenTime),
		OverTime:     proto.Int32(c.OverTime),
		ActivityType: proto.Int32(c.ActivityType),
	}
	if c.TitleSet {
		out.Title = proto.String(c.Title)
	}
	if c.SortSet {
		out.Sort = proto.Int32(c.Sort)
	}
	if c.TemplateSet {
		out.TemplateId = proto.Int32(c.TemplateID)
	}
	for _, sr := range c.SignReward {
		if sr == nil {
			continue
		}
		psr, err := activitySignRewardToProto(sr)
		if err != nil {
			return nil, err
		}
		out.SignReward = append(out.SignReward, psr)
	}
	for _, pc := range c.PassConfig {
		if pc == nil {
			continue
		}
		ppc, err := activityPassConfigToProto(pc)
		if err != nil {
			return nil, err
		}
		out.PassConfig = append(out.PassConfig, ppc)
	}
	if c.Bg1Set {
		out.Bg1 = proto.String(c.Bg1)
	}
	if c.Bg2Set {
		out.Bg2 = proto.String(c.Bg2)
	}
	if c.Bg3Set {
		out.Bg3 = proto.String(c.Bg3)
	}
	if c.Bg4Set {
		out.Bg4 = proto.String(c.Bg4)
	}
	return out, nil
}

func activityConfigFromProto(c *PBActivityConfig) *ActivityConfig {
	if c == nil {
		return &ActivityConfig{}
	}
	out := &ActivityConfig{
		ID:           c.GetId(),
		Name:         c.GetName(),
		IsOpen:       c.GetIsOpen(),
		OpenTime:     c.GetOpenTime(),
		OverTime:     c.GetOverTime(),
		ActivityType: c.GetActivityType(),
	}
	if c.Title != nil {
		out.Title, out.TitleSet = *c.Title, true
	}
	if c.Sort != nil {
		out.Sort, out.SortSet = *c.Sort, true
	}
	if c.TemplateId != nil {
		out.TemplateID, out.TemplateSet = *c.TemplateId, true
	}
	for _, sr := range c.GetSignReward() {
		out.SignReward = append(out.SignReward, activitySignRewardFromProto(sr))
	}
	for _, pc := range c.GetPassConfig() {
		out.PassConfig = append(out.PassConfig, activityPassConfigFromProto(pc))
	}
	if c.Bg1 != nil {
		out.Bg1, out.Bg1Set = *c.Bg1, true
	}
	if c.Bg2 != nil {
		out.Bg2, out.Bg2Set = *c.Bg2, true
	}
	if c.Bg3 != nil {
		out.Bg3, out.Bg3Set = *c.Bg3, true
	}
	if c.Bg4 != nil {
		out.Bg4, out.Bg4Set = *c.Bg4, true
	}
	return out
}

// MarshalActivityConfigsS2C 编码 12014 ActivityConfigs_S2C。
func MarshalActivityConfigsS2C(rsp *ActivityConfigsS2C) ([]byte, error) {
	if rsp == nil {
		return nil, errors.New("nil ActivityConfigsS2C")
	}
	msg := &ActivityConfigs_S2C{
		ErrorCode: proto.Int32(rsp.ErrorCode),
	}
	for _, c := range rsp.ActivityConfig {
		if c == nil {
			continue
		}
		pc, err := activityConfigToProto(c)
		if err != nil {
			return nil, err
		}
		msg.ActivityConfig = append(msg.ActivityConfig, pc)
	}
	return proto.Marshal(msg)
}

// UnmarshalActivityConfigsS2C 解码 12014 ActivityConfigs_S2C。
func UnmarshalActivityConfigsS2C(data []byte) (*ActivityConfigsS2C, error) {
	var m ActivityConfigs_S2C
	if err := protoUnmarshalPartial.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	rsp := &ActivityConfigsS2C{
		ErrorCode: m.GetErrorCode(),
	}
	for _, c := range m.GetActivityConfig() {
		rsp.ActivityConfig = append(rsp.ActivityConfig, activityConfigFromProto(c))
	}
	return rsp, nil
}
