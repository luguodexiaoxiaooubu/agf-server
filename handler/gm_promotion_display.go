package handler

import (
	"encoding/json"
	"fmt"
	"strings"

	"server/config"
	"server/game"
	"server/pb"
)

const (
	timedActivityPromotionTemplate = 1
	recruitmentBannerTemplate      = 6
	leftHomeBanner                 = 1
	rightHomeBanner                = 2
	homeBannerJumpRecruitment      = 4
	homeBannerJumpActivity         = 12
	homeBannerActivityTab          = 5
)

type promotionHomeBanner struct {
	Type   int32  `json:"bannerType"`
	Image  string `json:"bannerImage"`
	JumpTo int32  `json:"jumpTo"`
	ID     int32  `json:"ID"`
}

// Older home activities store their poster in TimeeventData.adPic. The right
// carousel consumes a type 2 banner, while the original single tile used adPic.
func applyGMActivityHomeBanner(
	cfg *config.ConfigManager, activityID int32, info *pb.PromotionInfoWire,
) error {
	if info.Template != timedActivityPromotionTemplate {
		return nil
	}
	switch strings.TrimSpace(info.BannerImage) {
	case "", "null", "{}", "[]":
	default:
		return nil
	}
	var params struct {
		TimeEventID int32 `json:"timeEventId"`
	}
	if err := json.Unmarshal([]byte(info.Params), &params); err != nil {
		return fmt.Errorf("decode promotion %d home entry: %w", info.ID, err)
	}
	if params.TimeEventID != activityID {
		return nil
	}
	activity, ok := cfg.GetActivityEvent(activityID)
	if !ok || activity == nil {
		return nil
	}
	image := strings.TrimSpace(activity.AdPic)
	switch image {
	case "", "0":
		return nil
	case "pic_zy_activity_entrance_poster000005":
		image = "pic_zy_activity_entrance_poster000005_i18n"
	case "pic_zy_activity_entrance_poster000006":
		image = "pic_zy_activity_entrance_poster000006_i18n"
	}
	raw, err := json.Marshal(promotionHomeBanner{
		Type:   rightHomeBanner,
		Image:  image,
		JumpTo: homeBannerJumpActivity,
		ID:     homeBannerActivityTab,
	})
	if err != nil {
		return err
	}
	info.BannerImage = string(raw)
	return nil
}

// Only standalone recruitment ads follow the pool schedule. Sign-in and
// one-off reward promotions carry their own campaign windows.
func applyGMRecruitmentBanners(
	cfg *config.ConfigManager, now int64,
	openByID map[int32]*pb.PromotionInfoWire, tombstoneByID map[int32]struct{},
) {
	publishedPools := make(map[int32]struct{})
	promotions := cfg.PromotionsByTemplate(recruitmentBannerTemplate)
	// PromotionsByTemplate is date/id ordered. Keep that order inside each
	// openness class while preferring the current rows over disabled legacy
	// fallbacks such as 996/997.
	for _, openState := range []int32{1, 0} {
		for _, promotion := range promotions {
			if promotion.Open != openState {
				continue
			}
			var banner promotionHomeBanner
			if json.Unmarshal(promotion.RawBannerImage, &banner) != nil ||
				banner.Type != leftHomeBanner || banner.JumpTo != homeBannerJumpRecruitment {
				continue
			}
			if image := strings.TrimSpace(banner.Image); image == "" || image == "0" {
				continue
			}

			poolID := recruitmentBannerPoolID(cfg, promotion.ID, banner)
			if poolID <= 0 || !recruitmentBannerHasSprite(banner.Image) {
				delete(openByID, promotion.ID)
				tombstoneByID[promotion.ID] = struct{}{}
				continue
			}
			schedule, scheduled := cfg.OperationSchedule("pool", poolID)
			if !scheduled {
				// Preserve the original time-window behavior for promotions not
				// yet managed through an operation schedule.
				continue
			}

			delete(openByID, promotion.ID)
			tombstoneByID[promotion.ID] = struct{}{}
			if _, published := publishedPools[poolID]; published {
				continue
			}
			start, end, active := recruitmentBannerWindow(schedule, now)
			if !active {
				continue
			}
			info, err := game.BuildPromotionInfoFromConfig(promotion)
			if err != nil {
				continue
			}
			info.Open = 1
			info.StartTime, info.EndTime = start, end
			if poolID != banner.ID {
				if err := retargetRecruitmentBanner(info, poolID); err != nil {
					continue
				}
			}
			openByID[promotion.ID] = info
			delete(tombstoneByID, promotion.ID)
			publishedPools[poolID] = struct{}{}
		}
	}
	applyGMRecruitmentAtlasFallbacks(cfg, now, publishedPools, openByID, tombstoneByID)
}

type gmPromotionDisplay struct {
	ActivityID int32
	ShowTime   string
	Banner     string
	Coin       string
}

func buildGMActivityPromotionInfo(promotion *config.PromotionConfig) (*pb.PromotionInfoWire, error) {
	info, err := game.BuildPromotionInfoFromConfig(promotion)
	if err != nil {
		return nil, err
	}
	display, ok := gmPromotionDisplayData[promotion.ID]
	if !ok {
		return info, nil
	}
	var params struct {
		TimeEventID int32 `json:"timeEventId"`
	}
	if err := json.Unmarshal(promotion.Params, &params); err != nil {
		return nil, fmt.Errorf("decode promotion %d display identity: %w", promotion.ID, err)
	}
	if params.TimeEventID != display.ActivityID {
		return info, nil
	}
	info.ShowTime = display.ShowTime
	info.Banner = display.Banner
	info.Coin = display.Coin
	return info, nil
}

func applyGMPromotionDisplayWindow(info *pb.PromotionInfoWire, startTime, endTime int64) error {
	if info.ShowTime == "" {
		return nil
	}
	var notice map[string]json.RawMessage
	if err := json.Unmarshal([]byte(info.ShowTime), &notice); err != nil {
		return fmt.Errorf("decode promotion %d showTime: %w", info.ID, err)
	}
	if notice == nil {
		return nil
	}
	if _, ok := notice["beginTime"]; ok {
		notice["beginTime"] = json.RawMessage(fmt.Sprint(startTime))
	}
	if _, ok := notice["endTime"]; ok {
		var duration int64
		if raw, exists := notice["endDuration"]; exists {
			if err := json.Unmarshal(raw, &duration); err != nil || duration < 0 {
				return fmt.Errorf("promotion %d has invalid endDuration", info.ID)
			}
		}
		noticeStart := endTime - duration
		if noticeStart < startTime {
			noticeStart = startTime
		}
		notice["endTime"] = json.RawMessage(fmt.Sprint(noticeStart))
	}
	encoded, err := json.Marshal(notice)
	if err != nil {
		return err
	}
	info.ShowTime = string(encoded)
	return nil
}
