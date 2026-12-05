package combat

// t255：第八批「三技能单套段表 + 同源目标池」（依据 t242 取证 + t253 R1–R7 限定批准）。
//
// ## 根因（已证实，t242/t253）
//
// config.ResolveSkill（config/skill.go:1274-1295）对**多 Skillsum 的等级**做两件互相矛盾的事：
//   - 池参数（TargetAmount/TargetOnly/BoxType/BranchID/SkillType）只取**第一个** sum；
//   - 段表（SkillbranchData.SkillsSeg）却把**每个** sum 的段表 append 进 Rates。
//
// 于是一个等级挂两套 sum 的技能会同时踩两脚：段和 2.0（每目标伤害恰为原文 2 倍）、
// 池参数取首套（可能是变体池）。t240 实测三例：15000403 1271/1653 vs 原文 636/826.5、
// 15003301 1060/1378 vs 530/689、15003703 1040/1301 vs 520/650.5，比值恒 2.00。
//
// 本文件只做一件事：**在本次施放里选定一套 sum**，并让段表与池参数**同源**。
//   - 不改 config/skill.go 的多 sum 累加公共路径：其余 94 条多 sum 技能行为零变化
//     （t242 §6：455 个多 sum 等级里 79 个首末范围不同、48 条文案可判定 27 末位 / 21 首位
//     ⇒ 不存在「一律取首/末位」的通用规则，本文件绝不做全局归一化）。
//   - 不复制技能对象（t219 R1）：sk 是槽位指针，下游冷却/充能/行动权全用它，副本会丢有状态写。
//     这里只返回一份只读选择，由 engine_skill.go 覆写本地的 rates/amount/targetOnly 与本次 res 的
//     SkillSumID/SkillBranchID；sk 一个字段都不动，段数/目标池/show 全部同套。
//   - 判据时点在目标池选择之前（与 t229 的 2701 同一位置、同一理由：协议每个 stage 只有一个
//     sumid/branchid，见 Msg.proto:650-656，逐目标换套在数据结构上不可表达）。
//
// ## 名单里的三行与其证据等级（不许拔高）
//
//	15000403 傀儡之王妮欧 S3「贯雷射流炮」
//	  两套 sum（1100043x / 11000435..39）的池（amount=-1、only=0、markType=1、box=1、type=1）、
//	  show（12000431）、22 段段表**逐元素相同**（SkillbranchData 1300043x/13000435..39 全部
//	  0.02,0.03,0.02,0.03,0.05×18，Σ=1.0）⇒ 任取一套在 damage/段数/wire 上完全等价。
//	  **原版下发哪一套 = 未知（U1）**：两套没有任何可观测差异，取末位只是可重复的定式，
//	  不声称等于原版 wire。
//
//	15003301 幽蓝海蛸梅瑞狄斯 S1「技能干扰」
//	  末位 1100331x（note「幽蓝海蛸梅瑞狄斯1技能」）段表 1 段 [1]、targetOnly=1、show 12003310；
//	  首位 1100332x（note「…1技能-分支表现」）段表 2 段 [0.5,0.5]、targetOnly=0、show 12003320。
//	  两套 Σ=1.0、amount=1 ⇒ **伤害与目标数都不随选择变化**，能观测到的差别只有段数/targetOnly/
//	  show/wire id。「-分支表现」是变体后缀 ⇒ 主口径取无后缀的末位，**这是命名推断，不是原版证明**
//	  （U1 原版套未知、U5 其余同型技能是否同规则未知）。
//
//	15003703 苍雷希尔雷安 S3「3散射」
//	  末位 1100373x（note「弓箭手3散射」）amount=-1 全体、targetOnly=0、markType=1、段表 1 段 [1]、
//	  show 12003730；首位 1100375x（note「弓箭手3散射-单目标」）amount=1、markType=0、4 段
//	  [0.2,0.2,0.2,0.4]、show 12003740。文案 5/5 全体 + amount=-1 + markType=1 三方收敛 ⇒
//	  末位即实战分支，三条都是配表/文案证据（非本实现自证）。
//	  **单体变体在什么时点触发 = 未知（U3）**：原文没有条件句，本实现不实现任何切换。
//
// ## 明确不做的（t253 R7）
//   - 不做全局归一化/通用首末位规则/复用 2701 的 bsType==1 判据（本批 box/skillType 全为 1，
//     该判据在本批没有区分力）；
//   - 不改配表、不加字段、不动 targetOnly 的跨套混搭、不实现 15000403 的「能量≥100 强化」形态
//     （两套 sum 里都无载体：cost/cpGain/isCharge/STParam 全空，见 t242 §5）；
//   - 不修 15003703 的 L4 文案倍率（I18n 字序错位 ⇒ TotalRate fail-open 2.42，t254 已另立），
//     本文件只在文档里保留其观测与限制，不掩盖、不搭车；
//   - 无环境变量开关（t253/A：本合同无开关项）。回滚 = 把 batch8FormSkills 置空，
//     立刻回到改动前的「段和 2.0 + 首套池」行为（测试 TestT255RollbackEmptiesList 实测）。
//
// ## 未证
//   - U1：原版每个等级实际下发哪一套（0403 等价无可观测差异；3301 只有命名证据）；
//   - U2：能量强化形态是否真实存在（无载体，未实现）；
//   - U3：3703 单体变体的触发时点（原文无条件句，未实现）；
//   - U4：L4 倍率污染（t254 另立）；
//   - U5：其余 12 个「首末不同池」的多 sum 技能是否也该按同法选套（本文件不加名单）；
//   - 客户端侧零验证：只核对 Lua 消费点（见 T255_CLIENT_CHECKLIST.md §5），未经真机。

import (
	"fmt"
	"log"
	"sync"

	"server/config"
)

// batch8FormRule 是名单一行的选套规则。
//
// 选法**只有一种**：取该等级 sum 列表的**最后一项**。规则里剩下的字段全部是**结构断言**，
// 用来在配表被改动/导出损坏时 fail-open（保留旧叠加行为并打一次日志），
// 而不是用来改选另一套——没有「按字段挑套」的路径，避免变成通用规则。
type batch8FormRule struct {
	// Note 该技能的选套依据（一条一行，写进文档与日志）。
	Note string
	// Evidence 证据等级：原版直接证据 / 等价任取 / 命名推断。
	Evidence string
	// WantAllTargets=true 表示选中套必须是全体（targetAmount==-1）。
	WantAllTargets bool
	// WantSegs>0 表示选中套的段数必须等于该值（0 = 不校验段数）。
	WantSegs int
}

// batch8FormSkills 是本次唯一的白名单：**只有三行**。
// 其余 94 条多 sum 技能一行都不加（t242 §6：不存在通用规则）。
// 回滚：置空（或删掉对应行）即回到改动前行为。
var batch8FormSkills = map[int32]batch8FormRule{
	15000403: {
		Note:     "两套 sum 池/段表/show 逐元素等价 ⇒ 任取末位；原版 wire 套未知（U1）",
		Evidence: "等价任取",
		// 两套都是全体（amount=-1），结构断言保持同一口径；段数 22 属配表值，不做常量校验。
		WantAllTargets: true,
	},
	15003301: {
		Note:     "首位带「-分支表现」变体后缀 ⇒ 主口径取无后缀末位；段 1 段 targetOnly=1",
		Evidence: "命名推断（U1/U5 开放）",
		WantSegs: 1,
	},
	15003703: {
		Note:           "文案 5/5 全体 + amount=-1 + markType=1 三方收敛 ⇒ 末位为实战分支；段 1 段",
		Evidence:       "文案+配表直接证据（单体变体时点 U3 未知）",
		WantAllTargets: true,
		WantSegs:       1,
	},
}

// batch8FormWarned 结构断言失败时每个 (ovID, level) 只打一次日志。
var batch8FormWarned sync.Map

// batch8FormSelectForCast 为本次施放给出「单套段表 + 同源池参数」。
// ok=false 表示「本次不接管」：不在名单、等级非法、配表取不到、或结构断言不成立时
// 一律回落到旧行为（段表叠加 + 首套池），失败方向 fail-open，绝不半途改一半。
//
// 与 t229 的 formSelectForCast 互斥：名单 {15000403,15003301,15003703} ∩ {15002701} = ∅，
// 因此两段覆写在 engine_skill.go 里谁先谁后都不改变结果（TestT2552701Untouched 实测）。
func batch8FormSelectForCast(sk *CombatSkill) (formChoice, bool) {
	if sk == nil {
		return formChoice{}, false
	}
	return batch8FormChoiceForSkill(sk.OverviewID, sk.SkillLevel)
}

// batch8FormChoiceForSkill 是选套的唯一实现（供 engine 与测试共用）。
//
// 只读 config 单例：不写任何缓存副本，配表热更/重载后下一次施放立刻按新值选（与 t229 同口径）。
func batch8FormChoiceForSkill(ovid, lv int32) (formChoice, bool) {
	rule, listed := batch8FormSkills[ovid]
	if !listed {
		return formChoice{}, false
	}
	mgr := config.GetConfigManager()
	if mgr == nil {
		return formChoice{}, false
	}
	ov, ok := mgr.GetSkillOverview(ovid)
	if !ok || ov == nil {
		return formChoice{}, false
	}
	if lv < 1 || lv > ov.MaxLevel {
		// 越级/0 级不接管：那时取到的是别级的装配，不猜（与 t229 同一条纪律）。
		return formChoice{}, false
	}
	sums := ov.Level(lv)
	if len(sums) < 2 {
		// 该等级只有一套 sum ⇒ 没有「叠加」可修，走旧路径（零行为变化）。
		return formChoice{}, false
	}
	sumID := sums[len(sums)-1]
	sum, ok := mgr.GetSkillSum(sumID)
	if !ok || sum == nil {
		batch8FormWarnf(ovid, lv, "末位 sum=%d 取不到 Skillsum 行", sumID)
		return formChoice{}, false
	}
	br, ok := mgr.GetSkillBranch(sum.FloorBranch)
	if !ok || br == nil || len(br.SkillsSeg) == 0 {
		batch8FormWarnf(ovid, lv, "末位 sum=%d 的 branch=%d 无 SkillsSeg", sumID, sum.FloorBranch)
		return formChoice{}, false
	}
	// 结构断言（不是选套依据）：配表变了就 fail-open，不静默换池。
	if rule.WantAllTargets && sum.TargetAmount != -1 {
		batch8FormWarnf(ovid, lv, "末位 sum=%d 的 targetAmount=%d，期望 -1（全体）", sumID, sum.TargetAmount)
		return formChoice{}, false
	}
	if rule.WantSegs > 0 && len(br.SkillsSeg) != rule.WantSegs {
		batch8FormWarnf(ovid, lv, "末位 sum=%d 的段数=%d，期望 %d", sumID, len(br.SkillsSeg), rule.WantSegs)
		return formChoice{}, false
	}
	// 拷贝段表：engine 侧 rates 是本次施放的局部量，后续可能被就地改写，
	// 绝不能把配表切片直接交给它（t229 返回的是配表切片，此处取更稳的拷贝，语义等价）。
	seg := make([]float64, len(br.SkillsSeg))
	copy(seg, br.SkillsSeg)
	return formChoice{
		Rates:      seg,
		Amount:     sum.TargetAmount,
		TargetOnly: sum.TargetOnly,
		SumID:      sumID,
		BranchID:   sum.FloorBranch,
	}, true
}

// batch8FormWarnf 每个 (ovID, level) 只落一条日志，避免每回合刷屏。
func batch8FormWarnf(ovid, lv int32, format string, args ...interface{}) {
	key := int64(ovid)*100 + int64(lv)
	if _, loaded := batch8FormWarned.LoadOrStore(key, struct{}{}); loaded {
		return
	}
	// 不用「非常量 format」形态调用 log.Printf（go vet printf 检查会报），先拼好再落一条。
	log.Printf("[COMBAT] 第八批单套段表 fail-open ov=%d lv=%d: %s（保留旧叠加行为）", ovid, lv, fmt.Sprintf(format, args...))
}
