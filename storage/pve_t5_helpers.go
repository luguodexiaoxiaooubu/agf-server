package storage

// ============================================================================
// t5 日常作战：热熔裂缝 / 属性塔（三色塔）/ 猫球难题 —— 存储层小工具
//
// 只放纯函数，业务逻辑分别在 pve_store.go（RaidSpire）与 pve_catball.go。
// ============================================================================

import (
	"strconv"

	"google.golang.org/protobuf/proto"
	"server/config"
	"server/pb"
)

// rewardTypeOf 返回 S2C Reward.type 口径：货币(1001/1002/1003/1009)→1，其余→2。
// 与 chapter_chest.go:41 isCurrencyItem 保持同一判定，避免两套口径。
func rewardTypeOf(itemID int32) int32 {
	if isCurrencyItem(itemID) {
		return 1
	}
	return 2
}

// appendUniqueInt32 追加去重（保持既有顺序）。
func appendUniqueInt32(list []int32, v int32) []int32 {
	for _, x := range list {
		if x == v {
			return list
		}
	}
	return append(list, v)
}

// maxInt32 返回较大值。
func maxInt32(a, b int32) int32 {
	if a > b {
		return a
	}
	return b
}

// catballRewards 把猫球配表的 {itemid,costnum} 列表转成 S2C Reward 切片。
// 空/无效条目被丢弃；全空返回 nil（调用方据此区分「没有奖励」与「空包」）。
func catballRewards(list []config.CatballItemCost) []*pb.Reward {
	var out []*pb.Reward
	for _, it := range list {
		if it.ItemID <= 0 || it.Count <= 0 {
			continue
		}
		out = append(out, &pb.Reward{
			DefId: proto.Int32(it.ItemID),
			Count: proto.Int32(it.Count),
			Type:  proto.Int32(rewardTypeOf(it.ItemID)),
		})
	}
	return out
}

// spireRewards 把 SpireData.rewardId（{itemId 字符串, num}）转成 S2C Reward。
func spireRewards(list []config.RewardAmount) []*pb.Reward {
	var out []*pb.Reward
	for _, rw := range list {
		id64, err := strconv.ParseInt(rw.ItemID, 10, 32)
		if err != nil || id64 <= 0 || rw.Num <= 0 {
			continue
		}
		id := int32(id64)
		out = append(out, &pb.Reward{
			DefId: proto.Int32(id),
			Count: proto.Int32(rw.Num),
			Type:  proto.Int32(rewardTypeOf(id)),
		})
	}
	return out
}

// int32Set 把切片转成集合（只读用途）。
func int32Set(list []int32) map[int32]bool {
	m := make(map[int32]bool, len(list))
	for _, v := range list {
		m[v] = true
	}
	return m
}
