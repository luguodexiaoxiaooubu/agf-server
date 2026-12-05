package combat

import "server/config"

// t261：原始「隐匿」状态（BuffstateData bsInfluence=5005）的**目标可选性**与**范围攻击减伤**语义。
//
// 【原证（配表实查，tools/query_config.py；不是字典推测）】
//   - ItemshowData 50999505（name=隐匿，icon=buff_hidden，type=18）：
//     description = 「多个目标时无法被选中，受到范围攻击伤害降低50%」。
//   - ItemshowData 50999555（name=隐匿，icon=buff_hidden_unchanging，type=18）：
//     description = 「多个目标时无法被选中，受到范围攻击伤害降低50%，不能被解除」
//     ⇒ 与 50999505 的唯一差异就是「不能被解除」。
//   - BuffstateData 里 bsInfluence=5005 的行（50999003 / 50033250 / 50036310 / 50036831 / 50036834 …）
//     全部 buffItemShow=50999505、bsIcon=buff_hidden、bsType=1；
//     40900411 是 bsType=0 / buffItemShow=50999555 / bsIcon=buff_hidden_unchanging ⇒ **不可解除变体**。
//     全表 bsInfluence=5005 只有隐匿这一族，没有别的语义占用该码。
//   - 客户端（work/device_lua_all，已核对版本）：
//     CombatMainController.OnSelectSkill 1883-1911 与 OnSelectTarget 1917-1941 只把 targetpos
//     原样交给服务端（`SocketReqCenter.SendMsg_RoundSkill(actorid, targetpos, skillindex, requestedround)`）；
//     可选目标高亮完全来自**服务端下发的 marklist**（RefreshUIMark 284-350：
//     `if currentskill.marklist[k] then v:ShowMark(true, …) else v:ShowMark(false, 0)`）；
//     CombatRoleUIBase._OnTargetClick 192-194 只转发 `_param._self.serverpos`。
//     ⇒ 「无法被选中」必须由服务端权威裁决：服务端改 marklist 同时覆盖玩家点选与 AI 指定。
//   - 承伤侧：CombatActorBase.OnHit 1024-1090 逐条读 targetlist 的 stagedmgvalue(=FinalValue) 结算，
//     本文件的 50% 在引擎减伤乘区里改 dmg 并同步 FinalValue/SegValues（同既有减伤口径）。
//
// 【与 221 本体的边界】15022102/105/106 三条被动的影响码是 5098 / 20001，**不是** 5005；
// 221 的 A9「不会被敌方指定为攻击目标」由 t245NoDesignation / t245DesignationPoolLocked 按 221
// 自身子句消费，不获得本文件的 AOE-50%、也不获得「不能被解除」语义（见 TestT261A9NotHidden）。

const (
	// t261HiddenInfluence 是「隐匿」的语义键（BuffstateData.bsInfluence）。
	t261HiddenInfluence int32 = 5005
)

// t261StateInfluence 取某个 buff 状态的影响码；配置管理器不可用或查无此行时返回 0。
func t261StateInfluence(stateID int32) int32 {
	mgr := config.GetConfigManager()
	if mgr == nil {
		return 0
	}
	if cfg, ok := mgr.GetBuffState(stateID); ok && cfg != nil {
		return cfg.Influence
	}
	return 0
}

// t261IsHiddenStateID 判定某个状态 id 是否属于隐匿族（influence 5005）。
// 兼容夹具直接写入影响码 5005 的写法（与 isDowntimeBuffState 等既有口径一致）。
func t261IsHiddenStateID(stateID int32) bool {
	if stateID == t261HiddenInfluence {
		return true
	}
	return t261StateInfluence(stateID) == t261HiddenInfluence
}

// t261IsHidden 报告单位**当前**是否处于有效隐匿（身上有 influence 5005 的状态）。
// 寿命语义沿用 CombatBuff：Duration<=0 是永久状态（配表施加的隐匿是 d=2 的有限状态），
// 因此「到期」由引擎既有的 tick 移除表达——buff 不在了就不再隐藏，这里不做额外推断。
func t261IsHidden(f *CombatFighter) bool {
	if f == nil || f.IsDead {
		return false
	}
	for _, b := range f.Buffs {
		if b != nil && t261IsHiddenStateID(b.StateID) {
			return true
		}
	}
	return false
}

// t261MaskHiddenPositions 从**可选域**里剔除隐匿持有者（原文「多个目标时无法被选中」）。
//
// 语义（不编新规则）：
//   - 只有「除隐匿持有者之外还有可攻击/可指定的存活目标」时，隐匿者才不可被选中 —— 这就是
//     原文「多个目标时」的条件；残局里只剩它一个时仍可被选中（不把隐匿做成无敌）。
//   - 全员都是隐匿（不存在「其它可选目标」）时原池返回：条件不成立，不剔除。
//   - 死亡判定用战斗单位既有的 IsDead 事实，因此击杀/复活后下一次调用即时变化（无缓存）。
//   - 只影响**单目标可选域**（marklist 高亮、单目标锚点/指定）；**不改**全体技的目标展开，
//     所以不会把「范围攻击打一人」改成单体，也不会让范围技漏打隐匿者。
func t261MaskHiddenPositions(pool map[int32]*CombatFighter) map[int32]*CombatFighter {
	if len(pool) == 0 {
		return pool
	}
	alive, others := 0, 0
	for _, u := range pool {
		if u == nil || u.IsDead {
			continue
		}
		alive++
		if !t261IsHidden(u) {
			others++
		}
	}
	if alive <= 1 || others == 0 {
		return pool
	}
	out := make(map[int32]*CombatFighter, len(pool))
	for pos, u := range pool {
		if u != nil && !u.IsDead && t261IsHidden(u) {
			continue
		}
		out[pos] = u
	}
	return out
}
