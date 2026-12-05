package handler

import (
	"sort"

	"google.golang.org/protobuf/proto"

	"server/pb"
	"server/storage"
)

// buildAgAutoSkillIndexNames 组装 10002 PlayerLoginGetInfo_S2C.agAutoSkillIndexNames(field 32)。
//
// 客户端语义（docs/agent_cache/module_notes/autobattle_persistence_strategy_forensics.md
// 与 PlayerAndMall.proto:165）：该字段是「自定义技能方案名称列表」，登录全量快照下发，
// 客户端重登后据此恢复玩家在 UIAutoSettingCtrl 里改过的方案名。
// 不填（或填空）会导致重登后自定义方案名全部重置——这是本子项修复的真实缺口：
// 修复前 login.go 恒写 []*pb.AgAutoSkillIndexName{}。
//
// 字段结构（PlayerAndMall.proto:466-473，两个 required 子字段必须显式赋值，
// 否则客户端解包 required 缺失会失败）：
//
//	AgAutoSkillIndexName { required int32 agTableId = 1; repeated AutoSkillIndexName index2NameInfos = 2; }
//	AutoSkillIndexName   { required int32 index = 1; required string indexName = 2; }
//
// 排序：agTableId 升序、index 升序，保证同一存档每次登录快照内容稳定（客户端按顺序渲染）。
// 无任何改名时返回空切片（非 nil），满足「防崩必填 []」。
//
// 数据源与 1008 写入、1006 回读同一份存档（storage.GetAllAutoSkillNames →
// playerAutoSkillNames[uid][tableId][index]），三处同源。
func buildAgAutoSkillIndexNames(store *storage.Store, uid int32) []*pb.AgAutoSkillIndexName {
	out := []*pb.AgAutoSkillIndexName{}
	if store == nil {
		return out
	}
	all := store.GetAllAutoSkillNames(uid)
	tableIDs := make([]int32, 0, len(all))
	for tableID := range all {
		tableIDs = append(tableIDs, tableID)
	}
	sort.Slice(tableIDs, func(i, j int) bool { return tableIDs[i] < tableIDs[j] })

	for _, tableID := range tableIDs {
		names := all[tableID]
		indices := make([]int32, 0, len(names))
		for idx := range names {
			indices = append(indices, idx)
		}
		sort.Slice(indices, func(i, j int) bool { return indices[i] < indices[j] })

		infos := make([]*pb.AutoSkillIndexName, 0, len(indices))
		for _, idx := range indices {
			infos = append(infos, &pb.AutoSkillIndexName{
				Index:     proto.Int32(idx),
				IndexName: proto.String(names[idx]),
			})
		}
		out = append(out, &pb.AgAutoSkillIndexName{
			AgTableId:       proto.Int32(tableID),
			Index2NameInfos: infos,
		})
	}
	return out
}
