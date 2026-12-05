package game

import "server/config"

// ============================================================================
// 货架门槛（GoodsData.goodsLimit → StorelimitData_Xls）
//
// 唯一真源（设备 Lua，逐行复刻）：
//   Utility.lua:6021-6109  Utility.ReturnLimit(id, Text)
//     for i = 1, #id do
//         local data = StorelimitData_Xls.GetExcelData(id[i])
//         if id == 0 then return false end      -- 比较的是「列表」，该分支永不成立
//         type=1 → obc = not (PlayerLv >= data.limitParam)
//         type=2 → obc = IsSectionLocked(chapter(limitParam), limitParam)
//         type=3 → obc = not (JJCScore >= data.limitParam)
//         type=4 → 无门槛（客户端显式留空）
//     end
//     return obc                                -- 「最后一次迭代」的结果
//   返回 true = 该货架对当前玩家未解锁（客户端据隐藏格位 + 显示 item_limit_lable_0N）。
//
// 调用点（12 处，均在 UI 层）：StoreDataManager.lua:146/198/248/400/568/614、
// UIGlodStoreCtrl.lua:373/659、UILTStoreCtrl.lua:1899/1925、
// UINewPassportCtrl.lua:1177/1203。
//
// 服务端为什么也要判：客户端只做隐藏、不拦请求；服务端权威口径下，未解锁货架
// 的购买请求必须被拒绝（否则改包即可跳过等级/章节/分数门槛）。
// ============================================================================

// StoreLimitCtx 是判定货架门槛所需的玩家侧事实（按请求取快照，不要缓存）。
type StoreLimitCtx struct {
	// PlayerLevel 是玩家等级（Utility.lua:6039 PlayerDataManager.GetPlayerLv）。
	PlayerLevel int32
	// ArenaScore 是竞技场分数（Utility.lua:6081 JJCDataManager.GetScore）。
	ArenaScore int32
	// SectionLocked 判某关卡是否仍未解锁（Utility.lua:6061
	// ChapterSectionDataManager.IsSectionLocked(chapter, sectionId)）。
	// nil 视为「无法判定」→ 按未解锁处理（保守）。
	SectionLocked func(sectionID int32) bool
}

// GoodsLimitLocked 返回该货架的「门槛 id 列表」是否把玩家挡住（true = 未解锁）。
//
// 语义逐条对齐客户端：
//   - 空列表 / 全 0：不限制（客户端 id==0 分支是死代码，列表为空即不进循环）；
//   - type=1：PlayerLevel >= limitParam[1] 解锁；
//   - type=2：limitParam[1] 关卡未解锁 → 挡住；
//   - type=3：ArenaScore >= limitParam[1] 解锁；
//   - type=4 / 表里查不到的行：不限制（客户端 data=nil 会抛错，服务端不能跟着崩）；
//   - 多个 id：与客户端一致，「最后一个」id 的判定生效（客户端循环覆盖 obc）。
func GoodsLimitLocked(ids []int32, ctx StoreLimitCtx) bool {
	if len(ids) == 0 {
		return false
	}
	locked := false
	for _, id := range ids {
		if id == 0 {
			continue
		}
		row, ok := config.StoreLimit(id)
		if !ok || row == nil {
			continue
		}
		switch row.Type {
		case 1:
			locked = ctx.PlayerLevel < firstLimitParam(row.LimitParam)
		case 2:
			if len(row.LimitParam) == 0 {
				locked = false
				break
			}
			if ctx.SectionLocked == nil {
				locked = true
				break
			}
			locked = ctx.SectionLocked(row.LimitParam[0])
		case 3:
			locked = ctx.ArenaScore < firstLimitParam(row.LimitParam)
		case 4:
			locked = false
		default:
			// 未登记 type：客户端无分支 ⇒ 不改变 obc，保持上一次结果。
		}
	}
	return locked
}

// firstLimitParam 取 limitParam 的首值（客户端把 data.limitParam 当标量用）。
func firstLimitParam(params []int32) int32 {
	if len(params) == 0 {
		return 0
	}
	return params[0]
}
