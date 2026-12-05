package combat

import (
	"regexp"

	"server/config"
)

// t103 / 15009302（黄珀骑士艾卡西亚_2技能，isPassive=1, skillPos=2, maxLevel=6）
// 原文逐级（I18n Skilloverview_lv{1..6}Desc_15009302）：
//
//	艾卡西亚的最大生命值提高 10/10/15/15/20/20% ，并为友军分担 8/10/10/13/13/16% 伤害。
//
// 配表：lvNPassive = 50093220 / 50093221 / 50093221 / 50093222 / 50093222 / 50093223，
// 四个 state 实测全是**裸标记**（bsInfluence=0, bsType=0, buffItemShow=0, bsAddEffect=0），
// 引擎当前**没有任何** maxHP 或伤害分担实现 ⇒ 两句都必须按技能 id + 等级从原文取数实现。
// （这也印证 L2=L3、L4=L5 共用同一 state 与原文数值分段一致：10/10、15/15、20。）
const t103Passive09302 int32 = 15009302

// reT103MaxHPPct 第 1 句「最大生命值提高 N%」。
var reT103MaxHPPct = regexp.MustCompile(`最大生命值提高\s*([0-9]+(?:\.[0-9]+)?)\s*%`)

// reT103AllySharePct 第 2 句「为友军分担 N% 伤害」。
var reT103AllySharePct = regexp.MustCompile(`为友军分担\s*([0-9]+(?:\.[0-9]+)?)\s*%\s*伤害`)

// t103MaxHPPct 第 1 句的持有者最大生命值百分比（未持有/超等级 ⇒ false）。
func t103MaxHPPct(f *CombatFighter) (float64, bool) {
	return t103PassivePct(f, t103Passive09302, reT103MaxHPPct)
}

// t103AllySharePct 第 2 句的分担百分比（未持有/超等级 ⇒ false）。
func t103AllySharePct(f *CombatFighter) (float64, bool) {
	return t103PassivePct(f, t103Passive09302, reT103AllySharePct)
}

// b26KyokoShareInt 是 15401602「杏子2技能」第一句「为友军分担 N% 伤害」的技能 ID。
//
// 保留此常量：既有测试/读取点按它取基础 ID；觉醒变体另立常量，不重命名、不合并语义。
const b26KyokoShareInt int32 = 15401602

// b29KyokoShareAwakeInt 是同一技能槽的**觉醒替换行**（AwakeData_Xls id=4001603，
// agId=10040016、main="skill"、mainNum=[15401602,15401604]），原文第一句同为
// 「为友军分担 N% 伤害」，六级 12/13/14/16/18/20 与基础同值（I18n 六行实读）。
const b29KyokoShareAwakeInt int32 = 15401604

// b26KyokoSharePct 15401602 第一句的分担百分比（原文六级 12/13/14/16/18/20）。
//
// 与 t103AllySharePct **完全同口径**：复用 t103PassivePct —— 精确 ovID、当级原文（t35TextNum，
// 不近填、不回落 L1）、maxLevel 截断、1..100 范围。这里只做**取数**，不改任何分担语义：
// 排序（Position 升序）、只挂主链伤害入口、受击者少扣/分担者走 t85ApplyProtectorDamageLocked、
// 死亡登记与 6018 现状口径全部沿用既有实现。
func b26KyokoSharePct(f *CombatFighter) (float64, bool) {
	// B29：觉醒替换行会把 S2 槽的 15401602 换成 15401604（存档层 ag_awake_normalize.go
	// 幂等替换，战斗层不映射）。这里只把「精确 ID」枚举成两个，仍逐个走
	// t103PassivePct 的精确等级/当前槽位/maxLevel 防线；实际替换只会命中一个 ID，
	// 因此不做双持叠加、不取大、不造可变全局集合。
	for _, ovID := range [2]int32{b26KyokoShareInt, b29KyokoShareAwakeInt} {
		if pct, ok := t103PassivePct(f, ovID, reT103AllySharePct); ok {
			return pct, true
		}
	}
	return 0, false
}

// t103PassivePct 在持有者的技能槽里找该被动，按**当前等级**从原文取数值；不近填、不套家族。
func t103PassivePct(f *CombatFighter, ovID int32, re *regexp.Regexp) (float64, bool) {
	if f == nil {
		return 0, false
	}
	mgr := config.GetConfigManager()
	for _, sk := range f.Skills {
		if sk == nil || sk.OverviewID != ovID {
			continue
		}
		// 合法等级门：超过配表 maxLevel 的等级一律不解析。实测 15009302 的 L7
		// 在 I18n 里并没有 lv7Desc 键，但文本检索会回落到别的等级文本（近填风险）——
		// 这正是"不得近填/下拉到别的 level"要防的情形，所以在源头按 maxLevel 截断。
		if mgr != nil {
			if ov, ok := mgr.GetSkillOverview(ovID); ok && ov != nil && sk.SkillLevel > ov.MaxLevel {
				return 0, false
			}
		}
		if pct, ok := t35TextNum(sk.OverviewID, sk.SkillLevel, re); ok && pct > 0 && pct <= 100 {
			return pct, true
		}
		return 0, false
	}
	return 0, false
}

// t103SyncHPForMaxHP 把「最大生命值提高 N%」同步到当前生命：按**同一比例**放大 HP，
// 保持血量百分比（满血单位仍满血，残血单位保持比例），并把上限钳到 EffectiveMaxHP。
//
// 为什么必须在装配期做：面板 MaxHP 不含本被动（它在战斗内 EffectiveMaxHP 里生效），
// 若不同步，满血单位会以 HP=面板值 对上 EffectiveMaxHP=面板×(1+N%) ⇒ 客户端的血条/
// 残血判定凭空少一截（"无故残血"）。幂等：只对同一单位做一次（换波重挂不清标记）。
// **未知边界**：原版"最大生命提高"在入场时的 HP 同步顺序没有客户端/协议直接证据，
// 这里采用"按比例保持血量百分比"这一与既有 EffectiveMaxHP 语义自洽的工程约定，未伪称原版时序。
func t103SyncHPForMaxHP(f *CombatFighter) {
	if f == nil || f.t103HPSynced != 0 {
		return
	}
	pct, ok := t103MaxHPPct(f)
	if !ok {
		return
	}
	f.t103HPSynced = 1
	hp := int32(float64(f.HP) * (1.0 + pct/100.0))
	if max := f.EffectiveMaxHP(); hp > max {
		hp = max
	}
	if hp < 1 {
		hp = 1
	}
	f.HP = hp
}

// t103AlliesLocked 返回与 target 同侧、存活、且不是本人的其他单位（按 Position 升序，
// 保证多人分担时结算顺序确定可复现）。
func (e *CombatEngine) t103AlliesLocked(target *CombatFighter) []*CombatFighter {
	if e == nil || target == nil {
		return nil
	}
	src := e.Players
	if target.Side == SideEnemy {
		src = e.Enemies
	}
	out := make([]*CombatFighter, 0, len(src))
	for pos := int32(1); pos <= 6; pos++ {
		f := src[pos]
		if f == nil || f == target || f.IsDead {
			continue
		}
		out = append(out, f)
	}
	return out
}

// t103AllyShareDamageLocked 15009302 第 2 句「为友军分担 8/10/10/13/13/16% 伤害」。
//
// 语义（原文已明确的部分）：同伴受到的伤害，由持有该被动的友军按等级百分比**分担**，
// 即受击者少承受 share、分担者承受 share。份额按持有者**当前等级**原文值取（不套家族、不近填）。
//
// 工程约定（原文未写、必须区分开，不能当原版证据）：
//  1. share = floor(dmg × pct/100)；为 0 时不分担（不把小额伤害抬成 1 点，避免凭空放大伤害）。
//  2. 多个持有者：按 Position 升序依次分担，合计不超过当前余量（原文只给单人份额，无叠加规则）。
//  3. 分担者自身走既有 t85ApplyProtectorDamageLocked（盾→免疫/无敌→扣血/致死），
//     与 5053 援护的"分担者是真正受到伤害的一方"口径一致；顺序是 5053 先、本被动后。
//  4. 与既有 5053 一致只挂**主链**伤害入口（engine_skill.go）；DOT/反伤/追加是否属"受到伤害"
//     沿用 t71 §9.1/§9.3 的既有边界，不在此扩张。
//
// 不复用 5053（一次性 20%、指定目标、按标消费）；本被动是常驻、按等级%、对全体友军。
func (e *CombatEngine) t103AllyShareDamageLocked(target *CombatFighter, dmg int32) int32 {
	d, _ := e.t103AllyShareDamageLockedEcho(target, dmg, nil, 0)
	return d
}

// t103AllyShareDamageLockedEcho 是同一分担结算的「带 6018 echo」形态：语义、顺序、余额与
// t103AllyShareDamageLocked **完全一致**，只是可选地把「分担者实际掉的 HP/盾」记进
// res.ShareEchoes（res == nil ⇒ 完全等价旧行为，旧直接调用点不受影响）。
//
// echo 只对 B26 新增的 15401602 候选记录（b26KyokoSharePct 命中支）：15009302 / 15100311 族
// 的分担**不产生** echo，本函数不改它们的任何行为。
//
// 值不是 raw share：真实生效量由 t85ApplyProtectorDamageLocked 决定（设备型支援免伤/普通无敌
// 整段跳过；否则先扣盾再扣血，可能致死）。因此这里记实际 HP+盾变化；实际为 0 ⇒ 不产生 echo。
// 受击者少扣（dmg -= share）保持旧策略，不因 echo 改变。
//
// 第二个返回值是**本目标**因 15401602 分担而少扣的合计份额（kyokoReduce，与分担者是否免伤无关：
// 受击者仍按旧策略少扣）。6018 的 FinalValue 取的是 caller 的 reported，调用方必须用它同步
// FinalValue/段值，否则出现「真实 HP 按分担后掉、客户端按分担前掉」（GO1 实测 19 vs 17）。
// 旧族（15009302 / 15100311 / 15014402）不计入 kyokoReduce ⇒ 调用方对它们零影响。
func (e *CombatEngine) t103AllyShareDamageLockedEcho(target *CombatFighter, dmg int32, res *SkillExecutionResult, dmgType int32) (int32, int32) {
	if e == nil || target == nil || dmg <= 0 {
		return dmg, 0
	}
	kyokoReduce := int32(0)
	for _, holder := range e.t103AlliesLocked(target) {
		// t182：取数口改为「按受击者」——15014402「使 1 号位的友军为 4 号位的友军分担 N% 伤害」
		// 是**位置限定**写法，必须知道受击者位置才能判；15009302/15100311 族行为不变。
		pct, ok := e.t182SharePctWithEngineLocked(holder, target)
		if !ok {
			continue
		}
		share := int32(float64(dmg) * pct / 100.0)
		if share <= 0 {
			continue
		}
		if share > dmg {
			share = dmg
		}
		// B26 + Phase1C P1-9：统一走 t85ApplyProtectorDamageWithEchoLocked 同步 ShareEchoes 与 DeadUnits（不重复写）。
		// originPos=0：t103/B26 团队分担不参与「援护格挡」换位演出（#25 白名单只认 5053/5060）。
		_, b26KyokoHolder := b26KyokoSharePct(holder)
		e.t85ApplyProtectorDamageWithEchoLocked(holder, share, res, dmgType, 0)
		if b26KyokoHolder {
			kyokoReduce += share // 受击者少扣的份额（分担者免伤也照旧少扣，保持旧策略）
		}
		dmg -= share
		if dmg <= 0 {
			return 0, kyokoReduce
		}
	}
	return dmg, kyokoReduce
}
