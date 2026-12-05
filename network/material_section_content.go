package network

import (
	"log"
	"strconv"

	"server/config"
)

// buildMaterialSectionContent 为数据采集（MaterialData_Xls，10010..10046）构造
// 6001 EnterSection_S2C.content 及 6004/6013 使用的单场直进战斗内容。
func buildMaterialSectionContent(sectionID int32) (sectionContent, bool) {
	cfgMgr := config.GetConfigManager()
	md, ok := cfgMgr.GetMaterialCopy(sectionID)
	if !ok || md == nil || md.BattleID <= 0 {
		return sectionContent{}, false
	}
	b, ok := cfgMgr.GetBattle(md.BattleID)
	if !ok || b == nil || len(b.EnemyWave) == 0 {
		return sectionContent{}, false
	}
	allWawe := int32(len(b.EnemyWave))
	// 与 counterfeitSectionContent 同构的观测日志：10110 同号排查时，
	// 「content from MaterialData」与「content from CounterfeitcopiesData」
	// 谁是本次真源一眼可辨。
	log.Printf("[TCP] EnterSection content from MaterialData: section=%d group=%d scene=%d battleId=%d allWawe=%d",
		sectionID, md.Group, md.Scene, md.BattleID, allWawe)
	return sectionContent{
		curXY:          0,
		points:         nil,
		xys:            nil,
		allWawe:        allWawe,
		currentEventID: 0,
		battleID:       strconv.Itoa(int(md.BattleID)),
		fromConfig:     true,
	}, true
}

// BuildMaterialSectionContentForTest builds 6001 data-collect section content.
func BuildMaterialSectionContentForTest(sectionID int32) (string, int32, bool) {
	c, ok := buildMaterialSectionContent(sectionID)
	if !ok {
		return "", 0, false
	}
	return c.battleID, c.allWawe, true
}
