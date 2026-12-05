package storage

import (
	"errors"
	"strconv"
	"time"

	"server/config"
)

// t28：抽卡池开放资格校验（与客户端 CardPoolDataMananger.GetShowType 同一时间口径）。
//
// 真源：CardpoolData_Xls 的 upStartTime / upLastTime（字符串 unix 秒）。
// 客户端 client_dump/lua/Data/CardPoolDataMananger.lua:567-569 的 else 分支
// 用的是服务端下发的 activityConfig.overTime / openTime（activity_config.go
// 由 parseUnixSeconds32 从同两个字段转换），判定式为：
//
//	overTime == 0 || (overTime > Now() && openTime < Now())
//
// 服务端此前完全缺少这一道门（t26 结论）：过期池在客户端已隐藏，但 7002
// 直连仍能抽到并持久化。本文件只补“能否抽”的资格判定，不碰概率、保底、费用。
//
// 语义边界（刻意保守，宁可拒绝也不臆造开放）：
//   - upLastTime 为 "0"、空串、负数 ⇒ 配表声明的永久开放（客户端 :545/:569 对 0 有显式豁免）。
//   - upStartTime 为 "0"/空/负数 ⇒ 无起始限制（视为已开）。
//   - 非数字、溢出 int32、或解析失败 ⇒ fail-closed 拒绝，绝不当成永久开放。
//   - 判定只用注入的 now，不读墙钟；调用方决定时间来源，测试可完全复现。

// ErrGachaPoolNotOpen 是池未在开放窗口内（过期或尚未开始）的错误值。
// handler/TCP/HTTP 必须把它与其它失败一样保留为失败响应，不得吞掉。
var ErrGachaPoolNotOpen = errors.New("gacha pool is not open")

// gachaPoolTimeWindow 是配表中某池的开放窗口（unix 秒）。
// Permanent=true 表示配表字面量声明永久开放（upLastTime 为 "0"/空/负）。
type gachaPoolTimeWindow struct {
	Open      int64
	Close     int64
	Permanent bool

	// Invalid 为 true 表示配表时间非法（非数字/溢出），fail-closed 拒绝。
	Invalid bool
}

// parseGachaUnixSeconds 把配表时间字符串解析为 unix 秒。
//
// 与 handler.activity_config.parseUnixSeconds32 刻意区分：后者把非法值钳成 0
// （对**展示**无害，因为客户端把 0 当永久开放）；资格校验若沿用同一钳位，
// 一个写坏的 "abc" 会变成“永久开放”，把过期池直接放行。所以这里返回 ok=false，
// 由调用方 fail-closed。
//
// 返回 (0, true) 仅用于配表字面量的“永久/无限制”写法："0"、""、负数。
// （负数在配表里不会出现；若出现，按永久处理与 handler 侧 v<=0 -> 0 同口径。）
func parseGachaUnixSeconds(s string) (v int64, permanent bool, ok bool) {
	if s == "" {
		return 0, true, true
	}
	trimmed := s
	negative := false
	if trimmed[0] == '+' {
		trimmed = trimmed[1:]
	} else if trimmed[0] == '-' {
		// 合法写法的负数（"-5"）与 handler 侧 unixSeconds32FromInt64 的
		// 既有口径一致：v <= 0 一律映射 0，即“永久/无限制”。
		// 这里只放行 "-" 后全为数字的写法；"-1x"、"1.5"、"abc" 仍是 fail-closed。
		negative = true
		trimmed = trimmed[1:]
	}
	if trimmed == "" {
		return 0, false, false
	}
	for i := 0; i < len(trimmed); i++ {
		if trimmed[i] < '0' || trimmed[i] > '9' {
			return 0, false, false
		}
	}
	n, err := strconv.ParseInt(trimmed, 10, 64)
	if err != nil {
		return 0, false, false
	}
	if negative || n == 0 {
		return 0, true, true
	}
	// 溢出 int32：客户端 activityConfig 走 int32，超界值在客户端被钳 0
	// （= 显示永久开放）。资格侧不能跟着放大，必须拒绝，避免把真实
	// 过期池当成永久池。
	const maxInt32 = int64(2147483647)
	if n > maxInt32 {
		return 0, false, false
	}
	return n, false, true
}

// gachaPoolWindow 从池配置取出开放窗口。配表缺失时返回 Invalid=true。
func gachaPoolWindow(cfg *config.CardpoolConfig) gachaPoolTimeWindow {
	if cfg == nil {
		return gachaPoolTimeWindow{Invalid: true}
	}
	closeV, closePermanent, closeOK := parseGachaUnixSeconds(cfg.UpLastTime)
	openV, openPermanent, openOK := parseGachaUnixSeconds(cfg.UpStartTime)
	if !closeOK || !openOK {
		return gachaPoolTimeWindow{Invalid: true}
	}
	w := gachaPoolTimeWindow{Open: openV, Close: closeV}
	if closePermanent {
		// 永久开放：忽略起始限制（客户端 :545/:569 的 overTime==0 豁免同理）。
		w.Permanent = true
		w.Open = 0
		w.Close = 0
		return w
	}
	if openPermanent {
		// 有结束时间但没有起始时间：只校验上界。
		w.Open = 0
	}
	return w
}

// poolOpenAt 判断窗口在 now（unix 秒）是否开放。纯函数，无 I/O，便于表驱动单测。
// 永久窗口恒为开放，与 now 取值无关 —— 这是“不依赖墙钟决定永久池”的落点。
func (w gachaPoolTimeWindow) poolOpenAt(now int64) bool {
	if w.Invalid {
		return false
	}
	if w.Permanent {
		return true
	}
	if now > w.Open && now < w.Close {
		return true
	}
	return false
}

// gachaClock 是抽卡侧的时间来源。生产用墙钟，测试用 SetGachaNowForTest 注入。
//
// 只服务“资格判断”这一件事：永久池判定在 poolOpenAt 里对 Permanent 短路，
// 所以墙钟怎么变都不影响永久池可抽。
var gachaClock = func() int64 { return time.Now().Unix() }

// SetGachaNowForTest 覆盖抽卡资格判定使用的时间，返回还原函数。
// 仅供测试使用；生产路径不得调用（保持“谁决定时间”单一入口）。
func SetGachaNowForTest(nowUnix int64) func() {
	prev := gachaClock
	gachaClock = func() int64 { return nowUnix }
	return func() { gachaClock = prev }
}

// CheckGachaPoolOpen 判断 poolID 在给定时间是否可抽。
// now 由调用方传入（生产用 gachaClock()，测试用固定值）。
//
// Load 后池资格以 GM schedule 为准；Load 前继续使用原配表 defaultOpen。
// 返回的错误语义：
//   - ErrGachaPoolNotFound：配表里没有这个池；
//   - ErrGachaPoolNotOpen：池存在但窗口不包含 now，或时间配置非法（fail-closed）。
func (s *Store) CheckGachaPoolOpen(poolID int32, now int64) error {
	cfgManager := config.GetConfigManager()
	cfg, ok := cfgManager.GetCardpool(poolID)
	if !ok || cfg == nil {
		return ErrGachaPoolNotFound
	}
	defaultOpen := gachaPoolWindow(cfg).poolOpenAt(now)
	if !cfgManager.OperationEnabledAt("pool", poolID, now, defaultOpen) {
		return ErrGachaPoolNotOpen
	}
	return nil
}

// GachaPoolOpenAt 是 CheckGachaPoolOpen 的无 Store 版本（供 handler/HTTP 复用）。
func GachaPoolOpenAt(cfg *config.CardpoolConfig, now int64) bool {
	return gachaPoolWindow(cfg).poolOpenAt(now)
}
