package network

import (
	"server/config"
	"server/game"
	"server/handler"
	"server/pb"
	"server/storage"

	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
)

// snapshotFullCurrency captures the authoritative snapshot of all 12 named currencies
// plus pb.ExtraCurrencyIDs for uid. Shared across HTTP delta, TCP delta, battle settle,
// and GM reward pushes so no channel drifts on tracked currency IDs.
func snapshotFullCurrency(store *storage.Store, uid int32) (CurrencyState, bool) {
	if store == nil || uid <= 0 {
		return CurrencyState{}, false
	}
	snap, ok := store.CurrencySnapshotFull(uid)
	if !ok {
		return CurrencyState{}, false
	}
	return CurrencyState{
		Gold:           snap.Gold,
		Diamond:        snap.Diamond,
		VDiamond:       snap.VDiamond,
		Power:          snap.Power,
		Ticket:         snap.Ticket,
		TrainExp:       snap.TrainExp,
		ResearchTicket: snap.ResearchTicket,
		Sample1072:     snap.Sample1072,
		SkipTicket1603: snap.SkipTicket1603,
		SpecialTicket:  snap.SpecialTicket,
		AgRecruitBook:  snap.AgRecruitBook,
		PassExp:        snap.PassExp,
		Extra:          snap.Extra,
	}, true
}

// buildPlayerChangeFromSync converts a HandlerSync (+ optional extra ArmorGirls) into
// one canonical pb.PlayerChangeInfo covering Currency, Items, Equips, ArmorGirls,
// SuperCatBalls, and Power (when CoinStrength changed). Returns nil if empty.
func buildPlayerChangeFromSync(store *storage.Store, uid int32, sync *handler.HandlerSync, extraAGs []*pb.ArmorGirlInfo) *pb.PlayerChangeInfo {
	pc := &pb.PlayerChangeInfo{}
	if sync != nil {
		if len(sync.Currency) > 0 {
			pc.Currency = make([]pb.PlayerChangeReward, 0, len(sync.Currency))
			for _, r := range sync.Currency {
				if r != nil {
					pc.Currency = append(pc.Currency, *r)
				}
			}
		}
		pc.Items = sync.Items
		pc.Equips = sync.Equips
		for _, ag := range sync.ArmorGirls {
			if ag != nil {
				pc.ArmorGirls = append(pc.ArmorGirls, ag)
			}
		}
		if len(sync.SuperCatBalls) > 0 {
			pc.SuperCatBalls = game.SuperCatBallsToWire(sync.SuperCatBalls)
		}
		if len(sync.HeadIcons) > 0 {
			pc.HeadIcons = append(pc.HeadIcons, sync.HeadIcons...)
		}
		if len(sync.HeadFrames) > 0 {
			pc.HeadIconFrames = append(pc.HeadIconFrames, sync.HeadFrames...)
		}
	}
	for _, ag := range extraAGs {
		if ag != nil {
			pc.ArmorGirls = append(pc.ArmorGirls, ag)
		}
	}
	if len(pc.Currency) == 0 && len(pc.Items) == 0 && len(pc.Equips) == 0 && len(pc.ArmorGirls) == 0 && len(pc.SuperCatBalls) == 0 && len(pc.HeadIcons) == 0 && len(pc.HeadIconFrames) == 0 {
		return nil
	}
	for _, r := range pc.Currency {
		if r.DefID == pb.CoinStrength {
			var powerTime int32
			if store != nil && uid > 0 {
				if _, pt, ok := store.PowerSnapshot(uid); ok {
					powerTime = pt
				}
			}
			pc.Power = game.BuildPowerInfo(r.Count, powerTime)
			break
		}
	}
	return pc
}

// appendArmorGirlFashionDelta appends a single unlocked fashion entry to pc.ArmorGirlFashions
// using config.ResolveFashionOwner as the single source of truth.
func appendArmorGirlFashionDelta(pc *pb.PlayerChangeInfo, fid int32) {
	if pc == nil || fid <= 0 {
		return
	}
	owner, ok := config.ResolveFashionOwner(fid)
	if !ok || owner <= 0 {
		return
	}
	pc.ArmorGirlFashions = append(pc.ArmorGirlFashions, &pb.ArmorGirlFashion{
		ArmorGirlId: proto.Int32(owner),
		Fashions:    []*pb.Fashion{{Id: proto.Int32(fid)}},
	})
}

// marshalArmorGirlWeaponLevelUnlockUpRsp encodes CmdID 4045 ArmorGirlWeaponLevelUnlockUp_S2C
// (shared by HTTP and TCP).
func marshalArmorGirlWeaponLevelUnlockUpRsp(rsp *handler.ArmorGirlWeaponLevelUnlockUpRsp) []byte {
	if rsp == nil {
		return nil
	}
	body := protowire.AppendTag(nil, 1, protowire.VarintType)
	body = protowire.AppendVarint(body, uint64(uint32(rsp.ErrorCode)))
	if rsp.ArmorGirlWeapon != nil {
		raw := pb.MarshalArmorGirlWeapon(game.ArmorGirlWeaponToWire(rsp.ArmorGirlWeapon))
		body = protowire.AppendTag(body, 2, protowire.BytesType)
		body = protowire.AppendBytes(body, raw)
	}
	return body
}
