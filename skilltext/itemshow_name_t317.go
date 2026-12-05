package skilltext

// t317：显示名（Itemshow_name_<itemShow>）的只读取数器。
//
// 用途：战斗里「原文只给状态名、不给 Itemshow id」的子句（如 15903804「并赋予自身
// 〈防御力大幅上升〉状态」）必须把名字反查成 BuffstateData 落子行。配表 ItemshowData
// 没有中文名列，名称的唯一真源就是 I18n 的 Itemshow_name_<itemShow>（客户端同样按
// 'Itemshow_name_' .. itemxls.id 取标题，见 combat/buff_wire.go 的协议注释）。
//
// 解析不走正则：I18n 行里同时有 id 与 value 两处引号与转义，Go 的 RE2 语法又不支持
// (?:...) 这种分组，这里按分隔符手工切，边界显式。
const (
	itemShowNameKeyPrefix = "Itemshow_name_"
)

// itemShowNames 构建 itemShow → 原始名称 表（首值保留，与 Desc 分片合并同口径）。
func itemShowNames() map[int32]string {
	return getSharedI18n().itemShowNames
}

// ItemShowName 返回某个显示 id 的原文名称（如 50999102 →「防御力大幅上升」）。
// 未加载到/不存在返回 ok=false，调用方必须 fail-open，不得用别的名字顶替。
func ItemShowName(itemShow int32) (string, bool) {
	if itemShow == 0 {
		return "", false
	}
	tbl := itemShowNames()
	if tbl == nil {
		return "", false
	}
	v, ok := tbl[itemShow]
	if !ok || v == "" {
		return "", false
	}
	return v, true
}

// ResetItemShowNamesForTest 清空显示名缓存（仅测试用；下一次调用重新按候选路径加载）。
func ResetItemShowNamesForTest() {
	resetSharedI18nCacheForTest()
}

// ItemShowNamesLoaded 报告是否加载到了非空显示名表（诊断/守护用）。
func ItemShowNamesLoaded() bool {
	return len(itemShowNames()) > 0
}

// ItemShowDescription 返回某个显示 id 的原文描述（Itemshow_description_<id>）。
// 未加载到/不存在返回 ok=false，调用方必须 fail-open。
func ItemShowDescription(itemShow int32) (string, bool) {
	if itemShow == 0 {
		return "", false
	}
	tbl := getSharedI18n().itemShowDescs
	if tbl == nil {
		return "", false
	}
	v, ok := tbl[itemShow]
	if !ok || v == "" {
		return "", false
	}
	return v, true
}

// I18nText 返回任意已索引 GM 游戏内文案键（如 Showag_name_*、Fashion_name_*、
// Avatar_name_*、Equiplist_name_* 等）的原文。未加载到/不存在返回 ok=false。
func I18nText(key string) (string, bool) {
	if key == "" {
		return "", false
	}
	tbl := getSharedI18n().gmTexts
	if tbl == nil {
		return "", false
	}
	v, ok := tbl[key]
	if !ok || v == "" {
		return "", false
	}
	return v, true
}
