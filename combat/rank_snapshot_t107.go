package combat

// t107：服务端军衔（RANK）快照与「RANKn 后」条件条款的通用切分。
//
// 【真实源链】
//   model.ArmorGirl.Rank（server/model/model.go:230，存档字段 agf_save.shards/<uid>.db）
//     → game.squadUnitFromBag / sectionSquadLocked 把 ag.Rank 写进
//       combat.SquadUnitInput.Rank（server/game/squad.go，与 t99 的 RankAura 同一处快照定格）
//     → combat.buildSquadFighter 复制到 CombatFighter.Rank（战斗内不再回读存档）
//
// 【取值语义】0 是**合法的未解锁值**（没有军衔节点，原文「RANKn 后」全部不成立）。
// 敌方单位没有军衔来源（EnemyData 无该列）⇒ 恒为 0，绝不默认成最高等级。
// 只有玩家战姬的存档 ArmorGirl.Rank 能写入该字段。
//
// 【为什么不用全局文本缓存】原文按「RANKn 后，…」分段，同 skill×level 在不同
// rank 下的有效条款不同。这里只读 skilltext.DescFor(ov, level)（缓存键是 ov+level，
// 与 rank 无关）并在**每次调用时**重新切分，不写任何 rank 相关的缓存，
// 因此不会出现「先算 rank5 的条款、再给 rank0 用」的跨 rank 污染。

import (
	"regexp"
	"strconv"
	"strings"
)

// reT107RankGate 认原文的「RANK3后，」「RANK 5 后：」等门槛标记（标签已剥）。
var reT107RankGate = regexp.MustCompile(`RANK\s*([0-9]+)\s*后[，,、:：]?`)

// t107RankSegment 原文的一段：Need==0 表示无条件基础段，否则是该门槛之后的段。
type t107RankSegment struct {
	Need int32
	Text string
}

// t107SplitRankSegments 把一段原文按「RANKn后」切成基础段 + 各门槛段（保持原文顺序）。
//
// 例（15021705 L1）：
//
//	[0] Need=0 「…使攻击力最高的 1 名可行动的友军使用普通攻击进行追加攻击。」
//	[1] Need=3 「对目标造成〈防御力下降〉状态…并强化为使攻击力最高的 2 名…」
//	[2] Need=5 「队友每进行 5 次追加攻击后，使自身获得〈追加回合〉。」
//
// 拿不到门槛数字（掩码/缺行）时，该段按 Need=0 保留原文，交由解析方 fail-closed。
func t107SplitRankSegments(text string) []t107RankSegment {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	idx := reT107RankGate.FindAllStringSubmatchIndex(text, -1)
	if len(idx) == 0 {
		return []t107RankSegment{{Need: 0, Text: text}}
	}
	out := make([]t107RankSegment, 0, len(idx)+1)
	if head := strings.TrimSpace(text[:idx[0][0]]); head != "" {
		out = append(out, t107RankSegment{Need: 0, Text: head})
	}
	for i, m := range idx {
		need := int32(0)
		if m[2] >= 0 && m[3] > m[2] {
			if n, err := strconv.Atoi(strings.TrimSpace(text[m[2]:m[3]])); err == nil && n > 0 {
				need = int32(n)
			}
		}
		end := len(text)
		if i+1 < len(idx) {
			end = idx[i+1][0]
		}
		seg := strings.TrimSpace(text[m[1]:end])
		if seg == "" {
			continue
		}
		out = append(out, t107RankSegment{Need: need, Text: seg})
	}
	return out
}
