package gm

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"server/config"
)

type gmCatalogFleetPlanPeriod struct {
	ID                    int32    `json:"id"`
	Index                 int      `json:"index"`
	Name                  string   `json:"name"`
	ContainPass           []int32  `json:"containPass"`
	RewardCurrencyID      int32    `json:"rewardCurrencyId"`
	RewardCurrencyName    string   `json:"rewardCurrencyName"`
	TopPanelCurrencyIDs   []int32  `json:"topPanelCurrencyIds"`
	TopPanelCurrencyNames []string `json:"topPanelCurrencyNames"`
	TopBarMismatch        bool     `json:"topBarMismatch"`
	SuperRewardID         int32    `json:"superRewardId,omitempty"`
	SuperRewardName       string   `json:"superRewardName,omitempty"`
	Theme                 string   `json:"theme,omitempty"`
	Active                bool     `json:"active"`
	Selected              bool     `json:"selected"`
}

type gmActiveFleetPlanSummary struct {
	Open               bool    `json:"open"`
	Source             string  `json:"source"`
	GroupID            int32   `json:"groupId"`
	GroupName          string  `json:"groupName,omitempty"`
	ContainPass        []int32 `json:"containPass,omitempty"`
	RewardCurrencyID   int32   `json:"rewardCurrencyId"`
	RewardCurrencyName string  `json:"rewardCurrencyName,omitempty"`
	TopPanelIDs        []int32 `json:"topPanelCurrencyIds,omitempty"`
	TopBarMismatch     bool    `json:"topBarMismatch"`
	StartAt            *string `json:"startAt"`
	EndAt              *string `json:"endAt"`
	OverrideEnabled    *bool   `json:"overrideEnabled,omitempty"`
	OverrideStartAt    *string `json:"overrideStartAt"`
	OverrideEndAt      *string `json:"overrideEndAt"`
}

type gmCatalogFleetSupplyPeriod struct {
	CurrencyID        int32    `json:"currencyId"`
	CurrencyName      string   `json:"currencyName"`
	PeriodIndex       int      `json:"periodIndex"`
	GoodsCount        int      `json:"goodsCount"`
	GoodsIDRange      string   `json:"goodsIdRange,omitempty"`
	FeaturedItems     []string `json:"featuredItems,omitempty"`
	MatchingGroupIDs  []int32  `json:"matchingGroupIds,omitempty"`
	RewardGroupIDs    []int32  `json:"rewardGroupIds,omitempty"`
	Active            bool     `json:"active"`
	Selected          bool     `json:"selected"`
	MatchesActivePass bool     `json:"matchesActivePass"`
}

type gmActiveFleetSupplySummary struct {
	Source               string `json:"source"`
	CurrencyID           int32  `json:"currencyId"`
	CurrencyName         string `json:"currencyName,omitempty"`
	OverrideCurrencyID   int32  `json:"overrideCurrencyId"`
	GoodsCount           int    `json:"goodsCount"`
	ActivePassGroupID    int32  `json:"activePassGroupId"`
	ActivePassRewardCoin int32  `json:"activePassRewardCurrencyId"`
	ActivePassRewardName string `json:"activePassRewardCurrencyName,omitempty"`
	CurrencyMatched      bool   `json:"currencyMatched"`
	Warning              string `json:"warning,omitempty"`
}

type gmFleetPlanCatalog struct {
	ActivePlan   *gmActiveFleetPlanSummary    `json:"activePlan"`
	Plans        []gmCatalogFleetPlanPeriod   `json:"plans"`
	ActiveSupply *gmActiveFleetSupplySummary  `json:"activeSupply"`
	Supplies     []gmCatalogFleetSupplyPeriod `json:"supplies"`
}

type fleetPlanOperationRequest struct {
	Action           string  `json:"action"`
	UpdatePlan       *bool   `json:"updatePlan"`
	GroupID          *int32  `json:"groupId"`
	Enabled          *bool   `json:"enabled"`
	StartAt          *string `json:"startAt"`
	EndAt            *string `json:"endAt"`
	RestorePlanAuto  bool    `json:"restorePlanAuto"`
	UpdateSupply     *bool   `json:"updateSupply"`
	SupplyCurrencyID *int32  `json:"supplyCurrencyId"`
	SyncSupplyToPlan bool    `json:"syncSupplyToPlan"`
	Reason           string  `json:"reason"`
}

func formatFleetPlanItemName(cfg *config.ConfigManager, id int32) string {
	if id <= 0 {
		return ""
	}
	if name := strings.TrimSpace(resolveGMDisplayName(cfg, id)); name != "" {
		return name
	}
	if cfg != nil {
		if item, ok := cfg.GetItemShow(id); ok && item != nil && strings.TrimSpace(item.Name) != "" {
			return strings.TrimSpace(item.Name)
		}
	}
	return fmt.Sprintf("道具 #%d", id)
}

func fleetPlanTopBarMismatch(rewardCoin int32, topCoins []int32) bool {
	if rewardCoin <= 0 || len(topCoins) == 0 {
		return false
	}
	for _, cid := range topCoins {
		if cid == rewardCoin {
			return false
		}
	}
	return true
}

func formatFleetPlanGroupName(cfg *config.ConfigManager, idx int, g *config.BattlePassNewGroupConfig) string {
	if g == nil {
		return fmt.Sprintf("第 %d 期", idx)
	}
	if g.SuperReward1 > 0 {
		if srName := formatFleetPlanItemName(cfg, g.SuperReward1); srName != "" && !strings.HasPrefix(srName, "道具 #") {
			return fmt.Sprintf("第 %d 期 · %s", idx, srName)
		}
	}
	return fmt.Sprintf("第 %d 期 · #%d", idx, g.ID)
}

func (s *Server) buildFleetPlanCatalog(now int64) *gmFleetPlanCatalog {
	if s == nil || s.cfg == nil {
		return nil
	}
	planRes := s.cfg.ResolveBattlePassNewAt(now)
	supplyRes := s.cfg.ResolveFleetSupplyAt(now)
	planOv := s.cfg.FleetPlanOverrideSnapshot()
	supplyOv := s.cfg.FleetSupplyOverrideSnapshot()

	groupIDs := s.cfg.BattlePassNewGroupIDs()
	plans := make([]gmCatalogFleetPlanPeriod, 0, len(groupIDs))
	activeGroupName := ""
	for i, gid := range groupIDs {
		g, ok := s.cfg.GetBattlePassNewGroup(gid)
		if !ok || g == nil {
			continue
		}
		idx := i + 1
		name := formatFleetPlanGroupName(s.cfg, idx, g)
		rewardCoin := s.cfg.BattlePassNewRewardCurrency(gid)
		topCoins := s.cfg.BattlePassNewTopPanelCurrencies(gid)
		topNames := make([]string, 0, len(topCoins))
		for _, cid := range topCoins {
			topNames = append(topNames, formatFleetPlanItemName(s.cfg, cid))
		}
		isActive := planRes.Open && planRes.GroupID == gid
		isSelected := planOv != nil && planOv.GroupID == gid
		if gid == planRes.GroupID {
			activeGroupName = name
		}
		plans = append(plans, gmCatalogFleetPlanPeriod{
			ID:                    gid,
			Index:                 idx,
			Name:                  name,
			ContainPass:           append([]int32(nil), g.ContainPass...),
			RewardCurrencyID:      rewardCoin,
			RewardCurrencyName:    formatFleetPlanItemName(s.cfg, rewardCoin),
			TopPanelCurrencyIDs:   topCoins,
			TopPanelCurrencyNames: topNames,
			TopBarMismatch:        fleetPlanTopBarMismatch(rewardCoin, topCoins),
			SuperRewardID:         g.SuperReward1,
			SuperRewardName:       formatFleetPlanItemName(s.cfg, g.SuperReward1),
			Theme:                 g.AdBg,
			Active:                isActive,
			Selected:              isSelected,
		})
	}

	activePlan := &gmActiveFleetPlanSummary{
		Open:               planRes.Open,
		Source:             planRes.Source,
		GroupID:            planRes.GroupID,
		GroupName:          activeGroupName,
		RewardCurrencyID:   planRes.RewardCurrencyID,
		RewardCurrencyName: formatFleetPlanItemName(s.cfg, planRes.RewardCurrencyID),
		TopPanelIDs:        planRes.TopPanelCurrencyIDs,
		TopBarMismatch:     fleetPlanTopBarMismatch(planRes.RewardCurrencyID, planRes.TopPanelCurrencyIDs),
		StartAt:            unixTimeOrNil(planRes.EffectiveStart),
		EndAt:              unixTimeOrNil(planRes.EffectiveEnd),
	}
	if planRes.Group != nil {
		activePlan.ContainPass = append([]int32(nil), planRes.Group.ContainPass...)
	}
	if planOv != nil {
		en := planOv.Enabled
		activePlan.OverrideEnabled = &en
		activePlan.OverrideStartAt = unixTimeOrNil(planOv.StartTime)
		activePlan.OverrideEndAt = unixTimeOrNil(planOv.EndTime)
	}

	rawSupplies := s.cfg.FleetSupplyPeriods()
	supplies := make([]gmCatalogFleetSupplyPeriod, 0, len(rawSupplies))
	activeSupplyGoodsCount := 0
	for i, sp := range rawSupplies {
		featured := make([]string, 0, 4)
		seenFeat := make(map[string]bool, 4)
		for _, goodsID := range sp.GoodsIDs {
			g, ok := s.cfg.GetGoods(goodsID)
			if !ok || g == nil {
				continue
			}
			// 优先展示 SP 碎片（1501..1599）与通用转换项
			if g.ItemID >= 1501 && g.ItemID <= 1599 {
				nm := formatFleetPlanItemName(s.cfg, g.ItemID)
				if nm != "" && !seenFeat[nm] {
					seenFeat[nm] = true
					featured = append(featured, nm)
				}
			}
		}
		idRange := ""
		if len(sp.GoodsIDs) > 0 {
			idRange = fmt.Sprintf("%d..%d", sp.GoodsIDs[0], sp.GoodsIDs[len(sp.GoodsIDs)-1])
		}
		isActive := supplyRes.CurrencyID == sp.CurrencyID
		if isActive {
			activeSupplyGoodsCount = sp.GoodsCount
		}
		supplies = append(supplies, gmCatalogFleetSupplyPeriod{
			CurrencyID:        sp.CurrencyID,
			CurrencyName:      formatFleetPlanItemName(s.cfg, sp.CurrencyID),
			PeriodIndex:       i + 1,
			GoodsCount:        sp.GoodsCount,
			GoodsIDRange:      idRange,
			FeaturedItems:     featured,
			MatchingGroupIDs:  sp.MatchingGroupIDs,
			RewardGroupIDs:    sp.RewardGroupIDs,
			Active:            isActive,
			Selected:          supplyOv != nil && supplyOv.CurrencyID == sp.CurrencyID,
			MatchesActivePass: planRes.RewardCurrencyID > 0 && sp.CurrencyID == planRes.RewardCurrencyID,
		})
	}

	supplyCurrencyName := formatFleetPlanItemName(s.cfg, supplyRes.CurrencyID)
	passRewardName := formatFleetPlanItemName(s.cfg, supplyRes.ActivePassRewardCoin)
	warning := ""
	if !supplyRes.CurrencyMatched && supplyRes.ActivePassRewardCoin > 0 && supplyRes.CurrencyID > 0 {
		warning = fmt.Sprintf(
			"货币不匹配：当前舰队计划产出 %d(%s)，限时补给(63000021)需要 %d(%s)",
			supplyRes.ActivePassRewardCoin, passRewardName,
			supplyRes.CurrencyID, supplyCurrencyName,
		)
	}
	overrideCID := int32(0)
	if supplyOv != nil {
		overrideCID = supplyOv.CurrencyID
	}
	activeSupply := &gmActiveFleetSupplySummary{
		Source:               supplyRes.Source,
		CurrencyID:           supplyRes.CurrencyID,
		CurrencyName:         supplyCurrencyName,
		OverrideCurrencyID:   overrideCID,
		GoodsCount:           activeSupplyGoodsCount,
		ActivePassGroupID:    supplyRes.ActivePassGroupID,
		ActivePassRewardCoin: supplyRes.ActivePassRewardCoin,
		ActivePassRewardName: passRewardName,
		CurrencyMatched:      supplyRes.CurrencyMatched,
		Warning:              warning,
	}

	return &gmFleetPlanCatalog{
		ActivePlan:   activePlan,
		Plans:        plans,
		ActiveSupply: activeSupply,
		Supplies:     supplies,
	}
}

func (s *Server) handleFleetPlanOperation(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, http.MethodPost)
		return
	}
	if s == nil || s.cfg == nil {
		writeError(w, http.StatusServiceUnavailable, "运营配置不可用")
		return
	}
	var req fleetPlanOperationRequest
	if err := readJSON(w, r, &req); err != nil {
		writeReadJSONError(w, err)
		return
	}
	req.Action = strings.TrimSpace(req.Action)
	req.Reason = strings.TrimSpace(req.Reason)
	if len(req.Reason) > gmReasonLimit {
		writeError(w, http.StatusBadRequest, "操作备注不得超过 256 字节")
		return
	}

	updatePlan := false
	var nextPlan *config.FleetPlanOverride
	updateSupply := false
	var nextSupply *config.FleetSupplyOverride

	switch req.Action {
	case "", "set":
		if req.UpdatePlan != nil {
			updatePlan = *req.UpdatePlan
		} else if req.RestorePlanAuto || req.GroupID != nil || req.Enabled != nil || req.StartAt != nil || req.EndAt != nil {
			updatePlan = true
		}
		if req.UpdateSupply != nil {
			updateSupply = *req.UpdateSupply
		} else if req.SupplyCurrencyID != nil || req.SyncSupplyToPlan {
			updateSupply = true
		}
	case "restore_auto":
		updatePlan = true
		nextPlan = nil
		updateSupply = true
		nextSupply = nil
	case "restore_plan_auto":
		updatePlan = true
		nextPlan = nil
	case "close_plan":
		updatePlan = true
		gid := int32(0)
		if req.GroupID != nil && *req.GroupID > 0 {
			gid = *req.GroupID
		}
		nextPlan = &config.FleetPlanOverride{GroupID: gid, Enabled: false}
	case "sync_supply":
		updateSupply = true
		nextSupply = nil
	default:
		writeError(w, http.StatusBadRequest, "不支持的 action 类型")
		return
	}

	if !updatePlan && !updateSupply {
		writeError(w, http.StatusBadRequest, "请指定要调整的舰队计划期数或限时补给期数")
		return
	}

	if updatePlan && req.Action != "restore_auto" && req.Action != "restore_plan_auto" && req.Action != "close_plan" {
		if req.RestorePlanAuto {
			nextPlan = nil
		} else {
			enabled := true
			if req.Enabled != nil {
				enabled = *req.Enabled
			}
			gid := int32(0)
			if req.GroupID != nil {
				gid = *req.GroupID
			}
			if enabled && gid <= 0 {
				writeError(w, http.StatusBadRequest, "开放舰队计划时必须指定有效的期数 groupId")
				return
			}
			if gid < 0 {
				writeError(w, http.StatusBadRequest, "groupId 不能为负数")
				return
			}
			if gid > 0 {
				if g, ok := s.cfg.GetBattlePassNewGroup(gid); !ok || g == nil {
					writeError(w, http.StatusNotFound, fmt.Sprintf("舰队计划期数 %d 不存在", gid))
					return
				}
			}
			start, err := parseOperationTimestamp(req.StartAt)
			if err != nil {
				writeError(w, http.StatusBadRequest, "开始时间"+err.Error())
				return
			}
			end, err := parseOperationTimestamp(req.EndAt)
			if err != nil {
				writeError(w, http.StatusBadRequest, "结束时间"+err.Error())
				return
			}
			if start > 0 && end > 0 && end <= start {
				writeError(w, http.StatusBadRequest, "结束时间必须晚于开始时间")
				return
			}
			nextPlan = &config.FleetPlanOverride{
				GroupID:   gid,
				Enabled:   enabled,
				StartTime: start,
				EndTime:   end,
			}
		}
	}
	if updatePlan && nextPlan != nil && nextPlan.GroupID > 0 {
		if g, ok := s.cfg.GetBattlePassNewGroup(nextPlan.GroupID); !ok || g == nil {
			writeError(w, http.StatusNotFound, fmt.Sprintf("舰队计划期数 %d 不存在", nextPlan.GroupID))
			return
		}
	}

	if updateSupply && req.Action != "restore_auto" && req.Action != "sync_supply" {
		if req.SyncSupplyToPlan {
			nextSupply = nil
		} else if req.SupplyCurrencyID != nil {
			cid := *req.SupplyCurrencyID
			if cid < 0 {
				writeError(w, http.StatusBadRequest, "supplyCurrencyId 不能为负数")
				return
			}
			if cid == 0 {
				nextSupply = nil
			} else {
				if !s.cfg.IsValidFleetSupplyCurrency(cid) {
					writeError(w, http.StatusBadRequest, fmt.Sprintf("限时补给货币期 %d 不存在于 GoodsData 配表", cid))
					return
				}
				nextSupply = &config.FleetSupplyOverride{CurrencyID: cid}
			}
		} else {
			nextSupply = nil
		}
	}

	if req.Reason == "" {
		req.Reason = "GM 调整舰队计划与限时补给期数"
	}

	s.operationMu.Lock()
	defer s.operationMu.Unlock()

	const action = "operations.fleet_plan"
	details := map[string]any{
		"action":         req.Action,
		"updatePlan":     updatePlan,
		"updateSupply":   updateSupply,
		"previousPlan":   s.cfg.FleetPlanOverrideSnapshot(),
		"previousSupply": s.cfg.FleetSupplyOverrideSnapshot(),
		"nextPlan":       nextPlan,
		"nextSupply":     nextSupply,
		"reason":         req.Reason,
	}
	if err := s.auditAction(action, 0, "attempt", details); err != nil {
		writeError(w, http.StatusInternalServerError, "审计写入失败")
		return
	}

	if err := s.cfg.SetFleetPlanAndSupplyOverride(nextPlan, updatePlan, nextSupply, updateSupply); err != nil {
		details["error"] = err.Error()
		_ = s.auditAction(action, 0, "failure", details)
		writeError(w, http.StatusInternalServerError, "舰队计划/补给配置保存失败，请检查配置路径和审计记录")
		return
	}

	delivery := DeliveryResult{State: "unavailable", ClientApplied: "unknown"}
	if s.options.NotifyFleetPlan != nil {
		delivery = s.options.NotifyFleetPlan(context.WithoutCancel(r.Context()))
		delivery.ClientApplied = "unknown"
	}

	catalog := s.buildFleetPlanCatalog(time.Now().Unix())
	if catalog != nil && catalog.ActivePlan != nil {
		details["activePlanGroupId"] = catalog.ActivePlan.GroupID
		details["activePlanOpen"] = catalog.ActivePlan.Open
	}
	if catalog != nil && catalog.ActiveSupply != nil {
		details["activeSupplyCurrencyId"] = catalog.ActiveSupply.CurrencyID
		details["currencyMatched"] = catalog.ActiveSupply.CurrencyMatched
	}
	if err := s.auditAction(action, 0, "success", details); err != nil {
		writeError(w, http.StatusInternalServerError, "设置已保存，结果审计写入失败，请刷新查看实际状态")
		return
	}

	writeJSON(w, http.StatusOK, struct {
		Accepted  bool                `json:"accepted"`
		FleetPlan *gmFleetPlanCatalog `json:"fleetPlan"`
		Delivery  DeliveryResult      `json:"delivery"`
	}{
		Accepted:  true,
		FleetPlan: catalog,
		Delivery:  delivery,
	})
}
