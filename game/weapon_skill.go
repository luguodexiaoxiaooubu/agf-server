package game

import (
	"log"
	"sync"

	"server/combat"
	"server/config"
	"server/model"
)

// 专属武装装配（t62）：拥有状态 -> 等级链 -> 技能版本替换 + 面板属性注入。
//
// 真源：ExclusiveweaponData_Xls（id->agId/levelLink）与
// ExclusiveweaponlevellinkData_Xls（levelId->等级/属性/skillChange[before,after]）。
// 等阶规则（t41/t61）：等级行 level 1/10/20/30 对应 tier 0/1/2/3；
// 当前 tier = 「level<=当前等级的最后一行非空 skillChange」。
//
// fail-closed 纪律：配置缺行、AG 不匹配、版本技能不可解析时返回无效结果
// （nil/skip），调用方保持原生技能与原生面板，绝不猜值。

// weaponStaticKey / weaponStaticEntry 缓存同一 ConfigManager 下不可变专武元数据。
// 面板换算口径（与客户端 ExclusiveWeaponManager 的面板叠加同构）：
//   - hp/atk/def/spd/crit/cMul/acc 等固定枚举：绝对值直接相加；
//   - atkVary/defVary/hpVary/spdVary：千分比（走 varyOf 乘区）；
//   - e1atk/e2atk/e3atk/e1def/e2def/e3def：AG_ATTR 无对应枚举（与
//     config.buffSeverPropEnums 的显式不映射纪律一致），跳过并记日志；
//   - 零值/空键跳过。
type weaponStaticKey struct {
	cfg      *config.ConfigManager
	weaponID int32
	levelID  int32
}

type weaponStaticEntry struct {
	wcfg       *config.ExclusiveWeaponConfig
	curRow     *config.ExclusiveWeaponLevelRow
	valid      bool
	tier       int
	afterOv    int32
	skillPos   int32
	panelPairs [3]config.PropValue
	panelCount int
}

var weaponStaticCache sync.Map // weaponStaticKey -> *weaponStaticEntry

// lookupWeaponStatic 缓存同一 ConfigManager 下不可变专武等级链与面板加成，
// 避免每只战姬重复扫描等级链、重复 json.Unmarshal(skillChange) 与重复解析 SkillForOverview。
func lookupWeaponStatic(tableID int32, w *model.ArmorGirlWeapon) (*weaponStaticEntry, bool) {
	if w == nil {
		return nil, false
	}
	cfgMgr := config.GetConfigManager()
	if cfgMgr == nil {
		return nil, false
	}
	wcfg, ok := cfgMgr.GetExclusiveWeapon(w.WeaponID)
	if !ok || wcfg == nil {
		log.Printf("[WEAPON] 未知专武 id=%d（agGUID=%d tableID=%d）：跳过装配", w.WeaponID, w.ID, tableID)
		return nil, false
	}
	// AG 匹配：专武只能装配到配置绑定的战姬（ExclusiveweaponData.agId）。
	if wcfg.AgID != tableID {
		log.Printf("[WEAPON] 专武 id=%d 绑定 agId=%d，与战姬 tableID=%d 不匹配：跳过装配", w.WeaponID, wcfg.AgID, tableID)
		return nil, false
	}
	curRow, ok := cfgMgr.GetExclusiveWeaponLevel(w.LevelID)
	if !ok || curRow == nil || curRow.ID/1000 != w.WeaponID {
		log.Printf("[WEAPON] 专武 id=%d 等级链缺当前行 levelId=%d：跳过装配", w.WeaponID, w.LevelID)
		return nil, false
	}

	key := weaponStaticKey{cfg: cfgMgr, weaponID: w.WeaponID, levelID: w.LevelID}
	if v, ok := weaponStaticCache.Load(key); ok {
		if entry, ok := v.(*weaponStaticEntry); ok && entry.wcfg == wcfg && entry.curRow == curRow {
			if !entry.valid {
				return nil, false
			}
			return entry, true
		}
	}

	entry := computeWeaponStaticEntry(cfgMgr, w.WeaponID, w.LevelID, wcfg, curRow)
	if cfgMgr.IsLoaded() {
		weaponStaticCache.Store(key, entry)
	}
	if !entry.valid {
		return nil, false
	}
	return entry, true
}

func computeWeaponStaticEntry(
	cfgMgr *config.ConfigManager,
	weaponID, levelID int32,
	wcfg *config.ExclusiveWeaponConfig,
	curRow *config.ExclusiveWeaponLevelRow,
) *weaponStaticEntry {
	entry := &weaponStaticEntry{
		wcfg:   wcfg,
		curRow: curRow,
	}
	curLevel := curRow.Level
	// 等阶走查：从当前等级向下找最后一行非空 skillChange。
	found := false
	tier := 0
	after := int32(0)
	for lv := curLevel; lv >= 1; lv-- {
		row, ok := cfgMgr.GetExclusiveWeaponLevel(weaponID*1000 + lv)
		if !ok || row == nil {
			continue
		}
		aft, ok := config.WeaponLevelAfter(row)
		if !ok {
			continue
		}
		t := config.WeaponTierOfLevel(row.Level)
		if t < 0 {
			log.Printf("[WEAPON] 专武 id=%d 等级行 %d 非常规 milestone：跳过装配", weaponID, row.ID)
			return entry
		}
		tier, after, found = t, aft, true
		break
	}
	if !found || after <= 0 {
		log.Printf("[WEAPON] 专武 id=%d levelId=%d 无有效技能替换：跳过装配", weaponID, levelID)
		return entry
	}
	// 版本技能必须可解析（取其 skillPos 定位替换槽位）。
	verSkill := combat.SkillForOverview(after, 1)
	if verSkill == nil || verSkill.SkillPos <= 0 {
		log.Printf("[WEAPON] 专武 id=%d 版本技能 %d 不可解析：跳过装配", weaponID, after)
		return entry
	}
	entry.valid = true
	entry.tier = tier
	entry.afterOv = after
	entry.skillPos = verSkill.SkillPos
	addProp := func(key string, val int32) {
		if key == "" || val == 0 {
			return
		}
		enum, ok := weaponPropEnum(key)
		if !ok {
			log.Printf("[WEAPON] 等级行 %d 属性键 %s 无 AG_ATTR 映射：跳过", curRow.ID, key)
			return
		}
		for i := 0; i < entry.panelCount; i++ {
			if entry.panelPairs[i].PropEnum == enum {
				entry.panelPairs[i].Value += val
				return
			}
		}
		if entry.panelCount < len(entry.panelPairs) {
			entry.panelPairs[entry.panelCount] = config.PropValue{PropEnum: enum, Value: val}
			entry.panelCount++
		}
	}
	addProp(curRow.Main1, curRow.MainNum1)
	addProp(curRow.Main2, curRow.MainNum2)
	addProp(curRow.Extra, curRow.ExtraNum)
	return entry
}

// weaponPropEnum 把专武属性键映射到 AG_ATTR 枚举
// （server/game/ag_attr.go:32-48，与客户端 CONST.AG_ATTR 同值）。
func weaponPropEnum(key string) (int32, bool) {
	switch key {
	case "atk":
		return agAttrAtk, true
	case "def":
		return agAttrDef, true
	case "hp":
		return agAttrHP, true
	case "spd":
		return agAttrSpd, true
	case "crit":
		return agAttrCrit, true
	case "cMul":
		return agAttrCmul, true
	case "acc":
		return agAttrAcc, true
	case "res":
		return agAttrRes, true
	case "append":
		return agAttrAppend, true
	case "counter":
		return agAttrCounter, true
	case "atkVary":
		return agAttrAtkVary, true
	case "defVary":
		return agAttrDefVary, true
	case "hpVary":
		return agAttrHPVary, true
	case "spdVary":
		return agAttrSpdVary, true
	default:
		return 0, false
	}
}

// WeaponSkillVersion 返回该战姬应替换的技能版本（skillPos -> 版本 overviewID）。
// 无有效专武返回 nil（调用方保持原生技能）。
func WeaponSkillVersion(tableID int32, w *model.ArmorGirlWeapon) map[int32]int32 {
	entry, ok := lookupWeaponStatic(tableID, w)
	if !ok {
		return nil
	}
	return map[int32]int32{entry.skillPos: entry.afterOv}
}

// WeaponPanelBonus 返回该战姬专武的面板加成（AG_ATTR -> 值）。
// 无有效专武返回 nil。
func WeaponPanelBonus(tableID int32, w *model.ArmorGirlWeapon) map[int32]int32 {
	entry, ok := lookupWeaponStatic(tableID, w)
	if !ok || entry.panelCount == 0 {
		return nil
	}
	out := make(map[int32]int32, entry.panelCount)
	for i := 0; i < entry.panelCount; i++ {
		p := entry.panelPairs[i]
		out[p.PropEnum] += p.Value
	}
	return out
}

// weaponSwappedSkills 构建战斗技能组并应用专武版本替换（squad 快照路径）。
// ovIDs 为存档技能 overview id（t240：觉醒会替换槽位技能；为空时回退配表）。
// 无有效专武且未觉醒时与 combat.BuildAGSkills 逐字节一致。
func weaponSwappedSkills(tableID int32, ovIDs []int32, levels []int32, w *model.ArmorGirlWeapon) map[int32]*combat.CombatSkill {
	m := combat.BuildAGSkillsFromIDs(ovIDs, levels)
	if len(m) == 0 {
		m = combat.BuildAGSkills(tableID, levels)
	}
	entry, ok := lookupWeaponStatic(tableID, w)
	if !ok {
		return m
	}
	slot := entry.skillPos
	afterOv := entry.afterOv
	lv := int32(1)
	if old, ok := m[slot]; ok && old != nil && old.SkillLevel > 0 {
		lv = old.SkillLevel
	}
	if ver := combat.SkillForOverview(afterOv, lv); ver != nil {
		ver.Index = slot
		m[slot] = ver
	}
	return m
}

// WeaponTier 返回该战姬专武的等阶（0..3）与武器 ID。
// 无有效专武返回 (0, 0, false)。
func WeaponTier(tableID int32, w *model.ArmorGirlWeapon) (weaponID int32, tier int, ok bool) {
	entry, ok := lookupWeaponStatic(tableID, w)
	if !ok {
		return 0, 0, false
	}
	return w.WeaponID, entry.tier, true
}

// ApplyWeaponSkillToModel 把已解锁专武当前等阶的版本技能同步到战姬模型 ag.Skills（面板/存档真源）。
//
// 规则：
//   - 通过 lookupWeaponStatic 校验专武、agId 匹配及版本技能可解析性（fail-closed）；
//   - 通过 SkillPos（辅以专武等级链 beforeOv 匹配）定位 ag.Skills 对应槽位；
//   - 仅当 sk.ID != entry.afterOv 时写回 sk.ID = entry.afterOv、严格保留 sk.Level 原值并更新 sk.UpdateTime，
//     返回 true；若已一致或无匹配槽位则返回 false（100% 幂等）。
func ApplyWeaponSkillToModel(ag *model.ArmorGirl, w *model.ArmorGirlWeapon, updateTime string) (changed bool) {
	if ag == nil || w == nil || len(ag.Skills) == 0 {
		return false
	}
	entry, ok := lookupWeaponStatic(ag.TableID, w)
	if !ok || entry == nil || entry.afterOv <= 0 || entry.skillPos <= 0 {
		return false
	}
	cfgMgr := config.GetConfigManager()
	var chain []config.ExclusiveWeaponChange
	matchesWeaponSlot := func(skillID int32) bool {
		if skillID <= 0 {
			return false
		}
		if skillID == entry.afterOv {
			return true
		}
		if skOv := combat.SkillForOverview(skillID, 1); skOv != nil && skOv.SkillPos > 0 {
			return skOv.SkillPos == entry.skillPos
		}
		if chain == nil && cfgMgr != nil {
			chain = cfgMgr.ExclusiveWeaponMilestoneChanges(w.WeaponID)
		}
		for _, ch := range chain {
			if skillID == ch.BeforeOv || skillID == ch.AfterOv {
				return true
			}
		}
		return false
	}
	for _, sk := range ag.Skills {
		if sk == nil || !matchesWeaponSlot(sk.ID) {
			continue
		}
		if sk.ID == entry.afterOv {
			return false
		}
		sk.ID = entry.afterOv
		if updateTime != "" {
			sk.UpdateTime = updateTime
		}
		return true
	}
	return false
}
