package service

import (
	"context"
	"encoding/json"
	"gorm.io/gorm"
	"net/mail"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/crmemail"
	"github.com/helpin-ai/helpin/server/internal/model"
)

func (s *CRMEmailService) SetSupportInbox(inbox *SupportInboxService) { s.support = inbox }

func emailList(value string) []string {
	var result []string
	list, err := mail.ParseAddressList(value)
	if err == nil {
		for _, addr := range list {
			result = append(result, strings.ToLower(addr.Address))
		}
	}
	return result
}

func (s *CRMEmailService) supportContactThreads(ctx context.Context, ws, user, contactID, conversationID string) ([]model.CRMEmailThreadDetail, error) {
	inbox := s.support
	if os.Getenv("CRM_SUPPORT_EMAILS") == "off" || inbox == nil || contactID == "" {
		return nil, nil
	}
	actor, edit, _, err := inbox.deliveryAccess(ctx, ws, false)
	if err != nil || actor.UserID != user || !inbox.authzService.Can(actor, authorization.PermCRMRead) {
		return nil, nil
	}
	allowed, err := inbox.authzService.CanAccessModule(ctx, actor, model.ModuleSupport)
	if err != nil || !allowed {
		return nil, nil
	}
	db := inbox.conversationRepo.DB().WithContext(ctx)
	var contact model.CRMContact
	if err = db.Where("workspace_id=? AND id=?", ws, contactID).First(&contact).Error; err != nil {
		return nil, err
	}
	address := strings.ToLower(strings.TrimSpace(derefString(contact.Email)))
	if address == "" {
		return nil, nil
	}
	logs, err := inbox.conversationRepo.ContactEmailLogs(ctx, ws, contactID, address, conversationID, actor.WorkspaceMemberID, actor.Role)
	if err != nil || len(logs) == 0 {
		return nil, err
	}
	var convIDs, logIDs []string
	for _, l := range logs {
		convIDs = append(convIDs, l.ConversationID)
		logIDs = append(logIDs, l.ID)
	}
	var conversations []model.SupportConversation
	if err = db.Select("id,display_id,status,crm_contact_id").Where("workspace_id=? AND id IN ?", ws, convIDs).Find(&conversations).Error; err != nil {
		return nil, err
	}
	convs := map[string]model.SupportConversation{}
	for _, c := range conversations {
		convs[c.ID] = c
	}
	var duplicates int64
	if err = db.Model(&model.CRMContact{}).Where("workspace_id=? AND lower(trim(email))=?", ws, address).Count(&duplicates).Error; err != nil {
		return nil, err
	}
	var events []model.SupportDeliveryEvent
	if err = db.Where("workspace_id=? AND log_id IN ? AND address=?", ws, logIDs, address).Order("occurred_at ASC").Find(&events).Error; err != nil {
		return nil, err
	}
	status := map[string]string{}
	for _, e := range events {
		switch e.Kind {
		case "bounce", "spam_complaint":
			status[e.LogID] = "bounced"
		case "delivery":
			if status[e.LogID] == "" {
				status[e.LogID] = "delivered"
			}
		case "open":
			if status[e.LogID] != "bounced" {
				status[e.LogID] = "opened"
			}
		}
	}
	var files map[string][]model.SupportAttachmentPayload
	if conversationID != "" && inbox.attachmentService != nil {
		var ids []string
		for _, l := range logs {
			ids = append(ids, l.MessageIDs...)
		}
		files, err = inbox.attachmentService.PayloadsByMessage(ctx, ids)
		if err != nil {
			return nil, err
		}
	}
	byConv := map[string]*model.CRMEmailThreadDetail{}
	seen := map[string]bool{}
	for _, l := range logs {
		c, ok := convs[l.ConversationID]
		if !ok || len(l.MessageIDs) == 0 {
			continue
		}
		if duplicates > 1 && derefString(c.CRMContactID) != contactID {
			continue
		}
		to := emailList(l.ToEmail)
		cc := normalizeSupportEmailList(l.CCEmails)
		direct := strings.EqualFold(l.FromEmail, address) || slices.Contains(to, address)
		if !direct && !slices.Contains(cc, address) {
			continue
		}
		if l.RFCMessageID != "" {
			key := deliveryID(l.RFCMessageID, strings.ToLower(l.FromEmail), strings.Join(to, ","), strings.Join(cc, ","))
			if seen[key] {
				continue
			}
			seen[key] = true
		}
		d := byConv[c.ID]
		if d == nil {
			ids, _ := json.Marshal([]string{contactID})
			d = &model.CRMEmailThreadDetail{Thread: model.CRMEmailThread{ID: "support:" + contactID + ":" + c.ID, WorkspaceID: ws, SupportConversationID: c.ID, SupportDisplayID: c.DisplayID, SupportReply: edit && c.Status != "spam", MailboxProvider: "support", ContactIDs: ids}, Participants: []model.CRMEmailParticipant{}}
			byConv[c.ID] = d
		}
		body := l.EmailVisibleText
		if body == "" {
			body = l.StrippedText
		}
		msg := model.CRMEmailMessage{SupportDirect: direct, ID: l.ID, WorkspaceID: ws, ThreadID: &d.Thread.ID, Subject: l.Subject, FromAddress: l.FromEmail, FromName: optionalStringPtr(l.FromDisplayName), SentAt: l.CreatedAt, CreatedAt: l.CreatedAt, Direction: l.Direction, BodyText: &body, BodyHTML: optionalStringPtr(l.HTMLBody), RFCMessageID: optionalStringPtr(l.RFCMessageID), ContactID: &contactID, ContactIDs: []string{contactID}}
		if len(l.MessageIDs) == 1 {
			msg.SupportMessageID = l.MessageIDs[0]
		}
		for _, mid := range l.MessageIDs {
			for _, a := range files[mid] {
				if a.URL != "" {
					msg.SupportFiles = append(msg.SupportFiles, model.SupportEmailFile{Name: a.FileName, URL: a.URL})
				}
			}
		}
		if to == nil {
			to = []string{}
		}
		msg.ToAddresses, _ = json.Marshal(to)
		msg.CCAddresses, _ = json.Marshal(cc)
		msg.SupportStatus = "received"
		if l.Direction == "outbound" {
			msg.SupportStatus = status[l.ID]
			if msg.SupportStatus == "" {
				msg.SupportStatus = "sent"
				if len(to)+len(cc) == 1 && l.Status != "" {
					msg.SupportStatus = l.Status
				}
			}
		}
		d.Messages = append(d.Messages, msg)
		d.Thread.MessageCount++
		d.Thread.LatestMessage = &msg
		d.Thread.Subject = l.Subject
		d.Thread.LastMessageAt = l.CreatedAt
	}
	rows := make([]model.CRMEmailThreadDetail, 0, len(byConv))
	for _, d := range byConv {
		rows = append(rows, *d)
	}
	return rows, nil
}

// Only match exact RFC IDs and identical visible participants. Subjects,
// snippets and timestamps are not sufficient evidence for deduplication.
func participantKey(m model.CRMEmailMessage) string {
	from := crmemail.NormalizeEmailAddress(m.FromAddress)
	to, cc := crmemail.ParseAddressJSONArray(m.ToAddresses), crmemail.ParseAddressJSONArray(m.CCAddresses)
	if from == "" || len(to)+len(cc) == 0 {
		return ""
	}
	slices.Sort(to)
	slices.Sort(cc)
	return deliveryID(from, strings.Join(to, ","), strings.Join(cc, ","))
}

func (s *CRMEmailService) matchedMailboxCopies(ctx context.Context, ws string, threads []model.CRMEmailThreadDetail) ([]model.CRMEmailMessage, error) {
	refs := map[string]map[string]bool{}
	var keys []string
	for _, thread := range threads {
		for _, msg := range thread.Messages {
			id := strings.TrimSpace(derefString(msg.RFCMessageID))
			k := participantKey(msg)
			if id == "" || k == "" {
				continue
			}
			if refs[id] == nil {
				keys = append(keys, id)
				refs[id] = map[string]bool{}
			}
			refs[id][k] = true
		}
	}
	if len(keys) == 0 {
		return nil, nil
	}
	var copies []model.CRMEmailMessage
	db := s.contactRepo.DB().WithContext(ctx)
	if err := db.Select("id,thread_id,rfc_message_id,from_address,to_addresses,cc_addresses").Where("workspace_id=? AND rfc_message_id IN ?", ws, keys).Find(&copies).Error; err != nil {
		return nil, err
	}
	return slices.DeleteFunc(copies, func(m model.CRMEmailMessage) bool {
		return !refs[derefString(m.RFCMessageID)][participantKey(m)]
	}), nil
}

func (s *CRMEmailService) contactThreads(ctx context.Context, ws, user string, f model.CRMEmailThreadListFilters, p model.PMPagination) ([]model.CRMEmailThread, int64, error) {
	scope := derefString(f.Scope)
	if scope == "support" && (f.ContactID == nil || s.support == nil || f.CompanyID != nil || f.DealID != nil || f.EmailAccountID != nil) {
		return nil, 0, nil
	}
	if f.ContactID == nil || f.CompanyID != nil || f.DealID != nil || f.EmailAccountID != nil || s.support == nil {
		return s.emailRepo.ListThreads(ctx, ws, f, p)
	}
	data, err := s.supportContactThreads(ctx, ws, user, *f.ContactID, "")
	if err != nil {
		return nil, 0, err
	}
	var extra []model.CRMEmailThread
	search := strings.ToLower(strings.TrimSpace(derefString(f.Search)))
	for _, d := range data {
		direct, match := false, false
		for _, m := range d.Messages {
			if m.SupportDirect {
				direct = true
			}
			if strings.Contains(strings.ToLower(m.Subject+" "+m.FromAddress+" "+derefString(m.BodyText)+" "+string(m.ToAddresses)+" "+string(m.CCAddresses)), search) {
				match = true
			}
		}
		if match && scope != "needs_reply" && (scope != "direct" || direct) {
			extra = append(extra, d.Thread)
		}
	}
	// A mailbox thread may contain unrelated messages. Exclude only copies
	// where every message can be matched to a visible Support email.
	if scope != "support" && len(data) > 0 {
		copies, e := s.matchedMailboxCopies(ctx, ws, data)
		if e != nil {
			return nil, 0, e
		}
		db := s.contactRepo.DB().WithContext(ctx)
		counts := map[string]int{}
		for _, m := range copies {
			counts[derefString(m.ThreadID)]++
		}
		var matching []string
		for id := range counts {
			if id != "" {
				matching = append(matching, id)
			}
		}
		if len(matching) > 0 {
			var threads []model.CRMEmailThread
			if err = db.Select("id,message_count").Where("workspace_id=? AND id IN ?", ws, matching).Find(&threads).Error; err != nil {
				return nil, 0, err
			}
			for _, t := range threads {
				if counts[t.ID] == t.MessageCount {
					f.ExcludeThreadIDs = append(f.ExcludeThreadIDs, t.ID)
				}
			}
		}
	}
	start := max(0, (p.Page-1)*p.PerPage)
	var total int64
	if scope != "support" {
		if len(extra) == 0 {
			return s.emailRepo.ListThreads(ctx, ws, f, p)
		}
		// Only the preceding support rows can shift a mailbox row into this page.
		offset := max(0, start-len(extra))
		f.WindowOffset = &offset
		var rows []model.CRMEmailThread
		rows, total, err = s.emailRepo.ListThreads(ctx, ws, f, model.PMPagination{Page: 1, PerPage: start - offset + p.PerPage})
		if err != nil {
			return nil, 0, err
		}
		start -= offset
		total += int64(len(extra))
		extra = append(extra, rows...)
	} else {
		total = int64(len(extra))
	}
	slices.SortFunc(extra, func(a, b model.CRMEmailThread) int {
		n := a.LastMessageAt.Compare(b.LastMessageAt)
		if n == 0 {
			n = strings.Compare(a.ID, b.ID)
		}
		if derefString(f.Sort) == "oldest" {
			return n
		}
		return -n
	})
	return extra[min(start, len(extra)):min(start+p.PerPage, len(extra))], total, nil
}

// Contact dates use the whole visible history, independent of the loaded page.
func (s *CRMEmailService) ContactEmailDates(ctx context.Context, ws, user, id string) ([]time.Time, error) {
	if s.support == nil || os.Getenv("CRM_SUPPORT_EMAILS") == "off" {
		return nil, nil
	}
	threads, err := s.supportContactThreads(ctx, ws, user, id, "")
	if err != nil {
		return nil, err
	}
	db := s.contactRepo.DB().WithContext(ctx)
	copies, err := s.matchedMailboxCopies(ctx, ws, threads)
	if err != nil {
		return nil, err
	}
	if len(copies) > 0 {
		ids := make([]string, 0, len(copies))
		for _, m := range copies {
			ids = append(ids, m.ID)
		}
		db = db.Where("id NOT IN ?", ids).Session(&gorm.Session{})
	}
	var bounds []time.Time
	for _, order := range []string{"sent_at ASC", "sent_at DESC"} {
		var msg model.CRMEmailMessage
		r := db.Select("sent_at").Where("workspace_id=? AND (contact_id=? OR id IN (SELECT message_id FROM crm_email_message_contacts WHERE contact_id=?))", ws, id, id).Order(order).Limit(1).Find(&msg)
		if r.Error != nil {
			return nil, r.Error
		}
		if r.RowsAffected > 0 {
			bounds = append(bounds, msg.SentAt)
		}
	}
	for _, d := range threads {
		bounds = append(bounds, d.Messages[0].SentAt, d.Thread.LastMessageAt)
	}
	if len(bounds) == 0 {
		return nil, nil
	}
	slices.SortFunc(bounds, func(a, b time.Time) int { return a.Compare(b) })
	return []time.Time{bounds[0], bounds[len(bounds)-1]}, nil
}
