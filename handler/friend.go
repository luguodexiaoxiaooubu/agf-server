package handler

// t99 好友族：9001 拉 / 9002 申 / 9004 批 / 9005 删 / 9006 拉黑 /
// 9008 移黑 / 9009 荐 / 9010 搜 / 9012 取申 + 9013-9016 推 + 9017 举。
// 9000 KickPlayer 由网关直接拒收（本文件不管）；9100 移出（LogPacket 另立任务）。
//
// 客户端语义依据（一手源码，t99 精读）：
//   RequestCenter.lua:257-338（9 发送闭合）/ :561-565；
//   DataManager.lua:1127-1268（9 回调）/ :1957-1979 / :4066；
//   FriendDataManager.lua:27-128 + FriendData.lua InitData；
//   UIFriendsCtrl.lua:700-740（result=true 批 / false 拒）；Friend_pb.lua 描述符。
//
// 三写同源：状态变更唯一收敛 storage/friend_store.go；本文件只组装线包。
// FRIENDINFO 全从档案快照组装（derive，不信任客户端任何档案字段）。

import (
	"log"
	"strconv"

	"server/pb"
	"server/storage"
)

// FriendHandler 服务好友族（HTTP，见 http_gateway.go）。
type FriendHandler struct {
	store *storage.Store
}

// NewFriendHandler 构造好友 handler。
func NewFriendHandler(s *storage.Store) *FriendHandler {
	return &FriendHandler{store: s}
}

// FriendPush 是一条待下发的推送（网关拼入 trailingPushes）。
type FriendPush struct {
	Cmd  pb.CmdEnum
	Body []byte
}

func toWire(e *storage.FriendEntry) *pb.FriendInfoWire {
	if e == nil {
		return nil
	}
	return &pb.FriendInfoWire{
		UID: e.UID, Icon: e.Icon, Level: e.Level, Name: e.Name,
		Content: e.Content, LastLoginTime: e.LastLoginTime,
		Star1: e.Star1, Star2: e.Star2, Star3: e.Star3, Star4: e.Star4, Star5: e.Star5,
		Combat: e.Combat, Birthday: e.Birthday, CreateTime: e.CreateTime,
		Head: e.Head, GuildName: e.GuildName, NameCard: e.NameCard,
		CommanderBG: e.CommanderBG, PVPSeasonRank: e.PVPSeasonRank,
		AddTime: e.AddTime,
	}
}

func toWires(in []*storage.FriendEntry) []*pb.FriendInfoWire {
	if len(in) == 0 {
		return nil
	}
	out := make([]*pb.FriendInfoWire, 0, len(in))
	for _, e := range in {
		out = append(out, toWire(e))
	}
	return out
}

// buildPushes 组装四推送（9013 好友 / 9014 待确认 / 9015 已发出 / 9016 黑名单）。
func (h *FriendHandler) buildPushes(uid int32) []FriendPush {
	return []FriendPush{
		{Cmd: pb.Cmd_FriendsPush, Body: pb.MarshalFriendPush(toWires(h.store.GetFriends(uid)))},
		{Cmd: pb.Cmd_ReqAddFriendsPush, Body: pb.MarshalFriendPush(toWires(h.store.GetWaitConfirm(uid)))},
		{Cmd: pb.Cmd_SendAddFriendsPush, Body: pb.MarshalFriendPush(toWires(h.store.GetApplySent(uid)))},
		{Cmd: pb.Cmd_FriendBlackPush, Body: pb.MarshalFriendPush(toWires(h.store.GetBlacklist(uid)))},
	}
}

// BuildLoginPushes 供 10002 登录首推（四表全量，见 http_gateway.go:378-394 槽位）。
func (h *FriendHandler) BuildLoginPushes(uid int32) []FriendPush {
	return h.buildPushes(uid)
}

// okACK 成功回包（{errorCode=9}，9002/9004/9005/9006/9008/9012/9017 通用）。
func okACK() []byte { return pb.MarshalFriendErrorRsp(int32(pb.Err_Success)) }

// failACK 失败回包（9998；客户端走 ErrorMessageHandler toast）。
func failACK() []byte { return pb.MarshalFriendErrorRsp(9998) }

// HandlePull 9001：空 Req，{errorCode} 回包 + 四推送（客户端无回调，数据走推送）。
func (h *FriendHandler) HandlePull(uid int32) ([]byte, []FriendPush, error) {
	return okACK(), h.buildPushes(uid), nil
}

// HandleApply 9002：申请加好友。目标不存在/自己/已有关系 → 失败。
func (h *FriendHandler) HandleApply(uid int32, body []byte) ([]byte, []FriendPush, error) {
	target, err := pb.ParseUIDReq(body)
	if err != nil || target == 0 || target == uid {
		return failACK(), nil, nil
	}
	me, ok := h.store.FindFriendCandidate("", uid)
	if !ok {
		return failACK(), nil, nil
	}
	tgt, ok := h.store.FindFriendCandidate("", target)
	if !ok {
		return failACK(), nil, nil
	}
	if !h.store.AddApply(uid, &me, target, &tgt) {
		return failACK(), nil, nil
	}
	return okACK(), h.buildPushes(uid), nil
}

// HandleAgree 9004：批复申请（result=true 同意双边建友 / false 仅清痕迹）。
func (h *FriendHandler) HandleAgree(uid int32, body []byte) ([]byte, []FriendPush, error) {
	req, err := pb.ParseAgreeReq(body)
	if err != nil || req.UID == 0 || req.UID == uid {
		return failACK(), nil, nil
	}
	if !h.store.ResolveApply(uid, req.UID, req.Result) {
		return failACK(), nil, nil
	}
	return okACK(), h.buildPushes(uid), nil
}

// HandleDel 9005：删除好友（双边，幂等恒成功）。
func (h *FriendHandler) HandleDel(uid int32, body []byte) ([]byte, []FriendPush, error) {
	target, err := pb.ParseUIDReq(body)
	if err != nil || target == 0 {
		return failACK(), nil, nil
	}
	h.store.DelFriend(uid, target)
	return okACK(), h.buildPushes(uid), nil
}

// HandleAddBlack 9006：拉黑（先摘好友，双边；幂等）。
func (h *FriendHandler) HandleAddBlack(uid int32, body []byte) ([]byte, []FriendPush, error) {
	target, err := pb.ParseUIDReq(body)
	if err != nil || target == 0 || target == uid {
		return failACK(), nil, nil
	}
	tgt, ok := h.store.FindFriendCandidate("", target)
	if !ok {
		return failACK(), nil, nil
	}
	h.store.AddBlacklist(uid, &tgt)
	return okACK(), h.buildPushes(uid), nil
}

// HandleDelBlack 9008：移出黑名单（幂等恒成功）。
func (h *FriendHandler) HandleDelBlack(uid int32, body []byte) ([]byte, []FriendPush, error) {
	target, err := pb.ParseUIDReq(body)
	if err != nil || target == 0 {
		return failACK(), nil, nil
	}
	h.store.DelBlacklist(uid, target)
	return okACK(), h.buildPushes(uid), nil
}

// HandleRecommend 9009：推荐好友（返回排除自身/好友/黑名单/待处理申请后的分页候选列表）。
func (h *FriendHandler) HandleRecommend(uid int32, body []byte) ([]byte, error) {
	f, err := pb.ParseFields(body)
	if err != nil {
		return failACK(), nil
	}
	index := f.Int32(1)
	candidates := h.store.RecommendFriendCandidates(uid, index, 10)
	list := make([]*pb.FriendInfoWire, 0, len(candidates))
	for _, c := range candidates {
		if c != nil {
			list = append(list, toWire(c))
		}
	}
	return pb.MarshalFriendListRsp(int32(pb.Err_Success), list), nil
}

// HandleSearch 9010：按名/UID 搜索（聚合口；命中返回单条 FRIENDINFO）。
func (h *FriendHandler) HandleSearch(uid int32, body []byte) ([]byte, error) {
	req, err := pb.ParseSearchReq(body)
	if err != nil {
		return failACK(), nil
	}
	var list []*pb.FriendInfoWire
	if req.Name != "" {
		var qid int32
		if n, serr := strconv.Atoi(req.Name); serr == nil && n > 0 {
			qid = int32(n)
		}
		if e, ok := h.store.FindFriendCandidate(req.Name, qid); ok {
			w := toWire(&e)
			list = []*pb.FriendInfoWire{w}
		}
	}
	return pb.MarshalFriendListRsp(int32(pb.Err_Success), list), nil
}

// HandleCancelApply 9012：撤销已发出的申请（双边清痕迹，幂等恒成功）。
func (h *FriendHandler) HandleCancelApply(uid int32, body []byte) ([]byte, []FriendPush, error) {
	target, err := pb.ParseUIDReq(body)
	if err != nil || target == 0 {
		return failACK(), nil, nil
	}
	h.store.CancelApply(uid, target)
	return okACK(), h.buildPushes(uid), nil
}

// HandleReport 9017：举报（无状态效果；解析通过即受理并落日志）。
func (h *FriendHandler) HandleReport(uid int32, body []byte) ([]byte, error) {
	req, err := pb.ParseReportReq(body)
	if err != nil || req.UID == 0 {
		return failACK(), nil
	}
	log.Printf("[FRIEND] report uid=%d target=%d type=%d content=%q", uid, req.UID, req.ReportType, req.Content)
	return okACK(), nil
}
