// M04 战姬图鉴社交族（评论/点赞/图鉴展示）服务端权威状态。
//
// 协议：
//
//	4018 ArmorGirlCommentGet{id,index} -> _S2C{errorCode,armorGirlComment[],can,size}
//	4019 ArmorGirlCommentAdd{id,comment} -> _S2C{errorCode,armorGirlComment[],size}
//	4020 ArmorGirlCommentZan{id,commentId,add} -> _S2C{errorCode,armorGirlComment}
//	4021 ArmorGirlZanAdd{id,add} -> _S2C{errorCode,armorGirlZan}
//	4022 ArmorGirlZanGet{} -> _S2C{errorCode,armorGirlZan[]}
//	4037 HandBookShowPush{handBookShowBean[]}（图鉴展示位，S2C）
//
// 键口径（客户端精读，HandbookDataManager.lua / UIAGCommentCtrl.lua）：所有
// 请求里的 id 都是**图鉴战姬表 ID（tableId）**，不是战姬实例 GUID；点赞数
// 与评论都按 tableId 聚合。
//
// 持久化两个事实：
//   - 每个 tableId 的评论列表（含点赞数、本人是否已赞）
//   - 每个 tableId 的点zan总数与本人是否已赞、最后评论日（每日一条的闸门）
//   - 图鉴展示位（4037 的数据源）
//
// 【标注】本服务端是单账号存档（每 uid 一套独立状态），没有跨玩家共享的评论
// 池，也没有配表支撑的「科技等级/好感度」评论门槛 ⇒ 4018 的 can 只会返回
// 1（可评论）或 3（今天已评论过），绝不返回 2（条件不足：无证据支撑判定）。
package storage

import (
	"errors"
	"fmt"
	"sort"

	"server/model"
)

// M04 评论/点赞写操作的业务错误（handler 映射成协议 errorCode）。
var (
	// ErrAgCommentEmpty 空评论。
	ErrAgCommentEmpty = errors.New("ag comment: empty comment")
	// ErrAgCommentTooLong 评论超长（协议层保护，100 字节）。
	ErrAgCommentTooLong = errors.New("ag comment: comment too long")
	// ErrAgCommentAlreadyToday 该战姬今天已评论过（客户端状态码 3）。
	ErrAgCommentAlreadyToday = errors.New("ag comment: already commented today")
	// ErrAgCommentNotFound 评论 id 不存在（或已被删）。
	ErrAgCommentNotFound = errors.New("ag comment: comment not found")
	// ErrAgCommentNoPlayer 账号不存在。
	ErrAgCommentNoPlayer = errors.New("ag comment: player not found")
)

// AgComment 是一条图鉴评论（服务端权威记录）。
type AgComment struct {
	CommentID string `json:"comment_id"`
	Comment   string `json:"comment"`
	Zan       int32  `json:"zan"`
	Time      int32  `json:"time"`
	// Liked 是本人对该条评论是否已点赞（单账号存档，无他人视角）。
	Liked bool `json:"liked,omitempty"`
}

// AgShowRecord 是图鉴展示位记录（4037 HandBookShowPush 的数据源）。
type AgShowRecord struct {
	IsShow   bool  `json:"is_show"`
	ShowTime int32 `json:"show_time"`
}

// AgSocialState 是一个账号的图鉴社交状态（整体进快照 JSON）。
type AgSocialState struct {
	// Comments: tableId -> 评论列表（按 time 升序；同一 tableId 最多 agCommentMaxPerTable 条）。
	Comments map[int32][]*AgComment `json:"comments,omitempty"`
	// Likes: tableId -> 点赞总数（本人点赞也计入）。
	Likes map[int32]int32 `json:"likes,omitempty"`
	// SelfLike: tableId -> 本人是否已赞该战姬。
	SelfLike map[int32]bool `json:"self_like,omitempty"`
	// LastDay: tableId -> 最后评论日（YYYYMMDD，按服务器本地时区）。
	LastDay map[int32]int32 `json:"last_day,omitempty"`
	// Seq: 评论 id 自增序号（commentId 生成用，存档内唯一）。
	Seq int32 `json:"seq,omitempty"`
	// Show: tableId -> 图鉴展示位。
	Show map[int32]*AgShowRecord `json:"show,omitempty"`
}

// agCommentMaxPerTable 是单个战姬保留的评论条数上限。
const agCommentMaxPerTable = 50

// agCommentMaxLen 是评论长度上限（字节）。
const agCommentMaxLen = 100

// agSocialStateLocked 取（必要时创建）该账号的图鉴社交状态（调用方持锁）。
func (s *Store) agSocialStateLocked(uid int32) *AgSocialState {
	if s.agSocialStates == nil {
		s.agSocialStates = make(map[int32]*AgSocialState)
	}
	st := s.agSocialStates[uid]
	if st == nil {
		st = &AgSocialState{}
		s.agSocialStates[uid] = st
	}
	if st.Comments == nil {
		st.Comments = map[int32][]*AgComment{}
	}
	if st.Likes == nil {
		st.Likes = map[int32]int32{}
	}
	if st.SelfLike == nil {
		st.SelfLike = map[int32]bool{}
	}
	if st.LastDay == nil {
		st.LastDay = map[int32]int32{}
	}
	if st.Show == nil {
		st.Show = map[int32]*AgShowRecord{}
	}
	return st
}

// copyAgComments 深拷贝评论列表（跨锁边界不外泄内部指针）。
func copyAgComments(list []*AgComment) []*AgComment {
	if len(list) == 0 {
		return nil
	}
	out := make([]*AgComment, 0, len(list))
	for _, c := range list {
		if c == nil {
			continue
		}
		cp := *c
		out = append(out, &cp)
	}
	return out
}

// AgComments 返回某战姬的评论列表（只读拷贝）。
func (s *Store) AgComments(uid, tableID int32) []*AgComment {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := s.agSocialStates[uid]
	if st == nil {
		return nil
	}
	return copyAgComments(st.Comments[tableID])
}

// AgLastCommentDay 返回某战姬最后一次评论的日号（YYYYMMDD，0 表示从未评论）。
func (s *Store) AgLastCommentDay(uid, tableID int32) int32 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := s.agSocialStates[uid]
	if st == nil {
		return 0
	}
	return st.LastDay[tableID]
}

// AddAgComment 追加一条评论（每战姬每天上限一条），返回新评论与该作者在该
// 战姬下的完整评论列表（回包用）。
func (s *Store) AddAgComment(uid, tableID int32, comment string, now int32, day int32) (*AgComment, []*AgComment, error) {
	if len(comment) == 0 {
		return nil, nil, ErrAgCommentEmpty
	}
	if len(comment) > agCommentMaxLen {
		return nil, nil, ErrAgCommentTooLong
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	player := s.players[uid]
	if player == nil {
		return nil, nil, ErrAgCommentNoPlayer
	}
	st := s.agSocialStateLocked(uid)
	if st.LastDay[tableID] == day {
		return nil, copyAgComments(st.Comments[tableID]), ErrAgCommentAlreadyToday
	}
	st.Seq++
	cmt := &AgComment{
		CommentID: fmt.Sprintf("%d-%d-%d", uid, tableID, st.Seq),
		Comment:   comment,
		Time:      now,
	}
	list := append(st.Comments[tableID], cmt)
	if len(list) > agCommentMaxPerTable {
		// 超出上限时丢弃最旧的评论（客户端按 index 分页，最旧的在最后一页）。
		list = list[len(list)-agCommentMaxPerTable:]
	}
	st.Comments[tableID] = list
	st.LastDay[tableID] = day
	cp := *cmt
	return &cp, copyAgComments(list), nil
}

// ToggleAgCommentZan 点赞/取消点赞某条评论，返回更新后的评论。
func (s *Store) ToggleAgCommentZan(uid, tableID int32, commentID string, add bool) (*AgComment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.players[uid] == nil {
		return nil, ErrAgCommentNoPlayer
	}
	st := s.agSocialStateLocked(uid)
	list := st.Comments[tableID]
	for _, c := range list {
		if c == nil || c.CommentID != commentID {
			continue
		}
		if c.Liked == add {
			cp := *c
			return &cp, nil
		}
		if add {
			c.Zan++
			c.Liked = true
		} else {
			if c.Zan > 0 {
				c.Zan--
			}
			c.Liked = false
		}
		cp := *c
		return &cp, nil
	}
	return nil, ErrAgCommentNotFound
}

// AgLikeResult 是 4021 ArmorGirlZanAdd 的业务结果。
type AgLikeResult struct {
	TableID int32
	Value   int32
	IsZan   bool
}

// ToggleAgLike 点赞/取消点赞某个战姬（4021）。
func (s *Store) ToggleAgLike(uid, tableID int32, add bool) (*AgLikeResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.players[uid] == nil {
		return nil, ErrAgCommentNoPlayer
	}
	st := s.agSocialStateLocked(uid)
	if st.SelfLike[tableID] != add {
		if add {
			st.Likes[tableID]++
		} else if st.Likes[tableID] > 0 {
			st.Likes[tableID]--
		}
		st.SelfLike[tableID] = add
	}
	if st.Likes[tableID] < 0 {
		st.Likes[tableID] = 0
	}
	return &AgLikeResult{TableID: tableID, Value: st.Likes[tableID], IsZan: st.SelfLike[tableID]}, nil
}

// AgLikeRecords 返回全部有赞记录的战姬（按 tableId 升序），供 4022 下发。
func (s *Store) AgLikeRecords(uid int32) []*AgLikeResult {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := s.agSocialStates[uid]
	if st == nil {
		return nil
	}
	ids := make([]int32, 0, len(st.Likes))
	for id, v := range st.Likes {
		if v > 0 || st.SelfLike[id] {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	out := make([]*AgLikeResult, 0, len(ids))
	for _, id := range ids {
		out = append(out, &AgLikeResult{TableID: id, Value: st.Likes[id], IsZan: st.SelfLike[id]})
	}
	return out
}

// SetAgShow 写入/更新图鉴展示位（4037 的数据源），返回全部展示位（按 tableId 升序）。
func (s *Store) SetAgShow(uid, tableID int32, show bool, showTime int32) []*AgShowEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.players[uid] == nil {
		return nil
	}
	st := s.agSocialStateLocked(uid)
	st.Show[tableID] = &AgShowRecord{IsShow: show, ShowTime: showTime}
	return s.agShowEntriesLocked(st)
}

// AgShowEntries 返回全部图鉴展示位（按 tableId 升序）。
func (s *Store) AgShowEntries(uid int32) []*AgShowEntry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := s.agSocialStates[uid]
	if st == nil {
		return nil
	}
	return s.agShowEntriesLocked(st)
}

// AgShowEntry 是 4037 的一条 handBookShowBean。
type AgShowEntry struct {
	TableID  int32
	IsShow   bool
	ShowTime int32
}

func (s *Store) agShowEntriesLocked(st *AgSocialState) []*AgShowEntry {
	if len(st.Show) == 0 {
		return nil
	}
	ids := make([]int32, 0, len(st.Show))
	for id := range st.Show {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	out := make([]*AgShowEntry, 0, len(ids))
	for _, id := range ids {
		rec := st.Show[id]
		if rec == nil {
			continue
		}
		out = append(out, &AgShowEntry{TableID: id, IsShow: rec.IsShow, ShowTime: rec.ShowTime})
	}
	return out
}

// 编译期占位：确保 model 包在本文件被引用（评论者昵称来自 model.Player）。
var _ = (*model.Player)(nil)
