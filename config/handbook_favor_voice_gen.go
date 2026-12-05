// Code generated external loader for handbook_favor_voice.
// Data is loaded at runtime from <configDir>/generated/handbook_favor_voice.json(.gz).
package config

import "sync"

// FavorVoiceGroupSet 记录某个实体在好感 6/8/10 级对应的纯语音解锁组 ID（0 表示该档无）。
type FavorVoiceGroupSet struct {
	Lv6  int32
	Lv8  int32
	Lv10 int32
}

var (
	handbookFavorVoiceMu         sync.RWMutex
	handbookFavorVoiceLoaded     bool
	handbookFavorVoiceByEntityID map[int32]FavorVoiceGroupSet
	handbookFavorVoiceGroupIDSet map[int32]bool
)

func loadHandbookFavorVoiceLocked() {
	var p handbookFavorVoicePayload
	LoadGeneratedTable("handbook_favor_voice", &p)
	handbookFavorVoiceByEntityID = p.ByEntityID
	if handbookFavorVoiceByEntityID == nil {
		handbookFavorVoiceByEntityID = map[int32]FavorVoiceGroupSet{}
	}
	handbookFavorVoiceGroupIDSet = make(map[int32]bool, len(p.GroupIDs))
	for _, id := range p.GroupIDs {
		handbookFavorVoiceGroupIDSet[id] = true
	}
}

func ensureHandbookFavorVoiceLoaded() {
	handbookFavorVoiceMu.RLock()
	loaded := handbookFavorVoiceLoaded
	handbookFavorVoiceMu.RUnlock()
	if loaded {
		return
	}
	handbookFavorVoiceMu.Lock()
	defer handbookFavorVoiceMu.Unlock()
	if handbookFavorVoiceLoaded {
		return
	}
	loadHandbookFavorVoiceLocked()
	handbookFavorVoiceLoaded = true
}

func reloadHandbookFavorVoice() {
	handbookFavorVoiceMu.Lock()
	defer handbookFavorVoiceMu.Unlock()
	loadHandbookFavorVoiceLocked()
	handbookFavorVoiceLoaded = true
}

// HandbookFavorVoiceGroupsFor 返回实体在指定好感度等级下已达标的纯语音解锁组 ID 列表（仅看等级，不与誓约挂钩）。
func HandbookFavorVoiceGroupsFor(entityID, favorLv int32) []int32 {
	if entityID <= 0 || favorLv < 6 {
		return nil
	}
	ensureHandbookFavorVoiceLoaded()
	handbookFavorVoiceMu.RLock()
	set, ok := handbookFavorVoiceByEntityID[entityID]
	handbookFavorVoiceMu.RUnlock()
	if !ok {
		return nil
	}
	var out []int32
	if favorLv >= 6 && set.Lv6 > 0 {
		out = append(out, set.Lv6)
	}
	if favorLv >= 8 && set.Lv8 > 0 {
		out = append(out, set.Lv8)
	}
	if favorLv >= 10 && set.Lv10 > 0 {
		out = append(out, set.Lv10)
	}
	return out
}

// IsFavorVoiceHandbookGroupID 报告 gid 是否属于 UnlockData_Xls 的好感等级语音组（contentType={3}）。
func IsFavorVoiceHandbookGroupID(gid int32) bool {
	if gid <= 0 {
		return false
	}
	ensureHandbookFavorVoiceLoaded()
	handbookFavorVoiceMu.RLock()
	ok := handbookFavorVoiceGroupIDSet[gid]
	handbookFavorVoiceMu.RUnlock()
	return ok
}
