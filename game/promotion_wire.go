package game

import (
	"encoding/json"
	"errors"
	"fmt"

	"server/config"
	"server/pb"
)

// promotionUiParamsWire 是客户端 PromotionInfoData.lua:45 期望的 JSON 映射结构。
type promotionUiParamsWire struct {
	TitleText    string `json:"titleText,omitempty"`
	IsSupplyPack string `json:"isSupplyPack,omitempty"`
	ItemID       int32  `json:"itemid,omitempty"`
	Showsign     string `json:"showsign,omitempty"`
	SignType     int32  `json:"signType,omitempty"`
}

// BuildSupplyPromotionInfo 从 PromotionConfig 构建补给礼包的纯线格式 DTO。
func BuildSupplyPromotionInfo(cfg *config.PromotionConfig) (*pb.PromotionInfoWire, error) {
	if cfg == nil {
		return nil, errors.New("nil PromotionConfig")
	}
	info := &pb.PromotionInfoWire{
		ID:        cfg.ID,
		Open:      cfg.Open,
		StartTime: cfg.StartTime,
		EndTime:   cfg.EndTime,
		Template:  cfg.Template,
		Sort:      cfg.Sort,
	}
	if len(cfg.Params) > 0 {
		info.Params = string(cfg.Params)
	} else {
		info.Params = "{}"
	}
	if cfg.UiParams != nil {
		wire := promotionUiParamsWire{
			TitleText:    cfg.UiParams.TitleText,
			IsSupplyPack: cfg.UiParams.IsSupplyPack,
			ItemID:       cfg.UiParams.ItemID,
			Showsign:     cfg.UiParams.Showsign,
			SignType:     cfg.UiParams.SignType,
		}
		raw, err := json.Marshal(wire)
		if err != nil {
			return nil, err
		}
		info.UiParams = string(raw)
	}
	return info, nil
}

const promotionTypeChapterOpen = 2

const materialAlwaysOpenPromotionID = 900001

// BuildAlwaysOpenMaterialPromotion 构造「数据采集全天开放」活动项。
func BuildAlwaysOpenMaterialPromotion() *pb.PromotionInfoWire {
	ui, err := json.Marshal(struct {
		DescText1 string `json:"descText1"`
	}{DescText1: "数据采集全天开放"})
	if err != nil {
		ui = []byte("{}")
	}
	return &pb.PromotionInfoWire{
		ID:        materialAlwaysOpenPromotionID,
		Open:      1,
		StartTime: 0,
		EndTime:   2147483647,
		Template:  promotionTypeChapterOpen,
		Sort:      9000,
		Params:    "{}",
		UiParams:  string(ui),
	}
}

// signBgTextureOverrides 是【已知差异 / 可回滚】的活动背景资源对齐表。
var signBgTextureOverrides = map[int32]string{
	7: "CDN_BG_Haiwangxing",
}

// applySignBgTextureOverride 返回替换了 uiParams.bgTextureName 的 uiParams 文本。
func applySignBgTextureOverride(id int32, raw []byte) []byte {
	name, ok := signBgTextureOverrides[id]
	if !ok || len(raw) == 0 {
		return raw
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(raw, &object); err != nil || object == nil {
		return raw
	}
	encoded, err := json.Marshal(name)
	if err != nil {
		return raw
	}
	object["bgTextureName"] = encoded
	out, err := json.Marshal(object)
	if err != nil {
		return raw
	}
	return out
}

// BuildPromotionInfoFromConfig 将一行配表转换为纯线格式 DTO。
func BuildPromotionInfoFromConfig(cfg *config.PromotionConfig) (*pb.PromotionInfoWire, error) {
	if cfg == nil {
		return nil, errors.New("nil PromotionConfig")
	}
	info := &pb.PromotionInfoWire{
		ID:        cfg.ID,
		Open:      cfg.Open,
		StartTime: cfg.StartTime,
		EndTime:   cfg.EndTime,
		Template:  cfg.Template,
		Sort:      cfg.Sort,
	}
	if len(cfg.Params) > 0 {
		if !json.Valid(cfg.Params) {
			return nil, fmt.Errorf("promotion %d: params 不是合法 JSON", cfg.ID)
		}
		info.Params = string(cfg.Params)
	} else {
		info.Params = "{}"
	}
	if len(cfg.RawUiParams) > 0 {
		if !json.Valid(cfg.RawUiParams) {
			return nil, fmt.Errorf("promotion %d: uiParams 不是合法 JSON", cfg.ID)
		}
		info.UiParams = string(applySignBgTextureOverride(cfg.ID, cfg.RawUiParams))
	}
	if len(cfg.RawBannerImage) > 0 {
		if !json.Valid(cfg.RawBannerImage) {
			return nil, fmt.Errorf("promotion %d: bannerImage 不是合法 JSON", cfg.ID)
		}
		info.BannerImage = string(cfg.RawBannerImage)
	}
	return info, nil
}

// BuildOpenPromotionPush 编码 19002 的全部已开启活动。
func BuildOpenPromotionPush(promos []*config.PromotionConfig, extra ...*pb.PromotionInfoWire) []byte {
	push := &pb.PromotionInfoPushWire{
		CdnVersion: pb.PromotionCdnVersion,
		CdnUrl:     []string{config.PublicHTTPBaseURL()},
	}
	for _, cfg := range promos {
		if cfg == nil || cfg.Open != 1 {
			continue
		}
		info, err := BuildPromotionInfoFromConfig(cfg)
		if err != nil || info == nil {
			continue
		}
		push.PromotionConfig = append(push.PromotionConfig, info)
	}
	for _, info := range extra {
		if info != nil {
			push.PromotionConfig = append(push.PromotionConfig, info)
		}
	}
	return pb.MarshalPromotionInfoPush(push)
}

// BuildPromotionPush 编码只含补给礼包及其附加项的 19002 载荷。
func BuildPromotionPush(supplyConfigs []*config.PromotionConfig, extra ...*pb.PromotionInfoWire) []byte {
	push := &pb.PromotionInfoPushWire{
		CdnVersion: pb.PromotionCdnVersion,
		CdnUrl:     []string{config.PublicHTTPBaseURL()},
	}
	for _, cfg := range supplyConfigs {
		if cfg != nil && cfg.Open == 1 {
			info, err := BuildSupplyPromotionInfo(cfg)
			if err == nil && info != nil {
				push.PromotionConfig = append(push.PromotionConfig, info)
			}
		}
	}
	for _, info := range extra {
		if info != nil {
			push.PromotionConfig = append(push.PromotionConfig, info)
		}
	}
	return pb.MarshalPromotionInfoPush(push)
}

// BuildSupplyPromotionPush 构建仅含补给礼包活动注册项的 19002 载荷。
func BuildSupplyPromotionPush(supplyConfigs []*config.PromotionConfig) []byte {
	return BuildPromotionPush(supplyConfigs)
}
