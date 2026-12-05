package storage

import (
	"time"

	"server/config"
)

// t11 特别接待室（雇佣 UIHire，270001）进度观测器。
//
// 雇佣 64 个任务的 funType 与主任务 funType 同一套口径（配表见
// server/data/config/CharactertaskData_Xls.json，由客户端配表转换而来），
// 故直接复用 task_progress.go 的 taskProgressObserved / taskProgressMaxOf，
// 不另起一套映射（t14 之前两处实现漂移的教训，见 taskProgressMaxOf 注释）。
//
// 例外只有提交类两档（taskProgressObserved 无对应 case，fail-closed 会吞进度）：
//   - funType=83 提交道具：持有量 = 背包该道具件数（parameter[0]=itemID）；
//   - funType=86 提交货币：持有量 = 金币（1001，player.Gold）或钻石
//     （其他 coinID，Diamond+VDiamond 合并，口径同客户端
//     CoinDataManager.GetCoin，见 CoinDataManager.lua:183-185）。
// 第三处例外（t5 补齐）：funType=49「升级任意战姬星级」直接读 ag_star_up 计数器。
//
// 其他无数据源的 funType 按 fail-closed 返回 observed=0（未完成），绝不谎报完成。
// t5 盘点后仍无数据源的雇佣 funType（真实缺口，不是"已下发即完成"）：
//   - 60「同盟建设中支援捐金币 N 次」（200004/300016）：guild_build.go 的建设
//     流程未记录任何任务计数器；
//   - 73「完成指定玩法 N 次」（parameter=[playType,count]，6 条：100004/100008/
//     200008/300003/400004/400008，玩法 4=捕获猫球/5=赏金任务/7=蓝雾禁区）：
//     服务端没有按玩法维度的完成计数器；
//   - 85「完成指定派遣 N 次」（parameter=[expeditionId,count]）：派遣只累加
//     全局 TaskCounterDispatch，没有按 expeditionId 分桶。
// 这三类补齐都要在战斗/派遣/公会域新增计数器生产点（跨域、共享写入），
// 按本任务边界不在 charhire 域内单方面改，已写入证据的剩余缺口表。

// CharHireObserveItem 是单个雇佣任务的观测输入（配表行精简而来）。
type CharHireObserveItem struct {
	TaskID    int32
	FunType   int32
	Parameter []int32
}

// CharHireObserveResult 是单个雇佣任务的观测结果。
type CharHireObserveResult struct {
	Observed    int32
	MaxSchedule int32
}

// ObserveCharHire 一次性观测一批雇佣任务的进度（自持写锁，单次调用单次加锁；
// 内部直读 map，不调任何自持锁方法，避免锁重入）。
func (s *Store) ObserveCharHire(uid int32, items []CharHireObserveItem) map[int32]CharHireObserveResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[int32]CharHireObserveResult, len(items))
	if len(items) == 0 {
		return out
	}
	counters := make(taskCounterSet, 8)
	for k, v := range s.taskCounters[uid] {
		counters[k] = v
	}
	facts := s.taskProgressFactsLocked(uid)
	for _, it := range items {
		if it.TaskID <= 0 {
			continue
		}
		maxSched := int32(1)
		if n := len(it.Parameter); n > 0 && it.Parameter[n-1] > 0 {
			maxSched = it.Parameter[n-1]
		}
		res := CharHireObserveResult{Observed: 0, MaxSchedule: maxSched}
		switch it.FunType {
		case 83:
			// 提交道具：持有量。parameter[0]=itemID，parameter[1]=数量（=max）。
			if len(it.Parameter) >= 2 && it.Parameter[0] > 0 {
				if bucket := s.playerItems[uid]; bucket != nil {
					if pi := bucket[it.Parameter[0]]; pi != nil && pi.Count > 0 {
						res.Observed = pi.Count
					}
				}
			}
		case 86:
			// 提交货币：parameter[0]=coinID。1001=金币，其余按钻石+VD合并。
			if len(it.Parameter) >= 2 {
				if p := s.players[uid]; p != nil {
					if it.Parameter[0] == 1001 {
						if p.Gold > int64(^uint32(0)>>1) {
							res.Observed = int32(^uint32(0) >> 1)
						} else {
							res.Observed = int32(p.Gold)
						}
					} else {
						res.Observed = p.Diamond + p.VDiamond
					}
				}
			}
		case 60:
			// 「同盟建设中支援捐金币 N 次」：parameter[0]=1 为建设提交
			// （GuildbuildData_Xls 建设语境；生产点 handler/guild_build.go 成功
			// 提交时 +1）；parameter[0]=2 的「支援他人」维度服务端尚无生产点
			// → fail-closed 0，绝不拿别的捐赠/金币余额顶替。
			if len(it.Parameter) >= 1 && it.Parameter[0] == 1 {
				res.Observed = counters[TaskCounterGuildBuild]
			}
		case 73:
			// 「完成指定玩法 N 次」：parameter[0]=Eventquestgroup id
			// （4 捕获猫球 / 5 赏金任务 / 7 专武副本=蓝雾禁区），读按组通关计数
			// （生产点 task_counter_map.go TaskEventsForBattle：真实胜利且命中
			// EventquestData 时按配表 eventQuestGroup 分桶 +1）。
			if len(it.Parameter) >= 1 && it.Parameter[0] > 0 {
				res.Observed = counters[taskCounterEventQuestWinKey(it.Parameter[0])]
			}
		case 85:
			// 「完成指定派遣 N 次」：parameter[0]=ExpeditionmissionData id
			// （12=沦陷区歼灭战），读按派遣 id 的完成计数
			// （生产点 handler/home_expedition.go 的「未完成→Settled」/归档处）。
			if len(it.Parameter) >= 1 && it.Parameter[0] > 0 {
				res.Observed = counters[taskCounterExpeditionWinKey(it.Parameter[0])]
			}
		case 49:
			// 「升级任意战姬星级 N 次」：主任务表同义条件走 funType=23 读
			// ag_star_up（task_progress.go 的 TaskCounterAgStarUp，
			// 生产点 handler/growth.go:484 在 4036 升星时 +1）；雇佣表用
			// funType=49（I18n CharacterTask_desc_100014 / _300015
			// 「升级任意战姬星级5次」）→ 同一计数器，不另立映射，
			// 避免 t14 之前"两处实现漂移"的老坑。
			res.Observed = counters[TaskCounterAgStarUp]
		default:
			cfg := &config.TaskConfig{FunType: it.FunType, Parameter: config.LooseIntList(it.Parameter)}
			if got, ok := taskProgressObserved(cfg, counters, facts); ok {
				res.Observed = got
			}
		}
		if res.Observed > res.MaxSchedule {
			res.Observed = res.MaxSchedule
		}
		out[it.TaskID] = res
	}
	return out
}

// ActExtNowUnix 返回当前 unix 秒（雇佣领取时间戳用；int32 够用到 2038 年）。
func (s *Store) ActExtNowUnix() int32 {
	return int32(time.Now().Unix())
}

// DeductCoinMerged 按 coinID 扣除货币（雇佣 86 提交类用，自持写锁）。
//
// 口径：1001=金币（player.Gold）；其余 coinID 按钻石处理，先扣 Diamond
// 再扣 VDiamond（合并口径同客户端 CoinDataManager.GetCoin 与服务端
// ag_first_store.go:167-201 的 Diamond->VDiamond 回退）。余额不足返回 false
// 且不扣（两阶段 fail-closed，调用方不得在失败后标记领取）。
func (s *Store) DeductCoinMerged(uid, coinID, amount int32) bool {
	if amount <= 0 {
		return true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.players[uid]
	if p == nil {
		return false
	}
	if coinID == 1001 {
		if p.Gold < int64(amount) {
			return false
		}
		p.Gold -= int64(amount)
		s.savePlayerLocked(uid)
		return true
	}
	if p.Diamond+p.VDiamond < amount {
		return false
	}
	useVD := amount - p.Diamond
	if useVD < 0 {
		useVD = 0
	}
	p.Diamond -= amount - useVD
	p.VDiamond -= useVD
	s.savePlayerLocked(uid)
	return true
}
