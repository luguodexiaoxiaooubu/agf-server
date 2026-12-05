package model

// ChatLogEntry 是一条世界聊天历史的持久化记录（t98 聊天域 S2）。
//
// 只存正文与定位信息，不存发送者档案快照：回放时按 UID 取 live Player
// 重建 ChatInfo（玩家升级/换头像后历史展示保持新鲜；档案不存在时该条
// 跳过——玩家记录随存档持久，正常不会缺）。
type ChatLogEntry struct {
	UID          int32  `json:"uid"`
	Message      string `json:"message"`
	MessageType  int32  `json:"message_type"`  // 1=文字 2=表情（UIChatCtrl.lua:825-835）
	WorldChannel int32  `json:"world_channel"` // CONST.CHAT_CHANNELTYPE.CHAT 桶号（客户端 mWorldChannel）
	Time         int64  `json:"time"`          // Unix 秒
}
