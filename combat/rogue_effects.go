package combat

import (
	"server/config"
	"server/pb"
)

// ============================================================================
// M28 远途试炼（Rogue）战斗内祝福与增幅核心效果挂载引擎
//
// 约束（tools/check_server_invariants.py）：
//   - 本包严禁 import "math/rand"（概率判定复用 CombatEngine.rollChanceLocked）
//   - 本包严禁包级 make(map[...]) 与热路径 regexp.Compile
// ============================================================================

// RogueBlessInput 是传入战斗引擎的单个祝福 ID 与强化阶数（0/1/2/3）。
type RogueBlessInput struct {
	ID   int32
	Tier int32
}

// RogueDeferredEntry 记录未在 Phase 3a 接通、需留待 Phase 3b 专项实现的复杂机制条目。
type RogueDeferredEntry struct {
	Kind   string
	ID     int32
	Reason string
}

// RogueDeferredPhase3b 明确列出留待 Phase 3b 专项补全的复杂机制祝福/奇物（绝不静默伪造）。
func RogueDeferredPhase3b() []RogueDeferredEntry {
	return []RogueDeferredEntry{
		{Kind: "Core", ID: 104001, Reason: "同时仅1名战姬可按1-4号位顺序轮替行动且禁用复归战场（需战斗队列大改）"},
		{Kind: "Bless", ID: 20202, Reason: "4号位援护攻击概率提升与专属增伤（现有援助概率未接入消费点）"},
		{Kind: "Bless", ID: 40301, Reason: "〈烧伤重置〉单体攻击后清除并重施不可清除烧伤（需专用状态栈语义）"},
		{Kind: "Bless", ID: 40303, Reason: "〈电击感染〉敌方每2次回合结束向随机他敌传染电击（需敌方全局回合计数）"},
		{Kind: "Bless", ID: 40304, Reason: "4号位攻击前消耗目标电击层数转化攻击与贯穿（需施放前消耗状态）"},
	}
}

// RogueCombatState 保存单场 Rogue 战斗挂载的祝福、奇物与局内战斗计数。
type RogueCombatState struct {
	BlessTier          map[int32]int32
	CoreSet            map[int32]bool
	EmpowerStacks      map[*CombatFighter]int32
	BurnAtkStacks      map[*CombatFighter]int32
	Heal50103Used      map[*CombatFighter]bool
	Cleanse50202Turn   map[*CombatFighter]int32
	Turn40202Count     map[*CombatFighter]int32
	BurnCounter40205Rd map[*CombatFighter]int32
	Crit20205LastRd    int32
	Crit107001Stacks   map[*CombatFighter]int32
	Dodge108001Stacks  map[*CombatFighter]int32
	RoundTurnCounter   int32
	PendingPostAdvance map[*CombatFighter]float32
}

// 常用状态 ID（与 support_ops.go / buff.go / BuffstateData 核对一致）
const (
	rogueStateAtkUp     int32 = 40102124 // 攻击力上升
	rogueStateAtkUpL    int32 = 40402106 // 攻击力大幅上升
	rogueStateDefUp     int32 = 40102134 // 防御力上升
	rogueStateDefUpL    int32 = 40102136 // 防御大幅上升
	rogueStateSpdUp     int32 = 40102114 // 速度上升
	rogueStateSpdUpL    int32 = 40102116 // 速度大幅上升
	rogueStateCritUp    int32 = 50000009 // 暴击率上升
	rogueStateCritDmgUp int32 = 40102125 // 暴击伤害上升
	rogueStateEffUp     int32 = 40102104 // 状态命中上升
	rogueStateHitUp     int32 = 40102106 // 命中率上升
	rogueStateResUp     int32 = 40502125 // 状态抵抗上升
	rogueStatePierce    int32 = 40102144 // 贯穿模块
	rogueStateDmgReduce int32 = 40502124 // 受伤减轻
	rogueStateAtkDown   int32 = 40901302 // 攻击力下降
	rogueStateDefDown   int32 = 40403105 // 防御力下降
	rogueStateResDown   int32 = 40401143 // 状态抗性下降
	rogueStateHot       int32 = 50057310 // 持续恢复
)

// InstallRogueCombatModifiers 在 6013 开战构建期为战斗引擎挂载残血继承、全部可映射祝福与增幅核心效果。
func InstallRogueCombatModifiers(e *CombatEngine, blessings []RogueBlessInput, coreIDs []int32, agResidualHP map[int32]int32) {
	if e == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()

	rs := &RogueCombatState{
		BlessTier:          make(map[int32]int32, len(blessings)),
		CoreSet:            make(map[int32]bool, len(coreIDs)),
		EmpowerStacks:      make(map[*CombatFighter]int32),
		BurnAtkStacks:      make(map[*CombatFighter]int32),
		Heal50103Used:      make(map[*CombatFighter]bool),
		Cleanse50202Turn:   make(map[*CombatFighter]int32),
		Turn40202Count:     make(map[*CombatFighter]int32),
		BurnCounter40205Rd: make(map[*CombatFighter]int32),
		Crit107001Stacks:   make(map[*CombatFighter]int32),
		Dodge108001Stacks:  make(map[*CombatFighter]int32),
		PendingPostAdvance: make(map[*CombatFighter]float32),
	}
	for _, b := range blessings {
		if b.ID > 0 {
			rs.BlessTier[b.ID] = b.Tier
		}
	}
	for _, cid := range coreIDs {
		if cid > 0 {
			rs.CoreSet[cid] = true
		}
	}
	e.rogueMod = rs

	// 1. 挂载静态装备词条类祝福与奇物（10101, 10107, 20101, 20102, 20302, 30101, 30102, 40101, 40102, 50101, 50102, 50204, 50301, 105001..04, 106001, 107001, 108001, 401004）
	e.rogueInstallDerivedStatsLocked()

	// 2. 刷新最大生命并继承残血百分比（按 GUID 匹配 RogueState.Ags）
	for _, f := range e.Players {
		if f == nil || f.IsDead {
			continue
		}
		effMax := f.EffectiveMaxHP()
		if effMax > f.MaxHP {
			f.MaxHP = effMax
			f.HP = effMax
		}
		if agResidualHP != nil {
			if pct, ok := agResidualHP[f.GUID]; ok {
				if pct <= 0 {
					f.HP = 0
					f.IsDead = true
				} else if pct < 100 {
					hp := int32((int64(f.MaxHP)*int64(pct) + 99) / 100)
					if hp < 1 {
						hp = 1
					}
					if hp > f.MaxHP {
						hp = f.MaxHP
					}
					f.HP = hp
				} else {
					f.HP = f.MaxHP
				}
			}
		}
	}

	// 3. 触发战斗开始型祝福与奇物（10102, 30105, 30106, 40201, 50106, 105005）
	e.rogueApplyBattleStartEffectsLocked()
}

// CollectRoguePostBattleHPs 从引擎读取战斗结束时每名参战战姬的整数残血百分比（阵亡为 0，存活至少 1）。
func CollectRoguePostBattleHPs(e *CombatEngine) map[int32]int32 {
	if e == nil {
		return nil
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	out := make(map[int32]int32, len(e.Players))
	for _, f := range e.Players {
		if f == nil || f.GUID <= 0 {
			continue
		}
		if f.IsDead || f.HP <= 0 {
			out[f.GUID] = 0
			continue
		}
		maxHP := f.EffectiveMaxHP()
		if maxHP <= 0 {
			maxHP = f.MaxHP
		}
		if maxHP <= 0 {
			out[f.GUID] = 100
			continue
		}
		pct := int32((int64(f.HP)*100 + int64(maxHP)/2) / int64(maxHP))
		if pct < 1 {
			pct = 1
		}
		if pct > 100 {
			pct = 100
		}
		out[f.GUID] = pct
	}
	return out
}

func (rs *RogueCombatState) tier(id int32) (tier int32, has bool) {
	if rs == nil {
		return 0, false
	}
	t, ok := rs.BlessTier[id]
	return t, ok
}

func (e *CombatEngine) rogueAllyFightersLocked() []*CombatFighter {
	out := make([]*CombatFighter, 0, len(e.Players))
	for pos := int32(1); pos <= 4; pos++ {
		if f := e.Players[pos]; f != nil && !f.IsDead && f.HP > 0 {
			out = append(out, f)
		}
	}
	return out
}

func (e *CombatEngine) rogueCareerCountsLocked() (assault, balance, defend, tactic, repair int32) {
	cfg := config.GetConfigManager()
	if cfg == nil {
		return
	}
	for _, f := range e.rogueAllyFightersLocked() {
		if ag, ok := cfg.GetArmorGirl(f.ID); ok && ag != nil {
			switch ag.Career {
			case 1:
				assault++
			case 2:
				defend++
			case 3:
				balance++
			case 4:
				tactic++
			case 5:
				repair++
			}
		}
	}
	return
}

func (e *CombatEngine) rogueInstallDerivedStatsLocked() {
	rs := e.rogueMod
	if rs == nil {
		return
	}
	var teamMods []AttrModifier

	if t, ok := rs.tier(10101); ok {
		val := int32(120)
		if t >= 1 {
			val = 180
		}
		teamMods = append(teamMods, AttrModifier{Enum: config.BuffAttrAtkVary, Value: val})
	}
	if t, ok := rs.tier(10107); ok {
		val := int32(180)
		if t >= 1 {
			val = 270
		}
		teamMods = append(teamMods, AttrModifier{Enum: config.BuffAttrAtkVary, Value: val})
	}
	if t, ok := rs.tier(20101); ok {
		val := int32(1000)
		if t >= 1 {
			val = 1500
		}
		teamMods = append(teamMods, AttrModifier{Enum: config.BuffAttrCrit, Value: val})
	}
	if t, ok := rs.tier(20102); ok {
		val := int32(150)
		if t >= 1 {
			val = 230
		}
		teamMods = append(teamMods, AttrModifier{Enum: config.BuffAttrCritMul, Value: val})
	}
	if t, ok := rs.tier(30101); ok {
		val := int32(180)
		if t >= 1 {
			val = 270
		}
		teamMods = append(teamMods, AttrModifier{Enum: config.BuffAttrDefVary, Value: val})
	}
	if t, ok := rs.tier(30102); ok {
		val := int32(150)
		if t >= 1 {
			val = 220
		}
		teamMods = append(teamMods, AttrModifier{Enum: config.BuffAttrDef, Value: val})
	}
	if t, ok := rs.tier(40101); ok {
		val := int32(180)
		if t >= 1 {
			val = 270
		}
		teamMods = append(teamMods, AttrModifier{Enum: config.BuffAttrAcc, Value: val})
	}
	if t, ok := rs.tier(40102); ok {
		val := int32(240)
		if t >= 1 {
			val = 360
		}
		teamMods = append(teamMods, AttrModifier{Enum: config.BuffAttrAtk, Value: val})
	}
	if t, ok := rs.tier(50101); ok {
		val := int32(180)
		if t >= 1 {
			val = 270
		}
		teamMods = append(teamMods, AttrModifier{Enum: config.BuffAttrHPVary, Value: val})
	}
	if t, ok := rs.tier(50102); ok {
		val := int32(1120)
		if t >= 1 {
			val = 1680
		}
		teamMods = append(teamMods, AttrModifier{Enum: config.BuffAttrHP, Value: val})
	}
	if t, ok := rs.tier(50204); ok {
		resVal := int32(300)
		if t == 1 {
			resVal = 450
		}
		teamMods = append(teamMods, AttrModifier{Enum: config.BuffAttrRes, Value: resVal})
		if t >= 2 {
			teamMods = append(teamMods, AttrModifier{Enum: config.BuffAttrHPVary, Value: 180})
		}
	}
	if t, ok := rs.tier(50301); ok {
		hpVal := int32(600)
		addDef := int32(200)
		if t == 1 {
			hpVal = 900
		} else if t == 2 {
			hpVal = 1200
			addDef = 0
		}
		teamMods = append(teamMods, AttrModifier{Enum: config.BuffAttrHPVary, Value: hpVal})
		if addDef > 0 {
			teamMods = append(teamMods, AttrModifier{Enum: config.BuffAttrDefVary, Value: addDef})
		}
	}

	// 奇物职业协同（105001..105004）
	assault, balance, defend, tactic, _ := e.rogueCareerCountsLocked()
	if rs.CoreSet[105001] && assault > 0 {
		teamMods = append(teamMods, AttrModifier{Enum: config.BuffAttrCritMul, Value: assault * 100})
	}
	if rs.CoreSet[105002] && balance > 0 {
		teamMods = append(teamMods, AttrModifier{Enum: config.BuffAttrAtkVary, Value: balance * 100})
	}
	if rs.CoreSet[105003] && defend > 0 {
		teamMods = append(teamMods, AttrModifier{Enum: config.BuffAttrDefVary, Value: defend * 100})
	}
	if rs.CoreSet[105004] && tactic > 0 {
		teamMods = append(teamMods, AttrModifier{Enum: config.BuffAttrSpd, Value: tactic * 10000})
	}
	if rs.CoreSet[106001] {
		teamMods = append(teamMods,
			AttrModifier{Enum: config.BuffAttrAtkVary, Value: 600},
			AttrModifier{Enum: config.BuffAttrDefVary, Value: 600},
			AttrModifier{Enum: config.BuffAttrHPVary, Value: 600},
		)
	}
	if rs.CoreSet[107001] {
		teamMods = append(teamMods, AttrModifier{Enum: config.BuffAttrCritTaken, Value: 3000})
	}
	if rs.CoreSet[108001] {
		teamMods = append(teamMods, AttrModifier{Enum: config.BuffAttrEvasion, Value: 150})
	}
	if rs.CoreSet[401004] {
		teamMods = append(teamMods,
			AttrModifier{Enum: config.BuffAttrAcc, Value: -200},
			AttrModifier{Enum: config.BuffAttrCrit, Value: -2000},
			AttrModifier{Enum: config.BuffAttrCritMul, Value: -500},
		)
	}

	counterAdd := int32(0)
	if t, ok := rs.tier(20302); ok {
		counterAdd = 3000
		if t == 1 || t >= 2 {
			counterAdd = 4500
		}
	}

	for _, f := range e.rogueAllyFightersLocked() {
		if len(teamMods) > 0 {
			f.SkillAllDerived = append(f.SkillAllDerived, SkillAllDerivedAttr{
				Key:  SkillAllDerivedKey{Tag: "rogue:bless_core"},
				Mods: teamMods,
			})
		}
		if counterAdd > 0 {
			f.Counter += counterAdd
		}
	}
}

func (e *CombatEngine) rogueApplyStateLocked(tgt *CombatFighter, stateID, dur int32, source *CombatFighter) {
	if tgt == nil || tgt.IsDead || stateID <= 0 {
		return
	}
	if bs := BuffSpecFromConfig(stateID, dur); bs != nil {
		if source != nil {
			bs.WithSourceAtkSnapshot(source.EffectiveAtk())
			bs.SourceSide, bs.SourcePos = source.Side, source.Position
		}
		e.applyBuffLocked(tgt.Side, tgt.Position, bs)
	}
}

func (e *CombatEngine) rogueHealFighterLocked(tgt *CombatFighter, amount int32) int32 {
	if tgt == nil || tgt.IsDead || amount <= 0 {
		return 0
	}
	if _, banned := e.buffStateInfluenceLocked(tgt, IsBanHealInfluence); banned {
		return 0
	}
	amount = e.applyHealReceivedModifiersLocked(tgt, amount)
	if amount <= 0 {
		return 0
	}
	before := tgt.HP
	maxHP := tgt.EffectiveMaxHP()
	tgt.HP = min32(maxHP, tgt.HP+amount)
	return tgt.HP - before
}

func min32(a, b int32) int32 {
	return min(a, b)
}

func (e *CombatEngine) rogueApplyBattleStartEffectsLocked() {
	rs := e.rogueMod
	if rs == nil {
		return
	}
	allies := e.rogueAllyFightersLocked()
	// 10102: 开战减少冷却 1 回合（60%/100%）
	if t, ok := rs.tier(10102); ok {
		chance := 60.0
		if t >= 1 {
			chance = 100.0
		}
		for _, f := range allies {
			if e.rollChanceLocked(f, chance, "rogue:10102:cd") {
				for _, sk := range f.Skills {
					if sk != nil && sk.CurrentCD > 0 {
						sk.CurrentCD--
					}
				}
			}
		}
	}
	// 30105: 开战 60%/100% 赋予防御力上升 2 回合
	if t, ok := rs.tier(30105); ok {
		chance := 60.0
		if t >= 1 {
			chance = 100.0
		}
		for _, f := range allies {
			if e.rollChanceLocked(f, chance, "rogue:30105:defup") {
				e.rogueApplyStateLocked(f, rogueStateDefUp, 2, f)
			}
		}
	}
	// 30106: 开战赋予 50%/75% 自身防御力的〈防护罩〉2 回合
	if t, ok := rs.tier(30106); ok {
		ratio := 0.50
		if t >= 1 {
			ratio = 0.75
		}
		for _, f := range allies {
			shield := int32(float64(f.EffectiveDef()) * ratio)
			if shield > 0 {
				e.applyBuffLocked(f.Side, f.Position, ShieldBuffSpec(buffStateShield, 2, shield, "rogue:30106"))
			}
		}
	}
	// 40201: 开战赋予全体攻击力上升/大幅上升
	if t, ok := rs.tier(40201); ok {
		stID := rogueStateAtkUp
		dur := int32(1)
		if t == 1 {
			dur = 2
		} else if t >= 2 {
			stID = rogueStateAtkUpL
		}
		for _, f := range allies {
			e.rogueApplyStateLocked(f, stID, dur, f)
		}
	}
	// 50106: 开战恢复 20%/30% 最大生命值
	if t, ok := rs.tier(50106); ok {
		pct := 0.20
		if t >= 1 {
			pct = 0.30
		}
		for _, f := range allies {
			heal := int32(float64(f.EffectiveMaxHP()) * pct)
			e.rogueHealFighterLocked(f, heal)
		}
	}
	// 105005: 每上场 1 名修复职业，全队获得相当于该修复战姬 10% 最大生命的护盾
	if rs.CoreSet[105005] {
		cfg := config.GetConfigManager()
		var shieldSum int32
		if cfg != nil {
			for _, f := range allies {
				if ag, ok := cfg.GetArmorGirl(f.ID); ok && ag != nil && ag.Career == 5 {
					shieldSum += int32(float64(f.EffectiveMaxHP()) * 0.10)
				}
			}
		}
		if shieldSum > 0 {
			for _, f := range allies {
				e.applyBuffLocked(f.Side, f.Position, ShieldBuffSpec(buffStateShield, 2, shieldSum, "rogue:105005"))
			}
		}
	}
}

// rogueOnPreCastLocked 在单位执行主动技能前触发回合开始类与前置检验效果。
func (e *CombatEngine) rogueOnPreCastLocked(actor *CombatFighter, isExtraAction bool) {
	rs := e.rogueMod
	if rs == nil || actor == nil || actor.IsDead || isExtraAction || actor.Side != e.playerSide {
		return
	}
	rs.RoundTurnCounter++
	// 40202: 首次回合开始（及 T1 每 6 回合开始）对随机 1 名敌人施加烧伤/电击
	if t, ok := rs.tier(40202); ok {
		cnt := rs.Turn40202Count[actor]
		rs.Turn40202Count[actor] = cnt + 1
		fire := cnt == 0 || (t >= 1 && cnt%6 == 0)
		if fire {
			var liveEnemies []*CombatFighter
			for _, em := range e.Enemies {
				if em != nil && !em.IsDead {
					liveEnemies = append(liveEnemies, em)
				}
			}
			if len(liveEnemies) > 0 {
				tgt := liveEnemies[int(cnt)%len(liveEnemies)]
				if t >= 2 {
					e.rogueApplyStateLocked(tgt, buffStateBurn, 2, actor)
					e.rogueApplyStateLocked(tgt, buffStateElectric, 1, actor)
				} else if cnt%2 == 0 {
					e.rogueApplyStateLocked(tgt, buffStateBurn, 2, actor)
				} else {
					e.rogueApplyStateLocked(tgt, buffStateElectric, 1, actor)
					e.rogueApplyStateLocked(tgt, buffStateElectric, 1, actor)
				}
			}
		}
	}
	// 401002: 诅咒奇物：回合开始 25% 概率己方全体降防
	if rs.CoreSet[401002] && e.rollChanceLocked(actor, 25.0, "rogue:401002:defdown") {
		for _, f := range e.rogueAllyFightersLocked() {
			e.rogueApplyStateLocked(f, rogueStateDefDown, 1, actor)
		}
	}
}

// rogueDamageAmpLocked 返回 Rogue 祝福与奇物赋予攻方的伤害倍率与固定附加伤害（在 skillfw_live_effects 消费）。
func (e *CombatEngine) rogueDamageAmpLocked(actor, target *CombatFighter, sk *CombatSkill, isExtraAction bool, dmgType int32) (mul float64, flatAdd int32) {
	mul = 1.0
	rs := e.rogueMod
	if rs == nil || actor == nil || target == nil {
		return mul, 0
	}
	if actor.Side != e.playerSide {
		return mul, 0
	}
	isBasic := sk != nil && sk.Index == 1
	// 10301: 强化攻击每层使非普攻伤害+10%（T2:+20%）
	if t, ok := rs.tier(10301); ok && !isBasic {
		perStack := 0.10
		if t == 2 {
			perStack = 0.20
		}
		if st := rs.EmpowerStacks[actor]; st > 0 {
			mul *= 1.0 + float64(st)*perStack
		}
	}
	// 20103: 追加攻击伤害+12/18%
	if t, ok := rs.tier(20103); ok && isExtraAction && !e.executingCounter {
		if t >= 1 {
			mul *= 1.18
		} else {
			mul *= 1.12
		}
	}
	// 20104: 反击伤害+12/18%（20302 T2 额外提升）
	if t, ok := rs.tier(20104); ok && e.executingCounter {
		if t >= 1 {
			mul *= 1.18
		} else {
			mul *= 1.12
		}
	}
	if t, ok := rs.tier(20302); ok && e.executingCounter {
		if t == 2 {
			mul *= 1.318
		} else if t >= 3 {
			flatAdd += int32(float64(actor.EffectiveMaxHP()) * 0.106)
		}
	}
	// 30104: 攻击时获得 30/45% 自身防御力的伤害加成
	if t, ok := rs.tier(30104); ok {
		ratio := 0.30
		if t >= 1 {
			ratio = 0.45
		}
		flatAdd += int32(float64(actor.EffectiveDef()) * ratio)
	}
	// 40204: 目标每个减益状态伤害+5/8%（T2 处于减益+12%）
	if t, ok := rs.tier(40204); ok {
		debuffs := t35DebuffCount(target)
		if debuffs > 0 {
			if t >= 2 {
				mul *= 1.12
			} else if t == 1 {
				mul *= 1.0 + 0.08*float64(debuffs)
			} else {
				mul *= 1.0 + 0.05*float64(debuffs)
			}
		}
	}
	// 40302 T2 叠加攻击力
	if st := rs.BurnAtkStacks[actor]; st > 0 {
		mul *= 1.0 + 0.03*float64(st)
	}
	// 50201: 攻击额外造成 4.2/6.4% 自身最大生命值伤害（封顶 1600/2400）
	if t, ok := rs.tier(50201); ok {
		ratio := 0.042
		capVal := int32(1600)
		if t >= 1 {
			ratio = 0.064
			capVal = 2400
		}
		hpBonus := int32(float64(actor.EffectiveMaxHP()) * ratio)
		if hpBonus > capVal {
			hpBonus = capVal
		}
		flatAdd += hpBonus
		if t >= 2 && actor.EffectiveMaxHP() > 0 {
			hpPct := float64(actor.HP) * 100.0 / float64(actor.EffectiveMaxHP())
			mul *= 1.0 + hpPct*0.003
		}
	}
	// 101001..101003: 对热熔(1)/苍晶(2)/电磁(3)目标伤害提升 15%
	if (target.Element == 1 && rs.CoreSet[101001]) ||
		(target.Element == 2 && rs.CoreSet[101002]) ||
		(target.Element == 3 && rs.CoreSet[101003]) {
		mul *= 1.15
	}
	// 107001 / 108001 受暴击/闪避后下回合增益
	if st := rs.Dodge108001Stacks[actor]; st > 0 {
		mul *= 1.0 + 0.25*float64(st)
	}
	if dmgType == DmgTypeCrit {
		if st := rs.Crit107001Stacks[actor]; st > 0 {
			mul *= 1.0 + 0.25*float64(st)
		}
	}
	return mul, flatAdd
}

// rogueIncomingDRLocked 计算玩家方目标受击时的 Rogue 减伤比例 [0, 0.85]。
func (e *CombatEngine) rogueIncomingDRLocked(target, attacker *CombatFighter) float64 {
	rs := e.rogueMod
	if rs == nil || target == nil || target.Side != e.playerSide {
		return 0
	}
	dr := 0.0
	// 10103: 必杀技可用时获得 8/12% 减伤
	if t, ok := rs.tier(10103); ok {
		if sk3 := target.Skills[3]; sk3 != nil && sk3.CurrentCD <= 0 {
			if t >= 1 {
				dr += 0.12
			} else {
				dr += 0.08
			}
		}
	}
	// 40203: 若场上有敌方处于烧伤，减伤 16/24%
	if t, ok := rs.tier(40203); ok && e.rogueAnyEnemyHasStateLocked(buffStateBurn) {
		if t >= 1 {
			dr += 0.24
		} else {
			dr += 0.16
		}
	}
	// 50104: 自身生命高于 90% 时减伤 10/15%
	if t, ok := rs.tier(50104); ok && target.EffectiveMaxHP() > 0 && target.HP*100 > target.EffectiveMaxHP()*90 {
		if t >= 1 {
			dr += 0.15
		} else {
			dr += 0.10
		}
	}
	// 102001..102003: 受到热熔/苍晶/电磁目标伤害降低 15%
	if attacker != nil && ((attacker.Element == 1 && rs.CoreSet[102001]) ||
		(attacker.Element == 2 && rs.CoreSet[102002]) ||
		(attacker.Element == 3 && rs.CoreSet[102003])) {
		dr += 0.15
	}
	if dr > 0.85 {
		dr = 0.85
	}
	return dr
}

func (e *CombatEngine) rogueAnyEnemyHasStateLocked(stateID int32) bool {
	for _, em := range e.Enemies {
		if em == nil || em.IsDead {
			continue
		}
		for _, b := range em.Buffs {
			if b != nil && b.StateID == stateID {
				return true
			}
		}
	}
	return false
}

// rogueOnHitTakenLocked 在玩家单位受击结算伤害后触发反伤/烧伤/回血/拉条。
func (e *CombatEngine) rogueOnHitTakenLocked(target, attacker *CombatFighter, dmg int32, isAOE, wasCrit, dodged bool) {
	rs := e.rogueMod
	if rs == nil || target == nil || target.Side != e.playerSide {
		return
	}
	if dodged {
		if rs.CoreSet[108001] && rs.Dodge108001Stacks[target] < 4 {
			rs.Dodge108001Stacks[target]++
		}
		return
	}
	if wasCrit && rs.CoreSet[107001] && rs.Crit107001Stacks[target] < 4 {
		rs.Crit107001Stacks[target]++
	}
	if !target.IsDead {
		// 30103: 受击 30/45% 赋予自身防御上升
		if t, ok := rs.tier(30103); ok {
			ch := 30.0
			if t >= 1 {
				ch = 45.0
			}
			if e.rollChanceLocked(target, ch, "rogue:30103:defup") {
				e.rogueApplyStateLocked(target, rogueStateDefUp, 1, target)
			}
		}
		// 30202: 受击推进自身行动条 5%（T1单体/T2群体+5%）
		if t, ok := rs.tier(30202); ok {
			adv := float32(0.05)
			if (t == 1 && !isAOE) || (t >= 2 && isAOE) {
				adv += 0.05
			}
			e.addProceedingLocked(target, adv)
		}
		// 40203 T2: 同时推进自身行动条 6%
		if t, ok := rs.tier(40203); ok && t >= 2 && e.rogueAnyEnemyHasStateLocked(buffStateBurn) {
			e.addProceedingLocked(target, 0.06)
		}
		// 401003: 诅咒奇物：被攻击减少 10% 行动条
		if rs.CoreSet[401003] {
			e.addProceedingLocked(target, -0.10)
		}
		// 50103: 受击后生命低于 50% 恢复 20/30%（每场 1 次）
		if t, ok := rs.tier(50103); ok && !rs.Heal50103Used[target] && target.EffectiveMaxHP() > 0 && target.HP*2 < target.EffectiveMaxHP() {
			rs.Heal50103Used[target] = true
			pct := 0.20
			if t >= 1 {
				pct = 0.30
			}
			e.rogueHealFighterLocked(target, int32(float64(target.EffectiveMaxHP())*pct))
		}
		// 50302: 受击恢复自身 6/10% 最大生命（T2 友方+3%）
		if t, ok := rs.tier(50302); ok {
			pct := 0.06
			if t >= 1 {
				pct = 0.10
			}
			e.rogueHealFighterLocked(target, int32(float64(target.EffectiveMaxHP())*pct))
			if t >= 2 {
				for _, ally := range e.rogueAllyFightersLocked() {
					if ally != target {
						e.rogueHealFighterLocked(ally, int32(float64(target.EffectiveMaxHP())*0.03))
					}
				}
			}
		}
	}

	// 反伤/反击挂烧伤
	if attacker != nil && !attacker.IsDead && dmg > 0 {
		// 30301: 受击对攻击者造成 100/150% 自身防御追加伤害（T3 全敌 75%）
		if t, ok := rs.tier(30301); ok {
			ratio := 1.0
			if t == 1 {
				ratio = 1.5
			}
			if t >= 3 {
				refDmg := int32(float64(target.EffectiveDef()) * 0.75)
				for _, em := range e.Enemies {
					if em != nil && !em.IsDead {
						e.rogueApplyDirectDamageLocked(em, refDmg)
					}
				}
			} else {
				e.rogueApplyDirectDamageLocked(attacker, int32(float64(target.EffectiveDef())*ratio))
			}
		}
		// 50301: 反射 15/25% 受到伤害
		if t, ok := rs.tier(50301); ok {
			ratio := 0.15
			if t >= 3 {
				ratio = 0.25
			}
			e.rogueApplyDirectDamageLocked(attacker, int32(float64(dmg)*ratio))
		}
		// 103002: 我方防卫职业承受伤害 20% 回敬对手
		if rs.CoreSet[103002] {
			if cfg := config.GetConfigManager(); cfg != nil {
				if ag, ok := cfg.GetArmorGirl(target.ID); ok && ag != nil && ag.Career == 2 {
					e.rogueApplyDirectDamageLocked(attacker, int32(float64(dmg)*0.20))
				}
			}
		}
		// 40205: 受击 70/100% 对攻击者造成烧伤（每回合1次，T2不限）
		if t, ok := rs.tier(40205); ok {
			if t >= 2 || rs.BurnCounter40205Rd[target] != e.Round {
				ch := 70.0
				if t >= 1 {
					ch = 100.0
				}
				if e.rollChanceLocked(target, ch, "rogue:40205:burn") {
					rs.BurnCounter40205Rd[target] = e.Round
					e.rogueApplyStateLocked(attacker, buffStateBurn, 1, target)
				}
			}
		}
	}
}

func (e *CombatEngine) rogueApplyDirectDamageLocked(tgt *CombatFighter, dmg int32) {
	if tgt == nil || tgt.IsDead || dmg <= 0 {
		return
	}
	tgt.HP -= dmg
	if tgt.HP <= 0 {
		tgt.HP = 0
		tgt.IsDead = true
	}
}

// rogueOnPostCastLocked 在施法收尾（清零 Proceeding 之后）结算全部施法后及回合结束 Rogue 效果。
func (e *CombatEngine) rogueOnPostCastLocked(actor *CombatFighter, sk *CombatSkill, targets []*CombatFighter, directKills int32, isExtraAction bool, critOccurred bool) {
	rs := e.rogueMod
	if rs == nil || actor == nil || actor.Side != e.playerSide {
		return
	}
	isBasic := sk != nil && sk.Index == 1
	isAttackSkill := len(targets) > 0 && (sk == nil || !sk.Heals)

	// 10104..10302: 非普攻技能后效果
	if !isBasic && !actor.IsDead {
		if t, ok := rs.tier(10104); ok {
			adv := float32(0.08)
			if t >= 1 {
				adv = 0.12
			}
			e.addProceedingLocked(actor, adv)
		}
		if t, ok := rs.tier(10105); ok {
			ratio := 0.50
			if t >= 1 {
				ratio = 0.75
			}
			sh := int32(float64(actor.EffectiveAtk()) * ratio)
			if sh > 0 {
				e.applyBuffLocked(actor.Side, actor.Position, ShieldBuffSpec(buffStateShield, 1, sh, "rogue:10105"))
			}
		}
		if t, ok := rs.tier(10106); ok {
			pbRatio := float32(0.10)
			if t >= 1 {
				pbRatio = 0.15
			}
			for _, tgt := range targets {
				if tgt != nil && !tgt.IsDead && tgt.Side != actor.Side {
					e.addProceedingLocked(tgt, -pbRatio)
				}
			}
		}
		if t, ok := rs.tier(10201); ok {
			dur := int32(1)
			if t == 1 {
				dur = 2
			}
			e.rogueApplyStateLocked(actor, rogueStateEffUp, dur, actor)
			if t >= 2 {
				e.rogueApplyStateLocked(actor, rogueStateHitUp, 1, actor)
			}
		}
		if t, ok := rs.tier(10202); ok {
			if t >= 2 {
				e.rogueApplyStateLocked(actor, rogueStateSpdUpL, 1, actor)
			} else {
				dur := int32(1)
				if t == 1 {
					dur = 2
				}
				e.rogueApplyStateLocked(actor, rogueStateSpdUp, dur, actor)
			}
		}
		if t, ok := rs.tier(10203); ok {
			dur := int32(1)
			if t == 1 {
				dur = 2
			}
			e.rogueApplyStateLocked(actor, rogueStateAtkUp, dur, actor)
			if t >= 2 {
				e.rogueApplyStateLocked(actor, rogueStateCritUp, 1, actor)
			}
		}
		if t, ok := rs.tier(10204); ok {
			if t >= 2 {
				e.rogueApplyStateLocked(actor, rogueStateDefUpL, 1, actor)
			} else {
				dur := int32(1)
				if t == 1 {
					dur = 2
				}
				e.rogueApplyStateLocked(actor, rogueStateDefUp, dur, actor)
			}
		}
		if t, ok := rs.tier(10205); ok {
			dur := int32(1)
			if t == 1 {
				dur = 2
			}
			e.rogueApplyStateLocked(actor, rogueStatePierce, dur, actor)
			if t >= 2 {
				e.rogueApplyStateLocked(actor, rogueStateCritDmgUp, 1, actor)
			}
		}
		if t, ok := rs.tier(10301); ok {
			add := int32(1)
			if t == 1 {
				add = 2
			}
			cur := rs.EmpowerStacks[actor] + add
			if cur > 5 {
				cur = 5
			}
			rs.EmpowerStacks[actor] = cur
		}
		if t, ok := rs.tier(10302); ok {
			chance := 50.0
			cdDec := int32(2)
			if t == 2 {
				chance = 100.0
			} else if t >= 3 {
				cdDec = 5
			}
			if (!isExtraAction || t == 1) && e.rollChanceLocked(actor, chance, "rogue:10302:cd") {
				if sk3 := actor.Skills[3]; sk3 != nil {
					sk3.CurrentCD -= cdDec
					if sk3.CurrentCD < 0 {
						sk3.CurrentCD = 0
					}
				}
			}
		}
		// 103003: 我方战术职业释放非普攻后推进我方全体行动条 20%
		if rs.CoreSet[103003] {
			if cfg := config.GetConfigManager(); cfg != nil {
				if ag, ok := cfg.GetArmorGirl(actor.ID); ok && ag != nil && ag.Career == 4 {
					for _, ally := range e.rogueAllyFightersLocked() {
						e.addProceedingLocked(ally, 0.20)
					}
				}
			}
		}
	} else if isBasic && !actor.IsDead {
		if t, ok := rs.tier(10301); ok && t >= 3 {
			cur := rs.EmpowerStacks[actor] + 1
			if cur > 5 {
				cur = 5
			}
			rs.EmpowerStacks[actor] = cur
		}
	}

	// 103001: 攻击击杀目标后为自身清空全部冷却
	if rs.CoreSet[103001] && directKills > 0 && !actor.IsDead {
		for _, s := range actor.Skills {
			if s != nil {
				s.CurrentCD = 0
			}
		}
	}

	// 20201 / 20203 / 20204: 额外行动推进/回血
	if isExtraAction && !actor.IsDead {
		if t, ok := rs.tier(20201); ok {
			adv := float32(0.05)
			if t >= 1 {
				adv = 0.08
			}
			if t >= 2 && critOccurred {
				adv += 0.05
			}
			e.addProceedingLocked(actor, adv)
		}
		if t, ok := rs.tier(20203); ok && (!e.executingCounter || t >= 2) {
			pct := 0.16
			if t >= 1 {
				pct = 0.24
			}
			e.rogueHealFighterLocked(actor, int32(float64(actor.EffectiveAtk())*pct))
		}
		if t, ok := rs.tier(20204); ok && e.executingCounter {
			pct := 0.05
			if t >= 1 {
				pct = 0.08
			}
			e.rogueHealFighterLocked(actor, int32(float64(actor.EffectiveMaxHP())*pct))
		}
	}

	// 20205: 暴击时 50/75% 推进全体行动条 5/8%（每回合1次）
	if t, ok := rs.tier(20205); ok && critOccurred && rs.Crit20205LastRd != e.Round {
		rs.Crit20205LastRd = e.Round
		ch := 50.0
		if t >= 2 {
			ch = 75.0
		}
		adv := float32(0.05)
		if t >= 1 {
			adv = 0.08
		}
		if e.rollChanceLocked(actor, ch, "rogue:20205:adv") {
			for _, ally := range e.rogueAllyFightersLocked() {
				e.addProceedingLocked(ally, adv)
			}
		}
	}

	// 攻击敌方后附带减益/推条/回血（30302, 30303, 40105, 40106, 40206, 40302, 50302 T3）
	if isAttackSkill && !actor.IsDead {
		if t, ok := rs.tier(30302); ok {
			ratio := 1.0
			if t == 1 {
				ratio = 1.5
			}
			extra := int32(float64(actor.EffectiveDef()) * ratio)
			if t >= 3 {
				extra = int32(float64(actor.EffectiveDef()) * 0.75)
				for _, em := range e.Enemies {
					if em != nil && !em.IsDead {
						e.rogueApplyDirectDamageLocked(em, extra)
					}
				}
			} else if len(targets) > 0 && targets[0] != nil && !targets[0].IsDead && targets[0].Side != actor.Side {
				e.rogueApplyDirectDamageLocked(targets[0], extra)
			}
		}
		if t, ok := rs.tier(30303); ok && actor.Shield > 0 {
			ratio := 1.0
			if t == 1 {
				ratio = 1.5
			} else if t == 2 {
				ratio = 3.0
			}
			extra := int32(float64(actor.Shield) * ratio)
			if t >= 3 {
				extra = int32(float64(actor.Shield) * 0.75)
				for _, em := range e.Enemies {
					if em != nil && !em.IsDead {
						e.rogueApplyDirectDamageLocked(em, extra)
					}
				}
			} else if len(targets) > 0 && targets[0] != nil && !targets[0].IsDead && targets[0].Side != actor.Side {
				e.rogueApplyDirectDamageLocked(targets[0], extra)
			}
			if t == 2 && actor.Shield > 0 {
				actor.Shield = 0
				actor.ShieldBuffBacked = 0
				e.clipShieldBuffsLocked(actor)
				e.queueBuffEffectLocked(buffEffectWire{
					Side:     string(actor.Side),
					Pos:      actor.Position,
					EffectID: PseudoBuffEffectShield,
					Param1:   0,
				})
			}
		}
		if t, ok := rs.tier(50302); ok && t >= 3 {
			e.rogueHealFighterLocked(actor, int32(float64(actor.EffectiveMaxHP())*0.06))
		}
		for _, tgt := range targets {
			if tgt == nil || tgt.Side == actor.Side {
				continue
			}
			if t, ok := rs.tier(40105); ok && !tgt.IsDead {
				ch := 50.0
				if t >= 1 {
					ch = 75.0
				}
				if e.rollChanceLocked(actor, ch, "rogue:40105:resdown") {
					e.rogueApplyStateLocked(tgt, rogueStateResDown, 1, actor)
				}
			}
			hasDOT := fighterHasAnyState(tgt, buffStateBurn, buffStateElectric, buffStateCorrosion)
			if hasDOT {
				if t, ok := rs.tier(40106); ok && !tgt.IsDead {
					pb := float32(0.05)
					if t >= 1 {
						pb = 0.08
					}
					e.addProceedingLocked(tgt, -pb)
				}
				if t, ok := rs.tier(40206); ok {
					if t >= 2 {
						e.rogueApplyStateLocked(actor, rogueStateHot, 1, actor)
					} else {
						pct := 0.05
						if t == 1 {
							pct = 0.08
						}
						e.rogueHealFighterLocked(actor, int32(float64(actor.EffectiveMaxHP())*pct))
					}
				}
			}
			if fighterHasAnyState(tgt, buffStateBurn) {
				if t, ok := rs.tier(40302); ok {
					if !tgt.IsDead {
						det := int32(float64(actor.EffectiveAtk()) * 0.45)
						if t >= 1 {
							det = int32(float64(actor.EffectiveAtk()) * 0.70)
						}
						e.rogueApplyDirectDamageLocked(tgt, det)
					}
					if t >= 2 && rs.BurnAtkStacks[actor] < 10 {
						rs.BurnAtkStacks[actor]++
					}
				}
			}
		}
	}

	// 非攻击技能后（50203, 401005）
	if !isAttackSkill && !isExtraAction {
		if t, ok := rs.tier(50203); ok {
			thresh := int32(80)
			if t >= 1 {
				thresh = 70
			}
			allAbove := true
			allies := e.rogueAllyFightersLocked()
			for _, f := range allies {
				if f.EffectiveMaxHP() > 0 && f.HP*100 < f.EffectiveMaxHP()*thresh {
					allAbove = false
					break
				}
			}
			if allAbove {
				for _, f := range allies {
					e.rogueApplyStateLocked(f, rogueStateDmgReduce, 2, actor)
					if t >= 2 {
						e.rogueApplyStateLocked(f, rogueStateResUp, 2, actor)
					}
				}
			}
		}
		if rs.CoreSet[401005] {
			for _, f := range e.rogueAllyFightersLocked() {
				loss := int32(float64(f.HP) * 0.15)
				if loss > 0 && f.HP > loss {
					f.HP -= loss
				} else if loss > 0 {
					f.HP = 1
				}
			}
		}
	}

	// 常规回合结束结算（30201, 30203, 50105, 50202, 103004, 401001）
	if !isExtraAction && !actor.IsDead {
		if t, ok := rs.tier(30201); ok {
			var sh int32
			if t >= 2 {
				sh = int32(float64(actor.EffectiveMaxHP())*0.20 + float64(actor.EffectiveDef())*0.20)
			} else if t == 1 {
				sh = int32(float64(actor.EffectiveDef()) * 0.75)
			} else {
				sh = int32(float64(actor.EffectiveDef()) * 0.50)
			}
			if sh > 0 {
				e.applyBuffLocked(actor.Side, actor.Position, ShieldBuffSpec(buffStateShield, 1, sh, "rogue:30201"))
			}
		}
		if t, ok := rs.tier(30203); ok {
			ch := 70.0
			stID := rogueStateDefUp
			if t == 1 {
				ch = 100.0
			} else if t >= 2 {
				stID = rogueStateDefUpL
			}
			if e.rollChanceLocked(actor, ch, "rogue:30203:defup") {
				e.rogueApplyStateLocked(actor, stID, 1, actor)
			}
		}
		if t, ok := rs.tier(50105); ok {
			pct := 0.05
			if t >= 1 {
				pct = 0.08
			}
			e.rogueHealFighterLocked(actor, int32(float64(actor.EffectiveMaxHP())*pct))
		}
		if t, ok := rs.tier(50202); ok {
			thresh := int32(90)
			cdTurns := int32(2)
			if t >= 1 {
				thresh = 70
			}
			if t >= 2 {
				cdTurns = 1
			}
			if actor.EffectiveMaxHP() > 0 && actor.HP*100 > actor.EffectiveMaxHP()*thresh {
				last := rs.Cleanse50202Turn[actor]
				if last == 0 || rs.RoundTurnCounter-last >= cdTurns {
					if e.rogueCleanseOneDebuffLocked(actor) {
						rs.Cleanse50202Turn[actor] = rs.RoundTurnCounter
					}
				}
			}
		}
		if rs.CoreSet[103004] {
			if cfg := config.GetConfigManager(); cfg != nil {
				if ag, ok := cfg.GetArmorGirl(actor.ID); ok && ag != nil && ag.Career == 5 {
					for _, ally := range e.rogueAllyFightersLocked() {
						e.rogueHealFighterLocked(ally, int32(float64(ally.EffectiveMaxHP())*0.10))
					}
				}
			}
		}
		if rs.CoreSet[401001] && e.rollChanceLocked(actor, 50.0, "rogue:401001:atkdown") {
			e.rogueApplyStateLocked(actor, rogueStateAtkDown, 1, actor)
		}
	}
	// 消费暴击/闪避临时层
	if !isExtraAction {
		delete(rs.Crit107001Stacks, actor)
		delete(rs.Dodge108001Stacks, actor)
	}
	_ = (*pb.BattleStart_S2C_Push)(nil)
}

func fighterHasAnyState(f *CombatFighter, ids ...int32) bool {
	if f == nil {
		return false
	}
	for _, b := range f.Buffs {
		if b == nil {
			continue
		}
		for _, id := range ids {
			if b.StateID == id {
				return true
			}
		}
	}
	return false
}

func (e *CombatEngine) rogueCleanseOneDebuffLocked(f *CombatFighter) bool {
	if f == nil || len(f.Buffs) == 0 {
		return false
	}
	mgr := config.GetConfigManager()
	for i := len(f.Buffs) - 1; i >= 0; i-- {
		b := f.Buffs[i]
		if b == nil {
			continue
		}
		isDebuff := b.EffectID < 0
		if mgr != nil {
			if st, ok := mgr.GetBuffState(b.StateID); ok && st != nil && st.Type == 2 {
				isDebuff = true
			}
		}
		if isDebuff {
			f.Buffs = append(f.Buffs[:i], f.Buffs[i+1:]...)
			return true
		}
	}
	return false
}
