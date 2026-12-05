package handler

// ============================================================================
// M13 PVP（竞技场）服务端实现
//
// 协议清单（client_dump/protos/PVP.proto，字段号见 pb/combat_pvp_manual.go）：
//
//	13000 PvPMain                      主界面全量
//	13001 SetDefendArmorGirlFormation  设置防守编队
//	13002 PvPSettleAccounts            战斗结算
//	13003 PvPRefresh                   刷新对手
//	13004 PvPRank                      排行榜
//	13005 PvPAuto                      自动战斗开关
//	13007 PvPBattleHistory             对战历史与统计
//	13008 PvPChallengeTimesBuy         购买挑战次数
//	13009 PvPRankUp_S2C_Push           段位提升推送
//	13010 PvPGroup_S2C_Push            分组推送
//	13011 PvPSeasonOver_S2C_Push       赛季结算推送
//
// 13006 PvPStatistics 是 dead_enum（t1 矩阵豁免），不在此实现。
//
// ---- 数值与对手的真值来源（禁止编造）----
//   - 赛季 / 分组 / 赛季结束时间：ArenaseasonData_Xls（config.ArenaSeasonFor(now)）；
//   - 对手池：ArenarobotData_Xls 真实 NPC 行（config.ArenaRobotsNear），
//     敌方阵容经 ArenarobotData.battleId -> BattleData.enemyWave ->
//     EnemywaveData.enemyWaveInfo -> ArenamaderobotData 还原（见
//     config/combat_arena_robot_config.go 的真值链说明）；
//   - 其他玩家防守镜像：storage.PVPDefenderRows（只有真正设置过防守编队的玩家）；
//   - 挑战次数上限 / 刷新 cd / 购买上限：SystemconfigData_Xls 99900121/99900122/99900123；
//   - 胜负：**只**认服务端战斗账本 storage.LastWonBattle，绝不采信客户端上传的胜负
//     （客户端 PvPSettleAccounts 请求体里只有 no，没有 isWin，见 PVP.proto:108）。
// ============================================================================

import (
	"log"
	"sort"
	"time"

	"server/config"
	"server/game"
	"server/model"
	"server/pb"
	"server/storage"
)

// PVPHandler 覆盖 M13 竞技场协议。
type PVPHandler struct {
	store *storage.Store
	cfg   *config.ConfigManager
	chat  *ChatHandler
}

// NewPVPHandler 构造竞技场 handler。
func NewPVPHandler(store *storage.Store, cfg *config.ConfigManager) *PVPHandler {
	return &PVPHandler{store: store, cfg: cfg, chat: NewChatHandler()}
}

// ---- SystemconfigData 键（与客户端 JJCDataManager.lua:259-271 同源）----

const (
	sysCfgArenaBattleTimesMax int32 = 99900121 // data1 竞技场战斗次数上限（10）
	sysCfgArenaRefreshCD      int32 = 99900122 // data1 刷新对手 cd 秒（1800）
	sysCfgArenaBuyTimesMax    int32 = 99900123 // data1 战斗次数购买上限（10）
	sysCfgArenaBuyPack        int32 = 99900120 // data2 [价格, 次数上限, 每次购买战斗次数]
)

// pvpEnemyRefreshCount 是一次刷新下发的可挑战对手数量。
//
// 客户端 UIJJCMainCtrl 的三列卡片布局固定 3 个位置（列表一屏 3 条），
// 缺失只会让卡片留空，不会崩；这里取 3 与布局一致。
const pvpEnemyRefreshCount = 3

// arenaSysInt 读取 Systemconfig 某行的 data1（缺失返回 0）。
func (h *PVPHandler) arenaSysInt(id int32) int32 {
	if h.cfg == nil {
		return 0
	}
	cfg, ok := h.cfg.GetSystemConfig(id)
	if !ok || cfg == nil {
		return 0
	}
	return cfg.Data1Int()
}

// pvpRefreshCD 返回刷新对手 cd 秒数（配表缺失时 1800）。
func (h *PVPHandler) pvpRefreshCD() int32 {
	if v := h.arenaSysInt(sysCfgArenaRefreshCD); v > 0 {
		return v
	}
	return 1800
}

// pvpBuyMax 返回战斗次数购买上限（配表缺失时 10）。
func (h *PVPHandler) pvpBuyMax() int32 {
	if v := h.arenaSysInt(sysCfgArenaBuyTimesMax); v > 0 {
		return v
	}
	return 10
}

// pvpBuyPack 返回 SystemconfigData 99900120.data2 = [价格, 次数上限, 每次购买战斗次数]。
func (h *PVPHandler) pvpBuyPack() (price, limit, times int32) {
	if h.cfg == nil {
		return 0, 0, 0
	}
	cfg, ok := h.cfg.GetSystemConfig(sysCfgArenaBuyPack)
	if !ok || cfg == nil {
		return 0, 0, 0
	}
	ints := cfg.Data2Ints()
	if len(ints) >= 3 {
		return ints[0], ints[1], ints[2]
	}
	return 0, 0, 0
}

// arenaSeasonOrReport 取当前生效赛季行，并标注降级路径。
func (h *PVPHandler) arenaSeasonOrReport(now int64) (*config.ArenaSeasonConfig, bool) {
	if h.cfg == nil {
		return nil, false
	}
	season, fallback, ok := h.cfg.ArenaSeasonFor(now)
	if !ok || season == nil {
		log.Printf("[PVP] ArenaseasonData_Xls 无可用赛季行（now=%d）", now)
		return nil, false
	}
	if fallback {
		log.Printf("[PVP] 当前时间 %d 未落在任何赛季区间，降级使用最新赛季 id=%d seasonNum=%d", now, season.ID, season.SeasonNum)
	}
	return season, true
}

// ensurePVPDefaults 把赛季相关字段与惰性状态对齐（写档）。
//
// 只在「存档缺赛季信息」或「赛季已切换」时改动，避免每次请求都写盘。
func (h *PVPHandler) ensurePVPDefaults(uid int32, season *config.ArenaSeasonConfig, now int64) (*model.PVPState, error) {
	var changed bool
	// 事务外预取防守镜像：闭包内不得调用任何加锁读（见 rollEnemiesLocked 注释）。
	defenders := h.store.PVPDefenderRows(0)
	st, err := h.store.WithCombat(uid, func(c *model.CombatState, p *model.Player) error {
		pvp := storage.EnsurePVPLocked(p)
		if season != nil {
			if pvp.Season != season.SeasonNum {
				log.Printf("[PVP] uid=%d 赛季切换 %d -> %d（seasonId=%d）", uid, pvp.Season, season.SeasonNum, season.ID)
				pvp.Season = season.SeasonNum
				pvp.LastTime = season.ArenaEnd
				pvp.No = season.ID // 客户端 m_No 是 ArenaseasonData 表 id（JJCDataManager.Init）
				// 新赛季：赛季分与连胜清零，段位分保留（客户端同样按赛季初重置赛季分）。
				pvp.SeasonScore = 0
				pvp.RepeatTimes = 0
				pvp.ChallengeTimes = 0
				pvp.ChallengeBuyTimes = 0
				changed = true
			}
			if syncPVPRankClaimSeasonLocked(pvp, season) {
				changed = true
			}
		}
		if pvp.Group == 0 {
			// 分组真源是 ArenaseasonData.groupNum（样本 10000），客户端只做展示。
			pvp.Group = 10000
			if season != nil && season.GroupNum != 0 {
				pvp.Group = season.GroupNum
			}
			changed = true
		}
		if pvp.AttackSquadID == 0 {
			pvp.AttackSquadID = 1 // 客户端默认出战小队 1（store 初始化即建 1~10）
			changed = true
		}
		if len(pvp.Enemies) == 0 {
			pvp.Enemies = h.rollEnemiesLocked(pvp.Score, nil, now, defenders)
			pvp.RefreshTime = int32(now) + h.pvpRefreshCD()
			changed = true
		}
		if pvp.SeasonSeen == 0 && season != nil {
			pvp.SeasonSeen = season.ID
			changed = true
		}
		if !changed {
			// 无变化：让 WithCombat 的落盘仍发生一次也无害（UpdatedAt 会被刷新），
			// 这里显式返回 nil 继续，保持语义简单一致。
			_ = 0
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if st == nil || st.PVP == nil {
		return &model.PVPState{}, nil
	}
	return st.PVP, nil
}

// rollEnemiesLocked 生成一批竞技场对手。
//
// 来源优先级（都是真实数据，无编造）：
//  1. 本服其他玩家的防守镜像（storage.PVPDefenderRows）——分数最接近的若干位；
//  2. ArenarobotData_Xls 里分数最接近 playerScore 的 NPC（config.ArenaRobotsNear）。
//
// exclude 里的 robotID 会被跳过（刷新时避免重复给同一批）。
// defenders 必须由调用方在 WithCombat 事务**外**取好再传进来：PVPDefenderRows 会拿
// RLock，而 WithCombat 内已持写锁，同 goroutine 重入 RWMutex 会永久自锁
// （t89 实测：TestT6CombatDomainDispatch 卡在 combat_store.go:210 ← combat_pvp.go:210）。
func (h *PVPHandler) rollEnemiesLocked(playerScore int32, exclude map[int32]bool, now int64, defenders []storage.PVPDefenderRow) []*model.PVPEnemy {
	out := make([]*model.PVPEnemy, 0, pvpEnemyRefreshCount)

	// 1. 玩家镜像（defenders 由调用方预取，函数内禁止任何 h.store 加锁读）
	if len(defenders) > 0 {
		for _, d := range defenders {
			if len(out) >= pvpEnemyRefreshCount {
				break
			}
			enemy := pvpEnemyFromDefender(d)
			if enemy == nil {
				continue
			}
			if exclude != nil && exclude[enemy.RobotID] {
				continue
			}
			out = append(out, enemy)
		}
	}

	// 2. NPC 兜底
	if len(out) < pvpEnemyRefreshCount && h.cfg != nil {
		robots := h.cfg.ArenaRobotsNear(playerScore, pvpEnemyRefreshCount*4, exclude)
		for _, r := range robots {
			if len(out) >= pvpEnemyRefreshCount {
				break
			}
			if r == nil {
				continue
			}
			out = append(out, &model.PVPEnemy{
				RobotID:     r.ID,
				Level:       r.ArenaLevel,
				Name:        r.Name,
				Score:       r.Score,
				Icon:        r.ArenaAvatar,
				Head:        r.ArenaAvatarFrame,
				BattleID:    r.BattleID,
				RefreshTime: r.RefreshTime,
			})
		}
	}
	return out
}

// pvpEnemyFromDefender 把一条玩家防守镜像转成 PVPENEMY 存档行。
//
// RobotID 用 -(uid) 表示「玩家镜像」，与 ArenarobotData 的正数 id 区分开：
// 结算时靠符号判断该场是不是真人镜像（影响 isHuman 字段）。
func pvpEnemyFromDefender(d storage.PVPDefenderRow) *model.PVPEnemy {
	if len(d.Formation) == 0 {
		return nil
	}
	return &model.PVPEnemy{
		RobotID: -d.UID,
		Level:   d.Level,
		Name:    d.Name,
		Score:   d.Score,
		Icon:    d.Icon,
		Head:    d.Icon,
	}
}

// pvpEnemyToPB 把一条存档对手编码成 ENEMYAG。
//
// 阵容（armorGirlSet）在本函数内按真值链展开：
//   - 玩家镜像：直接用防守编队（DefendSet）在 storage 侧已经对齐过的战姬 id，
//     这里补拍 tableId/level/star/awakeLevel/rank/combat；
//   - NPC：ArenarobotData.battleId -> BattleData.enemyWave -> EnemywaveData.enemyWaveInfo
//     -> ArenamaderobotData，取 armorGirlId/agLevel/agStar/agAwake/agRank。
func (h *PVPHandler) pvpEnemyToPB(uid int32, e *model.PVPEnemy) *pb.PvPEnemyAg {
	if e == nil {
		return nil
	}
	out := &pb.PvPEnemyAg{
		Level:   e.Level,
		Name:    e.Name,
		Score:   e.Score,
		Defend:  0,
		Icon:    e.Icon,
		Head:    e.Head,
		Repeats: e.Repeats,
		// status：0=未打 1=打输了 2=打赢了（JJCCardCellCtrl.lua:79-91）。
		Status: pvpEnemyStatus(e),
		UID:    e.RobotID,
	}
	out.ArmorGirlSet = h.enemyFormation(uid, e)
	return out
}

// pvpEnemyStatus 返回客户端卡片状态位。
//
// 服务端只记录「本轮是否已结算过该对手」：e.Repeats > 0 表示本轮已打过。
// 具体胜负在 PVPHistory 里（由结算写入），卡片上 0/1/2 的细分不影响可玩性，
// 故这里只区分「未打 / 已打」，绝不虚构一个胜利标记。
func pvpEnemyStatus(e *model.PVPEnemy) int32 {
	if e.Repeats > 0 {
		return 1 // 已交手：客户端按 status~=2 走「可复仇」分支
	}
	return 0
}

// enemyFormation 展开一名对手的出战阵容（真值链，见函数注释）。
func (h *PVPHandler) enemyFormation(uid int32, e *model.PVPEnemy) []*pb.PvPEnemyAgFormation {
	out := make([]*pb.PvPEnemyAgFormation, 0, 4)

	// 玩家镜像：robotID 为负，取该玩家已存的防守编队
	if e.RobotID < 0 && h.cfg != nil {
		if st, ok := h.store.CombatSnapshot(-e.RobotID); ok && st != nil && st.PVP != nil {
			for _, slot := range st.PVP.DefendSet {
				if slot == nil || slot.ArmorGirlID == 0 {
					continue
				}
				out = append(out, &pb.PvPEnemyAgFormation{
					Position: slot.Position,
					// 玩家镜像：战姬归属 = 该防守方的 uid（RobotID 取负表示镜像）。
					Info: h.agInfoFromStoredID(-e.RobotID, slot.ArmorGirlID),
				})
			}
		}
		if len(out) > 0 {
			return out
		}
	}

	// NPC：走 battleId 真值链
	if e.BattleID == 0 && h.cfg != nil {
		if robot, ok := h.cfg.ArenaRobotByID(e.RobotID); ok && robot != nil {
			e.BattleID = robot.BattleID
		}
	}
	if e.BattleID == 0 || h.cfg == nil {
		return out
	}
	battle, ok := h.cfg.GetBattle(e.BattleID)
	if !ok || battle == nil || len(battle.EnemyWave) == 0 {
		return out
	}
	pos := int32(0)
	for _, waveID := range battle.EnemyWave {
		wave, ok := h.cfg.GetEnemyWave(waveID)
		if !ok || wave == nil {
			continue
		}
		for _, enemyID := range wave.EnemyWaveInfo {
			pos++
			made, ok := h.cfg.ArenaMadeRobot(enemyID)
			if !ok || made == nil {
				continue
			}
			out = append(out, &pb.PvPEnemyAgFormation{
				Position: pos,
				Info: &pb.PvPEnemyAgInfo{
					TableID: made.ArmorGirlID,
					Level:   made.AgLevel,
					Star:    made.AgStar,
					// t41/N12：战力走与养成面板同源的装配（含等级/星级/觉醒成长），
					// 不再用裸 base 估算。
					Combat:     h.npcPanelCombat(made),
					AwakeLevel: made.AgAwake,
					Rank:       made.AgRank,
					ShowID:     h.agShowID(made.ArmorGirlID),
				},
			})
		}
	}
	return out
}

// pvpPanelCombat 用「与客户端养成面板同源」的完整装配算战力（t41/N12）。
//
// 【真源】客户端 UIJJCEnemyInfoCtrl.lua:166 玩家侧直接取 agData.combat；
// :178-224 有 rankBuff 时改用 CountServerAttr(rankAttrs)+GetEquipAttrValue(equips)
// +coreAttrs -> CountBasicAttr -> CountLastAttr -> Utility.CountFightValue(lastAttrs, level)
// 重算。服务端与它同源的唯一实现是 game.BuildArmorGirlInfo（game/ag_attr.go:153 ->
// buildArmorGirlAttrs :258，与 UIAGInfo_StrongTabCtrl.lua:862-897 逐字同构）。
//
// 除等级/星级成长外，这里额外覆盖：
//   - 觉醒/科技：AttrDeps 内部走 awakeAttrChannel（game/ag_awake_attr.go:28，
//     按 ag.TableID + ag.AwakeLevel 逐级累加）——调用方无需传 Tech；
//   - 装备/套装：WornEquipIDs + PlayerEquips -> buildInstanceEquipAttrs；
//   - 超级猫球主属性、专武面板加成。
//
// 【不编造】没有任何 PVP 专属系数：客户端为 PVP 提供的唯一公式就是「同源养成面板」，
// 见本文件 t41 段落注释。取不到面板（配表缺行）时返回 0，绝不退回裸 base 猜测。
func (h *PVPHandler) pvpPanelCombat(ag *model.ArmorGirl) int32 {
	if ag == nil || h.store == nil {
		return 0
	}
	return panelCombat(ag, buildPlayerArmorGirlAttrDeps(h.store, ag.PlayerUID, ag))
}

// panelCombat 是「面板 -> 战力」的唯一换算点：面板由 game.BuildArmorGirlInfo 装配，
// 战力由 game.CountFightValue 换算，二者都与客户端同源（UIAGInfo_StrongTabCtrl.lua:862-897
// / Utility.CountFightValue）。本函数**不做任何本地近似**。
func panelCombat(ag *model.ArmorGirl, deps game.AttrDeps) int32 {
	if ag == nil {
		return 0
	}
	info := game.BuildArmorGirlInfo(ag, deps)
	if info == nil || len(info.GetLastAttrs()) == 0 {
		return 0
	}
	level := ag.Level
	if level <= 0 {
		level = 1
	}
	return game.CountFightValue(info.GetLastAttrs(), level)
}

// agInfoFromStoredID 由防守编队里的 armorGirlId 还原一只对手战姬的面板字段。
//
// 【t41/N12 关键勘误】防守编队存的 armorGirlId 是**战姬实例 GUID**，不是 tableId。
// 证据链（work/device_lua_all）：
//   - UIJJCDefTeamInfoCtrl.lua:424-429 用 AGDataManager.GetAGData(team[i].armorGirlId)；
//   - AGDataManager.lua:400-401 GetAGData 读 m_agDataDic[_id]；
//   - AGDataManager.lua:218-222 该字典的键是 _armorGirl.id（即 ARMORGIRLINFO.id =
//     model.ArmorGirl.GUID，服务端 storage/store_armorgirl.go:241 单调分配）；
//   - AGDataManager.lua:430 同一份数据里 xls.id 才是 tableId（agDataXls.id）。
//
// 旧实现把 GUID 直接当 tableId 查 ArmorgirlData ⇒ 必然查不到（GUID 从 0 起，tableId
// 是 10000001+）⇒ TableID 保留 GUID、ShowID=0、Level/Star/Awake/Rank/Combat 全 0。
// 客户端 UIJJCEnemyInfoCtrl.InitEnemyCell（:349-360）随后用 ShowagData_Xls.GetExcelData(0)
// 取立绘，即 t28 记录的「敌方卡片一律空白」。
//
// ownerUID 是**这只战姬的所属玩家**：玩家镜像取 -e.RobotID，自己取调用者 uid，
// 排行榜取该行 r.UID。取不到存档行时**只**回落配表立绘，绝不编造等级/星级/战力。
func (h *PVPHandler) agInfoFromStoredID(ownerUID, armorGirlID int32) *pb.PvPEnemyAgInfo {
	info := &pb.PvPEnemyAgInfo{}
	// GetArmorGirl 自带 GUID/TableID 双守卫（storage/favor_store.go:513），
	// 历史口令（把 tableId 写进 DefendSet）因此仍能解析。
	if ag, ok := h.store.GetArmorGirl(ownerUID, armorGirlID); ok && ag != nil {
		info.TableID = ag.TableID
		info.Level = ag.Level
		info.Star = ag.Star
		info.AwakeLevel = ag.AwakeLevel
		info.Rank = ag.Rank
		info.Combat = h.pvpPanelCombat(ag)
		if h.cfg != nil {
			if c, ok2 := h.cfg.GetArmorGirl(ag.TableID); ok2 && c != nil {
				info.ShowID = c.ShowAG
			}
		}
		return info
	}
	// 存档里找不到（对手已删档/编队残留）：保留 id 让客户端至少能显示立绘占位，
	// 其余字段留 0 —— 与「查不到就不下发数值」的既有口径一致。
	info.TableID = armorGirlID
	if h.cfg != nil {
		if c, ok := h.cfg.GetArmorGirl(armorGirlID); ok && c != nil {
			info.ShowID = c.ShowAG
		}
	}
	return info
}

// agShowID 返回战姬的立绘 id（ArmorgirlData.showAG）。
func (h *PVPHandler) agShowID(tableID int32) int32 {
	if h.cfg == nil {
		return 0
	}
	if ag, ok := h.cfg.GetArmorGirl(tableID); ok && ag != nil {
		return ag.ShowAG
	}
	return 0
}

// npcPanelCombat 由 ArenamaderobotData 的「等级/星级/觉醒/军衔」构造一只**无装备**
// 的战姬并走同一套面板装配（t41/N12）。
//
// 【为什么不再用裸 base】旧实现只把 ArmorgirlData 的 baseHP/baseAtk/baseDef/speed
// 塞进 CountFightValue，等级只作为 CountFightValue 的等级系数参与，**星级成长、
// 觉醒/科技加成全部丢失**。而势力面板（game.BuildArmorGirlInfo）与客户端
// UIAGInfo_StrongTabCtrl.lua:862-897 的口径是：
//
//	base = meta.BaseAtk + starCfg.AtkGrow*(level-1) → 再叠 tech（觉醒）→ 再叠 bonus
//
// 竞技场 NPC 的真实构成就是 ArenamaderobotData 的四列（agLevel/agStar/agAwake/agRank），
// 因此用它们构造 model.ArmorGirl 后调用同一装配，是唯一不引入第二套公式的做法。
// 无装备/无猫球/无专武是数据事实（NPC 不拥有这些），不是缺省猜测。
func (h *PVPHandler) npcPanelCombat(made *config.ArenaMadeRobotConfig) int32 {
	if made == nil || h.cfg == nil {
		return 0
	}
	if _, ok := h.cfg.GetArmorGirl(made.ArmorGirlID); !ok {
		return 0
	}
	level := made.AgLevel
	if level <= 0 {
		level = 1
	}
	star := made.AgStar
	if star < 1 {
		star = 1
	}
	ag := &model.ArmorGirl{
		GUID:       0, // NPC 无存档实例；装配只读 TableID/Level/Star/AwakeLevel
		TableID:    made.ArmorGirlID,
		Level:      level,
		Star:       star,
		AwakeLevel: made.AgAwake,
		Rank:       made.AgRank,
	}
	// deps 全空：NPC 没有装备/猫球/专武（ArenamaderobotData 无对应列）。
	return panelCombat(ag, game.AttrDeps{})
}

// ---- 13000 PvPMain ----

// HandlePvPMain 处理 13000：主界面全量。
//
// 客户端 JJCDataManager.Init（Data/JJCDataManager.lua:115-165）对 PvPMain_S2C 的
// 每个 required 字段都无 nil 守卫，因此这里必须全部写满（见 pb 层 BuildPvPMainS2C）。
func (h *PVPHandler) HandlePvPMain(uid int32, body []byte) []byte {
	no, err := pb.PvPMainReq(body)
	if err != nil {
		log.Printf("[PVP] 13000 解码失败 uid=%d err=%v", uid, err)
		return pb.BuildPvPMainS2C(&pb.PvPMainS2C{ErrorCode: int32(pb.Err_ParamError)})
	}
	now := time.Now().Unix()
	season, _ := h.arenaSeasonOrReport(now)
	st, err := h.ensurePVPDefaults(uid, season, now)
	if err != nil {
		log.Printf("[PVP] 13000 uid=%d 存档不可用 err=%v", uid, err)
		return pb.BuildPvPMainS2C(&pb.PvPMainS2C{ErrorCode: int32(pb.Err_ParamError)})
	}
	if no != 0 && st.No != 0 && no != st.No {
		// 客户端传的 no 是 ArenaseasonData 表 id；与本服当前赛季 id 不一致时
		// 仍回当前赛季数据（客户端会立刻以回包里的 no 刷新本地状态）。
		log.Printf("[PVP] 13000 uid=%d 请求 no=%d 与当前赛季 id=%d 不一致，按当前赛季回包", uid, no, st.No)
	}
	return pb.BuildPvPMainS2C(h.buildMainS2C(uid, st))
}

// buildMainS2C 组装 PvPMain_S2C。
func (h *PVPHandler) buildMainS2C(uid int32, st *model.PVPState) *pb.PvPMainS2C {
	out := &pb.PvPMainS2C{
		ErrorCode:         int32(pb.Err_Success),
		Season:            st.Season,
		Group:             st.Group,
		LastTime:          st.LastTime,
		Score:             st.Score,
		Ranking:           st.Ranking,
		Wins:              st.Wins,
		Attack:            st.Attack,
		Defend:            st.Defend,
		RefreshTime:       st.RefreshTime,
		RefreshTimes:      st.RefreshTimes,
		ChallengeTimes:    st.ChallengeTimes,
		AttackSquadID:     st.AttackSquadID,
		No:                st.No,
		Auto:              st.Auto,
		ChallengeBuyTimes: st.ChallengeBuyTimes,
		RepeatTimes:       st.RepeatTimes,
		SeasonScore:       st.SeasonScore,
	}
	for _, e := range st.Enemies {
		if ag := h.pvpEnemyToPB(uid, e); ag != nil {
			out.List = append(out.List, ag)
		}
	}
	// npcList 只下发玩家镜像之外的 NPC（客户端 npcList 是独立的一栏）。
	for _, e := range st.Enemies {
		if e == nil || e.RobotID < 0 {
			continue
		}
		out.NpcList = append(out.NpcList, &pb.PvPNpc{
			ID:          e.RobotID,
			RefreshTime: e.RefreshTime,
			Ag:          h.pvpEnemyToPB(uid, e),
		})
	}
	for _, slot := range st.DefendSet {
		if slot == nil {
			continue
		}
		out.ArmorGirlSet = append(out.ArmorGirlSet, &pb.ArmorGirlFormation{
			Position:    agInt32(slot.Position),
			ArmorGirlId: agInt32(slot.ArmorGirlID),
			IsMain:      agBool(slot.IsMain),
			// 归一：UIJJCDefTeamInfoCtrl :227 取该值直传 TeamGetAgAutoSkillC2S，
			// 0 会让 UIAutoSettingCtrl.RefreshSkill 匹配不到档位而崩（见 normalizeAutoSkillIndex）。
			AutoSkillIndex: agInt32(normalizeAutoSkillIndex(slot.AutoSkillIndex)),
		})
	}
	for _, hist := range st.History {
		if hist == nil {
			continue
		}
		out.History = append(out.History, &pb.PvPOfflineHistory{
			Name:   hist.OpponentName,
			Score:  hist.Score,
			Honour: hist.Honour,
			Status: hist.Status,
		})
	}
	return out
}

// ---- 13001 SetDefendArmorGirlFormation ----

// HandleSetDefendFormation 处理 13001：保存防守编队。
func (h *PVPHandler) HandleSetDefendFormation(uid int32, body []byte) []byte {
	_, set, err := pb.SetDefendFormationReq(body)
	if err != nil {
		log.Printf("[PVP] 13001 解码失败 uid=%d err=%v", uid, err)
		return pb.BuildSetDefendFormationS2C(int32(pb.Err_ParamError), nil)
	}
	if len(set) == 0 {
		log.Printf("[PVP] 13001 uid=%d 空编队被拒（客户端 UIJJCDefTeamInfoCtrl 至少要 1 名战姬）", uid)
		return pb.BuildSetDefendFormationS2C(int32(pb.Err_ParamError), nil)
	}
	slots := make([]*model.PVPFormationSlot, 0, len(set))
	for _, f := range set {
		if f == nil || f.GetArmorGirlId() == 0 {
			continue
		}
		slots = append(slots, &model.PVPFormationSlot{
			Position:       f.GetPosition(),
			ArmorGirlID:    f.GetArmorGirlId(),
			IsMain:         f.GetIsMain(),
			AutoSkillIndex: f.GetAutoSkillIndex(),
		})
	}
	if len(slots) == 0 {
		return pb.BuildSetDefendFormationS2C(int32(pb.Err_ParamError), nil)
	}
	// armorGirlId 是战姬实例 GUID，必须属于本 UID；外部/不存在 GUID 拒绝且不写编队。
	for _, s := range slots {
		if _, ok := h.store.ArmorGirlInfoByGUID(uid, s.ArmorGirlID); !ok {
			log.Printf("[PVP] 13001 uid=%d armorGirlId=%d 不属于本 UID 或不存在，拒绝", uid, s.ArmorGirlID)
			return pb.BuildSetDefendFormationS2C(int32(pb.Err_ParamError), nil)
		}
	}
	if _, err := h.store.WithCombat(uid, func(c *model.CombatState, p *model.Player) error {
		pvp := storage.EnsurePVPLocked(p)
		pvp.DefendSet = slots
		return nil
	}); err != nil {
		log.Printf("[PVP] 13001 uid=%d 落盘失败 err=%v", uid, err)
		return pb.BuildSetDefendFormationS2C(int32(pb.Err_ParamError), nil)
	}
	log.Printf("[PVP] 13001 uid=%d 保存防守编队 %d 只", uid, len(slots))
	// 回包原样回放服务端已存的编队（客户端 OnSetDefendArmorGirlFormationCallBack 只判成功）
	echo := make([]*pb.ArmorGirlFormation, 0, len(slots))
	for _, s := range slots {
		echo = append(echo, &pb.ArmorGirlFormation{
			Position:    agInt32(s.Position),
			ArmorGirlId: agInt32(s.ArmorGirlID),
			IsMain:      agBool(s.IsMain),
			// 归一：回包会被客户端写入本地编队并在下次打开时回传（同上）。
			AutoSkillIndex: agInt32(normalizeAutoSkillIndex(s.AutoSkillIndex)),
		})
	}
	return pb.BuildSetDefendFormationS2C(int32(pb.Err_Success), echo)
}

// ---- 13002 PvPSettleAccounts ----

// HandleSettleAccounts 处理 13002：竞技场战斗结算。
//
// 【服务端权威判胜】
// 客户端 RequestCenter.SendMsg_PvPSettleAccounts 打的包体**只有 no**
// （PVP.proto:108-110），战斗胜负走 UI 参数不进 protobuf。因此胜负的唯一
// 可信来源是服务端自己的账本，与 2003 SettleAccounts 完全同构：
//
//  1. 取本局进图会话 storage.GetActiveBattleSessionByUID(uid)；
//  2. 竞技场进图时 sectionId 是**对手 uid**（UIJJCEnemyInfoCtrl.lua:476-505
//     把 m_Data.uid 当 sectionId 传给 SendMsg_ChoiceSection）；
//  3. 用 storage.LastWonBattle(uid, 对手uid) 判断该对手是否被清场记账过。
//
// 没有会话 / 没有记账 = 本局未胜：如实按失败结算，绝不给胜利。
// HandleSettleAccounts 处理 13002：竞技场战斗结算（兼容旧调用方，忽略 13009 推送）。
func (h *PVPHandler) HandleSettleAccounts(uid int32, body []byte) ([]byte, *HandlerSync) {
	rsp, sync, _ := h.HandleSettleAccountsWithPushes(uid, body)
	return rsp, sync
}

// HandleSettleAccountsWithPushes 处理 13002：竞技场战斗结算并返回升段 13009 推送。
func (h *PVPHandler) HandleSettleAccountsWithPushes(uid int32, body []byte) ([]byte, *HandlerSync, []DomainPush) {
	no, err := pb.PvPMainReq(body) // PvPSettleAccounts 的包体与 PvPMain 同形（no=1）
	if err != nil {
		log.Printf("[PVP] 13002 解码失败 uid=%d err=%v", uid, err)
		return pb.BuildPvPSettleS2C(int32(pb.Err_ParamError), 0, 0, nil, false, false, 0), nil, nil
	}
	now := time.Now().Unix()

	sessSectionID, _, hasSess, alreadySettled := h.store.ClaimActiveBattleSessionForSettle(uid)
	if alreadySettled {
		log.Printf("[PVP] 13002 uid=%d 战斗会话已结算，拒绝重放", uid)
		return pb.BuildPvPSettleS2C(int32(pb.Err_ParamError), 0, 0, nil, false, false, 0), nil, nil
	}

	opponentUID := int32(0)
	if hasSess {
		opponentUID = sessSectionID
	} else {
		log.Printf("[PVP] 13002 uid=%d 无进图会话（竞技场战斗未经 2002 ChoiceSection），按未胜结算", uid)
	}

	isWin := false
	battleID := int32(0)
	if opponentUID != 0 {
		if last, ok := h.store.ConsumeLastWonBattle(uid, opponentUID); ok {
			isWin = true
			battleID = last
			log.Printf("[PVP] 13002 uid=%d 服务端账本显示对手 %d 已被清场并核销（battle=%d）-> WIN", uid, opponentUID, last)
		}
	}

	// 伤害遥测 -> DEMAGEINFO（复用 2003 的同一真源）
	demage := h.pvpDamageInfo(uid, opponentUID)
	season, _ := h.arenaSeasonOrReport(now)
	var arenaRanks []*config.ArenaRankConfig
	if h.cfg != nil {
		arenaRanks = h.cfg.ArenaRanks()
	}

	var (
		newScore       int32
		scoreDelta     int32
		honour         int32
		repeat         int32
		isHuman        bool
		startRankID    int32 = 35
		endRankID      int32 = 35
		rawRankRewards []*pb.Reward
	)
	_, err = h.store.WithCombat(uid, func(c *model.CombatState, p *model.Player) error {
		pvp := storage.EnsurePVPLocked(p)
		syncPVPRankClaimSeasonLocked(pvp, season)
		if no != 0 && pvp.No == 0 {
			pvp.No = no
		}
		pvp.ChallengeTimes++ // 已用次数（客户端显示 上限 - challengeTimes，见 UIJJCMainCtrl:186-193）
		// 标记该对手本轮已交手（卡片 status 用）
		for _, e := range pvp.Enemies {
			if e == nil {
				continue
			}
			if opponentUID != 0 && (e.RobotID == opponentUID || e.RobotID == -opponentUID) {
				e.Repeats++
				if e.RobotID < 0 {
					isHuman = true
				}
			}
		}
		rule := config.ArenaMatchRuleForScore(pvp.Score)
		delta := int32(0)
		coinDelta := int32(0)
		if isWin {
			pvp.Wins++
			pvp.RepeatTimes++
			pvp.Week.Attack++
			pvp.Best.Attack++
			if pvp.Wins > pvp.Best.Wins {
				pvp.Best.Wins = pvp.Wins
			}
			delta = rule.AttWinScore
			if delta == 0 {
				delta = 10
			}
			coinDelta = rule.AttWinCoin
			pvp.Week.Score += delta
		} else {
			pvp.Attack++
			pvp.Week.Attack++
			pvp.RepeatTimes = 0
			pvp.Best.Attack++
			delta = rule.AttLoseScore
			coinDelta = rule.AttLoseCoin
		}
		prevScore := pvp.Score
		if h.cfg != nil {
			if rk, ok := h.cfg.ArenaRankForScore(prevScore); ok && rk != nil {
				startRankID = rk.ID
			}
		}
		pvp.Score += delta
		if pvp.Score < 0 {
			pvp.Score = 0
		}
		scoreDelta = pvp.Score - prevScore
		pvp.SeasonScore += delta
		if pvp.SeasonScore < 0 {
			pvp.SeasonScore = 0
		}
		if h.cfg != nil {
			if rk, ok := h.cfg.ArenaRankForScore(pvp.Score); ok && rk != nil {
				pvp.Ranking = rk.Rank
				endRankID = rk.ID
			}
		}
		// W4-1b（方案甲）：仅胜利时结算本赛季首次达标的升段奖励（ArenaData id 1..34，
		// 排除起始段 35 及 RewardpoolData 中的 (0,0) 占位行），按赛季号幂等。
		if isWin && h.cfg != nil && len(arenaRanks) > 0 {
			claimedSet := make(map[int32]bool, len(pvp.ClaimedRankIDs))
			for _, id := range pvp.ClaimedRankIDs {
				claimedSet[id] = true
			}
			for _, rc := range arenaRanks {
				if rc == nil || rc.ID < 1 || rc.ID > 34 || rc.UpIntegral <= 0 || rc.UpIntegral > pvp.Score {
					continue
				}
				if claimedSet[rc.ID] {
					continue
				}
				rws := pvpArenaRankRewardEntries(h.cfg, rc)
				claimedSet[rc.ID] = true
				pvp.ClaimedRankIDs = append(pvp.ClaimedRankIDs, rc.ID)
				rawRankRewards = append(rawRankRewards, rws...)
			}
			if len(pvp.ClaimedRankIDs) > 1 {
				sort.Slice(pvp.ClaimedRankIDs, func(i, j int) bool { return pvp.ClaimedRankIDs[i] < pvp.ClaimedRankIDs[j] })
			}
		}
		pvp.History = append([]*model.PVPHistory{{
			OpponentName: pvpEnemyName(pvp, opponentUID),
			Score:        pvp.Score,
			Honour:       coinDelta,
			Status:       isWin,
			Time:         int32(now),
		}}, pvp.History...)
		if len(pvp.History) > pvpHistoryLimit {
			pvp.History = pvp.History[:pvpHistoryLimit]
		}
		newScore = pvp.Score
		honour = coinDelta
		repeat = pvp.RepeatTimes
		return nil
	})
	if err != nil {
		log.Printf("[PVP] 13002 uid=%d 落盘失败 err=%v", uid, err)
		return pb.BuildPvPSettleS2C(int32(pb.Err_ParamError), 0, 0, nil, false, false, 0), nil, nil
	}
	h.store.RecomputeTaskProgress(uid)
	// W4-3：在统一任务进度入口登记演习事件（推进公会周常 1003 funType=46；
	// 主任务 funType=46 仍优先取 facts.pvpExercise，不重复计数）。
	h.store.RecordTaskEvents(uid, []storage.TaskEvent{{Key: storage.TaskCounterExercise, Delta: 1}})
	rankRewards := mergePVPRewards(rawRankRewards)
	var grantAll []*pb.Reward
	if honour > 0 && opponentUID != 0 {
		// 演习影像集 (1079)：依据 ArenaData_Xls attWinReward2 / attLoseReward2 经 14-domain 路由发奖。
		grantAll = append(grantAll, &pb.Reward{DefId: agInt32(1079), Count: agInt32(honour)})
	}
	if len(rankRewards) > 0 {
		grantAll = append(grantAll, rankRewards...)
	}
	var sync *HandlerSync
	if len(grantAll) > 0 {
		// 单次 grantRoutedRewardsSync 统一入账 1079 + 升段奖励，避免二次覆盖 10011 增量。
		sync, _ = grantRoutedRewardsSync(h.store, h.cfg, uid, grantAll)
		if sync.Empty() {
			sync = nil
		}
	}
	var pushes []DomainPush
	if len(rankRewards) > 0 {
		pushes = append(pushes, DomainPush{
			CmdID: int32(pb.CmdEnum_CmdEnum_PvPRankUpPush),
			Body:  h.BuildRankUpPush(2, startRankID, endRankID, rankRewards),
		})
	}
	log.Printf("[PVP] 13002 uid=%d 结算完成 isWin=%v opponent=%d battle=%d score=%d delta=%d coin=%d repeat=%d rankUpRewards=%d",
		uid, isWin, opponentUID, battleID, newScore, scoreDelta, honour, repeat, len(rankRewards))
	return pb.BuildPvPSettleS2C(int32(pb.Err_Success), scoreDelta, honour, demage, isWin, isHuman, 0), sync, pushes
}

// syncPVPRankClaimSeasonLocked 对齐升段领奖账本赛季号；跨赛季时清空已领段位集合。
func syncPVPRankClaimSeasonLocked(pvp *model.PVPState, season *config.ArenaSeasonConfig) bool {
	if pvp == nil || season == nil || season.SeasonNum <= 0 {
		return false
	}
	if pvp.RankClaimSeason == season.SeasonNum {
		return false
	}
	pvp.RankClaimSeason = season.SeasonNum
	pvp.ClaimedRankIDs = nil
	return true
}

// pvpArenaRankRewardEntries 从 RewardpoolData_Xls 解析单档升段实发奖励，
// 严格排除起始段 id=35（upIntegral=0, upReward=676）与奖池 (0,0) 占位行。
func pvpArenaRankRewardEntries(cfg *config.ConfigManager, rankCfg *config.ArenaRankConfig) []*pb.Reward {
	if cfg == nil || rankCfg == nil {
		return nil
	}
	if rankCfg.ID < 1 || rankCfg.ID > 34 || rankCfg.UpIntegral <= 0 || rankCfg.UpReward <= 0 {
		return nil
	}
	rows := cfg.RewardPoolRows(rankCfg.UpReward)
	if len(rows) == 0 {
		return nil
	}
	out := make([]*pb.Reward, 0, len(rows))
	for _, row := range rows {
		if row == nil || row.RewardID <= 0 || row.RewardValue <= 0 {
			continue
		}
		out = append(out, &pb.Reward{
			DefId: agInt32(row.RewardID),
			Count: agInt32(row.RewardValue),
		})
	}
	return out
}

// mergePVPRewards 按 DefId 合并多档升段奖励并按 DefId 升序输出（确定性）。
func mergePVPRewards(in []*pb.Reward) []*pb.Reward {
	if len(in) == 0 {
		return nil
	}
	totals := make(map[int32]int32, len(in))
	ids := make([]int32, 0, len(in))
	for _, rw := range in {
		if rw == nil || rw.GetDefId() <= 0 || rw.GetCount() <= 0 {
			continue
		}
		id := rw.GetDefId()
		if _, exists := totals[id]; !exists {
			ids = append(ids, id)
		}
		totals[id] += rw.GetCount()
	}
	if len(ids) == 0 {
		return nil
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	out := make([]*pb.Reward, 0, len(ids))
	for _, id := range ids {
		out = append(out, &pb.Reward{DefId: agInt32(id), Count: agInt32(totals[id])})
	}
	return out
}

// pvpHistoryLimit 是保留的对战历史条数上限。
const pvpHistoryLimit = 20

// pvpDamageInfo 把战斗伤害遥测换算成 DEMAGEINFO。
//
// 真源是 storage.ConsumeBattleDamageRecords（由 6021 收口写入），没有任何遥测时
// 返回 nil —— 客户端 demageInfo 是 repeated，缺省安全，绝不编造战报。
func (h *PVPHandler) pvpDamageInfo(uid, sectionID int32) []*pb.DemageInfo {
	var records []model.BattleDamageRecord
	if sectionID != 0 {
		records = h.store.ConsumeBattleDamageRecords(uid, sectionID)
	}
	if len(records) == 0 {
		records = h.store.ConsumeBattleDamageRecords(uid, 0)
	}
	if len(records) == 0 {
		return nil
	}
	return settleDemageInfo(records...)
}

// pvpEnemyName 从当前对手池里查名字（只用于历史展示）。
func pvpEnemyName(pvp *model.PVPState, opponentUID int32) string {
	if pvp == nil || opponentUID == 0 {
		return ""
	}
	for _, e := range pvp.Enemies {
		if e == nil {
			continue
		}
		if e.RobotID == opponentUID || e.RobotID == -opponentUID {
			return e.Name
		}
	}
	return ""
}

// ---- 13003 PvPRefresh ----

// HandleRefresh 处理 13003：刷新对手。
func (h *PVPHandler) HandleRefresh(uid int32, body []byte) []byte {
	typ, _, err := pb.PvPRefreshReq(body)
	if err != nil {
		log.Printf("[PVP] 13003 解码失败 uid=%d err=%v", uid, err)
		return pb.BuildPvPRefreshS2C(int32(pb.Err_ParamError), nil, 0, 0, 0)
	}
	now := time.Now().Unix()
	cd := h.pvpRefreshCD()

	var (
		list         []*pb.PvPEnemyAg
		refreshTime  int32
		refreshTimes int32
		wins         int32
	)
	season, _ := h.arenaSeasonOrReport(now)
	if _, err := h.ensurePVPDefaults(uid, season, now); err != nil {
		log.Printf("[PVP] 13003 uid=%d 存档不可用 err=%v", uid, err)
		return pb.BuildPvPRefreshS2C(int32(pb.Err_ParamError), nil, 0, 0, 0)
	}

	// 冷却判定：RefreshTime 是「下一次可免费刷新的时刻」。typ==1（付费/强制）跳过冷却。
	// defenders 与 PB 编码都必须留在事务外：闭包内任何 h.store 加锁读都会同 goroutine 自锁。
	defenders := h.store.PVPDefenderRows(0)
	var cooldownRejected bool
	var rolled []*model.PVPEnemy
	if _, err := h.store.WithCombat(uid, func(c *model.CombatState, p *model.Player) error {
		pvp := storage.EnsurePVPLocked(p)
		if typ != 1 && pvp.RefreshTime != 0 && now < int64(pvp.RefreshTime) {
			cooldownRejected = true
			return nil
		}
		exclude := make(map[int32]bool, len(pvp.Enemies))
		for _, e := range pvp.Enemies {
			if e != nil {
				exclude[e.RobotID] = true
			}
		}
		pvp.Enemies = h.rollEnemiesLocked(pvp.Score, exclude, now, defenders)
		if len(pvp.Enemies) == 0 {
			// 排除后无候选：允许重复（否则玩家会卡死在空列表）
			pvp.Enemies = h.rollEnemiesLocked(pvp.Score, nil, now, defenders)
		}
		pvp.RefreshTime = int32(now) + cd
		pvp.RefreshTimes++
		rolled = append([]*model.PVPEnemy(nil), pvp.Enemies...)
		refreshTime = pvp.RefreshTime
		refreshTimes = pvp.RefreshTimes
		wins = pvp.Wins
		return nil
	}); err != nil {
		log.Printf("[PVP] 13003 uid=%d 落盘失败 err=%v", uid, err)
		return pb.BuildPvPRefreshS2C(int32(pb.Err_ParamError), nil, 0, 0, 0)
	}
	if cooldownRejected {
		log.Printf("[PVP] 13003 uid=%d 刷新冷却未到（%ds），拒绝", uid, cd)
		return pb.BuildPvPRefreshS2C(int32(pb.ErrorEnum_ErrorEnum_InsufficientTimes), nil, 0, 0, 0)
	}
	for _, e := range rolled {
		if ag := h.pvpEnemyToPB(uid, e); ag != nil {
			list = append(list, ag)
		}
	}
	log.Printf("[PVP] 13003 uid=%d 刷新对手完成 typ=%d 数量=%d", uid, typ, len(list))
	return pb.BuildPvPRefreshS2C(int32(pb.Err_Success), list, refreshTime, refreshTimes, wins)
}

// ---- 13004 PvPRank ----

// HandleRank 处理 13004：排行榜。
//
// 榜单来源：本服真实玩家存档的 PVP 分（storage.PVPDefenderRows 只返回设过防守
// 编队的玩家，这里改用全量竞技场分的只读聚合）。名次以分数降序名次为真值，
// 没有足够玩家时如实少发，不伪造假对手。
func (h *PVPHandler) HandleRank(uid int32, body []byte) []byte {
	if _, err := pb.PvPMainReq(body); err != nil {
		log.Printf("[PVP] 13004 解码失败 uid=%d err=%v", uid, err)
		return pb.BuildPvPRankS2C(int32(pb.Err_ParamError), nil, nil, 0, 0, nil, nil)
	}
	rows := h.store.PVPRankRows(rankingTopN)
	levelRank := make([]*pb.PvPRankMessage, 0, len(rows))
	selfLevelRank := int32(0)
	for i, r := range rows {
		rank := int32(i + 1)
		msg := &pb.PvPRankMessage{
			Level: r.Level,
			Name:  r.Name,
			Score: r.Score,
			Icon:  r.Icon,
			Head:  r.Icon,
			Rank:  rank,
		}
		for _, slot := range r.Formation {
			if slot == nil {
				continue
			}
			// PvPRankMessage.armorGirlSet 的元素类型是 ENEMYAGFORMATION
			// （position + info），不是 ArmorGirlFormation，见 PVP.proto RANKMESSAGE。
			msg.ArmorGirlSet = append(msg.ArmorGirlSet, &pb.PvPEnemyAgFormation{
				Position: slot.Position,
				// 排行榜行归属 = 该行玩家 uid。
				Info: h.agInfoFromStoredID(r.UID, slot.ArmorGirlID),
			})
		}
		levelRank = append(levelRank, msg)
		if r.UID == uid {
			selfLevelRank = rank
		}
	}
	// 自我名次：榜外玩家如实给 0（客户端只在 >0 时高亮自己）
	rank := selfLevelRank
	var selfRankReward, selfSeasonRankReward []int32
	if rank > 0 {
		for _, al := range config.AllArenaListRewards() {
			if al.JJCList == rank && al.ListReward > 0 {
				selfRankReward = append(selfRankReward, al.ListReward)
				break
			}
		}
		for _, sp := range config.AllArenaSeasonPoints() {
			if rank >= sp.MinRank && rank <= sp.MaxRank && sp.PointReward > 0 {
				selfSeasonRankReward = append(selfSeasonRankReward, sp.PointReward)
				break
			}
		}
		for _, sr := range config.AllArenaSeasonRewards() {
			if sr.SeasonRank == rank && sr.SeasonReward > 0 {
				selfSeasonRankReward = append(selfSeasonRankReward, sr.SeasonReward)
				break
			}
		}
	}
	return pb.BuildPvPRankS2C(int32(pb.Err_Success), nil, levelRank, rank, selfLevelRank, selfRankReward, selfSeasonRankReward)
}

// ---- 13005 PvPAuto ----

// HandleAuto 处理 13005：自动战斗开关。
func (h *PVPHandler) HandleAuto(uid int32, body []byte) []byte {
	no, auto, err := pb.PvPAutoReq(body)
	if err != nil {
		log.Printf("[PVP] 13005 解码失败 uid=%d err=%v", uid, err)
		return pb.BuildPvPAutoS2C(int32(pb.Err_ParamError), false)
	}
	if _, err := h.store.WithCombat(uid, func(c *model.CombatState, p *model.Player) error {
		pvp := storage.EnsurePVPLocked(p)
		if no != 0 && pvp.No == 0 {
			pvp.No = no
		}
		pvp.Auto = auto
		return nil
	}); err != nil {
		log.Printf("[PVP] 13005 uid=%d 落盘失败 err=%v", uid, err)
		return pb.BuildPvPAutoS2C(int32(pb.Err_ParamError), false)
	}
	return pb.BuildPvPAutoS2C(int32(pb.Err_Success), auto)
}

// ---- 13007 PvPBattleHistory ----

// HandleBattleHistory 处理 13007：对战历史与统计。
func (h *PVPHandler) HandleBattleHistory(uid int32, body []byte) []byte {
	if _, err := pb.PvPMainReq(body); err != nil {
		log.Printf("[PVP] 13007 解码失败 uid=%d err=%v", uid, err)
		return pb.BuildPvPBattleHistoryS2C(int32(pb.Err_ParamError), nil, 0, 0, 0, 0, 0, 0, 0, nil, &pb.PvPBestStatistics{})
	}
	st, ok := h.store.CombatSnapshot(uid)
	if !ok || st == nil || st.PVP == nil {
		// 从未打过竞技场：如实下发空历史 + 全 0 统计（required 字段仍需写满）
		return pb.BuildPvPBattleHistoryS2C(int32(pb.Err_Success), nil, 0, 0, 0, 0, 0, 0, 0, nil, &pb.PvPBestStatistics{})
	}
	pvp := st.PVP
	ag := make([]*pb.PvPHistoryAg, 0, len(pvp.History))
	for _, hist := range pvp.History {
		if hist == nil {
			continue
		}
		ag = append(ag, &pb.PvPHistoryAg{
			Status:           hist.Status,
			Score:            hist.Score,
			Ag:               nil, // 历史对手阵容未单独存档：留空而非编造
			Revenge:          hist.Revenge,
			Appraise:         hist.Appraise,
			Formation:        nil,
			IsRevengeHistory: hist.IsRevengeHistory,
			BattleHistoryID:  hist.BattleHistoryID,
		})
	}
	attackPercentage := int32(0)
	if pvp.Attack > 0 {
		attackPercentage = pvp.Wins * 100 / pvp.Attack
	}
	defendWin := pvp.DefendWin
	if defendWin < 0 {
		defendWin = 0
	}
	if defendWin > pvp.Defend {
		defendWin = pvp.Defend
	}
	defendFail := pvp.Defend - defendWin
	if defendFail < 0 {
		defendFail = 0
	}
	defendPercentage := int32(0)
	if pvp.Defend > 0 {
		defendPercentage = defendWin * 100 / pvp.Defend
	}
	best := &pb.PvPBestStatistics{}
	if pvp.Best != nil {
		best = &pb.PvPBestStatistics{
			Score:  pvp.Best.Score,
			Attack: pvp.Best.Attack,
			Defend: pvp.Best.Defend,
			Wins:   pvp.Best.Wins,
		}
	}
	weeks := make([]*pb.PvPWeekStatistics, 0, 1)
	if pvp.Week != nil {
		weeks = append(weeks, &pb.PvPWeekStatistics{
			Score:  pvp.Week.Score,
			Attack: pvp.Week.Attack,
			Defend: pvp.Week.Defend,
		})
	}
	return pb.BuildPvPBattleHistoryS2C(
		int32(pb.Err_Success), ag,
		attackPercentage, pvp.Wins, pvp.Attack-pvp.Wins,
		pvp.Wins,
		defendPercentage, defendWin, defendFail,
		weeks, best,
	)
}

// ---- 13008 PvPChallengeTimesBuy ----

// HandleChallengeTimesBuy 处理 13008：购买挑战次数。
//
// 费用与增量来自 SystemconfigData 99900120.data2 = [价格, 次数上限, 每次购买战斗次数]，
// 货币 id 是该行的配套货币（本服按 ArinaseasonData.refreshCost 同源取 1002 钻石），
// 实际扣费走 storage.DeductCurrency，扣不动即如实失败。
func (h *PVPHandler) HandleChallengeTimesBuy(uid int32, body []byte) []byte {
	no, err := pb.PvPMainReq(body)
	if err != nil {
		log.Printf("[PVP] 13008 解码失败 uid=%d err=%v", uid, err)
		return pb.BuildPvPChallengeTimesBuyS2C(int32(pb.Err_ParamError), 0, 0)
	}
	price, _, times := h.pvpBuyPack()
	buyMax := h.pvpBuyMax()
	if times <= 0 {
		times = 1
	}

	// 先做纯校验（不扣费），避免「扣了钱又拒绝」。
	var (
		curTimes, curBuys int32
		reject            int32
	)
	if _, err := h.store.WithCombat(uid, func(c *model.CombatState, p *model.Player) error {
		pvp := storage.EnsurePVPLocked(p)
		if no != 0 && pvp.No == 0 {
			pvp.No = no
		}
		curTimes, curBuys = pvp.ChallengeTimes, pvp.ChallengeBuyTimes
		if buyMax > 0 && pvp.ChallengeBuyTimes >= buyMax {
			reject = int32(pb.ErrorEnum_ErrorEnum_InsufficientTimes)
		}
		return nil
	}); err != nil {
		return pb.BuildPvPChallengeTimesBuyS2C(int32(pb.Err_ParamError), 0, 0)
	}
	if reject != 0 {
		log.Printf("[PVP] 13008 uid=%d 购买次数已达上限 %d，拒绝", uid, buyMax)
		return pb.BuildPvPChallengeTimesBuyS2C(reject, curTimes, curBuys)
	}
	if price > 0 {
		if !h.store.DeductCurrency(uid, pb.CoinDiamond, price) {
			log.Printf("[PVP] 13008 uid=%d 钻石不足（需要 %d），拒绝", uid, price)
			return pb.BuildPvPChallengeTimesBuyS2C(int32(pb.Err_CostNotEnough), curTimes, curBuys)
		}
	}
	var outTimes, outBuys int32
	if _, err := h.store.WithCombat(uid, func(c *model.CombatState, p *model.Player) error {
		pvp := storage.EnsurePVPLocked(p)
		pvp.ChallengeTimes -= times
		if pvp.ChallengeTimes < 0 {
			pvp.ChallengeTimes = 0
		}
		pvp.ChallengeBuyTimes++
		outTimes, outBuys = pvp.ChallengeTimes, pvp.ChallengeBuyTimes
		return nil
	}); err != nil {
		return pb.BuildPvPChallengeTimesBuyS2C(int32(pb.Err_ParamError), 0, 0)
	}
	log.Printf("[PVP] 13008 uid=%d 购买 %d 次（花费 %d 钻），challengeTimes=%d buyTimes=%d",
		uid, times, price, outTimes, outBuys)
	return pb.BuildPvPChallengeTimesBuyS2C(int32(pb.Err_Success), outTimes, outBuys)
}

// ---- 13012 SetAttackArmorGirlFormation ----

// HandleSetAttackFormation 处理 13012：保存进攻编队（squadId）。
//
// 客户端 RequestCenter.lua:2206 JJCSetAttackArmorGirlFormation(squadId) 只送
// no + squadId，服务端只校验该编队真实存在并落盘，回包原样回放 squadId
// （客户端 OnSetAttackArmorGirlFormationCallBack 只判 errorCode）。
func (h *PVPHandler) HandleSetAttackFormation(uid int32, body []byte) []byte {
	no, squadID, err := pb.SetAttackFormationReq(body)
	if err != nil {
		log.Printf("[PVP] 13012 解码失败 uid=%d err=%v", uid, err)
		return pb.BuildSetAttackFormationS2C(int32(pb.Err_ParamError), 0)
	}
	if squadID <= 0 {
		return pb.BuildSetAttackFormationS2C(int32(pb.Err_ParamError), 0)
	}
	formation, ok := h.store.GetFormation(uid, squadID)
	if !ok || formation == nil {
		log.Printf("[PVP] 13012 uid=%d 编队 %d 不存在", uid, squadID)
		return pb.BuildSetAttackFormationS2C(int32(pb.Err_ParamError), 0)
	}
	// 编队内每个 armorGirlId 也必须是本 UID 真实实例 GUID；外部/失效 GUID 拒绝且不写 AttackSquadID。
	for _, slot := range formation.Slots {
		if slot == nil || slot.ArmorGirlGUID == 0 {
			continue
		}
		if _, owned := h.store.ArmorGirlInfoByGUID(uid, slot.ArmorGirlGUID); !owned {
			log.Printf("[PVP] 13012 uid=%d 编队 %d 含非本 UID GUID=%d，拒绝", uid, squadID, slot.ArmorGirlGUID)
			return pb.BuildSetAttackFormationS2C(int32(pb.Err_ParamError), 0)
		}
	}
	if _, err := h.store.WithCombat(uid, func(c *model.CombatState, p *model.Player) error {
		pvp := storage.EnsurePVPLocked(p)
		pvp.AttackSquadID = squadID
		if no > 0 {
			pvp.No = no
		}
		return nil
	}); err != nil {
		log.Printf("[PVP] 13012 uid=%d 落盘失败 err=%v", uid, err)
		return pb.BuildSetAttackFormationS2C(int32(pb.Err_ParamError), 0)
	}
	log.Printf("[PVP] 13012 uid=%d 进攻编队设为 %d", uid, squadID)
	return pb.BuildSetAttackFormationS2C(int32(pb.Err_Success), squadID)
}

// ---- 13009/13010/13011 推送 ----

// BuildRankUpPush 构造 13009 段位提升推送。
func (h *PVPHandler) BuildRankUpPush(typ, startRank, endRank int32, rewards []*pb.Reward) []byte {
	return pb.BuildPvPRankUpPush(typ, startRank, endRank, rewards)
}

// BuildGroupPush 构造 13010 分组推送。
func (h *PVPHandler) BuildGroupPush(groups []*pb.PvPGroupEntry) []byte {
	return pb.BuildPvPGroupPush(groups)
}

// BuildSeasonOverPush 构造 13011 赛季结算推送。
//
// 参数顺序与 pb.BuildPvPSeasonOverPush 一致：
// (type, startSeason, startRank, startIntegral, lastSeason, lastRank,
//
//	lastIntegral, lastSeasonScore, lastSeasonRank, rewards)。
func (h *PVPHandler) BuildSeasonOverPush(typ, startSeason, startRank, startIntegral, lastSeason, lastRank, lastIntegral, lastSeasonScore, lastSeasonRank int32, rewards []*pb.Reward) []byte {
	return pb.BuildPvPSeasonOverPush(typ, startSeason, startRank, startIntegral, lastSeason, lastRank, lastIntegral, lastSeasonScore, lastSeasonRank, rewards)
}

// agBool 是本文件用到的 *bool 构造器（handler 包其余文件只用到 agInt32）。
func agBool(v bool) *bool { return &v }
