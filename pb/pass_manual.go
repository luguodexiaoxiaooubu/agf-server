// 通行证域 protobuf 编解码包装（t74：M15 15000s 旧通行证 + M26 310000s 新版通行证），
// 内部委托 Pass.pb.go（protoc 生成）编解码。
package pb

import (
	"google.golang.org/protobuf/proto"
)

// PassLevelReward 对应 PASSLEVELREWARD（Pass.proto:84-93）。
type PassLevelReward struct {
	ID         int32
	PassLevel  string
	BelongPass int32
	RequireExp int32
	WetherBest int32
	LevelNum   int32
	Rewards    []*Reward
}

func passLevelRewardToProto(r *PassLevelReward) *PBPassLevelReward {
	if r == nil {
		return nil
	}
	return &PBPassLevelReward{
		Id:         proto.Int32(r.ID),
		PassLevel:  proto.String(r.PassLevel),
		BelongPass: proto.Int32(r.BelongPass),
		RequireExp: proto.Int32(r.RequireExp),
		WetherBest: proto.Int32(r.WetherBest),
		Rewards:    rewardsToREWARDs(r.Rewards),
		LevelNum:   proto.Int32(r.LevelNum),
	}
}

func passLevelRewardFromProto(r *PBPassLevelReward) *PassLevelReward {
	if r == nil {
		return &PassLevelReward{}
	}
	out := &PassLevelReward{
		ID:         r.GetId(),
		PassLevel:  r.GetPassLevel(),
		BelongPass: r.GetBelongPass(),
		RequireExp: r.GetRequireExp(),
		WetherBest: r.GetWetherBest(),
		LevelNum:   r.GetLevelNum(),
	}
	for _, rw := range r.GetRewards() {
		out.Rewards = append(out.Rewards, rewardFromREWARD(rw))
	}
	return out
}

func passLevelRewardsToProto(rows []*PassLevelReward) []*PBPassLevelReward {
	if len(rows) == 0 {
		return nil
	}
	out := make([]*PBPassLevelReward, 0, len(rows))
	for _, r := range rows {
		if pr := passLevelRewardToProto(r); pr != nil {
			out = append(out, pr)
		}
	}
	return out
}

// MarshalPassLevelReward 编码 PASSLEVELREWARD（全部 required 字段必写）。
func MarshalPassLevelReward(r *PassLevelReward) ([]byte, error) {
	if r == nil {
		return nil, nil
	}
	return proto.Marshal(passLevelRewardToProto(r))
}

// UnmarshalPassLevelReward 解码 PASSLEVELREWARD（测试与回环校验用）。
func UnmarshalPassLevelReward(data []byte) (*PassLevelReward, error) {
	var m PBPassLevelReward
	if err := protoUnmarshalPartial.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return passLevelRewardFromProto(&m), nil
}

// PassEnterEntity 对应 PASSENTERENTITY（旧通行证 15000 的实体，Pass.proto:16-25）。
type PassEnterEntity struct {
	ID                 int32
	CommonID           int32
	PayID              int32
	ReceiveLevel       []int32
	HighPassLevel      []int32
	ReceiveLevelReward []*PassLevelReward
	HighLevelReward    []*PassLevelReward
}

func passEnterEntityToProto(e *PassEnterEntity) *PBPassEnterEntity {
	if e == nil {
		return nil
	}
	return &PBPassEnterEntity{
		Id:                 proto.Int32(e.ID),
		CommonId:           proto.Int32(e.CommonID),
		PayId:              proto.Int32(e.PayID),
		ReceiveLevel:       e.ReceiveLevel,
		HighPassLevel:      e.HighPassLevel,
		ReceiveLevelReward: passLevelRewardsToProto(e.ReceiveLevelReward),
		HighLevelReward:    passLevelRewardsToProto(e.HighLevelReward),
	}
}

// MarshalPassEnterEntity 编码 PASSENTERENTITY。
func MarshalPassEnterEntity(e *PassEnterEntity) ([]byte, error) {
	if e == nil {
		return nil, nil
	}
	return proto.Marshal(passEnterEntityToProto(e))
}

// NowEventPassS2C 对应 15000 NowEventPass_S2C（Pass.proto:61-65）。
type NowEventPassS2C struct {
	ErrorCode       int32
	PassEnterEntity *PassEnterEntity
}

// MarshalNowEventPassS2C 编码 15000 响应。
func MarshalNowEventPassS2C(r *NowEventPassS2C) ([]byte, error) {
	return proto.Marshal(&NowEventPass_S2C{
		ErrorCode:       proto.Int32(r.ErrorCode),
		PassEnterEntity: passEnterEntityToProto(r.PassEnterEntity),
	})
}

// BuyPassS2C 对应 15001 BuyPass_S2C。
type BuyPassS2C struct {
	ErrorCode int32
	PayID     int32
}

// MarshalBuyPassS2C 编码 15001 响应。
func MarshalBuyPassS2C(r *BuyPassS2C) ([]byte, error) {
	return proto.Marshal(&BuyPass_S2C{
		ErrorCode: proto.Int32(r.ErrorCode),
		PayId:     proto.Int32(r.PayID),
	})
}

// ReceiveLevelRewardS2C 对应 15002 / 310002 ReceiveLevelReward_S2C。
type ReceiveLevelRewardS2C struct {
	ErrorCode int32
	Rewards   []*Reward
	LevelID   int32
}

// MarshalReceiveLevelRewardS2C 编码 15002 响应。
func MarshalReceiveLevelRewardS2C(r *ReceiveLevelRewardS2C) ([]byte, error) {
	return proto.Marshal(&ReceiveLevelReward_S2C{
		ErrorCode: proto.Int32(r.ErrorCode),
		Rewards:   rewardsToREWARDs(r.Rewards),
		LevelId:   proto.Int32(r.LevelID),
	})
}

// BatchReceiveS2C 对应 15004 BatchReceive_S2C / 310003 NewBatchReceive_S2C。
type BatchReceiveS2C struct {
	ErrorCode int32
	Rewards   []*Reward
	LevelIDs  []int32
}

// MarshalBatchReceiveS2C 编码批量领取响应（proto2 repeated int32 默认 unpacked）。
func MarshalBatchReceiveS2C(r *BatchReceiveS2C) ([]byte, error) {
	return proto.Marshal(&BatchReceive_S2C{
		ErrorCode: proto.Int32(r.ErrorCode),
		Rewards:   rewardsToREWARDs(r.Rewards),
		LevelId:   r.LevelIDs,
	})
}

// BuyLevelS2C 对应 15003 BuyLevel_S2C / 310005 BuyLevelNew_S2C（errorCode=1, exp=2）。
type BuyLevelS2C struct {
	ErrorCode int32
	Exp       int32
}

// MarshalBuyLevelS2C 编码购买等级响应。
func MarshalBuyLevelS2C(r *BuyLevelS2C) ([]byte, error) {
	return proto.Marshal(&BuyLevel_S2C{
		ErrorCode: proto.Int32(r.ErrorCode),
		Exp:       proto.Int32(r.Exp),
	})
}

// BattlePassTaskInfo 对应 BATTLEPASSTASKINFO（Pass.proto:142-151）。
type BattlePassTaskInfo struct {
	TaskID      int32
	CurSchedule int32
	MaxSchedule int32
	State       int32
	Time        int32
	Type        int32
	OpenTime    int32
}

func battlePassTaskInfoToProto(t *BattlePassTaskInfo) *PBBattlePassTaskInfo {
	if t == nil {
		return nil
	}
	return &PBBattlePassTaskInfo{
		TaskId:      proto.Int32(t.TaskID),
		CurSchedule: proto.Int32(t.CurSchedule),
		MaxSchedule: proto.Int32(t.MaxSchedule),
		State:       proto.Int32(t.State),
		Time:        proto.Int32(t.Time),
		Type:        proto.Int32(t.Type),
		OpenTime:    proto.Int32(t.OpenTime),
	}
}

// NewPassEnterEntity 对应 NEWPASSENTERENTITY（Pass.proto:166-179）。
type NewPassEnterEntity struct {
	GroupID              int32
	CommonID             int32
	HighID               int32
	SuperID              int32
	ReceiveLevel         []int32
	HighPassLevel        []int32
	SuperfinePassLevel   []int32
	ReceiveLevelReward   []*PassLevelReward
	HighLevelReward      []*PassLevelReward
	SuperfineLevelReward []*PassLevelReward
	TaskList             []*BattlePassTaskInfo
}

func newPassEnterEntityToProto(e *NewPassEnterEntity) *PBNewPassEnterEntity {
	if e == nil {
		return nil
	}
	out := &PBNewPassEnterEntity{
		GroupId:              proto.Int32(e.GroupID),
		CommonId:             proto.Int32(e.CommonID),
		HighId:               proto.Int32(e.HighID),
		SuperId:              proto.Int32(e.SuperID),
		ReceiveLevel:         e.ReceiveLevel,
		HighPassLevel:        e.HighPassLevel,
		SuperfinePassLevel:   e.SuperfinePassLevel,
		ReceiveLevelReward:   passLevelRewardsToProto(e.ReceiveLevelReward),
		HighLevelReward:      passLevelRewardsToProto(e.HighLevelReward),
		SuperfineLevelReward: passLevelRewardsToProto(e.SuperfineLevelReward),
	}
	for _, t := range e.TaskList {
		if pt := battlePassTaskInfoToProto(t); pt != nil {
			out.TaskList = append(out.TaskList, pt)
		}
	}
	return out
}

// MarshalNewPassEnterEntity 编码 NEWPASSENTERENTITY。
func MarshalNewPassEnterEntity(e *NewPassEnterEntity) ([]byte, error) {
	if e == nil {
		return nil, nil
	}
	return proto.Marshal(newPassEnterEntityToProto(e))
}

// GetNowEventPassS2C 对应 310001（Pass.proto:184-188）。
type GetNowEventPassS2C struct {
	ErrorCode       int32
	PassEnterEntity *NewPassEnterEntity
}

// MarshalGetNowEventPassS2C 编码 310001 响应。
func MarshalGetNowEventPassS2C(r *GetNowEventPassS2C) ([]byte, error) {
	return proto.Marshal(&GetNowEventPass_S2C{
		ErrorCode:       proto.Int32(r.ErrorCode),
		PassEnterEntity: newPassEnterEntityToProto(r.PassEnterEntity),
	})
}

// BuyPassNewS2C 对应 310004 BuyPassNew_S2C（Pass.proto:194-200）。
type BuyPassNewS2C struct {
	ErrorCode  int32
	RewardList []*Reward
	HighID     int32
	SuperID    int32
}

// MarshalBuyPassNewS2C 编码 310004 响应。
func MarshalBuyPassNewS2C(r *BuyPassNewS2C) ([]byte, error) {
	return proto.Marshal(&BuyPassNew_S2C{
		ErrorCode:  proto.Int32(r.ErrorCode),
		RewardList: rewardsToREWARDs(r.RewardList),
		HighId:     proto.Int32(r.HighID),
		SuperId:    proto.Int32(r.SuperID),
	})
}

// GetLevelListRewardsS2C 对应 310006（Pass.proto:229-233）。
type GetLevelListRewardsS2C struct {
	ErrorCode        int32
	LevelListRewards []*PassLevelReward
}

// MarshalGetLevelListRewardsS2C 编码 310006 响应。
func MarshalGetLevelListRewardsS2C(r *GetLevelListRewardsS2C) ([]byte, error) {
	return proto.Marshal(&GetLevelListRewards_S2C{
		ErrorCode:        proto.Int32(r.ErrorCode),
		LevelListRewards: passLevelRewardsToProto(r.LevelListRewards),
	})
}

// PassNewConfig 对应 PASSNEWCONFIG（Pass.proto:234-241）。
type PassNewConfig struct {
	ID           int32
	PassTitle    string
	PassIcon     string
	PurchaseCost int32
	ExtraMoney   int32
	PassType     int32
}

func passNewConfigToProto(c *PassNewConfig) *PBPassNewConfig {
	if c == nil {
		return nil
	}
	return &PBPassNewConfig{
		Id:           proto.Int32(c.ID),
		PassTitle:    proto.String(c.PassTitle),
		PassIcon:     proto.String(c.PassIcon),
		PurchaseCost: proto.Int32(c.PurchaseCost),
		ExtraMoney:   proto.Int32(c.ExtraMoney),
		PassType:     proto.Int32(c.PassType),
	}
}

// GetPassNewGroupConfigS2C 对应 310007（Pass.proto:246-271）。
type GetPassNewGroupConfigS2C struct {
	GroupID            int32
	AdBg               string
	PassBg             string
	PassBanner         string
	AchieveLevels      int32
	SuperReward1       int32
	SuperRewardAmount1 int32
	SuperReward2       int32
	SuperRewardAmount2 int32
	SuperReward3       int32
	SuperRewardAmount3 int32
	PassRewardBg       string
	OpenTime           int32
	EndTime            int32
	PassNewConfigs     []*PassNewConfig
	LevelCost          int32
	ErrorCode          int32
	PassTask           int32
	PassbuyStore       int32
	PassStore          []int32
	ExpID              int32
	SuperRewardI18n    string
	BpShopTopPanel     string
	BpShopTopBg        string
}

func getPassNewGroupConfigToProto(r *GetPassNewGroupConfigS2C) *GetPassNewGroupConfig_S2C {
	if r == nil {
		return nil
	}
	out := &GetPassNewGroupConfig_S2C{
		GroupId:            proto.Int32(r.GroupID),
		AdBg:               proto.String(r.AdBg),
		PassBg:             proto.String(r.PassBg),
		PassBanner:         proto.String(r.PassBanner),
		AchieveLevels:      proto.Int32(r.AchieveLevels),
		SuperReward1:       proto.Int32(r.SuperReward1),
		SuperRewardAmount1: proto.Int32(r.SuperRewardAmount1),
		SuperReward2:       proto.Int32(r.SuperReward2),
		SuperRewardAmount2: proto.Int32(r.SuperRewardAmount2),
		SuperReward3:       proto.Int32(r.SuperReward3),
		SuperRewardAmount3: proto.Int32(r.SuperRewardAmount3),
		PassRewardBg:       proto.String(r.PassRewardBg),
		OpenTime:           proto.Int32(r.OpenTime),
		EndTime:            proto.Int32(r.EndTime),
		LevelCost:          proto.Int32(r.LevelCost),
		ErrorCode:          proto.Int32(r.ErrorCode),
		PassTask:           proto.Int32(r.PassTask),
		PassbuyStore:       proto.Int32(r.PassbuyStore),
		PassStore:          r.PassStore,
		ExpId:              proto.Int32(r.ExpID),
	}
	for _, c := range r.PassNewConfigs {
		if pc := passNewConfigToProto(c); pc != nil {
			out.PassNewConfigs = append(out.PassNewConfigs, pc)
		}
	}
	if r.SuperRewardI18n != "" {
		out.SuperRewardi18N = proto.String(r.SuperRewardI18n)
	}
	if r.BpShopTopPanel != "" {
		out.BpShopTopPanel = proto.String(r.BpShopTopPanel)
	}
	if r.BpShopTopBg != "" {
		out.BpShopTopBg = proto.String(r.BpShopTopBg)
	}
	return out
}

// MarshalGetPassNewGroupConfigS2C 编码 310007 响应（required errorCode=17 必写）。
func MarshalGetPassNewGroupConfigS2C(r *GetPassNewGroupConfigS2C) ([]byte, error) {
	return proto.Marshal(getPassNewGroupConfigToProto(r))
}

// GetBattlePassTaskRewardS2C 对应 310008（Pass.proto:156-161）。
type GetBattlePassTaskRewardS2C struct {
	ErrorCode int32
	TaskInfo  []*BattlePassTaskInfo
	Rewards   []*Reward
}

// MarshalGetBattlePassTaskRewardS2C 编码 310008 响应。
func MarshalGetBattlePassTaskRewardS2C(r *GetBattlePassTaskRewardS2C) ([]byte, error) {
	msg := &GetBattlePassTaskReward_S2C{
		ErrorCode: proto.Int32(r.ErrorCode),
		Rewards:   rewardsToREWARDs(r.Rewards),
	}
	for _, t := range r.TaskInfo {
		if pt := battlePassTaskInfoToProto(t); pt != nil {
			msg.TaskInfo = append(msg.TaskInfo, pt)
		}
	}
	return proto.Marshal(msg)
}

// BattlePassTaskPush 对应 310009（Pass.proto:162-165）。
type BattlePassTaskPush struct {
	TaskInfo []*BattlePassTaskInfo
}

// MarshalBattlePassTaskPush 编码 310009 推送。
func MarshalBattlePassTaskPush(r *BattlePassTaskPush) ([]byte, error) {
	msg := &PBBattlePassTaskPush{}
	for _, t := range r.TaskInfo {
		if pt := battlePassTaskInfoToProto(t); pt != nil {
			msg.TaskInfo = append(msg.TaskInfo, pt)
		}
	}
	return proto.Marshal(msg)
}

// BattlePassPush 对应 310000（Pass.proto:273-276，两字段均 required）。
type BattlePassPush struct {
	MainInfo *NewPassEnterEntity
	Config   *GetPassNewGroupConfigS2C
}

// MarshalBattlePassPush 编码 310000 推送。
func MarshalBattlePassPush(r *BattlePassPush) ([]byte, error) {
	msg := &PBBattlePassPush{
		MainInfo: newPassEnterEntityToProto(r.MainInfo),
		Config:   getPassNewGroupConfigToProto(r.Config),
	}
	return protoMarshalPartial.Marshal(msg)
}
