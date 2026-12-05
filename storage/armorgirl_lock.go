package storage

// ToggleArmorGirlLock 将指定战姬实例的 IsLock 取反并落库。
// 语义与客户端同步保持一致（客户端收到成功回包后本地取反）。
// 返回取反后的新状态；ok=false 表示实例不存在。
func (s *Store) ToggleArmorGirlLock(uid, guid int32) (bool, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, ag := range s.playerArmorGirls[uid] {
		if ag != nil && ag.GUID == guid {
			ag.IsLock = !ag.IsLock
			s.savePlayerLocked(uid)
			return ag.IsLock, true
		}
	}
	return false, false
}
