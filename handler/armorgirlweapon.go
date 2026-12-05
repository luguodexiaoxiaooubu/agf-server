package handler

import (
	"server/config"
	"server/game"
	"server/model"
	"server/pb"
	"server/storage"
)

// ArmorGirlWeaponHandler 处理专属武装拥有状态族
type ArmorGirlWeaponHandler struct {
	store *storage.Store
}

// NewArmorGirlWeaponHandler creates an ArmorGirlWeaponHandler.
func NewArmorGirlWeaponHandler(store *storage.Store) *ArmorGirlWeaponHandler {
	return &ArmorGirlWeaponHandler{
		store: store,
	}
}

// BuildAllArmorGirlWeaponPush (CmdID 4043) 生成该玩家全量专属武装推送字节。
// 无拥有状态时返回空字节（调用方跳过推送，不伪造数据）。
func (h *ArmorGirlWeaponHandler) BuildAllArmorGirlWeaponPush(uid int32) ([]byte, error) {
	weapons := h.store.GetPlayerArmorGirlWeapons(uid)
	return pb.MarshalArmorGirlWeaponPush(game.ArmorGirlWeaponsToWire(weapons))
}

// ArmorGirlWeaponLevelUpReq 对应 CmdID 4044 请求结构
type ArmorGirlWeaponLevelUpReq struct {
	ID int32 // 战姬 GUID (agGUID)
}

// ArmorGirlWeaponLevelUpRsp 对应 CmdID 4044 响应结构
type ArmorGirlWeaponLevelUpRsp struct {
	ErrorCode       int32
	ArmorGirlWeapon *model.ArmorGirlWeapon
	ArmorGirl       *model.ArmorGirl
	ArmorGirlInfo   *pb.ArmorGirlInfo
}

func (h *ArmorGirlWeaponHandler) buildLevelUpSuccessRsp(uid, agGUID int32, weapon *model.ArmorGirlWeapon, fallbackAG *model.ArmorGirl) *ArmorGirlWeaponLevelUpRsp {
	ag := fallbackAG
	if refreshed, ok := h.store.FindPlayerArmorGirl(uid, agGUID); ok && refreshed != nil {
		ag = refreshed
	}
	agInfo, _ := h.store.ArmorGirlInfoByGUID(uid, agGUID)
	return &ArmorGirlWeaponLevelUpRsp{
		ErrorCode:       int32(pb.Err_Success),
		ArmorGirlWeapon: weapon,
		ArmorGirl:       ag,
		ArmorGirlInfo:   agInfo,
	}
}

// findWeaponConfigByAgID 在 ExclusiveweaponData 中根据战姬 TableID 匹配专武配置
func findWeaponConfigByAgID(cfg *config.ConfigManager, agTableID int32) *config.ExclusiveWeaponConfig {
	if cfg == nil {
		return nil
	}
	w, ok := cfg.GetExclusiveWeaponByAgID(agTableID)
	if !ok {
		return nil
	}
	return w
}

func weaponUpgradeCost(costID int32) *config.ItemCostConfig {
	if costID <= 0 {
		return nil
	}
	growth, err := config.GetAGGrowth()
	if err != nil || growth == nil {
		return nil
	}
	cost, ok := growth.ItemCost(costID)
	if !ok {
		return nil
	}
	return cost
}

func exclusiveWeaponUnlockAllowed(cfg *config.ConfigManager, ag *model.ArmorGirl) int32 {
	if cfg == nil || ag == nil {
		return int32(pb.Err_ParamError)
	}
	if scOpen, ok := cfg.GetSystemConfig(99900216); ok && scOpen != nil && scOpen.Data1Int() != 1 {
		return int32(pb.ErrorEnum_ErrorEnum_ARMOR_GIRL_WEAPON_NOT_UNLOCK)
	}
	reqAwake := int32(5)
	if sc, ok := cfg.GetSystemConfig(99900190); ok && sc != nil && sc.Data1Int() > 0 {
		reqAwake = sc.Data1Int()
	}
	if ag.AwakeLevel < reqAwake {
		return int32(pb.ErrorEnum_ErrorEnum_ARMOR_GIRL_WEAPON_NOT_UNLOCK)
	}
	return 0
}

// HandleArmorGirlWeaponLevelUp (MsgID: 4044) 处理战姬专属武器升级与0级解锁。
//
// 客户端依据：
//   - RequestCenter.SendMsg_ArmorGirlWeaponLevelUp(id) (RequestCenter.lua:1858-1862)
//   - UIAGInfo_EquipTabCtrl.RefreshExclusiveWeapon / ExclusiveWeaponManager.GetUnlockItemEnough
//     (Systemconfig 99900190.data1 = 5 科技/觉醒等级前置条件；99900216.data1 = 1 专武开关)
//   - UIExclusiveWeaponIntensifyCtrl.OnArmorGirlWeaponLevelUpCallBack (UIExclusiveWeaponIntensifyCtrl.lua:247-269)
//   - DataManager.OnArmorGirlWeaponLevelUp (DataManager.lua:5521-5534)
//   - ExclusiveWeaponData:InitData (ExclusiveWeaponData.lua:9-18)
func (h *ArmorGirlWeaponHandler) HandleArmorGirlWeaponLevelUp(uid int32, req *ArmorGirlWeaponLevelUpReq) *ArmorGirlWeaponLevelUpRsp {
	if req == nil || req.ID <= 0 {
		return &ArmorGirlWeaponLevelUpRsp{ErrorCode: int32(pb.Err_ParamError)}
	}

	// 1. 战姬归属与存在性校验（使用真实的 ag.TableID）
	ag, ok := h.store.FindPlayerArmorGirl(uid, req.ID)
	if !ok || ag == nil {
		ag, ok = h.store.GetArmorGirl(uid, req.ID)
		if !ok || ag == nil {
			return &ArmorGirlWeaponLevelUpRsp{ErrorCode: int32(pb.ErrorEnum_ErrorEnum_ArmorGirlIsNull)}
		}
	}

	cfg := config.GetConfigManager()
	if cfg == nil {
		return &ArmorGirlWeaponLevelUpRsp{ErrorCode: int32(pb.Err_ParamError)}
	}

	// 2. 获取当前战姬专属武器状态
	weapon, exists := h.store.GetArmorGirlWeapon(uid, req.ID)

	if !exists || weapon == nil {
		// --- 0级解锁分支 ---
		ewCfg := findWeaponConfigByAgID(cfg, ag.TableID)
		if ewCfg == nil || ewCfg.LevelLink <= 0 || ewCfg.LevelUnlock <= 0 {
			return &ArmorGirlWeaponLevelUpRsp{ErrorCode: int32(pb.ErrorEnum_ErrorEnum_ARMOR_GIRL_WEAPON_NOT_UNLOCK)}
		}
		if code := exclusiveWeaponUnlockAllowed(cfg, ag); code != 0 {
			return &ArmorGirlWeaponLevelUpRsp{ErrorCode: code}
		}
		initLevelID := ewCfg.LevelLink
		initUnlockID := ewCfg.LevelUnlock

		levelRow, rOk := cfg.GetExclusiveWeaponLevel(initLevelID)
		if !rOk || levelRow == nil || levelRow.CostID <= 0 {
			return &ArmorGirlWeaponLevelUpRsp{ErrorCode: int32(pb.Err_ParamError)}
		}
		if unlockRow, uOk := config.GetExclusiveWeaponLevelUnlock(initUnlockID); !uOk || unlockRow == nil {
			return &ArmorGirlWeaponLevelUpRsp{ErrorCode: int32(pb.Err_ParamError)}
		}
		cost := weaponUpgradeCost(levelRow.CostID)
		if cost == nil {
			return &ArmorGirlWeaponLevelUpRsp{ErrorCode: int32(pb.Err_ParamError)}
		}

		newWeapon := &model.ArmorGirlWeapon{
			ID:            req.ID,
			WeaponID:      ewCfg.ID,
			LevelID:       initLevelID,
			LevelUnlockID: initUnlockID,
		}

		if code := h.store.CommitArmorGirlWeaponUpgradeWithCode(uid, req.ID, ag.TableID, nil, newWeapon, cost); code != 0 {
			return &ArmorGirlWeaponLevelUpRsp{ErrorCode: code}
		}

		return h.buildLevelUpSuccessRsp(uid, req.ID, newWeapon, ag)
	}

	// --- 升级推进分支 ---
	currentRow, rOk := cfg.GetExclusiveWeaponLevel(weapon.LevelID)
	if !rOk || currentRow == nil {
		return &ArmorGirlWeaponLevelUpRsp{ErrorCode: int32(pb.Err_ParamError)}
	}
	curUnlockRow, uOk := config.GetExclusiveWeaponLevelUnlock(weapon.LevelUnlockID)
	if !uOk || curUnlockRow == nil {
		return &ArmorGirlWeaponLevelUpRsp{ErrorCode: int32(pb.Err_ParamError)}
	}
	if currentRow.NextLevelID <= 0 || currentRow.Level >= curUnlockRow.LevelMax {
		return &ArmorGirlWeaponLevelUpRsp{ErrorCode: int32(pb.ErrorEnum_ErrorEnum_ARMOR_GIRL_WEAPON_LEVEL_ERROR)}
	}
	nextLevelID := currentRow.NextLevelID
	nextRow, nOk := cfg.GetExclusiveWeaponLevel(nextLevelID)
	if !nOk || nextRow == nil || nextRow.CostID <= 0 {
		return &ArmorGirlWeaponLevelUpRsp{ErrorCode: int32(pb.Err_ParamError)}
	}
	if nextRow.Level > curUnlockRow.LevelMax {
		return &ArmorGirlWeaponLevelUpRsp{ErrorCode: int32(pb.ErrorEnum_ErrorEnum_ARMOR_GIRL_WEAPON_LEVEL_ERROR)}
	}
	cost := weaponUpgradeCost(nextRow.CostID)
	if cost == nil {
		return &ArmorGirlWeaponLevelUpRsp{ErrorCode: int32(pb.Err_ParamError)}
	}

	upWeapon := &model.ArmorGirlWeapon{
		ID:            weapon.ID,
		WeaponID:      weapon.WeaponID,
		LevelID:       nextLevelID,
		LevelUnlockID: weapon.LevelUnlockID,
	}

	if code := h.store.CommitArmorGirlWeaponUpgradeWithCode(uid, req.ID, ag.TableID, weapon, upWeapon, cost); code != 0 {
		return &ArmorGirlWeaponLevelUpRsp{ErrorCode: code}
	}

	return h.buildLevelUpSuccessRsp(uid, req.ID, upWeapon, ag)
}

// HandleArmorGirlWeaponLevelUpSync 是 4044 的同步携带版：快照→复用既有单返回
// 业务→成功时差分产出 HandlerSync（货币/道具均为变更后值，耗尽为0的条目保留）。
// 既有 HandleArmorGirlWeaponLevelUp 签名保持不变（旧业务单测不受影响）；TCP 接线
// 走本函数拿 sync 显式推 10011（道具增量不走 handleConn 统一货币快照）。
func (h *ArmorGirlWeaponHandler) HandleArmorGirlWeaponLevelUpSync(uid int32, req *ArmorGirlWeaponLevelUpReq) (*ArmorGirlWeaponLevelUpRsp, *HandlerSync) {
	before := takeSyncSnapshot(h.store, uid)
	rsp := h.HandleArmorGirlWeaponLevelUp(uid, req)
	if rsp == nil || rsp.ErrorCode != int32(pb.Err_Success) {
		return rsp, nil
	}
	return rsp, before.diff(h.store, uid)
}

// ArmorGirlWeaponLevelUnlockUpReq 对应 CmdID 4045 请求结构
type ArmorGirlWeaponLevelUnlockUpReq struct {
	ID int32 // 战姬 GUID (agGUID)
}

// ArmorGirlWeaponLevelUnlockUpRsp 对应 CmdID 4045 响应结构
type ArmorGirlWeaponLevelUnlockUpRsp struct {
	ErrorCode       int32
	ArmorGirlWeapon *model.ArmorGirlWeapon
	ArmorGirl       *model.ArmorGirl
}

// HandleArmorGirlWeaponLevelUnlockUp (MsgID: 4045) 处理战姬专属武器最高等级突破。
//
// 客户端依据：
//   - RequestCenter.SendMsg_ArmorGirlWeaponLevelUnlockUp(id) (RequestCenter.lua:1865-1869)
//   - ExclusiveWeaponManager.GetCloneExclusiveWeaponBreakData (ExclusiveWeaponManager.lua:75-89)
//   - UIExclusiveWeaponBreakCtrl.InitMoneyCost (UIExclusiveWeaponBreakCtrl.lua:80-98)
//   - UIExclusiveWeaponBreakCtrl.OnArmorGirlWeaponLevelUnlockUpCallBack (UIExclusiveWeaponBreakCtrl.lua:166-174)
//   - DataManager.OnArmorGirlWeaponLevelUnlockUp (DataManager.lua:5533-5545)
//
// 业务纪律：
//  1. 门控前置：参数非法（ID <= 0）或未持有目标战姬/未持有专武直接拒绝（零改动），返回 Err_ParamError；
//  2. 突破推进：以当前 LevelUnlockID 匹配 ExclusiveweaponlevelunlockData 当前行，读取 nextLevelMax 作为目标段位 ID；
//  3. 封顶与缺配置拦截：当前行缺失、nextLevelMax == 0（已达最高突破段位封顶）、目标段位行缺失或其 CostID <= 0 均前置拒绝（零改动），返回 Err_ParamError；
//  4. 真实扣费：按目标段位行显式 CostID 检索 ItemcostData，费用不足时零改动拒绝；
//  5. 状态持久化：将资源与武器状态一并提交；
//  6. 成功返回：ErrorCode 为 pb.Err_Success (9)，携带完整更新后的 ArmorGirlWeapon 与 ArmorGirl。
func (h *ArmorGirlWeaponHandler) HandleArmorGirlWeaponLevelUnlockUp(uid int32, req *ArmorGirlWeaponLevelUnlockUpReq) *ArmorGirlWeaponLevelUnlockUpRsp {
	if req == nil || req.ID <= 0 {
		return &ArmorGirlWeaponLevelUnlockUpRsp{ErrorCode: int32(pb.Err_ParamError)}
	}

	// 1. 战姬与玩家校验
	ag, ok := h.store.FindPlayerArmorGirl(uid, req.ID)
	if !ok || ag == nil {
		ag, ok = h.store.GetArmorGirl(uid, req.ID)
		if !ok || ag == nil {
			return &ArmorGirlWeaponLevelUnlockUpRsp{ErrorCode: int32(pb.ErrorEnum_ErrorEnum_ArmorGirlIsNull)}
		}
	}

	// 2. 检查是否持有专属武器（未解锁专武无法直接突破）
	weapon, exists := h.store.GetArmorGirlWeapon(uid, req.ID)
	if !exists || weapon == nil {
		return &ArmorGirlWeaponLevelUnlockUpRsp{ErrorCode: int32(pb.ErrorEnum_ErrorEnum_ARMOR_GIRL_WEAPON_NOT_UNLOCK)}
	}

	// 3. 计算下一突破阶段、校验当前已达当前段位等级上限及对应显式 costID
	curUnlockRow, curOk := config.GetExclusiveWeaponLevelUnlock(weapon.LevelUnlockID)
	if !curOk || curUnlockRow == nil {
		return &ArmorGirlWeaponLevelUnlockUpRsp{ErrorCode: int32(pb.Err_ParamError)}
	}
	nextUnlockID := curUnlockRow.NextLevelMax
	if nextUnlockID <= 0 {
		// 已达最高突破段位（封顶）
		return &ArmorGirlWeaponLevelUnlockUpRsp{ErrorCode: int32(pb.ErrorEnum_ErrorEnum_ARMOR_GIRL_WEAPON_LEVEL_ERROR)}
	}
	cfg := config.GetConfigManager()
	if cfg == nil {
		return &ArmorGirlWeaponLevelUnlockUpRsp{ErrorCode: int32(pb.Err_ParamError)}
	}
	curLevelRow, lvOk := cfg.GetExclusiveWeaponLevel(weapon.LevelID)
	if !lvOk || curLevelRow == nil {
		return &ArmorGirlWeaponLevelUnlockUpRsp{ErrorCode: int32(pb.Err_ParamError)}
	}
	if curLevelRow.Level < curUnlockRow.LevelMax {
		return &ArmorGirlWeaponLevelUnlockUpRsp{ErrorCode: int32(pb.ErrorEnum_ErrorEnum_ARMOR_GIRL_WEAPON_LEVEL_ERROR)}
	}
	targetUnlockRow, targetOk := config.GetExclusiveWeaponLevelUnlock(nextUnlockID)
	if !targetOk || targetUnlockRow == nil {
		return &ArmorGirlWeaponLevelUnlockUpRsp{ErrorCode: int32(pb.Err_ParamError)}
	}
	if targetUnlockRow.LevelMax <= curUnlockRow.LevelMax {
		return &ArmorGirlWeaponLevelUnlockUpRsp{ErrorCode: int32(pb.ErrorEnum_ErrorEnum_ARMOR_GIRL_WEAPON_LEVEL_ERROR)}
	}
	costID := targetUnlockRow.CostID
	if costID <= 0 {
		return &ArmorGirlWeaponLevelUnlockUpRsp{ErrorCode: int32(pb.Err_ParamError)}
	}
	cost := weaponUpgradeCost(costID)
	if cost == nil {
		return &ArmorGirlWeaponLevelUnlockUpRsp{ErrorCode: int32(pb.Err_ParamError)}
	}

	// 4. 提交材料扣除与武器突破。
	breakWeapon := &model.ArmorGirlWeapon{
		ID:            weapon.ID,
		WeaponID:      weapon.WeaponID,
		LevelID:       weapon.LevelID,
		LevelUnlockID: nextUnlockID,
	}

	if code := h.store.CommitArmorGirlWeaponUpgradeWithCode(uid, req.ID, ag.TableID, weapon, breakWeapon, cost); code != 0 {
		return &ArmorGirlWeaponLevelUnlockUpRsp{ErrorCode: code}
	}

	return &ArmorGirlWeaponLevelUnlockUpRsp{
		ErrorCode:       int32(pb.Err_Success),
		ArmorGirlWeapon: breakWeapon,
		ArmorGirl:       ag,
	}
}

// HandleArmorGirlWeaponLevelUnlockUpSync 是 4045 的同步携带版：快照→复用既有单返回
// 业务→成功时差分产出 HandlerSync（货币/道具均为变更后值，耗尽为0的条目保留）。
// 既有 HandleArmorGirlWeaponLevelUnlockUp 签名保持不变（旧业务单测不受影响）；TCP 接线
// 走本函数拿 sync 显式推 10011（道具增量不走 handleConn 统一货币快照）。
func (h *ArmorGirlWeaponHandler) HandleArmorGirlWeaponLevelUnlockUpSync(uid int32, req *ArmorGirlWeaponLevelUnlockUpReq) (*ArmorGirlWeaponLevelUnlockUpRsp, *HandlerSync) {
	before := takeSyncSnapshot(h.store, uid)
	rsp := h.HandleArmorGirlWeaponLevelUnlockUp(uid, req)
	if rsp == nil || rsp.ErrorCode != int32(pb.Err_Success) {
		return rsp, nil
	}
	return rsp, before.diff(h.store, uid)
}
