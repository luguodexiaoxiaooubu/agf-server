package game

import (
	"time"

	"google.golang.org/protobuf/proto"

	"server/model"
	"server/pb"
)

// ArmorGirlWeaponToWire 将持久化专武状态转换为纯线格式 DTO。
func ArmorGirlWeaponToWire(weapon *model.ArmorGirlWeapon) *pb.ArmorGirlWeaponWire {
	if weapon == nil {
		return nil
	}
	return &pb.ArmorGirlWeaponWire{
		ID:            weapon.ID,
		WeaponID:      weapon.WeaponID,
		LevelID:       weapon.LevelID,
		LevelUnlockID: weapon.LevelUnlockID,
	}
}

// ArmorGirlWeaponsToWire 保留输入切片的 nil 与元素位置语义。
func ArmorGirlWeaponsToWire(weapons []*model.ArmorGirlWeapon) []*pb.ArmorGirlWeaponWire {
	if weapons == nil {
		return nil
	}
	out := make([]*pb.ArmorGirlWeaponWire, len(weapons))
	for index, weapon := range weapons {
		out[index] = ArmorGirlWeaponToWire(weapon)
	}
	return out
}

// SuperCatBallToWire 将持久化超级猫球状态转换为纯线格式 DTO。
func SuperCatBallToWire(catBall *model.SuperCatBall) *pb.SuperCatBallWire {
	if catBall == nil {
		return nil
	}
	return &pb.SuperCatBallWire{
		ID:         catBall.ID,
		TableID:    catBall.TableID,
		AgID:       catBall.AgID,
		Enhanced:   catBall.Enhanced,
		Exp:        catBall.Exp,
		Time:       catBall.Time,
		Lock:       catBall.Lock,
		Star:       catBall.Star,
		UpdateTime: catBall.UpdateTime,
		Mark:       catBall.Mark,
	}
}

// SuperCatBallsToWire 保留输入切片的 nil 与元素位置语义。
func SuperCatBallsToWire(catBalls []*model.SuperCatBall) []*pb.SuperCatBallWire {
	if catBalls == nil {
		return nil
	}
	out := make([]*pb.SuperCatBallWire, len(catBalls))
	for index, catBall := range catBalls {
		out[index] = SuperCatBallToWire(catBall)
	}
	return out
}

// BuildPowerInfo 构造 10011 的 powerInfo 段。
// 客户端 CoinDataManager.SetStrengthData (CoinDataManager.lua:72) 仅在 msg.time > 0 时更新
// 体力与倒计时锚点，因此 powerTime <= 0 时安全回落当前时间戳。
func BuildPowerInfo(value int32, powerTime int32) *pb.Power {
	if powerTime <= 0 {
		powerTime = int32(time.Now().Unix())
	}
	return &pb.Power{
		Power:      proto.Int32(value),
		Num:        proto.Int32(value),
		Id:         proto.Int32(pb.CoinStrength),
		Time:       proto.Int32(powerTime),
		UpdateTime: proto.String(pb.NextSyncUpdateTimeMS()),
	}
}
