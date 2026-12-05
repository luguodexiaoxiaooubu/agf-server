package config

// t296：墨刺 15017901 的「逐级目标范围」原规则。
//
// 配表事实（server 版 = 服务端实际加载源，且与 client_dump/configs_lua 原始 Lua 互证）：
//   - Skilloverview 15017901（原始 Lua SkilloverviewData_Xls.lua:1210）：note「金枪乌贼墨菲1技能」、
//     skillPos=1、**targetNum=1**，levelN = {1101791x, 1101792x}（每级两族 sum）。
//   - Skillsum 11017910..11017915（note「金枪乌贼墨菲1技能」族）：targetOnly=1、**targetAmount=1（单体）**，
//     floorBranch 13017910..13017915；blackScreen=0、markType=0、动作 Scene_RoleAG_Group_Animation_3/4。
//   - Skillsum 11017920..11017925（note「金枪乌贼墨菲2技能」族）：targetOnly=0、**targetAmount=-1（全体）**，
//     floorBranch 13017920..13017925；blackScreen=0.5、markType=1、动作 …_6/_7。
//   - 原文 I18n 六级一致写「对**单体**敌方目标造成 X% 攻击力的伤害。有 P% 的概率…〈防御力下降〉，持续 2 回合。」
//     而「将〈墨刺〉强化为对全体敌方目标造成伤害」只出现在 15017902/15017904〈共振〉的条件句里。
//
// 结论（原规则）：常态墨刺 = 单体族（1101791x / 1301791x）；全体族（1101792x / 1301792x）属
// 「唤醒处于冷却中」时由〈共振〉触发的强化态，由战斗侧按条件切换（combat/ink_scope_t296.go）。
// ResolveSkill 原先「只取 levelN 第一个 sum」恰好命中全体族（因为 levelN 把 2 技能族写在最前面），
// 这是本题「墨刺打全体」的真正根因；此处只做**本技能的逐级映射**，不改多 sum 的通用口径。

// t296InkOverview 墨刺 overview id。
const t296InkOverview int32 = 15017901

// t296InkNormalSums 常态（单体）逐级 Skillsum id。
var t296InkNormalSums = map[int32]int32{
	1: 11017910,
	2: 11017911,
	3: 11017912,
	4: 11017913,
	5: 11017914,
	6: 11017915,
}

// t296InkStrongSums 强化（全体）逐级 Skillsum id，只有〈共振〉冷却窗口内才使用。
var t296InkStrongSums = map[int32]int32{
	1: 11017920,
	2: 11017921,
	3: 11017922,
	4: 11017923,
	5: 11017924,
	6: 11017925,
}

// T296InkNormalSumFor 取墨刺该级的常态（单体）Skillsum id；非墨刺或超等级返回 false（fail-closed）。
func T296InkNormalSumFor(overviewID int32, level int32) (int32, bool) {
	if overviewID != t296InkOverview {
		return 0, false
	}
	id, ok := t296InkNormalSums[level]
	return id, ok
}

// T296InkStrongSumFor 取墨刺该级的强化（全体）Skillsum id；非墨刺或超等级返回 false。
func T296InkStrongSumFor(overviewID int32, level int32) (int32, bool) {
	if overviewID != t296InkOverview {
		return 0, false
	}
	id, ok := t296InkStrongSums[level]
	return id, ok
}
