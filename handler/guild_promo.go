package handler

// 推广/翻牌族（M17 尾段 18001-19006）与客户端配置协议处理器。
//
// 现状（见 docs/analysis/protocol_matrix_20261103.md）：
//   - 18001 ClientConfig：客户端启动拉取用户协议文本 + 问卷入口，必须实现。
//   - 19001 GetPromotionInfo 是 dead_enum（官方活动关闭，客户端不再请求）。
//   - 19002 PromotionInfoPush 已由 server/pb/promotion_info_manual.go 承载。
//   - 19004 PickCard（翻牌）依赖 19001 的活动配置下发；活动未开启时客户端不会
//     进入翻牌界面，故本实现返回「活动未开启」明确失败码，而不是空成功包或
//     假奖励（禁止无依据静态假数据）。

import (
	"server/pb"
	"server/storage"
)

// errPromotionNotOpen 是推广/翻牌活动未开启（19001 为 dead_enum，配表未载入）。
const errPromotionNotOpen int32 = 9997

// handleClientConfig 对应 18001 ClientConfig。
//
// S2C: 1 protocol{userProtocol:1, privateProtocol:2}（required）/ 2 question rep
// {level:1, surveyName:2, address:3}。
//
// MIN-COMPAT：官方协议文本与问卷地址由 CDN 配置下发，安装包内未提供；这里返回
// 空文本 + 空问卷列表（客户端可正常进入，点击协议时无内容可展示），不编造
// 法务文本或第三方问卷地址。
func (h *GuildHandler) handleClientConfig(uid int32, body []byte) []byte {
	protocol := pb.NewWireBuf(16)
	protocol.String(1, "")
	protocol.String(2, "")
	b := pb.NewWireBuf(32)
	b.Msg(1, protocol.Bytes())
	return b.Bytes()
}

// handlePickCard 对应 19004 PickCard（req groupId:1 / position:2，均可选）。
//
// S2C: 1 err / 2 promotion / 3 rewards rep / 4 bigReward / 5 reset。
// 活动未开启 → 只回错误码（客户端按失败分支提示，不进入翻牌动画）。
func (h *GuildHandler) handlePickCard(uid int32, body []byte) []byte {
	_ = body
	_ = h
	return errRsp(errPromotionNotOpen)
}

// BuildPromotionPushes 返回登录后推广族推送（19003/19005/19006）。
//
// 活动未开启 → 不发推送（不是「空成功包」：客户端本来就不会请求 19001）。
func (h *GuildHandler) BuildPromotionPushes(uid int32) []GuildPush {
	_ = uid
	return nil
}

// 保证 storage 包被引用（本文件只用 GuildHandler，不直接动存储）。
var _ = (*storage.Store)(nil)
