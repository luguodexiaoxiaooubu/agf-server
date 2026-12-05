package storage

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"server/config"
	"server/model"
	"server/pb"
)

const (
	gmDefaultMailExpiryDays = int32(30)
	gmMaxMailExpiryDays     = int32(3650)
	maxInt32Value           = int64(1<<31 - 1)
)

var ErrGMMailAttachment = errors.New("GM 邮件附件不属于当前可领取范围")

type GMMailSendRequest struct {
	UID         int32
	All         bool
	Title       string
	Content     string
	From        string
	Reason      string
	RequestID   string
	Items       []GMReward
	ExpiresDays int32
}

type GMMailSendResult struct {
	Recipients int    `json:"recipients"`
	MailID     int32  `json:"mailId"`
	BackupDir  string `json:"-"`
}

// NormalizeGMMailItems 只允许当前 11002 领奖内核可真实处理的货币与普通背包道具。
// 战姬、装备、猫球、家具等实体域不得伪装成 playerItems 附件。
func (s *Store) NormalizeGMMailItems(items []GMReward, cfg *config.ConfigManager) ([]GMReward, error) {
	normalized, err := NormalizeGMRewardItems(items, true)
	if err != nil {
		return nil, err
	}
	if s == nil {
		return nil, ErrGMInvalidMutation
	}
	if cfg == nil {
		cfg = config.GetConfigManager()
	}
	for _, item := range normalized {
		if !s.IsGMMailAttachmentID(item.ID, cfg) {
			return nil, fmt.Errorf("%w：%d", ErrGMMailAttachment, item.ID)
		}
	}
	return normalized, nil
}

// IsGMMailAttachmentID 与 ClaimMailsAndGrantRewards 的当前真实领奖能力同口径。
func (s *Store) IsGMMailAttachmentID(defID int32, cfg *config.ConfigManager) bool {
	if defID <= 0 {
		return false
	}
	if pb.IsCurrencyDataID(defID) {
		return true
	}
	if cfg == nil {
		cfg = config.GetConfigManager()
	}
	if cfg == nil {
		return false
	}
	_, ok := cfg.GetItemList(defID)
	return ok
}

// SendGMMail 在一个 Store 写锁事务中投递单人或全服邮件。
// all=true 时，beforeCommit 必须在任何邮件写入前完成全库热备份。
func (s *Store) SendGMMail(
	req GMMailSendRequest,
	cfg *config.ConfigManager,
	beforeCommit func() (string, error),
) (GMMailSendResult, bool, error) {
	var empty GMMailSendResult
	if s == nil {
		return empty, false, ErrGMInvalidMutation
	}
	req.Title = strings.TrimSpace(req.Title)
	req.Content = strings.TrimSpace(req.Content)
	req.From = strings.TrimSpace(req.From)
	if req.From == "" {
		req.From = "GM"
	}
	req.Reason = strings.TrimSpace(req.Reason)
	req.RequestID = strings.TrimSpace(req.RequestID)
	if req.Title == "" || req.Content == "" || req.Reason == "" || req.RequestID == "" {
		return empty, false, fmt.Errorf("%w：title、content、reason 和 requestId 不能为空", ErrGMInvalidMutation)
	}
	if req.All {
		if req.UID != 0 {
			return empty, false, fmt.Errorf("%w：全服发信不能同时指定 uid", ErrGMInvalidMutation)
		}
	} else if req.UID <= 0 {
		return empty, false, fmt.Errorf("%w：单人发信必须指定 uid", ErrGMInvalidMutation)
	}
	if req.ExpiresDays == 0 {
		req.ExpiresDays = gmDefaultMailExpiryDays
	}
	if req.ExpiresDays < 1 || req.ExpiresDays > gmMaxMailExpiryDays {
		return empty, false, fmt.Errorf("%w：expiresDays 必须在 1..%d", ErrGMInvalidMutation, gmMaxMailExpiryDays)
	}
	items, err := s.NormalizeGMMailItems(req.Items, cfg)
	if err != nil {
		return empty, false, err
	}

	fingerprint := gmFingerprint(
		"mail",
		strconv.FormatBool(req.All),
		strconv.Itoa(int(req.UID)),
		req.Title,
		req.Content,
		req.From,
		req.Reason,
		req.RequestID,
		strconv.Itoa(int(req.ExpiresDays)),
		gmItemsFingerprint(items),
	)

	s.gmMu.Lock()
	defer s.gmMu.Unlock()
	key := "mail:" + req.RequestID
	if receipt, ok, lookupErr := s.lookupGMReceiptLocked(key, fingerprint); lookupErr != nil {
		return empty, false, lookupErr
	} else if ok {
		return receipt.Mail, true, nil
	}

	recipients := s.gmMailRecipients(req.All, req.UID)
	if len(recipients) == 0 {
		return empty, false, ErrGMPlayerNotFound
	}

	backupDir := ""
	if req.All {
		if beforeCommit == nil {
			return empty, false, fmt.Errorf("%w：全服发信缺少备份入口", ErrGMInvalidMutation)
		}
		backupDir, err = beforeCommit()
		if err != nil {
			return empty, false, fmt.Errorf("全服发信热备份失败：%w", err)
		}
		if strings.TrimSpace(backupDir) == "" {
			return empty, false, errors.New("全服发信热备份未返回目录")
		}
	}

	now := time.Now().Unix()
	expiryDelta := int64(req.ExpiresDays) * 86400
	if now > maxInt32Value-expiryDelta {
		return empty, false, fmt.Errorf("%w：邮件过期时间溢出", ErrGMInvalidMutation)
	}
	mail := &model.PlayerMail{
		Type:    model.PlayerMailTypeGM,
		MailID:  0,
		Time:    int32(now + expiryDelta),
		Status:  0,
		Start:   int32(now),
		Receive: 0,
		Rewards: gmMailItemsAsPlayerItems(items),
		Title:   req.Title,
		Content: req.Content,
		From:    req.From,
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	mail.ID, err = s.nextGMSharedMailIDLocked(now)
	if err != nil {
		return empty, false, err
	}
	if s.playerMails == nil {
		s.playerMails = make(map[int32][]*model.PlayerMail)
	}
	delivered := 0
	for _, uid := range recipients {
		if s.players[uid] == nil {
			continue
		}
		s.playerMails[uid] = append(s.playerMails[uid], clonePlayerMail(mail))
		s.enforceMailboxGovernanceLocked(uid, now)
		s.markPlayerDirtyLocked(uid)
		delivered++
	}
	if delivered == 0 {
		return empty, false, ErrGMPlayerNotFound
	}
	s.saveDirtyLocked()

	result := GMMailSendResult{
		Recipients: delivered,
		MailID:     mail.ID,
		BackupDir:  backupDir,
	}
	s.rememberGMReceiptLocked(key, gmReceipt{
		Kind: "mail", Fingerprint: fingerprint, Mail: result, CreatedAt: time.Now(),
	})
	return result, false, nil
}

func (s *Store) gmMailRecipients(all bool, uid int32) []int32 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if !all {
		if s.players[uid] == nil {
			return nil
		}
		return []int32{uid}
	}
	recipients := make([]int32, 0, len(s.players))
	for candidate, player := range s.players {
		if player != nil {
			recipients = append(recipients, candidate)
		}
	}
	sort.Slice(recipients, func(i, j int) bool { return recipients[i] < recipients[j] })
	return recipients
}

func (s *Store) nextGMSharedMailIDLocked(now int64) (int32, error) {
	candidate := int64(s.nextGMMailID)
	for _, mails := range s.playerMails {
		for _, mail := range mails {
			if mail != nil && int64(mail.ID) > candidate {
				candidate = int64(mail.ID)
			}
		}
	}
	if candidate < now {
		candidate = now
	} else {
		candidate++
	}
	if candidate <= 0 || candidate > maxInt32Value {
		return 0, errors.New("GM 邮件实例 ID 已耗尽")
	}
	s.nextGMMailID = int32(candidate)
	return s.nextGMMailID, nil
}

func gmMailItemsAsPlayerItems(items []GMReward) []*model.PlayerItem {
	out := make([]*model.PlayerItem, 0, len(items))
	for _, item := range items {
		out = append(out, &model.PlayerItem{ID: item.ID, Count: item.Count})
	}
	return out
}

func clonePlayerMail(mail *model.PlayerMail) *model.PlayerMail {
	if mail == nil {
		return nil
	}
	copyMail := *mail
	copyMail.Rewards = make([]*model.PlayerItem, 0, len(mail.Rewards))
	for _, item := range mail.Rewards {
		if item == nil {
			continue
		}
		itemCopy := *item
		copyMail.Rewards = append(copyMail.Rewards, &itemCopy)
	}
	return &copyMail
}

func gmMailIsDynamic(mail *model.PlayerMail) bool {
	if mail == nil {
		return false
	}
	return strings.TrimSpace(mail.Title) != "" ||
		strings.TrimSpace(mail.Content) != "" ||
		strings.TrimSpace(mail.From) != ""
}

func gmMailExpiredAt(mail *model.PlayerMail, now int64) bool {
	return gmMailIsDynamic(mail) && mail.Time > 0 && now >= int64(mail.Time)
}

func gmMailVisibleAt(mail *model.PlayerMail, now int64) bool {
	return mail != nil && !gmMailExpiredAt(mail, now)
}
