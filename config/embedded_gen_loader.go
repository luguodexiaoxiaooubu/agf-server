package config

import (
	"compress/gzip"
	"encoding/json"
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"sync"
)

var missingGeneratedTableLogged sync.Map

// LoadGeneratedTable loads an external generated table (<baseName>.json.gz or <baseName>.json)
// from <configDir>/generated/ across configDirCandidates(""). Missing files log once and return
// false so callers can fall back to empty tables without panicking.
func LoadGeneratedTable(baseName string, dst any) bool {
	if baseName == "" || dst == nil {
		return false
	}
	for _, cfgDir := range configDirCandidates("") {
		genDir := filepath.Join(cfgDir, "generated")
		for _, spec := range []struct {
			ext  string
			gzip bool
		}{
			{ext: ".json.gz", gzip: true},
			{ext: ".json", gzip: false},
		} {
			path := filepath.Join(genDir, baseName+spec.ext)
			f, err := os.Open(path)
			if err != nil {
				if errors.Is(err, os.ErrNotExist) {
					continue
				}
				log.Printf("[CONFIG] failed to open external generated table %s (%s): %v", baseName, path, err)
				return false
			}
			var r io.Reader = f
			var gr *gzip.Reader
			if spec.gzip {
				gr, err = gzip.NewReader(f)
				if err != nil {
					_ = f.Close()
					log.Printf("[CONFIG] failed to load external generated table %s (%s): %v", baseName, path, err)
					return false
				}
				r = gr
			}
			decErr := json.NewDecoder(r).Decode(dst)
			if gr != nil {
				_ = gr.Close()
			}
			_ = f.Close()
			if decErr != nil {
				log.Printf("[CONFIG] failed to load external generated table %s (%s): %v", baseName, path, decErr)
				return false
			}
			return true
		}
	}
	if _, already := missingGeneratedTableLogged.LoadOrStore(baseName, true); !already {
		log.Printf("[CONFIG] external generated table %s not found under <configDir>/generated/; using empty table", baseName)
	}
	return false
}

// PreloadGeneratedTables loads or reloads all external generated config tables
// from <configDir>/generated/.
func PreloadGeneratedTables() {
	ReloadShopFashionTables()
	ReloadStoryDropTables()
	ReloadItemDomainTables()
	reloadActivityFullData()
	reloadHandbookFavorVoice()
	reloadMothershipSupport()
	reloadSystemsFull()
}

type itemDomainPayload struct {
	OptionGift          map[int32]OptionGiftConfig `json:"optionGift"`
	FashionOwner        map[int32]int32            `json:"fashionOwner"`
	AvatarIDs           []int32                    `json:"avatarIDs"`
	AvatarFrameIDs      []int32                    `json:"avatarFrameIDs"`
	NamecardIDs         []int32                    `json:"namecardIDs"`
	CommanderBGIDs      []int32                    `json:"commanderBGIDs"`
	FurnishingIDs       []int32                    `json:"furnishingIDs"`
	FurnitureSuitPieces map[int32][]int32          `json:"furnitureSuitPieces"`
}

type activityFullEmbeddedPayload struct {
	EventMetas              []ActivityFullEventMeta        `json:"eventMetas"`
	JigsawPuzzles           []JigsawPuzzleConfig           `json:"jigsawPuzzles"`
	JigsawPieces            []JigsawPieceConfig            `json:"jigsawPieces"`
	LevelGames              []LevelGameConfig              `json:"levelGames"`
	LevelGameSections       []LevelGameSectionConfig       `json:"levelGameSections"`
	ReasoningGroups         []ReasoningSandboxGroupConfig  `json:"reasoningGroups"`
	ReasoningBases          []ReasoningSandboxBaseConfig   `json:"reasoningBases"`
	ReasoningResults        []ReasoningDataConfig          `json:"reasoningResults"`
	ReasoningClues          []ReasoningClueConfig          `json:"reasoningClues"`
	EventPointRanks         []EventPointRankConfig         `json:"eventPointRanks"`
	EventPointRankGroups    []EventPointRankGroupConfig    `json:"eventPointRankGroups"`
	ReturnEvents            []ReturnEventConfig            `json:"returnEvents"`
	ReturnRewardDisplays    []ReturnRewardDisplayConfig    `json:"returnRewardDisplays"`
	ReturnSignIns           []ReturnSignInConfig           `json:"returnSignIns"`
	ReturnTaskGroups        []ReturnTaskGroupConfig        `json:"returnTaskGroups"`
	ServerBossGroups        []ServerBossGroupConfig        `json:"serverBossGroups"`
	ServerBossBattles       []ServerBossBattleConfig       `json:"serverBossBattles"`
	ServerBossBattleRewards []ServerBossBattleRewardConfig `json:"serverBossBattleRewards"`
	ServerBossModes         []ServerBossModeConfig         `json:"serverBossModes"`
	ServerBossStepEvents    []ServerBossStepEventConfig    `json:"serverBossStepEvents"`
	PromotionCumGears       []PromotionCumGearConfig       `json:"promotionCumGears"`
	MonthCards              []MonthCardConfig              `json:"monthCards"`
	EventPassTasks          []EventPassTaskConfig          `json:"eventPassTasks"`
	EventSections           []EventSectionConfig           `json:"eventSections"`
	EventUnchainedSections  []EventUnchainedSectionConfig  `json:"eventUnchainedSections"`
	EventSpires             []EventSpireConfig             `json:"eventSpires"`
	EventFashionChapters    []EventFashionChapterConfig    `json:"eventFashionChapters"`
	EventGoodsIDs           []int32                        `json:"eventGoodsIDs"`
}

type handbookFavorVoicePayload struct {
	ByEntityID map[int32]FavorVoiceGroupSet `json:"byEntityID"`
	GroupIDs   []int32                      `json:"groupIDs"`
}

type mothershipSupportPayload struct {
	ConditionData             []ConditionConfig       `json:"conditionData"`
	ExpeditionSkill           []ExpeditionSkillConfig `json:"expeditionSkill"`
	FurnishingData            []FurnishingConfig      `json:"furnishingData"`
	HomeBubbleData            []HomeBubbleConfig      `json:"homeBubbleData"`
	HomeDoorData              []HomeDoorConfig        `json:"homeDoorData"`
	HomeRoleAniData           []HomeRoleAniConfig     `json:"homeRoleAniData"`
	HomeRoleAniShowIDToID     map[int32]int32         `json:"homeRoleAniShowIDToID"`
	RogueSupportAGData        []RogueSupportAGConfig  `json:"rogueSupportAGData"`
	RogueSupportBySupportToID map[int32]int32         `json:"rogueSupportBySupportToID"`
	RogueSkillGroup           []RogueSkillGroupConfig `json:"rogueSkillGroup"`
	ArmorGirlMeta             []ArmorGirlMetaConfig   `json:"armorGirlMeta"`
}

type shopFashionPayload struct {
	FashionData             []FashionDataEntry      `json:"fashionData"`
	FashionConnectOwner     map[int32]int32         `json:"fashionConnectOwner"`
	FashionConnectCanonical map[int32]int32         `json:"fashionConnectCanonical"`
	DefaultFashionByBelong  map[int32]int32         `json:"defaultFashionByBelong"`
	ShowAgMax               []ShowAgMaxEntry        `json:"showAgMax"`
	PaymentData             []PaymentDataEntry      `json:"paymentData"`
	MonthCardData           []MonthCardDataEntry    `json:"monthCardData"`
	CurrencyExchange        []CurrencyExchangeEntry `json:"currencyExchange"`
	ItemExchangeData        []ItemExchangeDataEntry `json:"itemExchangeData"`
	RandomStoreTip          []RandomStoreTipEntry   `json:"randomStoreTip"`
}

type storyDropPayload struct {
	ChapterChest        []ChapterChestEntry    `json:"chapterChest"`
	ChapterData         []ChapterDataEntry     `json:"chapterData"`
	SectionToChapter    map[int32]int32        `json:"sectionToChapter"`
	ChapterSectionOrder map[int32][]int32      `json:"chapterSectionOrder"`
	AgStory             []AgStoryEntry         `json:"agStory"`
	DarkAreaLua         []DarkAreaLuaEntry     `json:"darkAreaLua"`
	SpireLua            []SpireLuaEntry        `json:"spireLua"`
	SectionSkip         []SectionSkipEntry     `json:"sectionSkip"`
	LuaItemCost         []LuaItemCostEntry     `json:"luaItemCost"`
	HandbookCGEvent     []HandbookCGEventEntry `json:"handbookCGEvent"`
}

type systemsFullPayload struct {
	FunctionOpenRows         []FunctionOpenConfig        `json:"functionOpenRows"`
	GuildGvgSeasonRows       []GuildGvgSeasonEntry       `json:"guildGvgSeasonRows"`
	GuildGvgRoundRows        []GuildGvgRoundEntry        `json:"guildGvgRoundRows"`
	GuildGvgFactionRows      []GuildGvgFactionEntry      `json:"guildGvgFactionRows"`
	GuildGvgGradeRewardRows  []GuildGvgGradeRewardEntry  `json:"guildGvgGradeRewardRows"`
	GuildTaskRows            []GuildTaskEntry            `json:"guildTaskRows"`
	GuildSupportRows         []GuildSupportEntry         `json:"guildSupportRows"`
	GuildSigninMilestoneRows []GuildSigninMilestoneEntry `json:"guildSigninMilestoneRows"`
	GuildIconIDRows          []int32                     `json:"guildIconIDRows"`
	GuildIconFrameIDRows     []int32                     `json:"guildIconFrameIDRows"`
	GuildBuffRows            []GuildBuffEntry            `json:"guildBuffRows"`
	GuildBossMetaRows        []GuildBossMetaEntry        `json:"guildBossMetaRows"`
	GuildBossRankRows        []GuildBossRankEntry        `json:"guildBossRankRows"`
	GuildBossSectionRows     []GuildBossSectionEntry     `json:"guildBossSectionRows"`
	GuildBossTaskRows        []GuildBossTaskEntry        `json:"guildBossTaskRows"`
	RogueCodexRewardRows     []RogueCodexRewardEntry     `json:"rogueCodexRewardRows"`
	RogueConfigValues        map[string][]int32          `json:"rogueConfigValues"`
	AgResetRows              []AgResetEntry              `json:"agResetRows"`
	QuickEquipPreinstallRows []QuickEquipPreinstallEntry `json:"quickEquipPreinstallRows"`
	StepGachaContentRows     []StepGachaContentEntry     `json:"stepGachaContentRows"`
	ArenaMatchRuleRows       []ArenaMatchRuleEntry       `json:"arenaMatchRuleRows"`
	ArenaListRewardRows      []ArenaListRewardEntry      `json:"arenaListRewardRows"`
	ArenaSeasonPointRows     []ArenaSeasonPointEntry     `json:"arenaSeasonPointRows"`
	ArenaSeasonRewardRows    []ArenaSeasonRewardEntry    `json:"arenaSeasonRewardRows"`
	RealtimeArenaGradeRows   []RealtimeArenaGradeEntry   `json:"realtimeArenaGradeRows"`
	RealtimeArenaSettings    map[string][]int32          `json:"realtimeArenaSettings"`
}
