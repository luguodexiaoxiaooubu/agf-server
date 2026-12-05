// M03 商店/礼包域统一分发入口（3010 BeginPack、3013 SetGoods、3014 GetGoods）
// 与登录尾包用的 S2C 推送集合（3004/3006/3009/3011/3012）。
//
// 【不重复接管】3001 StoreList、3002 StoreRefresh、3003 BuyGoods 已由
// server/handler/store.go 实现并由既有 switch 分发；3005 StoreAllList 在
// handler/armorgirl_lock.go:47；3007/3008 见 cmd_index（客户端零发送点）。
// 本域只补 3010/3013/3014 三条 C2S 与四条推送的构造，接入只需网络层一行 case：
//
//	case pb.CmdEnum_CmdEnum_BeginPack, pb.CmdEnum_CmdEnum_SetGoods, pb.CmdEnum_CmdEnum_GetGoods:
//	    reply, handled := d.M03.Handle(uid, cmd, body)
//
// 公共网络路由文件属串行任务，本任务不修改。
package handler

import (
	"server/config"
	"server/pb"
	"server/storage"
)

// M03Domain 聚合 M03 商店/礼包域的 handler。
type M03Domain struct {
	Store *StoreHandler
	Ext   *StoreExtHandler
	store *storage.Store
}

// NewM03Domain 构造 M03 域分发器。
func NewM03Domain(store *storage.Store, cfg *config.ConfigManager) *M03Domain {
	return &M03Domain{
		Store: NewStoreHandler(store, cfg),
		Ext:   NewStoreExtHandler(store),
		store: store,
	}
}

// Handle 处理一条 M03 请求。handled=false 表示该 cmd 不属本域新增范围。
func (d *M03Domain) Handle(uid int32, cmd pb.CmdEnum, body []byte) (reply DomainReply, handled bool) {
	switch cmd {
	case pb.CmdEnum_CmdEnum_BeginPack:
		return DomainReply{Rsp: d.Ext.HandleBeginPack(uid, body)}, true
	case pb.CmdEnum_CmdEnum_SetGoods:
		return DomainReply{Rsp: d.Ext.HandleSetGoods(uid, body)}, true
	case pb.CmdEnum_CmdEnum_GetGoods:
		return DomainReply{Rsp: d.Ext.HandleGetGoods(uid, body)}, true
	}
	return DomainReply{}, false
}

// BuildM03LoginPushes 返回登录时需要补发的 M03 推送。
//
// 顺序遵循客户端初始化依赖：先全局商店列表（3004）建页签与 allStore，再推送
// 礼包（3009）与多日礼包（3012）、月卡（3006）。每条都只在有真实数据时加入。
func (d *M03Domain) BuildM03LoginPushes(uid int32) []DomainPush {
	out := make([]DomainPush, 0, 4)
	if body, err := d.Ext.BuildStoreListPush(uid); err == nil && len(body) > 0 {
		out = append(out, DomainPush{CmdID: int32(pb.CmdEnum_CmdEnum_StorePush), Body: body})
	}
	if body := d.Ext.BuildPushPackPush(uid); len(body) > 0 {
		out = append(out, DomainPush{CmdID: int32(pb.CmdEnum_CmdEnum_PushPackPush), Body: body})
	}
	out = append(out, d.Ext.BuildManyPackPushes(uid)...)
	out = append(out, d.Ext.BuildMonthCardPushes(uid)...)
	return out
}
