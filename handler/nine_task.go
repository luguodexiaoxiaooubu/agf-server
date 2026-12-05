// t3 M08 九宫格任务 handler（8007 GetNineTaskList / 8008 GetNineTaskReward /
// 8009 GetNineGroupReward + 8010 NineTaskPush）。
//
// 契约与客户端消费口径见 server/storage/nine_task_store.go 文件头；
// 本层只做三件事：解析请求 → 调 storage → 按 proto 字段号回包。
//
// Deltas：8008/8009 会发放组奖励（道具/货币），因此必须返回 HandlerSync，
// 否则客户端背包不刷新（sync.go 顶部说明的既有缺陷模式）。
package handler

import (
	"server/model"
	"server/pb"
	"server/storage"
)

// NineTaskHandler 处理九宫格任务三协议。
type NineTaskHandler struct {
	store *storage.Store
}

// NewNineTaskHandler 构造九宫格任务 handler。
func NewNineTaskHandler(s *storage.Store) *NineTaskHandler {
	return &NineTaskHandler{store: s}
}

// nineTaskPayload 把一条任务进度编码成 NINETASKINFO。
func nineTaskPayload(t *model.PlayerTaskProgress) []byte {
	if t == nil {
		return nil
	}
	return pb.MarshalNineTaskInfo(t.TaskID, t.Cur, t.Max, t.State)
}

// nineTaskPayloads 批量编码（nil 条目跳过）。
func nineTaskPayloads(list []*model.PlayerTaskProgress) [][]byte {
	out := make([][]byte, 0, len(list))
	for _, t := range list {
		if p := nineTaskPayload(t); len(p) > 0 {
			out = append(out, p)
		}
	}
	return out
}

// nineLibraryPayloads 把库视图编码成 NINELIBRARYINFO 列表。
func nineLibraryPayloads(views []*storage.NineTaskView) [][]byte {
	out := make([][]byte, 0, len(views))
	for _, v := range views {
		if v == nil {
			continue
		}
		group := pb.MarshalNineGroupInfo(v.GroupID, v.GroupState, v.UnlockTime, nineTaskPayloads(v.Tasks))
		out = append(out, pb.MarshalNineLibraryInfo(v.LibraryID, group))
	}
	return out
}

// BuildNineTaskListS2C 构造 8007 的响应（登录/面板打开时下发全量库结构）。
func (h *NineTaskHandler) BuildNineTaskListS2C(uid int32, errorCode int32) []byte {
	views := h.store.NineTaskViews(uid)
	return pb.MarshalGetNineTaskListS2C(errorCode, nineLibraryPayloads(views))
}

// BuildNineTaskPush 构造 8010 推送（当前组全部任务进度，客户端按 taskId 合并）。
func (h *NineTaskHandler) BuildNineTaskPush(uid int32) []byte {
	var list []*model.PlayerTaskProgress
	for _, v := range h.store.NineTaskViews(uid) {
		list = append(list, v.Tasks...)
	}
	if len(list) == 0 {
		return nil
	}
	return pb.MarshalNineTaskListPush(nineTaskPayloads(list))
}

// nineTaskOpCode 把写操作结论映射成协议错误码。
func nineTaskOpCode(st storage.NineTaskOpStatus) int32 {
	switch st {
	case storage.NineTaskOpOK, storage.NineTaskOpAlready:
		return int32(pb.Err_Success)
	case storage.NineTaskOpNotReady:
		return int32(pb.ErrorEnum_ErrorEnum_NotUpToCondition)
	default:
		return int32(pb.Err_ParamError)
	}
}

// HandleGetNineTaskReward 处理 8008 GetNineTaskReward{taskId}。
//
// 返回值：rsp（_S2C）、push（8010 载荷，可为 nil）、sync（组奖励/消耗带来的背包变化）。
func (h *NineTaskHandler) HandleGetNineTaskReward(uid int32, body []byte) ([]byte, []byte, *HandlerSync) {
	taskID, err := pb.ParseUIDReq(body)
	if err != nil || taskID <= 0 {
		return pb.MarshalGetNineTaskRewardS2C(int32(pb.Err_ParamError), nil, nil), nil, nil
	}
	before := takeSyncSnapshot(h.store, uid)
	st, task, rewards := h.store.ClaimNineTask(uid, taskID)
	// t77: 8008 必须回带本条任务自己的奖励（NinetaskData.rewards 第一段）。
	// 修复前这里硬编码 nil，客户端收到 Success 后按空 rewards 弹结算面板，
	// 玩家点了「领取」但背包不增加 —— 这是最直接的领奖断链。
	rsp := pb.MarshalGetNineTaskRewardS2C(nineTaskOpCode(st), nineTaskPayload(task), rewards)
	var sync *HandlerSync
	if st == storage.NineTaskOpOK {
		sync = before.diff(h.store, uid)
	}
	var push []byte
	if st == storage.NineTaskOpOK {
		push = h.BuildNineTaskPush(uid)
	}
	return rsp, push, sync
}

// HandleGetNineGroupReward 处理 8009 GetNineGroupReward{groupId}。
func (h *NineTaskHandler) HandleGetNineGroupReward(uid int32, body []byte) ([]byte, []byte, *HandlerSync) {
	groupID, err := pb.ParseUIDReq(body)
	if err != nil || groupID <= 0 {
		return pb.MarshalGetNineGroupRewardS2C(int32(pb.Err_ParamError), nil, nil, 0), nil, nil
	}
	before := takeSyncSnapshot(h.store, uid)
	st, view, rewards := h.store.ClaimNineGroup(uid, groupID)
	code := nineTaskOpCode(st)
	var groupPayload []byte
	libraryID := int32(0)
	if view != nil {
		groupPayload = pb.MarshalNineGroupInfo(view.GroupID, view.GroupState, view.UnlockTime, nineTaskPayloads(view.Tasks))
		libraryID = view.LibraryID
	}
	rsp := pb.MarshalGetNineGroupRewardS2C(code, groupPayload, rewards, libraryID)
	var sync *HandlerSync
	var push []byte
	if st == storage.NineTaskOpOK {
		sync = before.diff(h.store, uid)
		push = h.BuildNineTaskPush(uid)
	}
	return rsp, push, sync
}
