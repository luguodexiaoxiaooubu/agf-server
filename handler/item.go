package handler

// CmdID 10022 UseItem：使用道具（宝箱开箱）。
//
// 客户端事实（docs/agent_cache/module_notes/protocol-dossiers/10022-use-item.md）：
//   - 请求 {id=1, num=2}；回调只读 rewards[]（按 ItemshowData.type 分拣入背包/货币，
//     type=11 的装备明细由 10011 equips 段送到 EquipDataManager）；
//   - 同文件 :2663 的 UseOptionalItem 回调未注册 ⇒ 可选礼包与普通使用同包返回。
//
// t233：旧实现把 ItemlistData.rewards 当成「解析不到的奖励组 id」，扣箱后恒回空
// rewards（箱子永久蒸发、零奖励）。事实是 rewards 就是 RewardpoolData 的 rewardPool
// 主键（60000031→800001、60000035→800005、60000502→880002），逐箱 RollRewardPool
// 即可展开；奖励里含装备时必须现场铸造实例（mintDropEquipLocked），否则客户端
// 拿不到 extral=实例ID。开箱事务下沉到 storage.OpenChestAtomic（一把锁内扣发）。

import (
	"log"
	mathrand "math/rand"
	"time"

	"google.golang.org/protobuf/proto"

	"server/config"
	"server/pb"
	"server/storage"
)

// 10022 用到的错误码。
const (
	errItemUnavailable  = int32(pb.ErrorEnum_ErrorEnum_ItemUnAvailable)       // 23001 道具不存在/不可使用
	errItemInsufficient = int32(pb.ErrorEnum_ErrorEnum_InsufficientToConsume) // 1008 数量不足
)

// ItemHandler 承载道具协议（当前仅 10022）。
type ItemHandler struct {
	store *storage.Store
	cfg   *config.ConfigManager
}

// NewItemHandler 构造道具处理器。
func NewItemHandler(s *storage.Store, cfg *config.ConfigManager) *ItemHandler {
	return &ItemHandler{store: s, cfg: cfg}
}

// HandleUseItem 处理 10022。
//
// 语义（全量物品闭环）：
//  1. OptiongiftData 自选礼包（29 项）与 ItemlistData.type == 3 自选箱（45 项）：
//     客户端点击即设 RewardDataManager:SetRewardId(id) 后发 10022，OnUseItemCallBack 读取
//     msg.rewards 打开选奖 UI，此时**绝不扣箱**（后续确认时发 10119 真正扣箱发奖）。
//  2. 60000030 备用燃料：在 ItemlistData 里 usageRules=0，按 PhysicalconversionData[1] 每件 +60 体力。
//  3. 其余 usageRules ∈ {1, 2, 3} 非自选箱且奖励池完整可交付的道具：整套发放（227 项）或
//     加权随机抽取（158 项）并在同一次写锁内权威入库，返回 rewards 与新铸 equips。
//  4. 原始缺池/含悬空 `49xxxxxx`/`51300065` 的残缺行（24 项）、14001 生日券、usageRules=4 蛋糕、
//     其余 usageRules=0 被动道具：fail-closed 返回 23001 ItemUnAvailable 且零扣减。
func (h *ItemHandler) HandleUseItem(uid int32, req *pb.UseItem) (*pb.UseItemS2C, []*pb.Equip, error) {
	id := req.GetID()
	num := req.GetNum()
	if num <= 0 {
		num = 1
	}

	// 1. OptiongiftData_Xls 自选礼包候选预览（不扣箱）
	if opt, isOpt := config.GetOptionGift(id); isOpt {
		if h.store.PlayerItemCount(uid, id) < 1 {
			return &pb.UseItemS2C{ErrorCode: errItemInsufficient, Rewards: []*pb.Reward{}}, nil, nil
		}
		var preview []*pb.Reward
		seen := make(map[int32]bool)
		for _, poolID := range opt.OptionReward {
			for _, row := range h.cfg.RewardPoolRows(poolID) {
				if row == nil || row.RewardID <= 0 || row.RewardValue <= 0 {
					continue
				}
				if !h.store.IsDeliverableRewardID(row.RewardID, h.cfg) || seen[row.RewardID] {
					continue
				}
				seen[row.RewardID] = true
				preview = append(preview, h.previewReward(row.RewardID, row.RewardValue))
			}
		}
		if len(preview) == 0 {
			return &pb.UseItemS2C{ErrorCode: errItemUnavailable, Rewards: []*pb.Reward{}}, nil, nil
		}
		return &pb.UseItemS2C{
			ErrorCode: int32(pb.ErrorEnum_ErrorEnum_Success),
			Rewards:   preview,
		}, nil, nil
	}

	list, ok := h.cfg.GetItemList(id)
	if !ok || list == nil {
		log.Printf("[ITEM] uid=%d 使用失败：道具 %d 不在 ItemlistData", uid, id)
		return &pb.UseItemS2C{ErrorCode: errItemUnavailable, Rewards: []*pb.Reward{}}, nil, nil
	}

	// 2. 60000030 备用燃料（ItemlistData 中 usageRules=0，专走体力转化）
	if id == 60000030 {
		perPower := int32(60)
		if row, exists := storage.PhysicalconversionTable[1]; exists && row.ItemID == id && row.Specifi > 0 {
			perPower = row.Specifi
		}
		rewards, enough, err := h.store.UseStaminaItemAtomic(uid, id, num, perPower)
		if err != nil {
			log.Printf("[ITEM] uid=%d 使用备用燃料 %d × %d 失败 err=%v", uid, id, num, err)
			return &pb.UseItemS2C{ErrorCode: errItemUnavailable, Rewards: []*pb.Reward{}}, nil, err
		}
		if !enough {
			return &pb.UseItemS2C{ErrorCode: errItemInsufficient, Rewards: []*pb.Reward{}}, nil, nil
		}
		log.Printf("[ITEM] uid=%d 使用备用燃料 %d × %d → +%d 体力", uid, id, num, perPower*num)
		return &pb.UseItemS2C{
			ErrorCode: int32(pb.ErrorEnum_ErrorEnum_Success),
			Rewards:   rewards,
		}, nil, nil
	}

	// 3. ItemlistData.type == 3 自选箱候选预览（不扣箱，待 10119 正式选奖兑换）
	if list.Type == 3 {
		preview := h.selectablePreviewRewards(list)
		if len(preview) == 0 {
			log.Printf("[ITEM] uid=%d 自选箱 %d 预览失败：奖励组 %v 无可发放候选", uid, id, []int32(list.Rewards))
			return &pb.UseItemS2C{ErrorCode: errItemUnavailable, Rewards: []*pb.Reward{}}, nil, nil
		}
		if h.store.PlayerItemCount(uid, id) < 1 {
			return &pb.UseItemS2C{ErrorCode: errItemInsufficient, Rewards: []*pb.Reward{}}, nil, nil
		}
		log.Printf("[ITEM] uid=%d 预览自选箱 %d → %d 条候选（零扣减）", uid, id, len(preview))
		return &pb.UseItemS2C{
			ErrorCode: int32(pb.ErrorEnum_ErrorEnum_Success),
			Rewards:   preview,
		}, nil, nil
	}

	// 4. 非 10022 主动使用物（usageRules=0/4、14001 生日券走 10014、60000096 空池测试箱等）
	if id == 14001 || (list.UsageRules != 1 && list.UsageRules != 2 && list.UsageRules != 3) {
		log.Printf("[ITEM] uid=%d 使用失败：道具 %d usageRules=%d（非 10022 开箱消耗品）", uid, id, list.UsageRules)
		return &pb.UseItemS2C{ErrorCode: errItemUnavailable, Rewards: []*pb.Reward{}}, nil, nil
	}

	pools, ready := h.chestPoolsReady(id, list)
	if !ready {
		log.Printf("[ITEM] uid=%d 使用失败：道具 %d 的奖励组 %v 无法完整展开（缺池或含不可发放悬空行）",
			uid, id, []int32(list.Rewards))
		return &pb.UseItemS2C{ErrorCode: errItemUnavailable, Rewards: []*pb.Reward{}}, nil, nil
	}

	rnd := mathrand.New(mathrand.NewSource(time.Now().UnixNano()))
	grant, enough, err := h.store.OpenChestAtomic(uid, id, num, pools, h.cfg, rnd)
	if err != nil {
		log.Printf("[ITEM] uid=%d 开箱失败：道具 %d × %d err=%v", uid, id, num, err)
		return &pb.UseItemS2C{ErrorCode: errItemUnavailable, Rewards: []*pb.Reward{}}, nil, err
	}
	if !enough {
		log.Printf("[ITEM] uid=%d 使用失败：道具 %d 数量不足 need=%d have=%d",
			uid, id, num, h.store.PlayerItemCount(uid, id))
		return &pb.UseItemS2C{ErrorCode: errItemInsufficient, Rewards: []*pb.Reward{}}, nil, nil
	}

	equips := make([]*pb.Equip, 0, len(grant.Equips))
	for _, e := range grant.Equips {
		if e == nil {
			continue
		}
		equips = append(equips, storage.EquipToPb(e))
	}
	mode := "随机"
	if h.cfg.ItemBoxGrantsWholePool(id) {
		mode = "整套"
	}
	log.Printf("[ITEM] uid=%d 使用道具 %d × %d → 发放 %d 条奖励（装备 %d 件）池=%v 口径=%s",
		uid, id, num, len(grant.Rewards), len(equips), pools, mode)
	return &pb.UseItemS2C{
		ErrorCode: int32(pb.ErrorEnum_ErrorEnum_Success),
		Rewards:   grant.Rewards,
	}, equips, nil
}

func (h *ItemHandler) previewReward(defID, count int32) *pb.Reward {
	typ := int32(2)
	qual := int32(1)
	if show, ok := h.cfg.GetItemShow(defID); ok && show != nil {
		if show.Type > 0 {
			typ = show.Type
		}
		if show.Quality > 0 {
			qual = show.Quality
		}
	}
	return &pb.Reward{
		DefId:   proto.Int32(defID),
		Count:   proto.Int32(count),
		Type:    proto.Int32(typ),
		Quality: proto.Int32(qual),
	}
}

func (h *ItemHandler) selectablePreviewRewards(list *config.ItemListConfig) []*pb.Reward {
	if list == nil || len(list.Rewards) == 0 {
		return nil
	}
	var out []*pb.Reward
	for _, poolID := range []int32(list.Rewards) {
		if poolID <= 0 {
			continue
		}
		rows := h.cfg.RewardPoolRows(poolID)
		if len(rows) == 0 {
			return nil
		}
		for _, row := range rows {
			if row == nil || row.RewardID <= 0 || row.RewardValue <= 0 {
				continue
			}
			if !h.store.IsDeliverableRewardID(row.RewardID, h.cfg) {
				return nil
			}
			out = append(out, h.previewReward(row.RewardID, row.RewardValue))
		}
	}
	return out
}

// chestPoolsReady 做开箱前的整池完整性预检（AGENTS.md §1.6）：
//   - 每个引用池都必须在 RewardpoolData_Xls 中存在且有行；
//   - 池内每条非零 row.RewardID > 0 的行都必须可由权威路由器交付（允许 row.RewardID == 0 空掉落槽）；
//   - 整个箱子至少存在一条 row.RewardID > 0 的可交付奖励行。
//
// 任一项不满足即前置返回 false → 10022 回 23001 且零扣箱。
func (h *ItemHandler) chestPoolsReady(id int32, list *config.ItemListConfig) ([]int32, bool) {
	pools := make([]int32, 0, len(list.Rewards))
	usable := false
	for _, poolID := range []int32(list.Rewards) {
		if poolID <= 0 {
			continue
		}
		rows := h.cfg.RewardPoolRows(poolID)
		if len(rows) == 0 {
			log.Printf("[ITEM] 道具 %d 奖励组 %d 缺失：拒绝开箱", id, poolID)
			return nil, false
		}
		poolHasValid := false
		for _, row := range rows {
			if row == nil {
				continue
			}
			if row.RewardID == 0 || (row.RewardID > 0 && row.RewardValue == 0 && h.store.IsDeliverableRewardID(row.RewardID, h.cfg)) {
				poolHasValid = true
				continue
			}
			if row.RewardID < 0 || row.RewardValue <= 0 || !h.store.IsDeliverableRewardID(row.RewardID, h.cfg) {
				log.Printf("[ITEM] 道具 %d 奖励组 %d 含不可发放悬空目标 id=%d val=%d：拒绝开箱", id, poolID, row.RewardID, row.RewardValue)
				return nil, false
			}
			poolHasValid = true
			usable = true
		}
		if !poolHasValid {
			return nil, false
		}
		pools = append(pools, poolID)
	}
	if len(pools) == 0 || !usable {
		log.Printf("[ITEM] 道具 %d 奖励组预检未通过：pools=%v usable=%v", id, pools, usable)
		return nil, false
	}
	return pools, true
}
