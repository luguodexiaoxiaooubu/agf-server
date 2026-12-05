package handler

// 公会 Boss（M18: 20000-20007）业务处理器。
//
// Batch 6B Wave1（2026-12-02）起：
//   - 关卡/任务/奖励全部来自配表：GuildBossSection（活动 600 -> 241..244）、
//     GuildBossTask（61001..61024）、RewardpoolData 的 First/Ordinary 固定池；
//   - 内部血量用千分比（0..1000），对外统一换算 0..100 百分比；
//   - 每日免费 3 次畅打，购买次数仍读 SystemconfigData[99900187]；
//   - 老存档 HPScale<2 一次性迁移，保留通关/日志/任务已领状态。
//
// 多人兼容语义：Boss 血量/次数/任务是「公会级共享状态」，全部读改写都在
// storage.GuildTx 的写锁内串行完成；同一公会的多个客户端并发 settle 时按到达序
// 扣血，不会出现负血或重复记功（RemainHP 下限钳到 0，日志只记一次击杀）。

import (
	"log"
	"os"
	"sort"
	"strings"

	"google.golang.org/protobuf/proto"

	"server/config"
	"server/game"
	"server/model"
	"server/pb"
	"server/storage"
)

// 公会 Boss 活动周期与容错参数。
//
// Batch 6B Wave1：每日免费次数由 1 提升到 3（主人 2026-12-02 拍板畅打口径）；
// 购买次数上限仍读 SystemconfigData_Xls(99900187).data2[3]（当前为 2）。
const (
	guildBossActivityPeriod int64 = 7 * 86400 // 一期 7 天
	guildBossFreeCount      int32 = 3         // 每日免费挑战次数
	// t76：购买上限 2。依据 SystemconfigData_Xls(99900187).data2[3]=2，
	// 客户端购买按钮在 BuyCount>=2 时置灰。
	guildBossBuyMax      int32 = 2
	guildBossLogPageSize int32 = 20

	// guildBossHPScaleMilli 是内部血量口径版本：2=千分比（0..1000）。
	guildBossHPScaleMilli int32 = 2
	// guildBossHPMilliMax 是单关满血千分比（100% = 1000‰）。
	guildBossHPMilliMax int64 = 1000
	// guildBossLegacyStageHP 是旧存档每关满血绝对值（HPScale<2）。
	guildBossLegacyStageHP int64 = 1000000

	guildBossAlwaysOpenEnv = "AGF_GUILD_BOSS_ALWAYS_OPEN"
	// guildBossLegacyPromotionID 是 Wave1 使用的合成活动 id。Wave2 改用
	// 真实历史行 44（原生中文标题）后，旧存档按「同一活动」迁移，不重置进度。
	guildBossLegacyPromotionID int32 = 900200
)

// guildBossAlwaysOpenEnabled 报告是否启用「同盟推演常开」改造（默认开启）。
// 关闭后退回纯官方行为：19002 不补合成行，20000 的 activityId 沿用旧期号公式。
func guildBossAlwaysOpenEnabled() bool {
	raw, ok := os.LookupEnv(guildBossAlwaysOpenEnv)
	if !ok {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "0", "false", "off", "no":
		return false
	default:
		return true
	}
}

// bossActivityID 返回 20000 mainInfo.activityId。
//
// 常开模式：返回与 19002 合成行一致的 game.GuildBossPromotionID（44），
// 保证客户端 UIGBR_MainCtrl 的 PromotionInfoManager.GetDataByID 命中非 nil。
// 关闭开关时保留旧口径（Unix 天推导期号），纯官方配置行为不变。
func bossActivityID(now int64) int32 {
	if guildBossAlwaysOpenEnabled() {
		return game.GuildBossPromotionID
	}
	return int32(now/guildBossActivityPeriod) + 1
}

// guildBossStageSet 返回当前代关卡集合（当前为 600 -> 241..244）。
func guildBossStageSet() (int32, []config.GuildBossSectionEntry) {
	return config.CurrentGuildBossStageSetID()
}

// bossHPPercent 把内部千分比剩余血量换算成客户端 0..100 百分比。
//
// 向上取整：只要还有一丝血就不显示 0（0 专用于「已击破」），
// 击破时 RemainHP 精确钳到 0，因此客户端 UIGBR_BattleSettlementCtrl
// 的 remainHP==0 判定只在真实击破时成立。
func bossHPPercent(remainMilli int64) int32 {
	if remainMilli <= 0 {
		return 0
	}
	p := int32((remainMilli + 9) / 10)
	if p > 100 {
		p = 100
	}
	return p
}

// ensureBoss 保证公会 Boss 状态处于「当前代 + 当前期 + 当日刷新」口径。
//
// 迁移顺序：先处理 HPScale<2 的老存档（保留通关/日志/任务已领），再判断
// 期号/关卡代变化是否需要重置，最后补齐缺项并刷新每日免费次数。
func ensureBoss(g *model.GuildRecord, now int64) *model.GuildBossState {
	b := g.BossState()
	day := guildDayStart(now)
	periodEnd := (now/guildBossActivityPeriod + 1) * guildBossActivityPeriod
	activity := bossActivityID(now)
	stageSet, rows := guildBossStageSet()

	if b.HPScale < guildBossHPScaleMilli {
		migrateLegacyBossState(b, stageSet, rows, activity, periodEnd)
	} else if b.ActivityID != activity || b.StageSetID != stageSet || b.EndTime != periodEnd {
		// Wave2：旧合成 id 900200 -> 真实行 id 44 只是标题/主键替换，
		// 活动内容与进度完全一致，绝不因此清空关卡/任务/日志。
		legacyActivityRename := b.ActivityID == guildBossLegacyPromotionID && activity == game.GuildBossPromotionID
		if !legacyActivityRename {
			resetBossState(b, stageSet, rows, activity, periodEnd)
		}
	}

	// 迁移/重置后仍可能缺字段（例如空公会 Boss 状态），这里做幂等补齐。
	if b.ActivityID != activity {
		b.ActivityID = activity
	}
	if b.StageSetID != stageSet {
		b.StageSetID = stageSet
	}
	if b.EndTime != periodEnd {
		b.EndTime = periodEnd
	}
	if b.RefreshTime < day {
		b.RefreshTime = day
		b.FreeCount = guildBossFreeCount
		b.PayCount = 0
		b.BuyCount = 0
	}
	ensureBossEntries(b, rows, periodEnd)
	ensureBossTasks(b, stageSet)
	recomputeBossTotalRemainHP(b)
	return b
}

// resetBossState 清空一代公会 Boss 进度（换期/换关卡代时）。
func resetBossState(b *model.GuildBossState, stageSet int32, rows []config.GuildBossSectionEntry, activity int32, periodEnd int64) {
	b.ActivityID = activity
	b.StageSetID = stageSet
	b.HPScale = guildBossHPScaleMilli
	b.EndTime = periodEnd
	b.Hurt = 0
	b.RemainHP = 0
	b.Logs = nil
	// 新一期/新关卡代开始：至少补足当日免费次数（周界与自然日不重合时
	// 08:00 换期不会等到次日 00:00 才恢复畅打）。
	if b.FreeCount < guildBossFreeCount {
		b.FreeCount = guildBossFreeCount
	}
	b.Bosses = map[int32]*model.GuildBossEntry{}
	b.Tasks = map[int32]*model.GuildBossTaskState{}
	ensureBossEntries(b, rows, periodEnd)
	ensureBossTasks(b, stageSet)
}

// migrateLegacyBossState 把旧绝对值血量（每关 1,000,000）与旧任务 1..3
// 平滑迁移到当前代的 4 关千分比口径。
//
// 红线：不清日志、不重复发奖。旧任务 State==2（已领）映射到新表前三条
// FunType==2 任务并保持已领；State==1 保持可领；State==0 不迁移。
func migrateLegacyBossState(b *model.GuildBossState, stageSet int32, rows []config.GuildBossSectionEntry, activity int32, periodEnd int64) {
	oldBosses := b.Bosses
	oldTasks := b.Tasks
	oldHurt := b.Hurt
	oldLogs := b.Logs

	b.ActivityID = activity
	b.StageSetID = stageSet
	b.HPScale = guildBossHPScaleMilli
	b.EndTime = periodEnd
	b.Hurt = oldHurt
	b.Logs = oldLogs
	b.Bosses = map[int32]*model.GuildBossEntry{}
	b.Tasks = map[int32]*model.GuildBossTaskState{}
	// 畅打口径：升级当天若旧存档免费次数不足 3 次，补足到 3（不回收已购买次数）。
	if b.FreeCount < guildBossFreeCount {
		b.FreeCount = guildBossFreeCount
	}

	for i, row := range rows {
		entry := &model.GuildBossEntry{
			TableID:    row.ID,
			IsLock:     row.UnlockBossID != 0,
			RemainHP:   guildBossHPMilliMax,
			RemainTime: periodEnd,
		}
		var old *model.GuildBossEntry
		if oldBosses != nil {
			if v := oldBosses[row.ID]; v != nil {
				old = v
			} else if i < 3 {
				old = oldBosses[int32(i+1)]
			}
		}
		if old != nil {
			entry.LockAG = old.LockAG
			entry.LockEquip = old.LockEquip
			if old.RemainTime > 0 && old.RemainTime <= periodEnd {
				entry.RemainTime = old.RemainTime
			}
			if old.IsComplete || old.RemainHP <= 0 {
				entry.IsComplete = true
				entry.RemainHP = 0
			} else if old.RemainHP < guildBossLegacyStageHP {
				// 向上取整：只要旧血量还有一丝，就不会迁移成 0（0 专用于已击破）。
				milli := (old.RemainHP*guildBossHPMilliMax + guildBossLegacyStageHP - 1) / guildBossLegacyStageHP
				if milli < 1 {
					milli = 1
				}
				if milli > guildBossHPMilliMax {
					milli = guildBossHPMilliMax
				}
				entry.RemainHP = milli
			}
		}
		b.Bosses[row.ID] = entry
	}

	// 链式一致性：后一关已通关 => 前置关卡必然已通关。
	for i := len(rows) - 1; i > 0; i-- {
		cur := b.Bosses[rows[i].ID]
		prev := b.Bosses[rows[i-1].ID]
		if cur == nil || prev == nil {
			continue
		}
		if cur.IsComplete && !prev.IsComplete {
			prev.IsComplete = true
			prev.RemainHP = 0
		}
	}

	ensureBossTasks(b, stageSet)

	// 旧任务 1..3 -> 新表前三条 FunType==2（击杀 241/242/243）。
	for i := int32(1); i <= 3; i++ {
		old := oldTasks[i]
		if old == nil || (old.State != 1 && old.State != 2) {
			continue
		}
		targetID := nthGuildBossTaskByFunType(stageSet, 2, int(i))
		if targetID == 0 {
			continue
		}
		task := b.Tasks[targetID]
		if task == nil || task.State != 0 {
			continue
		}
		task.State = old.State
		task.CurSchedule = task.MaxSchedule
		task.FirstKillPlayer = old.FirstKillPlayer
	}

	// 已通关的关卡无论旧任务状态如何，都让对应 FunType==2 任务进入可领。
	for _, row := range rows {
		entry := b.Bosses[row.ID]
		if entry == nil || !entry.IsComplete {
			continue
		}
		for _, taskRow := range config.AllGuildBossTasksByActivity(stageSet) {
			if taskRow.FunType != 2 || len(taskRow.Parameter) == 0 || taskRow.Parameter[0] != row.ID {
				continue
			}
			task := b.Tasks[taskRow.ID]
			if task != nil && task.State == 0 {
				task.CurSchedule = task.MaxSchedule
				task.State = 1
			}
		}
	}

	// 锁定链：无前置的难度解锁；前置已通关的也解锁；其余保持锁定。
	for _, row := range rows {
		entry := b.Bosses[row.ID]
		if entry == nil {
			continue
		}
		if row.UnlockBossID == 0 {
			entry.IsLock = false
		} else if prev := b.Bosses[row.UnlockBossID]; prev != nil && prev.IsComplete {
			entry.IsLock = false
		}
	}
	recomputeBossTotalRemainHP(b)
}

// ensureBossEntries 幂等补齐/规范化当前代关卡条目。
func ensureBossEntries(b *model.GuildBossState, rows []config.GuildBossSectionEntry, periodEnd int64) {
	if b.Bosses == nil {
		b.Bosses = map[int32]*model.GuildBossEntry{}
	}
	if len(rows) == 0 {
		return
	}
	for _, row := range rows {
		entry := b.Bosses[row.ID]
		if entry == nil {
			entry = &model.GuildBossEntry{
				TableID:    row.ID,
				IsLock:     true,
				RemainHP:   guildBossHPMilliMax,
				RemainTime: periodEnd,
			}
			b.Bosses[row.ID] = entry
		}
		entry.TableID = row.ID
		if entry.RemainHP < 0 {
			entry.RemainHP = 0
		}
		if entry.RemainHP > guildBossHPMilliMax {
			entry.RemainHP = guildBossHPMilliMax
		}
		if entry.IsComplete {
			entry.RemainHP = 0
		}
		if entry.RemainTime <= 0 || entry.RemainTime > periodEnd {
			entry.RemainTime = periodEnd
		}
		if row.UnlockBossID == 0 {
			entry.IsLock = false
		} else if prev := b.Bosses[row.UnlockBossID]; prev != nil && prev.IsComplete {
			entry.IsLock = false
		}
	}
}

// ensureBossTasks 幂等补齐当前代的真实任务（活动 600：61001..61024）。
func ensureBossTasks(b *model.GuildBossState, stageSet int32) {
	if b.Tasks == nil {
		b.Tasks = map[int32]*model.GuildBossTaskState{}
	}
	for _, row := range config.AllGuildBossTasksByActivity(stageSet) {
		if b.Tasks[row.ID] != nil {
			continue
		}
		max := int32(1)
		if len(row.Parameter) >= 2 && row.Parameter[1] > 0 {
			max = row.Parameter[1]
		}
		b.Tasks[row.ID] = &model.GuildBossTaskState{
			TaskID:      row.ID,
			State:       0,
			CurSchedule: 0,
			MaxSchedule: max,
		}
	}
}

// nthGuildBossTaskByFunType 返回某代任务中第 n 条（1 基）指定 FunType 的任务 id。
func nthGuildBossTaskByFunType(stageSet int32, funType int32, n int) int32 {
	if n <= 0 {
		return 0
	}
	rows := config.AllGuildBossTasksByActivity(stageSet)
	sort.Slice(rows, func(i, j int) bool { return rows[i].ID < rows[j].ID })
	count := 0
	for _, row := range rows {
		if row.FunType != funType {
			continue
		}
		count++
		if count == n {
			return row.ID
		}
	}
	return 0
}

// recomputeBossTotalRemainHP 维护活动级聚合血量（内部千分比）。
// 20000/20007 对外只使用单关 bossHPPercent，聚合值仅用于存档完整性。
func recomputeBossTotalRemainHP(b *model.GuildBossState) {
	if b == nil {
		return
	}
	var total int64
	for _, entry := range b.Bosses {
		if entry == nil {
			continue
		}
		if entry.IsComplete || entry.RemainHP < 0 {
			continue
		}
		total += entry.RemainHP
	}
	b.RemainHP = total
}

// bossMainInfoNoNames 组装 GUILDBOSSMAININFO 骨架（锁内用）：TaskInfos 的 FirstKillPlayer 留空，并且返回与 TaskInfos 一一对应的首杀 uid 列表。
// 锁内只保存 uid，锁外再用 bossUserName 翻译显示名，避免 GuildTx 锁内调 FindFriendCandidate 递归 RLock 死锁（参照 guild.go 两阶段模式）。
func bossMainInfoNoNames(g *model.GuildRecord, b *model.GuildBossState) (*pb.GuildBossMainInfoWire, []int32) {
	if b == nil {
		return &pb.GuildBossMainInfoWire{}, nil
	}
	ids := make([]int32, 0, len(b.Bosses))
	for id := range b.Bosses {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	tasks, taskUIDs := bossTaskWiresNoNames(b)
	info := &pb.GuildBossMainInfoWire{
		ActivityID:  b.ActivityID,
		FreeCount:   b.FreeCount,
		RefreshTime: b.RefreshTime,
		PayCount:    b.PayCount,
		BuyCount:    b.BuyCount,
		EndTime:     b.EndTime,
		TaskInfos:   tasks,
	}
	for _, id := range ids {
		e := b.Bosses[id]
		if e == nil {
			continue
		}
		info.BossInfos = append(info.BossInfos, &pb.GuildBossInfoWire{
			TableID:    e.TableID,
			IsLock:     e.IsLock,
			IsComplete: e.IsComplete,
			RemainHP:   int64(bossHPPercent(e.RemainHP)),
			RemainTime: e.RemainTime,
			LockAG:     e.LockAG,
			LockEquip:  e.LockEquip,
		})
	}
	return info, taskUIDs
}

// fillBossTaskNames 在锁外填充首杀显示名（只调 bossUserName/FindFriendCandidate，不持 GuildTx 锁）。
func fillBossTaskNames(tasks []*pb.GuildBossTaskInfoWire, uids []int32, nameOf func(uid int32) string) {
	if len(tasks) == 0 || len(uids) == 0 || nameOf == nil {
		return
	}
	for i, w := range tasks {
		if w == nil || i >= len(uids) {
			continue
		}
		if uids[i] > 0 {
			w.FirstKillPlayer = nameOf(uids[i])
		} else {
			w.FirstKillPlayer = ""
		}
	}
}

// fillBossMainInfoNames 填充 MainInfo 内 TaskInfos 的首杀名（锁外）。
func fillBossMainInfoNames(info *pb.GuildBossMainInfoWire, uids []int32, nameOf func(uid int32) string) {
	if info == nil {
		return
	}
	fillBossTaskNames(info.TaskInfos, uids, nameOf)
}

// bossTaskWiresNoNames 按 TaskID 升序导出 Boss 任务线格式骨架（锁内用）：FirstKillPlayer 留空，并且返回一一对应的首杀 uid。
// 锁内只保存 uid，锁外再由 fillBossTaskNames 翻译显示名，不在锁内调 FindFriendCandidate。
func bossTaskWiresNoNames(b *model.GuildBossState) ([]*pb.GuildBossTaskInfoWire, []int32) {
	if b == nil || len(b.Tasks) == 0 {
		return nil, nil
	}
	ids := make([]int32, 0, len(b.Tasks))
	for id := range b.Tasks {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	out := make([]*pb.GuildBossTaskInfoWire, 0, len(ids))
	uids := make([]int32, 0, len(ids))
	for _, id := range ids {
		t := b.Tasks[id]
		if t == nil {
			continue
		}
		out = append(out, &pb.GuildBossTaskInfoWire{
			TaskID:          t.TaskID,
			State:           t.State,
			CurSchedule:     t.CurSchedule,
			MaxSchedule:     t.MaxSchedule,
			FirstKillPlayer: "",
		})
		uids = append(uids, t.FirstKillPlayer)
	}
	return out, uids
}

// bossLogWires 导出击杀日志（客户端 20003/20006 用 rep 列表；按时间倒序）。
func bossLogWires(b *model.GuildBossState, offset, limit int32) []*pb.GuildBossLogWire {
	if b == nil || len(b.Logs) == 0 {
		return nil
	}
	if offset < 0 {
		offset = 0
	}
	if limit <= 0 {
		limit = guildBossLogPageSize
	}
	logs := append([]*model.GuildBossLogEntry(nil), b.Logs...)
	sort.Slice(logs, func(i, j int) bool { return logs[i].KillTime > logs[j].KillTime })
	out := make([]*pb.GuildBossLogWire, 0, limit)
	for i := int(offset); i < len(logs) && int32(len(out)) < limit; i++ {
		out = append(out, &pb.GuildBossLogWire{
			UserName: logs[i].UserName,
			BossID:   logs[i].BossID,
			First:    logs[i].First,
			KillTime: logs[i].KillTime,
		})
	}
	return out
}

// bossUserName 取玩家显示名（存档无档案时回退「指挥官」）。
func (h *GuildHandler) bossUserName(uid int32) string {
	if e, ok := h.store.FindFriendCandidate("", uid); ok && e.Name != "" {
		return e.Name
	}
	return "指挥官"
}

// firstKillPlayerName 把存档里的首杀者 uid 翻成客户端要的显示名。
//
// GuildBoss.proto:43 是 `optional string firstKillPlayer`，所以绝不能把 uid
// 数字当名字下发（那是本次修掉的 P0：原代码用 Varint 写 int32，wire type 与
// string 不符，客户端严格解码会整包失败）。
//
// uid<=0 或查不到名字时返回空串 —— 空串在 Marshal 时被省略，
// 客户端据此判定「无人首杀」，与「首杀者名字为空」不混淆。
func firstKillPlayerName(nameOf func(uid int32) string, uid int32) string {
	if uid <= 0 || nameOf == nil {
		return ""
	}
	return nameOf(uid)
}

func (h *GuildHandler) handleBossMain(uid int32, body []byte) []byte {
	var code int32 = errOK
	var info *pb.GuildBossMainInfoWire
	now := guildNow()
	var mainUIDs []int32
	h.store.GuildTx(func(gw *storage.GuildWorld) {
		g := gw.GuildOf(uid)
		if g == nil {
			code = errNotInGuild
			return
		}
		b := ensureBoss(g, now)
		// 两阶段：锁内只取骨架+uid，锁外再翻译显示名，避免死锁。
		info, mainUIDs = bossMainInfoNoNames(g, b)
	})
	fillBossMainInfoNames(info, mainUIDs, h.bossUserName)
	rsp := pb.NewWireBuf(512)
	rsp.Varint(1, int64(code))
	if info != nil {
		rsp.Msg(2, pb.MarshalGuildBossMainInfo(info))
	}
	return rsp.Bytes()
}

// bossBuyCountConfig 从 SystemconfigData_Xls[99900187].data2={1075,6,2} 读取购买挑战次数的消耗与每日上限。
// 真源：client_dump/lua/UI/UIGBR_BuyNum/UIGBR_BuyNumCtrl.lua:24-27、GBRDataManager.lua:30。
func bossBuyCountConfig() (costItemID, unitCost, maxBuy int32) {
	costItemID, unitCost, maxBuy = 1075, 6, guildBossBuyMax
	if cfg := config.GetConfigManager(); cfg != nil {
		if sc, ok := cfg.GetSystemConfig(99900187); ok && sc != nil {
			if d2 := sc.Data2Ints(); len(d2) >= 3 {
				if d2[0] > 0 {
					costItemID = d2[0]
				}
				if d2[1] > 0 {
					unitCost = d2[1]
				}
				if d2[2] > 0 {
					maxBuy = d2[2]
				}
			}
		}
	}
	return costItemID, unitCost, maxBuy
}

// handleBossBuyCount 对应 20001 BuyChallengeCount：购买挑战次数（校验并扣除 Systemconfig 99900187 配置消耗）。
func (h *GuildHandler) handleBossBuyCount(uid int32, body []byte) []byte {
	f, err := pb.ParseFields(body)
	if err != nil {
		return errRsp(errOperationNotAllow)
	}
	costItemID, unitCost, maxBuy := bossBuyCountConfig()
	count := f.Int32(1)
	if count == 0 {
		count = 1
	}
	if count < 0 || count > maxBuy {
		return errRsp(errOperationNotAllow)
	}
	totalCost64 := int64(count) * int64(unitCost)
	if totalCost64 <= 0 || totalCost64 > int64(1<<31-1) {
		return errRsp(errOperationNotAllow)
	}
	totalCost := int32(totalCost64)
	now := guildNow()
	var preCode int32 = errOK
	h.store.GuildTx(func(gw *storage.GuildWorld) {
		g := gw.GuildOf(uid)
		if g == nil {
			preCode = errNotInGuild
			return
		}
		b := ensureBoss(g, now)
		if int64(b.BuyCount)+int64(count) > int64(maxBuy) {
			preCode = errOperationNotAllow
			return
		}
	})
	if preCode != errOK {
		return errRsp(preCode)
	}

	isCurrencyCost := costItemID == pb.CoinGold || costItemID == pb.CoinDiamond || costItemID == pb.CoinVDiamond || costItemID == pb.CoinStrength
	if isCurrencyCost {
		if !h.store.DeductCurrency(uid, costItemID, totalCost) {
			return errRsp(int32(pb.ErrorEnum_ErrorEnum_InsufficientToConsume))
		}
	} else {
		if _, ok := h.store.ConsumePlayerItem(uid, costItemID, totalCost); !ok {
			return errRsp(int32(pb.ErrorEnum_ErrorEnum_InsufficientToConsume))
		}
	}

	var code int32 = errOK
	var payCount, buyCount int32
	var needRefund bool
	h.store.GuildTx(func(gw *storage.GuildWorld) {
		g := gw.GuildOf(uid)
		if g == nil {
			code = errNotInGuild
			needRefund = true
			return
		}
		b := ensureBoss(g, now)
		if int64(b.BuyCount)+int64(count) > int64(maxBuy) {
			code = errOperationNotAllow
			needRefund = true
			return
		}
		b.BuyCount += count
		b.PayCount += count
		payCount, buyCount = b.PayCount, b.BuyCount
	})
	if needRefund {
		if isCurrencyCost {
			h.store.GrantRewards(uid, []*pb.Reward{{DefId: proto.Int32(costItemID), Count: proto.Int32(totalCost)}})
		} else {
			h.store.AddPlayerItem(uid, costItemID, totalCost)
		}
		return errRsp(code)
	}
	rsp := pb.NewWireBuf(24)
	rsp.Varint(1, int64(code)).Varint(2, int64(payCount)).Varint(3, int64(buyCount))
	return rsp.Bytes()
}

// handleBossAbandon 对应 20002 AbandonBoss：放弃当前挑战。
//
// MIN-COMPAT：官方「放弃」是否返还次数/重置血量未确证。这里只把该关从锁定
// 状态解除并保持血量不变（不虚拟回血），rsp 回 ABANDONBOSS_S2C 的 bossInfo（required）。
func (h *GuildHandler) handleBossAbandon(uid int32, body []byte) []byte {
	f, err := pb.ParseFields(body)
	if err != nil {
		return errRsp(errOperationNotAllow)
	}
	bossID := f.Int32(1)
	var code int32 = errOK
	var boss *pb.GuildBossInfoWire
	now := guildNow()
	h.store.GuildTx(func(gw *storage.GuildWorld) {
		g := gw.GuildOf(uid)
		if g == nil {
			code = errNotInGuild
			return
		}
		b := ensureBoss(g, now)
		e := b.Bosses[bossID]
		if e == nil {
			code = errNotFindBoss
			return
		}
		if e.IsComplete {
			code = errOperationNotAllow
			return
		}
		e.IsLock = false
		boss = &pb.GuildBossInfoWire{
			TableID:    e.TableID,
			IsLock:     e.IsLock,
			IsComplete: e.IsComplete,
			RemainHP:   int64(bossHPPercent(e.RemainHP)),
			RemainTime: e.RemainTime,
			LockAG:     e.LockAG,
			LockEquip:  e.LockEquip,
		}
	})
	rsp := pb.NewWireBuf(96)
	rsp.Varint(1, int64(code))
	if boss == nil {
		boss = &pb.GuildBossInfoWire{}
	}
	rsp.Msg(2, pb.MarshalGuildBossInfo(boss))
	return rsp.Bytes()
}

func (h *GuildHandler) handleBossTaskList(uid int32, body []byte) []byte {
	f, err := pb.ParseFields(body)
	page := int32(0)
	if err == nil {
		page = f.Int32(1) - 1
		if page < 0 {
			page = 0
		}
	}
	var code int32 = errOK
	var logs []*pb.GuildBossLogWire
	var tasks []*pb.GuildBossTaskInfoWire
	var taskUIDs []int32
	now := guildNow()
	h.store.GuildTx(func(gw *storage.GuildWorld) {
		g := gw.GuildOf(uid)
		if g == nil {
			code = errNotInGuild
			return
		}
		b := ensureBoss(g, now)
		logs = bossLogWires(b, page*guildBossLogPageSize, guildBossLogPageSize)
		// 两阶段：锁内只取骨架+uid，不调 FindFriendCandidate
		tasks, taskUIDs = bossTaskWiresNoNames(b)
	})
	// 锁外填充首杀显示名
	fillBossTaskNames(tasks, taskUIDs, h.bossUserName)
	rsp := pb.NewWireBuf(256)
	rsp.Varint(1, int64(code))
	for _, l := range logs {
		rsp.Msg(2, pb.MarshalGuildBossLog(l))
	}
	for _, t := range tasks {
		rsp.Msg(3, pb.MarshalGuildBossTaskInfo(t))
	}
	return rsp.Bytes()
}

// bossTaskRewardUID 是 20004/20005 共用的领取逻辑（锁内用）：state 1→2，返回线格式骨架+首杀 uid。
// 锁内只保存 uid，锁外再由 firstKillPlayerName/bossUserName 翻译显示名。
func bossTaskRewardUID(b *model.GuildBossState, taskID int32) (*pb.GuildBossTaskInfoWire, int32, int32) {
	t := b.Tasks[taskID]
	if t == nil {
		return nil, 0, errNotFindGuildTask
	}
	switch t.State {
	case 2:
		return nil, 0, errGuildTaskReceived
	case 0:
		return nil, 0, errNotAchievedGuildTask
	}
	t.State = 2
	return &pb.GuildBossTaskInfoWire{
		TaskID:          t.TaskID,
		State:           t.State,
		CurSchedule:     t.CurSchedule,
		MaxSchedule:     t.MaxSchedule,
		FirstKillPlayer: "",
	}, t.FirstKillPlayer, errOK
}

func guildBossTaskRewards(taskID int32) []*pb.Reward {
	if row, ok := config.GetGuildBossTask(taskID); ok {
		out := make([]*pb.Reward, 0, len(row.Rewards))
		for _, r := range row.Rewards {
			if r.ItemID > 0 && r.Count > 0 {
				out = append(out, &pb.Reward{DefId: proto.Int32(r.ItemID), Count: proto.Int32(r.Count)})
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	actTasks := config.AllGuildBossTasksByActivity(43)
	if taskID >= 1 && int(taskID) <= len(actTasks) {
		var out []*pb.Reward
		for _, r := range actTasks[taskID-1].Rewards {
			if r.ItemID > 0 && r.Count > 0 {
				out = append(out, &pb.Reward{DefId: proto.Int32(r.ItemID), Count: proto.Int32(r.Count)})
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	return nil
}

func (h *GuildHandler) handleBossTaskReward(uid int32, body []byte) []byte {
	f, err := pb.ParseFields(body)
	if err != nil {
		return errRsp(errOperationNotAllow)
	}
	taskID := f.Int32(1)
	var code int32 = errOK
	var task *pb.GuildBossTaskInfoWire
	var fkUID int32
	now := guildNow()
	h.store.GuildTx(func(gw *storage.GuildWorld) {
		g := gw.GuildOf(uid)
		if g == nil {
			code = errNotInGuild
			return
		}
		b := ensureBoss(g, now)
		// 两阶段：锁内只保存 uid
		task, fkUID, code = bossTaskRewardUID(b, taskID)
	})
	var rewards []*pb.Reward
	if code == errOK && task != nil {
		rewards = guildBossTaskRewards(task.TaskID)
		if len(rewards) > 0 {
			h.store.GrantRoutedRewards(uid, config.GetConfigManager(), rewards)
		}
	}
	// 锁外翻译首杀显示名
	if task != nil {
		task.FirstKillPlayer = firstKillPlayerName(h.bossUserName, fkUID)
	}
	rsp := pb.NewWireBuf(128)
	rsp.Varint(1, int64(code))
	for _, rw := range rewards {
		rsp.Msg(2, pb.MarshalReward(&pb.RewardWire{DefID: rw.GetDefId(), Count: rw.GetCount()}))
	}
	if task != nil {
		rsp.Msg(3, pb.MarshalGuildBossTaskInfo(task))
	}
	return rsp.Bytes()
}

// handleBossTaskAllRewards 处理 20005 GuildBossTaskAllRewards。
//
// 【t76：请求必须被解析】
// proto（GuildBoss.proto:92-94）：`message GuildBossTaskAllRewards { repeated int32 taskId = 1; }`
//
// 修复前本函数**完全忽略 body**，无条件遍历写死的 {1,2,3} 并把所有 state==1 的任务置 2。
// 后果有两个：
//  1. 客户端只勾选任务 1 时，任务 3 也被悄悄领掉（玩家无法保留）；
//  2. 请求体里的 taskId 与响应 taskInfo 列表对不上，客户端
//     GuildDataManager 按 taskId 合并时出现「没勾的也变已领」。
//
// 现在的口径：
//   - 请求里带了 taskId → 只处理这些（去重，忽略不存在的 id）；
//   - 请求列表为空（老客户端/空包）→ 兼容为「全部 state==1」，即修复前行为。
//
// 两种情况都只把 **state==1（可领）** 置 2，state 0/2 一律不动（幂等，零副作用）。
func (h *GuildHandler) handleBossTaskAllRewards(uid int32, body []byte) []byte {
	var code int32 = errOK
	var tasks []*pb.GuildBossTaskInfoWire
	var taskUIDs []int32
	// 解析请求的 taskId 列表；解析失败按「空列表」处理（走全量兼容分支，
	// 与修复前行为一致，不会因一个坏包把玩家所有任务都拒掉）。
	var wantIDs []int32
	if f, perr := pb.ParseFields(body); perr == nil {
		wantIDs = f.Int32s(1)
	}
	want := make(map[int32]bool, len(wantIDs))
	for _, id := range wantIDs {
		if id > 0 {
			want[id] = true
		}
	}
	now := guildNow()
	h.store.GuildTx(func(gw *storage.GuildWorld) {
		g := gw.GuildOf(uid)
		if g == nil {
			code = errNotInGuild
			return
		}
		b := ensureBoss(g, now)
		// 遍历顺序按 TaskID 升序，保证响应 taskInfo 列表稳定（客户端按序渲染）。
		ids := make([]int32, 0, len(b.Tasks))
		for id := range b.Tasks {
			ids = append(ids, id)
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		for _, id := range ids {
			t := b.Tasks[id]
			if t == nil || t.State != 1 {
				continue
			}
			// 指定了 taskId 就只领这些；未指定（空请求）则全量兼容。
			if len(want) > 0 && !want[t.TaskID] {
				continue
			}
			t.State = 2
			// 两阶段：锁内只保存 uid，名字留空锁外填
			tasks = append(tasks, &pb.GuildBossTaskInfoWire{
				TaskID: t.TaskID, State: t.State, CurSchedule: t.CurSchedule,
				MaxSchedule: t.MaxSchedule, FirstKillPlayer: "",
			})
			taskUIDs = append(taskUIDs, t.FirstKillPlayer)
		}
	})
	var allRewards []*pb.Reward
	if code == errOK && len(tasks) > 0 {
		for _, t := range tasks {
			allRewards = append(allRewards, guildBossTaskRewards(t.TaskID)...)
		}
		if len(allRewards) > 0 {
			h.store.GrantRoutedRewards(uid, config.GetConfigManager(), allRewards)
		}
	}
	// 锁外填充首杀显示名
	fillBossTaskNames(tasks, taskUIDs, h.bossUserName)
	rsp := pb.NewWireBuf(160)
	rsp.Varint(1, int64(code))
	for _, rw := range allRewards {
		rsp.Msg(2, pb.MarshalReward(&pb.RewardWire{DefID: rw.GetDefId(), Count: rw.GetCount()}))
	}
	for _, t := range tasks {
		rsp.Msg(3, pb.MarshalGuildBossTaskInfo(t))
	}
	return rsp.Bytes()
}

func (h *GuildHandler) handleBossNextLog(uid int32, body []byte) []byte {
	f, err := pb.ParseFields(body)
	page := int32(0)
	if err == nil {
		page = f.Int32(1)
		if page < 0 {
			page = 0
		}
	}
	var code int32 = errOK
	var logs []*pb.GuildBossLogWire
	now := guildNow()
	h.store.GuildTx(func(gw *storage.GuildWorld) {
		g := gw.GuildOf(uid)
		if g == nil {
			code = errNotInGuild
			return
		}
		b := ensureBoss(g, now)
		logs = bossLogWires(b, page*guildBossLogPageSize, guildBossLogPageSize)
	})
	rsp := pb.NewWireBuf(256)
	rsp.Varint(1, int64(code))
	for _, l := range logs {
		rsp.Msg(2, pb.MarshalGuildBossLog(l))
	}
	return rsp.Bytes()
}

// handleBossSettle 对应 20007 GuildBossSettleAccounts（req: 1 isQuit）。
//
// 伤害权威来源：绝不采信客户端上传的 hurt；仅从服务端 6021 战斗遥测
// ConsumeBattleDamageRecords 读取本场真实伤害（r.Type==2 优先，回退 Type==1）。
// 结算语义：校验 isQuit / 会话防重放 / 剩余挑战次数 -> 按真实血池换算千分比扣血
// -> 累计伤害 -> 击杀记日志、解锁下一关、发首通奖励 -> 推进 24 条真实任务。
func (h *GuildHandler) handleBossSettle(uid int32, body []byte) []byte {
	f, err := pb.ParseFields(body)
	isQuit := false
	reqBossID := int32(0)
	if err == nil {
		isQuit = f.Bool(1)
		reqBossID = f.Int32(3)
	}
	sessSectionID, _, hasSess, alreadySettled := h.store.ClaimActiveBattleSessionForSettle(uid)
	if !isQuit && alreadySettled {
		return errRsp(errOperationNotAllow)
	}
	bossID := reqBossID
	if hasSess && sessSectionID > 0 {
		bossID = sessSectionID
	}
	var records []model.BattleDamageRecord
	hurt := int64(0)
	if !isQuit {
		records = h.store.ConsumeBattleDamageRecords(uid, bossID)
		if len(records) == 0 && bossID != 0 {
			records = h.store.ConsumeBattleDamageRecords(uid, 0)
		}
		var enemySuffer int64
		var playerDamage int64
		for _, r := range records {
			if r.Type == 2 && r.Suffer > 0 {
				enemySuffer += r.Suffer
			} else if r.Type == 1 && r.Damage > 0 {
				playerDamage += r.Damage
			}
		}
		hurt = enemySuffer
		if hurt <= 0 {
			hurt = playerDamage
		}
	}
	now := guildNow()
	var code int32 = errOK
	var info *pb.GuildBossMainInfoWire
	var tasks []*pb.GuildBossTaskInfoWire
	var totalHurt int64
	var settleRemainPercent int32
	var settleFirstKill bool
	var settleTaskUIDs []int32
	var settleMainUIDs []int32
	userName := h.bossUserName(uid)
	h.store.GuildTx(func(gw *storage.GuildWorld) {
		g := gw.GuildOf(uid)
		if g == nil {
			code = errNotInGuild
			return
		}
		b := ensureBoss(g, now)
		// 无论是否有效结算，回包 field6 都尽量反映当前关卡的百分比血量。
		if e := b.Bosses[bossID]; e != nil {
			settleRemainPercent = bossHPPercent(e.RemainHP)
		}
		if !isQuit && hurt > 0 && bossID != 0 {
			if b.FreeCount+b.PayCount <= 0 {
				code = errOperationNotAllow
				return
			}
			e := b.Bosses[bossID]
			if e == nil {
				code = errNotFindBoss
				return
			}
			if e.IsComplete {
				code = errBossNotActive
				return
			}
			poolHP, hpOK := config.GuildBossStageBossHP(bossID)
			if !hpOK || poolHP <= 0 {
				log.Printf("[GUILDBOSS] 结算拒绝对 uid=%d boss=%d：GuildBossSection/Battle/EnemyData 血池链缺失", uid, bossID)
				code = errBossNotActive
				return
			}
			// 千分比扣血：向上取整，hurt>0 至少扣 1‰；最后一击钳到剩余量。
			deltaMilli := (hurt*guildBossHPMilliMax + poolHP - 1) / poolHP
			if deltaMilli < 1 {
				deltaMilli = 1
			}
			if deltaMilli > e.RemainHP {
				deltaMilli = e.RemainHP
			}
			wasAlive := e.RemainHP > 0
			e.RemainHP -= deltaMilli
			if e.RemainHP < 0 {
				e.RemainHP = 0
			}
			e.IsLock = false
			b.Hurt += hurt
			killed := wasAlive && e.RemainHP == 0
			if killed {
				e.IsComplete = true
				e.RemainHP = 0
				b.Logs = append(b.Logs, &model.GuildBossLogEntry{
					UserName: userName, BossID: bossID, First: true, KillTime: now,
				})
				unlockNextGuildBoss(b, bossID)
				settleFirstKill = true
			}
			advanceGuildBossTasksOnSettle(b, bossID, killed, uid)
			// 一次有效结算消耗 1 次挑战机会（优先免费，再付费）。
			if b.FreeCount > 0 {
				b.FreeCount--
			} else if b.PayCount > 0 {
				b.PayCount--
			}
			settleRemainPercent = bossHPPercent(e.RemainHP)
		}
		recomputeBossTotalRemainHP(b)
		// 两阶段：锁内只取骨架+uid，不调 FindFriendCandidate
		tasks, settleTaskUIDs = bossTaskWiresNoNames(b)
		totalHurt = b.Hurt
		info, settleMainUIDs = bossMainInfoNoNames(g, b)
	})
	var settleRewards []*pb.Reward
	if code == errOK && !isQuit && hurt > 0 && bossID > 0 {
		settleRewards = guildBossStageRewards(bossID, settleFirstKill)
		if len(settleRewards) == 0 {
			// 配表缺失才降级到 GuildBossMeta 兜底；正常路径绝不双发。
			log.Printf("[GUILDBOSS] boss=%d first=%v 关卡奖励池缺失，降级 GuildBossMeta 兜底", bossID, settleFirstKill)
			settleRewards = guildBossMetaRewards(bossID)
		}
		if len(settleRewards) > 0 {
			h.store.GrantRoutedRewards(uid, config.GetConfigManager(), settleRewards)
		}
	}
	// 锁外填充首杀显示名（userName 已在锁外取得，日志内存已写入）
	fillBossTaskNames(tasks, settleTaskUIDs, h.bossUserName)
	fillBossMainInfoNames(info, settleMainUIDs, h.bossUserName)
	demageInfo := bossDemageInfo(records)
	rsp := pb.NewWireBuf(512)
	rsp.Varint(1, int64(code))
	if info != nil {
		rsp.Msg(2, pb.MarshalGuildBossMainInfo(info))
	}
	for _, rw := range settleRewards {
		rsp.Msg(3, pb.MarshalReward(&pb.RewardWire{DefID: rw.GetDefId(), Count: rw.GetCount()}))
	}
	for _, t := range tasks {
		rsp.Msg(5, pb.MarshalGuildBossTaskInfo(t))
	}
	// 4/6 在 S2C 里是 int32，这里按 int32 截断写（与客户端字段类型一致）。
	rsp.Varint(4, int64(int32(totalHurt)))
	rsp.Varint(6, int64(settleRemainPercent))
	for _, d := range demageInfo {
		if raw, merr := proto.Marshal(d); merr == nil {
			rsp.Msg(7, raw)
		}
	}
	rsp.Bool(8, isQuit)
	return rsp.Bytes()
}

// guildBossStageRewards 按 GuildBossSection 的 FirstRewardID/OrdinaryRewardID
// 展开 RewardpoolData 固定全发池；首通只发首通池，常规只发常规池。
func guildBossStageRewards(sectionID int32, firstKill bool) []*pb.Reward {
	row, ok := config.GetGuildBossSection(sectionID)
	if !ok {
		return nil
	}
	poolIDs := row.OrdinaryRewardID
	if firstKill {
		poolIDs = row.FirstRewardID
	}
	cfg := config.GetConfigManager()
	var out []*pb.Reward
	for _, poolID := range poolIDs {
		rows, ok := cfg.FixedRewardPoolRows(poolID)
		if !ok {
			log.Printf("[GUILDBOSS] boss=%d rewardPool=%d 不是固定全发池或缺失，跳过", sectionID, poolID)
			continue
		}
		for _, r := range rows {
			if r == nil || r.RewardID <= 0 || r.RewardValue <= 0 {
				continue
			}
			out = append(out, &pb.Reward{DefId: proto.Int32(r.RewardID), Count: proto.Int32(r.RewardValue)})
		}
	}
	return out
}

// guildBossMetaRewards 是配表关卡缺失时的最后兜底（仅旧 1..3 关有 Meta 行）。
func guildBossMetaRewards(bossID int32) []*pb.Reward {
	meta, ok := config.GetGuildBossMeta(bossID)
	if !ok {
		return nil
	}
	out := make([]*pb.Reward, 0, len(meta.Rewards))
	for _, r := range meta.Rewards {
		if r.ItemID > 0 && r.Count > 0 {
			out = append(out, &pb.Reward{DefId: proto.Int32(r.ItemID), Count: proto.Int32(r.Count)})
		}
	}
	return out
}

// unlockNextGuildBoss 按 UnlockBossID 链解锁下一难度。
func unlockNextGuildBoss(b *model.GuildBossState, bossID int32) {
	if b == nil {
		return
	}
	for id, entry := range b.Bosses {
		if entry == nil {
			continue
		}
		row, ok := config.GetGuildBossSection(id)
		if !ok || row.UnlockBossID != bossID {
			continue
		}
		entry.IsLock = false
	}
}

// advanceGuildBossTasksOnSettle 推进真实任务表：
//   - FunType==2：击杀 Parameter[0] 指定 Boss 时完成；
//   - FunType==3：每次有效结算累计 +1（达到 MaxSchedule 置可领）。
func advanceGuildBossTasksOnSettle(b *model.GuildBossState, bossID int32, killed bool, uid int32) {
	if b == nil {
		return
	}
	for taskID, state := range b.Tasks {
		if state == nil || state.State != 0 {
			continue
		}
		row, ok := config.GetGuildBossTask(taskID)
		if !ok {
			continue
		}
		switch row.FunType {
		case 2:
			if !killed || len(row.Parameter) == 0 || row.Parameter[0] != bossID {
				continue
			}
			state.CurSchedule = state.MaxSchedule
			state.State = 1
			state.FirstKillPlayer = uid
		case 3:
			if state.CurSchedule < state.MaxSchedule {
				state.CurSchedule++
			}
			if state.CurSchedule >= state.MaxSchedule {
				state.State = 1
			}
		}
	}
}

// bossDemageInfo 把服务端 6021 伤害遥测映射为客户端 DEMAGEINFO。
// pos 原样使用战斗站位（我方/敌方各自 1..8 范围内），id 优先展示 id。
func bossDemageInfo(records []model.BattleDamageRecord) []*pb.DemageInfo {
	if len(records) == 0 {
		return nil
	}
	out := make([]*pb.DemageInfo, 0, len(records))
	for _, r := range records {
		displayID := r.DisplayID
		if displayID <= 0 {
			displayID = r.ID
		}
		out = append(out, &pb.DemageInfo{
			Id:     proto.Int32(displayID),
			Demage: proto.Int32(int32(r.Damage)),
			Suffer: proto.Int32(int32(r.Suffer)),
			Resume: proto.Int32(int32(r.Resume)),
			Type:   proto.Int32(r.Type),
			Pos:    proto.Int32(r.Pos),
			Die:    proto.Int32(r.Die),
		})
	}
	return out
}
