package handler

import (
	"fmt"
	"sort"
	"time"

	"google.golang.org/protobuf/proto"
	"server/pb"
	"server/storage"
)

// BuildLoginItemList assembles the 1002 login Items authority snapshot.
// Contract (server/tests/login_items_snapshot_test.go:22-97, t16/t19):
// 1. Empty bag returns non-nil empty slice (client iterates array, nil crashes).
// 2. Items ledger is authoritative over stones ledger on overlap (91108917=2, never summed to 11).
// 3. Stones-only ids are included with stones count (91108916=4).
// 4. Read-only and idempotent: repeated calls identical, ledger counts unchanged.
// 5. Sorted by id ascending for determinism.
// 6. Every entry carries non-empty UpdateTime (ItemDataManager freshness gate).
func BuildLoginItemList(s *storage.Store, uid int32) []*pb.Item {
	out := make([]*pb.Item, 0)
	seen := make(map[int32]bool)
	if list, ok := s.PlayerItemSnapshot(uid); ok {
		for _, it := range list {
			if it == nil || it.Count <= 0 {
				continue
			}
			seen[it.ID] = true
			ts := it.UpdateTime
			if ts == "" {
				ts = fmt.Sprintf("%d", time.Now().UnixMilli())
			}
			out = append(out, &pb.Item{Id: proto.Int32(it.ID), Count: proto.Int32(it.Count), UpdateTime: proto.String(ts)})
		}
	}
	stoneTs := fmt.Sprintf("%d", time.Now().UnixMilli())
	for id, n := range s.GetStoneMap(uid) {
		if n <= 0 || seen[id] {
			continue
		}
		out = append(out, &pb.Item{Id: proto.Int32(id), Count: proto.Int32(n), UpdateTime: proto.String(stoneTs)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].GetId() < out[j].GetId() })
	return out
}
