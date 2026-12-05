package handler

// t101 家园族：14001/14002/14003/14005/14006/14007/14008/14009/14010/14011/
// 14012/14013/14015/14017/14018/14019/14020/14021（18 条活协议）。
// 14016 ConformFurnitureSuit 仍是死协议（双树零发送、零回调注册），本文件不建
// Handler，网关也不建 case（见 home_gateway 注释）。14017 HomeEventTrigger 在
// 106052 客户端同样无发送点，但服务端保留权威入口并用于老存档回填（见
// handler/home_event.go 与 storage/home_event.go）。
//
// 客户端语义依据（一手源码，t101 精读）：
//   client_dump/protos/Home.proto（287 行，proto2，package msg）逐 tag；
//   RequestCenter.lua:1120-1290（17 条发送闭合，含 14001 的函数名错位 bug）；
//   DataManager.lua:379-460（allCallBackFun 注册表）/ :4227-4399（回调体）；
//   HomeDataManager.lua:231-289（InitData，四子块无 nil 守卫）/ :1775-1810
//     （UpdateCatFactoryInfo / UpdateResourceShipInfo）；
//   UIHomeResourceCollectionCtrl.lua（14012 type=1 猫球工厂 / 2 资源舰 / 3 全部）；
//   UIHomeExpeditionCtrl.lua（14018-14021 远征面板）。
//
// 三写同源：状态唯一收敛 storage.HomeState（storage/home_store.go 的
// WithHomeState 是唯一变更入口），本文件只做「读配表 → 算 → 写状态 → 组装线包」。

import (
	"errors"

	"server/config"
	"server/storage"
)

// errAbort 表示「校验未通过，已在 out 里写好回包」，WithHomeState 会跳过落盘。
var errAbort = errors.New("home: abort")

// homeItemCost 按 costID 取 ItemcostData 行；配表缺失返回 nil（调用方一律
// fail-closed：费用不明时零改动拒绝，绝不无配置放行）。
func homeItemCost(costID int32) *config.ItemCostConfig {
	if costID <= 0 {
		return nil
	}
	g, err := config.GetAGGrowth()
	if err != nil || g == nil {
		return nil
	}
	c, ok := g.ItemCost(costID)
	if !ok {
		return nil
	}
	return c
}

// homeSpeedupCost 按客户端公式把剩余升级时间换算成加速钻石费
// （UIHomeFactoryMessageBoxCtrl.lua:43-75 真源逐行移植）：
// h=remain/3600 取整，m=(remain-h*3600)/60 取整；若 (m+1+h*60)*60>upgradeSecond
// 则 minutes=m+h*60，否则 minutes=m+1+h*60；cost=minutes*rate。
// rate/coinID 取 ItemcostData(fastCostID).moneyCost[1]。remain<=0 时 ok=false
// （调用方应走免费完成路径）。
func homeSpeedupCost(upgradeEndTime, upgradeSecond, fastCostID, now int32) (coinID, amount int32, ok bool) {
	remain := upgradeEndTime - now
	if remain <= 0 || upgradeSecond <= 0 {
		return 0, 0, false
	}
	fc := homeItemCost(fastCostID)
	if fc == nil || len(fc.MoneyCost) == 0 {
		return 0, 0, false
	}
	rate := fc.MoneyCost[0]
	if rate.ItemID <= 0 || rate.CostNum <= 0 {
		return 0, 0, false
	}
	h := remain / 3600
	m := (remain - h*3600) / 60
	minutes := m + h*60
	if (m+1+h*60)*60 <= upgradeSecond {
		minutes = m + 1 + h*60
	}
	if minutes <= 0 {
		minutes = 1
	}
	return rate.ItemID, minutes * rate.CostNum, true
}

// HomeHandler 服务家园族（HTTP，见 network/http_gateway.go）。
type HomeHandler struct {
	store *storage.Store
	cfg   *config.ConfigManager
}

// NewHomeHandler 构造家园 handler。
func NewHomeHandler(s *storage.Store) *HomeHandler {
	return &HomeHandler{store: s, cfg: config.GetConfigManager()}
}
