// 手工编解码：t2 基础账号 / 战斗 / 招募域缺口协议。
//
// 覆盖 CmdID（docs/analysis/protocol_matrix_20261103.md 旧基线缺口）：
//
//	C2S 10040 StartRecharge / 10041 GoogleExchange（M10 充值）
//	    6035 ApplyRecommendTeam / 6036 SpireRanking / 6037 SpireFastRanking（M06 战斗）
//	S2C 10018 GetHandbookPush（M10） / 2012 DisplayPush（M02）
//	    5004 NoticeMessagePush / 5009 GuildEventLogMessagePush（M05）
//	    6030 OfflineBattleEndPush / 6033 BattleFailTipPush（M06）
//	    7010 CardCurrencyTransformPush（M07） / 10117 GetRechargeItemPush（M10）
//
// 为什么手写：这些消息在 pb_to_proto 还原时没有生成结构体（CmdDefine.pb.go 只有
// CmdEnum 枚举），字段号逐字取自：
//
//	client_dump/protos/PlayerAndMall.proto:355-406   (StartRecharge / GoogleExchange 族)
//	client_dump/protos/PlayerAndMall.proto:688-691   (GetHandbook_S2C)
//	client_dump/protos/PveAndTask.proto:425-495      (ApplyRecommendTeam / SpireRanking 族)
//	client_dump/protos/ChatAndBattle.proto:143-163   (GuildEventLogMessage / NoticeMessage 推送)
//	client_dump/protos/ChatAndBattle.proto:468-489   (OfflineBattleEndPush / BattleFailTipPush)
//	client_dump/protos/Card.proto:160-173            (CardCurrencyTransform 族)
//	client_dump/protos/Msg.proto:809-825             (DisplayPush 族)
//
// 成功码沿用全局约定：pb.ErrorEnum_ErrorEnum_Success == 9（ErrorDefine.pb.go:175），
// 不是 0。optional 字段只在有值时才写 tag，required 字段一律显式写。
package pb

import (
	"errors"

	"google.golang.org/protobuf/proto"
)

// 本节协议在 CmdDefine.pb.go 里已有 CmdEnum 常量，这里给出短别名便于 handler 引用。
const (
	CmdStartRecharge       int32 = 10040
	CmdGoogleExchange      int32 = 10041
	CmdEndRecharge         int32 = 10116
	CmdApplyRecommendTeam  int32 = 6035
	CmdSpireRanking        int32 = 6036
	CmdSpireFastRanking    int32 = 6037
	CmdGetHandbookPush     int32 = 10018
	CmdDisplayPush         int32 = 2012
	CmdGetRechargeItemPush int32 = 10117
)

// ============================ 10040 StartRecharge ============================

// StartRechargeReq == message StartRecharge（PlayerAndMall.proto:355-360）。
//
//	required int32 id = 1; required int32 storeId = 2;
//	required int32 goodId = 3; required int32 pos = 4;
type StartRechargeReq struct {
	ID      int32 // field 1：RechargeXls 的 id（客户端 StoreDataManager 的商品 id）
	StoreID int32 // field 2：商店 id
	GoodID  int32 // field 3：商品 id
	Pos     int32 // field 4：货架位
}

// UnmarshalStartRechargeReq 解码 10040 请求。
func UnmarshalStartRechargeReq(data []byte) (*StartRechargeReq, error) {
	f, err := ParseFields(data)
	if err != nil {
		return nil, err
	}
	if err := f.RequireField(1, "StartRecharge.id"); err != nil {
		return nil, err
	}
	return &StartRechargeReq{
		ID:      f.Int32(1),
		StoreID: f.Int32(2),
		GoodID:  f.Int32(3),
		Pos:     f.Int32(4),
	}, nil
}

// MarshalStartRechargeReq 编码 10040 请求（冒烟/夹具用，生产端只收不发）。
func MarshalStartRechargeReq(req *StartRechargeReq) ([]byte, error) {
	if req == nil {
		return nil, errors.New("nil StartRechargeReq")
	}
	b := NewWireBuf(16)
	b.Varint(1, int64(req.ID)).Varint(2, int64(req.StoreID)).
		Varint(3, int64(req.GoodID)).Varint(4, int64(req.Pos))
	return b.Bytes(), nil
}

// StartRechargeRsp == message StartRecharge_S2C（PlayerAndMall.proto:362-372）。
//
//	required int32 errorCode = 1;
//	optional int32 id = 2; optional string outTradeNo = 3; optional string sign = 4;
//	optional string notifyUrl = 5; optional int32 itemAmount = 6;
//	optional int32 consumeLevel = 7; optional int32 maxConsumeLimit = 8;
//	optional int32 cumulativeRecharge = 9;
type StartRechargeRsp struct {
	ErrorCode          int32
	ID                 int32
	OutTradeNo         string
	Sign               string
	NotifyURL          string
	ItemAmount         int32
	ConsumeLevel       int32
	MaxConsumeLimit    int32
	CumulativeRecharge int32
}

// MarshalStartRechargeRsp 编码 10040 回包。required errorCode 必写，其余按非零写。
func MarshalStartRechargeRsp(rsp *StartRechargeRsp) ([]byte, error) {
	if rsp == nil {
		return nil, errors.New("nil StartRechargeRsp")
	}
	b := NewWireBuf(48)
	b.Varint(1, int64(rsp.ErrorCode))
	if rsp.ID != 0 {
		b.Varint(2, int64(rsp.ID))
	}
	if rsp.OutTradeNo != "" {
		b.String(3, rsp.OutTradeNo)
	}
	if rsp.Sign != "" {
		b.String(4, rsp.Sign)
	}
	if rsp.NotifyURL != "" {
		b.String(5, rsp.NotifyURL)
	}
	if rsp.ItemAmount != 0 {
		b.Varint(6, int64(rsp.ItemAmount))
	}
	if rsp.ConsumeLevel != 0 {
		b.Varint(7, int64(rsp.ConsumeLevel))
	}
	if rsp.MaxConsumeLimit != 0 {
		b.Varint(8, int64(rsp.MaxConsumeLimit))
	}
	if rsp.CumulativeRecharge != 0 {
		b.Varint(9, int64(rsp.CumulativeRecharge))
	}
	return b.Bytes(), nil
}

// UnmarshalStartRechargeRsp 解码 10040 回包（冒烟/客户端样本比对用）。
func UnmarshalStartRechargeRsp(data []byte) (*StartRechargeRsp, error) {
	f, err := ParseFields(data)
	if err != nil {
		return nil, err
	}
	return &StartRechargeRsp{
		ErrorCode:          f.Int32(1),
		ID:                 f.Int32(2),
		OutTradeNo:         f.String(3),
		Sign:               f.String(4),
		NotifyURL:          f.String(5),
		ItemAmount:         f.Int32(6),
		ConsumeLevel:       f.Int32(7),
		MaxConsumeLimit:    f.Int32(8),
		CumulativeRecharge: f.Int32(9),
	}, nil
}

// =========================== 10041 GoogleExchange ===========================

// GoogleExchangeReq == message GoogleExchange（PlayerAndMall.proto:394-397）。
//
//	repeated string productIds = 1;
type GoogleExchangeReq struct {
	ProductIDs []string
}

// UnmarshalGoogleExchangeReq 解码 10041 请求。
func UnmarshalGoogleExchangeReq(data []byte) (*GoogleExchangeReq, error) {
	f, err := ParseFields(data)
	if err != nil {
		return nil, err
	}
	req := &GoogleExchangeReq{}
	for _, raw := range f.Msgs(1) {
		req.ProductIDs = append(req.ProductIDs, string(raw))
	}
	return req, nil
}

// MarshalGoogleExchangeReq 编码 10041 请求（夹具用）。
func MarshalGoogleExchangeReq(req *GoogleExchangeReq) ([]byte, error) {
	if req == nil {
		return nil, errors.New("nil GoogleExchangeReq")
	}
	b := NewWireBuf(32)
	for _, id := range req.ProductIDs {
		b.String(1, id)
	}
	return b.Bytes(), nil
}

// GoogleExchangeRsp == message GoogleExchange_S2C（PlayerAndMall.proto:399-406）。
type GoogleExchangeRsp struct {
	ErrorCode   int32
	ProductIDs  []string
	OutTradeNos []string
	Sign        string
	NotifyURL   string
}

// MarshalGoogleExchangeRsp 编码 10041 回包。
func MarshalGoogleExchangeRsp(rsp *GoogleExchangeRsp) ([]byte, error) {
	if rsp == nil {
		return nil, errors.New("nil GoogleExchangeRsp")
	}
	b := NewWireBuf(64)
	b.Varint(1, int64(rsp.ErrorCode))
	for _, id := range rsp.ProductIDs {
		b.String(2, id)
	}
	for _, no := range rsp.OutTradeNos {
		b.String(3, no)
	}
	if rsp.Sign != "" {
		b.String(4, rsp.Sign)
	}
	if rsp.NotifyURL != "" {
		b.String(5, rsp.NotifyURL)
	}
	return b.Bytes(), nil
}

// UnmarshalGoogleExchangeRsp 解码 10041 回包（夹具用）。
func UnmarshalGoogleExchangeRsp(data []byte) (*GoogleExchangeRsp, error) {
	f, err := ParseFields(data)
	if err != nil {
		return nil, err
	}
	rsp := &GoogleExchangeRsp{ErrorCode: f.Int32(1), Sign: f.String(4), NotifyURL: f.String(5)}
	for _, raw := range f.Msgs(2) {
		rsp.ProductIDs = append(rsp.ProductIDs, string(raw))
	}
	for _, raw := range f.Msgs(3) {
		rsp.OutTradeNos = append(rsp.OutTradeNos, string(raw))
	}
	return rsp, nil
}

// ========================== 6035 ApplyRecommendTeam ==========================

// ApplyRecommendTeamReq == message ApplyRecommendTeam（PveAndTask.proto:425-430）。
//
//	required int32 sectionId = 1; required int32 type = 2; required int32 uid = 3;
//	repeated SQUADFORMATION squadFormation = 4;
//
// Formations 保留每条 SQUADFORMATION 的**原始 wire 载荷**：服务端不解析编队内部字段
// （SQUADFORMATION 本体没有生成物），只做原样存档与回放，避免字段号猜测污染客户端编队。
type ApplyRecommendTeamReq struct {
	SectionID  int32
	Type       int32
	UID        int32
	Formations [][]byte
}

// UnmarshalApplyRecommendTeamReq 解码 6035 请求。
func UnmarshalApplyRecommendTeamReq(data []byte) (*ApplyRecommendTeamReq, error) {
	f, err := ParseFields(data)
	if err != nil {
		return nil, err
	}
	if err := f.RequireField(1, "ApplyRecommendTeam.sectionId"); err != nil {
		return nil, err
	}
	return &ApplyRecommendTeamReq{
		SectionID:  f.Int32(1),
		Type:       f.Int32(2),
		UID:        f.Int32(3),
		Formations: f.Msgs(4),
	}, nil
}

// MarshalApplyRecommendTeamReq 编码 6035 请求（夹具用）。
func MarshalApplyRecommendTeamReq(req *ApplyRecommendTeamReq) ([]byte, error) {
	if req == nil {
		return nil, errors.New("nil ApplyRecommendTeamReq")
	}
	b := NewWireBuf(48)
	b.Varint(1, int64(req.SectionID)).Varint(2, int64(req.Type)).Varint(3, int64(req.UID))
	for _, raw := range req.Formations {
		b.Msg(4, raw)
	}
	return b.Bytes(), nil
}

// ApplyRecommendTeamRsp == message ApplyRecommendTeam_S2C（PveAndTask.proto:432-435）。
//
//	required int32 errorCode = 1; repeated SQUADFORMATION squadFormation = 2;
type ApplyRecommendTeamRsp struct {
	ErrorCode  int32
	Formations [][]byte
}

// MarshalApplyRecommendTeamRsp 编码 6035 回包。
func MarshalApplyRecommendTeamRsp(rsp *ApplyRecommendTeamRsp) ([]byte, error) {
	if rsp == nil {
		return nil, errors.New("nil ApplyRecommendTeamRsp")
	}
	b := NewWireBuf(48)
	b.Varint(1, int64(rsp.ErrorCode))
	for _, raw := range rsp.Formations {
		b.Msg(2, raw)
	}
	return b.Bytes(), nil
}

// UnmarshalApplyRecommendTeamRsp 解码 6035 回包（夹具用）。
func UnmarshalApplyRecommendTeamRsp(data []byte) (*ApplyRecommendTeamRsp, error) {
	f, err := ParseFields(data)
	if err != nil {
		return nil, err
	}
	return &ApplyRecommendTeamRsp{ErrorCode: f.Int32(1), Formations: f.Msgs(2)}, nil
}

// ===================== 6036 SpireRanking / 6037 SpireFastRanking =====================

// SpireRankingReq == message SpireRanking（PveAndTask.proto:478-480）。
type SpireRankingReq struct {
	SpireGroupID int32 // field 1
}

// UnmarshalSpireRankingReq 解码 6036 请求。
func UnmarshalSpireRankingReq(data []byte) (*SpireRankingReq, error) {
	f, err := ParseFields(data)
	if err != nil {
		return nil, err
	}
	return &SpireRankingReq{SpireGroupID: f.Int32(1)}, nil
}

// MarshalSpireRankingReq 编码 6036 请求（夹具用）。
func MarshalSpireRankingReq(req *SpireRankingReq) ([]byte, error) {
	if req == nil {
		return nil, errors.New("nil SpireRankingReq")
	}
	b := NewWireBuf(8)
	b.Varint(1, int64(req.SpireGroupID))
	return b.Bytes(), nil
}

// SpireFastRankingReq == message SpireFastRanking（PveAndTask.proto:491-493）。
//
//	required int32 spireId = 2;   // 注意字段号是 2，不是 1（客户端 proto 原样如此）
type SpireFastRankingReq struct {
	SpireID int32 // field 2
}

// UnmarshalSpireFastRankingReq 解码 6037 请求。
func UnmarshalSpireFastRankingReq(data []byte) (*SpireFastRankingReq, error) {
	f, err := ParseFields(data)
	if err != nil {
		return nil, err
	}
	if err := f.RequireField(2, "SpireFastRanking.spireId"); err != nil {
		return nil, err
	}
	return &SpireFastRankingReq{SpireID: f.Int32(2)}, nil
}

// MarshalSpireFastRankingReq 编码 6037 请求（夹具用）。
func MarshalSpireFastRankingReq(req *SpireFastRankingReq) ([]byte, error) {
	if req == nil {
		return nil, errors.New("nil SpireFastRankingReq")
	}
	b := NewWireBuf(8)
	b.Varint(2, int64(req.SpireID))
	return b.Bytes(), nil
}

// RankingInfoEntry == message RankingInfo（PveAndTask.proto:437-442）。
//
//	required CHATINFO chatInfo = 1; required int32 ranking = 2;
//	required int32 totalPassedLayers = 3; required int32 time = 4;
//
// ChatInfo 由 handler 层用 ChatHandler.EncodeChatInfo 编好后原样放入（ChatInfo 的 17 个
// required 字段口径只有 handler/chat.go 一处真源）。
type RankingInfoEntry struct {
	ChatInfo          []byte
	Ranking           int32
	TotalPassedLayers int32
	Time              int32
}

// FastTopRankingInfoEntry == message FastTopRankingInfo（PveAndTask.proto:466-471）。
//
//	required CHATINFO chatInfo = 1; required int32 turn = 2;
//	required int32 myTurn = 3; required int32 spireTableId = 4;
type FastTopRankingInfoEntry struct {
	ChatInfo     []byte
	Turn         int32
	MyTurn       int32
	SpireTableID int32
}

// AgInfoEntry == message AgInfo（PveAndTask.proto:444-453）。
//
//	required int32 tableId = 1; required int32 level = 2; required int32 star = 3;
//	required int32 combat = 4; required int32 awakeLevel = 5; required int32 rank = 6;
//	required int32 showId = 7; required bool hasZhuanWu = 8;
type AgInfoEntry struct {
	TableID    int32
	Level      int32
	Star       int32
	Combat     int32
	AwakeLevel int32
	Rank       int32
	ShowID     int32
	HasZhuanWu bool
}

// AgFormationEntry == message AgFormation（PveAndTask.proto:455-458）。
//
//	required int32 position = 1; required AGINFO info = 2;
type AgFormationEntry struct {
	Position int32
	Info     *AgInfoEntry
}

// FastRankingInfoEntry == message FastRankingInfo（PveAndTask.proto:460-466）。
//
//	required CHATINFO chatInfo = 1; required int32 turn = 2; required int32 time = 3;
//	repeated AGFORMATION formation = 4; required int32 ranking = 5;
type FastRankingInfoEntry struct {
	ChatInfo  []byte
	Turn      int32
	Time      int32
	Formation []*AgFormationEntry
	Ranking   int32
}

// SpireRankingRsp == message SpireRanking_S2C（PveAndTask.proto:480-486）。
type SpireRankingRsp struct {
	ErrorCode      int32
	SpireGroupID   int32
	RankingInfo    []*RankingInfoEntry
	FastTopRanking []*FastTopRankingInfoEntry
	MyRankingInfo  *RankingInfoEntry
}

// SpireFastRankingRsp == message SpireFastRanking_S2C（PveAndTask.proto:493-497）。
type SpireFastRankingRsp struct {
	ErrorCode     int32
	FastRanking   []*FastRankingInfoEntry
	MyFastRanking *FastRankingInfoEntry
}

// MarshalRankingInfo 编码一条 RANKINGINFO。
func MarshalRankingInfo(e *RankingInfoEntry) []byte {
	if e == nil {
		return nil
	}
	b := NewWireBuf(48)
	if len(e.ChatInfo) > 0 {
		b.Msg(1, e.ChatInfo)
	}
	b.Varint(2, int64(e.Ranking)).Varint(3, int64(e.TotalPassedLayers)).Varint(4, int64(e.Time))
	return b.Bytes()
}

// UnmarshalRankingInfo 解码一条 RANKINGINFO（夹具用）。
func UnmarshalRankingInfo(raw []byte) (*RankingInfoEntry, error) {
	f, err := ParseFields(raw)
	if err != nil {
		return nil, err
	}
	return &RankingInfoEntry{
		ChatInfo:          f.Bytes(1),
		Ranking:           f.Int32(2),
		TotalPassedLayers: f.Int32(3),
		Time:              f.Int32(4),
	}, nil
}

// marshalFastTopRankingInfo 编码一条 FASTTOPRANKINGINFO。
func marshalFastTopRankingInfo(e *FastTopRankingInfoEntry) []byte {
	if e == nil {
		return nil
	}
	b := NewWireBuf(48)
	if len(e.ChatInfo) > 0 {
		b.Msg(1, e.ChatInfo)
	}
	b.Varint(2, int64(e.Turn)).Varint(3, int64(e.MyTurn)).Varint(4, int64(e.SpireTableID))
	return b.Bytes()
}

// UnmarshalFastTopRankingInfo 解码一条 FASTTOPRANKINGINFO（夹具用）。
func UnmarshalFastTopRankingInfo(raw []byte) (*FastTopRankingInfoEntry, error) {
	f, err := ParseFields(raw)
	if err != nil {
		return nil, err
	}
	return &FastTopRankingInfoEntry{
		ChatInfo:     f.Bytes(1),
		Turn:         f.Int32(2),
		MyTurn:       f.Int32(3),
		SpireTableID: f.Int32(4),
	}, nil
}

// MarshalAgInfo 编码一条 AGINFO。
func MarshalAgInfo(a *AgInfoEntry) []byte {
	if a == nil {
		return nil
	}
	b := NewWireBuf(48)
	b.Varint(1, int64(a.TableID)).Varint(2, int64(a.Level)).Varint(3, int64(a.Star)).
		Varint(4, int64(a.Combat)).Varint(5, int64(a.AwakeLevel)).Varint(6, int64(a.Rank)).
		Varint(7, int64(a.ShowID)).Bool(8, a.HasZhuanWu)
	return b.Bytes()
}

// UnmarshalAgInfo 解码一条 AGINFO（夹具用）。
func UnmarshalAgInfo(raw []byte) (*AgInfoEntry, error) {
	f, err := ParseFields(raw)
	if err != nil {
		return nil, err
	}
	return &AgInfoEntry{
		TableID:    f.Int32(1),
		Level:      f.Int32(2),
		Star:       f.Int32(3),
		Combat:     f.Int32(4),
		AwakeLevel: f.Int32(5),
		Rank:       f.Int32(6),
		ShowID:     f.Int32(7),
		HasZhuanWu: f.Bool(8),
	}, nil
}

// MarshalAgFormation 编码一条 AGFORMATION。
func MarshalAgFormation(a *AgFormationEntry) []byte {
	if a == nil {
		return nil
	}
	b := NewWireBuf(64)
	b.Varint(1, int64(a.Position))
	if a.Info != nil {
		b.Msg(2, MarshalAgInfo(a.Info))
	}
	return b.Bytes()
}

// UnmarshalAgFormation 解码一条 AGFORMATION（夹具用）。
func UnmarshalAgFormation(raw []byte) (*AgFormationEntry, error) {
	f, err := ParseFields(raw)
	if err != nil {
		return nil, err
	}
	out := &AgFormationEntry{Position: f.Int32(1)}
	if info := f.Bytes(2); len(info) > 0 {
		ag, err := UnmarshalAgInfo(info)
		if err != nil {
			return nil, err
		}
		out.Info = ag
	}
	return out, nil
}

// MarshalFastRankingInfo 编码一条 FASTRANKINGINFO。
func MarshalFastRankingInfo(e *FastRankingInfoEntry) []byte {
	if e == nil {
		return nil
	}
	b := NewWireBuf(96)
	if len(e.ChatInfo) > 0 {
		b.Msg(1, e.ChatInfo)
	}
	b.Varint(2, int64(e.Turn)).Varint(3, int64(e.Time))
	for _, f := range e.Formation {
		b.Msg(4, MarshalAgFormation(f))
	}
	b.Varint(5, int64(e.Ranking))
	return b.Bytes()
}

// UnmarshalFastRankingInfo 解码一条 FASTRANKINGINFO（夹具用）。
func UnmarshalFastRankingInfo(raw []byte) (*FastRankingInfoEntry, error) {
	f, err := ParseFields(raw)
	if err != nil {
		return nil, err
	}
	out := &FastRankingInfoEntry{
		ChatInfo: f.Bytes(1),
		Turn:     f.Int32(2),
		Time:     f.Int32(3),
		Ranking:  f.Int32(5),
	}
	for _, fm := range f.Msgs(4) {
		entry, err := UnmarshalAgFormation(fm)
		if err != nil {
			return nil, err
		}
		out.Formation = append(out.Formation, entry)
	}
	return out, nil
}

// MarshalSpireRankingRsp 编码 6036 回包。
func MarshalSpireRankingRsp(rsp *SpireRankingRsp) ([]byte, error) {
	if rsp == nil {
		return nil, errors.New("nil SpireRankingRsp")
	}
	b := NewWireBuf(256)
	b.Varint(1, int64(rsp.ErrorCode))
	if rsp.SpireGroupID != 0 {
		b.Varint(2, int64(rsp.SpireGroupID))
	}
	for _, e := range rsp.RankingInfo {
		b.Msg(3, MarshalRankingInfo(e))
	}
	for _, e := range rsp.FastTopRanking {
		b.Msg(4, marshalFastTopRankingInfo(e))
	}
	if rsp.MyRankingInfo != nil {
		b.Msg(5, MarshalRankingInfo(rsp.MyRankingInfo))
	}
	return b.Bytes(), nil
}

// UnmarshalSpireRankingRsp 解码 6036 回包（夹具用）。
func UnmarshalSpireRankingRsp(data []byte) (*SpireRankingRsp, error) {
	f, err := ParseFields(data)
	if err != nil {
		return nil, err
	}
	rsp := &SpireRankingRsp{ErrorCode: f.Int32(1), SpireGroupID: f.Int32(2)}
	for _, raw := range f.Msgs(3) {
		e, err := UnmarshalRankingInfo(raw)
		if err != nil {
			return nil, err
		}
		rsp.RankingInfo = append(rsp.RankingInfo, e)
	}
	for _, raw := range f.Msgs(4) {
		e, err := UnmarshalFastTopRankingInfo(raw)
		if err != nil {
			return nil, err
		}
		rsp.FastTopRanking = append(rsp.FastTopRanking, e)
	}
	if raw := f.Bytes(5); len(raw) > 0 {
		e, err := UnmarshalRankingInfo(raw)
		if err != nil {
			return nil, err
		}
		rsp.MyRankingInfo = e
	}
	return rsp, nil
}

// MarshalSpireFastRankingRsp 编码 6037 回包。
func MarshalSpireFastRankingRsp(rsp *SpireFastRankingRsp) ([]byte, error) {
	if rsp == nil {
		return nil, errors.New("nil SpireFastRankingRsp")
	}
	b := NewWireBuf(256)
	b.Varint(1, int64(rsp.ErrorCode))
	for _, e := range rsp.FastRanking {
		b.Msg(2, MarshalFastRankingInfo(e))
	}
	if rsp.MyFastRanking != nil {
		b.Msg(3, MarshalFastRankingInfo(rsp.MyFastRanking))
	}
	return b.Bytes(), nil
}

// UnmarshalSpireFastRankingRsp 解码 6037 回包（夹具用）。
func UnmarshalSpireFastRankingRsp(data []byte) (*SpireFastRankingRsp, error) {
	f, err := ParseFields(data)
	if err != nil {
		return nil, err
	}
	rsp := &SpireFastRankingRsp{ErrorCode: f.Int32(1)}
	for _, raw := range f.Msgs(2) {
		e, err := UnmarshalFastRankingInfo(raw)
		if err != nil {
			return nil, err
		}
		rsp.FastRanking = append(rsp.FastRanking, e)
	}
	if raw := f.Bytes(3); len(raw) > 0 {
		e, err := UnmarshalFastRankingInfo(raw)
		if err != nil {
			return nil, err
		}
		rsp.MyFastRanking = e
	}
	return rsp, nil
}

// ============================ S2C 推送载荷 ============================

// MarshalGetHandbookPush 编码 10018 GetHandbookPush。
//
// 客户端 proto 没有 GetHandbook_S2C_Push 声明，同构消息是
// GetHandbook_S2C{optional int32 errorCode = 1; repeated HANDBOOKGROUP handbook = 2}
// （PlayerAndMall.proto:688-691）。推送没有 errorCode 语义，故只写字段 2，
// 组载荷直接用生成物 proto.Marshal（字段语义由 PlayerAndMall.proto 保证）。
func MarshalGetHandbookPush(groups []*HandbookGroup) ([]byte, error) {
	b := NewWireBuf(128)
	for _, g := range groups {
		if g == nil {
			continue
		}
		raw, err := proto.Marshal(g)
		if err != nil {
			return nil, err
		}
		b.Msg(2, raw)
	}
	return b.Bytes(), nil
}

// SectionDisplayEntry == message SECTIONDISPLAYINFO（Msg.proto:809-813）。
type SectionDisplayEntry struct {
	ID          int32
	Display     int32
	DisplayTime int32
}

// ChapterDisplayEntry == message CHAPTERDISPLAYINFO（Msg.proto:815-821）。
//
//	optional int32 id = 1; optional int32 display = 2; optional DISPLAYTYPE type = 3;
//	optional int32 displayTime = 4; repeated SECTIONDISPLAYINFO sectionInfo = 5;
type ChapterDisplayEntry struct {
	ID          int32
	Display     int32
	Type        int32 // DisplayType：1=主线 3=活动 4=伪境 5=素材 6=塔 7=周Boss（Msg.proto:92-99）
	DisplayTime int32
	Sections    []*SectionDisplayEntry
}

// MarshalDisplayPush 编码 2012 DisplayPush（DisplayInfo{repeated CHAPTERDISPLAYINFO = 1}）。
func MarshalDisplayPush(chapters []*ChapterDisplayEntry) ([]byte, error) {
	b := NewWireBuf(128)
	for _, c := range chapters {
		if c == nil {
			continue
		}
		cb := NewWireBuf(64)
		cb.Varint(1, int64(c.ID)).Varint(2, int64(c.Display))
		if c.Type != 0 {
			cb.Varint(3, int64(c.Type))
		}
		if c.DisplayTime != 0 {
			cb.Varint(4, int64(c.DisplayTime))
		}
		for _, s := range c.Sections {
			if s == nil {
				continue
			}
			sb := NewWireBuf(16)
			sb.Varint(1, int64(s.ID)).Varint(2, int64(s.Display))
			if s.DisplayTime != 0 {
				sb.Varint(3, int64(s.DisplayTime))
			}
			cb.Msg(5, sb.Bytes())
		}
		b.Msg(1, cb.Bytes())
	}
	return b.Bytes(), nil
}

// UnmarshalDisplayPush 解码 2012 推送（夹具用）。
func UnmarshalDisplayPush(data []byte) ([]*ChapterDisplayEntry, error) {
	f, err := ParseFields(data)
	if err != nil {
		return nil, err
	}
	var out []*ChapterDisplayEntry
	for _, raw := range f.Msgs(1) {
		cf, err := ParseFields(raw)
		if err != nil {
			return nil, err
		}
		c := &ChapterDisplayEntry{
			ID:          cf.Int32(1),
			Display:     cf.Int32(2),
			Type:        cf.Int32(3),
			DisplayTime: cf.Int32(4),
		}
		for _, sraw := range cf.Msgs(5) {
			sf, err := ParseFields(sraw)
			if err != nil {
				return nil, err
			}
			c.Sections = append(c.Sections, &SectionDisplayEntry{
				ID: sf.Int32(1), Display: sf.Int32(2), DisplayTime: sf.Int32(3),
			})
		}
		out = append(out, c)
	}
	return out, nil
}

// NoticeMessagePushEntry == message NoticeMessage_S2C_Push（ChatAndBattle.proto:158-163）。
//
//	required int32 type = 1; required int32 noticeId = 2;
//	optional int32 time = 3; repeated string params = 4;
type NoticeMessagePushEntry struct {
	Type     int32
	NoticeID int32
	Time     int32
	Params   []string
}

// MarshalNoticeMessagePush 编码 5004 推送。
func MarshalNoticeMessagePush(e *NoticeMessagePushEntry) ([]byte, error) {
	if e == nil {
		return nil, errors.New("nil NoticeMessagePushEntry")
	}
	b := NewWireBuf(64)
	b.Varint(1, int64(e.Type)).Varint(2, int64(e.NoticeID))
	if e.Time != 0 {
		b.Varint(3, int64(e.Time))
	}
	for _, p := range e.Params {
		b.String(4, p)
	}
	return b.Bytes(), nil
}

// UnmarshalNoticeMessagePush 解码 5004 推送（夹具用）。
func UnmarshalNoticeMessagePush(data []byte) (*NoticeMessagePushEntry, error) {
	f, err := ParseFields(data)
	if err != nil {
		return nil, err
	}
	e := &NoticeMessagePushEntry{Type: f.Int32(1), NoticeID: f.Int32(2), Time: f.Int32(3)}
	for _, raw := range f.Msgs(4) {
		e.Params = append(e.Params, string(raw))
	}
	return e, nil
}

// GuildEventLogPushEntry == message GuildEventLogMessage_S2C_Push（ChatAndBattle.proto:143-147）。
//
//	required string tmpId = 1; repeated string params = 2; required int32 time = 3;
type GuildEventLogPushEntry struct {
	TmpID  string
	Params []string
	Time   int32
}

// MarshalGuildEventLogMessagePush 编码 5009 推送。
func MarshalGuildEventLogMessagePush(e *GuildEventLogPushEntry) ([]byte, error) {
	if e == nil {
		return nil, errors.New("nil GuildEventLogPushEntry")
	}
	b := NewWireBuf(64)
	b.String(1, e.TmpID)
	for _, p := range e.Params {
		b.String(2, p)
	}
	b.Varint(3, int64(e.Time))
	return b.Bytes(), nil
}

// UnmarshalGuildEventLogMessagePush 解码 5009 推送（夹具用）。
func UnmarshalGuildEventLogMessagePush(data []byte) (*GuildEventLogPushEntry, error) {
	f, err := ParseFields(data)
	if err != nil {
		return nil, err
	}
	e := &GuildEventLogPushEntry{TmpID: f.String(1), Time: f.Int32(3)}
	for _, raw := range f.Msgs(2) {
		e.Params = append(e.Params, string(raw))
	}
	return e, nil
}

// MarshalOfflineBattleEndPush 编码 6030 OfflineBattleEndPush。
//
// 消息体在 proto 里就是空的（ChatAndBattle.proto:468-469 OfflineBattleEndPush{}），
// 因此正确的载荷就是 0 字节；客户端收到后自行刷新离线战斗结算。这不是"空成功包"：
// 该协议本来就没有字段，语义由 CmdID 与触发时机（离线战斗结束）承载。
func MarshalOfflineBattleEndPush() []byte { return []byte{} }

// BattleFailTipPushEntry == message BattleFailTipPush（ChatAndBattle.proto:481-489）。
type BattleFailTipPushEntry struct {
	Attribute      []int32 // field 1
	LevelStar      []int32 // field 2
	TechLevel      []int32 // field 3
	EquipmentLevel []int32 // field 4
	SkillLevel     []int32 // field 5
	ExclusiveLevel []int32 // field 6
	BattleID       int32   // field 7 required
}

// MarshalBattleFailTipPush 编码 6033 推送。
func MarshalBattleFailTipPush(e *BattleFailTipPushEntry) ([]byte, error) {
	if e == nil {
		return nil, errors.New("nil BattleFailTipPushEntry")
	}
	b := NewWireBuf(64)
	b.Ints(1, e.Attribute)
	b.Ints(2, e.LevelStar)
	b.Ints(3, e.TechLevel)
	b.Ints(4, e.EquipmentLevel)
	b.Ints(5, e.SkillLevel)
	b.Ints(6, e.ExclusiveLevel)
	b.Varint(7, int64(e.BattleID))
	return b.Bytes(), nil
}

// UnmarshalBattleFailTipPush 解码 6033 推送（夹具用）。
func UnmarshalBattleFailTipPush(data []byte) (*BattleFailTipPushEntry, error) {
	f, err := ParseFields(data)
	if err != nil {
		return nil, err
	}
	return &BattleFailTipPushEntry{
		Attribute:      f.Int32s(1),
		LevelStar:      f.Int32s(2),
		TechLevel:      f.Int32s(3),
		EquipmentLevel: f.Int32s(4),
		SkillLevel:     f.Int32s(5),
		ExclusiveLevel: f.Int32s(6),
		BattleID:       f.Int32(7),
	}, nil
}

// CardCurrencyEntry == message CardCurrency（Card.proto:160-164）。
//
//	required int32 id = 1; required int32 before = 2; required int32 after = 3;
type CardCurrencyEntry struct {
	ID     int32
	Before int32
	After  int32
}

// CardCurrencyTransformEntry == message CardCurrencyTrans（Card.proto:166-169）。
//
//	required CARDCURRENCY currency1 = 1; required CARDCURRENCY currency2 = 2;
type CardCurrencyTransformEntry struct {
	Currency1 *CardCurrencyEntry
	Currency2 *CardCurrencyEntry
}

// MarshalCardCurrencyTransformPush 编码 7010 推送。
func MarshalCardCurrencyTransformPush(trans []*CardCurrencyTransformEntry) ([]byte, error) {
	b := NewWireBuf(64)
	for _, t := range trans {
		if t == nil {
			continue
		}
		tb := NewWireBuf(32)
		if t.Currency1 != nil {
			tb.Msg(1, marshalCardCurrency(t.Currency1))
		}
		if t.Currency2 != nil {
			tb.Msg(2, marshalCardCurrency(t.Currency2))
		}
		b.Msg(1, tb.Bytes())
	}
	return b.Bytes(), nil
}

func marshalCardCurrency(c *CardCurrencyEntry) []byte {
	b := NewWireBuf(16)
	b.Varint(1, int64(c.ID)).Varint(2, int64(c.Before)).Varint(3, int64(c.After))
	return b.Bytes()
}

// UnmarshalCardCurrencyTransformPush 解码 7010 推送（夹具用）。
func UnmarshalCardCurrencyTransformPush(data []byte) ([]*CardCurrencyTransformEntry, error) {
	f, err := ParseFields(data)
	if err != nil {
		return nil, err
	}
	var out []*CardCurrencyTransformEntry
	for _, raw := range f.Msgs(1) {
		tf, err := ParseFields(raw)
		if err != nil {
			return nil, err
		}
		entry := &CardCurrencyTransformEntry{}
		if c1 := tf.Bytes(1); len(c1) > 0 {
			cf, err := ParseFields(c1)
			if err != nil {
				return nil, err
			}
			entry.Currency1 = &CardCurrencyEntry{ID: cf.Int32(1), Before: cf.Int32(2), After: cf.Int32(3)}
		}
		if c2 := tf.Bytes(2); len(c2) > 0 {
			cf, err := ParseFields(c2)
			if err != nil {
				return nil, err
			}
			entry.Currency2 = &CardCurrencyEntry{ID: cf.Int32(1), Before: cf.Int32(2), After: cf.Int32(3)}
		}
		out = append(out, entry)
	}
	return out, nil
}

// MarshalGetRechargeItemPush 编码 10117 GetRechargeItem_S2C_Push
// （PlayerAndMall.proto:374-376 required string outTradeNo = 1）。
func MarshalGetRechargeItemPush(outTradeNo string) ([]byte, error) {
	b := NewWireBuf(48)
	b.String(1, outTradeNo)
	return b.Bytes(), nil
}

// UnmarshalGetRechargeItemPush 解码 10117 推送（夹具用）。
func UnmarshalGetRechargeItemPush(data []byte) (string, error) {
	f, err := ParseFields(data)
	if err != nil {
		return "", err
	}
	return f.String(1), nil
}
