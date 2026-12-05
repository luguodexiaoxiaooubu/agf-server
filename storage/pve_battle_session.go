package storage

import (
	"crypto/rand"
	"errors"
	"fmt"
	"log"
	"time"

	"server/model"
)

// CreateBattleSession allocates a battle session
func (s *Store) CreateBattleSession(uid int32, sectionID, squadID, battleType int32, host string, port int32) *model.BattleSession {
	s.mu.Lock()
	defer s.mu.Unlock()

	pve, ok := s.playerPveStates[uid]
	if !ok || pve == nil {
		pve = s.initDefaultPveState(uid)
		s.playerPveStates[uid] = pve
	}

	sess := s.mintBattleSessionLocked(uid, sectionID, squadID, battleType, host, port)
	pve.ActiveSession = sess
	return sess
}

// mintBattleSessionLocked 铸一个全新的 BattleSession 并登记进内存索引，
// **不**改 pve.ActiveSession（由调用方决定是否设为当前实例）。
//
// 抽出来只为消除铸造逻辑重复：CreateBattleSession（2002 / 猫球）与
// EnsurePlayInstance（直进图首次建立）必须铸出**字段语义完全一致**的
// 实例，任何一处单独改动都会让两条链路产生不可比对的 SessionID 形态。
//
// SessionID 形如 battle-<uid>-<section>-<8字节随机hex>：随机且唯一，
// 客户端不可预测、不可伪造，因此可安全充当游玩实例标识。
//
// Caller must hold s.mu.
func (s *Store) mintBattleSessionLocked(uid int32, sectionID, squadID, battleType int32, host string, port int32) *model.BattleSession {
	// A freshly minted play instance must not inherit a prior run’s win.
	if bySection := s.lastWonBattle[uid]; bySection != nil {
		delete(bySection, sectionID)
	}
	b := make([]byte, 8)
	rand.Read(b)
	sessionID := fmt.Sprintf("battle-%d-%d-%x", uid, sectionID, b)

	now := time.Now().Unix()
	sess := &model.BattleSession{
		SessionID:      sessionID,
		UID:            uid,
		SectionID:      sectionID,
		SquadID:        squadID,
		BattleType:     battleType,
		MultipleReward: 1,
		BattleHost:     host,
		BattlePort:     port,
		State:          model.BattleSessionCreated,
		RandomSeed:     now,
		CreateTime:     now,
		ExpireTime:     now + 300,
	}

	s.battleSessions[sessionID] = sess
	return sess
}

// cloneBattleSession 深拷贝一个会话，供对外返回。
//
// 存在的理由：BattleSession 是**可变**存档对象（State/EnterTime 会被
// UpdateBattleSessionState 就地改写）。若把 store 内部指针直接交给调用方，
// 调用方一次无意的赋值就会静默改坏存档里的游玩实例 —— 而本实例正是
// 2003 幂等判定的唯一键，改坏它等于让幂等失效。
func cloneBattleSession(b *model.BattleSession) *model.BattleSession {
	if b == nil {
		return nil
	}
	cp := *b
	if len(b.TrialCustomIDs) > 0 {
		cp.TrialCustomIDs = append([]int32(nil), b.TrialCustomIDs...)
	}
	return &cp
}

// ErrPlayInstanceUIDUnknown / ErrPlayInstanceSectionInvalid 是
// EnsurePlayInstance 的失败原因；两者都保证零副作用。
var (
	ErrPlayInstanceUIDUnknown      = errors.New("EnsurePlayInstance: unknown uid (player not found)")
	ErrPlayInstanceSectionInvalid  = errors.New("EnsurePlayInstance: invalid section id")
	ErrPlayInstanceTrailNeedsSquad = errors.New("EnsurePlayInstance: trail battle (type=7) needs the customAG squad id, which 3 args cannot supply; create it via 2002 instead")
	// ErrPlayInstanceBattleTypeMismatch：同一未结算实例被两个不同玩法类型认领。
	// 显式类型错误按正式协议拒绝（6013 回 5017），绝不静默改写已绑定的实例。
	ErrPlayInstanceBattleTypeMismatch = errors.New("EnsurePlayInstance: active session battle type conflicts with requested type")
)

// EnsurePlayInstance 取得（必要时铸造）uid 在 sectionID 上的**游玩实例**，
// 即 model.PlayerPveState.ActiveSession。
//
// 它是 2003 结算幂等判定的实例载体：receipt 记录结算时的 SessionID，
// 之后凡是「同一实例」的 2003 都必须重放而非再结算一次。
//
// 判定（有限状态，见下方注释）：
//
//	ActiveSession == nil                  -> 铸造新实例
//	ActiveSession.SectionID != sectionID  -> 铸造新实例（换关了）
//	同关 且 State != BattleSessionSettled -> **继承**（6013 重建引擎 / 多 battle 推进）
//	同关 且 State == BattleSessionSettled -> 铸造新实例（上一场已结算，本次是同关新战斗）
//
// 「继承」分支除「未定类型补全」外**不改任何字段**：2002 已经建好的实例绝不能
// 被这里覆盖，否则 2002 带下来的 SquadID（试用战姬 customAG、玩家选中的编队）
// 会被抹掉。Type==0 的旧会话补全为调用方已解析的玩法类型；已绑定类型冲突时
// 返回 ErrPlayInstanceBattleTypeMismatch（显式类型错误按协议拒绝）。
//
// 冷加载语义：判定只读 pve.ActiveSession（随 PlayerPveStates 落盘），
// **不依赖纯内存的 s.battleSessions map** —— 后者重启即空，用它判定会让
// 冷加载后的合法重试被误铸成新实例。继承时若内存索引缺该条，顺带补登记，
// 使 UpdateBattleSessionState 在重启后仍能命中。
//
// 失败即零副作用：未知 uid / 非法 section / trail 三参不足，一律不改存档。
func (s *Store) EnsurePlayInstance(uid int32, sectionID, battleType int32) (*model.BattleSession, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	sess, created, err := s.ensurePlayInstanceLocked(uid, sectionID, battleType)
	if err != nil {
		return nil, err
	}
	if created {
		// 只有铸造才需要落盘；继承是纯读，不产生持久化改动。
		s.savePlayerLocked(uid)
	}
	// 绝不把 store 内部指针交出去（见 cloneBattleSession）。
	return cloneBattleSession(sess), nil
}

// ensurePlayInstanceLocked 是 EnsurePlayInstance 的持锁实现。
// 返回 created=true 表示新铸了实例（调用方负责 saveLocked）。
//
// Caller must hold s.mu.
func (s *Store) ensurePlayInstanceLocked(uid int32, sectionID, battleType int32) (sess *model.BattleSession, created bool, err error) {
	if sectionID <= 0 {
		return nil, false, ErrPlayInstanceSectionInvalid
	}
	// 必须是已存在玩家：直进图不会凭空给人建档，凭空造 pve 状态会写脏存档。
	if _, ok := s.players[uid]; !ok {
		return nil, false, ErrPlayInstanceUIDUnknown
	}
	// trail（战姬试用）的合法实例必须带 customAG 作为 SquadID（6001 由
	// tcp_server.go:1379 透传给 buildTrialSquadForBattle）。三参给不出它，
	// 与其填一个假编队号让 6001 静默走错队，不如显式失败并让调用方走 2002。
	if battleType == 7 {
		return nil, false, ErrPlayInstanceTrailNeedsSquad
	}

	pve, ok := s.playerPveStates[uid]
	if !ok || pve == nil {
		pve = s.initDefaultPveState(uid)
		s.playerPveStates[uid] = pve
	}

	if cur := pve.ActiveSession; cur != nil &&
		cur.SectionID == sectionID &&
		cur.State != model.BattleSessionSettled {
		// 继承：实例身份不变。唯一允许的字段补全是把「未定类型」补成调用方
		// 已可靠解析出的玩法类型（旧 2002 type=0 / 冷加载前的空类型会话）。
		// 20261130：6001 缺类型时会按本关配表唯一归属补类型，6013 随后带
		// 该类型调用这里；若不同步回会话，2003 仍会拿着 Type=0 走双表兜底，
		// 正是 10110 进图/判胜/记账口径冲突的根因。
		changed := false
		if cur.BattleType == 0 && battleType != 0 {
			cur.BattleType = battleType
			changed = true
			log.Printf("[PVE] EnsurePlayInstance: uid=%d section=%d 会话缺玩法类型，补全为 type=%d",
				uid, sectionID, battleType)
		} else if cur.BattleType != 0 && battleType != 0 && cur.BattleType != battleType {
			// 已绑定玩法类型的实例不能被另一玩法复用（双表同号尤其危险）。
			return nil, false, ErrPlayInstanceBattleTypeMismatch
		}
		if _, indexed := s.battleSessions[cur.SessionID]; !indexed {
			// 冷加载后内存索引为空，补登记使后续状态更新可命中。
			s.battleSessions[cur.SessionID] = cur
		}
		return cur, changed, nil
	}

	// 铸造。BattleHost/BattlePort 无任何生产读者（网关自行下发常量），
	// 直进图也没有「战斗服地址」可填，故留空而不是编造一个伪造地址。
	squadID := int32(0)
	if cur := pve.ActiveSession; cur != nil && cur.SectionID == sectionID && cur.SquadID > 0 {
		// t6：同关结算后再开新一轮（代理作战连刷，每轮 6003 BattleStart 都铸新
		// 实例）。旧行为铸 squad=0，结算经验受领会退化到 pickFormationLocked（默认
		// 编队）：用户换非默认编队出战时受领战姬与 MOH 快照编队不符，经验被
		// mohFilterAgExpToSquad 滤光，客户端 SetReport（MultipleOnHookDataManager.lua:452）
		// 按 id 匹配 agExp=nil 崩溃，结束战报全 0。同关继承上一场 2002 的真实编队号。
		squadID = cur.SquadID
	}
	fresh := s.mintBattleSessionLocked(uid, sectionID, squadID, battleType, "", 0)
	pve.ActiveSession = fresh
	return fresh, true, nil
}

// GetBattleSession gets battle session by ID
func (s *Store) GetBattleSession(sessionID string) (*model.BattleSession, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	sess, ok := s.battleSessions[sessionID]
	return sess, ok
}

// GetActiveBattleSessionByUID gets active battle session for UID
func (s *Store) GetActiveBattleSessionByUID(uid int32) (*model.BattleSession, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	pve, ok := s.playerPveStates[uid]
	if !ok || pve == nil || pve.ActiveSession == nil {
		return nil, false
	}
	return pve.ActiveSession, true
}

// UpdateBattleSessionState updates battle session status
func (s *Store) UpdateBattleSessionState(sessionID string, state model.BattleSessionState) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if sess, ok := s.battleSessions[sessionID]; ok {
		sess.State = state
		if state == model.BattleSessionInBattle && sess.EnterTime == 0 {
			sess.EnterTime = time.Now().Unix()
		}
	}
}

// ClaimActiveBattleSessionForSettle 原子检查并认领玩家当前活跃战斗会话用于结算（置为 BattleSessionSettled）。
// 若无会话返回 hasSession=false, alreadySettled=false；若已结算返回 hasSession=true, alreadySettled=true。
func (s *Store) ClaimActiveBattleSessionForSettle(uid int32) (sectionID int32, sessionID string, hasSession bool, alreadySettled bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	pve, ok := s.playerPveStates[uid]
	if !ok || pve == nil || pve.ActiveSession == nil {
		return 0, "", false, false
	}
	sess := pve.ActiveSession
	if sess.State == model.BattleSessionSettled {
		return sess.SectionID, sess.SessionID, true, true
	}
	sess.State = model.BattleSessionSettled
	return sess.SectionID, sess.SessionID, true, false
}

// SetBattleSessionTrial marks trial-stage state and custom AG template IDs on a session.
func (s *Store) SetBattleSessionTrial(uid int32, sessionID string, isTrial bool, customIDs []int32) {
	if s == nil || uid <= 0 || sessionID == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	var copied []int32
	if len(customIDs) > 0 {
		copied = append([]int32(nil), customIDs...)
	}
	if sess, ok := s.battleSessions[sessionID]; ok && sess != nil && sess.UID == uid {
		sess.IsTrial = isTrial
		sess.TrialCustomIDs = copied
	}
	if pve := s.playerPveStates[uid]; pve != nil && pve.ActiveSession != nil && pve.ActiveSession.SessionID == sessionID {
		pve.ActiveSession.IsTrial = isTrial
		pve.ActiveSession.TrialCustomIDs = append([]int32(nil), copied...)
	}
}
