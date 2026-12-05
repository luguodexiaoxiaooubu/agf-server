// t3 M08 任务域统一分发入口（8007/8008/8009/8011/8014/8015）。
//
// 【为什么需要这个文件】
// server/network/http_gateway.go 与 tcp_server.go 是巨型 switch，且属于
// 「公共网络路由」串行任务范围（t3 明令不得修改）。为了让 M08 业务能够被一行接入，
// 这里提供一个**单点域分发函数**：网络层只需在 switch 里加
//
//	case pb.CmdEnum_CmdEnum_GetNineTaskReward: …d.M08.Handle(uid, cmd, body)…
//
// 即可，无需了解九宫格/PVP 任务/家园互动的任何细节。
//
// 未在此登记的 msgID（8001-8004 主任务族）已由既有 switch 分支处理，不重复接管：
// Handle 返回 handled=false，网络层保持原有行为（含未实现日志），绝不空成功。
package handler

import (
	"server/config"
	"server/pb"
	"server/storage"
)

// DomainPush 是一条需要由网络层下发的推送（含目标 CmdID）。
type DomainPush struct {
	CmdID int32
	Body  []byte
}

// DomainReply 是一次域分发的完整结果。
type DomainReply struct {
	Rsp    []byte
	Pushes []DomainPush
	Sync   *HandlerSync
}

// M08Domain 聚合 M08 任务域的 handler。
type M08Domain struct {
	NineTask        *NineTaskHandler
	PvpTask         *PvpTaskHandler
	HomeInteractive *HomeInteractiveHandler
}

// NewM08Domain 构造 M08 域分发器。
func NewM08Domain(store *storage.Store, cfg *config.ConfigManager) *M08Domain {
	return &M08Domain{
		NineTask:        NewNineTaskHandler(store),
		PvpTask:         NewPvpTaskHandler(store),
		HomeInteractive: NewHomeInteractiveHandler(store),
	}
}

// BuildM08LoginPushes 返回登录时需要下发的 M08 推送（8012 互动开关 + 8013 全量任务）。
//
// 8010（九宫格任务进度）不在此列：客户端从不主动请求 GetNineTaskList，
// 库结构只能由 8007 的 S2C 提供，而该 S2C 需由登录流程或网络层按需触发
// （见 docs/analysis/protocol_matrix_20261103.md 与 NineTasksDataManager 精读结论）。
func (d *M08Domain) BuildM08LoginPushes(uid int32) []DomainPush {
	out := make([]DomainPush, 0, 2)
	if body := d.HomeInteractive.BuildHomeInteractiveInitPush(); len(body) > 0 {
		out = append(out, DomainPush{CmdID: int32(pb.CmdEnum_CmdEnum_HomeInteractiveInitPush), Body: body})
	}
	if body := d.PvpTask.BuildActivityPvpTaskPush(uid, true); len(body) > 0 {
		out = append(out, DomainPush{CmdID: int32(pb.CmdEnum_CmdEnum_ActivityTaskListPush), Body: body})
	}
	return out
}

// Handle 处理一条 M08 请求。handled=false 表示该 msgID 不属于本域（网络层保持原逻辑）。
func (d *M08Domain) Handle(uid int32, cmd pb.CmdEnum, body []byte) (reply DomainReply, handled bool) {
	switch cmd {
	case pb.CmdEnum_CmdEnum_GetNineTaskList:
		// 客户端 RequestCenter.GetNineTaskList 已整段注释（不发该请求），
		// 但 S2C 仍需可达：由登录流程或 GM/调试触发。
		return DomainReply{Rsp: d.NineTask.BuildNineTaskListS2C(uid, int32(pb.Err_Success))}, true
	case pb.CmdEnum_CmdEnum_GetNineTaskReward:
		rsp, push, sync := d.NineTask.HandleGetNineTaskReward(uid, body)
		reply = DomainReply{Rsp: rsp, Sync: sync}
		if len(push) > 0 {
			reply.Pushes = append(reply.Pushes, DomainPush{CmdID: int32(pb.CmdEnum_CmdEnum_NineTaskPush), Body: push})
		}
		return reply, true
	case pb.CmdEnum_CmdEnum_GetNineGroupReward:
		rsp, push, sync := d.NineTask.HandleGetNineGroupReward(uid, body)
		reply = DomainReply{Rsp: rsp, Sync: sync}
		if len(push) > 0 {
			reply.Pushes = append(reply.Pushes, DomainPush{CmdID: int32(pb.CmdEnum_CmdEnum_NineTaskPush), Body: push})
		}
		return reply, true
	case pb.CmdEnum_CmdEnum_HomeInteractiveNumUp:
		rsp, push := d.HomeInteractive.HandleHomeInteractiveNumUp(uid)
		reply = DomainReply{Rsp: rsp}
		if len(push) > 0 {
			reply.Pushes = append(reply.Pushes, DomainPush{CmdID: int32(pb.CmdEnum_CmdEnum_NineTaskPush), Body: push})
		}
		return reply, true
	case pb.CmdEnum_CmdEnum_GetActivityTaskListReward:
		rsp, push, sync := d.PvpTask.HandleGetActivityTaskListReward(uid, body)
		reply = DomainReply{Rsp: rsp, Sync: sync}
		if len(push) > 0 {
			reply.Pushes = append(reply.Pushes, DomainPush{CmdID: int32(pb.CmdEnum_CmdEnum_ActivityTaskListPush), Body: push})
		}
		return reply, true
	case pb.CmdEnum_CmdEnum_RTATask:
		rsp, push := d.PvpTask.HandleRTATask(uid)
		reply = DomainReply{Rsp: rsp}
		if len(push) > 0 {
			reply.Pushes = append(reply.Pushes, DomainPush{CmdID: int32(pb.CmdEnum_CmdEnum_ActivityTaskListPush), Body: push})
		}
		return reply, true
	}
	return DomainReply{}, false
}
