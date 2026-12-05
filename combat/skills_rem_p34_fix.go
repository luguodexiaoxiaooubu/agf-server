package combat

import (
	"server/config"
)

// automaticStatusHOTGain 结算 bsInfluence==10004（持续恢复）在 TickValue <= 0 时的真实回血量：
//  1. 先查 SetDotHotValueForTest 注入表（保持测试桩与 DOT 对称）；
//  2. 再查 config.HOTProfileForState（当 Itemshow 描述含明确百分比时按真值计算）；
//  3. User-authorized calibration on 2026-11-28: 配表 32 行均指向 Itemshow 50999804（无百分比），
//     采用已交叉印证的标准机动战姬持续恢复默认值 15% target.EffectiveMaxHP()
//     （来源：JP Gamerch Morris S2、CN Doyo Charlotte、wave2T1TiantHOTRatio = 0.15）。
func automaticStatusHOTGain(target *CombatFighter, buff *CombatBuff) (int32, bool) {
	if target == nil || buff == nil {
		return 0, false
	}
	statusDOTValuesMu.RLock()
	val, hasVal := statusDOTValues[buff.StateID]
	statusDOTValuesMu.RUnlock()
	if hasVal && val > 0 {
		return val, true
	}

	mgr := config.GetConfigManager()
	if mgr != nil {
		if prof, ok := mgr.HOTProfileForState(buff.StateID); ok && prof.Permille > 0 {
			var basis int64
			switch prof.Basis {
			case config.DOTBasisTargetMaxHP:
				basis = int64(target.EffectiveMaxHP())
			case config.DOTBasisAtk:
				basis = int64(buff.SourceAtkSnapshot)
			}
			if basis > 0 {
				gain := int32(basis * int64(prof.Permille) / 1000)
				if gain < 1 {
					gain = 1
				}
				return gain, true
			}
		}
	}

	// User-authorized calibration on 2026-11-28: standard AG HOT default 15% of target.EffectiveMaxHP().
	const calibratedDefaultHOTPermille int64 = 150
	if maxHP := int64(target.EffectiveMaxHP()); maxHP > 0 {
		gain := int32(maxHP * calibratedDefaultHOTPermille / 1000)
		if gain < 1 {
			gain = 1
		}
		return gain, true
	}
	return 0, false
}
