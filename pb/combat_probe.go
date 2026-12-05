package pb

// ============================================================================
// 战斗四域回包探针（只读解析 + 构造辅助）。
//
// 用途：域末冒烟与运维排查时，从**已编码的 wire 字节**里读出关键字段，
// 不必为每个消息生成完整 Go 结构体，也不必把客户端 proto 引入服务端。
// 这些函数不改任何状态，只做 ParseFields + 字段读取。
//
// 字段号与 client_dump/protos/*.proto 完全一致：
//   PvPMain_S2C.errorCode=1
//   WorldBossMain_S2C.errorCode=1
//   GetRTAServerInfo_S2C{errorCode=1, host=2, port=3}
//   GetChapterInfo_S2C{errorCode=1, chapters=2, auto=11}
//   SetRogueAuto_S2C{errorCode=1, auto=2}
// ============================================================================

// PvPMainErrorCode 读出 13000 回包里的 errorCode（读不出按 Err_ParamError）。
func PvPMainErrorCode(body []byte) int32 { return probeErrorCode(body, 1) }

// WorldBossErrorCode 读出 220001 回包里的 errorCode。
func WorldBossErrorCode(body []byte) int32 { return probeErrorCode(body, 1) }

// RogueErrorCode 读出 350000/350019 等肉鸽回包里的 errorCode。
func RogueErrorCode(body []byte) int32 { return probeErrorCode(body, 1) }

// probeErrorCode 是三个 S2C 共用的 errorCode 读取（字段号在所有族里都是 1）。
func probeErrorCode(body []byte, num int32) int32 {
	f, err := ParseFields(body)
	if err != nil || f == nil || !f.Has(num) {
		return int32(Err_ParamError)
	}
	return f.Int32(num)
}

// RTAServerInfo 读出 300000 回包里的 host / port / errorCode。
func RTAServerInfo(body []byte) (host string, port, errCode int32) {
	f, err := ParseFields(body)
	if err != nil || f == nil {
		return "", 0, int32(Err_ParamError)
	}
	return f.String(2), f.Int32(3), f.Int32(1)
}

// RogueChapterCount 返回 350000 回包里 CHAPTER 的条数。
func RogueChapterCount(body []byte) int32 {
	f, err := ParseFields(body)
	if err != nil || f == nil {
		return 0
	}
	return int32(len(f.Msgs(2)))
}

// RogueAutoValue 读出肉鸽回包里的 auto（350000 字段 11 / 350019 字段 2 复用本函数，
// 由调用方按消息选择字段号）。此处实现两个入口，避免调用方记错字段号。
func RogueAutoValue(body []byte) bool { return probeRogueAuto(body, 2) }

// RogueChapterAuto 读出 350000 回包里的 auto（字段 11）。
func RogueChapterAuto(body []byte) bool { return probeRogueAuto(body, 11) }

func probeRogueAuto(body []byte, num int32) bool {
	f, err := ParseFields(body)
	if err != nil || f == nil {
		return false
	}
	return f.Bool(num)
}

// BuildSetRogueAutoReq 编码 350019 请求体（客户端 RequestCenter 只发 auto=1）。
func BuildSetRogueAutoReq(auto bool) []byte {
	b := NewWireBuf(16)
	b.Bool(1, auto)
	return b.Bytes()
}
