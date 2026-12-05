package storage

import (
	"encoding/json"
	"math"
	"sync"
	"time"

	"server/config"
)

const (
	// CumKindRecharge 与 CumKindConsume 是累充/累消进度与领奖的命名空间前缀。
	CumKindRecharge = "cum_recharge"
	CumKindConsume  = "cum_consume"

	axKindCumRechargeProg = "cum_recharge_prog"
	axKindCumConsumeProg  = "cum_consume_prog"

	axKindReturnAnchor   = "return_anchor"
	axKindReturnEnd      = "return_end"
	axKindReturnLastSeen = "return_last_seen"

	// ReturnOfflineMinDuration 定义离线触发回归活动资格的最短离线时长（14 天）。
	ReturnOfflineMinDuration = 14 * 24 * time.Hour
)

var (
	actExtClockMu sync.RWMutex
	actExtNowFn   = func() time.Time { return time.Now() }
)

// ActExtNow 返回活动扩展域当前业务时间（生产用墙钟，测试可通过 SetActExtNowForTest 注入）。
func ActExtNow() time.Time {
	actExtClockMu.RLock()
	fn := actExtNowFn
	actExtClockMu.RUnlock()
	return fn()
}

// SetActExtNowForTest 覆盖活动扩展域时间源，返回还原函数（仅供测试使用）。
func SetActExtNowForTest(t time.Time) func() {
	actExtClockMu.Lock()
	prev := actExtNowFn
	actExtNowFn = func() time.Time { return t }
	actExtClockMu.Unlock()
	return func() {
		actExtClockMu.Lock()
		actExtNowFn = prev
		actExtClockMu.Unlock()
	}
}

// ReturnEventState 描述玩家当前在指定回归活动上的激活与天数状态。
type ReturnEventState struct {
	EventID        int32
	Eligible       bool
	AnchorUnix     int64
	EndUnix        int64
	LastActiveUnix int64
	ElapsedDays    int32
}

// RecordCumRecharge 在玩家真实充值入账后，按当前处于开放窗内的 template=17 累充活动累加进度。
// 调用方不得持有 s.mu（锁顺序允许 saveMu -> s.mu）；若已持有 s.mu 写锁，请改用 RecordCumRechargeLocked。
func (s *Store) RecordCumRecharge(uid int64, amount int64, now time.Time) {
	if s == nil || uid <= 0 || uid > math.MaxInt32 || amount <= 0 {
		return
	}
	if now.IsZero() {
		now = ActExtNow()
	}
	promoIDs := openCumRechargePromotionIDs(now)
	if len(promoIDs) == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.recordCumProgressLocked(int32(uid), axKindCumRechargeProg, promoIDs, amount)
}

// RecordCumConsume 在玩家真实消费货币/道具后，按当前开放中的 template=19 累消活动匹配 costIds 累加进度。
// 调用方不得持有 s.mu（锁顺序允许 saveMu -> s.mu）；若已持有 s.mu 写锁，请改用 RecordCumConsumeLocked。
func (s *Store) RecordCumConsume(uid int64, itemID int32, amount int64, now time.Time) {
	if s == nil || uid <= 0 || uid > math.MaxInt32 || itemID <= 0 || amount <= 0 {
		return
	}
	if now.IsZero() {
		now = ActExtNow()
	}
	deltas := openCumConsumeDeltas(itemID, amount, now)
	if len(deltas) == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for promoID, delta := range deltas {
		s.addActExtInt64Locked(int32(uid), axKindCumConsumeProg, promoID, delta)
	}
	s.savePlayerLocked(int32(uid))
}

// GetCumProgress 读取玩家在指定累充/累消活动（kind 为 "cum_recharge"/"cum_consume"）上的累计进度。
func (s *Store) GetCumProgress(uid int64, kind string, promotionID int32) int64 {
	if s == nil || uid <= 0 || uid > math.MaxInt32 || promotionID <= 0 {
		return 0
	}
	progKind := cumProgressBucketKind(kind)
	if progKind == "" {
		return 0
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return getActExtInt64Locked(s.activityExtClaims[int32(uid)], progKind, promotionID)
}

// EnsureReturnEventAnchor 确保并返回玩家的回归活动锚点状态：
//   - 若已有未过期的回归锚点，直接返回并计算经过天数；
//   - 若无锚点且玩家离线时长满足 ReturnOfflineMinDuration（14 天），自动锚定 now 并落盘；
//   - 普通新号/未离线达标玩家返回 Eligible=false，不自动激活。
func (s *Store) EnsureReturnEventAnchor(uid int64, eventID int32, now time.Time) (ReturnEventState, bool) {
	if s == nil || uid <= 0 || uid > math.MaxInt32 || eventID <= 0 {
		return ReturnEventState{EventID: eventID}, false
	}
	if now.IsZero() {
		now = ActExtNow()
	}
	ev, ok := config.GetActivityFullManager().GetReturnEvent(eventID)
	if !ok || ev == nil {
		return ReturnEventState{EventID: eventID}, false
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	uid32 := int32(uid)
	st := s.readReturnEventStateLocked(uid32, eventID, ev, now)
	if st.Eligible {
		return st, true
	}

	// 未激活过或已过期时，检查离线时长是否达到回归门槛。
	nowUnix := now.Unix()
	lastSeen := st.LastActiveUnix
	if lastSeen > 0 && nowUnix > lastSeen && now.Sub(time.Unix(lastSeen, 0)) >= ReturnOfflineMinDuration {
		endUnix := int64(0)
		if ev.EventDuration > 0 {
			endUnix = nowUnix + int64(ev.EventDuration)*3600
		}
		s.setActExtInt64Locked(uid32, axKindReturnAnchor, eventID, nowUnix)
		s.setActExtInt64Locked(uid32, axKindReturnEnd, eventID, endUnix)
		s.savePlayerLocked(uid32)
		return s.readReturnEventStateLocked(uid32, eventID, ev, now), true
	}
	return st, false
}

// ActivateReturnEvent 显式激活玩家回归活动锚点（供 GM/单机触发或测试使用，幂等保留既有未过期锚点）。
func (s *Store) ActivateReturnEvent(uid int64, eventID int32, now time.Time) (ReturnEventState, bool) {
	if s == nil || uid <= 0 || uid > math.MaxInt32 || eventID <= 0 {
		return ReturnEventState{EventID: eventID}, false
	}
	if now.IsZero() {
		now = ActExtNow()
	}
	ev, ok := config.GetActivityFullManager().GetReturnEvent(eventID)
	if !ok || ev == nil {
		return ReturnEventState{EventID: eventID}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	uid32 := int32(uid)
	st := s.readReturnEventStateLocked(uid32, eventID, ev, now)
	if st.Eligible && st.AnchorUnix > 0 {
		return st, true
	}
	nowUnix := now.Unix()
	endUnix := int64(0)
	if ev.EventDuration > 0 {
		endUnix = nowUnix + int64(ev.EventDuration)*3600
	}
	s.setActExtInt64Locked(uid32, axKindReturnAnchor, eventID, nowUnix)
	s.setActExtInt64Locked(uid32, axKindReturnEnd, eventID, endUnix)
	s.savePlayerLocked(uid32)
	return s.readReturnEventStateLocked(uid32, eventID, ev, now), true
}

// GetReturnEventState 只读返回玩家回归活动资格、锚点时间与当前第几天（1-based）。
func (s *Store) GetReturnEventState(uid int64, eventID int32, now time.Time) ReturnEventState {
	if s == nil || uid <= 0 || uid > math.MaxInt32 || eventID <= 0 {
		return ReturnEventState{EventID: eventID}
	}
	if now.IsZero() {
		now = ActExtNow()
	}
	ev, ok := config.GetActivityFullManager().GetReturnEvent(eventID)
	if !ok || ev == nil {
		return ReturnEventState{EventID: eventID}
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.readReturnEventStateLocked(int32(uid), eventID, ev, now)
}

func (s *Store) readReturnEventStateLocked(uid int32, eventID int32, ev *config.ReturnEventConfig, now time.Time) ReturnEventState {
	c := s.activityExtClaims[uid]
	anchor := getActExtInt64Locked(c, axKindReturnAnchor, eventID)
	endUnix := getActExtInt64Locked(c, axKindReturnEnd, eventID)
	lastActive := getActExtInt64Locked(c, axKindReturnLastSeen, 0)
	if lastActive <= 0 {
		if p := s.players[uid]; p != nil && p.AccountID != "" {
			if acc := s.accounts[p.AccountID]; acc != nil && !acc.LastLoginAt.IsZero() {
				lastActive = acc.LastLoginAt.Unix()
			}
		}
	}
	nowUnix := now.Unix()
	st := ReturnEventState{
		EventID:        eventID,
		AnchorUnix:     anchor,
		EndUnix:        endUnix,
		LastActiveUnix: lastActive,
	}
	if anchor <= 0 {
		return st
	}
	if endUnix <= 0 && ev != nil && ev.EventDuration > 0 {
		endUnix = anchor + int64(ev.EventDuration)*3600
		st.EndUnix = endUnix
	}
	if nowUnix < anchor {
		return st
	}
	if endUnix > 0 && nowUnix > endUnix {
		return st
	}
	st.Eligible = true
	st.ElapsedDays = int32((nowUnix-anchor)/86400) + 1
	return st
}

func (s *Store) recordCumProgressLocked(uid int32, progKind string, promoIDs []int32, amount int64) {
	if amount <= 0 || len(promoIDs) == 0 {
		return
	}
	for _, pid := range promoIDs {
		s.addActExtInt64Locked(uid, progKind, pid, amount)
	}
	s.savePlayerLocked(uid)
}

func (s *Store) addActExtInt64Locked(uid int32, kind string, id int32, delta int64) {
	if delta <= 0 {
		return
	}
	c := s.actExtLocked(uid)
	cur := getActExtInt64Locked(c, kind, id)
	next := cur + delta
	if next < cur {
		next = math.MaxInt64
	}
	s.setActExtInt64Locked(uid, kind, id, next)
}

func (s *Store) setActExtInt64Locked(uid int32, kind string, id int32, val int64) {
	c := s.actExtLocked(uid)
	lo := int32(uint32(val))
	hi := int32(uint32(uint64(val) >> 32))
	c.bucketLocked(kind)[id] = lo
	if hi != 0 {
		c.bucketLocked(kind + "_hi")[id] = hi
	} else if c.Kinds != nil && c.Kinds[kind+"_hi"] != nil {
		delete(c.Kinds[kind+"_hi"], id)
	}
}

func getActExtInt64Locked(c *ActivityExtClaims, kind string, id int32) int64 {
	if c == nil || c.Kinds == nil {
		return 0
	}
	lo := uint32(c.Kinds[kind][id])
	hi := uint32(c.Kinds[kind+"_hi"][id])
	return int64((uint64(hi) << 32) | uint64(lo))
}

func cumProgressBucketKind(kind string) string {
	switch kind {
	case CumKindRecharge, "recharge":
		return axKindCumRechargeProg
	case CumKindConsume, "consume":
		return axKindCumConsumeProg
	default:
		return ""
	}
}

func promotionOpenAtUnix(promo *config.PromotionConfig, nowUnix int64) bool {
	if promo == nil || promo.Open == 0 {
		return false
	}
	if promo.StartTime > 0 && nowUnix < int64(promo.StartTime) {
		return false
	}
	if promo.EndTime > 0 && nowUnix > int64(promo.EndTime) {
		return false
	}
	return true
}

func openCumRechargePromotionIDs(now time.Time) []int32 {
	cfg := config.GetConfigManager()
	if cfg == nil {
		return nil
	}
	nowUnix := now.Unix()
	rows := cfg.PromotionsByTemplate(17)
	var out []int32
	for _, row := range rows {
		if promotionOpenAtUnix(row, nowUnix) {
			out = append(out, row.ID)
		}
	}
	return out
}

func openCumConsumeDeltas(itemID int32, amount int64, now time.Time) map[int32]int64 {
	cfg := config.GetConfigManager()
	if cfg == nil || itemID <= 0 || amount <= 0 {
		return nil
	}
	nowUnix := now.Unix()
	afm := config.GetActivityFullManager()
	rows := cfg.PromotionsByTemplate(19)
	var out map[int32]int64
	for _, row := range rows {
		if !promotionOpenAtUnix(row, nowUnix) {
			continue
		}
		mult := cumConsumeMultiplier(afm, row, itemID)
		if mult <= 0 {
			continue
		}
		if out == nil {
			out = make(map[int32]int64, 2)
		}
		if amount > math.MaxInt64/mult {
			out[row.ID] = math.MaxInt64
		} else {
			out[row.ID] = amount * mult
		}
	}
	return out
}

func cumConsumeMultiplier(afm *config.ActivityFullManager, promo *config.PromotionConfig, itemID int32) int64 {
	if promo == nil || itemID <= 0 {
		return 0
	}
	if afm != nil {
		gears := afm.GetCumGears(promo.ID)
		if len(gears) > 0 {
			for i, cid := range gears[0].CostIDs {
				if cid != itemID {
					continue
				}
				if i < len(gears[0].CostTimes) && gears[0].CostTimes[i] > 0 {
					return int64(gears[0].CostTimes[i])
				}
				return 1
			}
			return 0
		}
	}
	if len(promo.Params) == 0 {
		return 0
	}
	var params struct {
		CostIDs   []int32 `json:"costIds"`
		CostTimes []int32 `json:"costTimes"`
	}
	if err := json.Unmarshal(promo.Params, &params); err != nil {
		return 0
	}
	for i, cid := range params.CostIDs {
		if cid != itemID {
			continue
		}
		if i < len(params.CostTimes) && params.CostTimes[i] > 0 {
			return int64(params.CostTimes[i])
		}
		return 1
	}
	return 0
}
