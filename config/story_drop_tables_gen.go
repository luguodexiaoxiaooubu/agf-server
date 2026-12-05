// Code generated external loader for story_drop_tables.
// Data is loaded at runtime from <configDir>/generated/story_drop_tables.json(.gz).

package config

import "sync"

// ChapterChestReward represents a single reward item in a chapter chest or Lua drop table.
type ChapterChestReward struct {
	ItemID    int32
	RewardNum int32
}

// ChapterChestEntry holds the parsed data for a chapter chest.
type ChapterChestEntry struct {
	ID            int32
	StarCondition int32
	Rewards       []ChapterChestReward
}

// ChapterDataEntry holds the parsed data for a story chapter.
type ChapterDataEntry struct {
	ID              int32
	Type            int32 // 1=normal, 2=hard
	NormalID        int32 // linked normal chapter (for hard chapters)
	HardID          int32 // linked hard chapter (for normal chapters)
	Sections        []int32
	FinalSectionID  int32
	FinalSectionOff int32
	AllStar         int32
	ChapterChest    []int32 // chest IDs referencing ChapterChestTable
	Display         int32
	DisplayTime     int32
}

// AgStoryEntry holds the parsed data from AgstoryData_Xls.lua.
type AgStoryEntry struct {
	ID           int32
	Favorability int32
	TaskID       int32
}

// DarkAreaLuaEntry holds the parsed reward & link fields from DarkareaData_Xls.lua.
type DarkAreaLuaEntry struct {
	ID             int32
	Group          int32
	UnlockID       int32
	BattleID       int32
	Rewards        []ChapterChestReward
	ServerRewardID []int32
}

// SpireLuaEntry holds the parsed reward & link fields from SpireData_Xls.lua (HeatCrack + ThreeColorTower).
type SpireLuaEntry struct {
	ID                 int32
	Group              int32
	UnlockID           int32
	BattleID           int32
	RewardID           []ChapterChestReward
	FirstRewardDisplay []ChapterChestReward
	ServerRewardID     []int32
}

// SectionSkipEntry holds skip-eligible SectionData_Xls entries (SkipBattle == 1).
type SectionSkipEntry struct {
	ID                 int32
	Chapter            int32
	SectionType        int32
	Exp                int32
	SkipBattle         int32
	SkipConsume        []int32
	SkipRewardID       []int32
	ResidentSkip       int32
	ResidentSkipReward []int32
	ResidentReward     []int32
	SectionStar        []int32
}

// LuaItemCostEntry holds ItemcostData_Xls rows missing from server JSON (e.g. 66208999).
type LuaItemCostEntry struct {
	ID        int32
	ItemCost  []ChapterChestReward
	MoneyCost []ChapterChestReward
}

// HandbookCGEventEntry holds unlock links from HandbookcgeventData_Xls.lua.
type HandbookCGEventEntry struct {
	ID            int32
	LockID        int32
	IsFashion     int32
	LockFashionID int32
	BgTypeIndex   int32
}

// ChapterDataTable maps chapter ID to its parsed entry.
var ChapterDataTable map[int32]*ChapterDataEntry

// ChapterChestTable maps chest ID to its parsed entry.
var ChapterChestTable map[int32]*ChapterChestEntry

// SectionToChapter maps every section ID to its owning chapter ID.
var SectionToChapter map[int32]int32

// ChapterSectionOrder maps chapter ID to its ordered section list.
var ChapterSectionOrder map[int32][]int32

// AgStoryTable maps AG story ID to its parsed entry.
var AgStoryTable map[int32]*AgStoryEntry

// DarkAreaLuaTable maps DarkArea floor ID to its parsed entry.
var DarkAreaLuaTable map[int32]*DarkAreaLuaEntry

// SpireLuaTable maps Spire / ThreeColorTower floor ID to its parsed entry.
var SpireLuaTable map[int32]*SpireLuaEntry

// SectionSkipTable maps SkipBattle==1 section ID to its skip config.
var SectionSkipTable map[int32]*SectionSkipEntry

// LuaItemCostTable maps ItemCost ID referenced by SectionSkipTable to its Lua costs.
var LuaItemCostTable map[int32]*LuaItemCostEntry

// HandbookCGEventTable maps Handbook CG event ID to its unlock entry.
var HandbookCGEventTable map[int32]*HandbookCGEventEntry

func GetAgStory(id int32) (*AgStoryEntry, bool) {
	e, ok := AgStoryTable[id]
	return e, ok
}

func GetDarkAreaLua(id int32) (*DarkAreaLuaEntry, bool) {
	e, ok := DarkAreaLuaTable[id]
	return e, ok
}

func GetSpireLua(id int32) (*SpireLuaEntry, bool) {
	e, ok := SpireLuaTable[id]
	return e, ok
}

func GetSectionSkip(id int32) (*SectionSkipEntry, bool) {
	e, ok := SectionSkipTable[id]
	return e, ok
}

func GetLuaItemCost(id int32) (*LuaItemCostEntry, bool) {
	e, ok := LuaItemCostTable[id]
	return e, ok
}

func GetHandbookCGEvent(id int32) (*HandbookCGEventEntry, bool) {
	e, ok := HandbookCGEventTable[id]
	return e, ok
}

var storyDropMu sync.Mutex

func init() {
	ReloadStoryDropTables()
}

// ReloadStoryDropTables loads or reloads story & drop tables from <configDir>/generated/story_drop_tables.json(.gz).
func ReloadStoryDropTables() {
	storyDropMu.Lock()
	defer storyDropMu.Unlock()

	var p storyDropPayload
	LoadGeneratedTable("story_drop_tables", &p)

	ChapterChestTable = make(map[int32]*ChapterChestEntry, len(p.ChapterChest))
	for i := range p.ChapterChest {
		e := &p.ChapterChest[i]
		ChapterChestTable[e.ID] = e
	}
	ChapterDataTable = make(map[int32]*ChapterDataEntry, len(p.ChapterData))
	for i := range p.ChapterData {
		e := &p.ChapterData[i]
		ChapterDataTable[e.ID] = e
	}
	SectionToChapter = p.SectionToChapter
	if SectionToChapter == nil {
		SectionToChapter = map[int32]int32{}
	}
	ChapterSectionOrder = p.ChapterSectionOrder
	if ChapterSectionOrder == nil {
		ChapterSectionOrder = map[int32][]int32{}
	}
	AgStoryTable = make(map[int32]*AgStoryEntry, len(p.AgStory))
	for i := range p.AgStory {
		e := &p.AgStory[i]
		AgStoryTable[e.ID] = e
	}
	DarkAreaLuaTable = make(map[int32]*DarkAreaLuaEntry, len(p.DarkAreaLua))
	for i := range p.DarkAreaLua {
		e := &p.DarkAreaLua[i]
		DarkAreaLuaTable[e.ID] = e
	}
	SpireLuaTable = make(map[int32]*SpireLuaEntry, len(p.SpireLua))
	for i := range p.SpireLua {
		e := &p.SpireLua[i]
		SpireLuaTable[e.ID] = e
	}
	SectionSkipTable = make(map[int32]*SectionSkipEntry, len(p.SectionSkip))
	for i := range p.SectionSkip {
		e := &p.SectionSkip[i]
		SectionSkipTable[e.ID] = e
	}
	LuaItemCostTable = make(map[int32]*LuaItemCostEntry, len(p.LuaItemCost))
	for i := range p.LuaItemCost {
		e := &p.LuaItemCost[i]
		LuaItemCostTable[e.ID] = e
	}
	HandbookCGEventTable = make(map[int32]*HandbookCGEventEntry, len(p.HandbookCGEvent))
	for i := range p.HandbookCGEvent {
		e := &p.HandbookCGEvent[i]
		HandbookCGEventTable[e.ID] = e
	}
}
