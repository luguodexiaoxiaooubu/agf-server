package handler

import (
	"server/pb"
)

// 聊天域 S1（t84）：握手判型后的最小面。5002/50015/5005-chat 全部是
// 无状态回显语义（档案 chat-dossier §2）：服务端不存聊天正文
// （正文推送是 S3 范围），只按客户端回调分支要求回最小包。
//
// 客户端成功分支只判 errorCode==Success(9)（DataManager.lua:1888-1897
// 5002 空分支、:1942-1952 切频道、:2994-3000 私聊删除回显）。

// ChatHandler 聊天域 handler（S1 无状态，不持有 store）。
type ChatHandler struct{}

// NewChatHandler 构造聊天 handler。
func NewChatHandler() *ChatHandler { return &ChatHandler{} }

// DecodeChangeWorldChannel 解析 5005 切频道请求
// {worldChannelNum=1, oldWorldChannelNum=2}。
func (h *ChatHandler) DecodeChangeWorldChannel(body []byte) (worldChannelNum, oldWorldChannelNum int32) {
	if len(body) == 0 {
		return 0, 0
	}
	f, err := pb.ParseFields(body)
	if err != nil {
		return 0, 0
	}
	return f.Int32(1), f.Int32(2)
}

// EncodeChangeWorldChannelS2C 构造 5005 回包
// {errorCode=1, worldChannelNum=2, playerCount=3}。
func (h *ChatHandler) EncodeChangeWorldChannelS2C(errorCode, worldChannelNum, playerCount int32) []byte {
	return pb.NewWireBuf(12).Varint(1, int64(errorCode)).Varint(2, int64(worldChannelNum)).Varint(3, int64(playerCount)).Bytes()
}

// EncodeChatMessageS2C 构造 5002 回包 {errorCode=1}。
// 成功分支客户端不读任何其它字段（:1888-1897 空分支）。
func (h *ChatHandler) EncodeChatMessageS2C(errorCode int32) []byte {
	return pb.NewWireBuf(4).Varint(1, int64(errorCode)).Bytes()
}

// DecodeRefresh 解析 50015 请求 {type=1, responseBytes=2}。
func (h *ChatHandler) DecodeRefresh(body []byte) (reqType int32, responseBytes []byte) {
	if len(body) == 0 {
		return 0, nil
	}
	f, err := pb.ParseFields(body)
	if err != nil {
		return 0, nil
	}
	return f.Int32(1), f.Bytes(2)
}

// EncodeRefreshS2C 原样回显 50015 {type=1, responseBytes=2}
// （客户端 SetPrivatDeleteId 只读 responseBytes）。
func (h *ChatHandler) EncodeRefreshS2C(reqType int32, responseBytes []byte) []byte {
	// 注：bytes 字段与嵌套 message 同线型（length-delimited），Msg(2, …) 等价。
	return pb.NewWireBuf(8+len(responseBytes)).Varint(1, int64(reqType)).Msg(2, responseBytes).Bytes()
}

// ---------------------------------------------------------------------------
// 聊天域 S3（t98）：世界聊天闭环的纯编解码层。字段号真源 =
// ChatAndBattle.proto:120-163 + Msg.proto:207-228，与客户端 pb.lua
// 描述符（ChatAndBattle_pb.lua:1284+ / Msg_pb.lua:1633-1830）逐号核对。

// ChatMessageReq 是 5002 请求 ChatMessage {message=1 opt, type=2 req,
// channel=3 opt, uid=4 opt, messageType=5 req}（UIChatCtrl.lua:804-835）。
type ChatMessageReq struct {
	Message     string
	Type        int32 // 频道：3=CHAT 现役世界（CONST.lua:167-174）
	Channel     int32
	UID         int32
	MessageType int32 // 1=文字 2=表情
}

// DecodeChatMessage 解析 5002 请求体。
func (h *ChatHandler) DecodeChatMessage(body []byte) ChatMessageReq {
	var req ChatMessageReq
	if len(body) == 0 {
		return req
	}
	f, err := pb.ParseFields(body)
	if err != nil {
		return req
	}
	req.Message = f.String(1)
	req.Type = f.Int32(2)
	req.Channel = f.Int32(3)
	req.UID = f.Int32(4)
	req.MessageType = f.Int32(5)
	return req
}

// ChatInfoData 是 ChatInfo（Msg.proto:207-228，proto2）的填值载体。
//
// required 共 17 个：id=1/icon=2/level=3/name=4/lastLoginTime=6/
// star1..star5=9..13/combat=14/birthday=15/createTime=16/head=17/
// nameCard=19/commanderBG=20/pvpSeasonRank=21——缺任何一个，客户端
// proto2 解析得空表，整条消息作废（推送黑洞，档案§3）。
// optional：content=5、guildName=18；chapterStar=8（语义未考证，不发）。
type ChatInfoData struct {
	ID            int32
	Icon          int32
	Level         int32
	Name          string
	Content       string // optional=5，空串不写 tag
	LastLoginTime int32
	Star1         int32
	Star2         int32
	Star3         int32
	Star4         int32
	Star5         int32
	Combat        int32
	Birthday      int32
	CreateTime    int32
	Head          int32
	GuildName     string // optional=18，空串不写 tag
	NameCard      int32
	CommanderBG   int32
	PVPSeasonRank int32
}

// EncodeChatInfo 按 Msg_pb.lua:1633-1830 的字段号满构造 ChatInfo。
// 17 个 required 全部显式写 tag；optional 只在非零值时写。
func (h *ChatHandler) EncodeChatInfo(c ChatInfoData) []byte {
	b := pb.NewWireBuf(96)
	b.Varint(1, int64(c.ID)).
		Varint(2, int64(c.Icon)).
		Varint(3, int64(c.Level)).
		String(4, c.Name)
	if c.Content != "" {
		b.String(5, c.Content)
	}
	b.Varint(6, int64(c.LastLoginTime)).
		Varint(9, int64(c.Star1)).
		Varint(10, int64(c.Star2)).
		Varint(11, int64(c.Star3)).
		Varint(12, int64(c.Star4)).
		Varint(13, int64(c.Star5)).
		Varint(14, int64(c.Combat)).
		Varint(15, int64(c.Birthday)).
		Varint(16, int64(c.CreateTime)).
		Varint(17, int64(c.Head))
	if c.GuildName != "" {
		b.String(18, c.GuildName)
	}
	b.Varint(19, int64(c.NameCard)).
		Varint(20, int64(c.CommanderBG)).
		Varint(21, int64(c.PVPSeasonRank))
	return b.Bytes()
}

// EncodeChatMessagePush 构造 5006 ChatMessage_S2C_Push
// {message=2 req string, type=3 req, info=4 opt, time=5 req,
// messageType=6 opt}（ChatAndBattle_pb.lua:1284+）。
func (h *ChatHandler) EncodeChatMessagePush(message string, chType int32, info []byte, ts int64, messageType int32) []byte {
	b := pb.NewWireBuf(32+len(message)+len(info)).
		String(2, message).
		Varint(3, int64(chType))
	if len(info) > 0 {
		b.Msg(4, info)
	}
	b.Varint(5, ts)
	if messageType != 0 {
		b.Varint(6, int64(messageType))
	}
	return b.Bytes()
}

// EncodeChatMessagePushGroup 构造 5007 ChatMessage_S2C_Push_Group
// {repeated message=1}（登录回放合批；客户端 :1900-1908 遍历）。
func (h *ChatHandler) EncodeChatMessagePushGroup(pushes [][]byte) []byte {
	total := 0
	for _, p := range pushes {
		total += len(p)
	}
	b := pb.NewWireBuf(16 + total)
	for _, p := range pushes {
		b.Msg(1, p)
	}
	return b.Bytes()
}

// EncodeSystemMessagePush 构造 5003 SystemMessage_S2C_Push
// {message=1 req, time=2 req}（客户端 :1920-1926 固定灌 SYSTEM 频道）。
func (h *ChatHandler) EncodeSystemMessagePush(message string, ts int64) []byte {
	return pb.NewWireBuf(16+len(message)).String(1, message).Varint(2, ts).Bytes()
}
