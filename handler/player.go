package handler

import (
	"fmt"
	"log"

	"google.golang.org/protobuf/proto"

	"server/config"
	"server/pb"
	"server/storage"
)

// PlayerHandler handles player options, profile, formations, etc.
type PlayerHandler struct {
	store *storage.Store
	cfg   *config.ConfigManager
}

// NewPlayerHandler creates PlayerHandler instance
func NewPlayerHandler(s *storage.Store, cfg *config.ConfigManager) *PlayerHandler {
	return &PlayerHandler{
		store: s,
		cfg:   cfg,
	}
}

// optKeyMultipleOnHooking 是 3008 = CONST.SETTING_TYPE.IS_MULTIPLE_ONHOOKING
// （client_dump/lua/Common/CONST.lua:280，注释「是否正在多次挂机」）。
// 客户端在挂机面板开始挂机时写 "1"、结束挂机时写 "0"（现场日志
// 17:00:27.940 发 10019 key=3008 value=0）。t209 用它给挂机会话开/封口。
const optKeyMultipleOnHooking = 3008

// SetOptionClientContext 是 10019 在服务端可见的传输生命周期。
//
// 10019 本身没有请求序号。TCP 可提供当前 battle PlaySessionID；HTTP 没有
// 可证明与 MOH StartedAt 同基准的时钟，因此只标记来源，供跨通道幂等配对。
type SetOptionClientContext struct {
	Transport     string
	PlaySessionID string
	SectionID     int32
}

// HandleSetOptionForClient 让 TCP/HTTP 两条 10019 通道共用同一业务入口。
func (h *PlayerHandler) HandleSetOptionForClient(uid int32, req *pb.SetOptionReq, ctx SetOptionClientContext) (*pb.SetOptionRsp, error) {
	if req == nil {
		return nil, fmt.Errorf("nil SetOptionReq")
	}

	var mohValue string
	hasMOHOption := false
	for _, opt := range req.Options {
		if opt == nil || opt.GetKey() != optKeyMultipleOnHooking {
			continue
		}
		mohValue = opt.GetValue()
		hasMOHOption = true
	}

	options := req.Options
	if hasMOHOption && mohValue == "0" {
		// 停单裁决必须发生在把 3008="0" 落库之前。若这是上一会话迟到的
		// HTTP 副本，Store 会忽略它并保留新会话的 3008="1"。
		options = optionsWithoutMOHControl(req.Options)
	}
	if len(options) > 0 {
		if err := h.store.SetPlayerOptions(uid, options); err != nil {
			log.Printf("[Player] SetPlayerOptions uid=%d err: %v", uid, err)
			return &pb.SetOptionRsp{ErrorCode: int32(pb.ErrorEnum_ErrorEnum_SysError)}, nil
		}
	}

	if hasMOHOption {
		switch mohValue {
		case "1":
			if err := h.store.StartMOHSessionForTransport(uid, storage.MOHSessionStartRequest{
				Transport:     ctx.Transport,
				PlaySessionID: ctx.PlaySessionID,
				SectionID:     ctx.SectionID,
			}); err != nil {
				log.Printf("[MOH] start failed uid=%d transport=%s: %v", uid, ctx.Transport, err)
			}
		case "0":
			if err := h.store.SealMOHSessionForTransport(uid, storage.MOHSessionStopRequest{
				Transport:     ctx.Transport,
				PlaySessionID: ctx.PlaySessionID,
			}); err != nil {
				log.Printf("[MOH] seal failed uid=%d transport=%s: %v", uid, ctx.Transport, err)
			}
		}
	}
	return &pb.SetOptionRsp{ErrorCode: int32(pb.Err_Success)}, nil
}

func optionsWithoutMOHControl(options []*pb.Option) []*pb.Option {
	out := make([]*pb.Option, 0, len(options))
	for _, opt := range options {
		if opt == nil || opt.GetKey() == optKeyMultipleOnHooking {
			continue
		}
		out = append(out, opt)
	}
	return out
}

// HandleSetSupportAuto 处理 CmdID 6031 (SetSupportAuto)。
//
// 客户端 fire-and-forget（t75 §1.2）：自动战斗配置面板点选时即时发送，
// 无回调、S2C 零读取。服务端只做持久化 + 存档值回显；6001/6003/6021 的
// BattleSquad.supportType/supportEnergy 下发填真值（见 squad 构造点）。
// 越界档位钳制不断连（storage.ClampSupportPrefs）。
func (h *PlayerHandler) HandleSetSupportAuto(uid int32, req *pb.SetSupportAutoReq) (*pb.SetSupportAutoRsp, error) {
	if req == nil {
		return nil, fmt.Errorf("nil SetSupportAutoReq")
	}
	if err := h.store.SetSupportPrefs(uid, req.SupportType, req.SupportEnergy); err != nil {
		log.Printf("[Player] SetSupportPrefs uid=%d err: %v", uid, err)
		// 玩家不存在：回显关闭档位（客户端忽略，仅不断连）。
		return &pb.SetSupportAutoRsp{SupportType: 0, SupportEnergy: 0}, nil
	}
	supportType, supportEnergy := h.store.GetSupportPrefs(uid)
	return &pb.SetSupportAutoRsp{SupportType: supportType, SupportEnergy: supportEnergy}, nil
}

// HandleFormationDefault 处理 CmdID 1005 (FormationDefault)
func (h *PlayerHandler) HandleFormationDefault(uid int32, req *pb.FormationDefaultReq) (*pb.FormationDefaultRsp, error) {
	if req == nil {
		return nil, fmt.Errorf("nil FormationDefaultReq")
	}
	if req.SquadID <= 0 || req.SquadID > 10 {
		return &pb.FormationDefaultRsp{ErrorCode: int32(pb.ErrorEnum_ErrorEnum_FAIL)}, nil
	}
	if err := h.store.SetDefaultFormation(uid, req.SquadID); err != nil {
		log.Printf("[Player] SetDefaultFormation uid=%d squad=%d err: %v", uid, req.SquadID, err)
		return &pb.FormationDefaultRsp{ErrorCode: int32(pb.ErrorEnum_ErrorEnum_SysError)}, nil
	}
	return &pb.FormationDefaultRsp{ErrorCode: int32(pb.Err_Success)}, nil
}

// BuildTaskListPush 已被 TaskHandler.BuildTaskListPush 取代（t13）。
//
// 【保留原因】历史调用方（早期测试/调试脚本）仍引用该方法名；空实现会让
// 8003 首屏任务列表恒为空，因此这里**委托**给真实实现，避免出现「有人误用
// 就静默空表」的陷阱。
//
// DEPRECATED: 新代码请直接用 (*TaskHandler).BuildTaskListPush(uid) []byte，
// 它返回客户端 TASKINFO 线格式的手写字节（生成物 pb.TaskInfo 是旧版不兼容）。
func (h *PlayerHandler) BuildTaskListPush(uid int32) *pb.TaskList_S2C_Push {
	th := NewTaskHandler(h.store, h.cfg)
	body := th.BuildTaskListPush(uid)
	// 用 pb.Fields 反解回生成物只是为了兼容旧签名 —— 调用方不应依赖 Tasks 内容。
	push := &pb.TaskList_S2C_Push{
		Tasks:  []*pb.TaskInfo{},
		Renown: []*pb.Renown{},
	}
	if len(body) == 0 {
		return push
	}
	// RENOWN 的线格式与生成物 pb.Renown 完全一致（renownId=1/num=2/level=3/id=4），
	// 因此这里可以直接用 proto.Unmarshal 还原（TASKINFO 则不行，见 task.go 头注释）。
	if fields, err := pb.ParseFields(body); err == nil {
		for _, raw := range fields.Msgs(2) {
			renown := &pb.Renown{}
			if err := proto.Unmarshal(raw, renown); err == nil {
				push.Renown = append(push.Renown, renown)
			}
		}
	}
	return push
}

// BuildMailPush builds the mail list for CmdID 11004 (MailPush_S2C).
// 客户端 DataManager.OnMailPush 全量接收 11004 并写入 MailDataManager，不按 Params 过滤，
// 因此所有可见邮件（含常规系统邮件与 GM 动态邮件）均通过 11004 下发。
func (h *PlayerHandler) BuildMailPush(uid int32) *pb.MailPushRsp {
	push := &pb.MailPushRsp{Mails: []*pb.MailInfoItem{}}
	mails, err := BuildMailsRsp(h.store, uid)
	if err != nil {
		return push
	}
	if len(mails.Mails) > 0 {
		push.Mails = mails.Mails
	}
	return push
}
