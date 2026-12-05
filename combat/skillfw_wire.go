package combat

// SkillFW 投影快照（L5 wire）— SHARED_CONTRACTS §8、R-06/R-12/R-19；
// ADAPTER_AND_MIGRATION §5.1（职责划分）/§5.2（按入口的投影上下文）。
//
// 文件组归属：本文件是投影快照形状与唯一投影函数的实现位置。协议形状（6018/6020/6021）
// 由后继接线任务在 network 侧按既有字段映射；本文件不 import pb、不改任何协议字段（R-12）。
//
// 责任边界：
//  1. 逻辑命中（打中谁、多少伤害）来自 L3 EffectResult.Hits，投影只映射、不重算。
//  2. 表现段（stage 分桶、表现目标、存活/死亡/冷却/召唤登记）来自 L5 一次性字段 ctx.OneShot；
//     一次性字段只由 L5 写、投影后由调用方丢弃（R-06/Q-08），wire 只读并拷贝。
//  3. 一次性字段按入口与批次独立：本函数不持有跨调用状态，也不写回 ctx，因此不存在
//     跨 Origin / 跨批次复用；投影前先校验身份（settle 上下文不得带 CastID）。
//  4. replayed 结果不产新投影（R-19）：replay 身份或全批 replayed → Replayed=true 且无表现段；
//     请求层仍可按既有幂等协议重发缓存回包（由 network 派发辅助判定）。

import "sort"

// SkillFWPresentationSegment 一个 stage 分桶的表现段：只承载 stage 前后状态，不承载命中数值。
// 段顺序按 Stage 升序（设计稳定序；不宣称等于原版播放顺序）。
type SkillFWPresentationSegment struct {
	Stage int32
	Pre   []SkillFWStageBag
	Post  []SkillFWStageBag
}

// SkillFWPresents 表现段集合：由一次性字段投影得到，投影后即失效。
type SkillFWPresents struct {
	Segments  []SkillFWPresentationSegment
	Targets   []SkillFWActorRef
	AliveList []SkillFWActorRef
	DeadUnits []SkillFWActorRef
	Cooldowns []SkillFWCDPair
	SpawnReg  []SkillFWActorRef
}

// SkillFWWireProjection 一次投影结果：逻辑命中与表现段分离。
type SkillFWWireProjection struct {
	Origin   SkillFWOriginRef
	Replayed bool
	Logical  []SkillFWHitFact
	Present  SkillFWPresents
	Issues   []SkillFWIssue
}

// SkillFWWireProject 唯一投影入口。一次调用对应一个入口的一个批次上下文：
// cast/6022 代打上下文消费该 cast 的 EffectResult 批，6019 上下文消费结算单元批。
func SkillFWWireProject(ctx SkillFWProjectionContext) SkillFWWireProjection {
	out := SkillFWWireProjection{Origin: ctx.Origin}
	if issues := SkillFWValidateOriginRef(ctx.Origin); len(issues) > 0 {
		out.Issues = issues
		return out
	}
	if ctx.Origin.Kind == SkillFWOriginReplay {
		out.Replayed = true
		return out
	}
	applied, replayed := 0, 0
	for _, r := range ctx.Batch {
		switch r.Outcome {
		case SkillFWOutcomeApplied:
			applied++
			out.Logical = append(out.Logical, r.Hits...)
		case SkillFWOutcomeReplay:
			replayed++
		}
	}
	if applied == 0 && replayed > 0 {
		out.Replayed = true
		out.Logical = nil
		return out
	}
	out.Present = skillFWWirePresents(ctx.OneShot)
	return out
}

// skillFWWirePresents 把一次性字段映射为表现段：只拷贝，不重算、不写回入参。
func skillFWWirePresents(one SkillFWOneShotFields) SkillFWPresents {
	p := SkillFWPresents{
		AliveList: append([]SkillFWActorRef(nil), one.AliveList...),
		DeadUnits: append([]SkillFWActorRef(nil), one.DeadUnits...),
		Cooldowns: append([]SkillFWCDPair(nil), one.Cooldowns...),
		SpawnReg:  append([]SkillFWActorRef(nil), one.SpawnReg...),
	}
	for _, hit := range one.TargetHits {
		p.Targets = append(p.Targets, hit.Target)
	}
	byStage := make(map[int32]*SkillFWPresentationSegment, len(one.StagePre)+len(one.StagePost))
	segment := func(stage int32) *SkillFWPresentationSegment {
		if seg, ok := byStage[stage]; ok {
			return seg
		}
		seg := &SkillFWPresentationSegment{Stage: stage}
		byStage[stage] = seg
		return seg
	}
	for _, bag := range one.StagePre {
		seg := segment(bag.StageID)
		seg.Pre = append(seg.Pre, bag)
	}
	for _, bag := range one.StagePost {
		seg := segment(bag.StageID)
		seg.Post = append(seg.Post, bag)
	}
	if len(byStage) == 0 {
		return p
	}
	stages := make([]int32, 0, len(byStage))
	for stage := range byStage {
		stages = append(stages, stage)
	}
	sort.Slice(stages, func(i, j int) bool { return stages[i] < stages[j] })
	p.Segments = make([]SkillFWPresentationSegment, 0, len(stages))
	for _, stage := range stages {
		p.Segments = append(p.Segments, *byStage[stage])
	}
	return p
}
