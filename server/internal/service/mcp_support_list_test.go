package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

func TestMCPSupportInboxFilter(t *testing.T) {
	db := newTestDB(t)
	seedWorkspaceMember(t, db, "member", "ws", "user", "member@example.test", "Member", model.RoleMember)
	mustExec(t, db, `INSERT INTO support_mailboxes (id,workspace_id,name,handle,created_by_id) VALUES
        ('billing','ws','Billing','billing','user'), ('sales','ws','Sales','sales','user')`)
	mustExec(t, db, `INSERT INTO support_mailbox_memberships (mailbox_id,workspace_member_id) VALUES ('billing','member')`)
	mustExec(t, db, `INSERT INTO support_conversations (id, workspace_id, mailbox_id, display_id, subject, status) VALUES
        ('a','ws','billing',1,'Refund A','open'), ('b','ws','billing',2,'Refund B','open'),
        ('c','ws','billing',3,'Refund closed','resolved'), ('d','ws','billing',4,'Other','open'),
        ('e','ws','sales',5,'Refund sales','open'), ('f','ws',NULL,6,'Refund shared','open'),
        ('g','other',NULL,7,'Refund elsewhere','open')`)
	mustExec(t, db, `UPDATE support_conversations SET created_at = datetime('2026-01-01', '+' || display_id || ' days')`)
	mustExec(t, db, `UPDATE support_conversations SET needs_human_reply = id IN ('a','b','e','g')`)
	mustExec(t, db, `UPDATE support_conversations SET priority='high' WHERE id IN ('a','b','e')`)
	mustExec(t, db, `INSERT INTO support_conversation_tags (conversation_id,tag_id) VALUES
		('a','vip'), ('b','vip'), ('b','refund'), ('c','refund'), ('e','vip')`)
	const teammate = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	seedWorkspaceMember(t, db, "member-2", "ws", teammate, "teammate@example.test", "Teammate", model.RoleMember)
	mustExec(t, db, `UPDATE support_conversations SET assigned_user_id=? WHERE id IN ('a','e')`, teammate)
	mustExec(t, db, `UPDATE support_conversations SET assigned_user_id='user' WHERE id='b'`)
	mustExec(t, db, `UPDATE support_conversations SET assigned_agent_id='agent' WHERE id='c'`)
	const outsider = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	seedWorkspaceMember(t, db, "other-member", "other", outsider, "other@example.test", "Other", model.RoleMember)
	mustExec(t, db, `UPDATE support_conversations SET assigned_user_id=? WHERE id='d'`, outsider)
	svc := &MCPService{support: &SupportInboxService{conversationRepo: repository.NewSupportConversationRepository(db)}}
	actor := &authorization.Actor{WorkspaceID: "ws", WorkspaceMemberID: "member", Role: model.RoleMember}
	ctx := authorization.WithActor(context.Background(), actor)
	for _, tc := range []struct {
		name, args string
		total      int64
		ids        []string
	}{
		{"accessible across inboxes", `{"search":"Refund","status":"open"}`, 3, []string{"f", "b", "a"}},
		{"filtered second page", `{"inbox_id":"billing","search":"Refund","status":"open","limit":1,"offset":1}`, 2, []string{"a"}},
		{"needs reply across accessible inboxes", `{"needs_human_reply":true}`, 2, []string{"b", "a"}},
		{"needs reply second page", `{"inbox_id":"billing","needs_human_reply":true,"status":"open","search":"Refund","limit":1,"offset":1}`, 2, []string{"a"}},
		{"does not need reply", `{"inbox_id":"billing","needs_human_reply":false}`, 2, []string{"d", "c"}},
		{"priority", `{"priority":"high"}`, 2, []string{"b", "a"}},
		{"any requested tag", `{"tag_ids":["vip","refund"]}`, 3, []string{"c", "b", "a"}},
		{"missing tag", `{"tag_ids":["missing"]}`, 0, nil},
		{"combined filters second page", `{"inbox_id":"billing","needs_human_reply":true,"priority":"high","tag_ids":["vip","refund"],"limit":1,"offset":1}`, 2, []string{"a"}},
		{"teammate", `{"assigned_to":"` + teammate + `","priority":"high"}`, 1, []string{"a"}},
		{"mine", `{"assigned_to":"me"}`, 1, []string{"b"}},
		{"unassigned", `{"assigned_to":"unassigned"}`, 1, []string{"f"}},
		{"outside workspace", `{"assigned_to":"` + outsider + `"}`, 0, nil},
		{"private inbox", `{"inbox_id":"sales"}`, 0, nil},
		{"unknown inbox", `{"inbox_id":"missing"}`, 0, nil},
		{"shared only", `{"inbox_id":"shared"}`, 1, []string{"f"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, err := svc.executeSpecialMCPTool(ctx, &model.MCPPrincipal{WorkspaceID: "ws", Kind: model.MCPPrincipalKindUser, UserID: "user"}, actor, "list_support_conversations", json.RawMessage(tc.args))
			if err != nil {
				t.Fatal(err)
			}
			page := result.Data.(map[string]any)
			items := page["items"].([]model.SupportConversation)
			var ids []string
			for _, item := range items {
				ids = append(ids, item.ID)
			}
			if page["total"] != tc.total || !slices.Equal(ids, tc.ids) {
				t.Fatalf("got total %v and ids %v, want %d and %v", page["total"], ids, tc.total, tc.ids)
			}
		})
	}

	summary, err := svc.executeSpecialMCPTool(ctx, &model.MCPPrincipal{WorkspaceID: "ws"}, actor, "list_support_conversations", json.RawMessage(`{"view":"summary","inbox_id":"billing","search":"Refund","status":"open","limit":1,"offset":1}`))
	if err != nil {
		t.Fatal(err)
	}
	page := summary.Data.(map[string]any)
	rows := page["items"].([]map[string]any)
	if page["total"] != int64(2) || len(rows) != 1 || rows[0]["id"] != "a" || len(rows[0]) != 10 {
		t.Fatalf("unexpected summary page: %v", page)
	}

	_, err = svc.executeSpecialMCPTool(ctx, &model.MCPPrincipal{Kind: model.MCPPrincipalKindService, WorkspaceID: "ws"}, actor, "list_support_conversations", json.RawMessage(`{"assigned_to":"me"}`))
	if !errors.Is(err, ErrMCPInvalidArguments) {
		t.Fatalf("service account using me: %v", err)
	}
}

func TestMCPConversationTaskHandoffReplies(t *testing.T) {
	env := newConversationTaskTestEnv(t)
	for _, name := range []string{"Invoice legacy", "Invoice current", "Sync A", "Sync B", "Sync C", "Sync D", "Sync E", "Sync F"} {
		id := env.createTask(t, name).Task.ID
		if _, _, err := env.convRepo.LinkTaskForHandoff(t.Context(), env.wsID, env.conversation.ID, id, true); err != nil {
			t.Fatal(err)
		}
	}
	svc := &MCPService{support: env.svc}
	actor := &authorization.Actor{WorkspaceID: env.wsID, Role: model.RoleOwner}
	ctx := authorization.WithActor(t.Context(), actor)
	for _, tc := range []struct {
		query                string
		limit, offset        int
		match, action, reply string
	}{
		{"legacy", 10, 0, "single", "report_already_linked", "(Invoice legacy) is already linked"},
		{"invoice", 10, 0, "multiple", "ask_user", "(Invoice legacy) or "},
		{"sync", 10, 0, "multiple", "ask_user", "6 visible linked tasks match"},
		{"invoice", 1, 0, "multiple", "read_next_page", ""},
		{"missing", 10, 0, "none", "read_unfiltered_links", ""},
		{"invoice", 1, 1, "", "", ""},
		{"", 10, 0, "", "", ""},
	} {
		t.Run(fmt.Sprintf("%s-%d-%d", tc.query, tc.limit, tc.offset), func(t *testing.T) {
			args, err := json.Marshal(map[string]any{"conversation_id": env.conversation.ID, "query": tc.query, "limit": tc.limit, "offset": tc.offset})
			if err != nil {
				t.Fatal(err)
			}
			result, err := svc.executeSpecialMCPTool(ctx, &model.MCPPrincipal{WorkspaceID: env.wsID}, actor, "list_support_conversation_tasks", args)
			if err != nil {
				t.Fatal(err)
			}
			data := result.Data.(map[string]any)
			match, _ := data["title_match"].(string)
			action, _ := data["next_action"].(string)
			reply, hasReply := data["suggested_reply"].(string)
			if match != tc.match || action != tc.action || hasReply != (tc.reply != "") || !strings.Contains(reply, tc.reply) {
				t.Fatalf("unexpected handoff: %v", data)
			}
			if tc.query == "invoice" && tc.action == "ask_user" {
				for _, item := range data["items"].([]model.SupportLinkedTask) {
					if !strings.Contains(reply, item.TaskKey+" ("+item.Name+")") {
						t.Fatalf("missing choice in %q", reply)
					}
				}
			}
		})
	}
}
