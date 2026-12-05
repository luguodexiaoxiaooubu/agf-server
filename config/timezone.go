package config

import "time"

// CSTOffsetSeconds 是北京时间（UTC+8 / CST）相对 UTC 的固定偏移秒数。
const CSTOffsetSeconds = 8 * 3600

var cstLocation = time.FixedZone("CST", CSTOffsetSeconds)

// CSTLocation 返回服务端统一的北京时间（UTC+8 / CST）固定时区。
func CSTLocation() *time.Location {
	return cstLocation
}

// NowCST 返回当前北京时间（UTC+8 / CST）。
func NowCST() time.Time {
	return time.Now().In(cstLocation)
}

// UnixCST 将 Unix 秒数转换为北京时间（UTC+8 / CST）。
func UnixCST(sec int64) time.Time {
	return time.Unix(sec, 0).In(cstLocation)
}

// InitServerTimezone 将进程默认本地时区固定为北京时间（UTC+8 / CST）。
// Android CGO_ENABLED=0 等无系统 tzdata 环境下 Go 默认会退化为 UTC，
// 启动阶段调用此函数可保证进程内所有依赖 time.Local 的逻辑均按东八区运行。
func InitServerTimezone() *time.Location {
	time.Local = cstLocation
	return cstLocation
}
