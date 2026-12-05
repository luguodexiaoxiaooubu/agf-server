package handler

// ============================================================================
// CmdID 12028 CheckActivityReplay —— 常驻活动（活动回放）页签状态
//
// 契约依据：client_dump/protos/Activity.proto:607-615
//
//	message CheckActivityReplay {}                    // 无字段，客户端发空 body
//	message CheckActivityReplay_S2C {
//	    required int32 errorCode   = 1;
//	    required bool  can         = 2;
//	    repeated int32 redPointIds = 3;
//	    repeated int32 completeIds = 4;
//	}
//
// 客户端侧（inspect_lua.py 全边界精读，均已确认读到闭合 end）：
//   - 发送：RequestCenter.SendMsg_CheckActivityReplay()
//           client_dump/lua/Logic/RequestCenter.lua:2674-2676
//           构造 Activity_pb.CheckActivityReplay() 后 WriteBuffer(12028, msg)；
//           WriteBuffer → NetWorkManager.SendMessage → Define.networkMgr:SendMessageHttp
//           ⇒ 走 HTTP AppInterface 通道。
//   - 触发点：
//       client_dump/lua/UI/Misc/UICopyMainCtrl.lua:215-274 OnTabClick
//           elseif index == CONST.PVE_TYPE.ACTIVITYREPLAY then SendMsg_CheckActivityReplay()
//       client_dump/lua/UI/Misc/UICopyMainCtrl.lua:285-358 InitData
//           :299-301 若当前页签已是 ACTIVITYREPLAY 则进面板时也发一次
//   - 回包：UICopyMainCtrl.CheckActivityReplay(msg)
//           client_dump/lua/UI/Misc/UICopyMainCtrl.lua:152-164
//             if msg.errorCode == ErrorDefine_pb.Success then
//                 ReplayRedPointIds = msg.redPointIds
//                 ReplaycompleteIds = msg.completeIds
//                 if msg.can then m_CurTab = CONST.PVE_TYPE.ACTIVITYREPLAY
//                                  PveDataManager.SetCopyMainTabIndex(...)
//                                  AudioLineManager.Play(CONST.AUDIO.SWITCH_TAB)
//                                  this.Refresh() end
//             end
//           ⇒ errorCode 必须是 9（ErrorDefine_pb.Success = 9），否则整段静默。
//           ⇒ can == true 才切页并 Refresh。
//   - 渲染：UICopyMainCtrl.RefreshActivityReplay() :1111-1138
//             遍历 TimeeventData_Xls.xls 筛 isResident == 1 且
//             TimeCenter.Now() >= eventShowTime；按 eventNumber 升序；不足 6 条补零占位。
//           UICopyMainCtrl.RefreshCell() :1215-1239
//             Reddot 由 ReplayRedPointIds 命中 data.id 点亮、Finish 由 ReplaycompleteIds 命中点亮；
//             两者只做点亮，先 SetActive(false) 起手 ⇒ 空数组 = 无红点/无已完成角标。
//
// can 的真实计算口径：
//   客户端页签可见性判据（UICopyMainCtrl.lua:355）：
//       Tabs[ACTIVITYREPLAY].Click:SetActive(
//           SystemconfigData_Xls.GetExcelData('99900287').data1 == 1)
//   ⇒ 服务端用同一张配表同一行同一字段判定。
//
// redPointIds 判定口径（W2 升级，full_game_20261118）：
//   常驻活动 id 加入 redPointIds 的条件：
//     该活动 taskGroup != 0 且 eventTasks 中存在 state == 1（已完成未领取）的任务。
//   这正是客户端 MissionDataManager 对活动任务红点的判据。
//
// completeIds 判定口径：
//   常驻活动 id 加入 completeIds 的条件：
//     该活动所有章节的所有关卡 PlayerSection.State == 2（已通关）。
//     无章节的活动不计入 completeIds（无关卡可完成）。
// ============================================================================

import (
	"server/config"
	"server/pb"
)

// systemConfigActivityReplaySwitch 是「活动本常驻开关」的配表行号。
const systemConfigActivityReplaySwitch int32 = 99900287

// HandleCheckActivityReplay (MsgID: 12028) —— 常驻活动页签状态查询。
//
// W2 升级：通过 ActivityFullManager 枚举全部 51 个 isResident=1 活动，
// 结合玩家存档计算真实的 redPointIds 和 completeIds。
func (h *ActivityHandler) HandleCheckActivityReplay(uid int32, req *pb.CheckActivityReplayReq) *pb.CheckActivityReplayRsp {
	_ = req // 空消息，无入参可用

	can := h.activityReplayEnabled()

	// 即使 can==false 也计算红点/完成（客户端可能缓存上一次结果），
	// 但空列表仍然是 safe default。
	afm := config.GetActivityFullManager()
	residents := afm.ResidentActivities()

	var redPointIDs []int32
	var completeIDs []int32

	if h.store != nil && h.cfg != nil && uid > 0 {
		for _, r := range residents {
			event, ok := h.cfg.GetActivityEvent(r.ID)
			if !ok || event == nil {
				continue
			}

			// 检查红点：活动任务中有 state==1（已完成未领取）的
			if event.TaskGroup != 0 {
				if h.hasUnclaimedActivityTask(uid, event.TaskGroup) {
					redPointIDs = append(redPointIDs, r.ID)
				}
			}

			// 检查完成：所有章节所有关卡都已通关（state==2）
			if h.isActivityAllCleared(uid, event) {
				completeIDs = append(completeIDs, r.ID)
			}
		}
	}

	return &pb.CheckActivityReplayRsp{
		ErrorCode:   int32(pb.Err_Success),
		Can:         can,
		RedPointIds: redPointIDs,
		CompleteIds: completeIDs,
	}
}

// activityReplayEnabled 读配表 99900287.data1（活动本常驻开关）。
func (h *ActivityHandler) activityReplayEnabled() bool {
	if h.cfg == nil {
		return false
	}
	sc, ok := h.cfg.GetSystemConfig(systemConfigActivityReplaySwitch)
	if !ok || sc == nil {
		return false
	}
	return sc.Data1Int() == 1
}

// hasUnclaimedActivityTask 判断某活动任务组是否存在 state==1 的任务。
//
// state 语义（PlayerTaskProgress 三态，与客户端 MissionDataManager 一致）：
//
//	0 = 进行中（进度不足）
//	1 = 可领取（进度已满但未领取）
//	2 = 已领取
func (h *ActivityHandler) hasUnclaimedActivityTask(uid, taskGroup int32) bool {
	grp, ok := h.cfg.GetEventTaskGroup(taskGroup)
	if !ok || grp == nil {
		return false
	}
	for _, taskID := range grp.ContainTask {
		prog, found := h.store.ActivityTaskProgress(uid, taskID)
		if found && prog != nil && prog.State == 1 {
			return true
		}
	}
	return false
}

// isActivityAllCleared 判断某活动的所有章节所有关卡是否都已通关。
// 如果活动没有章节（无 subEvent 或无 sections），返回 false。
func (h *ActivityHandler) isActivityAllCleared(uid int32, event *config.ActivityEventConfig) bool {
	subIDs := h.cfg.ActivitySubIDsForEvent(event.ID)
	if len(subIDs) == 0 {
		return false
	}
	hasSections := false
	for _, subID := range subIDs {
		sub, ok := h.cfg.GetActivitySub(subID)
		if !ok || sub == nil {
			continue
		}
		chapterIDs := h.cfg.ActivityChapterIDsForSub(sub.ID, event.ID)
		for _, chID := range chapterIDs {
			chCfg, ok := h.cfg.GetActivityChapter(chID)
			if !ok || chCfg == nil {
				continue
			}
			for _, secID := range chCfg.Sections {
				hasSections = true
				sec, found := h.store.GetPlayerSection(uid, secID)
				if !found || sec == nil || sec.State != 2 {
					return false
				}
			}
		}
	}
	return hasSections
}
