package skilltext

// t103/a2：`i18nCandidates()` 的**测试注入口**。
//
// 生产语义不变：默认 nil ⇒ 完全按 AGF_I18N_LUA / 真机 5 片 / client_dump 5 片的原有顺序取候选。
// 仅供测试把「多来源同内容分片」这类**原始形态**喂进去（例如 t9 去重用例需要 ≥2 来源才能成立），
// 不改变任何取值、回落或去重口径。
import "sync"

var (
	i18nOverrideMu         sync.RWMutex
	i18nCandidatesOverride []string
)

// SetI18nCandidatesForTest 注入候选路径；传 nil 恢复默认。
func SetI18nCandidatesForTest(paths []string) {
	i18nOverrideMu.Lock()
	if len(paths) > 0 {
		cp := make([]string, len(paths))
		copy(cp, paths)
		i18nCandidatesOverride = cp
	} else {
		i18nCandidatesOverride = nil
	}
	i18nOverrideMu.Unlock()
	resetSharedI18nCacheForTest()
}
