package handler

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"time"

	"server/config"
	"server/game"
	"server/pb"
	"server/storage"
)

const forcedPromotionWindowEnd int32 = 2147483647

// handbookPromotionIDBase 是「只服务图鉴活动页签匹配」的合成 promotion id 基址。
// 真实 PromotionconfigData 主键 ≤ 579；合成 id 不会与真实行/墓碑冲突。
const handbookPromotionIDBase int32 = 900000000

// handbookActivityPromotionWire 构造一条仅用于 UIHandbook_CGCtrl/PlotCtrl 匹配的
// 合成 TIMED_ACTIVITY 行：params.timeEventId = 活动 id，showTime/hideTime=0，
// start/end=0。客户端 GetActivityPromotionDatas(skipTimeCheck=true) 会收录它并按
// timeEventId 匹配相册；所有按真实时间过滤的入口（GetActivePromotionDatas /
// GetAllActivePromotionDatas / GetActiveBanner）都会因时间窗为 0 而忽略。
func handbookActivityPromotionWire(activityID int32) *pb.PromotionInfoWire {
	params, err := json.Marshal(map[string]int32{
		"timeEventId": activityID,
		"showTime":    0,
		"hideTime":    0,
		"mainpage":    0,
	})
	if err != nil {
		params = []byte("{}")
	}
	return &pb.PromotionInfoWire{
		ID:          handbookPromotionIDBase + activityID,
		Open:        1,
		StartTime:   0,
		EndTime:     0,
		Template:    1, // PromotionType_TIMED_ACTIVITY
		Sort:        900000,
		Params:      string(params),
		UiParams:    "{}",
		BannerImage: "{}",
	}
}

// BuildGMOperationPromotionPush builds the complete 19002 payload used by
// normal login and GM refresh. Mapped Timeevent promotions use the unified
// activity schedule. Unmapped promotions retain the existing normal rule.
//
// uid and store are reserved for the main controller's stable call shape.
func BuildGMOperationPromotionPush(uid int32, store *storage.Store) ([]byte, error) {
	_ = store
	cfg := config.GetConfigManager()
	if cfg == nil {
		return nil, errors.New("config manager is nil")
	}
	return buildGMOperationPromotionPushAtForUID(uid, cfg, time.Now())
}

func buildGMOperationPromotionPushAt(cfg *config.ConfigManager, now time.Time) ([]byte, error) {
	return buildGMOperationPromotionPushAtForUID(0, cfg, now)
}

func buildGMOperationPromotionPushAtForUID(uid int32, cfg *config.ConfigManager, now time.Time) ([]byte, error) {
	if cfg == nil {
		return nil, errors.New("config manager is nil")
	}

	originalOpenByID := make(map[int32]*pb.PromotionInfoWire)
	for _, promotion := range cfg.OpenPromotions(now) {
		if promotion == nil {
			continue
		}
		info, err := buildGMActivityPromotionInfo(promotion)
		if err != nil || info == nil {
			continue
		}
		originalOpenByID[promotion.ID] = info
	}

	links := cfg.PromotionActivityLinks()
	openByPromotionID := make(map[int32]*pb.PromotionInfoWire)
	tombstoneByID := make(map[int32]struct{})
	for promotionID, info := range originalOpenByID {
		if _, mapped := links[promotionID]; !mapped {
			openByPromotionID[promotionID] = info
		}
	}

	grouped := promotionIDsByActivity(links)
	activityIDs := make([]int32, 0, len(grouped))
	for activityID := range grouped {
		activityIDs = append(activityIDs, activityID)
	}
	sort.Slice(activityIDs, func(i, j int) bool { return activityIDs[i] < activityIDs[j] })

	for _, activityID := range activityIDs {
		promotionIDs := grouped[activityID]
		sort.Slice(promotionIDs, func(i, j int) bool { return promotionIDs[i] < promotionIDs[j] })

		schedule, scheduled := cfg.OperationSchedule("activity", activityID)
		if !scheduled {
			if err := appendLegacyMappedPromotion(
				cfg,
				now,
				activityID,
				promotionIDs,
				originalOpenByID,
				openByPromotionID,
				tombstoneByID,
			); err != nil {
				return nil, err
			}
			continue
		}

		if !schedule.Enabled ||
			(schedule.EndTime > 0 && now.Unix() > schedule.EndTime) {
			for _, promotionID := range promotionIDs {
				delete(openByPromotionID, promotionID)
				tombstoneByID[promotionID] = struct{}{}
			}
			continue
		}

		canonicalID, ok := canonicalPromotionID(cfg, activityID, promotionIDs)
		if ok {
			promotion, exists := cfg.GetPromotion(canonicalID)
			if exists && promotion != nil {
				info, err := buildGMActivityPromotionInfo(promotion)
				if err == nil && info != nil {
					if err := applyPromotionSchedule(info, schedule); err == nil {
						openByPromotionID[canonicalID] = info
					} else {
						delete(openByPromotionID, canonicalID)
						tombstoneByID[canonicalID] = struct{}{}
					}
				} else {
					delete(openByPromotionID, canonicalID)
					tombstoneByID[canonicalID] = struct{}{}
				}
			}
		}
		for _, promotionID := range promotionIDs {
			promotion, exists := cfg.GetPromotion(promotionID)
			if exists && promotion != nil && promotion.Template != 1 && promotion.Open == 1 {
				info, err := buildGMActivityPromotionInfo(promotion)
				if err == nil && info != nil {
					if err := applyPromotionSchedule(info, schedule); err == nil {
						openByPromotionID[promotionID] = info
						delete(tombstoneByID, promotionID)
						continue
					}
				}
			}
			if promotionID == canonicalID && openByPromotionID[promotionID] != nil {
				delete(tombstoneByID, promotionID)
				continue
			}
			delete(openByPromotionID, promotionID)
			tombstoneByID[promotionID] = struct{}{}
		}
	}

	applyGMRecruitmentBanners(cfg, now.Unix(), openByPromotionID, tombstoneByID)
	applyGMResidentActivityHomeBanners(
		cfg,
		now.Unix(),
		grouped,
		openByPromotionID,
		tombstoneByID,
	)

	// P2-4：图鉴「活动」页签只按 params.timeEventId 匹配相册，不按真实时间窗。
	// 19002 若只带当前活动，历史活动 CG/剧情相册会整页消失。这里补一组合成行，
	// 时间窗为 0，仅供 PromotionInfoManager.GetActivityPromotionDatas(skipTimeCheck)
	// 匹配；不会进入任何按真实时间过滤的活动/商城入口。
	for _, activityID := range cfg.OpenTimedActivityIDs() {
		if activityID <= 0 {
			continue
		}
		id := handbookPromotionIDBase + activityID
		if _, exists := openByPromotionID[id]; exists {
			continue
		}
		openByPromotionID[id] = handbookActivityPromotionWire(activityID)
		delete(tombstoneByID, id)
	}

	push := &pb.PromotionInfoPushWire{
		CdnUrl:     []string{config.PublicHTTPBaseURLForUID(uid)},
		CdnVersion: pb.PromotionCdnVersion,
	}

	tombstoneIDs := make([]int32, 0, len(tombstoneByID))
	for promotionID := range tombstoneByID {
		tombstoneIDs = append(tombstoneIDs, promotionID)
	}
	sort.Slice(tombstoneIDs, func(i, j int) bool { return tombstoneIDs[i] < tombstoneIDs[j] })
	for _, promotionID := range tombstoneIDs {
		push.PromotionConfig = append(push.PromotionConfig, &pb.PromotionInfoWire{
			ID:   promotionID,
			Open: 0,
		})
	}

	openIDs := make([]int32, 0, len(openByPromotionID))
	for promotionID := range openByPromotionID {
		openIDs = append(openIDs, promotionID)
	}
	sort.Slice(openIDs, func(i, j int) bool { return openIDs[i] < openIDs[j] })
	for _, promotionID := range openIDs {
		info := openByPromotionID[promotionID]
		if activityID, mapped := links[promotionID]; mapped {
			if err := applyGMActivityHomeBanner(cfg, activityID, info); err != nil {
				return nil, err
			}
		}
		push.PromotionConfig = append(push.PromotionConfig, info)
	}

	push.PromotionConfig = append(push.PromotionConfig, game.BuildAlwaysOpenMaterialPromotion())
	// Batch 6B Wave1/2：公会 Boss 入口依赖 template=12 且 mainpage==1 的 19002 行。
	// 默认开启；AGF_GUILD_BOSS_ALWAYS_OPEN=0/false/off 时退回纯官方配表行为。
	// Wave2 合成 id 改为真实历史行 44，这里先剔除同 ID 的原始/墓碑行，
	// 确保同一包内绝不出现两条 id=44（客户端按 ID 索引，重复会导致行为不定）。
	if guildBossAlwaysOpenEnabled() {
		bossID := game.GuildBossPromotionID
		filtered := push.PromotionConfig[:0]
		for _, row := range push.PromotionConfig {
			if row != nil && row.ID == bossID {
				continue
			}
			filtered = append(filtered, row)
		}
		push.PromotionConfig = append(filtered, game.BuildAlwaysOpenGuildBossPromotion(now))
	}
	return pb.MarshalPromotionInfoPush(push), nil
}

func appendLegacyMappedPromotion(
	cfg *config.ConfigManager,
	now time.Time,
	activityID int32,
	promotionIDs []int32,
	originalOpenByID map[int32]*pb.PromotionInfoWire,
	openByPromotionID map[int32]*pb.PromotionInfoWire,
	tombstoneByID map[int32]struct{},
) error {
	activityOpen := cfg.ActivityOpenAt(activityID, now.Unix())
	mode := cfg.OperationMode("activity", activityID)
	for _, promotionID := range promotionIDs {
		info := originalOpenByID[promotionID]
		if info == nil || !activityOpen {
			continue
		}
		if mode == "open" {
			if err := applyForcedPromotionWindow(info); err != nil {
				return err
			}
		}
		openByPromotionID[promotionID] = info
	}

	if mode == "open" && !anyPromotionOpen(openByPromotionID, promotionIDs) {
		canonicalID, ok := canonicalPromotionID(cfg, activityID, promotionIDs)
		if ok {
			promotion, exists := cfg.GetPromotion(canonicalID)
			if exists && promotion != nil {
				info, err := buildGMActivityPromotionInfo(promotion)
				if err != nil {
					return err
				}
				if info != nil {
					if err := applyForcedPromotionWindow(info); err != nil {
						return err
					}
					openByPromotionID[canonicalID] = info
				}
			}
		}
	}

	for _, promotionID := range promotionIDs {
		if openByPromotionID[promotionID] != nil {
			delete(tombstoneByID, promotionID)
			continue
		}
		delete(openByPromotionID, promotionID)
		tombstoneByID[promotionID] = struct{}{}
	}
	return nil
}

func canonicalPromotionID(
	cfg *config.ConfigManager,
	activityID int32,
	promotionIDs []int32,
) (int32, bool) {
	if activity, ok := cfg.GetActivityEvent(activityID); ok && activity != nil && activity.PromotionID > 0 {
		preferred := activity.PromotionID
		for _, promotionID := range promotionIDs {
			if promotionID == preferred {
				return preferred, true
			}
		}
	}

	var selected int32
	var selectedStart int32
	for _, promotionID := range promotionIDs {
		promotion, ok := cfg.GetPromotion(promotionID)
		if !ok || promotion == nil {
			continue
		}
		if selected == 0 || promotion.StartTime > selectedStart ||
			(promotion.StartTime == selectedStart && promotionID > selected) {
			selected = promotionID
			selectedStart = promotion.StartTime
		}
	}
	return selected, selected != 0
}

func promotionIDsByActivity(links map[int32]int32) map[int32][]int32 {
	out := make(map[int32][]int32)
	for promotionID, activityID := range links {
		out[activityID] = append(out[activityID], promotionID)
	}
	return out
}

func anyPromotionOpen(openByPromotionID map[int32]*pb.PromotionInfoWire, promotionIDs []int32) bool {
	for _, promotionID := range promotionIDs {
		if openByPromotionID[promotionID] != nil {
			return true
		}
	}
	return false
}

func applyForcedPromotionWindow(info *pb.PromotionInfoWire) error {
	return applyPromotionSchedule(info, config.OperationSchedule{Enabled: true})
}

func applyPromotionSchedule(info *pb.PromotionInfoWire, schedule config.OperationSchedule) error {
	if info == nil {
		return errors.New("nil promotion info")
	}
	if !schedule.Enabled {
		return errors.New("promotion schedule is disabled")
	}
	startTime := schedule.StartTime
	endTime := schedule.EndTime
	if startTime < 0 || startTime > int64(forcedPromotionWindowEnd) {
		return errors.New("promotion start time is outside int32 unix range")
	}
	if endTime < 0 || endTime > int64(forcedPromotionWindowEnd) {
		return errors.New("promotion end time is outside int32 unix range")
	}
	if endTime == 0 {
		endTime = int64(forcedPromotionWindowEnd)
	}
	if startTime > 0 && endTime <= startTime {
		return errors.New("promotion end time must be greater than start time")
	}

	var params map[string]json.RawMessage
	if err := json.Unmarshal([]byte(info.Params), &params); err != nil {
		return err
	}
	if params == nil {
		params = make(map[string]json.RawMessage)
	}
	params["showTime"] = json.RawMessage(strconv.FormatInt(startTime, 10))
	params["hideTime"] = json.RawMessage(strconv.FormatInt(endTime, 10))
	if _, ok := params["subEndTime"]; ok {
		params["subEndTime"] = json.RawMessage(strconv.FormatInt(endTime, 10))
	}
	if err := rewritePromotionWindowObjects(
		params,
		"eventStore",
		func(row map[string]json.RawMessage) {
			row["startTime"] = json.RawMessage(strconv.FormatInt(startTime, 10))
			row["endTime"] = json.RawMessage(strconv.FormatInt(endTime, 10))
		},
	); err != nil {
		return err
	}
	if err := rewritePromotionWindowObjects(
		params,
		"eventRandomStore",
		func(row map[string]json.RawMessage) {
			row["startTime"] = json.RawMessage(strconv.FormatInt(startTime, 10))
			row["endTime"] = json.RawMessage(strconv.FormatInt(endTime, 10))
		},
	); err != nil {
		return err
	}
	if err := rewritePromotionWindowObjects(
		params,
		"eventSubLock",
		func(row map[string]json.RawMessage) {
			if _, ok := row["lockTilTime"]; ok {
				row["lockTilTime"] = json.RawMessage(strconv.FormatInt(startTime, 10))
			}
			if _, ok := row["subOwnEndTime"]; ok {
				row["subOwnEndTime"] = json.RawMessage(strconv.FormatInt(endTime, 10))
			}
			if _, ok := row["ServerBossEndTime"]; ok {
				row["ServerBossEndTime"] = json.RawMessage(strconv.FormatInt(endTime, 10))
			}
		},
	); err != nil {
		return err
	}
	encoded, err := json.Marshal(params)
	if err != nil {
		return err
	}
	if err := applyGMPromotionDisplayWindow(info, startTime, endTime); err != nil {
		return err
	}
	info.Open = 1
	info.StartTime = int32(startTime)
	info.EndTime = int32(endTime)
	info.Params = string(encoded)
	return nil
}

func rewritePromotionWindowObjects(
	params map[string]json.RawMessage,
	key string,
	rewrite func(map[string]json.RawMessage),
) error {
	raw, ok := params[key]
	if !ok {
		return nil
	}
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) || bytes.Equal(raw, []byte("[]")) {
		return nil
	}
	if raw[0] != '{' {
		return fmt.Errorf("promotion params %s must be an object or empty array", key)
	}

	var rows map[string]json.RawMessage
	if err := json.Unmarshal(raw, &rows); err != nil {
		return fmt.Errorf("decode promotion params %s: %w", key, err)
	}
	for id, rawRow := range rows {
		rawRow = bytes.TrimSpace(rawRow)
		if len(rawRow) == 0 || bytes.Equal(rawRow, []byte("null")) || bytes.Equal(rawRow, []byte("[]")) {
			continue
		}
		if rawRow[0] != '{' {
			return fmt.Errorf("promotion params %s.%s must be an object", key, id)
		}
		var row map[string]json.RawMessage
		if err := json.Unmarshal(rawRow, &row); err != nil {
			return fmt.Errorf("decode promotion params %s.%s: %w", key, id, err)
		}
		if row == nil {
			continue
		}
		rewrite(row)
		encoded, err := json.Marshal(row)
		if err != nil {
			return fmt.Errorf("encode promotion params %s.%s: %w", key, id, err)
		}
		rows[id] = encoded
	}
	encoded, err := json.Marshal(rows)
	if err != nil {
		return fmt.Errorf("encode promotion params %s: %w", key, err)
	}
	params[key] = json.RawMessage(encoded)
	return nil
}
