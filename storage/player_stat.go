package storage

import (
	"sort"
	"strconv"
	"strings"

	"google.golang.org/protobuf/proto"

	"server/pb"
)

const agMaxStarKeyPrefix = "ag_max_star:"

func agMaxStarKey(tableID int32) string {
	return agMaxStarKeyPrefix + strconv.Itoa(int(tableID))
}

func parseAgMaxStarKey(key string) (int32, bool) {
	if !strings.HasPrefix(key, agMaxStarKeyPrefix) {
		return 0, false
	}
	id, err := strconv.ParseInt(strings.TrimPrefix(key, agMaxStarKeyPrefix), 10, 32)
	if err != nil || id <= 0 {
		return 0, false
	}
	return int32(id), true
}

// recordArmorGirlMaxStarLocked records the highest historical star achieved for tableID.
// Caller must hold s.mu.Lock.
func (s *Store) recordArmorGirlMaxStarLocked(uid, tableID, star int32) bool {
	if s == nil || uid <= 0 || tableID <= 0 || star <= 0 {
		return false
	}
	if s.taskCounters == nil {
		s.taskCounters = make(map[int32]taskCounterSet)
	}
	bucket := s.taskCounters[uid]
	if bucket == nil {
		bucket = make(taskCounterSet, 8)
		s.taskCounters[uid] = bucket
	}
	key := agMaxStarKey(tableID)
	if bucket[key] >= star {
		return false
	}
	bucket[key] = star
	return true
}

// observeArmorGirlMaxStarsLocked backfills historical max star from currently owned ArmorGirls.
// Caller must hold s.mu.Lock.
func (s *Store) observeArmorGirlMaxStarsLocked(uid int32) bool {
	if s == nil || uid <= 0 {
		return false
	}
	changed := false
	for _, ag := range s.playerArmorGirls[uid] {
		if ag == nil || ag.TableID <= 0 || ag.Star <= 0 {
			continue
		}
		if s.recordArmorGirlMaxStarLocked(uid, ag.TableID, ag.Star) {
			changed = true
		}
	}
	return changed
}

// BackfillPlayerStat idempotently backfills historical max star for existing ArmorGirls on old saves.
func (s *Store) BackfillPlayerStat(uid int32) bool {
	if s == nil || uid <= 0 {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.players[uid] == nil {
		return false
	}
	if !s.observeArmorGirlMaxStarsLocked(uid) {
		return false
	}
	s.savePlayerLocked(uid)
	return true
}

// playerStatMapLocked aggregates tableID -> maxStar from historical records and current owned ArmorGirls.
// Caller must hold at least s.mu.RLock.
func (s *Store) playerStatMapLocked(uid int32) map[int32]int32 {
	out := make(map[int32]int32)
	if s == nil || uid <= 0 {
		return out
	}
	for k, v := range s.taskCounters[uid] {
		if v <= 0 {
			continue
		}
		if tid, ok := parseAgMaxStarKey(k); ok && v > out[tid] {
			out[tid] = v
		}
	}
	for _, ag := range s.playerArmorGirls[uid] {
		if ag == nil || ag.TableID <= 0 || ag.Star <= 0 {
			continue
		}
		if ag.Star > out[ag.TableID] {
			out[ag.TableID] = ag.Star
		}
	}
	return out
}

// PlayerStatMap returns a copy of tableID -> maxStar for delta comparison in 10011.
func (s *Store) PlayerStatMap(uid int32) map[int32]int32 {
	if s == nil || uid <= 0 {
		return map[int32]int32{}
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.playerStatMapLocked(uid)
}

// PlayerStat builds the authoritative pb.PlayerStat for 10002 login.
func (s *Store) PlayerStat(uid int32) *pb.PlayerStat {
	statMap := s.PlayerStatMap(uid)
	if len(statMap) == 0 {
		return &pb.PlayerStat{ArmorGirlStat: []*pb.ArmorGirlStat{}}
	}
	ids := make([]int32, 0, len(statMap))
	for tid := range statMap {
		ids = append(ids, tid)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	list := make([]*pb.ArmorGirlStat, 0, len(ids))
	for _, tid := range ids {
		list = append(list, &pb.ArmorGirlStat{
			TableId: proto.Int32(tid),
			MaxStar: proto.Int32(statMap[tid]),
		})
	}
	return &pb.PlayerStat{ArmorGirlStat: list}
}
