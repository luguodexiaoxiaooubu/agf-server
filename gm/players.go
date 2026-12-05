package gm

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"server/config"
	"server/storage"
)

const (
	gmSearchQueryLimit  = 128
	gmRequestIDLimit    = 128
	gmReasonLimit       = 256
	gmMailTitleLimit    = 128
	gmMailContentLimit  = 3000
	gmDefaultExpireDays = int32(30)
	gmMaxExpireDays     = int32(3650)
)

type gmRewardItemRequest struct {
	ID    int32 `json:"id"`
	Count int32 `json:"count"`
}

type gmRewardGrantRequest struct {
	UID       int32                 `json:"uid"`
	Items     []gmRewardItemRequest `json:"items"`
	Reason    string                `json:"reason"`
	RequestID string                `json:"requestId"`
}

type gmMailSendRequest struct {
	UID         int32                 `json:"uid"`
	All         bool                  `json:"all"`
	Title       string                `json:"title"`
	Body        string                `json:"body"`
	Items       []gmRewardItemRequest `json:"items"`
	Reason      string                `json:"reason"`
	RequestID   string                `json:"requestId"`
	Confirm     string                `json:"confirm"`
	ExpiresDays *int32                `json:"expiresDays,omitempty"`
}

func (s *Server) registerPlayers(mux *http.ServeMux) {
	mux.HandleFunc("/api/players", s.handlePlayersSearch)
	mux.HandleFunc("/api/players/", s.handlePlayerDetail)
	mux.HandleFunc("/api/rewards/grant", s.handleRewardGrant)
	mux.HandleFunc("/api/mail/send", s.handleMailSend)
}

type gmPlayerItemView struct {
	storage.GMPlayerItem
	Name    string `json:"name,omitempty"`
	Quality int32  `json:"quality,omitempty"`
	IconURL string `json:"iconUrl,omitempty"`
}

type gmPlayerArmorGirlView struct {
	storage.GMPlayerArmorGirl
	Name        string `json:"name,omitempty"`
	ElementName string `json:"elementName,omitempty"`
	CareerName  string `json:"careerName,omitempty"`
	IconURL     string `json:"iconUrl,omitempty"`
}

type gmPlayerGachaView struct {
	storage.GMPlayerGacha
	Name string `json:"name,omitempty"`
}

type gmPlayerChapterView struct {
	storage.GMPlayerChapter
	Name string `json:"name,omitempty"`
}

func (s *Server) handlePlayerDetail(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w, http.MethodGet)
		return
	}
	if s == nil || s.store == nil {
		writeError(w, http.StatusServiceUnavailable, "玩家存储不可用")
		return
	}
	rawUID := strings.TrimPrefix(r.URL.Path, "/api/players/")
	if rawUID == "" || strings.Contains(rawUID, "/") {
		writeError(w, http.StatusNotFound, "玩家接口不存在")
		return
	}
	uid64, err := strconv.ParseInt(rawUID, 10, 32)
	if err != nil || uid64 <= 0 {
		writeError(w, http.StatusBadRequest, "玩家 UID 无效")
		return
	}
	detail, ok := s.store.GMPlayerSnapshot(int32(uid64))
	if !ok {
		writeError(w, http.StatusNotFound, "玩家不存在")
		return
	}

	items := make([]gmPlayerItemView, 0, len(detail.Items))
	for _, item := range detail.Items {
		items = append(items, gmPlayerItemView{
			GMPlayerItem: item,
			Name:         resolveGMDisplayName(s.cfg, item.ID),
			Quality:      resolveGMItemQuality(s.cfg, item.ID),
			IconURL:      s.resolveIconURL(item.ID),
		})
	}

	armorGirls := make([]gmPlayerArmorGirlView, 0, len(detail.ArmorGirls))
	for _, girl := range detail.ArmorGirls {
		view := gmPlayerArmorGirlView{
			GMPlayerArmorGirl: girl,
			Name:              resolveGMDisplayName(s.cfg, girl.TableID),
			IconURL:           s.resolveIconURL(girl.TableID),
		}
		if s.cfg != nil {
			if agCfg, ok := s.cfg.GetArmorGirl(girl.TableID); ok && agCfg != nil {
				view.ElementName = config.GMRewardElementName(agCfg.Element)
				view.CareerName = config.GMRewardCareerName(agCfg.Career)
			}
		}
		armorGirls = append(armorGirls, view)
	}

	gacha := make([]gmPlayerGachaView, 0, len(detail.Gacha))
	for _, entry := range detail.Gacha {
		name := ""
		if s.cfg != nil {
			if pool, ok := s.cfg.GetCardpool(entry.PoolID); ok && pool != nil {
				name = sanitizeGMDisplayText(pool.Note, fmt.Sprintf("Cardpool_note_%d", entry.PoolID))
			}
		}
		gacha = append(gacha, gmPlayerGachaView{
			GMPlayerGacha: entry,
			Name:          name,
		})
	}

	chapters := make([]gmPlayerChapterView, 0, len(detail.Chapters))
	for _, ch := range detail.Chapters {
		name := ""
		if s.cfg != nil {
			if chCfg, ok := s.cfg.GetChapter(ch.ID); ok && chCfg != nil {
				name = sanitizeGMDisplayText(chCfg.Note, fmt.Sprintf("Chapter_note_%d", ch.ID))
			} else if actCh, ok := s.cfg.GetActivityChapter(ch.ID); ok && actCh != nil {
				name = sanitizeGMDisplayText(actCh.Note, fmt.Sprintf("Timeeventchapter_note_%d", ch.ID))
			}
		}
		chapters = append(chapters, gmPlayerChapterView{
			GMPlayerChapter: ch,
			Name:            name,
		})
	}

	writeJSON(w, http.StatusOK, struct {
		Player     storage.GMPlayerProfile `json:"player"`
		Items      []gmPlayerItemView      `json:"items"`
		ArmorGirls []gmPlayerArmorGirlView `json:"armorGirls"`
		Gacha      []gmPlayerGachaView     `json:"gacha"`
		Chapters   []gmPlayerChapterView   `json:"chapters"`
		MailCount  int                     `json:"mailCount"`
	}{
		Player:     detail.Player,
		Items:      items,
		ArmorGirls: armorGirls,
		Gacha:      gacha,
		Chapters:   chapters,
		MailCount:  detail.MailCount,
	})
}

func (s *Server) handleRewardGrant(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, http.MethodPost)
		return
	}
	if s == nil || s.store == nil {
		writeError(w, http.StatusServiceUnavailable, "玩家存储不可用")
		return
	}

	var request gmRewardGrantRequest
	if err := readJSON(w, r, &request); err != nil {
		writeReadJSONError(w, err)
		return
	}
	if request.UID <= 0 {
		writeError(w, http.StatusBadRequest, "玩家 UID 无效")
		return
	}
	reason, requestID, err := validateGMOperationText(request.Reason, request.RequestID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	items, err := normalizeHTTPItems(request.Items)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	items, err = s.store.NormalizeGMGrantItems(items, s.cfg)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !s.store.GMPlayerExists(request.UID) {
		writeError(w, http.StatusNotFound, "玩家不存在")
		return
	}

	const action = "rewards.grant"
	details := map[string]any{
		"requestId": requestID,
		"reason":    reason,
		"items":     items,
	}
	if err := s.auditAction(action, request.UID, "attempt", details); err != nil {
		writeError(w, http.StatusInternalServerError, "审计写入失败")
		return
	}

	// Serialize per-UID mutation against active HTTP/TCP snapshot-diff windows.
	// Released BEFORE NotifyRewards so lock order (gmLive.opMu -> LockUID) is never inverted.
	unlockUID := s.store.LockUID(request.UID)
	result, replayed, grantErr := s.store.GrantGMPlayerRewards(request.UID, items, reason, requestID, s.cfg)
	unlockUID()
	if grantErr != nil {
		details["replayed"] = replayed
		details["error"] = grantErr.Error()
		if auditErr := s.auditAction(action, request.UID, "failure", details); auditErr != nil {
			writeError(w, http.StatusInternalServerError, "审计写入失败")
			return
		}
		writeGMMutationError(w, grantErr)
		return
	}

	details["rewards"] = result.Rewards
	details["entities"] = result.Entities
	details["replayed"] = replayed
	if err := s.auditAction(action, request.UID, "success", details); err != nil {
		writeError(w, http.StatusInternalServerError, "审计写入失败")
		return
	}
	delivery := DeliveryResult{State: "unavailable", ClientApplied: "unknown"}
	if s.options.NotifyRewards != nil {
		delivery = s.options.NotifyRewards(context.WithoutCancel(r.Context()), request.UID)
	}
	writeJSON(w, http.StatusOK, struct {
		Accepted bool                     `json:"accepted"`
		Replayed bool                     `json:"replayed"`
		Rewards  []storage.GMReward       `json:"rewards"`
		Entities []storage.GMRewardEntity `json:"entities"`
		Delivery DeliveryResult           `json:"delivery"`
	}{
		Accepted: true,
		Replayed: replayed,
		Rewards:  result.Rewards,
		Entities: result.Entities,
		Delivery: delivery,
	})
}

func (s *Server) handleMailSend(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, http.MethodPost)
		return
	}
	if s == nil || s.store == nil {
		writeError(w, http.StatusServiceUnavailable, "玩家存储不可用")
		return
	}

	var request gmMailSendRequest
	if err := readJSON(w, r, &request); err != nil {
		writeReadJSONError(w, err)
		return
	}
	if request.All {
		if request.UID != 0 {
			writeError(w, http.StatusBadRequest, "全服发信不能同时指定玩家 UID")
			return
		}
		if request.Confirm != "全服发信" {
			writeError(w, http.StatusBadRequest, `全服发信必须确认 confirm="全服发信"`)
			return
		}
	} else if request.UID <= 0 {
		writeError(w, http.StatusBadRequest, "单人发信必须指定玩家 UID")
		return
	}
	title := strings.TrimSpace(request.Title)
	if title == "" || len(title) > gmMailTitleLimit {
		writeError(w, http.StatusBadRequest, "邮件标题不能为空且不得超过 128 字节")
		return
	}
	content := strings.TrimSpace(request.Body)
	if content == "" || len(content) > gmMailContentLimit {
		writeError(w, http.StatusBadRequest, "邮件正文不能为空且不得超过 3000 字节")
		return
	}
	reason, requestID, err := validateGMOperationText(request.Reason, request.RequestID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	expiresDays := gmDefaultExpireDays
	if request.ExpiresDays != nil {
		expiresDays = *request.ExpiresDays
	}
	if expiresDays < 1 || expiresDays > gmMaxExpireDays {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("expiresDays 必须在 1..%d", gmMaxExpireDays))
		return
	}
	items, err := normalizeHTTPItems(request.Items)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	items, err = s.store.NormalizeGMMailItems(items, s.cfg)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !request.All && !s.store.GMPlayerExists(request.UID) {
		writeError(w, http.StatusNotFound, "玩家不存在")
		return
	}

	const action = "mail.send"
	details := map[string]any{
		"all":         request.All,
		"targetUid":   request.UID,
		"requestId":   requestID,
		"reason":      reason,
		"title":       title,
		"items":       items,
		"expiresDays": expiresDays,
	}
	if err := s.auditAction(action, request.UID, "attempt", details); err != nil {
		writeError(w, http.StatusInternalServerError, "审计写入失败")
		return
	}

	sendRequest := storage.GMMailSendRequest{
		UID:         request.UID,
		All:         request.All,
		Title:       title,
		Content:     content,
		From:        "GM",
		Reason:      reason,
		RequestID:   requestID,
		Items:       items,
		ExpiresDays: expiresDays,
	}
	var backup func() (string, error)
	if request.All {
		backup = func() (string, error) {
			return s.store.GMBackup(s.options.BackupDir)
		}
	}
	// Serialize single-UID mail mutation against active HTTP/TCP snapshot-diff windows.
	// Released BEFORE NotifyMailResult so lock order (gmLive.opMu -> LockUID) is never inverted.
	var unlockUID func()
	if !request.All && request.UID > 0 {
		unlockUID = s.store.LockUID(request.UID)
	}
	result, replayed, sendErr := s.store.SendGMMail(sendRequest, s.cfg, backup)
	if unlockUID != nil {
		unlockUID()
	}
	if sendErr != nil {
		details["replayed"] = replayed
		details["error"] = sendErr.Error()
		if auditErr := s.auditAction(action, request.UID, "failure", details); auditErr != nil {
			writeError(w, http.StatusInternalServerError, "审计写入失败")
			return
		}
		writeGMMutationError(w, sendErr)
		return
	}

	details["recipients"] = result.Recipients
	details["mailId"] = result.MailID
	details["replayed"] = replayed
	if result.BackupDir != "" {
		details["backupDir"] = result.BackupDir
	}
	if err := s.auditAction(action, request.UID, "success", details); err != nil {
		writeError(w, http.StatusInternalServerError, "审计写入失败")
		return
	}
	delivery := DeliveryResult{State: "unavailable", ClientApplied: "unknown"}
	notifyUID := request.UID
	if request.All {
		notifyUID = 0
	}
	switch {
	case s.options.NotifyMailResult != nil:
		delivery = s.options.NotifyMailResult(context.WithoutCancel(r.Context()), notifyUID)
	case s.options.NotifyMail != nil:
		s.options.NotifyMail(context.WithoutCancel(r.Context()), notifyUID)
		delivery = DeliveryResult{State: "legacy", ClientApplied: "unknown"}
	}
	writeJSON(w, http.StatusOK, struct {
		Accepted   bool           `json:"accepted"`
		Replayed   bool           `json:"replayed"`
		Recipients int            `json:"recipients"`
		MailID     int32          `json:"mailId"`
		Delivery   DeliveryResult `json:"delivery"`
	}{
		Accepted:   true,
		Replayed:   replayed,
		Recipients: result.Recipients,
		MailID:     result.MailID,
		Delivery:   delivery,
	})
}

func normalizeHTTPItems(items []gmRewardItemRequest) ([]storage.GMReward, error) {
	out := make([]storage.GMReward, 0, len(items))
	for _, item := range items {
		out = append(out, storage.GMReward{ID: item.ID, Count: item.Count})
	}
	return storage.NormalizeGMRewardItems(out, true)
}

func validateGMOperationText(reason, requestID string) (string, string, error) {
	reason = strings.TrimSpace(reason)
	requestID = strings.TrimSpace(requestID)
	if reason == "" || len(reason) > gmReasonLimit {
		return "", "", fmt.Errorf("reason 不能为空且不得超过 %d 字节", gmReasonLimit)
	}
	if requestID == "" || len(requestID) > gmRequestIDLimit {
		return "", "", fmt.Errorf("requestId 不能为空且不得超过 %d 字节", gmRequestIDLimit)
	}
	return reason, requestID, nil
}

func writeGMMutationError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, storage.ErrGMPlayerNotFound):
		writeError(w, http.StatusNotFound, "玩家不存在")
	case errors.Is(err, storage.ErrGMRequestConflict):
		writeError(w, http.StatusConflict, "requestId 已用于不同参数")
	case errors.Is(err, storage.ErrGMInvalidItem),
		errors.Is(err, storage.ErrGMUnknownReward),
		errors.Is(err, storage.ErrGMInvalidMutation),
		errors.Is(err, storage.ErrGMMailAttachment):
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "操作失败，请查看审计记录")
	}
}

func resolveGMItemQuality(cfg *config.ConfigManager, id int32) int32 {
	if cfg == nil || id <= 0 {
		return 0
	}
	if show, ok := cfg.GetItemShow(id); ok && show != nil && show.Quality > 0 {
		return show.Quality
	}
	if eq, ok := cfg.GetEquip(id); ok && eq != nil && eq.Quality > 0 {
		return eq.Quality
	}
	if girl, ok := cfg.GetArmorGirl(id); ok && girl != nil && girl.Rare > 0 {
		return girl.Rare
	}
	if support, ok := cfg.GetSupportAG(id); ok && support != nil && support.Rare > 0 {
		return support.Rare
	}
	return 0
}
