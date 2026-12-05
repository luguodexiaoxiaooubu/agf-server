// Code generated external loader for mothership_support_tables.
// Data is loaded at runtime from <configDir>/generated/mothership_support_tables.json(.gz).
package config

import "sync"

// ConditionConfig represents one row of ConditionData_Xls.lua.
type ConditionConfig struct {
	ID          int32
	Condition   string
	Params      []int32
	Description string
}

// ExpeditionSkillConfig represents one row of ExpeditionskillData_Xls.lua.
type ExpeditionSkillConfig struct {
	ID   int32
	Name string
}

// FurnishingConfig represents one row of FurnishingData_Xls.lua.
type FurnishingConfig struct {
	ID           int32
	Note         string
	Home         string
	Level        int32
	Position     int32
	ClassType    int32
	Icon         string
	Shape        string
	Comfort      int32
	BuffID       int32
	GoodsID      int32
	AgID         int32
	NextID       int32
	CurrencyType int32
	CurrencyNum  int32
	FunctionType []int32
	FunctionOpen []int32
}

// HomeBubbleConfig represents one row of HomebubbleData_Xls.lua.
type HomeBubbleConfig struct {
	ID             int32
	FormExpression string
}

// HomeDoorConfig represents one row of HomedoorData_Xls.lua.
type HomeDoorConfig struct {
	ID             int32
	Note           string
	AnimatorObj    string
	AnimTime       float32
	AnimatorParam  string
	InRoom         int32
	ConnectionRoom []int32
}

// HomeRoleAniConfig represents core metadata of HomeroleaniData_Xls.lua.
type HomeRoleAniConfig struct {
	ID          int32
	ShowID      int32
	Name        string
	MoveSpeed   float32
	MoveRoomCD  int32
	IdleAni     string
	MoveAni     string
	TouchAni    string
	SitAni      string
	EatAni      string
	DrinkAni    string
	ShowerInAni string
}

// RogueSupportAGConfig represents one row of RoguesupportagData_Xls.lua.
type RogueSupportAGConfig struct {
	ID               int32
	Group            int32
	BaseAg           int32
	SupportAgID      int32
	SkillGroup       int32
	UpgradeCondition int32
	SkillInfo        string
	LevelupInfo      string
	UpgradeID        []int32
	UpgradeSkill     []int32
	Unlock           int32
	UnlockChapter    int32
	UnlockClearTimes int32
	UnlockSupportNum int32
	CodexShow        int32
}

// RogueSkillGroupConfig represents one row of RogueskillgroupData_Xls.lua.
type RogueSkillGroupConfig struct {
	ID              int32
	Group           int32
	Icon            string
	ChangeAvailable int32
	Star            int32
	EventLink       int32
	GetCost         int32
	UpdateCost      int32
	ChangeCost      int32
	CodexShow       int32
}

// ArmorGirlMetaConfig holds ArmorgirlData_Xls metadata needed for Expedition conditions & identity checks.
type ArmorGirlMetaConfig struct {
	ID      int32
	Element int32
	Career  int32
	AgForce int32
	AgTeam  int32
	Rare    int32
	ShowAG  int32
	ExSkill []int32
}

var (
	conditionDataByID       map[int32]*ConditionConfig
	expeditionSkillByID     map[int32]*ExpeditionSkillConfig
	furnishingDataByID      map[int32]*FurnishingConfig
	homeBubbleDataByID      map[int32]*HomeBubbleConfig
	homeDoorDataByID        map[int32]*HomeDoorConfig
	homeRoleAniDataByID     map[int32]*HomeRoleAniConfig
	homeRoleAniByShowID     map[int32]*HomeRoleAniConfig
	rogueSupportAGByID      map[int32]*RogueSupportAGConfig
	rogueSupportAGBySupport map[int32]*RogueSupportAGConfig
	rogueSkillGroupByID     map[int32]*RogueSkillGroupConfig
	armorGirlMetaByID       map[int32]*ArmorGirlMetaConfig
)

var (
	mothershipSupportMu     sync.Mutex
	mothershipSupportLoaded bool
)

func loadMothershipSupportLocked() {
	var p mothershipSupportPayload
	LoadGeneratedTable("mothership_support_tables", &p)

	conditionDataByID = make(map[int32]*ConditionConfig, len(p.ConditionData))
	for i := range p.ConditionData {
		e := &p.ConditionData[i]
		conditionDataByID[e.ID] = e
	}
	expeditionSkillByID = make(map[int32]*ExpeditionSkillConfig, len(p.ExpeditionSkill))
	for i := range p.ExpeditionSkill {
		e := &p.ExpeditionSkill[i]
		expeditionSkillByID[e.ID] = e
	}
	furnishingDataByID = make(map[int32]*FurnishingConfig, len(p.FurnishingData))
	for i := range p.FurnishingData {
		e := &p.FurnishingData[i]
		furnishingDataByID[e.ID] = e
	}
	homeBubbleDataByID = make(map[int32]*HomeBubbleConfig, len(p.HomeBubbleData))
	for i := range p.HomeBubbleData {
		e := &p.HomeBubbleData[i]
		homeBubbleDataByID[e.ID] = e
	}
	homeDoorDataByID = make(map[int32]*HomeDoorConfig, len(p.HomeDoorData))
	for i := range p.HomeDoorData {
		e := &p.HomeDoorData[i]
		homeDoorDataByID[e.ID] = e
	}
	homeRoleAniDataByID = make(map[int32]*HomeRoleAniConfig, len(p.HomeRoleAniData))
	for i := range p.HomeRoleAniData {
		e := &p.HomeRoleAniData[i]
		homeRoleAniDataByID[e.ID] = e
	}
	homeRoleAniByShowID = make(map[int32]*HomeRoleAniConfig, len(p.HomeRoleAniShowIDToID))
	for showID, rowID := range p.HomeRoleAniShowIDToID {
		if row := homeRoleAniDataByID[rowID]; row != nil {
			homeRoleAniByShowID[showID] = row
		}
	}
	rogueSupportAGByID = make(map[int32]*RogueSupportAGConfig, len(p.RogueSupportAGData))
	for i := range p.RogueSupportAGData {
		e := &p.RogueSupportAGData[i]
		rogueSupportAGByID[e.ID] = e
	}
	rogueSupportAGBySupport = make(map[int32]*RogueSupportAGConfig, len(p.RogueSupportBySupportToID))
	for supID, rowID := range p.RogueSupportBySupportToID {
		if row := rogueSupportAGByID[rowID]; row != nil {
			rogueSupportAGBySupport[supID] = row
		}
	}
	rogueSkillGroupByID = make(map[int32]*RogueSkillGroupConfig, len(p.RogueSkillGroup))
	for i := range p.RogueSkillGroup {
		e := &p.RogueSkillGroup[i]
		rogueSkillGroupByID[e.ID] = e
	}
	armorGirlMetaByID = make(map[int32]*ArmorGirlMetaConfig, len(p.ArmorGirlMeta))
	for i := range p.ArmorGirlMeta {
		e := &p.ArmorGirlMeta[i]
		armorGirlMetaByID[e.ID] = e
	}
}

func ensureMothershipSupportLoaded() {
	mothershipSupportMu.Lock()
	defer mothershipSupportMu.Unlock()
	if mothershipSupportLoaded {
		return
	}
	loadMothershipSupportLocked()
	mothershipSupportLoaded = true
}

func reloadMothershipSupport() {
	mothershipSupportMu.Lock()
	defer mothershipSupportMu.Unlock()
	loadMothershipSupportLocked()
	mothershipSupportLoaded = true
}

// GetConditionConfig returns a ConditionData_Xls row by ID.
func GetConditionConfig(id int32) (*ConditionConfig, bool) {
	ensureMothershipSupportLoaded()
	v, ok := conditionDataByID[id]
	return v, ok
}

// GetExpeditionSkillConfig returns an ExpeditionskillData_Xls row by ID.
func GetExpeditionSkillConfig(id int32) (*ExpeditionSkillConfig, bool) {
	ensureMothershipSupportLoaded()
	v, ok := expeditionSkillByID[id]
	return v, ok
}

// GetFurnishingConfig returns a FurnishingData_Xls row by ID.
func GetFurnishingConfig(id int32) (*FurnishingConfig, bool) {
	ensureMothershipSupportLoaded()
	v, ok := furnishingDataByID[id]
	return v, ok
}

// GetHomeBubbleConfig returns a HomebubbleData_Xls row by ID.
func GetHomeBubbleConfig(id int32) (*HomeBubbleConfig, bool) {
	ensureMothershipSupportLoaded()
	v, ok := homeBubbleDataByID[id]
	return v, ok
}

// GetHomeDoorConfig returns a HomedoorData_Xls row by ID.
func GetHomeDoorConfig(id int32) (*HomeDoorConfig, bool) {
	ensureMothershipSupportLoaded()
	v, ok := homeDoorDataByID[id]
	return v, ok
}

// GetHomeRoleAniConfig returns a HomeroleaniData_Xls row by ID.
func GetHomeRoleAniConfig(id int32) (*HomeRoleAniConfig, bool) {
	ensureMothershipSupportLoaded()
	v, ok := homeRoleAniDataByID[id]
	return v, ok
}

// GetHomeRoleAniByShowID returns a HomeroleaniData_Xls row by showID.
func GetHomeRoleAniByShowID(showID int32) (*HomeRoleAniConfig, bool) {
	ensureMothershipSupportLoaded()
	v, ok := homeRoleAniByShowID[showID]
	return v, ok
}

// GetRogueSupportAGConfig returns a RoguesupportagData_Xls row by ID.
func GetRogueSupportAGConfig(id int32) (*RogueSupportAGConfig, bool) {
	ensureMothershipSupportLoaded()
	v, ok := rogueSupportAGByID[id]
	return v, ok
}

// GetRogueSupportAGBySupportID returns a RoguesupportagData_Xls row by supportAgId.
func GetRogueSupportAGBySupportID(supportAgID int32) (*RogueSupportAGConfig, bool) {
	ensureMothershipSupportLoaded()
	v, ok := rogueSupportAGBySupport[supportAgID]
	return v, ok
}

// AllRogueSupportAGConfigs returns all embedded RoguesupportagData_Xls rows keyed by ID.
func AllRogueSupportAGConfigs() map[int32]*RogueSupportAGConfig {
	ensureMothershipSupportLoaded()
	return rogueSupportAGByID
}

// GetRogueSkillGroupConfig returns a RogueskillgroupData_Xls row by ID.
func GetRogueSkillGroupConfig(id int32) (*RogueSkillGroupConfig, bool) {
	ensureMothershipSupportLoaded()
	v, ok := rogueSkillGroupByID[id]
	return v, ok
}

// GetArmorGirlMetaConfig returns an ArmorgirlData_Xls metadata row by ID.
func GetArmorGirlMetaConfig(id int32) (*ArmorGirlMetaConfig, bool) {
	ensureMothershipSupportLoaded()
	v, ok := armorGirlMetaByID[id]
	return v, ok
}

// CountsForMothershipSupportTables returns row counts of all 9 generated tables.
func CountsForMothershipSupportTables() map[string]int {
	ensureMothershipSupportLoaded()
	return map[string]int{
		"ConditionData":      len(conditionDataByID),
		"ExpeditionSkill":    len(expeditionSkillByID),
		"FurnishingData":     len(furnishingDataByID),
		"HomeBubbleData":     len(homeBubbleDataByID),
		"HomeDoorData":       len(homeDoorDataByID),
		"HomeRoleAniData":    len(homeRoleAniDataByID),
		"RogueSupportAGData": len(rogueSupportAGByID),
		"RogueSkillGroup":    len(rogueSkillGroupByID),
		"ArmorGirlMeta":      len(armorGirlMetaByID),
	}
}
