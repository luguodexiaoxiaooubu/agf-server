// M04 战姬图鉴社交族 handler（4018/4019/4020/4021/4022）。
//
// 【客户端消费口径（精读结论）】
//   - 所有请求的 id 都是图鉴战姬表 ID（tableId）：HandbookDataManager.lua:1072
//     SendMsg_ArmorGirlCommentGet(agId,index)、:1084 SendMsg_ArmorGirlCommentAdd(agId,comment)；
//     UIAGCommentCtrl.lua:32 SendMsg_ArmorGirlZanAdd(m_AgTableId,...)、:227
//     SendMsg_ArmorGirlCommentZan(m_AgTableId,commentId,...)。
//   - 4018 回包的 can 是**评论状态码**（DataManager.lua:3394
//     HandbookDataManager.UpdateCommentState(msg.can,msg.size)）：1 可评论 /
//     2 条件不足 / 3 今天已评论过；UIAGCommentCtrl.RefreshInput:96-116 据此
//     切换输入框。评论成功后客户端本地直接置 3（DataManager.lua:3380）。
//   - 4019 回包 concurrent repeated armorGirlComment + size；4020 回单条评论；
//     4021 回单条 ARMORGIRLZAN；4022 回「有赞记录的战姬列表」，供
//     UIHandbook_RoleListCtrl.RefreshGrid 显示点赞数。
//
// 【服务端口径】
//   - 评论/点赞按 tableId 持久化（storage/ag_social_store.go），每战姬每天
//     最多一条评论（服务端权威闸门，对应客户端状态码 3）。
//   - 本服务端单账号存档，没有跨玩家评论池与举报/审核链路；评论者昵称取
//     账号昵称。
//   - 【标注】can 只返回 1 或 3：状态 2「条件不足」在客户端对应科技等级/
//     支援战姬好感度门槛，服务端没有该门槛的配表证据，不编造判定。
package handler

import (
	"errors"
	"time"

	"server/config"
	"server/pb"
	"server/storage"
)

// 4018 评论状态码（客户端 UpdateCommentState 的取值）。
const (
	agCommentStateCan  int32 = 1 // 可评论
	agCommentStateDone int32 = 3 // 今天已评论过
)

// agCommentPageSize 是 4018 单页评论条数（客户端按 index 递增翻页，一次 20 条）。
const agCommentPageSize = 20

// AgSocialHandler 处理图鉴评论/点赞族。
type AgSocialHandler struct {
	store *storage.Store
	cfg   *config.ConfigManager
}

// NewAgSocialHandler 构造图鉴社交 handler。
func NewAgSocialHandler(store *storage.Store) *AgSocialHandler {
	cfg := config.GetConfigManager()
	return &AgSocialHandler{store: store, cfg: cfg}
}

// agToday 返回北京时间日号（YYYYMMDD），用于「每战姬每日一条」闸门。
func agToday() int32 {
	now := config.NowCST()
	return int32(now.Year())*10000 + int32(now.Month())*100 + int32(now.Day())
}

// commentToWire 把存储记录转成线格式。
func (h *AgSocialHandler) commentToWire(uid int32, c *storage.AgComment) *pb.AgCommentWire {
	if c == nil {
		return nil
	}
	name := ""
	if p, ok := h.store.GetPlayer(uid); ok && p != nil {
		name = p.Name
	}
	return &pb.AgCommentWire{
		Comment:   c.Comment,
		Zan:       c.Zan,
		IsZan:     c.Liked,
		Time:      c.Time,
		CommentID: c.CommentID,
		ID:        0, // 由调用方按 tableId 填充
		Name:      name,
	}
}

// HandleCommentGet 处理 4018 ArmorGirlCommentGet。
func (h *AgSocialHandler) HandleCommentGet(uid int32, body []byte) []byte {
	fail := func(code int32) []byte {
		raw, _ := pb.MarshalArmorGirlCommentGetRsp(&pb.ArmorGirlCommentGetRsp{ErrorCode: code})
		return raw
	}
	req, err := pb.UnmarshalArmorGirlCommentGetReq(body)
	if err != nil || req == nil || req.ID <= 0 {
		return fail(int32(pb.Err_ParamError))
	}
	all := h.store.AgComments(uid, req.ID)
	index := req.Index
	if index < 0 {
		index = 0
	}
	start := int(index) * agCommentPageSize
	if start > len(all) {
		start = len(all)
	}
	end := start + agCommentPageSize
	if end > len(all) {
		end = len(all)
	}
	page := make([]*pb.AgCommentWire, 0, end-start)
	for _, c := range all[start:end] {
		w := h.commentToWire(uid, c)
		if w == nil {
			continue
		}
		w.ID = req.ID
		page = append(page, w)
	}
	can := agCommentStateCan
	if h.store.AgLastCommentDay(uid, req.ID) == agToday() {
		can = agCommentStateDone
	}
	raw, err := pb.MarshalArmorGirlCommentGetRsp(&pb.ArmorGirlCommentGetRsp{
		ErrorCode: int32(pb.Err_Success),
		Comments:  page,
		Can:       can,
		Size:      int32(len(all)),
	})
	if err != nil {
		return fail(int32(pb.Err_ParamError))
	}
	return raw
}

// HandleCommentAdd 处理 4019 ArmorGirlCommentAdd。
func (h *AgSocialHandler) HandleCommentAdd(uid int32, body []byte) []byte {
	fail := func(code int32) []byte {
		raw, _ := pb.MarshalArmorGirlCommentAddRsp(&pb.ArmorGirlCommentAddRsp{ErrorCode: code})
		return raw
	}
	req, err := pb.UnmarshalArmorGirlCommentAddReq(body)
	if err != nil || req == nil || req.ID <= 0 {
		return fail(int32(pb.Err_ParamError))
	}
	now := int32(time.Now().Unix())
	_, list, addErr := h.store.AddAgComment(uid, req.ID, req.Comment, now, agToday())
	if addErr != nil {
		switch {
		case errors.Is(addErr, storage.ErrAgCommentAlreadyToday),
			errors.Is(addErr, storage.ErrAgCommentEmpty),
			errors.Is(addErr, storage.ErrAgCommentTooLong):
			return fail(int32(pb.Err_ParamError))
		default:
			return fail(int32(pb.Err_ParamError))
		}
	}
	out := make([]*pb.AgCommentWire, 0, len(list))
	for _, c := range list {
		w := h.commentToWire(uid, c)
		if w == nil {
			continue
		}
		w.ID = req.ID
		out = append(out, w)
	}
	raw, err := pb.MarshalArmorGirlCommentAddRsp(&pb.ArmorGirlCommentAddRsp{
		ErrorCode: int32(pb.Err_Success),
		Comments:  out,
		Size:      int32(len(list)),
	})
	if err != nil {
		return fail(int32(pb.Err_ParamError))
	}
	return raw
}

// HandleCommentZan 处理 4020 ArmorGirlCommentZan。
func (h *AgSocialHandler) HandleCommentZan(uid int32, body []byte) []byte {
	fail := func(code int32) []byte {
		raw, _ := pb.MarshalArmorGirlCommentZanRsp(&pb.ArmorGirlCommentZanRsp{ErrorCode: code})
		return raw
	}
	req, err := pb.UnmarshalArmorGirlCommentZanReq(body)
	if err != nil || req == nil || req.ID <= 0 || req.CommentID == "" {
		return fail(int32(pb.Err_ParamError))
	}
	c, zErr := h.store.ToggleAgCommentZan(uid, req.ID, req.CommentID, req.Add)
	if zErr != nil {
		return fail(int32(pb.Err_ParamError))
	}
	w := h.commentToWire(uid, c)
	if w != nil {
		w.ID = req.ID
	}
	raw, err := pb.MarshalArmorGirlCommentZanRsp(&pb.ArmorGirlCommentZanRsp{
		ErrorCode: int32(pb.Err_Success),
		Comment:   w,
	})
	if err != nil {
		return fail(int32(pb.Err_ParamError))
	}
	return raw
}

// HandleZanAdd 处理 4021 ArmorGirlZanAdd。
func (h *AgSocialHandler) HandleZanAdd(uid int32, body []byte) []byte {
	fail := func(code int32) []byte {
		raw, _ := pb.MarshalArmorGirlZanAddRsp(&pb.ArmorGirlZanAddRsp{ErrorCode: code})
		return raw
	}
	req, err := pb.UnmarshalArmorGirlZanAddReq(body)
	if err != nil || req == nil || req.ID <= 0 {
		return fail(int32(pb.Err_ParamError))
	}
	res, lErr := h.store.ToggleAgLike(uid, req.ID, req.Add)
	if lErr != nil || res == nil {
		return fail(int32(pb.Err_ParamError))
	}
	raw, err := pb.MarshalArmorGirlZanAddRsp(&pb.ArmorGirlZanAddRsp{
		ErrorCode: int32(pb.Err_Success),
		Zan:       &pb.AgZanWire{ID: res.TableID, Value: res.Value, IsZan: res.IsZan},
	})
	if err != nil {
		return fail(int32(pb.Err_ParamError))
	}
	return raw
}

// HandleZanGet 处理 4022 ArmorGirlZanGet（无请求字段）。
func (h *AgSocialHandler) HandleZanGet(uid int32, body []byte) []byte {
	f, err := pb.ParseFields(body)
	if err != nil {
		f = nil
	}
	_ = f
	recs := h.store.AgLikeRecords(uid)
	zans := make([]*pb.AgZanWire, 0, len(recs))
	for _, r := range recs {
		if r == nil {
			continue
		}
		zans = append(zans, &pb.AgZanWire{ID: r.TableID, Value: r.Value, IsZan: r.IsZan})
	}
	raw, err := pb.MarshalArmorGirlZanGetRsp(&pb.ArmorGirlZanGetRsp{
		ErrorCode: int32(pb.Err_Success),
		Zans:      zans,
	})
	if err != nil {
		return nil
	}
	return raw
}

// BuildHandBookShowPush 构造 4037 HandBookShowPush（图鉴展示位全量）。无记录时返回 nil。
func (h *AgSocialHandler) BuildHandBookShowPush(uid int32) []byte {
	entries := h.store.AgShowEntries(uid)
	if len(entries) == 0 {
		return nil
	}
	beans := make([]*pb.HandBookShowWire, 0, len(entries))
	for _, e := range entries {
		if e == nil {
			continue
		}
		beans = append(beans, &pb.HandBookShowWire{TableID: e.TableID, IsShow: e.IsShow, ShowTime: e.ShowTime})
	}
	raw, err := pb.MarshalHandBookShowPush(beans)
	if err != nil {
		return nil
	}
	return raw
}

// SetHandBookShow 写入图鉴展示位（4037 的数据源；当前无 C2S 触发点，
// 由 GM/后续图鉴设置协议调用），返回最新全量推送体。
func (h *AgSocialHandler) SetHandBookShow(uid, tableID int32, show bool, showTime int32) []byte {
	h.store.SetAgShow(uid, tableID, show, showTime)
	return h.BuildHandBookShowPush(uid)
}
