// Code generated external loader for systems_full_tables.
// Data is loaded at runtime from <configDir>/generated/systems_full_tables.json(.gz).
package config

import "sync"

type SystemRewardEntry struct {
	ItemID int32
	Count  int32
}

type GuildGvgSeasonEntry struct {
	ID               int32
	SeasonName       string
	SeasonStartTime  int64
	SeasonEndTime    int64
	PrepareStartTime int64
	PrepareEndTime   int64
	RankRewardIsOpen int32
	LastSeasonID     int32
	NextSeasonID     int32
	SeasonReward     int32
	MapScene         int32
	GvgSeasonBattle  int32
}

type GuildGvgRoundEntry struct {
	ID         int32
	SeasonID   int32
	SeasonName string
	StartTime  int64
	EndTime    int64
	LastRound  int32
	NextRound  int32
}

type GuildGvgFactionEntry struct {
	ID   int32
	Name string
}

type GuildGvgGradeRewardEntry struct {
	ID            int32
	GradeNum      int32
	GradePoint    int32
	GradeRank     int32
	GvgWinReward  int32
	GvgWinNum     int32
	GvgLoseReward int32
	GvgLoseNum    int32
	AtkWinReward  int32
	AtkWinNum     int32
	AtkDrawReward int32
	AtkDrawNum    int32
	AtkNumReward1 int32
	AtkNumCount1  int32
	AtkNumReward2 int32
	AtkNumCount2  int32
	AtkNumReward3 int32
	AtkNumCount3  int32
}

type GuildTaskEntry struct {
	ID                 int32
	FunType            int32
	Parameter          []int32
	Rewards            []SystemRewardEntry
	PlayerContribution int32
	GuildContribution  int32
	GuildExp           int32
	Fresh              int32
}

type GuildSupportEntry struct {
	ID                 int32
	Item               int32
	MaxNum             int32
	SupNum             int32
	SupReward          []SystemRewardEntry
	PlayerContribution int32
	GuildContribution  int32
	GuildExp           int32
}

type GuildSigninMilestoneEntry struct {
	ID                 int32
	SigninNum          int32
	Rewards            []SystemRewardEntry
	PlayerContribution int32
	GuildContribution  int32
	GuildExp           int32
}

type GuildBuffEntry struct {
	ID    int32
	Type  int32
	Val   int32
	Time  int32
	Limit int32
}

type GuildBossMetaEntry struct {
	ID            int32
	Element       int32
	BossTime      int64
	Rewards       []SystemRewardEntry
	ServerRewards []int32
}

type GuildBossRankEntry struct {
	ID            int32
	RankWord      string
	RankPoint     int64
	RankReward    int32
	RankRewardNum int32
}

type GuildBossSectionEntry struct {
	ID                 int32
	ActivityID         int32
	Difficulty         int32
	Power              int32
	RequiredGuildLevel int32
	UnlockBossID       int32
	BossGroupID        int32
	FirstRewardID      []int32
	OrdinaryRewardID   []int32
}

type GuildBossTaskEntry struct {
	ID         int32
	ActivityID int32
	FunType    int32
	Parameter  []int32
	Rewards    []SystemRewardEntry
}

type RogueCodexRewardEntry struct {
	ID        int32
	CodexType int32
	StarCnt   int32
	RewardID  int32
}

type AgResetEntry struct {
	ID         int32
	AgID       int32
	StartTime  int64
	EndTime    int64
	Level      int32
	CatBall    []int32
	CatBallExp []int32
}

type QuickEquipPreinstallEntry struct {
	ID              int32
	Note            string
	SuitID          []int32
	MainProp4       []string
	MainProp5       []string
	MainProp6       []string
	PropInclination int32
}

type StepGachaContentEntry struct {
	ID              int32
	NextID          int32
	StepGroup       int32
	DrawCountNeeded int32
	StepBonusReward int32
	RewardItemID    int32
	RewardCount     int32
}

type ArenaMatchRuleEntry struct {
	ID           int32
	UpIntegral   int32
	AttWinScore  int32
	AttWinCoin   int32
	AttLoseScore int32
	AttLoseCoin  int32
}

type ArenaListRewardEntry struct {
	ID         int32
	JJCList    int32
	ListReward int32
	KeyID      int32
	KeyCount   int32
}

type ArenaSeasonPointEntry struct {
	ID          int32
	PointReward int32
	MinRank     int32
	MaxRank     int32
}

type ArenaSeasonRewardEntry struct {
	ID                int32
	SeasonRewardGroup int32
	SeasonRank        int32
	SeasonReward      int32
	ShowRewards       []SystemRewardEntry
}

type RealtimeArenaGradeEntry struct {
	ID                int32
	GradeName         string
	GradeUpPoint      int32
	GradeUpRank       int32
	PointWin          int32
	PointLose         int32
	PointDraw         int32
	PointAutoLoseTime int32
	PointAutoLoseRate int32
}

var (
	systemsFullMu            sync.Mutex
	systemsFullLoaded        bool
	systemsFunctionOpenRows  []FunctionOpenConfig
	guildGvgSeasonRows       []GuildGvgSeasonEntry
	guildGvgRoundRows        []GuildGvgRoundEntry
	guildGvgFactionRows      []GuildGvgFactionEntry
	guildGvgGradeRewardRows  []GuildGvgGradeRewardEntry
	guildTaskRows            []GuildTaskEntry
	guildSupportRows         []GuildSupportEntry
	guildSigninMilestoneRows []GuildSigninMilestoneEntry
	guildIconIDRows          []int32
	guildIconFrameIDRows     []int32
	guildBuffRows            []GuildBuffEntry
	guildBossMetaRows        []GuildBossMetaEntry
	guildBossRankRows        []GuildBossRankEntry
	guildBossSectionRows     []GuildBossSectionEntry
	guildBossTaskRows        []GuildBossTaskEntry
	rogueCodexRewardRows     []RogueCodexRewardEntry
	rogueConfigValues        map[string][]int32
	agResetRows              []AgResetEntry
	quickEquipPreinstallRows []QuickEquipPreinstallEntry
	stepGachaContentRows     []StepGachaContentEntry
	arenaMatchRuleRows       []ArenaMatchRuleEntry
	arenaListRewardRows      []ArenaListRewardEntry
	arenaSeasonPointRows     []ArenaSeasonPointEntry
	arenaSeasonRewardRows    []ArenaSeasonRewardEntry
	realtimeArenaGradeRows   []RealtimeArenaGradeEntry
	realtimeArenaSettings    map[string][]int32
)

var (
	guildGvgSeasonByID     map[int32]GuildGvgSeasonEntry
	guildGvgRoundByID      map[int32]GuildGvgRoundEntry
	guildGvgRoundsBySeason map[int32][]GuildGvgRoundEntry
	guildGvgFactionByID    map[int32]GuildGvgFactionEntry
	guildTaskByID          map[int32]GuildTaskEntry
	guildSupportByID       map[int32]GuildSupportEntry
	guildIconValid         map[int32]bool
	guildIconFrameValid    map[int32]bool
	guildBossMetaByID      map[int32]GuildBossMetaEntry
	guildBossSectionByID   map[int32]GuildBossSectionEntry
	guildBossTaskByID      map[int32]GuildBossTaskEntry
	rogueCodexByID         map[int32]RogueCodexRewardEntry
	agResetByAgID          map[int32]AgResetEntry
	quickPreinstallByID    map[int32]QuickEquipPreinstallEntry
	stepGachaContentByID   map[int32]StepGachaContentEntry
	stepGachaByGroup       map[int32][]StepGachaContentEntry
	rtaGradeByID           map[int32]RealtimeArenaGradeEntry
)

func loadSystemsFullLocked() {
	var p systemsFullPayload
	LoadGeneratedTable("systems_full_tables", &p)
	systemsFunctionOpenRows = p.FunctionOpenRows
	guildGvgSeasonRows = p.GuildGvgSeasonRows
	guildGvgRoundRows = p.GuildGvgRoundRows
	guildGvgFactionRows = p.GuildGvgFactionRows
	guildGvgGradeRewardRows = p.GuildGvgGradeRewardRows
	guildTaskRows = p.GuildTaskRows
	guildSupportRows = p.GuildSupportRows
	guildSigninMilestoneRows = p.GuildSigninMilestoneRows
	guildIconIDRows = p.GuildIconIDRows
	guildIconFrameIDRows = p.GuildIconFrameIDRows
	guildBuffRows = p.GuildBuffRows
	guildBossMetaRows = p.GuildBossMetaRows
	guildBossRankRows = p.GuildBossRankRows
	guildBossSectionRows = p.GuildBossSectionRows
	guildBossTaskRows = p.GuildBossTaskRows
	rogueCodexRewardRows = p.RogueCodexRewardRows
	rogueConfigValues = p.RogueConfigValues
	if rogueConfigValues == nil {
		rogueConfigValues = map[string][]int32{}
	}
	agResetRows = p.AgResetRows
	quickEquipPreinstallRows = p.QuickEquipPreinstallRows
	stepGachaContentRows = p.StepGachaContentRows
	arenaMatchRuleRows = p.ArenaMatchRuleRows
	arenaListRewardRows = p.ArenaListRewardRows
	arenaSeasonPointRows = p.ArenaSeasonPointRows
	arenaSeasonRewardRows = p.ArenaSeasonRewardRows
	realtimeArenaGradeRows = p.RealtimeArenaGradeRows
	realtimeArenaSettings = p.RealtimeArenaSettings
	if realtimeArenaSettings == nil {
		realtimeArenaSettings = map[string][]int32{}
	}
	guildGvgSeasonByID = make(map[int32]GuildGvgSeasonEntry, len(guildGvgSeasonRows))
	for _, r := range guildGvgSeasonRows {
		guildGvgSeasonByID[r.ID] = r
	}
	guildGvgRoundByID = make(map[int32]GuildGvgRoundEntry, len(guildGvgRoundRows))
	guildGvgRoundsBySeason = make(map[int32][]GuildGvgRoundEntry)
	for _, r := range guildGvgRoundRows {
		guildGvgRoundByID[r.ID] = r
		guildGvgRoundsBySeason[r.SeasonID] = append(guildGvgRoundsBySeason[r.SeasonID], r)
	}
	guildGvgFactionByID = make(map[int32]GuildGvgFactionEntry, len(guildGvgFactionRows))
	for _, r := range guildGvgFactionRows {
		guildGvgFactionByID[r.ID] = r
	}
	guildTaskByID = make(map[int32]GuildTaskEntry, len(guildTaskRows))
	for _, r := range guildTaskRows {
		guildTaskByID[r.ID] = r
	}
	guildSupportByID = make(map[int32]GuildSupportEntry, len(guildSupportRows))
	for _, r := range guildSupportRows {
		guildSupportByID[r.ID] = r
	}
	guildIconValid = make(map[int32]bool, len(guildIconIDRows))
	for _, id := range guildIconIDRows {
		guildIconValid[id] = true
	}
	guildIconFrameValid = make(map[int32]bool, len(guildIconFrameIDRows))
	for _, id := range guildIconFrameIDRows {
		guildIconFrameValid[id] = true
	}
	guildBossMetaByID = make(map[int32]GuildBossMetaEntry, len(guildBossMetaRows))
	for _, r := range guildBossMetaRows {
		guildBossMetaByID[r.ID] = r
	}
	guildBossSectionByID = make(map[int32]GuildBossSectionEntry, len(guildBossSectionRows))
	for _, r := range guildBossSectionRows {
		guildBossSectionByID[r.ID] = r
	}
	guildBossTaskByID = make(map[int32]GuildBossTaskEntry, len(guildBossTaskRows))
	for _, r := range guildBossTaskRows {
		guildBossTaskByID[r.ID] = r
	}
	rogueCodexByID = make(map[int32]RogueCodexRewardEntry, len(rogueCodexRewardRows))
	for _, r := range rogueCodexRewardRows {
		rogueCodexByID[r.ID] = r
	}
	agResetByAgID = make(map[int32]AgResetEntry, len(agResetRows))
	for _, r := range agResetRows {
		agResetByAgID[r.AgID] = r
	}
	quickPreinstallByID = make(map[int32]QuickEquipPreinstallEntry, len(quickEquipPreinstallRows))
	for _, r := range quickEquipPreinstallRows {
		quickPreinstallByID[r.ID] = r
	}
	stepGachaContentByID = make(map[int32]StepGachaContentEntry, len(stepGachaContentRows))
	stepGachaByGroup = make(map[int32][]StepGachaContentEntry)
	for _, r := range stepGachaContentRows {
		stepGachaContentByID[r.ID] = r
		stepGachaByGroup[r.StepGroup] = append(stepGachaByGroup[r.StepGroup], r)
	}
	rtaGradeByID = make(map[int32]RealtimeArenaGradeEntry, len(realtimeArenaGradeRows))
	for _, r := range realtimeArenaGradeRows {
		rtaGradeByID[r.ID] = r
	}
}

func ensureSystemsFullLoaded() {
	systemsFullMu.Lock()
	defer systemsFullMu.Unlock()
	if systemsFullLoaded {
		return
	}
	loadSystemsFullLocked()
	systemsFullLoaded = true
}

func reloadSystemsFull() {
	systemsFullMu.Lock()
	defer systemsFullMu.Unlock()
	loadSystemsFullLocked()
	systemsFullLoaded = true
}

func SystemsFunctionOpenRows() []*FunctionOpenConfig {
	ensureSystemsFullLoaded()
	out := make([]*FunctionOpenConfig, len(systemsFunctionOpenRows))
	for i := range systemsFunctionOpenRows {
		row := systemsFunctionOpenRows[i]
		out[i] = &row
	}
	return out
}

func AllGuildGvgSeasons() []GuildGvgSeasonEntry {
	ensureSystemsFullLoaded()
	return guildGvgSeasonRows
}
func GetGuildGvgSeason(id int32) (GuildGvgSeasonEntry, bool) {
	ensureSystemsFullLoaded()
	v, ok := guildGvgSeasonByID[id]
	return v, ok
}
func GetGuildGvgRoundsBySeason(seasonID int32) []GuildGvgRoundEntry {
	ensureSystemsFullLoaded()
	return guildGvgRoundsBySeason[seasonID]
}
func GetGuildGvgRound(id int32) (GuildGvgRoundEntry, bool) {
	ensureSystemsFullLoaded()
	v, ok := guildGvgRoundByID[id]
	return v, ok
}
func IsValidGuildGvgFaction(id int32) bool {
	ensureSystemsFullLoaded()
	_, ok := guildGvgFactionByID[id]
	return ok
}
func AllGuildGvgGradeRewards() []GuildGvgGradeRewardEntry {
	ensureSystemsFullLoaded()
	return guildGvgGradeRewardRows
}

func AllGuildTasks() []GuildTaskEntry {
	ensureSystemsFullLoaded()
	return guildTaskRows
}
func GetGuildTask(id int32) (GuildTaskEntry, bool) {
	ensureSystemsFullLoaded()
	v, ok := guildTaskByID[id]
	return v, ok
}
func AllGuildSupports() []GuildSupportEntry {
	ensureSystemsFullLoaded()
	return guildSupportRows
}
func GetGuildSupport(id int32) (GuildSupportEntry, bool) {
	ensureSystemsFullLoaded()
	v, ok := guildSupportByID[id]
	return v, ok
}
func AllGuildSigninMilestones() []GuildSigninMilestoneEntry {
	ensureSystemsFullLoaded()
	return guildSigninMilestoneRows
}
func IsValidGuildIcon(id int32) bool {
	ensureSystemsFullLoaded()
	return guildIconValid[id]
}
func IsValidGuildIconFrame(id int32) bool {
	ensureSystemsFullLoaded()
	return guildIconFrameValid[id]
}
func AllGuildIcons() []int32 {
	ensureSystemsFullLoaded()
	return guildIconIDRows
}
func AllGuildIconFrames() []int32 {
	ensureSystemsFullLoaded()
	return guildIconFrameIDRows
}
func AllGuildBuffs() []GuildBuffEntry {
	ensureSystemsFullLoaded()
	return guildBuffRows
}

func GetGuildBossMeta(id int32) (GuildBossMetaEntry, bool) {
	ensureSystemsFullLoaded()
	v, ok := guildBossMetaByID[id]
	return v, ok
}
func AllGuildBossRanks() []GuildBossRankEntry {
	ensureSystemsFullLoaded()
	return guildBossRankRows
}
func GetGuildBossSection(id int32) (GuildBossSectionEntry, bool) {
	ensureSystemsFullLoaded()
	v, ok := guildBossSectionByID[id]
	return v, ok
}
func AllGuildBossSectionsByActivity(activityID int32) []GuildBossSectionEntry {
	ensureSystemsFullLoaded()
	var out []GuildBossSectionEntry
	for _, r := range guildBossSectionRows {
		if r.ActivityID == activityID {
			out = append(out, r)
		}
	}
	return out
}
func GetGuildBossTask(id int32) (GuildBossTaskEntry, bool) {
	ensureSystemsFullLoaded()
	v, ok := guildBossTaskByID[id]
	return v, ok
}
func AllGuildBossTasksByActivity(activityID int32) []GuildBossTaskEntry {
	ensureSystemsFullLoaded()
	var out []GuildBossTaskEntry
	for _, r := range guildBossTaskRows {
		if r.ActivityID == activityID {
			out = append(out, r)
		}
	}
	return out
}

func GetRogueCodexReward(id int32) (RogueCodexRewardEntry, bool) {
	ensureSystemsFullLoaded()
	v, ok := rogueCodexByID[id]
	return v, ok
}
func AllRogueCodexRewards() []RogueCodexRewardEntry {
	ensureSystemsFullLoaded()
	return rogueCodexRewardRows
}
func GetRogueConfigInt(name string, defVal int32) int32 {
	ensureSystemsFullLoaded()
	vals := rogueConfigValues[name]
	if len(vals) == 0 {
		return defVal
	}
	return vals[0]
}

func GetAgResetConfig(agID int32) (AgResetEntry, bool) {
	ensureSystemsFullLoaded()
	v, ok := agResetByAgID[agID]
	return v, ok
}
func AllAgResetConfigs() []AgResetEntry {
	ensureSystemsFullLoaded()
	return agResetRows
}

func GetQuickEquipPreinstall(id int32) (QuickEquipPreinstallEntry, bool) {
	ensureSystemsFullLoaded()
	v, ok := quickPreinstallByID[id]
	return v, ok
}
func AllQuickEquipPreinstalls() []QuickEquipPreinstallEntry {
	ensureSystemsFullLoaded()
	return quickEquipPreinstallRows
}

func GetStepGachaContent(id int32) (StepGachaContentEntry, bool) {
	ensureSystemsFullLoaded()
	v, ok := stepGachaContentByID[id]
	return v, ok
}
func GetStepGachaGroupRows(stepGroup int32) []StepGachaContentEntry {
	ensureSystemsFullLoaded()
	return stepGachaByGroup[stepGroup]
}

func AllArenaListRewards() []ArenaListRewardEntry {
	ensureSystemsFullLoaded()
	return arenaListRewardRows
}
func AllArenaMatchRules() []ArenaMatchRuleEntry {
	ensureSystemsFullLoaded()
	return arenaMatchRuleRows
}
func ArenaMatchRuleForScore(score int32) ArenaMatchRuleEntry {
	ensureSystemsFullLoaded()
	if len(arenaMatchRuleRows) == 0 {
		return ArenaMatchRuleEntry{}
	}
	best := arenaMatchRuleRows[len(arenaMatchRuleRows)-1]
	for _, r := range arenaMatchRuleRows {
		if score >= r.UpIntegral && (r.UpIntegral >= best.UpIntegral || best.UpIntegral > score) {
			best = r
		}
	}
	return best
}
func AllArenaSeasonPoints() []ArenaSeasonPointEntry {
	ensureSystemsFullLoaded()
	return arenaSeasonPointRows
}
func AllArenaSeasonRewards() []ArenaSeasonRewardEntry {
	ensureSystemsFullLoaded()
	return arenaSeasonRewardRows
}
func GetRealtimeArenaGrade(id int32) (RealtimeArenaGradeEntry, bool) {
	ensureSystemsFullLoaded()
	v, ok := rtaGradeByID[id]
	return v, ok
}
func AllRealtimeArenaGrades() []RealtimeArenaGradeEntry {
	ensureSystemsFullLoaded()
	return realtimeArenaGradeRows
}
func GetRealtimeArenaSetting(name string) []int32 {
	ensureSystemsFullLoaded()
	return realtimeArenaSettings[name]
}

// ConfigManager method wrappers so callers holding *ConfigManager can access system tables directly.
func (c *ConfigManager) GetRogueCodexReward(id int32) (RogueCodexRewardEntry, bool) {
	return GetRogueCodexReward(id)
}
func (c *ConfigManager) GetStepGachaGroupRows(stepGroup int32) []StepGachaContentEntry {
	return GetStepGachaGroupRows(stepGroup)
}
func (c *ConfigManager) GetAgResetConfig(agID int32) (AgResetEntry, bool) {
	return GetAgResetConfig(agID)
}
