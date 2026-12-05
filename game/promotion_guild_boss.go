package game

// 公会 Boss（同盟推演）常开活动行。
//
// 客户端入口（UIGuildHomeCtrl.lua:473-486 / UIMainCtrl.lua:2444-2466）
// 只认 19002 里 template==12 且 params.mainpage==1 的 promotion 行；官方
// PromotionconfigData_Xls 的 S1..S60 之间有空窗（当前 2026-12-02 无开启行），
// 因此单机/小服需要服务端补一条常开行。
//
// 本函数复用模板 12 的真实配表行（最大 id 且 mainpage==1，当前 id=600），
// 原样透传横幅/uiParams/背景资源，只重写 ID、时间窗与 params 的
// mainpage/showTime/hideTime/resource。
//
// Batch 6B Wave2：合成 ID 改为真实历史行 id=44（PromotionConfig_name_44 =
// 「同盟推演：多维映射」），让客户端不改 CDN 也能直接显示原版中文标题。
// 44 的时间窗在 2021 年且早已结束，不与当前 19002 的开启行冲突；
// 19002 组装处还会剔除同 ID 的原始行，确保同一包内绝不重复。
// 旧存档 ActivityID=900200 由 handler.ensureBoss 视作同一活动迁移，不重置进度。

import (
	"encoding/json"
	"time"

	"server/config"
	"server/pb"
)

// GuildBossPromotionID 是合成「同盟推演常开」活动行的 promotion id。
const GuildBossPromotionID int32 = 44

const (
	guildBossPromotionTemplate int32 = 12
	guildBossPromotionSort     int32 = 9000
	guildBossPromotionResource       = "pic_gh_boss_entrance_0001"
)

// guildBossPromotionWindow 是常开行的时间窗。取一个活动周期，既让客户端
// 倒计时与 Boss 周重置口径一致，又避免 endTime=2147483647 显示荒诞倒计时。
const guildBossPromotionWindow = 7 * 24 * time.Hour

// BuildAlwaysOpenGuildBossPromotion 构造公会 Boss 常开活动行。
func BuildAlwaysOpenGuildBossPromotion(now time.Time) *pb.PromotionInfoWire {
	start := now.Unix() - 1
	end := now.Add(guildBossPromotionWindow).Unix()
	if end <= start {
		end = start + 1
	}

	info := &pb.PromotionInfoWire{
		ID:          GuildBossPromotionID,
		Open:        1,
		StartTime:   int32(start),
		EndTime:     int32(end),
		Template:    guildBossPromotionTemplate,
		Sort:        guildBossPromotionSort,
		Params:      "{}",
		UiParams:    "{}",
		BannerImage: "{}",
	}

	source := guildBossPromotionSource()
	if source != nil {
		if built, err := BuildPromotionInfoFromConfig(source); err == nil && built != nil {
			info.RewardParam = built.RewardParam
			info.UiParams = built.UiParams
			info.BannerImage = built.BannerImage
			info.ShowTime = built.ShowTime
			info.Banner = built.Banner
			info.Coin = built.Coin
			if source.Sort > 0 {
				info.Sort = source.Sort
			}
		}
	}

	params := map[string]json.RawMessage{}
	if source != nil && len(source.Params) > 0 {
		if err := json.Unmarshal(source.Params, &params); err != nil {
			params = map[string]json.RawMessage{}
		}
	}
	setParam := func(key string, value any) {
		raw, err := json.Marshal(value)
		if err == nil {
			params[key] = raw
		}
	}
	setParam("mainpage", 1)
	setParam("showTime", start)
	setParam("hideTime", end)
	setParam("resource", guildBossPromotionResource)
	if encoded, err := json.Marshal(params); err == nil {
		info.Params = string(encoded)
	}

	// 时间窗/模板/ID 最后统一写死，避免源行的历史时间覆盖常开语义。
	info.ID = GuildBossPromotionID
	info.Open = 1
	info.Template = guildBossPromotionTemplate
	info.StartTime = int32(start)
	info.EndTime = int32(end)
	return info
}

// guildBossPromotionSource 取模板 12 中 id 最大且 mainpage==1 的真实配表行。
func guildBossPromotionSource() *config.PromotionConfig {
	cfg := config.GetConfigManager()
	if cfg == nil {
		return nil
	}
	var source *config.PromotionConfig
	for _, row := range cfg.PromotionsByTemplate(guildBossPromotionTemplate) {
		if row == nil || row.ID <= 0 {
			continue
		}
		var params struct {
			Mainpage int32 `json:"mainpage"`
		}
		if len(row.Params) == 0 || json.Unmarshal(row.Params, &params) != nil || params.Mainpage != 1 {
			continue
		}
		if source == nil || row.ID > source.ID {
			source = row
		}
	}
	return source
}
