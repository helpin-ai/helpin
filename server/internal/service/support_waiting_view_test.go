package service

import (
	"context"
	"testing"
	"time"

	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

func TestSupportSavedWaitingViewLocksBothReasons(t *testing.T) {
	for _, states := range []string{"", "waiting_on_customer"} {
		params := supportInboxViewConversationListParams("ws", "user", model.SupportInboxViewFilters{"nav_filter": "waiting", "states": states, "mailbox_ids": "box", "assignment": "me"})
		if params.Filter != "waiting" || params.Status != "" || len(params.Statuses) != 0 {
			t.Fatalf("saved Waiting params: %+v", params)
		}
	}
}

func TestSupportWaitingListPaginatesEachReasonByStart(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	seedWorkspace(t, db, "wait-scope", "Waiting", "wait-scope", "wait-user")
	repo := repository.NewSupportConversationRepository(db)
	for i, status := range []string{"waiting_on_customer", "waiting_on_team", "waiting_on_customer"} {
		start := time.Date(2026, 12, 16, 10, i, 0, 0, time.UTC)
		id := []string{"first", "other", "last"}[i]
		conv := model.SupportConversation{ID: id, WorkspaceID: "wait-scope", Subject: id, Status: status, WaitingSince: &start, Priority: "medium", Channel: "widget", Source: "widget"}
		if err := repo.Create(ctx, &conv); err != nil {
			t.Fatal(err)
		}
	}
	params := repository.ConversationRepositoryListParams{ConversationListParams: repository.ConversationListParams{WorkspaceID: "wait-scope", UserID: "wait-user", Filter: "waiting", Statuses: []string{"waiting_on_customer"}, Pagination: model.PMPagination{PerPage: 1}}, Role: model.RoleOwner}
	for _, tc := range []struct {
		sort string
		page int
		want string
	}{{"newest", 1, "first"}, {"newest", 2, "last"}, {"oldest", 1, "last"}} {
		params.Sort = tc.sort
		params.Pagination.Page = tc.page
		rows, total, err := repo.List(ctx, params)
		if err != nil || total != 2 || len(rows) != 1 || rows[0].ID != tc.want {
			t.Fatalf("page %+v got total %d rows %+v err %v", tc, total, rows, err)
		}
	}
}

func TestSupportWaitingView(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	seedWorkspace(t, db, "waiting-ws", "Waiting", "waiting", "waiting-user")
	repo := repository.NewSupportConversationRepository(db)
	for _, tc := range []struct {
		id, status, sender string
		awaiting           bool
	}{
		{"replied", "open", "user", false},
		{"customer", "open", "customer", true},
		{"stale", "open", "user", true},
		{"ai", "open", "ai", false},
		{"agent", "open", "agent", false},
		{"empty", "open", "", false},
		{"resolved", "resolved", "user", false},
		{"spam", "spam", "user", false},
		{"explicit", "waiting_on_customer", "user", false},
		{"team", "waiting_on_team", "user", false},
	} {
		conv := model.SupportConversation{ID: tc.id, WorkspaceID: "waiting-ws", Subject: tc.id, Status: tc.status, Priority: "medium", Channel: "widget", Source: "widget"}
		if err := repo.Create(ctx, &conv); err != nil {
			t.Fatal(err)
		}
		if err := db.Model(&conv).Updates(map[string]any{"last_public_sender_type": tc.sender, "customer_awaiting_response": tc.awaiting, "support_state_version": 1, "assigned_user_id": "waiting-user"}).Error; err != nil {
			t.Fatal(err)
		}
	}
	params := repository.ConversationRepositoryListParams{ConversationListParams: repository.ConversationListParams{WorkspaceID: "waiting-ws", UserID: "waiting-user", Filter: "waiting", Pagination: model.PMPagination{Page: 1, PerPage: 50}}, Role: model.RoleOwner}
	check := func(want []string) {
		t.Helper()
		rows, _, err := repo.List(ctx, params)
		if err != nil {
			t.Fatal(err)
		}
		ids := make([]string, 0, len(rows))
		for _, row := range rows {
			ids = append(ids, row.ID)
		}
		assertContainsExactly(t, ids, want)
		stats, err := repo.GetUnreadStats(ctx, "waiting-ws", "waiting-user", "", model.RoleOwner, nil)
		if err != nil {
			t.Fatal(err)
		}
		if stats.WaitingTotal != len(want) {
			t.Fatalf("waiting total = %d, want %d", stats.WaitingTotal, len(want))
		}
	}
	check([]string{"explicit", "team"})
	// Last sender never infers a wait or clears an existing one.
	for _, sender := range []string{"customer", "user"} {
		if err := db.Model(&model.SupportConversation{}).Where("id = ?", "replied").Updates(map[string]any{"last_public_sender_type": sender, "customer_awaiting_response": sender == "customer"}).Error; err != nil {
			t.Fatal(err)
		}
		check([]string{"explicit", "team"})
	}
	var conv model.SupportConversation
	if err := db.First(&conv, "id = ?", "replied").Error; err != nil {
		t.Fatal(err)
	}
	if conv.Status != "open" {
		t.Fatalf("status changed to %s", conv.Status)
	}
	for _, filter := range []string{"inbox", "mine"} {
		params.Filter = filter
		rows, _, err := repo.List(ctx, params)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, row := range rows {
			if row.ID == "replied" {
				found = true
			}
		}
		if !found {
			t.Fatalf("replied missing from %s", filter)
		}
	}
}

func TestSupportInboxViewParamsSnoozedAndSLA(t *testing.T) {
	snoozed := supportInboxViewConversationListParams("ws", "user", model.SupportInboxViewFilters{"nav_filter": "snoozed"})
	if snoozed.Filter != model.SupportConversationListFilterSnoozed {
		t.Fatalf("snoozed view counted as %q", snoozed.Filter)
	}
	breached := supportInboxViewConversationListParams("ws", "user", model.SupportInboxViewFilters{"nav_filter": "inbox", "sla": "breached"})
	if breached.SLA != "breached" || breached.Filter != model.SupportConversationListFilterInbox {
		t.Fatalf("breached view: %+v", breached)
	}
	if ignored := supportInboxViewConversationListParams("ws", "user", model.SupportInboxViewFilters{"sla": "drop table"}); ignored.SLA != "" {
		t.Fatalf("unknown SLA filter kept: %q", ignored.SLA)
	}
}

func TestSupportInboxViewParamsPriority(t *testing.T) {
	params := supportInboxViewConversationListParams("ws", "user", model.SupportInboxViewFilters{"priority": "urgent,high"})
	if params.Priority != "urgent,high" {
		t.Fatalf("priority filter lost: %q", params.Priority)
	}
}

func TestSupportWaitingTransitions(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	const ws, actor = "ws-waits", "actor-waits"
	seedUser(t, db, actor, "agent-waits@example.com", "Alex Morgan", "hash")
	seedWorkspace(t, db, ws, "Waits", "waits", actor)
	conversations := repository.NewSupportConversationRepository(db)
	messages := repository.NewSupportMessageRepository(db)
	svc := NewSupportInboxService(conversations, nil, messages, nil, nil, nil, nil, nil, nil, nil, nil, repository.NewUserRepository(db), nil, nil, nil)
	c := &model.SupportConversation{WorkspaceID: ws, Status: "open", Subject: "Missing screenshot", AssignedUserID: strPtr(actor)}
	if err := conversations.Create(ctx, c); err != nil {
		t.Fatal(err)
	}
	mark := func(status string) *model.SupportConversation {
		t.Helper()
		updated, err := svc.UpdateConversationStatus(ctx, ws, c.ID, status, actor)
		if err != nil || updated.Status != status || model.IsSupportWaitingStatus(status) != (updated.WaitingSince != nil) {
			t.Fatalf("set %s: %+v %v", status, updated, err)
		}
		return updated
	}
	var previous *model.SupportConversation
	for _, status := range []string{"waiting_on_customer", "waiting_on_team"} {
		current := mark(status)
		if previous != nil && !current.WaitingSince.After(*previous.WaitingSince) {
			t.Fatal("switch did not restart waiting")
		}
		if !current.WaitingSince.Equal(*mark(status).WaitingSince) {
			t.Fatal("repeat reset wait")
		}
		for _, internal := range []bool{true, false} {
			if _, err := svc.CreateConversationMessage(ctx, ws, c.ID, model.CreateMessageRequest{Content: "Checking in", MessageType: "reply", IsInternal: internal}, "user", strPtr(actor), nil, strPtr("Alex Morgan")); err != nil {
				t.Fatal(err)
			}
			var after model.SupportConversation
			if err := db.First(&after, "id=?", c.ID).Error; err != nil || after.Status != status || after.WaitingSince == nil || !after.WaitingSince.Equal(*current.WaitingSince) {
				t.Fatalf("follow-up changed wait: %+v %v", after, err)
			}
		}
		previous = current
	}
	mark("open")
	var history []model.SupportMessage
	if err := db.Where("conversation_id = ? AND system_event_type IN ?", c.ID, []string{"waiting_marked", "waiting_stopped"}).Order("created_at").Find(&history).Error; err != nil {
		t.Fatal(err)
	}
	if len(history) != 3 || history[2].Content != "Alex Morgan stopped ‘Waiting on team’." {
		t.Fatalf("unexpected history: %+v", history)
	}
	for _, msg := range history {
		if !msg.IsInternal || msg.WidgetVisible() || derefString(msg.SenderUserID) != actor {
			t.Fatalf("private history: %+v", msg)
		}
	}
	for _, status := range []string{"waiting_on_customer", "waiting_on_team"} {
		mark(status)
		if _, err := svc.CreateConversationMessage(ctx, ws, c.ID, model.CreateMessageRequest{Content: "Here is the screenshot", MessageType: "reply"}, "customer", nil, nil, nil); err != nil {
			t.Fatal(err)
		}
		var after model.SupportConversation
		if err := db.First(&after, "id = ?", c.ID).Error; err != nil || after.Status != "open" || after.WaitingSince != nil {
			t.Fatalf("customer reply: %+v %v", after, err)
		}
	}
	mark("waiting_on_team")
	mark("resolved")
	if _, err := svc.CreateConversationMessage(ctx, ws, c.ID, model.CreateMessageRequest{Content: "A correction", MessageType: "reply"}, "user", strPtr(actor), nil, strPtr("Alex Morgan")); err != nil {
		t.Fatal(err)
	}
	var corrected model.SupportConversation
	if err := db.First(&corrected, "id=?", c.ID).Error; err != nil || corrected.Status != "open" || corrected.WaitingSince != nil || corrected.ResolvedAt != nil {
		t.Fatalf("correction after resolution: %+v %v", corrected, err)
	}
}
