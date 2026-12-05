package handler

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"

	"server/config"
	"server/pb"
)

const (
	recruitmentBannerAtlasVersion    = 167965
	recruitmentBannerPromotionIDBase = 2000000
)

func recruitmentBannerHasSprite(image string) bool {
	if pb.PromotionCdnVersion != recruitmentBannerAtlasVersion {
		return true
	}
	_, exists := recruitmentBannerAtlasSprites[image]
	return exists
}

func recruitmentBannerPoolID(cfg *config.ConfigManager, promotionID int32, banner promotionHomeBanner) int32 {
	if pool, exists := cfg.GetCardpool(banner.ID); exists && pool != nil {
		return banner.ID
	}
	// The original cream-rabbit advertisement points to its own promotion ID.
	// Its sprite and pool 18's UP character identify its original target.
	if promotionID == 238 && banner.ID == 238 && banner.Image == "pic_zjm_advert_18" {
		if pool, exists := cfg.GetCardpool(18); exists && pool != nil &&
			len(pool.UPCharacter) == 1 && pool.UPCharacter[0] == 10000129 {
			return pool.ID
		}
	}
	return 0
}

func retargetRecruitmentBanner(info *pb.PromotionInfoWire, poolID int32) error {
	var banner map[string]json.RawMessage
	if err := json.Unmarshal([]byte(info.BannerImage), &banner); err != nil {
		return err
	}
	if banner == nil {
		return fmt.Errorf("promotion %d has no banner to retarget", info.ID)
	}
	banner["ID"] = json.RawMessage(strconv.FormatInt(int64(poolID), 10))
	raw, err := json.Marshal(banner)
	if err != nil {
		return err
	}
	info.BannerImage = string(raw)
	return nil
}

func recruitmentBannerWindow(schedule config.OperationSchedule, now int64) (int32, int32, bool) {
	// The pool window is exclusive and the home banner window is inclusive.
	start := schedule.StartTime
	if start > 0 {
		start++
	}
	end := int64(forcedPromotionWindowEnd)
	if schedule.EndTime > 0 {
		end = schedule.EndTime - 1
	}
	return int32(start), int32(end), schedule.Enabled && now >= start && now <= end
}

func applyGMRecruitmentAtlasFallbacks(
	cfg *config.ConfigManager, now int64, publishedPools map[int32]struct{},
	openByID map[int32]*pb.PromotionInfoWire, tombstoneByID map[int32]struct{},
) {
	if pb.PromotionCdnVersion != recruitmentBannerAtlasVersion {
		return
	}
	for _, poolID := range cfg.CardpoolIDs() {
		if poolID <= 0 || poolID > math.MaxInt32-recruitmentBannerPromotionIDBase {
			continue
		}
		image := "pic_zjm_advert_" + strconv.FormatInt(int64(poolID), 10)
		if !recruitmentBannerHasSprite(image) {
			continue
		}
		id := recruitmentBannerPromotionIDBase + poolID
		if _, exists := cfg.GetPromotion(id); exists {
			continue
		}
		tombstoneByID[id] = struct{}{}
		if _, alreadyPublished := publishedPools[poolID]; alreadyPublished {
			continue
		}
		schedule, scheduled := cfg.OperationSchedule("pool", poolID)
		start, end, active := recruitmentBannerWindow(schedule, now)
		if !scheduled || !active {
			continue
		}
		raw, err := json.Marshal(promotionHomeBanner{
			Type: leftHomeBanner, Image: image, JumpTo: homeBannerJumpRecruitment, ID: poolID,
		})
		if err != nil {
			continue
		}
		openByID[id] = &pb.PromotionInfoWire{
			ID: id, Open: 1, StartTime: start, EndTime: end, Template: recruitmentBannerTemplate,
			Sort: 10002, Params: "{}", BannerImage: string(raw),
		}
		delete(tombstoneByID, id)
	}
}

// Names read from the 167965 CDNBannerUI sprite atlas.
// Archive SHA256: 2F3391783E31D1087268119DB85436F33B741B1AF478F29987AF6FF4106A88D5.
var recruitmentBannerAtlasSprites = map[string]struct{}{
	"btn_gg_03_goto":                         {},
	"btn_gg_03_main":                         {},
	"btn_nine03_goto":                        {},
	"btn_nine05_goto":                        {},
	"btn_nine08_goto":                        {},
	"btn_nine09_goto":                        {},
	"btn_nine10_goto":                        {},
	"btn_nine11_goto":                        {},
	"btn_nine12_goto":                        {},
	"btn_nine13_goto":                        {},
	"pic_banner_nine03":                      {},
	"pic_banner_nine05":                      {},
	"pic_banner_nine08":                      {},
	"pic_banner_nine09":                      {},
	"pic_banner_nine10":                      {},
	"pic_banner_nine11":                      {},
	"pic_banner_nine12":                      {},
	"pic_banner_nine_changzhujiugongge":      {},
	"pic_zjm_1_7day":                         {},
	"pic_zjm_advert_10":                      {},
	"pic_zjm_advert_100":                     {},
	"pic_zjm_advert_1002":                    {},
	"pic_zjm_advert_1003":                    {},
	"pic_zjm_advert_1006":                    {},
	"pic_zjm_advert_1007":                    {},
	"pic_zjm_advert_101":                     {},
	"pic_zjm_advert_1010":                    {},
	"pic_zjm_advert_1011":                    {},
	"pic_zjm_advert_1012":                    {},
	"pic_zjm_advert_102":                     {},
	"pic_zjm_advert_103":                     {},
	"pic_zjm_advert_104":                     {},
	"pic_zjm_advert_11":                      {},
	"pic_zjm_advert_110":                     {},
	"pic_zjm_advert_111":                     {},
	"pic_zjm_advert_114":                     {},
	"pic_zjm_advert_115":                     {},
	"pic_zjm_advert_116":                     {},
	"pic_zjm_advert_117":                     {},
	"pic_zjm_advert_118":                     {},
	"pic_zjm_advert_12":                      {},
	"pic_zjm_advert_120":                     {},
	"pic_zjm_advert_122":                     {},
	"pic_zjm_advert_123":                     {},
	"pic_zjm_advert_124":                     {},
	"pic_zjm_advert_126":                     {},
	"pic_zjm_advert_127":                     {},
	"pic_zjm_advert_129":                     {},
	"pic_zjm_advert_13":                      {},
	"pic_zjm_advert_130":                     {},
	"pic_zjm_advert_135":                     {},
	"pic_zjm_advert_136":                     {},
	"pic_zjm_advert_137":                     {},
	"pic_zjm_advert_14":                      {},
	"pic_zjm_advert_15":                      {},
	"pic_zjm_advert_17":                      {},
	"pic_zjm_advert_18":                      {},
	"pic_zjm_advert_2008":                    {},
	"pic_zjm_advert_23":                      {},
	"pic_zjm_advert_25":                      {},
	"pic_zjm_advert_26":                      {},
	"pic_zjm_advert_27":                      {},
	"pic_zjm_advert_28":                      {},
	"pic_zjm_advert_29":                      {},
	"pic_zjm_advert_3":                       {},
	"pic_zjm_advert_33":                      {},
	"pic_zjm_advert_34":                      {},
	"pic_zjm_advert_37":                      {},
	"pic_zjm_advert_41":                      {},
	"pic_zjm_advert_43":                      {},
	"pic_zjm_advert_44":                      {},
	"pic_zjm_advert_45":                      {},
	"pic_zjm_advert_47":                      {},
	"pic_zjm_advert_49":                      {},
	"pic_zjm_advert_5":                       {},
	"pic_zjm_advert_501":                     {},
	"pic_zjm_advert_502":                     {},
	"pic_zjm_advert_503":                     {},
	"pic_zjm_advert_504":                     {},
	"pic_zjm_advert_505":                     {},
	"pic_zjm_advert_506":                     {},
	"pic_zjm_advert_51":                      {},
	"pic_zjm_advert_54":                      {},
	"pic_zjm_advert_56":                      {},
	"pic_zjm_advert_57":                      {},
	"pic_zjm_advert_59":                      {},
	"pic_zjm_advert_6":                       {},
	"pic_zjm_advert_60":                      {},
	"pic_zjm_advert_62":                      {},
	"pic_zjm_advert_65":                      {},
	"pic_zjm_advert_66":                      {},
	"pic_zjm_advert_67":                      {},
	"pic_zjm_advert_68":                      {},
	"pic_zjm_advert_69":                      {},
	"pic_zjm_advert_7":                       {},
	"pic_zjm_advert_70":                      {},
	"pic_zjm_advert_71":                      {},
	"pic_zjm_advert_72":                      {},
	"pic_zjm_advert_73":                      {},
	"pic_zjm_advert_74":                      {},
	"pic_zjm_advert_75":                      {},
	"pic_zjm_advert_76":                      {},
	"pic_zjm_advert_77":                      {},
	"pic_zjm_advert_78":                      {},
	"pic_zjm_advert_8":                       {},
	"pic_zjm_advert_80":                      {},
	"pic_zjm_advert_82":                      {},
	"pic_zjm_advert_83":                      {},
	"pic_zjm_advert_85":                      {},
	"pic_zjm_advert_86":                      {},
	"pic_zjm_advert_87":                      {},
	"pic_zjm_advert_90":                      {},
	"pic_zjm_advert_92":                      {},
	"pic_zjm_advert_95":                      {},
	"pic_zjm_advert_96":                      {},
	"pic_zjm_advert_99":                      {},
	"pic_zjm_advert_991":                     {},
	"pic_zjm_advert_996":                     {},
	"pic_zjm_advert_997":                     {},
	"pic_zjm_advert_998":                     {},
	"pic_zjm_bigfun":                         {},
	"pic_zjm_the_dragon_boat_festival":       {},
	"pic_zjm_wiki":                           {},
	"pic_zy_chunjie2023":                     {},
	"pic_zy_erzhounian2023":                  {},
	"pic_zy_ninetask":                        {},
	"pic_zy_niudaideqiji":                    {},
	"pic_zy_poster_FGliandong":               {},
	"pic_zy_poster_bairi":                    {},
	"pic_zy_poster_bkr":                      {},
	"pic_zy_poster_bukeri":                   {},
	"pic_zy_poster_chunbaishijie":            {},
	"pic_zy_poster_chunjiejiuwangchunsheng":  {},
	"pic_zy_poster_cumcharge01":              {},
	"pic_zy_poster_cumcharge02":              {},
	"pic_zy_poster_cumcharge03":              {},
	"pic_zy_poster_cumcharge04":              {},
	"pic_zy_poster_cumcharge05":              {},
	"pic_zy_poster_cumcharge06":              {},
	"pic_zy_poster_cumconsume01":             {},
	"pic_zy_poster_cumconsume02":             {},
	"pic_zy_poster_cumconsume03":             {},
	"pic_zy_poster_cumconsume04":             {},
	"pic_zy_poster_cumconsume05":             {},
	"pic_zy_poster_cumconsume06":             {},
	"pic_zy_poster_cumconsume07":             {},
	"pic_zy_poster_dajiantianshi":            {},
	"pic_zy_poster_diaochawenjuan":           {},
	"pic_zy_poster_entrance00003":            {},
	"pic_zy_poster_entrance000033":           {},
	"pic_zy_poster_entrance000034":           {},
	"pic_zy_poster_entrance000035":           {},
	"pic_zy_poster_entrance000036":           {},
	"pic_zy_poster_entrance000037":           {},
	"pic_zy_poster_entrance000038":           {},
	"pic_zy_poster_entrance000040":           {},
	"pic_zy_poster_entrance000041":           {},
	"pic_zy_poster_entrance000042":           {},
	"pic_zy_poster_entrance000043":           {},
	"pic_zy_poster_entrance000044":           {},
	"pic_zy_poster_entrance000045":           {},
	"pic_zy_poster_entrance000046":           {},
	"pic_zy_poster_entrance000047":           {},
	"pic_zy_poster_entrance000048":           {},
	"pic_zy_poster_entrance000049":           {},
	"pic_zy_poster_entrance000050":           {},
	"pic_zy_poster_entrance000051":           {},
	"pic_zy_poster_entrance000052":           {},
	"pic_zy_poster_entrance000053":           {},
	"pic_zy_poster_entrance000054":           {},
	"pic_zy_poster_entrance000055":           {},
	"pic_zy_poster_entrance000056":           {},
	"pic_zy_poster_entrance000057":           {},
	"pic_zy_poster_entrance000058":           {},
	"pic_zy_poster_entrance000059":           {},
	"pic_zy_poster_entrance000062":           {},
	"pic_zy_poster_entrance000063":           {},
	"pic_zy_poster_entrance000064":           {},
	"pic_zy_poster_entrance000065":           {},
	"pic_zy_poster_entrance000066":           {},
	"pic_zy_poster_entrance000067":           {},
	"pic_zy_poster_entrance000068":           {},
	"pic_zy_poster_entrance000070":           {},
	"pic_zy_poster_entrance000071":           {},
	"pic_zy_poster_entrance000088":           {},
	"pic_zy_poster_entrance60":               {},
	"pic_zy_poster_entrance61":               {},
	"pic_zy_poster_entrance_2024chunjie":     {},
	"pic_zy_poster_entrance_2024xiaozhaji":   {},
	"pic_zy_poster_entrance_FAG_cn":          {},
	"pic_zy_poster_entrance_Qiandao1":        {},
	"pic_zy_poster_entrance_Worldboss":       {},
	"pic_zy_poster_entrance_changzhufanpaiz": {},
	"pic_zy_poster_entrance_ertongjie2023":   {},
	"pic_zy_poster_entrance_etj2023":         {},
	"pic_zy_poster_entrance_fuhuojie2023":    {},
	"pic_zy_poster_entrance_ganenyouni":      {},
	"pic_zy_poster_entrance_huolong":         {},
	"pic_zy_poster_entrance_lanlong":         {},
	"pic_zy_poster_entrance_mofashaonv_re":   {},
	"pic_zy_poster_entrance_qingrenjie2023":  {},
	"pic_zy_poster_entrance_qiqiaowangyue":   {},
	"pic_zy_poster_entrance_shengdan":        {},
	"pic_zy_poster_fag":                      {},
	"pic_zy_poster_fag2jiedao":               {},
	"pic_zy_poster_guoqing":                  {},
	"pic_zy_poster_haiwangxing":              {},
	"pic_zy_poster_haiwx":                    {},
	"pic_zy_poster_hd022":                    {},
	"pic_zy_poster_huangdingbiwu":            {},
	"pic_zy_poster_jinqing":                  {},
	"pic_zy_poster_laisha":                   {},
	"pic_zy_poster_leila":                    {},
	"pic_zy_poster_leiladezhuli":             {},
	"pic_zy_poster_mianfei10lian":            {},
	"pic_zy_poster_miyueshiyan":              {},
	"pic_zy_poster_mofaxiehou":               {},
	"pic_zy_poster_qingrenjie":               {},
	"pic_zy_poster_qiqiaoxingdong":           {},
	"pic_zy_poster_qixiqiandao":              {},
	"pic_zy_poster_shengdanxunli":            {},
	"pic_zy_poster_shenhai":                  {},
	"pic_zy_poster_shuguangjiangzhi":         {},
	"pic_zy_poster_sitianren":                {},
	"pic_zy_poster_wanshengjie":              {},
	"pic_zy_poster_wanshengjiedao":           {},
	"pic_zy_poster_wanxiangyingchun":         {},
	"pic_zy_poster_xiajiqiandao":             {},
	"pic_zy_poster_xianchunguang":            {},
	"pic_zy_poster_xiaoyuan":                 {},
	"pic_zy_poster_xinnianyishi":             {},
	"pic_zy_poster_yanzi":                    {},
	"pic_zy_poster_yeque":                    {},
	"pic_zy_poster_yuyinraoliang":            {},
	"pic_zy_poster_zhongqiu":                 {},
	"pic_zy_poster_zhongrenshiwang":          {},
	"pic_zy_tilijianban":                     {},
	"pic_zy_xiaoxuefengnian":                 {},
	"pic_zy_yuandan":                         {},
	"pic_zy_zhanbei":                         {},
}
