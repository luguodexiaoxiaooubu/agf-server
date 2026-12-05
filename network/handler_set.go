package network

import (
	"server/config"
	"server/handler"
	"server/storage"
)

// handlerSet consolidates the business handler instances shared by HTTPGateway and TCPServer,
// eliminating duplicate construction in NewHTTPGateway / NewTCPServer and preventing
// per-request allocations (e.g. ItemSellHandler, ArmorGirlWeaponHandler, ChatHandler).
type handlerSet struct {
	loginHandler           *handler.LoginHandler
	pveHandler             *handler.PveHandler
	armorGirlHandler       *handler.ArmorGirlHandler
	equipHandler           *handler.EquipHandler
	playerHandler          *handler.PlayerHandler
	taskHandler            *handler.TaskHandler
	storeHandler           *handler.StoreHandler
	itemHandler            *handler.ItemHandler
	itemSellHandler        *handler.ItemSellHandler
	mailHandler            *handler.MailHandler
	cacheHandler           *handler.PlayerCacheHandler
	offlineHandler         *handler.OfflineHandler
	handbookHandler        *handler.HandbookHandler
	friendHandler          *handler.FriendHandler
	homeHandler            *handler.HomeHandler
	profileHandler         *handler.ProfileHandler
	equipExtHandler        *handler.EquipExtHandler
	activityHandler        *handler.ActivityHandler
	signHandler            *handler.SignHandler
	experienceHandler      *handler.ExperienceHandler
	gachaHandler           *handler.GachaHandler
	catBallHandler         *handler.CatBallHandler
	dailyPackHandler       *handler.DailyPackHandler
	chatHandler            *handler.ChatHandler
	favorHandler           *handler.FavorHandler
	superCatHandler        *handler.SuperCatHandler
	armorGirlWeaponHandler *handler.ArmorGirlWeaponHandler
	rechargeHandler        *handler.RechargeHandler
	spireHandler           *handler.SpireRankingHandler
	m03Handler             *handler.M03Domain
	m04Handler             *handler.M04Domain
	m08Handler             *handler.M08Domain
	m12Handler             *handler.ActivityM12Handler
	mGuildHandler          *handler.GuildHandler
	mCombatHandler         *handler.CombatDomain
	passHandler            *handler.PassHandler
	activityExtHandler     *handler.ActivityExtHandler
}

func newHandlerSet(store *storage.Store) handlerSet {
	cfg := config.GetConfigManager()
	return handlerSet{
		loginHandler:           handler.NewLoginHandler(store),
		pveHandler:             handler.NewPveHandler(store),
		armorGirlHandler:       handler.NewArmorGirlHandler(store),
		equipHandler:           handler.NewEquipHandler(store),
		playerHandler:          handler.NewPlayerHandler(store, cfg),
		taskHandler:            handler.NewTaskHandler(store, cfg),
		storeHandler:           handler.NewStoreHandler(store, cfg),
		itemHandler:            handler.NewItemHandler(store, cfg),
		itemSellHandler:        handler.NewItemSellHandler(store, cfg),
		mailHandler:            handler.NewMailHandler(store),
		cacheHandler:           handler.NewPlayerCacheHandler(store),
		offlineHandler:         handler.NewOfflineHandler(store),
		handbookHandler:        handler.NewHandbookHandler(store, cfg),
		friendHandler:          handler.NewFriendHandler(store),
		homeHandler:            handler.NewHomeHandler(store),
		profileHandler:         handler.NewProfileHandler(store),
		equipExtHandler:        handler.NewEquipExtHandler(store),
		activityHandler:        handler.NewActivityHandler(store, cfg),
		signHandler:            handler.NewSignHandler(store, cfg),
		experienceHandler:      handler.NewExperienceHandler(store, cfg),
		gachaHandler:           handler.NewGachaHandler(store, cfg),
		catBallHandler:         handler.NewCatBallHandler(store, cfg),
		dailyPackHandler:       handler.NewDailyPackHandler(store, cfg),
		chatHandler:            handler.NewChatHandler(),
		favorHandler:           handler.NewFavorHandler(store, cfg),
		superCatHandler:        handler.NewSuperCatHandler(store, cfg),
		armorGirlWeaponHandler: handler.NewArmorGirlWeaponHandler(store),
		rechargeHandler:        handler.NewRechargeHandler(store, cfg),
		spireHandler:           handler.NewSpireRankingHandler(store, cfg),
		m03Handler:             handler.NewM03Domain(store, cfg),
		m04Handler:             handler.NewM04Domain(store, cfg),
		m08Handler:             handler.NewM08Domain(store, cfg),
		m12Handler:             handler.NewActivityM12Handler(store, cfg),
		mGuildHandler:          handler.NewGuildHandler(store),
		mCombatHandler:         handler.NewCombatDomain(store, cfg),
		passHandler:            handler.NewPassHandler(store, cfg),
		activityExtHandler:     handler.NewActivityExtHandler(store, cfg),
	}
}
