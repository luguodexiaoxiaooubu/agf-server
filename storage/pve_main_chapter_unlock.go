package storage

import (
	"container/heap"
	"errors"
	"sort"

	"server/config"
	"server/model"
)

// ErrNormalMainStoryPlotLocked rejects ordinary-mainline battle entry when the
// immediately configured plotlock prerequisite has not really been passed in
// its authoritative owning chapter.
var ErrNormalMainStoryPlotLocked = errors.New("normal main story plotlock prerequisite not passed")

// ErrNormalMainStoryBranchLocked rejects ordinary-mainline branchType=1 battle
// entry when its prerequisite chain has not passed or the node is unrendered in
// ChapterData_Xls (such as chapter 1's 16100121..16100123).
var ErrNormalMainStoryBranchLocked = errors.New("normal main story branch prerequisite not passed")

type mainStoryChapterEdge struct {
	fromChapter     int32
	finalSection    int32
	altFinalSection int32
	toChapter       int32
	entranceSection int32
}

// These cross-chapter gates come from the verified ordinary ChapterData/SectionData topology.
// Only chapter 3 has the previously verified alternative final node (battle 3-10 or story 3-9).
var mainStoryChapterEdges = [...]mainStoryChapterEdge{
	{30010001, 16100110, 0, 30010002, 16910201},
	{30010002, 16110210, 0, 30010003, 16900201},
	{30010003, 16100210, 16900209, 30010004, 16900301},
	{30010004, 16900307, 0, 30010005, 16900401},
	{30010005, 16900410, 0, 30010006, 16900501},
	{30010006, 16100510, 0, 30010007, 16900601},
	{30010007, 16900607, 0, 30010008, 16900701},
	{30010008, 16900707, 0, 30010009, 16900801},
	{30010009, 16900806, 0, 30010010, 16900901},
	{30010010, 16900911, 0, 30010011, 16901001},
	{30010011, 16901011, 0, 30010012, 16901201},
	{30010012, 16901210, 0, 30010013, 16901301},
	{30010013, 16901310, 0, 30010014, 16901401},
	{30010014, 16901409, 0, 30010015, 16901501},
	{30010015, 16901509, 0, 30010016, 16901601},
	{30010016, 16901609, 0, 30010017, 16901701},
}

// MainStoryChapterSuccessor returns the verified ordinary-mainline successor for a settled
// final node. It is for response selection only; storage still validates configuration and Pass.
func MainStoryChapterSuccessor(chapterID, settledSectionID int32) (chapterIDNext, entranceSectionID int32, ok bool) {
	for _, edge := range mainStoryChapterEdges {
		if edge.fromChapter != chapterID || (edge.finalSection != settledSectionID && edge.altFinalSection != settledSectionID) {
			continue
		}
		return edge.toChapter, edge.entranceSection, true
	}
	return 0, 0, false
}

func requiredMainlinePlotLocks(cfg *config.ConfigManager, chapterID int32) map[int32]bool {
	if cfg == nil || chapterID <= 0 {
		return nil
	}
	req := make(map[int32]bool)
	for _, id := range cfg.GetChapterSectionIDs(chapterID) {
		sec, ok := cfg.GetSection(id)
		if !ok || sec == nil || sec.Chapter != chapterID || sec.BranchType != 0 || sec.PlotLock <= 0 {
			continue
		}
		pre, ok := cfg.GetSection(sec.PlotLock)
		if !ok || pre == nil || pre.Chapter != chapterID || pre.SectionType != 2 {
			continue
		}
		req[sec.PlotLock] = true
	}
	return req
}

type mainStoryTopoNode struct {
	id   int32
	x, y float64
}

type mainStoryMinHeap []mainStoryTopoNode

func (h mainStoryMinHeap) Len() int { return len(h) }
func (h mainStoryMinHeap) Less(i, j int) bool {
	if h[i].x != h[j].x {
		return h[i].x < h[j].x
	}
	// Unity 本地坐标 +Y 向上，同 X 竖列按从上到下（Y 降序）推进；同坐标仍按 id 升序兜底。
	if h[i].y != h[j].y {
		return h[i].y > h[j].y
	}
	return h[i].id < h[j].id
}
func (h mainStoryMinHeap) Swap(i, j int)       { h[i], h[j] = h[j], h[i] }
func (h *mainStoryMinHeap) Push(x interface{}) { *h = append(*h, x.(mainStoryTopoNode)) }
func (h *mainStoryMinHeap) Pop() interface{} {
	old := *h
	n := len(old)
	item := old[n-1]
	*h = old[:n-1]
	return item
}

func mainStoryChapterSectionOrder(chapterID int32) ([]int32, bool) {
	cfg := config.GetConfigManager()
	if cfg == nil || !isNormalMainStoryChapter(cfg, chapterID) {
		return nil, false
	}
	nodes := make([]mainStoryTopoNode, 0)
	nodeMap := make(map[int32]*config.SectionConfig)
	hasCoordinates := false
	for _, id := range cfg.GetChapterSectionIDs(chapterID) {
		section, ok := cfg.GetSection(id)
		if !ok || section == nil || section.Chapter != chapterID || section.BranchType != 0 {
			continue
		}
		nodes = append(nodes, mainStoryTopoNode{id: id, x: section.SectionPosX, y: section.SectionPosY})
		nodeMap[id] = section
		if section.SectionPosX != 0 || section.SectionPosY != 0 {
			hasCoordinates = true
		}
	}
	if len(nodes) == 0 {
		return nil, false
	}
	var order []int32
	if !hasCoordinates {
		order = make([]int32, 0, len(nodes))
		for _, n := range nodes {
			order = append(order, n.id)
		}
		sort.Slice(order, func(i, j int) bool { return order[i] < order[j] })
	} else {
		// Topological ordering over plotlock edges and forward one-way sectionRoad
		// edges (pre.x <= cur.x, non-bidirectional) prevents chapters 9/11/12/13
		// from unlocking a battle ahead of its same-X story/predecessor node.
		adj := make(map[int32]map[int32]bool, len(nodes))
		indeg := make(map[int32]int, len(nodes))
		for id := range nodeMap {
			adj[id] = make(map[int32]bool)
		}
		addEdge := func(from, to int32) {
			if from == to || nodeMap[from] == nil || nodeMap[to] == nil {
				return
			}
			if !adj[from][to] {
				adj[from][to] = true
				indeg[to]++
			}
		}
		containsID := func(list []int32, target int32) bool {
			for _, v := range list {
				if v == target {
					return true
				}
			}
			return false
		}
		for id, sec := range nodeMap {
			if sec.PlotLock > 0 {
				addEdge(sec.PlotLock, id)
			}
			for _, preID := range sec.SectionRoad {
				pre := nodeMap[preID]
				if pre == nil || preID == id {
					continue
				}
				if !containsID(pre.SectionRoad, id) && pre.SectionPosX <= sec.SectionPosX {
					addEdge(preID, id)
				}
			}
		}
		pq := make(mainStoryMinHeap, 0, len(nodes))
		for _, n := range nodes {
			if indeg[n.id] == 0 {
				pq = append(pq, n)
			}
		}
		heap.Init(&pq)
		order = make([]int32, 0, len(nodes))
		for pq.Len() > 0 {
			u := heap.Pop(&pq).(mainStoryTopoNode)
			order = append(order, u.id)
			for v := range adj[u.id] {
				indeg[v]--
				if indeg[v] == 0 {
					vSec := nodeMap[v]
					heap.Push(&pq, mainStoryTopoNode{id: v, x: vSec.SectionPosX, y: vSec.SectionPosY})
				}
			}
		}
		if len(order) != len(nodes) {
			sort.Slice(nodes, func(i, j int) bool {
				if nodes[i].x != nodes[j].x {
					return nodes[i].x < nodes[j].x
				}
				// 与 mainStoryMinHeap.Less 一致：同 X 竖列按从上到下（Y 降序）推进，同坐标按 id 升序兜底。
				if nodes[i].y != nodes[j].y {
					return nodes[i].y > nodes[j].y
				}
				return nodes[i].id < nodes[j].id
			})
			order = order[:0]
			for _, n := range nodes {
				order = append(order, n.id)
			}
		}
	}
	var entrance, final int32
	for _, edge := range mainStoryChapterEdges {
		if edge.toChapter == chapterID {
			entrance = edge.entranceSection
		}
		if edge.fromChapter == chapterID {
			final = edge.finalSection
		}
	}
	if chapterID == 30010017 {
		final = 16901707
	}
	contains := func(id int32) bool {
		for _, value := range order {
			if value == id {
				return true
			}
		}
		return false
	}
	move := func(id int32, first bool) {
		if id == 0 || !contains(id) {
			return
		}
		for i, value := range order {
			if value == id {
				order = append(order[:i], order[i+1:]...)
				break
			}
		}
		if first {
			order = append([]int32{id}, order...)
		} else {
			order = append(order, id)
		}
	}
	move(entrance, true)
	if final != entrance {
		move(final, false)
	}
	return order, true
}

func isNormalMainStoryChapter(cfg *config.ConfigManager, chapterID int32) bool {
	chapter, ok := cfg.GetChapter(chapterID)
	return ok && chapter != nil && chapter.Type == 1 && chapter.Normal == 0
}

// normalMainStoryPlotLockEntryErrorLocked applies only to an immediate explicit
// plotlock on an ordinary-mainline battle node. The prerequisite is resolved by
// its configured owner chapter before reading save state, so reused section IDs
// in hard/activity chapters cannot satisfy the gate.
func normalMainStoryPlotLockEntryErrorLocked(pve *model.PlayerPveState, sectionID int32) error {
	cfg := config.GetConfigManager()
	if cfg == nil || pve == nil || sectionID == 0 {
		return nil
	}
	section, ok := cfg.GetSection(sectionID)
	if !ok || section == nil || section.PlotLock <= 0 ||
		section.SectionType != 1 || section.BranchType != 0 ||
		!isNormalMainStoryChapter(cfg, section.Chapter) {
		return nil
	}
	prerequisite, ok := cfg.GetSection(section.PlotLock)
	if !ok || prerequisite == nil || prerequisite.Chapter != section.Chapter || (prerequisite.BranchType != 0 && prerequisite.SectionType != 2) {
		return ErrNormalMainStoryPlotLocked
	}
	chapter := pve.Chapters[section.Chapter]
	if chapter == nil {
		return ErrNormalMainStoryPlotLocked
	}
	passed := chapter.Sections[section.PlotLock]
	if passed == nil || passed.State != model.SectionStatePass {
		return ErrNormalMainStoryPlotLocked
	}
	return nil
}

// NormalMainStoryPlotLockEntryError is the shared 2002/6001 entry gate.
func (s *Store) NormalMainStoryPlotLockEntryError(uid, sectionID int32) error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return normalMainStoryPlotLockEntryErrorLocked(s.playerPveStates[uid], sectionID)
}

func normalMainStoryBranchEntryErrorLocked(pve *model.PlayerPveState, sectionID int32) error {
	cfg := config.GetConfigManager()
	if cfg == nil || pve == nil || sectionID == 0 {
		return nil
	}
	section, ok := cfg.GetSection(sectionID)
	if !ok || section == nil || section.SectionType != 1 || section.BranchType != 1 ||
		!isNormalMainStoryChapter(cfg, section.Chapter) {
		return nil
	}
	rule, ok := config.MainlineBranchRuleBySection(sectionID)
	if !ok || !rule.RenderedInChapterData || rule.ChapterID != section.Chapter || len(rule.Prerequisites) == 0 {
		return ErrNormalMainStoryBranchLocked
	}
	if !config.MainlineChapterHasRenderedSection(section.Chapter, sectionID) {
		return ErrNormalMainStoryBranchLocked
	}
	chapter := pve.Chapters[section.Chapter]
	if chapter == nil {
		return ErrNormalMainStoryBranchLocked
	}
	for _, preID := range rule.Prerequisites {
		preCfg, pok := cfg.GetSection(preID)
		if !pok || preCfg == nil || preCfg.Chapter != section.Chapter {
			return ErrNormalMainStoryBranchLocked
		}
		preSec := chapter.Sections[preID]
		if preSec == nil || preSec.State != model.SectionStatePass {
			return ErrNormalMainStoryBranchLocked
		}
	}
	return nil
}

// NormalMainStoryBranchEntryError is the shared 2002/2003 anti-skip gate for
// ordinary-mainline branchType=1 combat nodes.
func (s *Store) NormalMainStoryBranchEntryError(uid, sectionID int32) error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return normalMainStoryBranchEntryErrorLocked(s.playerPveStates[uid], sectionID)
}

func (s *Store) ensureMainStoryChapterUnlocksLocked(pve *model.PlayerPveState, now int64) bool {
	if pve == nil || pve.Chapters == nil {
		return false
	}
	cfg := config.GetConfigManager()
	if cfg == nil {
		return false
	}
	changed := false
	// Iterate in verified chapter order so an old save with several already-passed finals is
	// repaired to its reachable closure in this call, without awarding anything or inventing Pass.
	for _, edge := range mainStoryChapterEdges {
		if !isNormalMainStoryChapter(cfg, edge.fromChapter) || !isNormalMainStoryChapter(cfg, edge.toChapter) {
			continue
		}
		validSection := func(id, owner int32) bool {
			sec, ok := cfg.GetSection(id)
			return ok && sec != nil && sec.Chapter == owner && sec.BranchType == 0
		}
		if !validSection(edge.finalSection, edge.fromChapter) || (edge.altFinalSection != 0 && !validSection(edge.altFinalSection, edge.fromChapter)) || !validSection(edge.entranceSection, edge.toChapter) {
			continue
		}
		source := pve.Chapters[edge.fromChapter]
		if source == nil {
			continue
		}
		passed := func(id int32) bool {
			sec := source.Sections[id]
			return sec != nil && sec.State == model.SectionStatePass
		}
		if !passed(edge.finalSection) && (edge.altFinalSection == 0 || !passed(edge.altFinalSection)) {
			continue
		}

		targetChanged := false
		target := pve.Chapters[edge.toChapter]
		if target == nil {
			target = &model.PlayerChapter{
				ChapterID:     edge.toChapter,
				Chests:        initChapterChests(edge.toChapter),
				Sections:      make(map[int32]*model.PlayerSection),
				LastSectionID: edge.entranceSection,
				IsNew:         true,
				UpdatedAt:     now,
			}
			pve.Chapters[edge.toChapter] = target
			targetChanged = true
			changed = true
		}
		if target.Sections == nil {
			target.Sections = make(map[int32]*model.PlayerSection)
			targetChanged = true
			changed = true
		}
		if target.Chests == nil {
			target.Chests = initChapterChests(edge.toChapter)
			targetChanged = true
			changed = true
		}
		for _, sectionID := range cfg.GetChapterSectionIDs(edge.toChapter) {
			sectionCfg, ok := cfg.GetSection(sectionID)
			if !ok || sectionCfg == nil || sectionCfg.Chapter != edge.toChapter || sectionCfg.BranchType != 0 {
				continue
			}
			if target.Sections[sectionID] == nil {
				target.Sections[sectionID] = &model.PlayerSection{SectionID: sectionID, ChapterID: edge.toChapter, State: model.SectionStateLock, PassCount: 0, StarBits: 0, Stars: initSectionStars(sectionID), UpdatedAt: now}
				targetChanged = true
				changed = true
			}
		}
		entrance := target.Sections[edge.entranceSection]
		if entrance == nil {
			entrance = &model.PlayerSection{SectionID: edge.entranceSection, ChapterID: edge.toChapter, State: model.SectionStateLock, Stars: initSectionStars(edge.entranceSection)}
			target.Sections[edge.entranceSection] = entrance
			targetChanged = true
			changed = true
		}
		if entrance.State == model.SectionStateLock {
			entrance.State = model.SectionStateUnlock
			entrance.UpdatedAt = now
			targetChanged = true
			changed = true
		}
		if target.LastSectionID == 0 {
			target.LastSectionID = edge.entranceSection
			targetChanged = true
			changed = true
		}
		if targetChanged {
			target.UpdatedAt = now
		}
	}
	return changed
}
