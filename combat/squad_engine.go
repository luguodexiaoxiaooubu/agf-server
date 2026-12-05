package combat

// ============================================================================
// 非序章战斗引擎：会话级编队快照 -> CombatEngine
//
// 背景（t14）：改造前 6004 FightStart 无条件调用 NewPrologueCombatEngine，
// 于是任何关卡都用序章试用队（妮欧/布鲁，Lv60，属性 = 配表 * 25/48/12 倍率）。
// 实机症状即"战斗编队并非用户编队"：头顶恒显 LV.60，伤害/血量与面板不符，
// 6021 结算回包里的 Squad 也是序章试用队。
//
// 本文件提供 NewCombatEngineFromSquad：把 6001 EnterSection 时定格好的存档
// 编队快照（SquadInput）原样灌进引擎，使整条战斗链（6014/6016/6018/6020/6021
// 里的 CombatUnitDataBag）与玩家面板、与 CmdID 10002 GetArmorGirlInfo 同源。
//
// 硬约束（红线）：
//   1. 快照在 EnterSection 生成一次，整条战斗链复用；战斗中绝不回读存档
//      （TOCTOU：战斗中升级/换装不得改变已进图的数值）。
//   2. 所有玩家单位的 Side 必须等于 SidePlayerFor(uid)：客户端在战斗内外都会
//      拿 GetNewID() 与之严格比较，漂移会让地图角色挂不上。
//   3. 序章（16000000 / 23000101 / 23000201）继续走 NewPrologueCombatEngine，
//      逐字节保持不变；快照为空时本函数也回退到序章引擎。
//   4. Remould / Weary 只是接口位：t14 不实现排异公式（item2 / t16），
//      默认 0 与旧行为逐字节一致，后续只需在快照里填值。
// ============================================================================

import (
	"fmt"
	"log"
	"math"
	"sort"
	"strings"
	"time"

	"server/config"
)

// SquadUnitInput 是一张"存档快照战姬"进图所需的全部数值。
// 数值唯一来源是 game.buildArmorGirlAttrs 的面板结果（LastAttrs），
// 由 game.BuildSquadSnapshot 填好后随 tcpConnState.squadSnap 一起流转。
type SquadUnitInput struct {
	// t62：专武装配（进图定格；0=无专武）。
	WeaponID   int32
	WeaponTier int32
	GUID       int32 // 玩家存档里的战姬 GUID（客户端用于区分同 tableID 的两只）
	TableID    int32 // ArmorgirlData 主键，客户端用它查模型/技能
	ShowID     int32 // ShowAG，客户端渲染用
	Name       string
	Level      int32
	HP         int32
	MaxHP      int32
	Atk        int32
	Def        int32
	Speed      int32
	Crit       int32 // 千分比（面板 attr 5，1000 = 100%；在 buildSquadFighter 中 ×10 转为 CombatFighter 万分比）
	CritMul    int32 // 千分比（面板 attr 6）
	// Acc/Res = 面板 attr 7/8（效果命中 / 效果抵抗，mt.lua:621-622）。
	// t46 前这两个属性从未从面板流进战斗：玩家侧 ArmorgirlData.baseAcc/baseRes
	// 250 行全 0，但**装备**能给（ItemshowEquipAttr mainProp==7 共 5 行、
	// subAttrs propEnum 7 共 92 行 / 8 共 57 行）、**套装**能给（1204 状态命中套装）、
	// **buff** 能给（BuffseverData acc/res 各 11 行），这些通路此前全部断在这里。
	Acc int32
	Res int32
	// Append = AG 属性 9「援护攻击率」原始值（千分比，ag_attr.go:531 meta.Append +
	// 成长/装备/套装 equipFixedFor；t155 实测 base 10000069=30‰，套装 1206=40/80/120‰）。
	// t16(H8)：这是「实际援护者本人」的既有综合概率，持有 15006902 者再 +70‰（+7pp）。
	Append int32
	// AppendKnown 面板是否真的带了这个字段（生产恒 true）。用于区分「真实 0」与「旧夹具/旧档
	// 没有该字段」：只有后者才允许回落到套装 coop 载体，否则已知 0 会被 Suit 回填成伪概率。
	AppendKnown     bool
	Counter         int32   // t43: 反击率（万分比，含1207反击四件套+200）
	SuitBuffs       []int32 // t43: 装备套装激活的机制型 Buff ID 列表（如1208免疫50501002）
	Remould         int32   // 义肢化率（面板 attr 9999）
	Weary           int32   // 排异剩余回合（0=未启用）
	Skills          map[int32]*CombatSkill
	SuperCatBallID  int32
	SuperCatSkillLv int32
	Rank            int32
	// RankAura 军衔（RANK）光环输入（t99）：由 game.RankAuraSpecs(ag.TableID, ag.Rank)
	// 在编队快照定格时填入（game/squad.go）。空切片 = 该战姬没有任何被引用的军衔
	// buff 行（常见：Rank=0 或该 AG 的军衔节点全是 main 面板属性）。
	RankAura []RankAuraSpec
	// OathRippleIDs 誓约洗练词条生效组（index==0）的 OathripplelevelData.id 列表。
	// 仅在 FavorTime!=0 时由 game 快照定格；战斗内驱动全部 6 条元素攻防与 21 族 buff 词条。
	OathRippleIDs []int32
}

// SquadInput 是会话级编队快照：在一次 EnterSection 里定格，整条战斗链复用。
type SquadInput struct {
	Side  UnitSide
	Units []*SquadUnitInput // 下标 0 即战斗站位 pos=1
}

// NewCombatEngineFromSquad 用存档编队快照构造战斗引擎。
// 快照为空（玩家没有战姬 / 序章关卡）时回退 NewPrologueCombatEngine。
func NewCombatEngineFromSquad(sessionID string, battleID int32, uid int32, snap *SquadInput) *CombatEngine {
	if snap == nil || len(snap.Units) == 0 {
		return NewPrologueCombatEngine(sessionID, battleID, uid)
	}

	e := &CombatEngine{
		SessionID:  sessionID,
		BattleID:   battleID,
		UID:        uid,
		playerSide: SidePlayerFor(uid),
		Wave:       1,
		TotalWave:  1,
		Round:      1,
		CycleRound: 1,
		State:      StateInit,
		Players:    make(map[int32]*CombatFighter),
		Enemies:    make(map[int32]*CombatFighter),
		// 回合内已行动标记（AdvanceTimeline 靠它保证"一格一动"）
		actedThisRound: make(map[string]bool),
		CreatedAt:      time.Now(),
		UpdatedAt:      time.Now(),
	}

	side := snap.Side
	if side == "" {
		side = e.playerSide
	}

	for i, u := range snap.Units {
		if u == nil {
			continue
		}
		pos := int32(i + 1)
		e.Players[pos] = buildSquadFighter(u, pos, side)
	}

	e.InitWave(battleID)
	// t52：被动技能按配表 lvNPassive 装配为永久 buff（技能 → BuffstateData 的唯一
	// 结构化映射）。必须在 InitWave 之后：InitWave 会重建 Enemies。
	if n := e.AttachPassiveSkills(); n > 0 {
		log.Printf("[COMBAT] 被动装配 battleId=%d 挂载 %d 条（配表 lvNPassive）", battleID, n)
	}
	// 先安装本场规则，再单次有序派发战斗开始被动（含 SkillAll battle-start），最后刷新技能列表快照。
	e.mu.Lock()
	e.SkillFWInstallLiveBattleLocked()
	e.OnBattleStartPassivesLocked()
	e.mu.Unlock()
	e.RefreshSkillListPb()
	e.logSkillLoadout()

	// 现场证据：一行日志即可核对"包里到底是不是存档的人"（等级/血量/攻击）
	parts := make([]string, 0, len(e.Players))
	for pos := int32(1); pos <= 4; pos++ {
		if p, ok := e.Players[pos]; ok && p != nil {
			parts = append(parts, fmt.Sprintf("#%d %s(table%d) Lv%d hp%d atk%d",
				p.Position, p.Name, p.ID, p.Level, p.HP, p.Atk))
		}
	}
	log.Printf("[COMBAT] 引擎=存档编队快照 battleId=%d uid=%d 出战 %d 人: %s",
		battleID, uid, len(e.Players), joinWithComma(parts))

	return e
}

// SkillFWInstallLiveBattleLocked 把当前在场真实单位编译并安装到本场运行时：
// Registry/Loadout/Economy均为本场冻结装配。调用方必须已持e.mu；不碰请求账本，
// 同场换波/支援reset调用不清空本场结果。创建边界与LoadBattle新局后调用。
func (e *CombatEngine) SkillFWInstallLiveBattleLocked() (issues []SkillFWIssue) {
	e.enterTextDescScopeLocked()
	defer e.exitTextDescScopeLocked()
	rt := e.SkillFWLiveLocked()
	rt.AdmitFormationLocked()
	defer func() {
		rt.recordInstallIssuesLocked(issues)
		e.skillFWLogInstallIssuesLocked(issues)
	}()
	fighters := rt.FightersLocked()
	if len(fighters) == 0 {
		return nil // Legal empty formation, including after a previous failed attempt.
	}
	reg, rules, econFn, compileIssues, ok := skillFWLiveInstallCompileCached(fighters, e.textDescEnabledLocked())
	if len(compileIssues) > 0 {
		issues = append(issues, compileIssues...)
	}
	if !ok || skillFWHasBlockingIssue(issues) {
		return issues
	}
	loadout, _, _, loadIssues := SkillFWLiveAssembleFighters(fighters, reg, rules, string(e.playerSide), string(SideEnemy))
	if len(loadIssues) > 0 {
		issues = append(issues, loadIssues...)
	}
	if skillFWHasBlockingIssue(issues) {
		return issues
	}
	// Commit the complete candidate together. A rejected candidate must not
	// replace the existing registry/economy or clear its frozen slot programs.
	SkillFWLiveInstallDefinitions(rt, reg, rules, econFn)
	skillFWLiveInstallLoadoutOwned(rt, loadout)
	return issues
}

// buildSquadFighter 把一张 SquadUnitInput 落成 CombatFighter。
//
// t73：从 NewCombatEngineFromSquad 的循环体抽出，供 RTA 双人真实对局把
// 对手编队部署成敌方阵容（DeploySquadAsEnemies）复用同一套字段映射；
// 任何字段口径变化只改这一处，避免两条构造路径漂移。
func buildSquadFighter(u *SquadUnitInput, pos int32, side UnitSide) *CombatFighter {
	if u == nil {
		return nil
	}
	hp := u.HP
	maxHP := u.MaxHP
	if maxHP <= 0 {
		maxHP = hp
	}
	if hp <= 0 {
		hp = 1 // 血量 0 会让客户端血条除零
		if maxHP <= 0 {
			maxHP = 1
		}
	}
	name := u.Name
	if name == "" {
		name = "战姬"
	}
	// t52：充能上限真值 = ArmorgirlData_Xls.baseCP（客户端 maxcp，
	// CombatActorBase.lua:111）。配表缺行时按 0 处理（客户端不画充能条）。
	baseCP := int32(0)
	initCP := int32(0)
	element := int32(0)
	if cfgMgr := config.GetConfigManager(); cfgMgr != nil {
		if agCfg, ok := cfgMgr.GetArmorGirl(u.TableID); ok && agCfg != nil {
			baseCP = agCfg.BaseCP
			if baseCP > 0 {
				initCP = agCfg.CP
				if initCP < 0 {
					initCP = 0
				} else if initCP > baseCP {
					initCP = baseCP
				}
			}
			element = agCfg.Element
		}
	}
	return &CombatFighter{
		ID:                    u.TableID,
		skillsFromPlayerSquad: true,
		ShowID:                u.ShowID,
		Element:               element,
		GUID:                  u.GUID,
		Side:                  side,
		Position:              pos,
		Name:                  name,
		Level:                 u.Level,
		Rank:                  u.Rank,
		HP:                    hp,
		MaxHP:                 maxHP,
		Atk:                   u.Atk,
		Def:                   u.Def,
		Speed:                 u.Speed,
		Crit:                  u.Crit * 10, // 面板 attr 5 为千分比（1000 = 100%），CombatFighter.Crit 内部统一万分比（10000 = 100%）
		CritMul:               u.CritMul,
		Acc:                   u.Acc,
		Append:                u.Append,
		AppendKnown:           u.AppendKnown,
		Res:                   u.Res,
		Counter:               u.Counter * 10, // 面板 attr 10（含 1207 反击四件套 +200）为千分比，CombatFighter.Counter 内部统一万分比（10000 = 100%）
		SuitBuffs:             u.SuitBuffs,
		RankAura:              u.RankAura,
		BaseCP:                baseCP,
		CP:                    initCP, // 全体按 ArmorgirlData.cp 夹 [0, baseCP] 开局初始充能（非 SP 同源，不再恒填 baseCP）
		Remould:               u.Remould,
		Weary:                 u.Weary,
		Proceeding:            float32(pos) * 0.1,
		Skills:                u.Skills,
		SuperCatBallID:        u.SuperCatBallID,
		SuperCatSkillLv:       u.SuperCatSkillLv,
		WeaponID:              u.WeaponID,
		WeaponTier:            u.WeaponTier,
		OathRippleIDs:         append([]int32(nil), u.OathRippleIDs...),
	}
}

// joinWithComma 拼接日志片段（空切片返回空串）。
func joinWithComma(parts []string) string {
	out := ""
	for i, s := range parts {
		if i > 0 {
			out += ", "
		}
		out += s
	}
	return out
}

// TrialUnitSpec holds the full config-derived stats and metadata for one CustommadeagData unit.
// Both 6001 EnterSection_S2C (buildCustomAGBattleUnit) and 6013 NewTrialCombatEngine consume this
// single source of truth so client settlement, preload, and combat stats stay 100% consistent.
type TrialUnitSpec struct {
	CustomID     int32
	Found        bool
	Unit         *SquadUnitInput
	Star         int32
	AwakeLevel   int32
	EquipIDs     []int32
	EquipsAttrs  []config.PropValue
	SuitAttrs    []config.PropValue
	BasicAttrs   []config.PropValue
	LastAttrs    []config.PropValue
	Artifacts    int32
	ConfigCombat int32
	SkillIDs     []int32
	SkillLevels  []int32
}

// BuildTrialUnitSpec computes the authoritative SquadUnitInput and panel attributes for a
// CustommadeagData row (level, star growth, AwakeData stats/skills/auras, AgrankData stats/skills/auras,
// EquiplistData/EquipsuitData stats & suit buffs, and fashionWear/showAG).
// When customID is absent from CustommadeagData, Found is false and Unit uses fallback values.
func BuildTrialUnitSpec(customID, pos int32, rejectionEnabled bool) *TrialUnitSpec {
	_ = rejectionEnabled
	cfgMgr := config.GetConfigManager()
	var customCfg *config.CustomMadeAGConfig
	var hasCustom bool
	if cfgMgr != nil {
		customCfg, hasCustom = cfgMgr.GetCustomMadeAG(customID)
	}
	if !hasCustom || customCfg == nil {
		agID := int32(10010001)
		level := int32(60)
		var agCfg *config.ArmorGirlConfig
		if cfgMgr != nil {
			agCfg, _ = cfgMgr.GetArmorGirl(agID)
		}
		hp := int32(8500)
		atk := int32(1250)
		def := int32(980)
		speed := int32(102000)
		showAG := int32(100000010)
		name := "战姬"
		critPermille := int32(120)
		critMul := int32(1500)
		var skillIDs []int32
		if agCfg != nil {
			showAG = agCfg.ShowAG
			speed = agCfg.Speed
			if agCfg.Note != "" {
				name = agCfg.Note
			}
			hp = agCfg.BaseHP * PrologueHPScale
			atk = agCfg.BaseAtk * PrologueAtkScale
			def = agCfg.BaseDef * PrologueDefScale
			if agCfg.BaseCrit > 0 {
				critPermille = agCfg.BaseCrit
			}
			if agCfg.BaseCritMul > 0 {
				critMul = agCfg.BaseCritMul
			}
			skillIDs = append(skillIDs, agCfg.SkillInfo...)
		}
		skillsMap := BuildAGSkills(agID, nil)
		if len(skillsMap) == 0 {
			skillsMap = map[int32]*CombatSkill{
				1: {Index: 1, SkillID: agID*100 + 1, OverviewID: agID*100 + 1, SkillLevel: 1, Rates: []float64{1.0}, TotalRate: 1.0},
				2: {Index: 2, SkillID: agID*100 + 2, OverviewID: agID*100 + 2, SkillLevel: 1, Rates: []float64{1.5}, TotalRate: 1.5},
				3: {Index: 3, SkillID: agID*100 + 3, OverviewID: agID*100 + 3, SkillLevel: 1, Rates: []float64{1.0, 1.2}, TotalRate: 2.2, IsAOE: true, TargetAmount: -1},
			}
		}
		basicAttrs := []config.PropValue{
			{PropEnum: 1, Value: atk},
			{PropEnum: 2, Value: def},
			{PropEnum: 3, Value: hp},
			{PropEnum: 4, Value: speed},
			{PropEnum: 5, Value: critPermille},
			{PropEnum: 6, Value: critMul},
		}
		return &TrialUnitSpec{
			CustomID:   customID,
			Found:      false,
			Star:       6,
			AwakeLevel: 6,
			EquipIDs:   []int32{0, 0, 0, 0, 0, 0},
			BasicAttrs: basicAttrs,
			LastAttrs:  append([]config.PropValue(nil), basicAttrs...),
			SkillIDs:   skillIDs,
			Unit: &SquadUnitInput{
				GUID:        pos,
				TableID:     agID,
				ShowID:      showAG,
				Name:        name,
				Level:       level,
				HP:          hp,
				MaxHP:       hp,
				Atk:         atk,
				Def:         def,
				Speed:       speed,
				Crit:        critPermille,
				CritMul:     critMul,
				AppendKnown: true,
				Skills:      skillsMap,
			},
		}
	}

	tableID := customCfg.ArmorGirlID
	var agCfg *config.ArmorGirlConfig
	if cfgMgr != nil {
		agCfg, _ = cfgMgr.GetArmorGirl(tableID)
	}
	level := customCfg.AGLevel
	if level <= 0 {
		level = 60
	}
	star := customCfg.AGStar
	if star <= 0 {
		star = 6
	}
	awake := customCfg.AGAwake
	rank := customCfg.AGRank

	showID := tableID * 10
	if customCfg.FashionWear > 0 {
		showID = customCfg.FashionWear
	} else if agCfg != nil && agCfg.ShowAG > 0 {
		showID = agCfg.ShowAG
	}

	name := "战姬"
	if agCfg != nil && agCfg.Note != "" {
		name = agCfg.Note
	}

	baseHP, baseAtk, baseDef, speed := int32(0), int32(0), int32(0), int32(100)
	baseCrit, baseCritMul := int32(120), int32(1500)
	baseAcc, baseRes, baseAppend, baseCounter, baseRemould := int32(0), int32(0), int32(0), int32(0), int32(0)
	if agCfg != nil {
		baseHP = agCfg.BaseHP
		baseAtk = agCfg.BaseAtk
		baseDef = agCfg.BaseDef
		speed = agCfg.Speed
		if agCfg.BaseCrit > 0 {
			baseCrit = agCfg.BaseCrit
		}
		if agCfg.BaseCritMul > 0 {
			baseCritMul = agCfg.BaseCritMul
		}
	}

	growth, _ := config.GetAGGrowth()
	var meta *config.AGMetaConfig
	if growth != nil {
		if m, ok := growth.Meta(tableID); ok && m != nil {
			meta = m
			baseHP = m.BaseHP
			baseAtk = m.BaseAtk
			baseDef = m.BaseDef
			speed = m.Speed
			if m.BaseCrit > 0 {
				baseCrit = m.BaseCrit
			}
			if m.BaseCritMul > 0 {
				baseCritMul = m.BaseCritMul
			}
			baseAcc = m.BaseAcc
			baseRes = m.BaseRes
			baseAppend = m.Append
			baseCounter = m.Counter
			baseRemould = m.Remould
		}
	}

	atkF := float64(baseAtk)
	defF := float64(baseDef)
	hpF := float64(baseHP)
	if growth != nil && meta != nil && star >= 1 && int(star) <= len(meta.Star) {
		if starCfg, ok := growth.Star(meta.Star[star-1]); ok && starCfg != nil {
			lvDiff := float64(level - 1)
			if lvDiff < 0 {
				lvDiff = 0
			}
			atkF += lvDiff * starCfg.AtkGrow
			defF += lvDiff * starCfg.DefGrow
			hpF += lvDiff * starCfg.HPGrow
		}
	}

	basicMap := map[int32]float64{
		1:  atkF,
		2:  defF,
		3:  hpF,
		4:  float64(speed),
		5:  float64(baseCrit),
		6:  float64(baseCritMul),
		7:  float64(baseAcc),
		8:  float64(baseRes),
		9:  float64(baseAppend),
		10: float64(baseCounter),
	}

	var skillIDs []int32
	if agCfg != nil {
		skillIDs = append(skillIDs, agCfg.SkillInfo...)
	}
	replaceSkillID := func(fromID, toID int32) {
		if fromID <= 0 || toID <= 0 {
			return
		}
		for i, id := range skillIDs {
			if id == fromID {
				skillIDs[i] = toID
			}
		}
	}

	var rankAuras []RankAuraSpec
	appendAuraFromSev := func(rowID, sevID int32) {
		if sevID <= 0 {
			return
		}
		target, mods, ok := config.RankBuffModifierOf(sevID)
		if !ok {
			return
		}
		spec := RankAuraSpec{
			RowID:  rowID,
			SevID:  sevID,
			Target: target,
			Mods:   make([]AttrModifier, 0, len(mods)),
		}
		for _, m := range mods {
			spec.Mods = append(spec.Mods, AttrModifier{Enum: m.Enum, Value: m.Value})
		}
		rankAuras = append(rankAuras, spec)
	}

	if awake > 0 {
		if awakeMgr, err := config.GetAwakeManager(); err == nil && awakeMgr != nil {
			for lv := int32(1); lv <= awake; lv++ {
				row, ok := awakeMgr.Get(tableID, lv)
				if !ok || row == nil {
					continue
				}
				mainKind := strings.TrimSpace(row.Main)
				switch {
				case strings.EqualFold(mainKind, "skill") && len(row.MainNum) >= 2:
					replaceSkillID(row.MainNum[0], row.MainNum[1])
				case strings.EqualFold(mainKind, "buff"):
					for _, sevID := range row.MainNum {
						appendAuraFromSev(row.ID, sevID)
					}
				default:
					if enum, ok := config.PropStringEnum[mainKind]; ok && len(row.MainNum) > 0 {
						basicMap[enum] += float64(row.MainNum[0])
					}
				}
			}
		}
	}

	// CountBasicAttr (AGDataManager.lua:979-989): apply basic vary modifiers 14..17.
	basicMap[1] *= 1 + basicMap[14]*0.001
	basicMap[2] *= 1 + basicMap[15]*0.001
	basicMap[3] *= 1 + basicMap[16]*0.001
	basicMap[4] *= 1 + basicMap[17]*0.001

	otherMap := make(map[int32]float64)
	if rank > 0 {
		// #26（Batch 6A / B6-T2 方案 A1）：试用/自定义单位与全仓其余 6 处消费点
		// （出战快照 game/squad.go、4013/4015/4016 落盘 handler/growth.go、启动自愈与
		// 4028 还原 storage/ag_awake_normalize.go、4028 预览 handler/armorgirl.go、
		// 猫球模板 storage/pve_catball.go）统一收口到 SPRankSkillSteps（仅 spAG==1 的
		// 7 名 SP 有军衔换技链）。9 名非 SP 战姬的 18 个 showSkillId 变体与基础技能
		// 在文案/段表/图标/CD/升级成本上完全等价，替换无玩家可感知收益，且
		// ReverseSPRankSkillSteps 对非 SP 返回 nil——放开替换会引入 4028 永久卡变体
		// 与落盘/快照不一致两类新缺陷，故本路径也按 spAG==1 门控（0 存档迁移、0 回填）。
		for _, step := range config.SPRankSkillSteps(tableID, rank) {
			replaceSkillID(step[0], step[1])
		}
		for _, row := range config.AgRankRowsByTable(tableID) {
			if row == nil || row.Num > rank {
				continue
			}
			if enum, ok := config.PropStringEnum[strings.TrimSpace(row.Main)]; ok && row.MainNum != 0 {
				otherMap[enum] += float64(row.MainNum)
			}
			if strings.EqualFold(strings.TrimSpace(row.Extra1), "buff") {
				for _, sevID := range row.ExtraNum1 {
					appendAuraFromSev(row.ID, sevID)
				}
			}
		}
	}
	if len(rankAuras) > 1 {
		sort.Slice(rankAuras, func(i, j int) bool {
			if rankAuras[i].RowID != rankAuras[j].RowID {
				return rankAuras[i].RowID < rankAuras[j].RowID
			}
			return rankAuras[i].SevID < rankAuras[j].SevID
		})
	}

	equipIDs := make([]int32, 0, 6)
	equipIDs = append(equipIDs, customCfg.EquipList...)
	for len(equipIDs) < 6 {
		equipIDs = append(equipIDs, 0)
	}
	if len(equipIDs) > 6 {
		equipIDs = equipIDs[:6]
	}

	var equipsAttrs, suitAttrs, suitBuffs []int32
	_ = equipsAttrs
	_ = suitAttrs
	var equipsPropVals, suitPropVals []config.PropValue
	if cfgMgr != nil {
		// 体验关 47160xxx 试用装没有真实的强化实例（ItemshowEquipAttr.mainProp==0，
		// BuildEquipAttrs 对 4~6 号位为 ran 池、对 7★ 兜底池取 option[0] 也只给 Lv0 值）。
		// 试用关必须为这些装备补齐 Lv15 满级主属性与 extraNum 副词条，否则 Lv60 6★
		// 试用队面板远低于同关 Lv68 Boss（14-14 曾因此必团灭）。只在本函数作用域内补齐，
		// 绝不改 game/equip_*.go 的玩家真实背包装备口径。
		equipsPropVals = buildTrialEquipAttrs(cfgMgr, equipIDs)
		_, suitPropVals = cfgMgr.BuildEquipAttrs(equipIDs)
		for _, pv := range equipsPropVals {
			otherMap[pv.PropEnum] += float64(pv.Value)
		}
		for _, pv := range suitPropVals {
			otherMap[pv.PropEnum] += float64(pv.Value)
		}
		suitIDs := make([]int32, 0, 6)
		for _, eqID := range equipIDs {
			if eqID <= 0 {
				continue
			}
			if eqCfg, ok := cfgMgr.GetEquip(eqID); ok && eqCfg != nil && len(eqCfg.SuitID) > 0 && eqCfg.SuitID[0] > 0 {
				suitIDs = append(suitIDs, eqCfg.SuitID[0])
			}
		}
		suitBuffs = CalcActiveSuitBuffs(suitIDs)
	}

	// CountLastAttr (AGDataManager.lua:992-1007)
	lastMap := make(map[int32]int32, 10)
	lastMap[1] = int32(math.Floor(basicMap[1]*(1+otherMap[14]*0.001) + otherMap[1]))
	lastMap[2] = int32(math.Floor(basicMap[2]*(1+otherMap[15]*0.001) + otherMap[2]))
	lastMap[3] = int32(math.Floor(basicMap[3]*(1+otherMap[16]*0.001) + otherMap[3]))
	lastMap[4] = int32(math.Floor(basicMap[4]*(1+otherMap[17]*0.001) + otherMap[4]))
	for enum := int32(5); enum <= 10; enum++ {
		lastMap[enum] = int32(math.Floor(basicMap[enum] + otherMap[enum]))
	}

	basicPropVals := make([]config.PropValue, 0, 10)
	lastPropVals := make([]config.PropValue, 0, 10)
	for enum := int32(1); enum <= 10; enum++ {
		basicPropVals = append(basicPropVals, config.PropValue{PropEnum: enum, Value: int32(math.Floor(basicMap[enum]))})
		lastPropVals = append(lastPropVals, config.PropValue{PropEnum: enum, Value: lastMap[enum]})
	}

	skillsMap := BuildAGSkillsFromIDs(skillIDs, customCfg.SkillLevel)
	if len(skillsMap) == 0 {
		skillsMap = map[int32]*CombatSkill{
			1: {Index: 1, SkillID: tableID*100 + 1, OverviewID: tableID*100 + 1, SkillLevel: 1, Rates: []float64{1.0}, TotalRate: 1.0},
			2: {Index: 2, SkillID: tableID*100 + 2, OverviewID: tableID*100 + 2, SkillLevel: 1, Rates: []float64{1.5}, TotalRate: 1.5},
			3: {Index: 3, SkillID: tableID*100 + 3, OverviewID: tableID*100 + 3, SkillLevel: 1, Rates: []float64{1.0, 1.2}, TotalRate: 2.2, IsAOE: true, TargetAmount: -1},
		}
	}

	hp := lastMap[3]
	if hp <= 0 {
		hp = 1
	}

	return &TrialUnitSpec{
		CustomID:     customID,
		Found:        true,
		Star:         star,
		AwakeLevel:   awake,
		EquipIDs:     equipIDs,
		EquipsAttrs:  equipsPropVals,
		SuitAttrs:    suitPropVals,
		BasicAttrs:   basicPropVals,
		LastAttrs:    lastPropVals,
		Artifacts:    customCfg.Artifacts,
		ConfigCombat: customCfg.Combat,
		SkillIDs:     skillIDs,
		SkillLevels:  append([]int32(nil), customCfg.SkillLevel...),
		Unit: &SquadUnitInput{
			GUID:        customID,
			TableID:     tableID,
			ShowID:      showID,
			Name:        name,
			Level:       level,
			HP:          hp,
			MaxHP:       hp,
			Atk:         lastMap[1],
			Def:         lastMap[2],
			Speed:       lastMap[4],
			Crit:        lastMap[5],
			CritMul:     lastMap[6],
			Acc:         lastMap[7],
			Res:         lastMap[8],
			Append:      lastMap[9],
			AppendKnown: true,
			Counter:     lastMap[10],
			SuitBuffs:   suitBuffs,
			Remould:     baseRemould,
			Skills:      skillsMap,
			Rank:        rank,
			RankAura:    rankAuras,
		},
	}
}

// BuildTrialSquadInput constructs a session-level SquadInput snapshot for trial/exConfigure
// sections so 6001 EnterSection_S2C and 6013 BattleStart share identical fighter units.
func BuildTrialSquadInput(uid int32, customIDs []int32, rejectionEnabled bool) *SquadInput {
	units := make([]*SquadUnitInput, 0, len(customIDs))
	pos := int32(1)
	for _, cid := range customIDs {
		if cid <= 0 {
			continue
		}
		spec := BuildTrialUnitSpec(cid, pos, rejectionEnabled)
		if spec != nil && spec.Unit != nil {
			units = append(units, spec.Unit)
		}
		pos++
	}
	return &SquadInput{
		Side:  SidePlayerFor(uid),
		Units: units,
	}
}

// ============================================================================
// 体验关试用装（47160xxx）面板补齐
//
// 背景：14-14（16101414）强制试用队佩戴 47160xxx 体验装。这类装备只有
// EquiplistData（star/type/extraNum）与空的 ItemshowEquipAttr（mainProp==0），
// 没有玩家背包里的强化实例。config.BuildEquipAttrs 的配表口径因此：
//   - 槽位 1~3 只给 Lv0 兜底（6★ 125/611/70，7★ 甚至取到 option[0]=20/104/11）；
//   - 槽位 4~6 是随机池（propType=="ran"），恒不产出。
// 结果是 Lv60 6★ 试用队以近乎裸装面板（ATK 667、HP 6825）硬打 Lv68 Boss
// 20970001（HP 75358、ATK 3833），自动战斗必团灭。
//
// 本块只服务 BuildTrialUnitSpec：按星级 + 槽位补齐【Lv15 满级主属性】，并按
// EquiplistData.extraNum（试用装恒为 [3,3]）补 3 条合理副词条。数据口径：
//   - 槽位 1/2/3（攻/生命/防）Lv15 = 6★ 625/3055/350，7★ = 满级基础值×5
//     （136×5/663×5/74×5 = 680/3315/370，与 625/3055/350 同一 L15=base×5 规则）；
//   - 槽位 4/5/6 的主词条按装备名括号提示（攻击百分比/暴击/爆伤/生命/命中/抵抗）
//     落位，未标注时按 4=攻%、5=暴击、6=爆伤；数值取 game.MainAttrGrowthValue
//     的 6★ Lv15 口径（攻%/生命%=500、暴击=450、爆伤=550）。
// 真实玩家背包装备完全不走这里（game/equip_*.go 未改）。
// ============================================================================

// isTrialExperienceEquip 判定 47160xxx 体验关试用装族。
func isTrialExperienceEquip(id int32) bool {
	return id >= 47160000 && id < 47170000
}

// buildTrialEquipAttrs 计算试用编队 6 件装备的主属性 + 副词条。
// 非 47160xxx 装备保持原有配表口径（含 4105xxxx 5★ 试用装与 410050xx 首通件）。
func buildTrialEquipAttrs(cfgMgr *config.ConfigManager, equipIDs []int32) []config.PropValue {
	if cfgMgr == nil {
		return nil
	}
	out := make([]config.PropValue, 0, len(equipIDs)*4)
	for _, id := range equipIDs {
		if id <= 0 {
			continue
		}
		if isTrialExperienceEquip(id) {
			if eq, ok := cfgMgr.GetEquip(id); ok && eq != nil {
				if mains := trialEquipMainAttrs(eq); len(mains) > 0 {
					out = append(out, mains...)
					out = append(out, trialEquipSubAttrs(eq)...)
					continue
				}
			}
		}
		main, _ := cfgMgr.BuildEquipAttrs([]int32{id})
		out = append(out, main...)
	}
	return out
}

// trialEquipMainAttrs 返回单件 47160xxx 试用装的 Lv15 主属性。
func trialEquipMainAttrs(eq *config.EquipConfig) []config.PropValue {
	if eq == nil || eq.Type < 1 || eq.Type > 6 {
		return nil
	}
	star := eq.Star
	if star < 6 {
		star = 6 // 47160xxx 实测 6★/7★；低星缺失时按 6★ 兜底，不臆造更弱面板
	}
	if star > 7 {
		star = 7
	}
	switch eq.Type {
	case 1:
		return []config.PropValue{{PropEnum: 1, Value: trialSlot1AtkLv15(star)}}
	case 2:
		return []config.PropValue{{PropEnum: 3, Value: trialSlot2HPLv15(star)}}
	case 3:
		return []config.PropValue{{PropEnum: 2, Value: trialSlot3DefLv15(star)}}
	default:
		prop, value := trialRandomMainAttr(eq.Type, eq.Name)
		if prop <= 0 || value <= 0 {
			return nil
		}
		return []config.PropValue{{PropEnum: prop, Value: value}}
	}
}

// trialSlot1AtkLv15 / trialSlot2HPLv15 / trialSlot3DefLv15 对齐
// ItemshowEquipAttrFallback 的 6★/7★ Lv0 基础值 × 5（L15=base×5 规则）。
func trialSlot1AtkLv15(star int32) int32 {
	if star >= 7 {
		return 680 // 136*5
	}
	return 625 // 125*5
}

func trialSlot2HPLv15(star int32) int32 {
	if star >= 7 {
		return 3315 // 663*5
	}
	return 3055 // 611*5
}

func trialSlot3DefLv15(star int32) int32 {
	if star >= 7 {
		return 370 // 74*5
	}
	return 350 // 70*5
}

// trialRandomMainAttr 按装备名提示解析 4~6 号位随机主词条（6★ Lv15 口径）。
//
// 只认括号内的显式词条提示（如「（暴击）」「（攻击百分比）」）：
// 套装名里的「速度套」「速血防抵抗」是整套描述，不能当成单件主词条，
// 否则 47160044~46 会被误判成三件状态抵抗主属性。
func trialRandomMainAttr(slot int32, name string) (prop, value int32) {
	hint := trialEquipNameHint(name)
	switch {
	case strings.Contains(hint, "爆伤"):
		return 6, 550 // cMul 55.0%
	case strings.Contains(hint, "暴击"):
		return 5, 450 // crit 45.0%
	case strings.Contains(hint, "攻击百分比") || strings.Contains(hint, "攻击"):
		return 14, 500 // atkVary 50.0%
	case strings.Contains(hint, "生命"):
		return 16, 500 // hpVary 50.0%
	case strings.Contains(hint, "命中"):
		return 7, 500 // acc 50.0%
	case strings.Contains(hint, "抵抗"):
		return 8, 500 // res 50.0%
	}
	switch slot {
	case 4:
		return 14, 500 // 攻%
	case 5:
		return 5, 450 // 暴击
	case 6:
		return 6, 550 // 爆伤
	}
	return 0, 0
}

// trialEquipNameHint 取装备名中最后一对全角/半角括号内的文本。
func trialEquipNameHint(name string) string {
	if i := strings.LastIndex(name, "（"); i >= 0 {
		if j := strings.Index(name[i:], "）"); j > 0 {
			return name[i+len("（") : i+j]
		}
	}
	if i := strings.LastIndex(name, "("); i >= 0 {
		if j := strings.Index(name[i:], ")"); j > 0 {
			return name[i+1 : i+j]
		}
	}
	return ""
}

// trialTrialSubAttr 是试用装副词条模板（6★ 口径：百分比/千分比同面板单位）。
type trialTrialSubAttr struct {
	prop  int32
	value int32
}

// trialSubAttrPlan 按槽位给出 3 条互不重复的合理副词条。
var trialSubAttrPlan = map[int32][]trialTrialSubAttr{
	1: {{14, 50}, {5, 50}, {6, 100}},  // 攻% 5%、暴击 5%、爆伤 10%
	2: {{16, 50}, {3, 400}, {15, 50}}, // 生命% 5%、生命 400、防御% 5%
	3: {{15, 50}, {2, 40}, {8, 50}},   // 防御% 5%、防御 40、状态抵抗 5%
	4: {{14, 50}, {5, 50}, {4, 5000}}, // 攻% 5%、暴击 5%、速度 5
	5: {{5, 50}, {6, 100}, {14, 50}},  // 暴击 5%、爆伤 10%、攻% 5%
	6: {{6, 100}, {14, 50}, {1, 40}},  // 爆伤 10%、攻% 5%、攻击 40
}

// trialEquipSubAttrs 按 EquiplistData.extraNum 补试用装副词条。
// extraNum=[3,3] 表示 3 条；7★ 在 6★ 模板上 ×1.1（与槽位 1~3 的星级上浮同向）。
func trialEquipSubAttrs(eq *config.EquipConfig) []config.PropValue {
	if eq == nil {
		return nil
	}
	n := 3
	if len(eq.ExtraNum) > 0 && eq.ExtraNum[0] > 0 {
		n = int(eq.ExtraNum[0])
		if len(eq.ExtraNum) > 1 && eq.ExtraNum[1] > eq.ExtraNum[0] {
			n = int(eq.ExtraNum[1])
		}
	}
	if n <= 0 {
		return nil
	}
	if n > 3 {
		n = 3 // 试用装模板固定 3 条，避免与客户端词条条数契约漂移
	}
	plan := trialSubAttrPlan[eq.Type]
	if len(plan) == 0 {
		return nil
	}
	scale := int64(1000)
	if eq.Star >= 7 {
		scale = 1100
	}
	out := make([]config.PropValue, 0, n)
	for i := 0; i < n && i < len(plan); i++ {
		value := int32(int64(plan[i].value) * scale / 1000)
		if value <= 0 {
			continue
		}
		out = append(out, config.PropValue{PropEnum: plan[i].prop, Value: value})
	}
	return out
}
