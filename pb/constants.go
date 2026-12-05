package pb

const (
	Cmd_KickPlayer            = CmdEnum_CmdEnum_KickPlayer
	Cmd_Error                 = CmdEnum_CmdEnum_Error
	Cmd_HeartBeat             = CmdEnum_CmdEnum_HeartBeat
	Cmd_SocketLogin           = CmdEnum_CmdEnum_SocketLogin
	Cmd_EnterSection          = CmdEnum_CmdEnum_EnterSection     // 6001
	Cmd_EnterSectionAlias     = 5005                             // 5005
	Cmd_ChatMessage           = CmdEnum_CmdEnum_ChatMessage      // 5002
	Cmd_SyncData              = CmdEnum_CmdEnum_SyncData         // 10032
	Cmd_Refresh               = CmdEnum_CmdEnum_Refresh          // 50015
	Cmd_UnLockPlot            = CmdEnum_CmdEnum_UnLockPlot       // 6011
	Cmd_UnLockPlotAlias       = 5021                             // 5021
	Cmd_UnLockDictionary      = CmdEnum_CmdEnum_UnLockDictionary // 6010
	Cmd_UnLockDictionaryAlias = 5022                             // 5022
	Cmd_Move                  = CmdEnum_CmdEnum_Move             // 6002
	Cmd_MapEvent              = CmdEnum_CmdEnum_MapEvent         // 6003
	Cmd_FightStart            = CmdEnum_CmdEnum_FightStart       // 6004
	Cmd_Transmit              = CmdEnum_CmdEnum_Transmit         // 6012
	Cmd_BattleStart           = CmdEnum_CmdEnum_BattleStart      // 6013
	Cmd_BattleStartPush       = CmdEnum_CmdEnum_BattleStartPush  // 6014
	Cmd_RoundStart            = CmdEnum_CmdEnum_RoundStart       // 6015
	Cmd_RoundStartPush        = CmdEnum_CmdEnum_RoundStartPush   // 6016
	Cmd_RoundSkill            = CmdEnum_CmdEnum_RoundSkill       // 6017
	Cmd_RoundSkillPush        = CmdEnum_CmdEnum_RoundSkillPush   // 6018
	Cmd_RoundEnd              = CmdEnum_CmdEnum_RoundEnd         // 6019
	Cmd_RoundEndPush          = CmdEnum_CmdEnum_RoundEndPush     // 6020
	Cmd_BattleEndPush         = CmdEnum_CmdEnum_BattleEndPush    // 6021
	// 6030：服务端单方面宣布「本次代理作战结束」，客户端收到即 EndOnHook()。
	Cmd_OfflineBattleEndPush = CmdEnum_CmdEnum_OfflineBattleEndPush
	Cmd_ForceEndPush         = 6024 // 6024
	Cmd_PlayerLogin          = CmdEnum_CmdEnum_PlayerLogin
	Cmd_PlayerRegist         = CmdEnum_CmdEnum_PlayerRegist
	Cmd_PlayerLoginGetInfo   = CmdEnum_CmdEnum_PlayerLoginGetInfo
	Cmd_RandomName           = CmdEnum_CmdEnum_RandomName
	Cmd_CheckName            = CmdEnum_CmdEnum_CheckName
	Cmd_RedPointPush         = CmdEnum_CmdEnum_RedPointPush
	Cmd_FunctionPush         = 10023
	Cmd_CDKEYSet             = 10024
	Cmd_CDKEYCheck           = 10025
	Cmd_ModuleRefreshPush    = 10112
	Cmd_PlotSkip             = 10035 // PlayerPlotSkip (video/text skip during drama queue)

	// PVE & Battle System MsgIDs (Module 03)
	Cmd_ChoiceSection        = CmdEnum_CmdEnum_ChoiceSection        // 2002
	Cmd_SettleAccounts       = CmdEnum_CmdEnum_SettleAccounts       // 2003
	Cmd_SettleSpecialSection = CmdEnum_CmdEnum_SettleSpecialSection // 2010
	Cmd_Pve                  = CmdEnum_CmdEnum_Pve                  // 2005
	Cmd_PvePush              = CmdEnum_CmdEnum_PvePush              // 2006
	Cmd_GetChestReward       = CmdEnum_CmdEnum_GetChestReward       // 2007
	Cmd_ChapterListPush      = CmdEnum_CmdEnum_ChapterListPush      // 2008
	Cmd_RaidSpire            = CmdEnum_CmdEnum_RaidSpire            // 2011
	Cmd_SkipReward           = CmdEnum_CmdEnum_SkipReward           // 2013
	Cmd_GetMopUpReward       = CmdEnum_CmdEnum_GetMopUpReward       // 16001

	// t5 猫球难题（日常作战 id=10 / FunctionopenData 46）。CmdID 真源
	// client_dump/protos/CmdDefine.proto:470-477，客户端发送端见
	// client_dump/lua/Logic/RequestCenter.lua:2586-2653。
	Cmd_GetCatEquipAG           = CmdEnum_CmdEnum_GetCatEquipAG           // 320000
	Cmd_SaveCatBallEquipAG      = CmdEnum_CmdEnum_SaveCatBallEquipAG      // 320001
	Cmd_ExtraBuy                = CmdEnum_CmdEnum_ExtraBuy                // 320002
	Cmd_GetCurProblem           = CmdEnum_CmdEnum_GetCurProblem           // 320003
	Cmd_CatBallChoiceSection    = CmdEnum_CmdEnum_CatBallChoiceSection    // 320004
	Cmd_CatBallSettleAccounts   = CmdEnum_CmdEnum_CatBallSettleAccounts   // 320005
	Cmd_GetWinCountReward       = CmdEnum_CmdEnum_GetWinCountReward       // 320006
	Cmd_CatBallSkipCouponSettle = CmdEnum_CmdEnum_CatBallSkipCouponSettle // 320007

	Err_Success          = ErrorEnum_ErrorEnum_Success          // 9
	Err_NewPlayer        = ErrorEnum_ErrorEnum_NewPlayer        // 1
	Err_TokenError       = ErrorEnum_ErrorEnum_TokenError       // 1000
	Err_PlayerExists     = ErrorEnum_ErrorEnum_PlayerExists     // 10001
	Err_NameIncompatible = ErrorEnum_ErrorEnum_NameIncompatible // 10003
	Err_NameHasBlackWord = ErrorEnum_ErrorEnum_NameHasBlackWord // 10055
	Err_BlackList        = ErrorEnum_ErrorEnum_BlackList        // 3
	// CmdID 4006 装备强化相关错误码
	Err_EquipIsNull      = ErrorEnum_ErrorEnum_EquipIsNull      // 4009 装备不存在
	Err_EquipHasBeenWorn = ErrorEnum_ErrorEnum_EquipHasBeenWorn // 4010 装备已穿戴
	Err_EquipStoneNull   = ErrorEnum_ErrorEnum_EquipStoneNull   // 4019 强化石不存在/不足
	Err_EquipTableNull   = ErrorEnum_ErrorEnum_EquipTableNull   // 4020 装备表行不存在
	Err_Locked           = ErrorEnum_ErrorEnum_Locked           // 1006 目标已锁定
	Err_NoGold           = ErrorEnum_ErrorEnum_NoGold           // 7005 金币不足
	// t101 家园族：参数非法（请求体解析失败 / 房间或点位不存在）。
	// 复用 1008 InsufficientToConsume 的语义不符，故用 1001 通用系统错误等价物
	// —— 客户端所有 CallBack 只判 errorCode == Success，非 Success 一律走错误提示。
	Err_ParamError = ErrorEnum_ErrorEnum_SysError // 1001 参数/状态非法
	// t11 家园族：费用不足（金币/钻石/材料任一不够）。客户端所有 CallBack 只判
	// errorCode == Success，非 Success 一律走错误提示，故用 1008 精确语义。
	Err_Insufficient = ErrorEnum_ErrorEnum_InsufficientToConsume // 1008 消耗不足

	// t5 猫球难题专用错误码（真源 server/pb/ErrorDefine.pb.go:308-317）。
	// 客户端 UICatBallProblemCtrl.lua:604-607 的四个 CallBack 只判
	// errorCode == Success，非 Success 走统一错误提示，因此只需语义正确。
	Err_CatBallDefaultUsed      = ErrorEnum_ErrorEnum_CatBallDefaultUsed      // 31001
	Err_CatBallExtraBuyNumLimit = ErrorEnum_ErrorEnum_CatBallExtraBuyNumLimit // 31003
	Err_CatBallNotOpen          = ErrorEnum_ErrorEnum_CatBallNotOpen          // 31004
	Err_WinCountNotEnough       = ErrorEnum_ErrorEnum_WinCountNotEnough       // 31005
	Err_NotPassCurProblem       = ErrorEnum_ErrorEnum_NotPassCurProblem       // 31008
	Err_SkipCouponNotEnough     = ErrorEnum_ErrorEnum_SkipCouponNotEnough     // 31009
	Err_CostNotEnough           = ErrorEnum_ErrorEnum_CostNotEnough           // 320002
)
