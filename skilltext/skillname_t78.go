package skilltext

// t78：技能**显示名/动作名**的只读取数器（I18n 原文）。
//
// 为什么必须读 I18n 而不是 config.SkillOverviewConfig.SkillName：
//   · 15014402「砰砰咚咚！」、15012403「光火流离」这两行的配表 skillName 是**空串**
//     （t78 实测：mgr.GetSkillOverview(15014402).SkillName == ""），config 侧反查必然 0 候选；
//   · I18n 才有 Skilloverview_skillName_<id> / Skilloverview_skillActionName_<id> 两列原文。
//   ⇒ 名称唯一真源是 I18n；config 侧只作补充来源（t50 SkillIDsByExactName）。
//
// 解析口径与 t317（Itemshow_name_<id>）完全一致：手写行解析、首值保留、不猜不模糊。
// 本文件**不 import config**（config → skilltext 已有依赖，反向会成环），归一化自带一份。

import (
	"strings"
)

const (
	t78SkillActionNamePrefix = "Skilloverview_skillActionName_"
)

// t78NormalizeName 去空白/换行/全角空格，只做精确比较用（不做前缀/包含匹配）。
func t78NormalizeName(s string) string {
	if s == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch r {
		case ' ', '\t', '\n', '\r', '\u3000':
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// SkillNameByID 返回某 overview id 的 I18n 显示名与动作名（可能其一为空）。
// 未加载到/不存在返回 ok=false，调用方必须 fail-closed，不得用别的名字顶替。
func SkillNameByID(id int32) (name string, actionName string, ok bool) {
	if id <= 0 {
		return "", "", false
	}
	d := getSharedI18n()
	name = d.t78NameByID[id]
	actionName = d.t78ActionByID[id]
	if name == "" && actionName == "" {
		return "", "", false
	}
	return name, actionName, true
}

// SkillIDsByName 按**归一化后精确相等**的名字反查全部 overview id（升序）。
// 覆盖 skillName 与 skillActionName 两列；调用方必须再用持有者自己的技能表收窄。
func SkillIDsByName(name string) []int32 {
	key := t78NormalizeName(name)
	if key == "" {
		return nil
	}
	ids := getSharedI18n().t78IDsByName[key]
	if len(ids) == 0 {
		return nil
	}
	out := make([]int32, len(ids))
	copy(out, ids)
	return out
}

// SkillNamesLoaded 报告是否加载到非空名称表（诊断/守护用）。
func SkillNamesLoaded() bool {
	return len(getSharedI18n().t78IDsByName) > 0
}

// ResetSkillNamesForTest 清空名称缓存（仅测试用）。
func ResetSkillNamesForTest() {
	resetSharedI18nCacheForTest()
}
