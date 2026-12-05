package combat

// t78 —— 原文具名反解（名称 → 技能 overview id）。
//
// 纪律（与 t50/t125 已审口径一致，且更严）：
//  1. 候选来源三路并取：
//       · config.SkillIDsByExactName（t50 公共 API，配表 skillName）；
//       · skilltext.SkillIDsByName（t78 新增，I18n skillName/actionName 原文列）；
//       · t125ResolveNamedSkill（t125 已审同角色族收窄，只要它在持有者槽位上给出 id）。
//     I18n 必须参与：15014402「砰砰咚咚！」/15012403「光火流离」的配表 skillName 是空串，
//     只查 config 会得到 0 候选（t78 实测），那是**缺名称源**，不是「原无载体」。
//  2. 候选必须与**当前持有者自己的技能表**求交（owner 守恒）：原文里的名字只用于
//     持有者自身技能，绝不跨单位借技能。
//  3. 交集 == 1 才允许执行；0 个（not held）/ >1 个（multi）一律保留 unknown，不猜、
//     不按 id 最小者硬选、不造白名单。
//
// 与 t173 的 t173NamedSkillIDs 关系：那是 t173 自己的**单条硬编码**（只服务「以牙还牙」
// 冷却句），本文件不复用它、也不扩写它；t78 一律走上面的通用反解。

import (
	"sort"

	"server/config"
	"server/skilltext"
)

type t78NameStatus int

const (
	// t78NameUnknown：全库 0 候选（原文名在 I18n/配表都不存在）。
	t78NameUnknown t78NameStatus = iota
	// t78NameNotHeld：有候选，但当前持有者技能表里没有（跨单位名 → 不借）。
	t78NameNotHeld
	// t78NameMulti：持有者自己就有多个同名槽位 ⇒ 无法唯一绑定。
	t78NameMulti
	// t78NameUnique：持有者恰好一个同名槽位 ⇒ 可执行。
	t78NameUnique
)

func (s t78NameStatus) String() string {
	switch s {
	case t78NameUnknown:
		return "unknown_no_candidate"
	case t78NameNotHeld:
		return "unknown_not_held"
	case t78NameMulti:
		return "unknown_multi_held"
	case t78NameUnique:
		return "unique"
	}
	return "unknown_no_candidate"
}

// t78NamedTarget 是一次具名反解的全部可见事实（供调用方 fail-closed 与台账复述）。
type t78NamedTarget struct {
	Name   string
	IDs    []int32        // 全库候选（升序去重）
	Held   []*CombatSkill // 与持有者技能表的交集（按槽位升序）
	Status t78NameStatus
}

// t78ResolveNamed 反解一个原文里的技能名。调用方须持 e.mu（读技能表），但本函数不写状态。
func t78ResolveNamed(holder *CombatFighter, name string) t78NamedTarget {
	out := t78NamedTarget{Name: name, Status: t78NameUnknown}
	if holder == nil || name == "" {
		return out
	}
	set := make(map[int32]struct{}, 8)
	add := func(ids ...int32) {
		for _, id := range ids {
			if id > 0 {
				set[id] = struct{}{}
			}
		}
	}
	if mgr := config.GetConfigManager(); mgr != nil {
		add(mgr.SkillIDsByExactName(name)...)
	}
	add(skilltext.SkillIDsByName(name)...)
	for slot, sk := range holder.Skills {
		_ = slot
		if sk == nil || sk.OverviewID <= 0 {
			continue
		}
		if id, _ := t125ResolveNamedSkill(sk.OverviewID, name); id > 0 {
			add(id)
		}
	}
	if len(set) == 0 {
		return out
	}
	ids := make([]int32, 0, len(set))
	for id := range set {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	out.IDs = ids
	for _, slot := range t114SortedSlots(holder) {
		sk := holder.Skills[slot]
		if sk == nil || sk.OverviewID <= 0 {
			continue
		}
		for _, id := range ids {
			if sk.OverviewID == id {
				out.Held = append(out.Held, sk)
				break
			}
		}
	}
	switch len(out.Held) {
	case 0:
		out.Status = t78NameNotHeld
	case 1:
		out.Status = t78NameUnique
	default:
		out.Status = t78NameMulti
	}
	return out
}

// T78ResolveNamedForTest 只供测试：返回候选、持有者交集与状态串。
func T78ResolveNamedForTest(holder *CombatFighter, name string) (ids []int32, held []int32, status string) {
	t := t78ResolveNamed(holder, name)
	for _, sk := range t.Held {
		held = append(held, sk.OverviewID)
	}
	return t.IDs, held, t.Status.String()
}
