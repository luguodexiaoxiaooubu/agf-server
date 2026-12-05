package storage

import (
	"sort"
	"strings"

	"server/config"
	"server/model"
)

const MaxEquipPreinstalls = 20

type PreinstallResult int

const (
	PreinstallOK PreinstallResult = iota
	PreinstallBadName
	PreinstallBadSet
	PreinstallDuplicate
	PreinstallMissing
)

func (s *Store) ListEquipPreinstalls(uid int32) []*model.EquipPreinstall {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*model.EquipPreinstall, 0, len(s.playerEquipPreinstalls[uid]))
	for _, p := range s.playerEquipPreinstalls[uid] {
		if p == nil || p.ID <= 0 {
			continue
		}
		cp := *p
		cp.Equips = append([]int32(nil), p.Equips...)
		out = append(out, &cp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func sortedEquipSet(ids []int32) []int32 {
	out := append([]int32(nil), ids...)
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func validatePreinstallEquips(cfg *config.ConfigManager, owned map[int32]*model.PlayerEquip, equips []int32) ([]int32, PreinstallResult) {
	if len(equips) == 0 {
		return nil, PreinstallBadSet
	}
	seen := make(map[int32]bool, len(equips))
	uniq := make([]int32, 0, len(equips))
	for _, id := range equips {
		if id <= 0 {
			return nil, PreinstallBadSet
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		if owned[id] == nil {
			return nil, PreinstallBadSet
		}
		uniq = append(uniq, id)
	}
	if len(uniq) == 0 || len(uniq) > 6 {
		return nil, PreinstallBadSet
	}
	if cfg != nil {
		seenSlot := make(map[int32]bool, len(uniq))
		for _, id := range uniq {
			def, ok := cfg.GetEquip(owned[id].TableID)
			if !ok || def == nil || def.Type <= 0 {
				continue
			}
			if seenSlot[def.Type] {
				return nil, PreinstallBadSet
			}
			seenSlot[def.Type] = true
		}
	}
	return uniq, PreinstallOK
}

func (s *Store) SaveEquipPreinstall(uid int32, ep *model.EquipPreinstall) (*model.EquipPreinstall, PreinstallResult) {
	if ep == nil || strings.TrimSpace(ep.Name) == "" {
		return nil, PreinstallBadName
	}
	cfg := config.GetConfigManager()
	s.mu.Lock()
	defer s.mu.Unlock()
	owned := make(map[int32]*model.PlayerEquip, len(s.playerEquips[uid]))
	for _, e := range s.playerEquips[uid] {
		if e != nil && e.ID > 0 {
			owned[e.ID] = e
		}
	}
	norm, res := validatePreinstallEquips(cfg, owned, ep.Equips)
	if res != PreinstallOK {
		return nil, res
	}
	wantSet := sortedEquipSet(norm)
	for id, p := range s.playerEquipPreinstalls[uid] {
		if p == nil || (ep.ID > 0 && id == ep.ID) {
			continue
		}
		if p.Name == ep.Name {
			return nil, PreinstallBadName
		}
		if len(p.Equips) == len(wantSet) {
			got := sortedEquipSet(p.Equips)
			same := true
			for i := range got {
				if got[i] != wantSet[i] {
					same = false
					break
				}
			}
			if same {
				return nil, PreinstallDuplicate
			}
		}
	}
	if ep.ID <= 0 {
		if len(s.playerEquipPreinstalls[uid]) >= MaxEquipPreinstalls {
			return nil, PreinstallBadSet
		}
		var next int32 = 1
		for id := range s.playerEquipPreinstalls[uid] {
			if id >= next {
				next = id + 1
			}
		}
		np := &model.EquipPreinstall{ID: next, Equips: norm, Name: ep.Name, Top: ep.Top, Time: ep.Time}
		if s.playerEquipPreinstalls[uid] == nil {
			s.playerEquipPreinstalls[uid] = make(map[int32]*model.EquipPreinstall)
		}
		s.playerEquipPreinstalls[uid][next] = np
		s.savePlayerLocked(uid)
		cp := *np
		cp.Equips = append([]int32(nil), np.Equips...)
		return &cp, PreinstallOK
	}
	cur, ok := s.playerEquipPreinstalls[uid][ep.ID]
	if !ok || cur == nil {
		return nil, PreinstallMissing
	}
	cur.Equips = norm
	cur.Name = ep.Name
	cur.Top = ep.Top
	cur.Time = ep.Time
	s.savePlayerLocked(uid)
	cp := *cur
	cp.Equips = append([]int32(nil), cur.Equips...)
	return &cp, PreinstallOK
}

func (s *Store) RemoveEquipPreinstall(uid, id int32) bool {
	if id <= 0 {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.playerEquipPreinstalls[uid][id]; !ok {
		return false
	}
	delete(s.playerEquipPreinstalls[uid], id)
	s.savePlayerLocked(uid)
	return true
}
