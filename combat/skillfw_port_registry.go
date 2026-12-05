package combat

// SkillFW 端口注册表与注册快照 — DETAILED_DESIGN §1「组合根与默认未注册 fallback（D-T6-21）」、
// §3 port 行；SHARED_CONTRACTS §1（port 是叶子：只引用 stdlib 与本组纯值/函数形态）。
//
// 文件组归属：本文件是注册表与注册快照的唯一实现位置。端口类型（四类 func 形态与四个旧路径
// 槽）已在 skillfw_ports.go 唯一声明，本文件不重复声明，也不改其默认值。
//
// 注册语义：
//  1. 未注册是默认状态：快照全空，旧请求路径照常走，不构造任何 skillfw 对象、不读新路径配置。
//  2. 一次 Bind 是全量替换：前置校验不通过时注册表保持原状，请求路径看不到"半注册"。
//  3. 请求路径只读快照（值拷贝）决定走新路还是旧路，不读注册表内部字段。

import "sync"

// SkillFWPortBindings 一次注册请求的四个槽位目标；nil 表示该槽保持未注册。
type SkillFWPortBindings struct {
	CastEntry       SkillFWCastPrepareFunc
	SettlementEntry SkillFWSettlementPrepareFunc
	ProjectionSink  SkillFWProjectionFunc
	LegacyOwner     SkillFWLegacyOwnerFunc
}

// SkillFWPortSnapshot 不可变注册视图。组合根发布它，请求路径只读它。
type SkillFWPortSnapshot struct {
	bindings SkillFWPortBindings
}

// CastEntry 已注册的 cast 入口；未注册返回 nil。
func (s SkillFWPortSnapshot) CastEntry() SkillFWCastPrepareFunc { return s.bindings.CastEntry }

// SettlementEntry 已注册的 6019 结算入口；未注册返回 nil。
func (s SkillFWPortSnapshot) SettlementEntry() SkillFWSettlementPrepareFunc {
	return s.bindings.SettlementEntry
}

// ProjectionSink 已注册的投影出口；未注册返回 nil。
func (s SkillFWPortSnapshot) ProjectionSink() SkillFWProjectionFunc { return s.bindings.ProjectionSink }

// LegacyOwner 已注册的旧路径归属查询；未注册返回 nil。
func (s SkillFWPortSnapshot) LegacyOwner() SkillFWLegacyOwnerFunc { return s.bindings.LegacyOwner }

func (s SkillFWPortSnapshot) CastRegistered() bool       { return s.bindings.CastEntry != nil }
func (s SkillFWPortSnapshot) SettlementRegistered() bool { return s.bindings.SettlementEntry != nil }
func (s SkillFWPortSnapshot) ProjectionRegistered() bool { return s.bindings.ProjectionSink != nil }
func (s SkillFWPortSnapshot) LegacyOwnerRegistered() bool {
	return s.bindings.LegacyOwner != nil
}

// Registered 任一槽已注册即表示新路入口存在；false 时整场按原旧路径运行。
func (s SkillFWPortSnapshot) Registered() bool {
	return s.CastRegistered() || s.SettlementRegistered() ||
		s.ProjectionRegistered() || s.LegacyOwnerRegistered()
}

// Complete 四槽齐备：cast 与 6019 两条链路都可切换到新路。
func (s SkillFWPortSnapshot) Complete() bool {
	return s.CastRegistered() && s.SettlementRegistered() &&
		s.ProjectionRegistered() && s.LegacyOwnerRegistered()
}

// SkillFWValidatePortBindings 注册前置：新路入口一旦注册，就必须同时具备投影出口与归属查询
// （cast 与 6019 两条链路都要 Project 与 ReadOwnership），缺项一律拒绝整次注册。
// 单入口先行（只有 cast 或只有 settlement）合法，未注册的另一入口继续走旧路。
func SkillFWValidatePortBindings(b SkillFWPortBindings) []SkillFWIssue {
	entry := b.CastEntry != nil || b.SettlementEntry != nil
	if !entry {
		return nil
	}
	key := SkillFWEffectKey{}
	var out []SkillFWIssue
	if b.ProjectionSink == nil {
		out = append(out, SkillFWNewIssue(SkillFWClsValidation, SkillFWCodeUnknownDomain, key,
			"port bindings register a request entry without a projection sink", true))
	}
	if b.LegacyOwner == nil {
		out = append(out, SkillFWNewIssue(SkillFWClsValidation, SkillFWCodeUnknownDomain, key,
			"port bindings register a request entry without a legacy ownership source", true))
	}
	return out
}

// SkillFWPortRegistry 独立注册表；由组合根持有并发布快照。
// 未构造注册表（nil）等价于默认未注册，因此请求路径无需额外分支（D-T6-21 第 2 步）。
type SkillFWPortRegistry struct {
	mu   sync.RWMutex
	snap SkillFWPortSnapshot
}

// SkillFWNewPortRegistry 空的独立注册表（未注册 = legacy）。
func SkillFWNewPortRegistry() *SkillFWPortRegistry {
	return &SkillFWPortRegistry{}
}

// Snapshot 读取当前注册快照；nil 注册表返回空快照（= 未注册）。
func (r *SkillFWPortRegistry) Snapshot() SkillFWPortSnapshot {
	if r == nil {
		return SkillFWPortSnapshot{}
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.snap
}

// Bind 原子全量替换注册；校验失败时返回原快照与 blocking issue，注册表不变（无半注册）。
// 传入空 bindings 等价于 Reset（退回未注册）。
func (r *SkillFWPortRegistry) Bind(b SkillFWPortBindings) (SkillFWPortSnapshot, []SkillFWIssue) {
	if issues := SkillFWValidatePortBindings(b); len(issues) > 0 {
		return r.Snapshot(), issues
	}
	r.mu.Lock()
	r.snap = SkillFWPortSnapshot{bindings: b}
	r.mu.Unlock()
	return r.Snapshot(), nil
}

// Reset 退回未注册，返回清空后的快照。
func (r *SkillFWPortRegistry) Reset() SkillFWPortSnapshot {
	r.mu.Lock()
	r.snap = SkillFWPortSnapshot{}
	r.mu.Unlock()
	return r.Snapshot()
}

// SkillFWInstallPorts 组合根启动或取消注册时把快照写入旧路径槽（skillfw_ports.go 的四个变量）。
// 请求路径不调用本函数；写入空快照即整场退回 legacy（D-T6-21 第 2/3 步）。
func SkillFWInstallPorts(s SkillFWPortSnapshot) {
	SkillFWRegisterCastEntry(s.bindings.CastEntry)
	SkillFWRegisterSettlementEntry(s.bindings.SettlementEntry)
	SkillFWRegisterProjectionSink(s.bindings.ProjectionSink)
	SkillFWRegisterLegacyOwner(s.bindings.LegacyOwner)
}
