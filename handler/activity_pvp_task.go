// t3 M08 PVP 活动任务 handler（8013 推送 / 8014 领取 / 8015 RTATask 刷新）。
//
// 契约见 server/storage/activity_pvp_store.go 文件头；客户端 PVPTaskDataManager
// 按 isLogin 区分「整表替换」与「按 taskId 合并」，故登录全量用 BuildActivityPvpTaskPush(uid, true)，
// 领奖后用 false 只推变化项。
package handler

import (
	"server/model"
	"server/pb"
	"server/storage"
)

// PvpTaskHandler 处理 PVP 活动任务协议。
type PvpTaskHandler struct {
	store *storage.Store
}

// NewPvpTaskHandler 构造 PVP 活动任务 handler。
func NewPvpTaskHandler(s *storage.Store) *PvpTaskHandler {
	return &PvpTaskHandler{store: s}
}

// activityPvpTaskPayload 把任务进度编码成 TASKINFO（7 字段，与 8001 同构）。
func activityPvpTaskPayload(t *model.PlayerTaskProgress) []byte {
	if t == nil {
		return nil
	}
	info := &pb.WireTaskInfo{
		TaskID:      t.TaskID,
		CurSchedule: t.Cur,
		MaxSchedule: t.Max,
		State:       t.State,
		Type:        t.Type,
	}
	return pb.MarshalTaskInfo(info)
}

// BuildActivityPvpTaskPush 构造 8013 推送。
//
// isLogin=true：全量（登录首包）；false：只推「可领/已领」变化项（客户端按 taskId 合并）。
func (h *PvpTaskHandler) BuildActivityPvpTaskPush(uid int32, isLogin bool) []byte {
	list := h.store.ActivityPvpTasks(uid)
	if !isLogin {
		list = h.store.ActivityPvpPushTasks(uid)
	}
	payloads := make([][]byte, 0, len(list))
	for _, t := range list {
		if p := activityPvpTaskPayload(t); len(p) > 0 {
			payloads = append(payloads, p)
		}
	}
	return pb.MarshalActivityPvpTaskListPush(payloads, isLogin)
}

// HandleGetActivityTaskListReward 处理 8014 GetActivityTaskListReward{taskId}。
func (h *PvpTaskHandler) HandleGetActivityTaskListReward(uid int32, body []byte) ([]byte, []byte, *HandlerSync) {
	taskID, err := pb.ParseUIDReq(body)
	if err != nil || taskID <= 0 {
		return pb.MarshalGetActivityPvpTaskRewardS2C(int32(pb.Err_ParamError), nil, nil), nil, nil
	}
	before := takeSyncSnapshot(h.store, uid)
	st, task, rewards := h.store.ClaimActivityPvpTask(uid, taskID)
	code := nineTaskOpCode(st)
	rsp := pb.MarshalGetActivityPvpTaskRewardS2C(code, activityPvpTaskPayload(task), rewards)
	var sync *HandlerSync
	var push []byte
	if st == storage.NineTaskOpOK {
		sync = before.diff(h.store, uid)
		push = h.BuildActivityPvpTaskPush(uid, false)
	}
	return rsp, push, sync
}

// HandleRTATask 处理 8015 RTATask{}（请求体空，纯 ack + 重新下发 8013）。
//
// 客户端 RTADataManager.lua:598 注释「rta 任务刷新」；DataManager.lua:6790
// 只 ParseFromString 读 errorCode，因此回包只需 errorCode，真正的刷新靠 8013 推送。
func (h *PvpTaskHandler) HandleRTATask(uid int32) ([]byte, []byte) {
	rsp := pb.MarshalRTATaskS2C(int32(pb.Err_Success))
	return rsp, h.BuildActivityPvpTaskPush(uid, false)
}
