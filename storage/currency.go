package storage

import (
	"math"
	"time"

	"server/pb"
)

// currencyBalanceAtLocked returns the authoritative balance of defID for uid at nowUnix.
// First-class account currencies (Gold/Diamond/VDiamond/Strength/ResearchTicket/SkipTicket)
// are read from model.Player (including legacy SkipTicket bag entries before migration);
// all other IDs fall back to the player's item bag.
// Caller must hold s.mu (read or write lock).
func (s *Store) currencyBalanceAtLocked(uid, defID int32, nowUnix int64) int64 {
	p := s.players[uid]
	if p == nil {
		return 0
	}
	switch defID {
	case pb.CoinGold:
		return p.Gold
	case pb.CoinDiamond:
		return int64(p.Diamond)
	case pb.CoinVDiamond:
		return int64(p.VDiamond)
	case pb.CoinStrength:
		pw, _ := projectPlayerPower(p, nowUnix)
		return int64(pw)
	case pb.CoinResearchTicket:
		return int64(p.ResearchTicket)
	case pb.CoinSkipTicket:
		total := int64(p.SkipTicket)
		if bucket := s.playerItems[uid]; bucket != nil {
			if legacy := bucket[pb.CoinSkipTicket]; legacy != nil && legacy.Count > 0 {
				total += int64(legacy.Count)
			}
		}
		return total
	case pb.CoinSpecialTicket, pb.CoinAgRecruitBook:
		if bucket := s.playerItems[uid]; bucket != nil {
			if it := bucket[defID]; it != nil {
				return int64(it.Count)
			}
		}
		return 0
	default:
		if bucket := s.playerItems[uid]; bucket != nil {
			if it := bucket[defID]; it != nil {
				return int64(it.Count)
			}
		}
		return 0
	}
}

// currencyBalanceLocked is the int32 locked balance helper using current wall time.
func (s *Store) currencyBalanceLocked(uid, defID int32) int32 {
	bal := s.currencyBalanceAtLocked(uid, defID, time.Now().Unix())
	if bal > math.MaxInt32 {
		return math.MaxInt32
	}
	if bal < math.MinInt32 {
		return math.MinInt32
	}
	return int32(bal)
}

// hasCurrencyAtLocked reports whether uid has at least amount of defID at nowUnix.
func (s *Store) hasCurrencyAtLocked(uid, defID int32, amount int64, nowUnix int64) bool {
	if amount <= 0 {
		return true
	}
	return s.currencyBalanceAtLocked(uid, defID, nowUnix) >= amount
}

// deductCurrencyAtLocked atomically validates and deducts amount of defID at nowUnix.
// On failure (insufficient funds or invalid amount), it returns false with zero side effects.
// Does NOT record task counters or trigger save; callers control task tracking and persistence.
func (s *Store) deductCurrencyAtLocked(uid, defID int32, amount int64, nowUnix int64) bool {
	if amount <= 0 {
		return false
	}
	p := s.players[uid]
	if p == nil {
		return false
	}
	switch defID {
	case pb.CoinGold:
		if p.Gold < amount {
			return false
		}
		p.Gold -= amount
		return true
	case pb.CoinDiamond:
		if amount > math.MaxInt32 || p.Diamond < int32(amount) {
			return false
		}
		p.Diamond -= int32(amount)
		return true
	case pb.CoinVDiamond:
		if amount > math.MaxInt32 || p.VDiamond < int32(amount) {
			return false
		}
		p.VDiamond -= int32(amount)
		return true
	case pb.CoinStrength:
		if amount > math.MaxInt32 {
			return false
		}
		return deductPlayerPowerLocked(p, int32(amount), nowUnix)
	case pb.CoinResearchTicket:
		if amount > math.MaxInt32 || p.ResearchTicket < int32(amount) {
			return false
		}
		p.ResearchTicket -= int32(amount)
		return true
	case pb.CoinSkipTicket:
		if amount > math.MaxInt32 || s.currencyBalanceAtLocked(uid, defID, nowUnix) < amount {
			return false
		}
		s.migrateLegacySkipTicketLocked(uid)
		p.SkipTicket -= int32(amount)
		if p.SkipTicket < 0 {
			p.SkipTicket = 0
		}
		return true
	default:
		if amount > math.MaxInt32 {
			return false
		}
		amt32 := int32(amount)
		bucket := s.playerItems[uid]
		if bucket == nil {
			return false
		}
		it := bucket[defID]
		if it == nil || it.Count < amt32 {
			return false
		}
		it.Count -= amt32
		it.UpdateTime = s.nextItemUpdateTimeLocked()
		if it.Count <= 0 {
			delete(bucket, defID)
		}
		return true
	}
}

// deductCurrencyLocked is the int32 locked deduction helper using current wall time.
func (s *Store) deductCurrencyLocked(uid, defID, amount int32) bool {
	return s.deductCurrencyAtLocked(uid, defID, int64(amount), time.Now().Unix())
}

// recordCurrencySpendTaskLocked records resource-spend task counters for Gold/Diamond/Strength.
// Caller is responsible for calling recomputeTaskProgressLocked(uid) as appropriate.
func (s *Store) recordCurrencySpendTaskLocked(uid, defID, amount int32) {
	if amount <= 0 {
		return
	}
	switch defID {
	case pb.CoinGold:
		s.recordTaskEventLocked(uid, TaskCounterGoldSpent, amount)
	case pb.CoinDiamond:
		s.recordTaskEventLocked(uid, TaskCounterDiamondSpent, amount)
	case pb.CoinStrength:
		s.recordTaskEventLocked(uid, TaskCounterEnergySpent, amount)
	}
}
