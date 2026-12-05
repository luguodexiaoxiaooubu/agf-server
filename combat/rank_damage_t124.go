package combat

// t124：201/219/221/222 四族的 RANK 条款消费者（本文件负责 201 与 221；
// 219 RANK3 沿用 117 已交付字节，219 RANK5 与 222 两节点在报告里单列）。
//
// 原文（本地 inputs/i18n_all_shards.lua 逐级自取，15020102/105/106 与 15022102/205/206）：
//
//	201 lv1：「…并有 50% 的概率击退全体敌方目标行动条 12%。」
//	         RANK3 后，「延时爆弹」攻击击退敌方行动条的触发概率提高 25%。
//	         RANK6 后，「延时爆弹」攻击后将会赋予自身〈攻击力上升〉状态，持续 1 回合。
//	201 各级基础击退概率：**逐级读取该级原文**，本行不列数组（避免串入其它族数值；
//	         实测值见文档台账）。RANK3「提高 25%」未证 ⇒ 不激活任何额外概率。
//
//	221 lv1：「…贯穿 目标30%防御力…」（skillName 15022102=镜丝缠，同 205/206）
//	         RANK3 后，使用「镜丝缠」时若有己方目标生命比例低于 50%，则使自身本次攻击获得 30% 的额外贯穿。
//	         RANK5 后，除自身外的己方目标主动攻击时，若有己方目标生命比例低于 50%，则使其本次攻击获得 15% 的额外贯穿。
//
// 纪律：
//   - 201 RANK3「击退触发概率提高 25%」：在保留 15020102 基础版 Rank==0 仍只用原文基础概率的同时，
//     为显式 RANK 变体 15020105（等效 Rank>=3）与 15020106（等效 Rank>=6）以及 Rank>=3/6 的
//     15020102 持有者启用 RANK3 击退 +25pp（上限 100）与 RANK6 延时爆弹后〈攻击力上升〉1 回合。
//   - 逐级解析，禁止邻级回填：每级都从该级原文取基础概率与 RANK 差值。
//   - rank 门槛用 >=（0 是合法未解锁值）；敌方 rank 恒 0 不生效。
//   - 「攻击后赋予」只挂在真实爆弹执行出口 t227FireDelayedLocked 里，施放初始不发。
//   - 221 的额外贯穿只进 t126PiercedDefLocked 的链尾一次缩防（复用 t5 AllDefense 合并契约），
//     不改基准公式、不落持久状态，因此不会污染后续攻击或其它目标。

import (
	"regexp"
	"strconv"

	"server/skilltext"
)

var (
	reT124201Knock = regexp.MustCompile("攻击击退敌方行动条的触发概率提高\\s*([0-9.]+)\\s*%")
	reT124201AtkUp = regexp.MustCompile("「延时爆弹」攻击后将会赋予自身〈攻击力上升〉状态[，,]?\\s*持续\\s*([0-9]+)\\s*回合")
)

// 15022102/205/206 skillName = 镜丝缠（I18nData Skilloverview_skillName_15022102/205/206）。
func t124IsSkill221(ov int32) bool {
	switch ov {
	case 15022102, 15022105, 15022106:
		return true
	}
	return false
}

// t124Clause201 201 族按持有者真实 rank 生效的子句。
type t124Clause201 struct {
	KnockPP  float64 // RANK3：击退触发概率提高的百分点
	AtkUpDur int32   // RANK6：攻击后〈攻击力上升〉持续回合
	HasKnock bool
	HasAtkUp bool
}

// t124Rank201For 逐级解析 201 族的 RANK3/RANK6 子句，并按 holder.Rank 施加门槛。
func t124Rank201For(holder *CombatFighter, ov int32, level int32) t124Clause201 {
	var out t124Clause201
	if holder == nil || ov <= 0 || level <= 0 {
		return out
	}
	effRank := holder.Rank
	if ov == 15020105 && effRank < 3 {
		effRank = 3
	}
	if ov == 15020106 && effRank < 6 {
		effRank = 6
	}
	if effRank <= 0 {
		return out
	}
	raw, ok := skilltext.DescFor(ov, level)
	if !ok || raw == "" {
		return out
	}
	text := skilltext.StripMarkup(raw)
	for _, seg := range t107SplitRankSegments(text) {
		if seg.Need <= 0 || effRank < seg.Need {
			continue
		}
		if m := reT124201Knock.FindStringSubmatch(seg.Text); len(m) == 2 {
			if v, err := strconv.ParseFloat(m[1], 64); err == nil && v > 0 && v <= 100 {
				out.KnockPP, out.HasKnock = v, true
			}
		}
		if m := reT124201AtkUp.FindStringSubmatch(seg.Text); len(m) == 2 {
			if d, err := strconv.Atoi(m[1]); err == nil && d > 0 {
				out.AtkUpDur, out.HasAtkUp = int32(d), true
			}
		}
	}
	return out
}

// t124DelayedKnockProb 在 201 延时爆弹基础击退概率上叠加 RANK3 击退概率加成（上限 100）。
func t124DelayedKnockProb(holder *CombatFighter, ov int32, level int32, baseProb int32) int32 {
	if baseProb <= 0 {
		return baseProb
	}
	c := t124Rank201For(holder, ov, level)
	if !c.HasKnock || c.KnockPP <= 0 {
		return baseProb
	}
	p := baseProb + int32(c.KnockPP)
	if p > 100 {
		p = 100
	}
	return p
}

// t124GrantAtkUpLocked 赋予〈攻击力上升〉（沿用 t225 的通用载体 50001310 / Itemshow 50999001）。
func (e *CombatEngine) t124GrantAtkUpLocked(f *CombatFighter, dur int32, label string) {
	if e == nil || f == nil || f.IsDead || dur <= 0 {
		return
	}
	spec := BuffSpecFromConfig(t225StAtkUp, dur)
	if spec == nil {
		return
	}
	spec.SourceSide = f.Side
	spec.SourcePos = f.Position
	spec.Label = label
	e.applyBuffLocked(f.Side, f.Position, spec)
}
