package combat

// SkillFW reaction queue — EVENT_ORDERING §§1–3（L2 orch 独占的消费编排）。
//
// 效果层只返回 SkillFWReactionRequest 数据（BR-01）；入队、去重、排序、批次
// 屏障、终止诊断全部在本文件（编排侧）。一个队列实例绑定一个去重作用域
// （scope）：cast 作用域与 settlement 作用域各自独立，语义相同而窗口不同。
//
// 语义（EVENT_ORDERING 已调查部分）：
//   - t35：同结算内按因果键去重（t35Seen），结算结束即失效 → DedupeScope=queue；
//   - t60：投影前 copy-clear，stable-sort 后消费，消费中产出留待下一批 → BatchBarrier；
//   - extraTurn：FIFO，跳过死亡/缺失单位，无全局 cap；
//   - pendingStrike / pendingSupport：独立阶段队列，不折叠进普通技能继承。
//
// 未登记队列种类/未知优先级一律拒绝入队并诊断；一次性预算（深度/条目/反应
// 产生施法数）未配置时拒绝递归反应（框架安全策略，不宣称原版上限）。

// 已登记的队列种类。
const (
	SkillFWQueueT35            = "t35"
	SkillFWQueueT60            = "t60"
	SkillFWQueueExtraTurn      = "extraTurn"
	SkillFWQueuePendingStrike  = "pendingStrike"
	SkillFWQueuePendingSupport = "pendingSupport"

	// SkillFWDedupeScopeQueue 去重范围为该队列实例（= 一个结算/一个 cast 内）。
	SkillFWDedupeScopeQueue = "queue"
)

// SkillFWReactionQueueSpec 队列种类登记项（producer 契约：去重范围/阶段/优先级）。
type SkillFWReactionQueueSpec struct {
	Kind          string
	DedupeScope   string // "" 不去重 | "queue" 本队列实例内去重
	EligiblePhase string
	PriorityClass int32
	FIFO          bool
	BatchBarrier  bool
	CastProducing bool // 该队列项消费后可派生一次独立 cast（受 MaxCasts 预算约束）
}

// SkillFWReactionBudget 框架安全预算；零值表示“未配置”。
type SkillFWReactionBudget struct {
	MaxDepth uint8  // 0：只允许根反应（depth==0），递归反应一律拒绝
	MaxItems uint16 // 0：不限制在队条目数
	MaxCasts uint16 // 0：不允许反应派生施法
}

// SkillFWReactionStatus 队列项单向生命周期状态。
type SkillFWReactionStatus string

const (
	SkillFWReactionQueued   SkillFWReactionStatus = "queued"
	SkillFWReactionClaimed  SkillFWReactionStatus = "claimed"
	SkillFWReactionExecuted SkillFWReactionStatus = "executed"
	SkillFWReactionSkipped  SkillFWReactionStatus = "skipped"
	SkillFWReactionRefused  SkillFWReactionStatus = "refused"
	SkillFWReactionFailed   SkillFWReactionStatus = "failed"
)

func skillFWReactionTerminal(s SkillFWReactionStatus) bool {
	switch s {
	case SkillFWReactionExecuted, SkillFWReactionSkipped, SkillFWReactionRefused, SkillFWReactionFailed:
		return true
	}
	return false
}

// SkillFWReactionItem 队列项事实；Seq 由队列单调分配。
type SkillFWReactionItem struct {
	QueueKind    string
	Seq          uint64
	CausalKey    string
	Parent       SkillFWEffectKey
	InvocationID uint64
	Depth        uint8
	Actor        SkillFWActorRef
	Targets      []SkillFWActorRef
	PayloadRef   string
	Status       SkillFWReactionStatus
	Reason       string
}

// SkillFWReactionDrain 一批消费结果。
type SkillFWReactionDrain struct {
	Batch    uint64
	Consumed []SkillFWReactionItem
	Admitted int
	Rejected int
}

// SkillFWDefaultReactionQueueSpecs 框架登记表（种类语义来自 EVENT_ORDERING，不声称原版技能映射）。
func SkillFWDefaultReactionQueueSpecs() []SkillFWReactionQueueSpec {
	return []SkillFWReactionQueueSpec{
		{Kind: SkillFWQueueT35, DedupeScope: SkillFWDedupeScopeQueue, EligiblePhase: "settlement", PriorityClass: 0, BatchBarrier: true},
		{Kind: SkillFWQueueT60, EligiblePhase: "projection", PriorityClass: 20, BatchBarrier: true},
		{Kind: SkillFWQueueExtraTurn, EligiblePhase: "turn", PriorityClass: 10, FIFO: true, CastProducing: true},
		{Kind: SkillFWQueuePendingStrike, EligiblePhase: "upkeep", PriorityClass: 30, BatchBarrier: true},
		{Kind: SkillFWQueuePendingSupport, EligiblePhase: "support", PriorityClass: 30, BatchBarrier: true},
	}
}

// SkillFWReactionQueue 编排侧唯一队列表述。零值不可用，须经构造。
type SkillFWReactionQueue struct {
	scope      string
	specs      map[string]SkillFWReactionQueueSpec
	budget     SkillFWReactionBudget
	seq        uint64
	batch      uint64
	casts      uint16
	items      []*SkillFWReactionItem
	seen       map[string]bool
	admitted   int
	deduped    int
	rejected   int
	budgetHits int
}

// SkillFWNewReactionQueue 构造某作用域（cast / settlement 实例）的队列。
func SkillFWNewReactionQueue(scope string, specs []SkillFWReactionQueueSpec, budget SkillFWReactionBudget) *SkillFWReactionQueue {
	specMap := make(map[string]SkillFWReactionQueueSpec, len(specs))
	for _, s := range specs {
		specMap[s.Kind] = s
	}
	return &SkillFWReactionQueue{
		scope:  scope,
		specs:  specMap,
		budget: budget,
		seen:   make(map[string]bool),
	}
}

// SkillFWScope 返回该队列的去重作用域。
func (q *SkillFWReactionQueue) SkillFWScope() string { return q.scope }

// SkillFWStats 返回累计准入/去重/拒绝统计。
func (q *SkillFWReactionQueue) SkillFWStats() (admitted, deduped, rejected, budgetHits int) {
	return q.admitted, q.deduped, q.rejected, q.budgetHits
}

// SkillFWEnqueue 准入一条反应请求。返回 nil 表示未入队（issue 说明原因）。
func (q *SkillFWReactionQueue) SkillFWEnqueue(req SkillFWReactionRequest, depth uint8) (*SkillFWReactionItem, []SkillFWIssue) {
	spec, ok := q.specs[req.Kind]
	if !ok {
		q.rejected++
		return nil, []SkillFWIssue{SkillFWNewIssue(SkillFWClsValidation, SkillFWCodeUnknownDomain,
			req.Parent, "reaction with unregistered queue kind "+req.Kind, true)}
	}
	if req.CausalKey == "" {
		q.rejected++
		return nil, []SkillFWIssue{SkillFWNewIssue(SkillFWClsValidation, SkillFWCodeUnknownDomain,
			req.Parent, "reaction without causal key", true)}
	}
	if depth > q.budget.MaxDepth {
		q.rejected++
		q.budgetHits++
		return nil, []SkillFWIssue{SkillFWNewIssue(SkillFWClsExecutionRefuse, SkillFWCodeUnknownDomain,
			req.Parent, "reaction depth exceeds configured budget", false)}
	}
	if spec.CastProducing && (q.budget.MaxCasts == 0 || q.casts >= q.budget.MaxCasts) {
		q.rejected++
		q.budgetHits++
		return nil, []SkillFWIssue{SkillFWNewIssue(SkillFWClsExecutionRefuse, SkillFWCodeUnknownDomain,
			req.Parent, "reaction-driven cast exceeds configured budget", false)}
	}
	if q.budget.MaxItems > 0 && len(q.items) >= int(q.budget.MaxItems) {
		q.rejected++
		q.budgetHits++
		return nil, []SkillFWIssue{SkillFWNewIssue(SkillFWClsExecutionRefuse, SkillFWCodeUnknownDomain,
			req.Parent, "reaction queue exceeds configured item budget", false)}
	}
	dedupeKey := req.Kind + "|" + req.CausalKey
	if spec.DedupeScope == SkillFWDedupeScopeQueue {
		if q.seen[dedupeKey] {
			q.deduped++
			return nil, []SkillFWIssue{SkillFWNewIssue(SkillFWClsExecutionRefuse, SkillFWCodeInvocationAborted,
				req.Parent, "duplicate reaction causal key inside queue scope "+q.scope, false)}
		}
		q.seen[dedupeKey] = true
	}
	q.seq++
	if spec.CastProducing {
		q.casts++
	}
	item := &SkillFWReactionItem{
		QueueKind:    req.Kind,
		Seq:          q.seq,
		CausalKey:    req.CausalKey,
		Parent:       req.Parent,
		InvocationID: req.InvocationID,
		Depth:        depth,
		Actor:        req.Actor,
		Targets:      append([]SkillFWActorRef{}, req.Targets...),
		PayloadRef:   req.PayloadRef,
		Status:       SkillFWReactionQueued,
	}
	q.items = append(q.items, item)
	q.admitted++
	return item, nil
}

// SkillFWItems 返回全部队列项深拷贝（含终态项）。
func (q *SkillFWReactionQueue) SkillFWItems() []SkillFWReactionItem {
	out := make([]SkillFWReactionItem, len(q.items))
	for i, it := range q.items {
		out[i] = *it
		out[i].Targets = append([]SkillFWActorRef{}, it.Targets...)
	}
	return out
}

// SkillFWPending 返回仍在队（queued）条目数。
func (q *SkillFWReactionQueue) SkillFWPending() int {
	n := 0
	for _, it := range q.items {
		if it.Status == SkillFWReactionQueued {
			n++
		}
	}
	return n
}

// skillFWQueueLess 排序：PriorityClass → Seq（stable 语义由 sort.SliceStable 保证）。
func (q *SkillFWReactionQueue) skillFWQueueLess(a, b *SkillFWReactionItem) bool {
	pa := q.specs[a.QueueKind].PriorityClass
	pb := q.specs[b.QueueKind].PriorityClass
	if pa != pb {
		return pa < pb
	}
	return a.Seq < b.Seq
}

// SkillFWDrain 消费当前在队条目：先 copy-clear 成批快照，再逐项消费；
// 消费中新入队项保留给下一批（BatchBarrier/不递归）。死亡/缺失的执行者按
// skipped 终止，不执行消费回调。consume 返回终态与派生请求。
func (q *SkillFWReactionQueue) SkillFWDrain(
	alive func(SkillFWActorRef) bool,
	consume func(item *SkillFWReactionItem) (SkillFWReactionStatus, string, []SkillFWReactionRequest),
) (SkillFWReactionDrain, []SkillFWIssue) {
	var issues []SkillFWIssue
	batch := make([]*SkillFWReactionItem, 0, len(q.items))
	rest := make([]*SkillFWReactionItem, 0, len(q.items))
	for _, it := range q.items {
		if it.Status == SkillFWReactionQueued {
			batch = append(batch, it)
			continue
		}
		rest = append(rest, it)
	}
	// copy-clear：在队项移出队列，消费中新入队项不进入本批。
	q.items = rest
	skillFWStableSortReactions(batch, func(a, b *SkillFWReactionItem) bool { return q.skillFWQueueLess(a, b) })
	q.batch++
	out := SkillFWReactionDrain{Batch: q.batch}
	for _, it := range batch {
		it.Status = SkillFWReactionClaimed
		if alive != nil && !alive(it.Actor) {
			it.Status = SkillFWReactionSkipped
			it.Reason = "dead-or-missing"
			out.Consumed = append(out.Consumed, *it)
			q.items = append(q.items, it)
			continue
		}
		status, reason, spawn := consume(it)
		if !skillFWReactionTerminal(status) {
			status = SkillFWReactionFailed
			reason = "consumer returned non-terminal status"
			issues = append(issues, SkillFWNewIssue(SkillFWClsExecutionRefuse, SkillFWCodeInvocationAborted,
				it.Parent, "reaction consumer returned non-terminal status", false))
		}
		it.Status = status
		it.Reason = reason
		for _, req := range spawn {
			if _, iss := q.SkillFWEnqueue(req, it.Depth+1); len(iss) != 0 {
				issues = append(issues, iss...)
			}
		}
		out.Consumed = append(out.Consumed, *it)
		q.items = append(q.items, it)
	}
	if len(batch) != 0 {
		out.Admitted = len(batch)
	}
	out.Rejected = q.rejected
	return out, issues
}

// skillFWStableSortReactions 稳定插入排序，避免依赖 sort 包的额外 import 语义。
func skillFWStableSortReactions(items []*SkillFWReactionItem, less func(a, b *SkillFWReactionItem) bool) {
	for i := 1; i < len(items); i++ {
		cur := items[i]
		j := i - 1
		for j >= 0 && less(cur, items[j]) {
			items[j+1] = items[j]
			j--
		}
		items[j+1] = cur
	}
}
