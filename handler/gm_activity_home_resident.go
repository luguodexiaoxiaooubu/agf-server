package handler

import (
	"fmt"
	"math"
	"strings"

	"server/config"
	"server/pb"
)

// Resident homepage promotions have stable IDs outside the configured promotion range.
const residentHomePromotionIDBase = 1000000

func applyGMResidentActivityHomeBanners(
	cfg *config.ConfigManager, now int64, grouped map[int32][]int32,
	openByID map[int32]*pb.PromotionInfoWire, tombstoneByID map[int32]struct{},
) {
	for _, activityID := range cfg.AllEventIDs() {
		if len(grouped[activityID]) != 0 || activityID <= 0 || activityID > math.MaxInt32-residentHomePromotionIDBase {
			continue
		}
		activity, ok := cfg.GetActivityEvent(activityID)
		if !ok || activity == nil || activity.IsResident != 1 {
			continue
		}
		if poster := strings.TrimSpace(activity.AdPic); poster == "" || poster == "0" {
			continue
		}
		promotionID := residentHomePromotionIDBase + activityID
		if _, exists := cfg.GetPromotion(promotionID); exists {
			continue
		}

		tombstoneByID[promotionID] = struct{}{}
		schedule, scheduled := cfg.OperationSchedule("activity", activityID)
		if !scheduled || !schedule.Enabled || (schedule.EndTime > 0 && now > schedule.EndTime) {
			continue
		}
		// Unbounded defaults make stories playable through the resident list.
		// A dated schedule or a permanent opening requested in GM adds a homepage entry.
		if schedule.StartTime == 0 && schedule.EndTime == 0 && cfg.OperationMode("activity", activityID) != "open" {
			continue
		}

		info := &pb.PromotionInfoWire{
			ID:       promotionID,
			Template: timedActivityPromotionTemplate,
			Sort:     activityID,
			Params:   fmt.Sprintf(`{"timeEventId":%d,"mainpage":0}`, activityID),
		}
		if err := applyPromotionSchedule(info, schedule); err != nil {
			continue
		}
		if err := applyGMActivityHomeBanner(cfg, activityID, info); err != nil || info.BannerImage == "" {
			continue
		}
		openByID[promotionID] = info
		delete(tombstoneByID, promotionID)
	}
}
