package handler

import (
	"fmt"

	"server/config"
	"server/model"
	"server/pb"
	"server/storage"
)

// SpireRankingHandler 覆盖 M06 战斗域 t2 缺口协议：
//
//	6035 ApplyRecommendTeam  应用推荐编队（存原始 SQUADFORMATION 载荷并回放）
//	6036 SpireRanking        塔组排行（按组内已通关层数）+ 每层全服速通最佳
//	6037 SpireFastRanking    单层速通排行
//
// 数据真源：
//   - 通关层数来自 PlayerPveState.Spire.ClearFloors（热熔裂缝）或
//     ThreeColorTowers[groupID].ClearFloors（属性塔），层序取自 SpiregroupData 配表
//     （config.SpireGroupLeves），不在组内层序里的脏 id 不计分。
//   - 速通 turn 只来自 model.Player.SpireFastRecords（由战斗结算 storage.RecordSpireFast
//     写入）。没有记录 = 未上榜：绝不编造 0 回合或假玩家。
//   - FASTRANKINGINFO.formation（出战编队）本服没有逐场编队存档，故不写该字段
//     （repeated 缺省客户端安全），已在文档登记为偏差，不做静态假数据。
type SpireRankingHandler struct {
	store *storage.Store
	cfg   *config.ConfigManager
	chat  *ChatHandler
}

// NewSpireRankingHandler 构造塔排行 handler。
func NewSpireRankingHandler(store *storage.Store, cfg *config.ConfigManager) *SpireRankingHandler {
	return &SpireRankingHandler{store: store, cfg: cfg, chat: NewChatHandler()}
}

// rankingTopN 是排行榜下发的条数上限（客户端列表一屏 50 条）。
const rankingTopN = 50

// Handle 是 6035/6036/6037 的统一入口。
func (h *SpireRankingHandler) Handle(uid int32, cmd pb.CmdEnum, body []byte) ([]byte, error) {
	switch int32(cmd) {
	case pb.CmdTeamRecommend:
		return h.HandleTeamRecommend(uid, body)
	case pb.CmdApplyRecommendTeam:
		return h.HandleApplyRecommendTeam(uid, body)
	case pb.CmdSpireRanking:
		return h.HandleSpireRanking(uid, body)
	case pb.CmdSpireFastRanking:
		return h.HandleSpireFastRanking(uid, body)
	}
	return nil, fmt.Errorf("SpireRankingHandler: 不支持的 CmdID %d", int32(cmd))
}

// chatInfo 把模型侧展示卡字段编码成客户端 ChatInfo（字段口径唯一真源：chat.go）。
func (h *SpireRankingHandler) chatInfo(c storage.PlayerCardSnapshot) []byte {
	return h.chat.EncodeChatInfo(ChatInfoData{
		ID:            c.UID,
		Icon:          c.Icon,
		Level:         c.Level,
		Name:          c.Name,
		LastLoginTime: 0, // 本服没有登录时间戳字段，缺省 0（客户端只用于排序展示）
		Combat:        c.Combat,
		Birthday:      c.Birthday,
		CreateTime:    c.CreateTime,
		Head:          c.Icon,
		NameCard:      c.NameCard,
		CommanderBG:   c.CommanderBG,
		PVPSeasonRank: c.PVPSeasonRank,
	})
}

// HandleApplyRecommendTeam 处理 6035：保存并回放本次应用的推荐编队。
// HandleTeamRecommend 处理 6034 TeamRecommend：返回该关卡真实通关玩家编队快照（最多 10 名，无记录则返回空列表）。
func (h *SpireRankingHandler) HandleTeamRecommend(uid int32, body []byte) ([]byte, error) {
	req, err := pb.UnmarshalTeamRecommendReq(body)
	if err != nil || req.SectionID <= 0 {
		return pb.MarshalTeamRecommendRsp(&pb.TeamRecommendRsp{
			ErrorCode: int32(pb.ErrorEnum_ErrorEnum_FAIL),
		})
	}
	records := h.store.GetSectionRecommendTeamsByType(req.SectionID, req.Type)
	teamInfos := make([]*pb.RecommendTeamInfo, 0, len(records))
	for _, rec := range records {
		if rec == nil || len(rec.AGInfos) == 0 {
			continue
		}
		ags := make([]*pb.RecommendAGInfo, 0, len(rec.AGInfos))
		for _, ag := range rec.AGInfos {
			if ag == nil {
				continue
			}
			ags = append(ags, &pb.RecommendAGInfo{
				TableID:    ag.TableID,
				Level:      ag.Level,
				Star:       ag.Star,
				Tech:       ag.Tech,
				ExclWeapon: ag.ExclWeapon,
				Position:   ag.Position,
			})
		}
		if len(ags) == 0 {
			continue
		}
		teamInfos = append(teamInfos, &pb.RecommendTeamInfo{
			UID:         rec.UID,
			SectionStar: rec.SectionStar,
			TeamCombat:  rec.TeamCombat,
			Weight:      rec.Weight,
			IsAuto:      rec.IsAuto,
			AGInfos:     ags,
			Heat:        rec.Heat,
			Time:        int32(rec.Time),
		})
	}
	return pb.MarshalTeamRecommendRsp(&pb.TeamRecommendRsp{
		ErrorCode: int32(pb.Err_Success),
		TeamInfos: teamInfos,
	})
}

func (h *SpireRankingHandler) HandleApplyRecommendTeam(uid int32, body []byte) ([]byte, error) {
	req, err := pb.UnmarshalApplyRecommendTeamReq(body)
	if err != nil || req.SectionID == 0 || len(req.Formations) == 0 {
		return pb.MarshalApplyRecommendTeamRsp(&pb.ApplyRecommendTeamRsp{ErrorCode: int32(pb.ErrorEnum_ErrorEnum_FAIL)})
	}
	snaps := make([]*model.SquadFormationSnapshot, 0, len(req.Formations))
	for _, raw := range req.Formations {
		if len(raw) == 0 {
			continue
		}
		snaps = append(snaps, &model.SquadFormationSnapshot{Raw: raw})
	}
	if len(snaps) == 0 {
		return pb.MarshalApplyRecommendTeamRsp(&pb.ApplyRecommendTeamRsp{ErrorCode: int32(pb.ErrorEnum_ErrorEnum_FAIL)})
	}
	stored, ok := h.store.ApplyRecommendTeam(uid, req.SectionID, snaps, nowUnix())
	if !ok {
		return pb.MarshalApplyRecommendTeamRsp(&pb.ApplyRecommendTeamRsp{ErrorCode: int32(pb.ErrorEnum_ErrorEnum_FAIL)})
	}
	rsp := &pb.ApplyRecommendTeamRsp{ErrorCode: int32(pb.ErrorEnum_ErrorEnum_Success)}
	for _, snap := range stored {
		rsp.Formations = append(rsp.Formations, snap.Raw)
	}
	return pb.MarshalApplyRecommendTeamRsp(rsp)
}

// HandleSpireRanking 处理 6036：组内通关层数排行 + 各层全服速通最佳 + 我的名次。
func (h *SpireRankingHandler) HandleSpireRanking(uid int32, body []byte) ([]byte, error) {
	req, err := pb.UnmarshalSpireRankingReq(body)
	if err != nil || req.SpireGroupID == 0 {
		return pb.MarshalSpireRankingRsp(&pb.SpireRankingRsp{ErrorCode: int32(pb.ErrorEnum_ErrorEnum_FAIL)})
	}
	group, ok := h.cfg.GetSpireGroup(req.SpireGroupID)
	if !ok || group == nil {
		return pb.MarshalSpireRankingRsp(&pb.SpireRankingRsp{ErrorCode: int32(pb.ErrorEnum_ErrorEnum_FAIL)})
	}
	leves := h.cfg.SpireGroupLeves(req.SpireGroupID)
	if len(leves) == 0 {
		leves = []int32(group.Leves)
	}

	rsp := &pb.SpireRankingRsp{
		ErrorCode:    int32(pb.ErrorEnum_ErrorEnum_Success),
		SpireGroupID: req.SpireGroupID,
	}
	rows := h.store.SpireProgressRows(req.SpireGroupID, group.SpireType, leves)
	for i, row := range rows {
		entry := &pb.RankingInfoEntry{
			ChatInfo:          h.chatInfo(row.PlayerCardSnapshot),
			Ranking:           row.Rank,
			TotalPassedLayers: row.TotalPassedLayers,
			Time:              int32(row.Time),
		}
		if i < rankingTopN {
			rsp.RankingInfo = append(rsp.RankingInfo, entry)
		}
		if row.UID == uid {
			rsp.MyRankingInfo = entry
		}
	}
	for _, top := range h.store.SpireFastTopRows(uid, leves) {
		rsp.FastTopRanking = append(rsp.FastTopRanking, &pb.FastTopRankingInfoEntry{
			ChatInfo:     h.chatInfo(top.Best),
			Turn:         top.Turn,
			MyTurn:       top.MyTurn,
			SpireTableID: top.SpireID,
		})
	}
	return pb.MarshalSpireRankingRsp(rsp)
}

// HandleSpireFastRanking 处理 6037：单层速通排行 + 我的成绩。
func (h *SpireRankingHandler) HandleSpireFastRanking(uid int32, body []byte) ([]byte, error) {
	req, err := pb.UnmarshalSpireFastRankingReq(body)
	if err != nil || req.SpireID == 0 {
		return pb.MarshalSpireFastRankingRsp(&pb.SpireFastRankingRsp{ErrorCode: int32(pb.ErrorEnum_ErrorEnum_FAIL)})
	}
	rsp := &pb.SpireFastRankingRsp{ErrorCode: int32(pb.ErrorEnum_ErrorEnum_Success)}
	rows := h.store.SpireFastRankRows(req.SpireID)
	for i, row := range rows {
		entry := &pb.FastRankingInfoEntry{
			ChatInfo: h.chatInfo(row.PlayerCardSnapshot),
			Turn:     row.Turn,
			Time:     int32(row.Time),
			Ranking:  row.Rank,
		}
		if i < rankingTopN {
			rsp.FastRanking = append(rsp.FastRanking, entry)
		}
		if row.UID == uid {
			rsp.MyFastRanking = entry
		}
	}
	return pb.MarshalSpireFastRankingRsp(rsp)
}
