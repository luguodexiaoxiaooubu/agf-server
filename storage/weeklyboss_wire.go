package storage

// ============================================================================
// t12 异化航点：缺失字段的 wire 注入
//
// 【为什么需要这个文件】
// server/proto/PveAndTask.proto:377 的 message WeeklyBoss 与客户端
// client_dump/protos/Msg.proto:507 同号同类型，但服务端这份是**子集**：
//   server WaypointLevel  { required int32 id = 1; required bool clear = 2; }
//   client WaypointLevel  { id=1; clear=2; required int32 buffId=3;
//                           required int32 buffTarget=4; required int32 lId=5; }
//   server RecommendAG    { required int32 id = 1; }
//   client RecommendAG    { required int32 agId = 1; required int32 buffId = 2; }
// 宿主没有 protoc（只有 protoc-gen-go），无法重新生成 pb 并保留既有生成物，
// 因此按仓库既定手法（docs/agent_cache/module_notes/buff_kernel.md:110、
// server/combat/buff.go:11-17、server/handler/pve_special.go:89-120）用
// protobuf-go 的 unknown-field 注入补齐客户端需要的字段。
//
// 【不可省略性 —— 客户端对这几个字段没有 nil 守卫】
//   - UIWeekBossCtrl.lua:603-606 Showchapter：
//       sectionData = PveDataManager.GetWeeklyBossWayPointLevelById(levelId)
//       buffData    = BuffstateData_Xls.GetExcelData(sectionData.buffId)
//       itemShowData= ItemshowData_Xls.GetExcelData(buffData.buffItemShow)
//       I18n "weeklyboss_randombuff_type_"..sectionData.buffTarget
//     缺 buffId ⇒ BuffstateData 返回 nil ⇒ .buffItemShow 索引 nil 崩。
//   - UIWeekBossCtrl.lua:491-498 ShowEnemy：
//       local agId = m_RecommendAGList[index].agId
//       BuffseverData_Xls.GetExcelData(m_RecommendAGList[index].buffId)
//     缺 agId/buffId ⇒ 与 2026-11-05 21:50 实机崩溃
//     （client_runtime.log:1974 的 ":492: attempt to index a nil value"）同型。
//   - lId（field 5）：客户端 Msg_pb.lua:3903 声明了 WAYPOINTLEVEL_LID_FIELD，
//     但全仓 UI/Data 层无任何读取点 ⇒ 仍需填充（proto2 required，缺字段的
//     子消息在 Lua protobuf 解码时会被判为不完整），值取本关注入的因子 id 的
//     关卡归属键：与 buffId 同源，保证「有 buffId 就有 lId」。
//
// 字段号常量与 pb 的 t12 守护测试对齐（见 storage/weeklyboss_wire_test.go），
// 改 pb 或改客户端 proto 时测试会先失败。
// ============================================================================

import (
	"google.golang.org/protobuf/proto"
	"server/config"
	"server/pb"
)

// buildWeeklyBossWaypoint 组装一个 waypointLevel 条目。
//
// id/clear 走 pb 原生字段（服务端与客户端同号同义，1/2），
// buffId/buffTarget/lId 走 unknown-field 注入（服务端 pb 无这三个字段）。
//
// buffID/buffTarget 必须来自真源：
//   - buffId   ∈ 异化因子全集（ItemshowData 中 name=="异化因子" 的 75 条，
//     且每一条都在 BuffstateData_Xls 里以 buffItemShow=自身 命中）
//   - buffTarget ∈ {21,22,23}，即 I18n weeklyboss_randombuff_type_21/22/23
//     【我方生效】/【敌方生效】/【双方生效】（I18nData_Xls_1.lua:11763-11765）
//
// 取不到（配表缺失）时**不注入**：宁可让客户端显示旧值，也不发明 id 让
// BuffstateData 查空后崩。调用方会据 ok 记日志。
func buildWeeklyBossWaypoint(cfg *config.ConfigManager, levelID int32, clear bool, weekIndex int32) (*pb.WaypointLevel, bool) {
	wp := &pb.WaypointLevel{}
	id := levelID
	c := clear
	wp.Id = &id
	wp.Clear = &c

	factorID, ok := int32(0), false
	if cfg != nil {
		factorID, ok = cfg.WeeklyBossFactorPick(levelID, weekIndex)
	}
	if !ok || factorID <= 0 {
		return wp, false
	}
	target := cfg.WeeklyBossFactorTarget(factorID)

	wp.BuffId = proto.Int32(factorID)
	wp.BuffTarget = proto.Int32(target)
	// lId：客户端 proto 声明了但没有消费点；填本关 id 保证 required 字段非空
	// 且与 waypointLevel.id 可对照（不放因子 id，避免与 buffId 混淆）。
	wp.LId = proto.Int32(levelID)
	return wp, true
}

// buildWeeklyBossRecommendAG 组装一个 recommendAG 条目。
//
// 【字段号歧义警告】服务端 pb 的 RecommendAG 只有 field 1，名字是 id；
// 客户端 field 1 的名字是 agId —— 语义相同（都是战姬 TableID），因此直接填
// pb.Id 即可被客户端读成 agId。真正缺失的是 field 2 buffId（客户端
// ShowEnemy :496 用它查 BuffseverData_Xls 显示 WeekUp 百分比），必须注入。
//
// buffID 取 WeeklybossrecommendData_Xls.buff（实测 id1/2/3 = 50900164/5/6，
// 三行都在 BuffseverData_Xls 且 prop=atk、propVal=300 ⇒ 显示 30%）。
func buildWeeklyBossRecommendAG(agID, buffID int32) *pb.RecommendAG {
	out := &pb.RecommendAG{}
	id := agID
	out.Id = &id
	out.BuffId = proto.Int32(buffID)
	return out
}
