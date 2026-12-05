// 手工编解码：10118 RequestUrlPush（离线战斗/增强配置推送），勿用 protoc 覆盖。
//
// 对应 client_dump/lua/Logic/RequestCenter.lua:2417-2435 发送侧备注、
// client_dump/lua/Logic/Data/DataManager.lua + OnConnect（WireMsg.lua:770-775）：
//
//	RequestUrlPush = { cmdIds:1(rep int32), url:2(string),
//	  multiple_offline:3(bool→varint), multiple_reward:4(int32) }
//
// 客户端逐条 SetFixedLineHeader + FixedLineStr=url.."/AppInterface?Z=1" +
// SetEnhanceMaxTimes(multiple_reward)；isShowEnhance = multiple_reward>1。
// 服务端当前无真源配置，下发恒等占位（cmdIds 空/url 空/offline=false/reward=1），
// 与“从不推送”行为一致，仅把线束钉死；OPEN：url 与 per-cmd 开关待配表。
package pb

// MarshalRequestUrlPush 编码 10118 推送体（cmdIDs 为空时只下发 url/开关）。
func MarshalRequestUrlPush(cmdIDs []int32, url string, offline bool, reward int32) []byte {
	b := NewWireBuf(16 + len(url) + 8*len(cmdIDs))
	for _, id := range cmdIDs {
		b.Varint(1, int64(id))
	}
	b.String(2, url)
	if offline {
		b.Bool(3, true)
	}
	b.Varint(4, int64(reward))
	return b.Bytes()
}
