// t106 profile-family handlers (HTTP only; redline: no TCP cases for these CmdIDs).
//
// Convention (t99): handlers embed errorCode in ack bytes and never return Go
// errors; the gateway applies snapshot/appendPlayerDelta on success only.
package handler

import (
	"server/config"
	"server/game"
	"server/pb"
	"server/storage"
)

type ProfileHandler struct{ store *storage.Store }

func NewProfileHandler(s *storage.Store) *ProfileHandler { return &ProfileHandler{store: s} }
func profileErrCode(err error) int32 {
	switch err {
	case nil:
		return int32(pb.Err_Success)
	case storage.ErrProfileDuplicate:
		return int32(pb.Err_Locked)
	case storage.ErrProfileNoStock:
		return int32(pb.ErrorEnum_ErrorEnum_InsufficientToConsume)
	case storage.ErrProfileNoTable:
		return int32(pb.ErrorEnum_ErrorEnum_ItemUnAvailable)
	case storage.ErrProfileBirthdayRepeat:
		return int32(pb.ErrorEnum_ErrorEnum_BirthdayRepeat)
	default:
		return int32(pb.Err_ParamError)
	}
}

// ---- S1 ----
func (h *ProfileHandler) HandleChangeName(uid int32, body []byte) []byte {
	name, err := pb.ParseChangePlayerNameReq(body)
	if err != nil {
		return pb.MarshalChangePlayerNameRsp(int32(pb.Err_ParamError), "")
	}
	if err := h.store.SetPlayerName(uid, name); err != nil {
		code := int32(pb.Err_ParamError)
		if err == storage.ErrProfileBadParam && name != "" {
			code = int32(pb.Err_NameIncompatible)
		}
		return pb.MarshalChangePlayerNameRsp(code, "")
	}
	return pb.MarshalChangePlayerNameRsp(int32(pb.Err_Success), name)
}
func (h *ProfileHandler) HandleChangeBirthday(uid int32, body []byte) []byte {
	mmdd, itemID, err := pb.ParseChangeBirthdayReq(body)
	if err != nil {
		return pb.MarshalChangeBirthdayRsp(int32(pb.Err_ParamError), 0, 0)
	}
	if err := h.store.SetPlayerBirthday(uid, mmdd, itemID); err != nil {
		return pb.MarshalChangeBirthdayRsp(profileErrCode(err), 0, 0)
	}
	return pb.MarshalChangeBirthdayRsp(int32(pb.Err_Success), mmdd, itemID)
}
func (h *ProfileHandler) HandleChangeContent(uid int32, body []byte) []byte {
	content, err := pb.ParseChangeContentReq(body)
	if err != nil {
		return pb.MarshalChangeContentRsp(int32(pb.Err_ParamError), "")
	}
	if err := h.store.SetPlayerContent(uid, content); err != nil {
		return pb.MarshalChangeContentRsp(profileErrCode(err), "")
	}
	return pb.MarshalChangeContentRsp(int32(pb.Err_Success), content)
}
func (h *ProfileHandler) HandleChangeShow(uid int32, body []byte) []byte {
	ids, err := pb.ParseChangeShowReq(body)
	if err != nil {
		return pb.MarshalChangeShowRsp(int32(pb.Err_ParamError), nil)
	}
	applied, err := h.store.ApplyShowIDs(uid, ids)
	if err != nil {
		return pb.MarshalChangeShowRsp(profileErrCode(err), nil)
	}
	return pb.MarshalChangeShowRsp(int32(pb.Err_Success), applied)
}
func (h *ProfileHandler) HandleChangeIcon(uid int32, body []byte) []byte {
	icon, head, err := pb.ParseChangeIconReq(body)
	if err != nil {
		return pb.MarshalChangeIconRsp(int32(pb.Err_ParamError), 0, 0)
	}
	finalIcon, finalHead, err := h.store.ApplyPlayerIcon(uid, icon, head)
	if err != nil {
		return pb.MarshalChangeIconRsp(profileErrCode(err), 0, 0)
	}
	return pb.MarshalChangeIconRsp(int32(pb.Err_Success), finalIcon, finalHead)
}
func (h *ProfileHandler) HandleChangeCommander(uid int32, body []byte) []byte {
	id, err := pb.ParseChangeCommanderReq(body)
	if err != nil {
		return pb.MarshalChangeCommanderRsp(int32(pb.Err_ParamError), 0)
	}
	if err := h.store.SetCommander(uid, id); err != nil {
		return pb.MarshalChangeCommanderRsp(profileErrCode(err), 0)
	}
	return pb.MarshalChangeCommanderRsp(int32(pb.Err_Success), id)
}
func (h *ProfileHandler) HandleChangeNamecard(uid int32, body []byte) []byte {
	nc, bg, err := pb.ParseChangeNamecardReq(body)
	if err != nil {
		return pb.MarshalChangeNamecardRsp(int32(pb.Err_ParamError), 0, 0)
	}
	finalNC, finalBG, err := h.store.ApplyNamecard(uid, nc, bg)
	if err != nil {
		return pb.MarshalChangeNamecardRsp(profileErrCode(err), 0, 0)
	}
	return pb.MarshalChangeNamecardRsp(int32(pb.Err_Success), finalNC, finalBG)
}
func (h *ProfileHandler) HandleChangeSkinBG(uid int32, body []byte) []byte {
	v, err := pb.ParseChangeSkinBGReq(body)
	if err != nil {
		return pb.MarshalChangeSkinBGRsp(int32(pb.Err_ParamError), 0)
	}
	if err := h.store.SetSkinBG(uid, v); err != nil {
		return pb.MarshalChangeSkinBGRsp(profileErrCode(err), 0)
	}
	return pb.MarshalChangeSkinBGRsp(int32(pb.Err_Success), v)
}
func (h *ProfileHandler) HandleChangeDIYGroup(uid int32, body []byte) []byte {
	g, err := pb.ParseChangeDIYGroupReq(body)
	if err != nil {
		return pb.MarshalChangeDIYGroupRsp(int32(pb.Err_ParamError), nil)
	}
	if g.GetArmorGirlId() > 0 && (g.GetType() == 1 || g.GetType() == 0) && g.GetFashionId() > 0 {
		agTableID := g.GetArmorGirlId()
		reqFashionID := g.GetFashionId()
		cfg := config.GetConfigManager()
		if cfg != nil {
			if sup, ok := cfg.GetSupportAG(agTableID); ok && sup != nil {
				if reqFashionID != sup.ShowAG {
					return pb.MarshalChangeDIYGroupRsp(errAGFashionNotExist, nil)
				}
			} else {
				resolvedID, failCode := resolveArmorGirlFashionID(agTableID, reqFashionID)
				if failCode != 0 {
					return pb.MarshalChangeDIYGroupRsp(failCode, nil)
				}
				curDIYFashionID := h.store.GetDIYGroupFashionID(uid, g.GetId())
				if !playerOwnsFashion(h.store, uid, agTableID, curDIYFashionID, resolvedID, true) {
					return pb.MarshalChangeDIYGroupRsp(errAGFashionNotExist, nil)
				}
			}
		}
	}
	cur, err := h.store.UpsertDIYGroup(uid, g)
	if err != nil {
		return pb.MarshalChangeDIYGroupRsp(profileErrCode(err), nil)
	}
	return pb.MarshalChangeDIYGroupRsp(int32(pb.Err_Success), storage.DIYToPb(cur))
}
func (h *ProfileHandler) HandleChangeShowDIYGroup(uid int32, body []byte) []byte {
	id, err := pb.ParseChangeShowDIYGroupReq(body)
	if err != nil {
		return pb.MarshalChangeDIYGroupRsp(int32(pb.Err_ParamError), nil)
	}
	cur, err := h.store.SetShowDIYGroup(uid, id)
	if err != nil {
		return pb.MarshalChangeDIYGroupRsp(profileErrCode(err), nil)
	}
	return pb.MarshalChangeDIYGroupRsp(int32(pb.Err_Success), storage.DIYToPb(cur))
}

// ---- S2 (gateway sandwiches 10011 Delta on success via profileOK) ----
func (h *ProfileHandler) HandleBuyPower(uid int32, body []byte) []byte {
	typeID, err := pb.ParseGetPowerReq(body)
	if err != nil {
		return pb.MarshalGetPowerRsp(int32(pb.Err_ParamError), 0)
	}
	if _, err := h.store.BuyPower(uid, typeID); err != nil {
		return pb.MarshalGetPowerRsp(profileErrCode(err), 0)
	}
	return pb.MarshalGetPowerRsp(int32(pb.Err_Success), typeID)
}
func (h *ProfileHandler) HandleSynthItem(uid int32, body []byte) []byte {
	id, num, err := pb.ParseItemUpReq(body)
	if err != nil {
		return pb.MarshalErrorOnly(int32(pb.Err_ParamError))
	}
	if _, err := h.store.SynthesizeItem(uid, id, num); err != nil {
		return pb.MarshalErrorOnly(profileErrCode(err))
	}
	return pb.MarshalErrorOnly(int32(pb.Err_Success))
}
func (h *ProfileHandler) HandleExchangeItem(uid int32, body []byte) []byte {
	modelID, count, err := pb.ParseItemExchangeReq(body)
	if err != nil {
		return pb.MarshalItemExchangeRsp(int32(pb.Err_ParamError), nil)
	}
	rewards, err := h.store.ExchangeItem(uid, modelID, count)
	if err != nil {
		return pb.MarshalItemExchangeRsp(profileErrCode(err), nil)
	}
	return pb.MarshalItemExchangeRsp(int32(pb.Err_Success), rewards)
}

// HandleSetAge implements 10126 SetPlayerAge（t111/F3：真实发送点
// RequestCenter.SetAge，UIJPAgeCtrl:69 / UIStoreCtrl:2172 可达；回调关闭确认面板）。
// Req consumeLevel 原样回显（set-only，无拉取口，持久化无意义）；
// maxConsumeLimit / cumulativeRecharge 服务端无真源，省略（optional，客户端 nil 容忍）。
func (h *ProfileHandler) HandleSetAge(uid int32, body []byte) []byte {
	level, err := pb.ParseSetPlayerAgeReq(body)
	if err != nil || level <= 0 {
		return pb.MarshalSetPlayerAgeRsp(int32(pb.Err_ParamError), 0)
	}
	if _, ok := h.store.GetPlayer(uid); !ok {
		return pb.MarshalSetPlayerAgeRsp(int32(pb.Err_TokenError), 0)
	}
	return pb.MarshalSetPlayerAgeRsp(int32(pb.Err_Success), level)
}
func (h *ProfileHandler) HandleUseOptionalItem(uid int32, body []byte) []byte {
	id, rewardIDs, num, err := pb.ParseUseOptionalItemReq(body)
	if err != nil {
		return pb.MarshalRewardsRsp(int32(pb.Err_ParamError), nil)
	}
	rewards, err := h.store.UseOptionalItem(uid, id, rewardIDs, num)
	if err != nil {
		return pb.MarshalRewardsRsp(profileErrCode(err), nil)
	}
	return pb.MarshalRewardsRsp(int32(pb.Err_Success), rewards)
}
func (h *ProfileHandler) HandleClaimExpTask(uid int32, body []byte) []byte {
	ids, err := pb.ParseExperienceTaskReq(body)
	if err != nil {
		return pb.MarshalExperienceTaskRsp(int32(pb.Err_ParamError), nil, nil)
	}
	// t49：领取前必须过「是否达成」校验（详见 handler/quests.go 头注释）。
	//
	// 修复前的缺陷：storage.ClaimExpTask 只查「id 在表里 + 未领过」，完全不看进度，
	// 因此 state=0（未完成）的历练任务也能直接领奖，每条固定产出 2 点训练点数，
	// 可被用来刷满累计条目。这里用与 10028 完全同源的 buildTaskInfo 判定，
	// 保证「面板显示可领」与「服务端允许领取」是同一个函数算出来的。
	//
	// 整批拒绝（而非逐条跳过）的理由见 trainingClaimGate 注释：10030 的 rewards
	// 是平铺列表，无法与单个 taskId 对应，部分放行会造成奖励与任务错配。
	if bad := trainingClaimGate(h.store, config.GetConfigManager(), uid, ids); len(bad) > 0 {
		return pb.MarshalExperienceTaskRsp(int32(pb.ErrorEnum_ErrorEnum_NotUpToCondition), nil, nil)
	}
	// ClaimExpTask 已在存档内按 ExperiencetaskData_Xls 发放道具并返回发放结果，
	// 这里必须把 rewards 透传给客户端（UIGetRewards 面板只认 S2C.rewards）。
	rewards, claimed, err := h.store.ClaimExpTask(uid, ids)
	if err != nil {
		return pb.MarshalExperienceTaskRsp(profileErrCode(err), nil, nil)
	}
	return pb.MarshalExperienceTaskRsp(int32(pb.Err_Success), claimed, rewards)
}

// ---- B ----
func (h *ProfileHandler) HandleClaimExpScore(uid int32, body []byte) []byte {
	id, score, err := pb.ParseExperienceGetRewardReq(body)
	if err != nil {
		return pb.MarshalExperienceGetRewardRsp(int32(pb.Err_ParamError), 0, 0)
	}
	// t49：累计条目领取的两道校验（详见 handler/quests.go 的 trainingMilestoneScore）。
	//
	// 修复前的两个缺陷：
	//   1. 完全不校验训练点数余额 —— 0 点也能领最高档奖励；
	//   2. storage.ClaimExpScore 把 score 当**下限**推导「最高可用档」，而客户端
	//      UIExperienceCtrl.lua:458 用回包 score 精确匹配来打 get 标记。于是点第 1 档
	//      （score=20）时服务端发第 6 档、回包 score=150，客户端把第 6 档标成已领，
	//      第 1 档仍显示未领，累计条目与实物奖励整体错位。
	// 现在：score 必须是某一档的真实阈值，且余额必须达到该档；回包原样 echo 该 score。
	score, code := trainingMilestoneScore(h.store, config.GetConfigManager(), uid, id, score)
	if code != int32(pb.Err_Success) {
		return pb.MarshalExperienceGetRewardRsp(code, 0, 0)
	}
	if _, _, err = h.store.ClaimExpScore(uid, id, score); err != nil {
		return pb.MarshalExperienceGetRewardRsp(profileErrCode(err), 0, 0)
	}
	return pb.MarshalExperienceGetRewardRsp(int32(pb.Err_Success), id, score)
}
func (h *ProfileHandler) HandleRedPoint(uid int32, body []byte) []byte {
	ids, err := pb.ParseRedPointReq(body)
	if err != nil {
		return pb.MarshalErrorOnly(int32(pb.Err_ParamError))
	}
	// type 语义为正整数红点位；空表/非正 id 视为坏参（客户端只发 1/2/3 系）。
	if len(ids) == 0 {
		return pb.MarshalErrorOnly(int32(pb.Err_ParamError))
	}
	for _, v := range ids {
		if v <= 0 {
			return pb.MarshalErrorOnly(int32(pb.Err_ParamError))
		}
	}
	h.store.RecordRedPoint(uid, ids)
	// RedPoint_S2C carries only errorCode (PlayerAndMall.proto:641).
	return pb.MarshalErrorOnly(int32(pb.Err_Success))
}

// HandleCDK is fail-closed: no CDK source exists server-side (OPEN). Any code
// is rejected; nothing is granted and no Delta is emitted.
func (h *ProfileHandler) HandleCDK(uid int32, body []byte) []byte {
	if _, err := pb.ParseGetCdkRewardReq(body); err != nil {
		return pb.MarshalRewardsRsp(int32(pb.Err_ParamError), nil)
	}
	return pb.MarshalRewardsRsp(int32(pb.Err_ParamError), nil)
}

// BuildFunctionOpenPush returns the 10125 login-trailing bytes (Msg_pb wire:
// repeated functionOpen{id, openTime=0}; openTime 0 = always time-open).
func (h *ProfileHandler) BuildFunctionOpenPush(uid int32) []byte {
	p, ok := h.store.GetPlayer(uid)
	if !ok || p == nil {
		return nil
	}
	openIDs := game.FunctionOpenIDs(p.Level, game.CompletedSectionIDs(h.store.GetPlayerPveState(uid)))
	openIDs = game.ApplyFunctionOpenOverride(openIDs, config.FunctionOpenOverrideIDs())
	if len(openIDs) == 0 {
		return nil
	}
	return pb.MarshalFunctionOpenPushManual(openIDs)
}
