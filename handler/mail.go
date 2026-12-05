package handler

import (
	"log"
	"sort"

	"google.golang.org/protobuf/proto"

	"server/config"
	"server/model"
	"server/pb"
	"server/storage"
)

// MailHandler 处理邮件域协议：11002 MailGetReward / 11006 DeleteMail。
//
// 邮件列表本身由登录时的 11004 MailPush 下发（见 PlayerHandler.BuildMailPush），
// 本 handler 只做「领取」与「删除」两个状态迁移。
type MailHandler struct {
	store *storage.Store
}

// NewMailHandler 构造邮件 handler。
func NewMailHandler(s *storage.Store) *MailHandler {
	return &MailHandler{store: s}
}

// HandleMailGetReward 领取邮件附件（CmdID 11002）。
//
// 客户端 DataManager.OnGetMailRewardCallBack 只消费 mailIds（逐个把本地
// MailData.status 置 1），rewards 不读但服务端必须照常回填 —— 邮件界面的
// 附件图标取自该字段。
//
// 幂等：重复领取已被 status!=0 的邮件过滤掉，回包 mailIds 只含本次真正领取的。
func (h *MailHandler) HandleMailGetReward(uid int32, req *pb.MailGetRewardReq) (*pb.MailGetRewardRsp, error) {
	rsp := &pb.MailGetRewardRsp{ErrorCode: int32(pb.Err_Success)}
	ids := req.GetMailId()
	if len(ids) == 0 {
		return rsp, nil
	}
	claimed, rewards := h.store.ClaimMailsAndGrantRewards(uid, ids)
	if len(claimed) == 0 {
		log.Printf("[MAIL] uid=%d 领取请求无可领邮件（已领或不存在）: %v", uid, ids)
		return rsp, nil
	}
	rsp.MailIDs = claimed
	rsp.Rewards = rewards
	rsp.IsFirst = true
	rsp.HasIsFirst = true
	log.Printf("[MAIL] uid=%d 领取邮件 %v，附件 %d 项", uid, claimed, len(rewards))
	return rsp, nil
}

// HandleDeleteMail 删除邮件（CmdID 11006）。
//
// 请求体为空，删哪些由服务端定：只删「已领取」(status!=0) 的邮件，未领取的
// 一律保留 —— 防止客户端一个空请求把未读附件一起抹掉。
// 没有任何可删邮件时回 FAIL 而不是「Success + 空 mailIds」，避免装成功。
func (h *MailHandler) HandleDeleteMail(uid int32, _ *pb.DeleteMailReq) (*pb.DeleteMailRsp, error) {
	rsp := &pb.DeleteMailRsp{ErrorCode: int32(pb.Err_Success)}
	deleted := h.store.DeleteMails(uid)
	if len(deleted) == 0 {
		log.Printf("[MAIL] uid=%d 无可删邮件（未领取的邮件必须保留）", uid)
		rsp.ErrorCode = int32(pb.ErrorEnum_ErrorEnum_FAIL)
		return rsp, nil
	}
	rsp.MailIDs = deleted
	log.Printf("[MAIL] uid=%d 删除邮件 %v", uid, deleted)
	return rsp, nil
}

// HandleMails handles CmdID 11000 Mails list retrieval via BuildMailsRsp.
func (h *MailHandler) HandleMails(uid int32) (*pb.MailsRsp, error) {
	return BuildMailsRsp(h.store, uid)
}

// BuildMailsRsp reads persisted player mails from Store and builds Mails_S2C (CmdID 11000).
func BuildMailsRsp(s *storage.Store, uid int32) (*pb.MailsRsp, error) {
	rsp := &pb.MailsRsp{
		ErrorCode: int32(pb.Err_Success),
		Mails:     []*pb.MailInfoItem{},
	}
	if s == nil || uid <= 0 {
		return rsp, nil
	}
	mails, ok := s.MailSnapshot(uid)
	if !ok || len(mails) == 0 {
		return rsp, nil
	}
	cfg := config.GetConfigManager()
	items := make([]*pb.MailInfoItem, 0, len(mails))
	for _, m := range mails {
		if m == nil || m.ID <= 0 {
			continue
		}
		var rewards []*pb.Reward
		for _, rw := range m.Rewards {
			if rw == nil || rw.ID <= 0 || rw.Count <= 0 {
				continue
			}
			r := &pb.Reward{
				DefId: proto.Int32(rw.ID),
				Count: proto.Int32(rw.Count),
			}
			if cfg != nil {
				if show, hasShow := cfg.GetItemShow(rw.ID); hasShow && show != nil {
					r.Type = proto.Int32(show.Type)
					r.Quality = proto.Int32(show.Quality)
				}
			}
			rewards = append(rewards, r)
		}
		items = append(items, &pb.MailInfoItem{
			ID:      m.ID,
			Type:    m.Type,
			MailID:  m.MailID,
			Time:    m.Time,
			Status:  m.Status,
			Rewards: rewards,
			Start:   m.Start,
			Receive: m.Receive,
			Params:  gmMailParams(m),
		})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ID < items[j].ID })
	rsp.Mails = items
	return rsp, nil
}

func gmMailParams(mail *model.PlayerMail) []pb.MailParam {
	if mail == nil {
		return nil
	}
	if mail.Title == "" && mail.Content == "" && mail.From == "" {
		return nil
	}
	if mail.Title != "" {
		return []pb.MailParam{
			{Title: "title", Value: mail.Title},
			{Title: "content", Value: mail.Content},
			{Title: "from", Value: mail.From},
		}
	}
	var params []pb.MailParam
	if mail.Content != "" {
		params = append(params, pb.MailParam{Title: "content", Value: mail.Content})
	}
	if mail.From != "" {
		params = append(params, pb.MailParam{Title: "from", Value: mail.From})
	}
	return params
}
