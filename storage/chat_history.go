package storage

import (
	"server/model"
)

// ChatHistoryCap 每频道保留的最近条数。客户端 AddChatData 的缓存上限
// MAX_CHAT_CACHE=30（ChatDataManager.lua:47-92），回放超过 30 条只会在
// 客户端被截断，服务端不留超额历史。
const ChatHistoryCap = 30

// AppendChatHistory 追加一条世界聊天记录（环形截断到 ChatHistoryCap）
// 并安排防抖持久化。
func (s *Store) AppendChatHistory(entry *model.ChatLogEntry) {
	if s == nil || entry == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.chatHistory == nil {
		s.chatHistory = make(map[int32][]*model.ChatLogEntry)
	}
	list := append(s.chatHistory[entry.WorldChannel], entry)
	if n := len(list); n > ChatHistoryCap {
		list = list[n-ChatHistoryCap:]
	}
	s.chatHistory[entry.WorldChannel] = list
	s.saveGlobalLocked()
}

// ChatHistoryFor 返回某频道最近的历史（旧→新，拷贝防竞态）。
func (s *Store) ChatHistoryFor(worldChannel int32) []*model.ChatLogEntry {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	list := s.chatHistory[worldChannel]
	if len(list) == 0 {
		return nil
	}
	out := make([]*model.ChatLogEntry, len(list))
	copy(out, list)
	return out
}
