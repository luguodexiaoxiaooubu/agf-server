package game

// ============================================================================
// CmdID 4001 战姬升级：材料经验换算 + 等级推进
//
// 逐行对齐客户端 AGDataManager.CalcExpPreview（Data/AGDataManager.lua:1143~1199）：
//   expBuff     = 1 + lastAttrs[EXP_GAIN].value * 0.01
//   elementRatio= Systemconfig 99900049.data1 / 10000   （实测 0）
//   addExp      = floor(Σ 材料经验 * buff)
//   totalExp    = addExp + curExp
//   推进判定    = totalExp >= AglevelData[rare][level]   （含等号！与装备强化不同）
// ============================================================================

import (
	"fmt"
	"math"

	"server/config"
	"server/model"
)

// UpLevelPlan 是 4001 的纯计算结果（尚未落库）。
type UpLevelPlan struct {
	BaseExp   int32 // 暴击前、按客户端口径 floor 后的经验
	AddExp    int32 // 应用暴击倍率后的实际经验
	ToLevel   int32 // 升级后的等级
	RemainExp int32 // 升级后剩余经验
	MaxLevel  int32 // 当前星级等级上限
	MaxExp    int32 // 新等级升下一级所需经验（满级为 0）
	Rate      int32 // 经验暴击倍率（0 = 不暴击）
	GoldCost  int64 // 材料金币消耗（AgupconfData.costId -> ItemcostData.moneyCost[1001]）
}

// RollUpLevelRate 决定经验暴击倍率。
//
// 假设 A-rate（施工单 §4.4）：客户端只读 rate > 1，暴击完全由服务端决定，
// 当前无配表概率可依，先固定不暴击。撤销条件：拿到真实 4001 抓包或发现
// 暴击概率配表。改这里即可，不影响其它逻辑。
func RollUpLevelRate() int32 { return 0 }

// UpLevelRateIsCrit 是客户端 upData.crit = msg.rate > 1 的服务端镜像。
func UpLevelRateIsCrit(rate int32) bool { return rate > 1 }

// PlanUpLevel 计算一次升级的材料经验与等级推进。
//
// 纯函数：不修改 target/materials，也不落库。
func PlanUpLevel(target *model.ArmorGirl, materials []*model.ArmorGirl) (*UpLevelPlan, error) {
	if target == nil {
		return nil, fmt.Errorf("nil target armor girl")
	}
	g, err := config.GetAGGrowth()
	if err != nil {
		return nil, err
	}
	tMeta, ok := g.Meta(target.TableID)
	if !ok || tMeta == nil {
		return nil, fmt.Errorf("ArmorgirlData_Xls missing tableId=%d", target.TableID)
	}

	// expBuff：取目标当前 lastAttrs 上的 EXP_GAIN（propEnum 20）。
	expBuff := 1.0
	if info := BuildArmorGirlInfo(target, AttrDeps{}); info != nil {
		for _, p := range info.LastAttrs {
			if p != nil && p.GetPropEnum() == agAttrExpGain {
				expBuff += float64(p.GetValue()) * 0.01
				break
			}
		}
	}
	elementRatio := g.ElementRatio()

	addExp := 0.0
	var goldCost int64
	for _, mat := range materials {
		if mat == nil {
			return nil, fmt.Errorf("nil material armor girl")
		}
		mMeta, ok := g.Meta(mat.TableID)
		if !ok || mMeta == nil {
			return nil, fmt.Errorf("ArmorgirlData_Xls missing material tableId=%d", mat.TableID)
		}
		conf, ok := g.UpConf(mMeta.Rare)
		if !ok || conf == nil {
			return nil, fmt.Errorf("AgupconfData_Xls missing rare=%d", mMeta.Rare)
		}
		exp := conf.BigExp
		if mMeta.ExpType == 1 {
			exp = conf.Exp
		}
		buff := expBuff
		if mMeta.Element == tMeta.Element {
			buff += elementRatio
		}
		addExp += float64(exp) * buff

		// 每只材料按自身 rare 的 costId 计价（client UIAGInfo_StrongTabCtrl.lua:1011~1026）。
		unitGold, ok := g.GoldCostForRare(mMeta.Rare)
		if !ok {
			return nil, fmt.Errorf("gold cost missing for rare=%d (costId=%d)", mMeta.Rare, conf.CostID)
		}
		goldCost += unitGold
	}
	baseExp := int32(math.Floor(addExp))

	rate := RollUpLevelRate()
	plan := &UpLevelPlan{
		BaseExp:  baseExp,
		AddExp:   baseExp,
		ToLevel:  target.Level,
		Rate:     rate,
		MaxLevel: g.MaxLevel(target.Star),
		GoldCost: goldCost,
	}
	if UpLevelRateIsCrit(rate) {
		plan.AddExp = baseExp * rate
	}

	if plan.MaxLevel <= 0 {
		return nil, fmt.Errorf("Systemconfig 99900047.data4 missing star=%d", target.Star)
	}
	if plan.ToLevel < 1 {
		plan.ToLevel = 1
	}

	total := plan.AddExp + target.CurExp
	for plan.ToLevel < plan.MaxLevel {
		need, ok := g.LevelExp(tMeta.Rare, plan.ToLevel)
		if !ok {
			return nil, fmt.Errorf("AglevelData_Xls missing rare=%d level=%d", tMeta.Rare, plan.ToLevel)
		}
		if total < need {
			break
		}
		total -= need
		plan.ToLevel++
	}
	plan.RemainExp = total
	if plan.ToLevel >= plan.MaxLevel {
		plan.RemainExp = 0
	}

	if plan.ToLevel < plan.MaxLevel {
		// 与 login / BuildArmorGirlInfo 同源（F2），不得各自查表。
		need, ok := ArmorGirlMaxExp(target.TableID, plan.ToLevel)
		if !ok {
			return nil, fmt.Errorf("AglevelData_Xls missing tableId=%d level=%d", target.TableID, plan.ToLevel)
		}
		plan.MaxExp = need
	}
	return plan, nil
}
