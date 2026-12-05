package game

// 战姬战斗效能（combat）服务端权威计算。
//
// 公式唯一源（客户端实现，逐位复刻）：
//   client_dump/lua/Common/Utility.lua:1881-1927 Utility.CountFightValue
//     result = Σ_{i<=min(#propList,#AttrWeight)} value×AttrWeight[propEnum]
//     result = result*0.001 + (lv*lv-1)*99900063.data1/10
//     return math.floor(result)
//     其中 SPD(CONST.AG_ATTR.SPD=4) 的 value 先 ×0.001。
// 权重唯一源：SystemconfigData_Xls 99900064.data2
//   （客户端 Utility.lua:337 把该行 data2 读入 Utility.Const.AttrWeight；
//     t1 已用 tools/query_config.py 取证 = [433,933,100,644,90,18,34,34,23]，
//     下标 1..9 与 CONST.lua:614-644 的 AG_ATTR atk/def/hp/spd/crit/cMul/acc/res/append 对齐）。
// 等级项系数唯一源：SystemconfigData_Xls 99900063.data1。
//
// 契约：
//   - 只遍历前 min(len(props), len(weights)) 条，权重按 propEnum 取下标 —— 与客户端
//     「count 上限 = #AttrWeight」一致；服务端 lastAttrs 前 9 条恰为
//     atk,def,hp,spd,crit,cMul,acc,res,append（ag_attr.go:364），第 10 条 counter 与
//     11~28、REMOULD(9999) 因越界被客户端截断，不得参与战力。
//   - 入参必须是「与本次下发同源」的 lastAttrs：客户端 UIEquipChangeCtrl.lua:592
//     断言 combat == CountFightValue(lastAttrs, level)，任何回包内的 combat 都必须由
//     同一消息里的 LastAttrs 算出，否则客户端差值(UIEquipChangeCtrl.lua:259-260)失真。

import (
	"math"
	"sync/atomic"

	"server/config"
	"server/pb"
)

const (
	sysCfgCombatLevelCoeff int32 = 99900063 // data1：等级项系数
	sysCfgCombatAttrWeight int32 = 99900064 // data2：九维属性权重（AG_ATTR 1..9）
)

type combatPowerCache struct {
	weightCfg  *config.SystemConfig
	coeffCfg   *config.SystemConfig
	weights    []int32
	levelCoeff float64
}

var combatPowerCachePtr atomic.Pointer[combatPowerCache]

func combatPowerParams() ([]int32, float64) {
	m := config.GetConfigManager()
	if m == nil {
		return nil, 0
	}
	wCfg, _ := m.GetSystemConfig(sysCfgCombatAttrWeight)
	cCfg, _ := m.GetSystemConfig(sysCfgCombatLevelCoeff)
	if cached := combatPowerCachePtr.Load(); cached != nil && cached.weightCfg == wCfg && cached.coeffCfg == cCfg {
		return cached.weights, cached.levelCoeff
	}
	var weights []int32
	if wCfg != nil {
		weights = wCfg.Data2Ints()
	}
	var coeff float64
	if cCfg != nil {
		coeff = float64(cCfg.Data1Int())
	}
	combatPowerCachePtr.Store(&combatPowerCache{
		weightCfg:  wCfg,
		coeffCfg:   cCfg,
		weights:    weights,
		levelCoeff: coeff,
	})
	return weights, coeff
}

// CountFightValue 复刻客户端 Utility.CountFightValue(propList, lv)。
// props 的语义与客户端一致：propEnum 取权重下标，SPD 先 ×0.001，末尾叠加等级项并向下取整。
func CountFightValue(props []*pb.PropVal, lv int32) int32 {
	weights, coeff := combatPowerParams()
	return fightValue(props, lv, weights, coeff)
}

// fightValue 是公式的纯函数内核（权重与系数显式传入，便于单元测试与配置无关地验证）。
func fightValue(props []*pb.PropVal, lv int32, weights []int32, levelCoeff float64) int32 {
	if lv < 1 {
		lv = 1
	}
	count := len(props)
	if count > len(weights) {
		count = len(weights)
	}
	result := 0.0
	for i := 0; i < count; i++ {
		p := props[i]
		if p == nil {
			continue
		}
		propEnum := p.GetPropEnum()
		rate := 0.0
		if propEnum >= 1 && int(propEnum) <= len(weights) {
			rate = float64(weights[propEnum-1])
		}
		value := float64(p.GetValue())
		if propEnum == agAttrSpd {
			value *= attrVary
		}
		result += value * rate
	}
	result *= 0.001
	level := float64(lv)
	result += (level*level - 1) * levelCoeff / 10
	return int32(math.Floor(result))
}
