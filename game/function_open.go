package game

// ============================================================================
// 功能开放计算（CmdID 10023 FunctionPush）
//
// 条件语义严格对齐客户端 FunctionOpenData:GetIsOpen
// （client_dump/lua/Data/FunctionOpenData.lua:20~39）：
//   conditionType == 1：指挥官等级 >= conditionParam
//   conditionType == 2：主线关卡 conditionParam 已完成
//   conditionType == 0：无条件的直接开
// 其它类型不开（客户端同样不会置为 true）。
// ============================================================================

import (
	"sort"

	"server/config"
	"server/model"
)

// CompletedSectionIDs 从 PVE 存档提取「已通关」section 集合。
func CompletedSectionIDs(state *model.PlayerPveState) map[int32]bool {
	out := make(map[int32]bool)
	if state == nil {
		return out
	}
	for _, ch := range state.Chapters {
		if ch == nil {
			continue
		}
		for id, sec := range ch.Sections {
			if sec != nil && sec.State == model.SectionStatePass {
				out[id] = true
			}
		}
	}
	return out
}

// FunctionOpenIDs 按配表条件计算当前已开放的功能 id（升序）。
//
// completedSections 来自 CompletedSectionIDs；level 为指挥官等级。
// 这里不含任何 override：覆盖逻辑由 ApplyFunctionOpenOverride 负责。
func FunctionOpenIDs(level int32, completedSections map[int32]bool) []int32 {
	table := config.GetFunctionOpenTable()
	ids := make([]int32, 0, len(table))
	for id, row := range table {
		if row == nil {
			continue
		}
		switch row.ConditionType {
		case 0:
			ids = append(ids, id)
		case 1:
			if level >= row.ConditionParam {
				ids = append(ids, id)
			}
		case 2:
			if completedSections[row.ConditionParam] {
				ids = append(ids, id)
			}
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}

// ApplyFunctionOpenOverride 返回 base ∪ override（去重、升序）。
func ApplyFunctionOpenOverride(base, override []int32) []int32 {
	seen := make(map[int32]bool, len(base)+len(override))
	out := make([]int32, 0, len(base)+len(override))
	for _, id := range base {
		if id > 0 && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	for _, id := range override {
		if id > 0 && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}
