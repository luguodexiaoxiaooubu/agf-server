package storage

import (
	"sort"
	"time"

	"server/model"
)

// 好友族（t99）：9001/9002/9004/9005/9006/9008/9009/9010/9012 + 9013-9016 推送 + 9017。
//
// 客户端消费（DataManager.lua:1127-1268 / 1957-1979，FriendDataManager.lua:27-128）：
// 好友/黑名单/已发申请/待确认四张表全量替换（UpdateList），推送 9013-9016 无 errorCode；
// 9002/9004/9005/9006/9008/9012/9017 回包只有 {errorCode}；9001 无回调；
// 9009/9010 回包 {errorCode, friends} 走 UpdateSearchResult；
// 9005/9008 的 Update* 调用被注释，服务端仍维护真值（重登/换端一致）。
//
// FRIENDINFO 对等体：快照语义——取自申请/变更时刻的档案拷贝，客户端 InitData 一次读
// （FriendData.lua），之后档案改名换头像不追溯。
//
// 单机说明：服务端只有本机档案；推荐返回空表（无陌生人），搜索仅命中自己。

// FriendEntry 是一条 FRIENDINFO（chatInfo 档案快照 + addTime + 待确认附言）。
type FriendEntry struct {
	UID           int32  `json:"uid"`
	Icon          int32  `json:"icon"`
	Level         int32  `json:"level"`
	Name          string `json:"name"`
	Content       string `json:"content"`
	LastLoginTime int32  `json:"last_login_time"`
	Star1         int32  `json:"star1"`
	Star2         int32  `json:"star2"`
	Star3         int32  `json:"star3"`
	Star4         int32  `json:"star4"`
	Star5         int32  `json:"star5"`
	Combat        int32  `json:"combat"`
	Birthday      int32  `json:"birthday"`
	CreateTime    int32  `json:"create_time"`
	Head          int32  `json:"head"`
	GuildName     string `json:"guild_name"`
	NameCard      int32  `json:"name_card"`
	CommanderBG   int32  `json:"commander_bg"`
	PVPSeasonRank int32  `json:"pvp_season_rank"`
	// 注：chapterStar（tag 8）服务端不发，客户端读到 nil 走默认（见 t99 核对单）。
	AddTime int64 `json:"add_time"`
	// 注：申请附言无 wire 位置（AddFriend Req={uid}，FRIENDINFO 无 msg 字段，
	// 双树均无 REQUESTFRIENDINFO），故不建模（t99 实施偏差，已报 captain）。
}

// FriendLists 是单个玩家的四张好友表（全量替换语义，见 UpdateList）。
type FriendLists struct {
	Friends     []*FriendEntry `json:"friends"`
	Blacklist   []*FriendEntry `json:"blacklist"`
	ApplySent   []*FriendEntry `json:"apply_sent"`
	WaitConfirm []*FriendEntry `json:"wait_confirm"`
}

// listsOf 返回 uid 的四表（惰性建空表；调用者须持有 s.mu 写锁）。
func (s *Store) listsOf(uid int32) *FriendLists {
	if s.playerFriends == nil {
		s.playerFriends = make(map[int32]*FriendLists)
	}
	l, ok := s.playerFriends[uid]
	if !ok || l == nil {
		l = &FriendLists{}
		s.playerFriends[uid] = l
	}
	return l
}

// cloneEntries 深拷贝（读侧防竞态，仿 ChatHistoryFor）。
func cloneEntries(in []*FriendEntry) []*FriendEntry {
	if len(in) == 0 {
		return nil
	}
	out := make([]*FriendEntry, len(in))
	for i, e := range in {
		cp := *e
		out[i] = &cp
	}
	return out
}

func indexOf(list []*FriendEntry, uid int32) int {
	for i, e := range list {
		if e.UID == uid {
			return i
		}
	}
	return -1
}

// FriendSnapshot 是 FRIENDINFO 的档案快照来源（调用者提供 profile）。
// 由 handler 用 store.GetPlayer 填好传入，storage 只管落表。

// GetFriends 返回好友表拷贝。
func (s *Store) GetFriends(uid int32) []*FriendEntry {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.playerFriends == nil {
		return nil
	}
	return cloneEntries(s.playerFriends[uid].friendsOf())
}

func (l *FriendLists) friendsOf() []*FriendEntry {
	if l == nil {
		return nil
	}
	return l.Friends
}

// GetBlacklist 返回黑名单拷贝。
func (s *Store) GetBlacklist(uid int32) []*FriendEntry {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.playerFriends == nil {
		return nil
	}
	if l := s.playerFriends[uid]; l != nil {
		return cloneEntries(l.Blacklist)
	}
	return nil
}

// GetApplySent 返回已发出申请表拷贝。
func (s *Store) GetApplySent(uid int32) []*FriendEntry {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.playerFriends == nil {
		return nil
	}
	if l := s.playerFriends[uid]; l != nil {
		return cloneEntries(l.ApplySent)
	}
	return nil
}

// GetWaitConfirm 返回待确认申请表拷贝。
func (s *Store) GetWaitConfirm(uid int32) []*FriendEntry {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.playerFriends == nil {
		return nil
	}
	if l := s.playerFriends[uid]; l != nil {
		return cloneEntries(l.WaitConfirm)
	}
	return nil
}

// AddApply 记录 uid 向 target 的申请（双边：uid.ApplySent + target.WaitConfirm）。
// 任一边已存在关系则返回 false（幂等拒绝，调用者回失败码）。
func (s *Store) AddApply(uid int32, me *FriendEntry, target int32, targetEntry *FriendEntry) bool {
	if s == nil || me == nil || targetEntry == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ml, tl := s.listsOf(uid), s.listsOf(target)
	if indexOf(ml.Friends, target) >= 0 || indexOf(ml.Blacklist, target) >= 0 ||
		indexOf(ml.ApplySent, target) >= 0 || indexOf(ml.WaitConfirm, target) >= 0 {
		return false
	}
	if indexOf(tl.Friends, uid) >= 0 || indexOf(tl.Blacklist, uid) >= 0 ||
		indexOf(tl.ApplySent, uid) >= 0 || indexOf(tl.WaitConfirm, uid) >= 0 {
		return false
	}
	sent := *targetEntry             // applicant sees target profile
	sent.AddTime = time.Now().Unix() // 秒级：addTime 线上 int32（同 t86 history time）
	ml.ApplySent = append(ml.ApplySent, &sent)
	wait := *me // target sees applicant profile, not its own
	wait.AddTime = sent.AddTime
	tl.WaitConfirm = append(tl.WaitConfirm, &wait)
	s.markPlayerDirtyLocked(uid)
	s.savePlayerLocked(target)
	return true
}

// CancelApply 撤销 uid 对 target 的申请（双边删除；任一边缺失也算成功，幂等）。
func (s *Store) CancelApply(uid, target int32) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if l, ok := s.playerFriends[uid]; ok && l != nil {
		if i := indexOf(l.ApplySent, target); i >= 0 {
			l.ApplySent = append(l.ApplySent[:i], l.ApplySent[i+1:]...)
		}
	}
	if l, ok := s.playerFriends[target]; ok && l != nil {
		if i := indexOf(l.WaitConfirm, uid); i >= 0 {
			l.WaitConfirm = append(l.WaitConfirm[:i], l.WaitConfirm[i+1:]...)
		}
	}
	s.markPlayerDirtyLocked(uid)
	s.savePlayerLocked(target)
}

// ResolveApply 处理 uid 对 applicant 的申请：agree=true 双边互加好友并清两边申请
// 痕迹；agree=false 仅清痕迹。不存在待确认时返回 false。
func (s *Store) ResolveApply(uid, applicant int32, agree bool) bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ml := s.listsOf(uid)
	if indexOf(ml.WaitConfirm, applicant) < 0 {
		return false
	}
	// t51: blocklisted either way => application invalid; clear traces, no friendship (avoid friend+blacklist coexistence).
	al0 := s.listsOf(applicant)
	if indexOf(ml.Blacklist, applicant) >= 0 || indexOf(al0.Blacklist, uid) >= 0 {
		i := indexOf(ml.WaitConfirm, applicant)
		if i >= 0 {
			ml.WaitConfirm = append(ml.WaitConfirm[:i], ml.WaitConfirm[i+1:]...)
		}
		if j := indexOf(al0.ApplySent, uid); j >= 0 {
			al0.ApplySent = append(al0.ApplySent[:j], al0.ApplySent[j+1:]...)
		}
		s.markPlayerDirtyLocked(uid)
		s.savePlayerLocked(applicant)
		return false
	}
	i := indexOf(ml.WaitConfirm, applicant)
	ml.WaitConfirm = append(ml.WaitConfirm[:i], ml.WaitConfirm[i+1:]...)
	al := s.listsOf(applicant)
	if j := indexOf(al.ApplySent, uid); j >= 0 {
		al.ApplySent = append(al.ApplySent[:j], al.ApplySent[j+1:]...)
	}
	if agree {
		if indexOf(ml.Friends, applicant) < 0 {
			if p, ok := s.playerByUIDLocked(applicant); ok {
				f := p
				f.AddTime = time.Now().Unix() // 秒级
				ml.Friends = append(ml.Friends, &f)
			}
		}
		if indexOf(al.Friends, uid) < 0 {
			if p, ok := s.playerByUIDLocked(uid); ok {
				f := p
				f.AddTime = time.Now().Unix() // 秒级
				al.Friends = append(al.Friends, &f)
			}
		}
	}
	s.markPlayerDirtyLocked(uid)
	s.savePlayerLocked(applicant)
	return true
}

// playerByUIDLocked 由 uid 构造档案快照（调用者须持有写锁）。
func (s *Store) playerByUIDLocked(uid int32) (FriendEntry, bool) {
	p, ok := s.players[uid]
	if !ok || p == nil {
		return FriendEntry{}, false
	}
	return entryOf(p), true
}

// DelFriend 双边删除好友（任一边缺失也算成功，幂等）。
func (s *Store) DelFriend(uid, target int32) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if l, ok := s.playerFriends[uid]; ok && l != nil {
		if i := indexOf(l.Friends, target); i >= 0 {
			l.Friends = append(l.Friends[:i], l.Friends[i+1:]...)
		}
	}
	if l, ok := s.playerFriends[target]; ok && l != nil {
		if i := indexOf(l.Friends, uid); i >= 0 {
			l.Friends = append(l.Friends[:i], l.Friends[i+1:]...)
		}
	}
	s.markPlayerDirtyLocked(uid)
	s.savePlayerLocked(target)
}

// AddBlacklist 拉黑：先从好友表摘除（双边，如在），再记黑名单（幂等）。
func (s *Store) AddBlacklist(uid int32, targetEntry *FriendEntry) {
	if s == nil || targetEntry == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	target := targetEntry.UID
	ml := s.listsOf(uid)
	// t51: clear pending applies both directions (uid.ApplySent<->target.WaitConfirm and target.ApplySent<->uid.WaitConfirm).
	if tl, ok := s.playerFriends[target]; ok && tl != nil {
		if i := indexOf(ml.ApplySent, target); i >= 0 {
			ml.ApplySent = append(ml.ApplySent[:i], ml.ApplySent[i+1:]...)
		}
		if i := indexOf(ml.WaitConfirm, target); i >= 0 {
			ml.WaitConfirm = append(ml.WaitConfirm[:i], ml.WaitConfirm[i+1:]...)
		}
		if i := indexOf(tl.ApplySent, uid); i >= 0 {
			tl.ApplySent = append(tl.ApplySent[:i], tl.ApplySent[i+1:]...)
		}
		if i := indexOf(tl.WaitConfirm, uid); i >= 0 {
			tl.WaitConfirm = append(tl.WaitConfirm[:i], tl.WaitConfirm[i+1:]...)
		}
	} else {
		// Target lists missing (should not happen via handler, which checks candidate), still clear own side.
		if i := indexOf(ml.ApplySent, target); i >= 0 {
			ml.ApplySent = append(ml.ApplySent[:i], ml.ApplySent[i+1:]...)
		}
		if i := indexOf(ml.WaitConfirm, target); i >= 0 {
			ml.WaitConfirm = append(ml.WaitConfirm[:i], ml.WaitConfirm[i+1:]...)
		}
	}
	if i := indexOf(ml.Friends, target); i >= 0 {
		ml.Friends = append(ml.Friends[:i], ml.Friends[i+1:]...)
		if tl, ok := s.playerFriends[target]; ok && tl != nil {
			if j := indexOf(tl.Friends, uid); j >= 0 {
				tl.Friends = append(tl.Friends[:j], tl.Friends[j+1:]...)
			}
		}
	}
	if indexOf(ml.Blacklist, target) < 0 {
		cp := *targetEntry
		cp.AddTime = time.Now().Unix() // 秒级
		ml.Blacklist = append(ml.Blacklist, &cp)
	}
	s.markPlayerDirtyLocked(uid)
	s.savePlayerLocked(target)
}

// DelBlacklist 移出黑名单（缺失也算成功，幂等）。
func (s *Store) DelBlacklist(uid, target int32) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if l, ok := s.playerFriends[uid]; ok && l != nil {
		if i := indexOf(l.Blacklist, target); i >= 0 {
			l.Blacklist = append(l.Blacklist[:i], l.Blacklist[i+1:]...)
		}
	}
	s.savePlayerLocked(uid)
}

// FindFriendCandidate 按名或 UID 找候选人（9010 搜索；仅返回档案快照，不落表）。
// 空查询返回空；单机下一般只命中自己。
func (s *Store) FindFriendCandidate(name string, uid int32) (FriendEntry, bool) {
	if s == nil {
		return FriendEntry{}, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if uid != 0 {
		if p, ok := s.players[uid]; ok && p != nil {
			return entryOf(p), true
		}
		return FriendEntry{}, false
	}
	if name == "" {
		return FriendEntry{}, false
	}
	if id, ok := s.playerByName[name]; ok {
		if p, ok := s.players[id]; ok && p != nil {
			return entryOf(p), true
		}
	}
	return FriendEntry{}, false
}

// entryOf 由档案构造快照条目（调用者须持有读锁或写锁）。
func entryOf(p *model.Player) FriendEntry {
	return FriendEntry{
		UID: p.UID, Icon: p.Icon, Level: p.Level, Name: p.Name,
		Content: p.Content, LastLoginTime: int32(p.UpdatedAt),
		Combat: p.Power, Birthday: p.Birthday, CreateTime: int32(p.CreatedAt),
		Head: p.HeadFrame, NameCard: p.NameCard, CommanderBG: p.CommanderBG,
		PVPSeasonRank: p.PVPSeasonRank,
	}
}

// RecommendFriendCandidates returns paginated candidate players for 9009 RecommendFriend,
// excluding self, existing friends, blacklisted players, and pending applications.
func (s *Store) RecommendFriendCandidates(uid, index, limit int32) []*FriendEntry {
	if s == nil || uid <= 0 {
		return nil
	}
	if limit <= 0 {
		limit = 10
	}
	if index < 0 {
		index = 0
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	excluded := map[int32]bool{uid: true}
	if l := s.playerFriends[uid]; l != nil {
		for _, e := range l.Friends {
			if e != nil && e.UID > 0 {
				excluded[e.UID] = true
			}
		}
		for _, e := range l.Blacklist {
			if e != nil && e.UID > 0 {
				excluded[e.UID] = true
			}
		}
		for _, e := range l.ApplySent {
			if e != nil && e.UID > 0 {
				excluded[e.UID] = true
			}
		}
		for _, e := range l.WaitConfirm {
			if e != nil && e.UID > 0 {
				excluded[e.UID] = true
			}
		}
	}

	candidates := make([]*FriendEntry, 0, len(s.players))
	for pid, p := range s.players {
		if p == nil || pid <= 0 || excluded[pid] {
			continue
		}
		cp := entryOf(p)
		candidates = append(candidates, &cp)
	}
	if len(candidates) == 0 {
		return nil
	}
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].UID < candidates[j].UID })
	start := int(index) * int(limit)
	if start >= len(candidates) {
		return nil
	}
	end := start + int(limit)
	if end > len(candidates) {
		end = len(candidates)
	}
	return candidates[start:end]
}
