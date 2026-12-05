package config

import (
	"sync"
	"sync/atomic"
)

const internShardCount = 16

type internShard struct {
	mu sync.Mutex
	m  map[string]string
}

// stringInterner is a per-load, concurrency-safe string deduplication table.
// It is created at the start of LoadAllConfigs and discarded once loading
// completes, so zero permanent intern-map overhead stays resident on the heap.
type stringInterner struct {
	shards [internShardCount]internShard
	hits   atomic.Int64
}

func newStringInterner() *stringInterner {
	si := &stringInterner{}
	for i := range si.shards {
		si.shards[i].m = make(map[string]string, 256)
	}
	return si
}

func internHash(s string) uint32 {
	// FNV-1a 32-bit over string bytes.
	var h uint32 = 2166136261
	for i := 0; i < len(s); i++ {
		h ^= uint32(s[i])
		h *= 16777619
	}
	return h
}

// Intern returns a canonical string equal to s so repeated string values across
// static config rows share a single backing byte array.
func (si *stringInterner) Intern(s string) string {
	if si == nil || s == "" {
		return s
	}
	sh := &si.shards[internHash(s)&(internShardCount-1)]
	sh.mu.Lock()
	if prev, ok := sh.m[s]; ok {
		sh.mu.Unlock()
		si.hits.Add(1)
		return prev
	}
	sh.m[s] = s
	sh.mu.Unlock()
	return s
}

func (si *stringInterner) InternSlice(ss []string) {
	if si == nil {
		return
	}
	for i, s := range ss {
		if s != "" {
			ss[i] = si.Intern(s)
		}
	}
}

func (si *stringInterner) Stats() (unique int, hits int64) {
	if si == nil {
		return 0, 0
	}
	for i := range si.shards {
		sh := &si.shards[i]
		sh.mu.Lock()
		unique += len(sh.m)
		sh.mu.Unlock()
	}
	return unique, si.hits.Load()
}

func internEnemies(enemies map[int32]*EnemyConfig, si *stringInterner) {
	for _, e := range enemies {
		if e == nil {
			continue
		}
		e.Note = si.Intern(e.Note)
		e.Resist = si.Intern(e.Resist)
	}
}

func internSkillOverviews(skills map[int32]*SkillOverviewConfig, si *stringInterner) {
	for _, sk := range skills {
		if sk == nil {
			continue
		}
		sk.Note = si.Intern(sk.Note)
		sk.SkillName = si.Intern(sk.SkillName)
		for lv, desc := range sk.ActiveDescs {
			if desc != "" {
				sk.ActiveDescs[lv] = si.Intern(desc)
			}
		}
		si.InternSlice(sk.UpgradeDescs)
	}
}

func internSkillBranches(branches map[int32]*SkillBranchConfig, si *stringInterner) {
	for _, br := range branches {
		if br != nil {
			br.Note = si.Intern(br.Note)
		}
	}
}

func internSkillShows(shows map[int32]*SkillShowConfig, si *stringInterner) {
	for _, sh := range shows {
		if sh == nil {
			continue
		}
		sh.AniName = si.Intern(sh.AniName)
	}
}

func internBuffTables(states map[int32]*BuffStateConfig, effects map[int32]*BuffEffectConfig, severs map[int32]*BuffSeverConfig, si *stringInterner) {
	for _, st := range states {
		if st == nil {
			continue
		}
		st.Icon = si.Intern(st.Icon)
		st.FloatText = si.Intern(st.FloatText)
	}
	for _, ef := range effects {
		if ef == nil {
			continue
		}
		ef.FloatText = si.Intern(ef.FloatText)
	}
	for _, sv := range severs {
		if sv == nil {
			continue
		}
		sv.Prop = si.Intern(sv.Prop)
	}
}

func internItemShow(items map[int32]*ItemShowConfig, si *stringInterner) {
	for _, it := range items {
		if it == nil {
			continue
		}
		it.Name = si.Intern(it.Name)
		it.Icon = si.Intern(it.Icon)
		it.Description = si.Intern(it.Description)
	}
}

func internEquipsAndProps(
	equips map[int32]*EquipConfig,
	equipMakes map[int32]*EquipMakeConfig,
	equipSuits map[int32]*EquipSuitConfig,
	extraProps map[int32]*EquipExtraPropConfig,
	stones map[int32]*IntensifyStoneConfig,
	si *stringInterner,
) {
	for _, eq := range equips {
		if eq != nil {
			eq.Name = si.Intern(eq.Name)
		}
	}
	for _, mk := range equipMakes {
		if mk != nil {
			mk.PropType = si.Intern(mk.PropType)
		}
	}
	for _, st := range equipSuits {
		if st != nil {
			st.Name = si.Intern(st.Name)
			st.Prop = si.Intern(st.Prop)
		}
	}
	for _, ep := range extraProps {
		if ep != nil {
			ep.Prop = si.Intern(ep.Prop)
		}
	}
	for _, s := range stones {
		if s != nil {
			s.Name = si.Intern(s.Name)
		}
	}
}

// internAllConfigStringsLocked deduplicates highly repeated string fields across
// the staged ConfigManager in place to minimize resident heap size and GC scan cost.
func (m *ConfigManager) internAllConfigStringsLocked(si *stringInterner) {
	if m == nil || si == nil {
		return
	}
	internEnemies(m.enemies, si)
	internSkillOverviews(m.skills, si)
	internSkillBranches(m.skillBranches, si)
	internSkillShows(m.skillShows, si)
	internBuffTables(m.buffStates, m.buffEffects, m.buffSevers, si)
	internItemShow(m.itemShow, si)
	internEquipsAndProps(m.equips, m.equipMakes, m.equipSuits, m.equipExtraProps, m.intensifyStones, si)

	for _, ag := range m.armorGirls {
		if ag != nil {
			ag.Note = si.Intern(ag.Note)
		}
	}
	for _, sec := range m.sections {
		if sec != nil {
			sec.Note = si.Intern(sec.Note)
		}
	}
	for _, sec := range m.timeEventSections {
		if sec != nil {
			sec.Note = si.Intern(sec.Note)
		}
	}
	for _, il := range m.itemList {
		if il != nil {
			il.Sellreward = si.Intern(il.Sellreward)
		}
	}
	for _, g := range m.goods {
		if g != nil {
			g.Gifticon = si.Intern(g.Gifticon)
		}
	}
	for _, r := range m.agRanks {
		if r == nil {
			continue
		}
		r.Name = si.Intern(r.Name)
		r.Icon = si.Intern(r.Icon)
		r.Desc = si.Intern(r.Desc)
		r.Main = si.Intern(r.Main)
		r.Extra1 = si.Intern(r.Extra1)
	}
	for _, wl := range m.exclusiveWeaponLevels {
		if wl == nil {
			continue
		}
		wl.Main1 = si.Intern(wl.Main1)
		wl.Main2 = si.Intern(wl.Main2)
		wl.Extra = si.Intern(wl.Extra)
	}
	for _, bot := range m.arenaMadeRobots {
		if bot != nil {
			bot.Attrs = si.Intern(bot.Attrs)
		}
	}
	for _, t := range m.tasks {
		if t == nil {
			continue
		}
		t.Title = si.Intern(t.Title)
		t.Desc = si.Intern(t.Desc)
	}
	for _, et := range m.eventTasks {
		if et == nil {
			continue
		}
		et.Title = si.Intern(et.Title)
		et.Desc = si.Intern(et.Desc)
	}
	for _, ml := range m.mails {
		if ml == nil {
			continue
		}
		ml.Note = si.Intern(ml.Note)
		ml.Title = si.Intern(ml.Title)
		ml.Content = si.Intern(ml.Content)
		ml.From = si.Intern(ml.From)
	}
	for _, hb := range m.handbookEntries {
		if hb == nil {
			continue
		}
		hb.Title = si.Intern(hb.Title)
		hb.Number = si.Intern(hb.Number)
		hb.Desc = si.Intern(hb.Desc)
	}
}
