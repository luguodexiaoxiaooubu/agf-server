package storage

import (
	"crypto/md5"
	cryptorand "crypto/rand"
	"encoding/hex"
	"fmt"
	"log"
	"sync"
	"sync/atomic"
	"time"

	"server/model"
)

// Store defines storage operations
type Store struct {
	mu sync.RWMutex

	accounts        map[string]*model.Account // accountID -> Account
	players         map[int32]*model.Player   // uid -> Player
	playerByAccount map[string]int32          // accountID -> uid
	playerByName    map[string]int32          // name -> uid
	tokenToUID      map[string]int32          // token -> uid
	accountTokens   map[string]string         // accountID -> token

	// Login delivery is shared by the HTTP and TCP gateways for this store.
	loginInfoMu     sync.RWMutex
	loginInfoServed map[int32]struct{}
	signPushDay     map[int32]string

	tempSessions          map[string]*model.TempSession // token -> TempSession
	tempSessionsByAccount map[string]*model.TempSession // accountID -> TempSession

	playerArmorGirls map[int32][]*model.ArmorGirl // uid -> []ArmorGirl
	// playerSupportGirls 是**支援战姬库存**（t3）：uid -> 已解锁的支援战姬。
	// 与 playerArmorGirls（普通战姬）是两套独立库存，不可混用：
	// 支援战姬的 id 是 SupportagData_Xls 主键（21000001 等），不是 GUID。
	playerSupportGirls map[int32][]*model.SupportGirl // uid -> []SupportGirl
	playerFormations   map[int32][]*model.Formation   // uid -> []Formation
	// t91 编队族：uid -> 战姬表ID -> 预设序号 -> 预设名（1006 查询/1008 改名；客户端默认 4 档空名，见 TableSkillNameDataManager.AddData）。
	playerAutoSkillNames map[int32]map[int32]map[int32]string
	// playerAutoBattleConfigs 是自动战斗账号级设置（目标策略/必杀限制/技能方案）：uid -> AutoBattleConfig。
	// 2026-11-04 从 data/autobattle_{target,boss_only,skill}.json 迁入 SQLite（domain auto_battle_configs）。
	playerAutoBattleConfigs map[int32]*AutoBattleConfig
	// t99 好友族：uid -> 四表（好友/黑名单/已发申请/待确认）。
	playerFriends   map[int32]*FriendLists
	playerDIYGroups map[int32][]*model.DIYGroup // uid -> []DIYGroup
	// t106 资料族：体力购买计数 / 新手任务领取 / 新手评分领取 / 红点已读。
	powerBuyCounts   map[int32]map[int32]int32 // uid -> powerType -> 已购次数
	claimedExpTasks  map[int32]map[int32]bool  // uid -> taskID -> 已领取
	claimedExpScores map[int32]map[int32]bool  // uid -> expID*1000+milestoneIdx -> 已领取
	redPointReads    map[int32]map[int32]int64 // uid -> redPointID -> 已读时间(秒)

	playerPveStates map[int32]*model.PlayerPveState // uid -> PlayerPveState
	// CmdID 4006 装备强化
	playerEquips map[int32][]*model.PlayerEquip // uid -> 装备实例
	playerStones map[int32]map[int32]int32      // uid -> 强化石 id -> 数量
	// 一键穿戴预设（CmdID 4040/4041/4039）：uid -> 预设id -> 预设。老快照无此键 → nil，冷启动兼容。
	playerEquipPreinstalls map[int32]map[int32]*model.EquipPreinstall
	// 已发放或已载入的最大装备 updateTime（毫秒）。仅允许通过 sync/atomic
	// 读取、CAS 分配和取最大值合并，禁止普通读写。
	lastEquipUpdateTime int64
	// t5：存量装备主属性一次性归一是否已执行（存档载入早于配表初始化，
	// 加载期归一无效，故由 EnsureEquipMainAttrsNormalized 在配表可用后补一次全量修复）。
	equipMainAttrSwept bool
	// equipGrowthSwept 标记「强化等级 → 主属性成长」的存量纠正是否已跑过
	// （EnsureEquipMainAttrGrowthNormalized，与 equipMainAttrSwept 同族）。
	equipGrowthSwept bool
	// SuperCatBall 模块（CmdID 4055/4056/4057/4058）
	playerSuperCatBalls map[int32]map[int32]*model.SuperCatBall // uid -> id -> SuperCatBall
	// 专属武装拥有状态（CmdID 4043 ArmorGirlWeaponPush）。t62：按战姬 GUID 绑定
	// weaponId/levelId/levelUnlockId；默认初始化绝不赠送（nil/空 map 保持空）。
	playerArmorGirlWeapons     map[int32]map[int32]*model.ArmorGirlWeapon // uid -> agGUID -> ArmorGirlWeapon
	nextSuperCatBallID         int32
	lastSuperCatBallUpdateTime int64
	// rankSeedReset 是 Task-Fix-01 一次性迁移标记（持久化）：历史种子值 rank==1
	// 是否已归 0。见 storage/armorgirl_rank.go ArmorGirlRankSeedReset。
	rankSeedReset bool
	// starterLockNormalized 是一次性迁移标记（持久化）：历史 t61 遗留的初始战姬
	// 默认锁（10000001/10000011）是否已清洗。已清洗后不再覆盖玩家主动上锁。
	starterLockNormalized bool
	// CmdID 4001 战姬升级：战姬侧独立计数器（不持久化，启动后按存档内
	// 既有 UpdateTime 播种），避免与装备侧互相干扰。
	lastArmorGirlUpdateTime int64
	battleSessions          map[string]*model.BattleSession // sessionID -> BattleSession
	// lastWonBattle 记录本进程内每次 6021 战斗胜利：uid -> sectionID -> battleID。
	// 供 2003 SettleAccounts 的 premature-win 守卫使用（内存态，重启即失；
	// 无记录时守卫放行，只在「有证据表明链未打满」时拒绝）。
	lastWonBattle map[int32]map[int32]int32
	// gvgBattleResults 是 6019 收口写、230030（HTTP）读的本场 GVG 结果。
	// 只存进程内单槽（uid -> result），结算即消费；重启后退化为保守失败口径。
	gvgBattleResults map[int32]*model.GvgBattleResult
	// battleTelemetry 是一次进图的服务端战斗遥测（uid -> 遥测）。
	//
	// 用途：2003 结算判定 SectionstarData_Xls 里 type=2/3/4 的星条件
	// （未损失战姬 / 带 N 名某职业 / 带 N 名某核心）。这些事实只存在于
	// network 层（编队快照 + 引擎 IsDead），必须由 6001/6021 主动写入；
	// 不持久化（换进程即丢，判定随之退回「不达成」的保守口径）。
	battleTelemetry map[int32]*model.BattleTelemetry
	// ---- t24 P0 协议批（p0_store.go）----
	// 道具背包/任务进度/邮件/图鉴四张表。都按 uid 分桶，读写在 p0_store.go
	// 内统一走持锁版本；快照缺字段时为零值，冷启动向后兼容。
	playerItems        map[int32]map[int32]*model.PlayerItem          // uid -> itemID -> 道具
	playerTasks        map[int32]map[int32]*model.PlayerTaskProgress  // uid -> taskID -> 进度
	playerMails        map[int32][]*model.PlayerMail                  // uid -> 邮件列表（按 ID 升序）
	playerHandbook     map[int32]map[int32]*model.PlayerHandbookGroup // uid -> handbookID -> 解锁记录
	lastItemUpdateTime int64                                          // 道具 updateTime 严格递增计数器
	// GM 邮件全局实例号。它不是持久水位：进程内单调递增，首次使用时扫描
	// 现存全部邮件并以 Unix 秒为下界，避免删除邮件后立刻复用旧实例号。
	nextGMMailID int32
	// GM 变更串行化与进程内请求回执。回执只在同一 Store 生命周期内生效；
	// 跨重启的请求去重不在本任务授权范围内（需独立持久化域）。
	gmMu              sync.Mutex
	gmReceipts        map[string]gmReceipt
	gmRewardRevisions map[int32]uint64
	gmRewardUnlocks   map[int32]gmRewardUnlockState
	gmRewardItemIDs   map[int32]map[int32]struct{}
	gmFurnitureRev    map[int32]uint64
	// ---- t51 商店流（store_purchase.go）----
	// 购买次数与刷新次数都必须持久化：客户端 buyNum 只用于显示，
	// 限购的权威判定在服务端（3002 的 Goods.Times）。
	playerPurchases map[int32]map[int32]map[int32]int32 // uid -> storeID -> goodsID -> 累计购买次数
	storeRefreshes  map[int32]map[int32]int32           // uid -> storeID -> 3003 刷新次数
	// ---- t80 抽卡族（7001-7011）----
	// 池状态服务端权威：uid -> poolID -> 状态。老快照无键即零值播种（客户端默认）。
	playerGacha map[int32]map[int32]*GachaPoolState
	// ---- t98 聊天域（chat_history.go）----
	// 世界聊天历史：worldChannel -> 最近 ChatHistoryCap 条（旧→新）。
	// 持久化，重登后按频道回放（5007 合批推送）。
	chatHistory map[int32][]*model.ChatLogEntry
	// ---- t101 家园族（home_store.go）----
	// 14001-14021 的家园全量状态：uid -> HomeState（对应 HOMEINFO 四子块）。
	// 持久化；老快照无键 → 空 map，首次 14007 时按配表惰性播种。
	homeStates map[int32]*HomeState
	// ---- t5 签到族（sign_store.go）----
	// 12000 Sign 的领取记录：uid -> (signID*100+day) -> 记录。
	// 持久化；老快照无键 → 空 map，表现为「全部未签」。
	playerSigns map[int32]map[int32]*model.PlayerSignRecord
	// ---- t13 声望族（prestige_store.go）----
	// 8001 TaskListPush 的 RENOWN 真源：uid -> itemID(1013..1017) -> 累计值与等级。
	// 持久化；老快照无此键 → 空 map，首次 8001 时按 PrestigeData_Xls 惰性播种全 1 级。
	playerPrestiges map[int32]map[int32]*model.PlayerPrestige
	// ---- t74 通行证域（pass_store.go）----
	// 15000s 旧通行证 + 310000s 新版通行证共用：只存「已购买」与
	// 「等级奖励领取位图」；经验余额是经验道具（group.coinId=1029）的背包事实。
	// 持久化；老快照无此键 → 空 map（表现为未购买/未领取）。
	passStates map[int32]*PassState
	// ---- t4 活动扩展域（activity_ext_store.go）：M20 解谜 / M23 回归累充累消 /
	// M24 全服Boss·角色专属任务·奖励树 ----
	// 这些系统服务端无专属配表，能保存的权威事实只有玩家动作结果：
	// (kind,id) -> int32 小整数表。持久化；老快照无此键 → 空 map（全部未置位）。
	activityExtClaims map[int32]*ActivityExtClaims
	// ---- t3 M08 九宫格任务（nine_task_store.go）----
	// 只存「已领任务」与「每库已领组数」；任务进度由 taskCounters 反算，不重复存。
	// 持久化；老快照无此键 → 空 map，表现为「全部未领、停在第一组」。
	nineTaskStates map[int32]*NineTaskState
	// ---- t3 M08 PVP 活动任务（activity_pvp_store.go）----
	// 只存「今日已领 taskID」；进度由 taskCounters 反算，自然日切换即整体作废。
	activityPvpStates map[int32]*ActivityPvpState
	// ---- M04 图鉴社交族（ag_social_store.go）----
	// uid -> 评论/点赞/图鉴展示位。持久化；老快照无此键 → 空 map。
	agSocialStates map[int32]*AgSocialState
	// ---- M03 商店族扩展（mall_ext_store.go）----
	// uid -> 槽位绑定/多日礼包天数/月卡/推送礼包。持久化；老快照无此键 → 空 map。
	mallExtStates map[int32]*MallExtState
	// ---- t29 任务事件计数器（task_progress.go）----
	// uid -> counterKey -> 累计次数。任务进度由它按 funType 重算（不是累加），
	// 因此它是任务系统的**唯一权威事实源**：业务提交点只负责累加这里，
	// 任务进度永远由 recomputeTaskProgressLocked 反推，重复重算幂等。
	// 持久化；老快照无此键 → 空 map，登录时由 observeTaskCountersLocked
	// 从存量事实（战姬数/章节通关数）补齐历史。
	taskCounters map[int32]taskCounterSet
	// ---- t5 公会域（guild_store.go）：M17 公会 / M18 公会Boss / M22 公会战 ----
	// 公会记录按 guildID 全局共享（跨账号），playerGuild 是 uid -> guildID 索引。
	// 两者都持久化（SQLite 域 "guilds" / "player_guild"，只进全局库不进分片）；
	// 老快照无此键 → 空 map，表现为「全部未入会」。
	guilds      map[int32]*model.GuildRecord
	playerGuild map[int32]int32
	nextGuildID int32
	// t6 踢人冷却：uid -> 冷却截止 Unix 秒（被踢/退会/解散后在冷却期内
	// 不能创建或加入任何公会；客户端文案见 i18n guild_reconfirm_kick）。
	// 持久化（快照 guild_join_cds）；老快照无此键 → 空 map，等价无冷却。
	guildJoinCd map[int32]int64
	// 6034 TeamRecommend 真实通关推荐编队（sectionID -> 最近最多 10 名不同玩家的真实通关阵容）。
	// 全局共享域（随全局库持久化，不进玩家分片）；老快照无此键 → 空 map。
	sectionRecommendTeams map[int32][]*model.RecommendTeamRecord

	nextUID   int32
	nextAGUID int32
	// nextTempUID 分配未创角账号的占位 uid（900000001+）。
	// 与 nextUID 完全分离：新号登录既不会消耗掉一个正式 uid，也绝不撞号。
	nextTempUID int32

	saveTimer   *time.Timer
	savePending bool
	// pendingSavePath 是已 arm 的防抖定时器「注定要写」的目标路径。
	// 必须在 arm 时定格：flush 触发时不能再读全局路径，否则窗口期内路径
	// 被其它 Store/测试改掉就会把本 Store 的快照写进别人的文件。
	pendingSavePath string
	shutdown        bool
	// flushMu 串行化并排空 debounce flush；WaitPendingSnapshot 在停止后据此等待收尾。
	flushMu sync.Mutex
	// flushGen 受 s.mu 保护；停止/取消时递增，用来让已触发的旧回调失效。
	flushGen uint64
	// saveMu serializes concurrent Save callers (debounce flush vs shutdown
	// Save share one tmp path; without this two writers corrupt the file).
	saveMu sync.Mutex

	// Wave 3B: dirtyUIDs / globalDirty 增量落盘跟踪（受 s.mu 保护）。
	// 2 秒防抖刷盘仅对脏分片构建局部深拷贝快照并写入对应 <uid>.db；
	// 未调用标脏的旧路径走 saveLocked() 时自动置 allShardsDirty=true 回落全量，绝不漏存。
	dirtyUIDs      map[int32]struct{}
	globalDirty    bool
	allShardsDirty bool

	// Wave 2C: 本进程内最新达成 TaskStateCanGet(1) 的任务 ID 队列（uid -> taskID -> struct{}），
	// 受 s.mu 保护，供网络层 ConsumeNewlyFinishedTaskIDs 消费并推送 8006。
	newlyFinishedTasks map[int32]map[int32]struct{}

	// W4-3: 公会周常任务进度/状态变更待推队列（uid -> taskID -> 最新状态副本），
	// 受 s.mu 保护，供 HTTP/TCP 网关 ConsumeChangedGuildTasks 消费并推 17028 → 17035；
	// pendingGuildTaskCount 作无锁零分配快速判空。
	pendingGuildTaskUpdates map[int32]map[int32]*model.GuildTaskState
	pendingGuildTaskCount   atomic.Int32

	// Per-UID striped locks shared by HTTP and TCP gateways at the outermost layer
	// (strictly before Store.mu, saveMu, and engine locks).
	uidLocks [256]sync.Mutex

	// playerWriteEpoch tracks per-uid mutations under s.mu so staged atomic commits
	// can release s.mu during SQLite disk I/O and detect concurrent per-uid writes.
	playerWriteEpoch map[int32]uint64

	// O(1) reverse index cache for per-UID shard assembly (uidIndexMu strictly nested
	// inside Store.mu; invalidated atomically via uidIndexDirty on global index mutations).
	uidIndexDirty   atomic.Bool
	uidIndexMu      sync.RWMutex
	uidIndexReady   bool
	uidIndexAcctLen int
	uidIndexNameLen int
	uidIndexTokLen  int
	uidToAccounts   map[int32][]string
	uidToNames      map[int32][]string
	uidToTokens     map[int32][]string
}

// LockUID acquires the per-uid striped mutex shared across gateways and returns its unlock closure.
// Must never be called while holding s.mu or saveMu.
func (s *Store) LockUID(uid int32) func() {
	if s == nil || uid <= 0 {
		return func() {}
	}
	mu := &s.uidLocks[uint32(uid)&255]
	mu.Lock()
	return mu.Unlock
}

var (
	globalStore *Store
	once        sync.Once
)

// GetStore returns the singleton in-memory store
func GetStore() *Store {
	once.Do(func() {
		globalStore = NewStore()
		// Restore persisted accounts first; only seed the test player on fresh start.
		if err := globalStore.Load(); err != nil {
			log.Printf("[STORE] snapshot load failed (starting fresh): %v", err)
		}
		if len(globalStore.accounts) == 0 {
			globalStore.CreatePlayer("existing_test_player", "老指挥官妮欧", 17000001, "test")
		}
	})
	return globalStore
}

// tokenSeq 保证同一 tick 内连续调用也不会产生相同 token（Windows 计时器
// 粒度粗，UnixNano 在同一 tick 内不变；纯 nano 种子会让 temp token 与创角后
// 的正式 token 撞车，导致 TCP 把正式 token 误判进 Temp 判型分支 battle(2)）。
var tokenSeq uint64

// GenerateToken generates a session token
func GenerateToken(accountID string) string {
	seq := atomic.AddUint64(&tokenSeq, 1)
	var rnd [8]byte
	_, _ = cryptorand.Read(rnd[:])
	raw := fmt.Sprintf("%s_%d_%d_%x_ag_token", accountID, time.Now().UnixNano(), seq, rnd)
	hash := md5.Sum([]byte(raw))
	return hex.EncodeToString(hash[:])
}

// ---------------------------------------------------------------------------
// 原子水位读写与发号辅助方法（消除与 2s 快照并发读写时的 -race）
// ---------------------------------------------------------------------------

func (s *Store) loadNextUID() int32 {
	return atomic.LoadInt32(&s.nextUID)
}

func (s *Store) storeNextUID(v int32) {
	atomic.StoreInt32(&s.nextUID, v)
}

func (s *Store) allocUID() int32 {
	for {
		cur := atomic.LoadInt32(&s.nextUID)
		if cur <= 0 {
			if atomic.CompareAndSwapInt32(&s.nextUID, cur, 100002) {
				return 100001
			}
			continue
		}
		if atomic.CompareAndSwapInt32(&s.nextUID, cur, cur+1) {
			return cur
		}
	}
}

func (s *Store) loadNextAGUID() int32 {
	return atomic.LoadInt32(&s.nextAGUID)
}

func (s *Store) storeNextAGUID(v int32) {
	atomic.StoreInt32(&s.nextAGUID, v)
}

func (s *Store) allocAGUID() int32 {
	for {
		cur := atomic.LoadInt32(&s.nextAGUID)
		if cur <= 0 {
			if atomic.CompareAndSwapInt32(&s.nextAGUID, cur, 2) {
				return 1
			}
			continue
		}
		if atomic.CompareAndSwapInt32(&s.nextAGUID, cur, cur+1) {
			return cur
		}
	}
}

func (s *Store) loadNextTempUID() int32 {
	return atomic.LoadInt32(&s.nextTempUID)
}

func (s *Store) storeNextTempUID(v int32) {
	atomic.StoreInt32(&s.nextTempUID, v)
}

func (s *Store) allocTempUID() int32 {
	for {
		cur := atomic.LoadInt32(&s.nextTempUID)
		if cur < 900000001 {
			if atomic.CompareAndSwapInt32(&s.nextTempUID, cur, 900000002) {
				return 900000001
			}
			continue
		}
		if atomic.CompareAndSwapInt32(&s.nextTempUID, cur, cur+1) {
			return cur
		}
	}
}

func (s *Store) loadNextSuperCatBallID() int32 {
	return atomic.LoadInt32(&s.nextSuperCatBallID)
}

func (s *Store) storeNextSuperCatBallID(v int32) {
	atomic.StoreInt32(&s.nextSuperCatBallID, v)
}

func (s *Store) allocSuperCatBallID() int32 {
	for {
		cur := atomic.LoadInt32(&s.nextSuperCatBallID)
		if cur <= 0 {
			if atomic.CompareAndSwapInt32(&s.nextSuperCatBallID, cur, 2) {
				return 1
			}
			continue
		}
		if atomic.CompareAndSwapInt32(&s.nextSuperCatBallID, cur, cur+1) {
			return cur
		}
	}
}

func (s *Store) raiseNextSuperCatBallID(minNext int32) {
	for {
		cur := atomic.LoadInt32(&s.nextSuperCatBallID)
		if minNext <= cur {
			return
		}
		if atomic.CompareAndSwapInt32(&s.nextSuperCatBallID, cur, minNext) {
			return
		}
	}
}

func (s *Store) loadNextGuildID() int32 {
	return atomic.LoadInt32(&s.nextGuildID)
}

func (s *Store) storeNextGuildID(v int32) {
	atomic.StoreInt32(&s.nextGuildID, v)
}
