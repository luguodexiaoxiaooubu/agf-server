package storage

// ============================================================================
// t237 资源本（EventquestData_Xls）2003 普通通关掉落 + 战姬实例去重修正。
//
// 现场（server/logs/server_traffic.log 2026/11/05 03:22:54，关卡 11000100「经验1」）：
//   [PVE] 2003 settle: event quest 11000100 (group=4 battle=23930201) cleared by server ledger -> treat as WIN
//   [STAR] 本次达成 0 条
//   [DROP] uid=100004 section=11000100 无 SectionData 行：只发星奖励      <-- 掉落全空
//
// 根因 1：资源本的 sectionId 不在 SectionData_Xls（进图走 EventquestData_Xls 的
// scene/battleId，见 config.go 注释），而 buildSettleDropsLocked 只有
// SectionData / CounterfeitcopiesData / MaterialData 三个分支，于是掉到末端的
// 「无 SectionData 行：只发星奖励」。真实掉落列一直躺在表里：
//   EventquestData_Xls[11000100].serverRewardid = [770001, 3000014]
//   RewardpoolData 770001  -> rewardId=10080010 rewardValue=8（小无属性经验猫球「慕斯L」）
//   RewardpoolData 3000014 -> rewardId=1811     rewardValue=1（初级重铸材料）
// 客户端预览列 rewardId=[10080010, 1811] 与 serverRewardid 逐项同物（只有数量口径不同），
// 因此与 t43/t166 一致：只消费 serverRewardID，rewardId 只当展示预览。
// noTimeserverRewardid 变体（770101 给 1 只 / 3000008 带 70% 空奖）在本服没有
// 「限时 vs 常驻」的切换依据，保持不消费，避免凭空发明第二套数值。
//
// 根因 2：旧 addArmorGirl 按 TableID 去重，同一 TableID 只发一只 ⇒ 资源本每次掉 8 只
// 猫球，玩家仓库里永远只有 1 只（用户现场："重复的战姬会消失，导致仓库只能有一个猫球"）。
// 客户端仓库以 guid 为键（AGDataManager/AGStorage），抽卡 gacha.go 也一直是无条件
// append 新实例，IsNew 只是"NEW"角标。故铸造成独立实例，展示位用 owned==0 计算。
// ============================================================================

import (
	"log"
	mathrand "math/rand"
	"time"

	"server/config"
	"server/game"
	"server/model"
	"server/pb"

	"google.golang.org/protobuf/proto"
)

// countArmorGirlByTableLocked 统计玩家已拥有的某 TableID 战姬实例数（含重名）。
// Caller must hold s.mu (read or write)。
func (s *Store) countArmorGirlByTableLocked(uid, tableID int32) int {
	n := 0
	for _, ag := range s.playerArmorGirls[uid] {
		if ag != nil && ag.TableID == tableID {
			n++
		}
	}
	return n
}

// mintArmorGirlLocked 按 ArmorgirlData_Xls 现场铸造一个战姬实例并挂入玩家存档（t237）。
//
// 与抽卡同口径（gacha.go）：实例以 GUID 为键，**同一 TableID 允许多只**。
// 老版本在这里按 TableID 去重，把资源本的 8 只经验猫球压成 1 只，属错误口径。
// 字段与旧实现保持一致：Star=rare、Level=1、MaxExp=100、Rank=0（数据链基线）、
// Equips 六槽占位 0、FashionID=showAG、技能取 skillInfo 全 1 级。
//
// 返回的 pb.ArmorGirlInfo 直接进 2003 回包 / 10011 增量（t2 复用 BuildArmorGirlInfo）。
// Caller must hold s.mu (write)。
func (s *Store) mintArmorGirlLocked(uid, agID, sectionID int32, cfg *config.ConfigManager) *pb.ArmorGirlInfo {
	agDef, ok := cfg.GetArmorGirl(agID)
	if !ok || agDef == nil {
		log.Printf("[DROP] uid=%d section=%d ArmorgirlData 无 id=%d：跳过", uid, sectionID, agID)
		return nil
	}
	nowMS := time.Now().UnixNano() / int64(time.Millisecond)
	nowStr := pb.NextSyncUpdateTimeMS()

	ag := &model.ArmorGirl{
		GUID:       s.allocAGUID(),
		PlayerUID:  uid,
		TableID:    agID,
		Star:       agDef.Rare,
		Level:      1,
		CurExp:     0,
		MaxExp:     100,
		Rank:       0,
		IsLock:     false,
		GetTime:    nowMS,
		UpdateTime: nowStr,
		Equips:     []int32{0, 0, 0, 0, 0, 0},
		FashionID:  agDef.ShowAG,
	}
	for _, sid := range agDef.SkillInfo {
		ag.Skills = append(ag.Skills, &model.ArmorGirlSkill{
			ID:         sid,
			Level:      1,
			UpdateTime: nowStr,
		})
	}
	if s.playerArmorGirls == nil {
		s.playerArmorGirls = make(map[int32][]*model.ArmorGirl)
	}
	s.playerArmorGirls[uid] = append(s.playerArmorGirls[uid], ag)
	// 创建路径统一算战力：新实例要随 10011 下发，避免仓库显示 0 战力。
	s.refreshCombatLocked(ag)
	s.unlockAGHandbookLocked(uid, ag.TableID, false)

	info := game.BuildArmorGirlInfo(ag, game.AttrDeps{
		WornEquipIDs: WornEquipIDsFrom(s.playerEquips[uid], ag.GUID),
		PlayerEquips: s.playerEquips[uid],
	})
	log.Printf("[DROP] uid=%d section=%d 招募战姬 id=%d guid=%d rare=%d 同名共=%d",
		uid, sectionID, agID, ag.GUID, ag.Star, s.countArmorGirlByTableLocked(uid, agID))
	return info
}

// buildEventQuestSettleDropsLocked 按 EventquestData_Xls.ServerRewardID 生成 2003 资源本掉落（t237）。
//
// 口径：type==2 固定池走 cfg.FixedRewardPoolRows 全量发放有效行，其余随机池逐池
// RollRewardPool（rewardId=0 的空奖行视为本次无掉落）；装备走 mintDropEquipLocked，
// 战姬走 mintArmorGirlLocked（**每次命中都铸新实例**），支援战姬跳过道具路径，
// 其余经 HasItemShow 门控后进 rewards 与 itemIDs（货币由 GrantRewardsLocked 入账）。
// Caller must hold s.mu (write)。
func (s *Store) buildEventQuestSettleDropsLocked(uid, sectionID int32, eq *config.EventQuestConfig, cfg *config.ConfigManager, rnd *mathrand.Rand, multiple ...int32) settleDrops {
	out := settleDrops{}
	multipleReward := int32(1)
	if len(multiple) > 0 && multiple[0] > 1 {
		multipleReward = multiple[0]
	}
	if eq == nil || cfg == nil {
		return out
	}
	renderable := func(rewardID int32) bool {
		ok, loaded := cfg.HasItemShow(rewardID)
		if !loaded || !ok {
			log.Printf("[DROP] uid=%d section=%d id=%d 无 Itemshow 行（loaded=%v）：客户端无法渲染，已跳过", uid, sectionID, rewardID, loaded)
			return false
		}
		return true
	}
	grantRow := func(row *config.RewardPoolConfig) {
		if row == nil || row.RewardID <= 0 || row.RewardValue <= 0 {
			return
		}
		count := row.RewardValue * multipleReward
		if _, isEquip := cfg.GetEquip(row.RewardID); isEquip {
			if !renderable(row.RewardID) {
				return
			}
			e := s.mintDropEquipLocked(uid, cfg, row.RewardID, rnd)
			if e == nil {
				return
			}
			out.newEquips = append(out.newEquips, e)
			out.rewards = append(out.rewards, counterfeitEquipReward(row.RewardID, e))
			return
		}
		if _, isAG := cfg.GetArmorGirl(row.RewardID); isAG {
			if !renderable(row.RewardID) {
				return
			}
			// 战姬：命中行的 rewardValue 就是「本次获得几只」——猫球池 770001 是 8，
			// 逐只铸造独立实例（GUID 各不相同），展示位合并成一条 Count=N 的奖励。
			owned := s.countArmorGirlByTableLocked(uid, row.RewardID)
			minted := int32(0)
			for i := int32(0); i < count; i++ {
				info := s.mintArmorGirlLocked(uid, row.RewardID, sectionID, cfg)
				if info == nil {
					break
				}
				out.newAGs = append(out.newAGs, info)
				minted++
			}
			if minted == 0 {
				return
			}
			out.rewards = append(out.rewards, &pb.Reward{
				DefId: proto.Int32(row.RewardID),
				Count: proto.Int32(minted),
				IsNew: proto.Bool(owned == 0),
				Type:  proto.Int32(2),
			})
			log.Printf("[DROP] uid=%d section=%d 资源本战姬 id=%d 铸造 %d 只（原有 %d 只）",
				uid, sectionID, row.RewardID, minted, owned)
			return
		}
		if _, isSupport := cfg.GetSupportAG(row.RewardID); isSupport {
			log.Printf("[DROP] uid=%d section=%d id=%d 是支援战姬：跳过道具路径（走支援解锁）", uid, sectionID, row.RewardID)
			return
		}
		if !renderable(row.RewardID) {
			return
		}
		// 2003 结算回包 Reward.Type=2（普通掉落），使 1001 金币走 GlodFont 累加而不进道具格。
		rw := &pb.Reward{
			DefId: proto.Int32(row.RewardID),
			Count: proto.Int32(count),
			Type:  proto.Int32(2),
		}
		out.rewards = append(out.rewards, rw)
		out.itemIDs = append(out.itemIDs, rw)
	}
	useNoTime, _ := s.eventQuestUseNoTimeLocked(uid, sectionID, time.Now().Unix())
	pools := eq.ServerRewardID
	if useNoTime {
		pools = eq.NoTimeServerRewardID
	}
	for _, poolID := range pools {
		if poolID <= 0 {
			continue
		}
		if fixedRows, isFixed := cfg.FixedRewardPoolRows(poolID); isFixed {
			for _, row := range fixedRows {
				grantRow(row)
			}
			continue
		}
		row, ok := cfg.RollRewardPool(poolID, rnd)
		if !ok || row == nil || row.RewardID <= 0 || row.RewardValue <= 0 {
			log.Printf("[DROP] uid=%d section=%d 资源本池 %d 空奖行/无权重：本次无掉落", uid, sectionID, poolID)
			continue
		}
		grantRow(row)
	}
	log.Printf("[DROP] uid=%d section=%d 资源本 noTime=%v rewards=%d ags=%d equips=%d",
		uid, sectionID, useNoTime, len(out.rewards), len(out.newAGs), len(out.newEquips))
	return out
}
