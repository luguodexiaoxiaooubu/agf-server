// 手工编解码：6027 BuyEventQuest / 6034 TeamRecommend / 10115 RechargeItem（t2 编队与前往作战闭环）。
//
// 为什么手写：这三条在 pb_to_proto 还原时丢了 message 声明，protoc 生成物里只有
// CmdEnum 枚举（CmdDefine.pb.go:71/211/218），没有对应的 *_S2C 结构体。字段号逐字取自：
//
//	client_dump/protos/ChatAndBattle.proto:458-466  (BuyEventQuest / BuyEventQuest_S2C)
//	client_dump/protos/PveAndTask.proto:395-423    (RecommendAGInfo / RecommendTeamInfo /
//	                                              TeamRecommend / TeamRecommend_S2C)
//	client_dump/protos/PlayerAndMall.proto:338-353 (RechargeXls / RechargeItem / RechargeItem_S2C)
//
// 客户端消费契约（决定回包必须带哪些字段）：
//   - 6027 -> DataManager.lua:2560 OnBuyEventQuestTimesCallBack -> PveDataManager.lua:214
//     UpdateEventQuestTimes 只在 Utility.GetStringLength(tostring(msg.eventGroup)) > 0 时
//     整组替换 EventChapter(groupId)，所以 **成功回包必须带 eventGroup(字段 2)**，
//     否则客户端关掉买次数面板后次数不变，玩家会以为买了没用。
//   - 6034 -> PveDataManager.lua:860 UpdateRecommendTeamInfo 对 _info.teamInfos 做
//     for i = 1, #_info.teamInfos，空 repeated 在 protobuf-lua 里是空表（#=0，安全），
//     nil 才会崩；因此空推荐队就写 errorCode=9 且不写字段 2。
//   - 10115 -> StoreDataManager.lua:678 GetRechargeItemInfoById 对 item 做 # 取长度，
//     空 repeated 同样安全；本服没有支付通道，回 errorCode=9 空壳只为消掉
//     DataManager.lua:3918 的 ErrorMessageHandler 弹窗与 HTTP 9998 日志噪声。
package pb

import (
	"errors"

	"google.golang.org/protobuf/proto"
)

// 本节新增的三条 HTTP 命令（CmdDefine.pb.go 里只有 CmdEnum 枚举，没有短别名）。
const (
	CmdBuyEventQuest int32 = 6027
	CmdTeamRecommend int32 = 6034
	CmdRechargeItem  int32 = 10115
)

// ---------------------------- 6027 BuyEventQuest ----------------------------

// BuyEventQuestReq == BuyEventQuest（CmdID 6027 Req）。
//
//	message BuyEventQuest { optional int32 eventQuestGroupId = 1; optional int32 time = 2; }
type BuyEventQuestReq struct {
	EventQuestGroupID int32 // field 1
	Time              int32 // field 2：本次购买次数（客户端固定发 1）
}

// BuyEventQuestRsp == BuyEventQuest_S2C（CmdID 6027 Rsp）。
//
//	message BuyEventQuest_S2C { required int32 errorCode = 1; optional EVENTQUESTGROUP eventGroup = 2; }
type BuyEventQuestRsp struct {
	ErrorCode  int32
	EventGroup *EventQuestGroup // 用生成物直接序列化，字段语义由 PveAndTask.proto 保证
}

// UnmarshalBuyEventQuestReq 解码 6027 请求。
func UnmarshalBuyEventQuestReq(data []byte) (*BuyEventQuestReq, error) {
	f, err := ParseFields(data)
	if err != nil {
		return nil, err
	}
	return &BuyEventQuestReq{
		EventQuestGroupID: f.Int32(1),
		Time:              f.Int32(2),
	}, nil
}

// MarshalBuyEventQuestReq 编码 6027 请求（测试夹具用；生产端只收不发）。
func MarshalBuyEventQuestReq(req *BuyEventQuestReq) ([]byte, error) {
	if req == nil {
		return nil, errors.New("nil BuyEventQuestReq")
	}
	b := NewWireBuf(8)
	b.Varint(1, int64(req.EventQuestGroupID))
	b.Varint(2, int64(req.Time))
	return b.Bytes(), nil
}

// MarshalBuyEventQuestRsp 编码 6027 回包。
//
// 成功（errorCode=9）时必须带 eventGroup：客户端 PveDataManager.UpdateEventQuestTimes 只认
// msg.eventGroup，字段缺失会导致面板刷新后次数仍是旧值。
func MarshalBuyEventQuestRsp(rsp *BuyEventQuestRsp) ([]byte, error) {
	if rsp == nil {
		return nil, errors.New("nil BuyEventQuestRsp")
	}
	b := NewWireBuf(64)
	b.Varint(1, int64(rsp.ErrorCode))
	if rsp.EventGroup != nil {
		encoded, err := proto.Marshal(rsp.EventGroup)
		if err != nil {
			return nil, err
		}
		b.Msg(2, encoded)
	}
	return b.Bytes(), nil
}

// UnmarshalBuyEventQuestRsp 解码 6027 回包（测试断言 number/buyTime/remainingTime）。
func UnmarshalBuyEventQuestRsp(data []byte) (*BuyEventQuestRsp, error) {
	f, err := ParseFields(data)
	if err != nil {
		return nil, err
	}
	rsp := &BuyEventQuestRsp{ErrorCode: f.Int32(1)}
	if raw := f.Bytes(2); len(raw) > 0 {
		grp := &EventQuestGroup{}
		if err := proto.Unmarshal(raw, grp); err != nil {
			return nil, err
		}
		rsp.EventGroup = grp
	}
	return rsp, nil
}

// --------------------------- 6034 TeamRecommend ----------------------------

// RecommendAGInfo == RECOMMENDAGINFO（PveAndTask.proto:395）。
//
//	message RecommendAGInfo { required int32 tableId = 1; optional int32 level = 2;
//	                          optional int32 star = 3; optional int32 tech = 4;
//	                          optional int32 exclWeapon = 5; optional int32 position = 6; }
type RecommendAGInfo struct {
	TableID    int32
	Level      int32
	Star       int32
	Tech       int32
	ExclWeapon int32
	Position   int32 // 1..4，客户端按 position 与槽位 j 对齐
}

// RecommendTeamInfo == RECOMMENDTEAMINFO（PveAndTask.proto:404）。
//
//	message RecommendTeamInfo { required int32 uid = 1; optional int32 sectionStar = 2;
//	                            optional int32 teamCombat = 3; optional int32 weight = 4;
//	                            optional int32 isAuto = 5; repeated RECOMMENDAGINFO agInfos = 6;
//	                            required int32 heat = 7; required int32 time = 8; }
type RecommendTeamInfo struct {
	UID         int32
	SectionStar int32
	TeamCombat  int32
	Weight      int32
	IsAuto      int32
	AGInfos     []*RecommendAGInfo
	Heat        int32
	Time        int32
}

// TeamRecommendReq == TeamRecommend（CmdID 6034 Req）。
//
//	message TeamRecommend { required int32 sectionId = 1; required int32 type = 2; }
type TeamRecommendReq struct {
	SectionID int32
	Type      int32 // EnumBattle：eventQuest = 8
}

// TeamRecommendRsp == TeamRecommend_S2C（CmdID 6034 Rsp）。
//
//	message TeamRecommend_S2C { required int32 errorCode = 1; repeated RECOMMENDTEAMINFO teamInfos = 2; }
type TeamRecommendRsp struct {
	ErrorCode int32
	TeamInfos []*RecommendTeamInfo
}

// UnmarshalTeamRecommendReq 解码 6034 请求。
func UnmarshalTeamRecommendReq(data []byte) (*TeamRecommendReq, error) {
	f, err := ParseFields(data)
	if err != nil {
		return nil, err
	}
	return &TeamRecommendReq{SectionID: f.Int32(1), Type: f.Int32(2)}, nil
}

// MarshalTeamRecommendReq 编码 6034 请求（测试夹具用）。
func MarshalTeamRecommendReq(req *TeamRecommendReq) ([]byte, error) {
	if req == nil {
		return nil, errors.New("nil TeamRecommendReq")
	}
	b := NewWireBuf(8)
	b.Varint(1, int64(req.SectionID))
	b.Varint(2, int64(req.Type))
	return b.Bytes(), nil
}

// MarshalRecommendAGInfo 编码单条 RECOMMENDAGINFO。
func MarshalRecommendAGInfo(ag *RecommendAGInfo) []byte {
	b := NewWireBuf(24)
	b.Varint(1, int64(ag.TableID))
	b.Varint(2, int64(ag.Level))
	b.Varint(3, int64(ag.Star))
	b.Varint(4, int64(ag.Tech))
	b.Varint(5, int64(ag.ExclWeapon))
	b.Varint(6, int64(ag.Position))
	return b.Bytes()
}

// MarshalRecommendTeamInfo 编码单条 RECOMMENDTEAMINFO。
func MarshalRecommendTeamInfo(t *RecommendTeamInfo) []byte {
	b := NewWireBuf(64)
	b.Varint(1, int64(t.UID))
	b.Varint(2, int64(t.SectionStar))
	b.Varint(3, int64(t.TeamCombat))
	b.Varint(4, int64(t.Weight))
	b.Varint(5, int64(t.IsAuto))
	for _, ag := range t.AGInfos {
		if ag == nil {
			continue
		}
		b.Msg(6, MarshalRecommendAGInfo(ag))
	}
	b.Varint(7, int64(t.Heat))
	b.Varint(8, int64(t.Time))
	return b.Bytes()
}

// MarshalTeamRecommendRsp 编码 6034 回包。
//
// teamInfos 为空时不写字段 2：客户端 for i = 1, #teamInfos 对空 repeated 得 0 次迭代，安全。
func MarshalTeamRecommendRsp(rsp *TeamRecommendRsp) ([]byte, error) {
	if rsp == nil {
		return nil, errors.New("nil TeamRecommendRsp")
	}
	b := NewWireBuf(64)
	b.Varint(1, int64(rsp.ErrorCode))
	for _, ti := range rsp.TeamInfos {
		if ti == nil {
			continue
		}
		b.Msg(2, MarshalRecommendTeamInfo(ti))
	}
	return b.Bytes(), nil
}

// UnmarshalTeamRecommendRsp 解码 6034 回包。
func UnmarshalTeamRecommendRsp(data []byte) (*TeamRecommendRsp, error) {
	f, err := ParseFields(data)
	if err != nil {
		return nil, err
	}
	rsp := &TeamRecommendRsp{ErrorCode: f.Int32(1)}
	for _, raw := range f.Msgs(2) {
		ti, err := unmarshalRecommendTeamInfo(raw)
		if err != nil {
			return nil, err
		}
		rsp.TeamInfos = append(rsp.TeamInfos, ti)
	}
	return rsp, nil
}

func unmarshalRecommendTeamInfo(data []byte) (*RecommendTeamInfo, error) {
	f, err := ParseFields(data)
	if err != nil {
		return nil, err
	}
	ti := &RecommendTeamInfo{
		UID:         f.Int32(1),
		SectionStar: f.Int32(2),
		TeamCombat:  f.Int32(3),
		Weight:      f.Int32(4),
		IsAuto:      f.Int32(5),
		Heat:        f.Int32(7),
		Time:        f.Int32(8),
	}
	for _, raw := range f.Msgs(6) {
		agf, err := ParseFields(raw)
		if err != nil {
			return nil, err
		}
		ti.AGInfos = append(ti.AGInfos, &RecommendAGInfo{
			TableID:    agf.Int32(1),
			Level:      agf.Int32(2),
			Star:       agf.Int32(3),
			Tech:       agf.Int32(4),
			ExclWeapon: agf.Int32(5),
			Position:   agf.Int32(6),
		})
	}
	return ti, nil
}

// --------------------------- 10115 RechargeItem ----------------------------

// RechargeItemRsp == RechargeItem_S2C（CmdID 10115 Rsp）。
//
//	message RechargeItem_S2C { required int32 errorCode = 1;
//	                          repeated RECHARGEXLS item = 2; repeated STORE store = 3; }
//
// 本服无支付通道：只回 errorCode，不写 item/store（空 repeated 客户端可安全 # 取长度）。
type RechargeItemRsp struct {
	ErrorCode int32
}

// MarshalRechargeItemRsp 编码 10115 空壳回包。
func MarshalRechargeItemRsp(rsp *RechargeItemRsp) ([]byte, error) {
	if rsp == nil {
		return nil, errors.New("nil RechargeItemRsp")
	}
	b := NewWireBuf(8)
	b.Varint(1, int64(rsp.ErrorCode))
	return b.Bytes(), nil
}

// UnmarshalRechargeItemRsp 解码 10115 回包。
func UnmarshalRechargeItemRsp(data []byte) (*RechargeItemRsp, error) {
	f, err := ParseFields(data)
	if err != nil {
		return nil, err
	}
	return &RechargeItemRsp{ErrorCode: f.Int32(1)}, nil
}
