package skilltext

// t280：I18n 只读取数器（技能名 + 逐级原文描述）。
//
// 为什么需要它：
//  1. 原文用「技能名」指代技能（15017904「若『唤醒』不处于冷却中」），必须把名字反查成 overviewID
//     才能判“它是否在冷却中”。server 侧 SkilloverviewData.skillName 在多数行被清空
//     （实测 mgr.SkillIDsByExactName("唤醒") = []），名称/描述的唯一完整真源是 I18n 的
//     Skilloverview_skillName_<id> 与 Skilloverview_lv<N>Desc_<id>（客户端按键取名/取描述）。
//  2. server 侧 JSON 的等级描述列会被导出器截断（15901106 只剩第一句、且不含换行后的两句），
//     I18n 的 lv1Desc 保留原文三句（含「在自身回合开始时，若自身处于隐匿状态，恢复自身 10% 的生命值」）。
//     逐条子句解析必须用保留完整原文的通道，否则会漏句（不是“原文没有”）。
//
// 解析口径与 t317 Itemshow_name 一致：不走正则（行内 id/value 两处引号与 \n 转义），按分隔符手工切；
// 首值保留，重复键不得静默覆盖。

import (
	"strconv"
	"strings"
)

const (
	skillNameKeyPrefix = "Skilloverview_skillName_"
	skillDescKeyPrefix = "Skilloverview_lv"
	skillDescKeySuffix = "Desc_"
)

// parseDescKey 解析 "Skilloverview_lv3Desc_15017904" → (15017904, 3, true)。
func parseDescKey(key string) (int32, int, bool) {
	if !strings.HasPrefix(key, skillDescKeyPrefix) || !strings.Contains(key, skillDescKeySuffix) {
		return 0, 0, false
	}
	rest := strings.TrimPrefix(key, skillDescKeyPrefix)
	i := strings.Index(rest, skillDescKeySuffix)
	if i <= 0 {
		return 0, 0, false
	}
	lv64, err := strconv.Atoi(rest[:i])
	if err != nil || lv64 <= 0 || lv64 > 9 {
		return 0, 0, false
	}
	id64, err := strconv.ParseInt(rest[i+len(skillDescKeySuffix):], 10, 32)
	if err != nil || id64 <= 0 {
		return 0, 0, false
	}
	return int32(id64), lv64, true
}

// normalizeSkillTextName 去掉原文/名称行里的书名号与空白，用于等值比较。
func normalizeSkillTextName(s string) string {
	s = strings.TrimSpace(s)
	s = strings.Trim(s, "「」<>〈〉《》")
	s = strings.ReplaceAll(s, " ", "")
	s = strings.ReplaceAll(s, "\u3000", "")
	return s
}

// stripColorTags 去掉 I18n 描述里的颜色标记，保留 <防护罩状态> 这类状态括注。
func stripColorTags(s string) string {
	for {
		i := strings.Index(s, "<color=")
		if i < 0 {
			break
		}
		j := strings.IndexByte(s[i:], '>')
		if j < 0 {
			break
		}
		s = s[:i] + s[i+j+1:]
	}
	s = strings.ReplaceAll(s, "</color>", "")
	return s
}

// SkillNameByOverview 返回 overviewID 的原文技能名（15017903 →「唤醒」）。
// 未加载到返回 ok=false，调用方必须 fail-closed，不得用别的名字顶替。
func SkillNameByOverview(ovID int32) (string, bool) {
	if ovID <= 0 {
		return "", false
	}
	name, ok := getSharedI18n().skillNameByID280[ovID]
	return name, ok
}

// SkillOverviewsByExactName 返回技能名（规范化后）完全等于 name 的全部 overviewID（升序去重）。
func SkillOverviewsByExactName(name string) []int32 {
	want := normalizeSkillTextName(name)
	if want == "" {
		return nil
	}
	ids := getSharedI18n().skillNameIDsOf[want]
	if len(ids) == 0 {
		return nil
	}
	out := make([]int32, len(ids))
	copy(out, ids)
	return out
}

// ResetSkillNameI18nForTest 清空 t280 I18n 缓存（测试切换候选路径时用；生产不调用）。
func ResetSkillNameI18nForTest() {
	resetSharedI18nCacheForTest()
}

// SkillDescLine 返回某技能某级的原描述（已去颜色标记，保留换行）。
// 该通道保留完整原文句子，避免 server 侧 JSON 截断导致的漏句。
func SkillDescLine(ovID int32, level int32) (string, bool) {
	if ovID <= 0 || level <= 0 || level > 9 {
		return "", false
	}
	raw, ok := getSharedI18n().skillDesc280[rateIntKey(ovID, level)]
	if !ok || strings.TrimSpace(raw) == "" {
		return "", false
	}
	return stripColorTags(raw), true
}

// SkillDescClauses 把原描述按换行拆成子句（去掉空行），供逐子句解析。
func SkillDescClauses(ovID int32, level int32) []string {
	line, ok := SkillDescLine(ovID, level)
	if !ok {
		return nil
	}
	var out []string
	for _, part := range strings.Split(line, "\n") {
		p := strings.TrimSpace(part)
		if p == "" {
			continue
		}
		out = append(out, p)
	}
	return out
}
