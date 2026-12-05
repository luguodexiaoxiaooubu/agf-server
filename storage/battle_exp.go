package storage

import "server/model"

// t254：战斗结算的战姬经验受领集合 = 本场出战编队的成员。
//
// 旧实现（pve_settle.go 胜利分支）遍历 s.playerArmorGirls[uid]——该 uid 名下
// **全量战姬**，含仓库未上阵，甚至含同事务刚掉落的新战姬——于是每打一关，
// 整个仓库同步涨经验并升级。现场存档（uid 100004）里 34 个不同的 3 星角色
// 全部恰好停在 Lv23 / cur_exp=3408，就是同一份经验同时砸给所有人的痕迹。
//
// 为什么「出战编队」才是正确语义：
//  1. 客户端结算面板只为出战格取经验（client_dump/lua/UI/UIBattleSettlement/
//     UIBattleSettlementCtrl.lua:3143-3185 遍历 DataSquad.armorGirls[tempposition]，
//     用 agExp[i].id == trueagid 匹配），多出来的条目没有任何消费者；
//  2. proto OfflineHistory 把「编队经验 agExp」与「全量经验 agAllExp」拆成两个
//     字段（server/proto/PveAndTask.proto:116），2003 回包用的是 agExp；
//  3. 战前客户端只快照出战战姬等级（ChapterSectionDataManager.lua:742 GetoldAglevelList），
//     升级动画与「等级变化」提示也只覆盖出战位。
//
// 支援位（formation.Assist）刻意不发经验：proto 只给了 supportHeart（好感），
// 没有 supportExp，说明支援战姬在结算里只吃好感。
//
// 空结果即「不发」：编队不可解析时（老档未在 10002 补队、单测夹具）宁可零授予，
// 也不回退成全量——那正是本任务要修掉的越界。
//
// Caller must hold s.mu.
func (s *Store) battleExpRecipientsLocked(uid, squadID int32) []*model.ArmorGirl {
	var formation *model.Formation
	if squadID > 0 {
		formation = s.findFormationLocked(uid, squadID)
	}
	if formation == nil {
		// 会话没带编队号（或该队已被删）：退到玩家默认编队/1 队/任一队。
		formation = s.pickFormationLocked(uid)
	}
	if formation == nil || len(formation.Slots) == 0 {
		return nil
	}

	byGUID := make(map[int32]*model.ArmorGirl, len(s.playerArmorGirls[uid]))
	for _, ag := range s.playerArmorGirls[uid] {
		if ag != nil {
			byGUID[ag.GUID] = ag
		}
	}

	out := make([]*model.ArmorGirl, 0, len(formation.Slots))
	seen := make(map[int32]struct{}, len(formation.Slots))
	for _, slot := range formation.Slots {
		if slot == nil || slot.ArmorGirlGUID == 0 {
			continue
		}
		if _, dup := seen[slot.ArmorGirlGUID]; dup {
			continue
		}
		seen[slot.ArmorGirlGUID] = struct{}{}
		if ag := byGUID[slot.ArmorGirlGUID]; ag != nil {
			out = append(out, ag)
		}
	}
	return out
}
