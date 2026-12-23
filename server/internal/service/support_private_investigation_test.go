package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/helpin-ai/helpin/server/internal/llm"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

func TestSupportPrivateHistoryFollowsAudience(t *testing.T) {
	db := newTestDB(t)
	seedProductToolConversation(t, db)
	createProductToolAgentRunTables(t, db)
	svc := NewInternalCommandService(nil, nil, nil, nil, nil, nil, nil, nil)
	svc.SetSupportDependencies(repository.NewSupportMessageRepository(db), repository.NewSupportConversationRepository(db), nil)
	svc.SetAgentRunDependencies(repository.NewAgentRunRepository(db), nil)
	for _, tc := range []struct {
		name, trigger, actor, target string
		wantTotal                    int
		wantContent                  string
	}{
		{"live", supportChatTriggerType, "", "support_conversation", 1, "The widget will not load."},
		{"live with actor", supportChatTriggerType, "staff", "support_conversation", 1, "The widget will not load."},
		{"scheduled", supportFollowUpTriggerType, "staff", "support_conversation", 1, "The widget will not load."},
		{"autonomous research", "plan_step", "", "workspace", 1, "The widget will not load."},
		{"staff investigation", "dock_chat", "staff", "workspace", 2, "Investigating now."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			saved := mustJSON(model.AgentRunInputPayload{Trigger: &model.AgentRunTriggerContext{TriggerType: tc.trigger}})
			mustExec(t, db, `UPDATE agent_runs SET target_type=?, target_id='conv-1', external_runtime_id='runtime', input=? WHERE id='run-1'`, tc.target, []byte(saved))
			meta := model.InternalCommandContext{WorkspaceID: "ws-1", AgentID: "echo", AgentScopeResolved: true, ActorID: tc.actor, TargetType: tc.target, TargetID: "conv-1", RunID: "runtime"}
			out, err := svc.Execute(ctx, meta, "support.list_conversation_messages", json.RawMessage(`{"conversation_id":"conv-1","limit":1,"include_internal":true,"include_attachment_analysis":true}`))
			if err != nil {
				t.Fatal(err)
			}
			var result struct {
				Total    int
				Messages []struct{ Content string }
			}
			if err := json.Unmarshal(out, &result); err != nil || result.Total != tc.wantTotal || len(result.Messages) != 1 || result.Messages[0].Content != tc.wantContent {
				t.Fatalf("unexpected history page %s, error %v", out, err)
			}
		})
	}
}

func TestSupportPrivateLookupCannotBypassReview(t *testing.T) {
	for _, tc := range []struct {
		name, kind              string
		verified, prior, failed bool
	}{
		{name: "uncited answer", kind: "answer"},
		{name: "conversational", kind: "conversational"},
		{name: "clarification", kind: "clarify"},
		{name: "progress", kind: "progress"},
		{name: "earlier turn", kind: "conversational", prior: true},
		{name: "error may include private data", kind: "conversational", failed: true},
		{name: "signed customer still needs evidence", kind: "conversational", verified: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			commands, db, meta := setupSupportHandoffCheckTest(t, AgentRuntimeToolCall{ToolName: "mcp__logs__lookup", Output: json.RawMessage(`{"billing":"declined"}`)})
			mustExec(t, db, `UPDATE agent_runs SET input=? WHERE id='run'`, []byte(`{"trigger":{"trigger_type":"support_chat"}}`))
			runtime := commands.agentService.agentRuntimeClient.(*fakeAgentRuntimeSignalClient)
			if tc.prior {
				runtime.toolCalls[meta.RunID][0].CreatedAt = time.Now().Add(-time.Hour)
			}
			if tc.failed {
				runtime.toolCalls[meta.RunID][0].Error = "declined"
			}
			if tc.verified {
				seedSupportMCPVisitor(t, db, model.IdentityTrustVerified)
			}
			provider := &scriptedSupportRewriteLLM{response: llm.ChatResponse{Content: `{"allowed":true,"unsupported_claims":[]}`}}
			commands.supportAIService.llmProvider = provider
			send := commands.executeSupportSendReply
			if tc.kind == "progress" {
				send = commands.executeSupportProgress
			}
			output, err := send(context.Background(), meta, mustJSON(map[string]any{"content": "Your payment was declined.", "reply_kind": tc.kind, "confidence": 1}))
			if err != nil {
				t.Fatal(err)
			}
			var result struct {
				Status, Reason string
				Next           string `json:"next_action"`
			}
			if err := json.Unmarshal(output, &result); err != nil || result.Status != "evidence_unavailable" || len(provider.lastReq.Messages) != 0 {
				t.Fatalf("unexpected result %s, error %v", output, err)
			}
			if !tc.verified && (result.Reason != "team_only" || !strings.Contains(result.Next, "add_support_conversation_note") || !strings.Contains(result.Next, "escalate_to_human without customer_update")) {
				t.Fatalf("missing private next step: %s", output)
			}
			var count int64
			if err := db.Model(&model.SupportMessage{}).Where("sender_type='ai' AND is_internal=false").Count(&count).Error; err != nil || count != 0 {
				t.Fatalf("public replies = %d, error = %v", count, err)
			}
		})
	}
}

func TestSupportPrivateInvestigationHandoff(t *testing.T) {
	commands, db, meta := setupSupportHandoffCheckTest(t, AgentRuntimeToolCall{ToolName: "mcp__logs__lookup", Output: json.RawMessage(`{"billing":"declined"}`)})
	output, err := commands.executeSupportEscalate(context.Background(), meta, json.RawMessage(`{
		"reason":"cannot_answer","issue_summary":"Payment issue. Verify the visitor before discussing billing.",
		"checked":[{"tool":"mcp__logs__lookup","finding":"Payment declined. Account match is unverified."}],
		"customer_update":"Your payment was declined.",
		"claims":[{"text":"Your payment was declined.","evidence_ids":["mcp__logs__lookup"]}]
	}`))
	if err != nil || !strings.Contains(string(output), `"status":"escalated"`) {
		t.Fatalf("handoff = %s, %v", output, err)
	}
	card := savedHandoffCard(t, db)
	if len(card.Checked) != 1 || card.Checked[0].Source != "Post logs" || !strings.Contains(card.Checked[0].Finding, "declined") {
		t.Fatalf("team lost the finding: %+v", card.Checked)
	}
	var replies []model.SupportMessage
	if err := db.Where("is_internal=false AND sender_type='ai'").Find(&replies).Error; err != nil || len(replies) != 1 || replies[0].Content == "" {
		t.Fatalf("expected a single handoff message, got %d: %v", len(replies), err)
	}
	if strings.Contains(strings.ToLower(replies[0].Content+replies[0].Metadata), "declined") {
		t.Fatal("private finding included in public handoff")
	}
}

type revokeSessionOnReview struct {
	scriptedSupportRewriteLLM
	revoke func()
}

func (p *revokeSessionOnReview) ChatCompletion(ctx context.Context, req llm.ChatRequest) (*llm.ChatResponse, error) {
	p.revoke()
	return p.scriptedSupportRewriteLLM.ChatCompletion(ctx, req)
}

func TestSupportPrivateReplyRechecksSignedSessionAfterReview(t *testing.T) {
	commands, db, meta := setupSupportHandoffCheckTest(t, AgentRuntimeToolCall{
		ToolName: "mcp__logs__lookup", Output: json.RawMessage(`{"email":"customer@example.com","status":"failed"}`),
	})
	seedSupportMCPVisitor(t, db, model.IdentityTrustVerified)
	provider := &revokeSessionOnReview{revoke: func() {
		mustExec(t, db, `UPDATE support_widget_sessions SET revoked_at=? WHERE id='session'`, time.Now())
	}}
	provider.response = llm.ChatResponse{Content: `{"allowed":true,"unsupported_claims":[],"customer_scoped":true,"supported":true,"safe":true,"confidence":0.99}`}
	commands.supportAIService.llmProvider = provider
	out, err := commands.executeSupportSendReply(context.Background(), meta, json.RawMessage(`{"content":"Your import failed.","reply_kind":"answer","confidence":0.96,"source_doc_ids":["mcp__logs__lookup"],"claims":[{"text":"Your import failed.","evidence_ids":["mcp__logs__lookup"]}]}`))
	if err != nil || len(provider.lastReq.Messages) == 0 || !strings.Contains(string(out), `"reason":"team_only"`) {
		t.Fatalf("unexpected result after revocation %s, error %v", out, err)
	}
	var count int64
	if err := db.Model(&model.SupportMessage{}).Where("sender_type='ai' AND is_internal=false").Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("public replies = %d, error = %v", count, err)
	}
}

func TestSupportPrivateReplyAudience(t *testing.T) {
	_, _, db, conv, _, _ := setupSupportProgressTest(t)
	seedSupportMCPVisitor(t, db, model.IdentityTrustVerified)
	conv.AnonymousID, conv.CustomerEmail = strPtr("visitor"), strPtr("customer@example.com")
	for _, tc := range []struct {
		name   string
		change func(*model.SupportConversation, *model.SupportMessage)
	}{
		{"extra recipient", func(c *model.SupportConversation, _ *model.SupportMessage) {
			c.EmailCC = model.DocsStringArray{"other@example.com"}
		}},
		{"merged audience", func(c *model.SupportConversation, _ *model.SupportMessage) {
			c.MergeEmailRecipients = []string{"other@example.com"}
		}},
		{"widget continued by email", func(_ *model.SupportConversation, m *model.SupportMessage) { m.ViaChannel = strPtr("email") }},
		{"account recovery", func(_ *model.SupportConversation, m *model.SupportMessage) {
			m.Metadata = string(mustJSON(map[string]any{"support_screening": model.SupportScreeningDecision{Version: 1, Action: model.ScreeningAllow, Reason: "recovery", Verification: requireSignIn}}))
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, m := *conv, model.SupportMessage{}
			tc.change(&c, &m)
			if _, err := supportPrivateAccountEmail(context.Background(), repository.NewSupportConversationRepository(db), &c, &m); !errors.Is(err, errSupportTeamOnly) {
				t.Fatalf("expected team-only, got %v", err)
			}
		})
	}
}

func TestSupportPrivateLookupAuditFailure(t *testing.T) {
	for _, connected := range []bool{false, true} {
		t.Run(map[bool]string{true: "connected", false: "no external tools"}[connected], func(t *testing.T) {
			commands, db, meta := setupSupportHandoffCheckTest(t)
			mustExec(t, db, "DELETE FROM command_bar_plans")
			runtime := commands.agentService.agentRuntimeClient.(*fakeAgentRuntimeSignalClient)
			runtime.listErr = errors.New("unavailable")
			mustExec(t, db, `CREATE TABLE agent_run_external_mcp_bindings (workspace_id TEXT,agent_run_id TEXT,created_at DATETIME)`)
			if connected {
				mustExec(t, db, `INSERT INTO agent_run_external_mcp_bindings VALUES ('ws','run',?)`, time.Now())
			}
			commands.supportAIService.llmProvider = &scriptedSupportRewriteLLM{response: llm.ChatResponse{Content: `{"allowed":true,"unsupported_claims":[]}`}}
			out, err := commands.executeSupportSendReply(context.Background(), meta, json.RawMessage(`{"content":"Hello, how can I help?","reply_kind":"conversational","confidence":1}`))
			if err != nil {
				t.Fatal(err)
			}
			var result struct{ Status string }
			if err := json.Unmarshal(out, &result); err != nil {
				t.Fatal(err)
			}
			if connected && result.Status != "evidence_unavailable" || !connected && result.Status != "sent" {
				t.Fatalf("unexpected outcome %s", out)
			}
		})
	}
}

func TestSupportPrivateLookupIgnoresUnrelatedCalls(t *testing.T) {
	commands, db, meta := setupSupportHandoffCheckTest(t, AgentRuntimeToolCall{ToolName: "mcp__helpin__search_knowledge"})
	mustExec(t, db, "DELETE FROM command_bar_plans")
	runtime := commands.agentService.agentRuntimeClient.(*fakeAgentRuntimeSignalClient)
	runtime.toolCalls[meta.RunID] = append(runtime.toolCalls[meta.RunID], AgentRuntimeToolCall{RunID: "other-run", ToolName: "mcp__logs__lookup"})
	commands.supportAIService.llmProvider = &scriptedSupportRewriteLLM{response: llm.ChatResponse{Content: `{"allowed":true,"unsupported_claims":[]}`}}
	out, err := commands.executeSupportSendReply(context.Background(), meta, json.RawMessage(`{"content":"Hello, how can I help?","reply_kind":"conversational","confidence":1}`))
	if err != nil || !strings.Contains(string(out), `"status":"sent"`) {
		t.Fatalf("unexpected outcome %s, error %v", out, err)
	}
	if len(runtime.listToolCallCalls) != 1 {
		t.Fatalf("tool audits per reply = %d", len(runtime.listToolCallCalls))
	}
}

func TestSupportPrivateLookupStartsCleanVisitorTurn(t *testing.T) {
	for _, tc := range []struct {
		name                           string
		private, deferred, unavailable bool
	}{
		{name: "unused connection"},
		{name: "after lookup", private: true},
		{name: "queued visitor", private: true, deferred: true},
		{name: "cannot verify history", unavailable: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			chat, runtime := setupSupportChatLaunch(t, "Check my payment", "Private finding", "How can I invite someone?")
			db := chat.conversationRepo.DB()
			mustExec(t, db, `UPDATE support_messages SET is_internal=true, sender_type='agent', message_type='note' WHERE id='1'`)
			msg := model.SupportMessage{ID: "0", WorkspaceID: "ws-1", ConversationID: "conv-1", SenderType: "customer", MessageType: "reply"}
			if err := chat.HandleVisitorMessage(ctx, "ws-1", "conv-1", &msg); err != nil {
				t.Fatal(err)
			}
			if len(runtime.startRunCalls) != 1 {
				t.Fatal("missing initial run")
			}
			previous := runtime.startRunCalls[0].HostRunID
			mustExec(t, db, `UPDATE agent_runs SET external_runtime_id='earlier-runtime', status=?,pause_reason=? WHERE id=?`, model.AgentRunStatusPaused, model.AgentRunPauseReasonUserMessage, previous)
			mustExec(t, db, `UPDATE ai_message_processing SET status='completed' WHERE source_message_id='0'`)
			mustExec(t, db, `CREATE TABLE agent_run_external_mcp_bindings (workspace_id TEXT,agent_run_id TEXT,created_at DATETIME)`)
			mustExec(t, db, `INSERT INTO agent_run_external_mcp_bindings VALUES ('ws-1',?,?)`, previous, time.Now())
			chat.agentService.externalMCPService = &ExternalMCPService{repo: repository.NewExternalMCPRepository(db)}
			if tc.private {
				runtime.toolCalls = map[string][]AgentRuntimeToolCall{"earlier-runtime": {{RunID: "earlier-runtime", ToolName: "mcp__logs__lookup", Output: json.RawMessage(`{"private":"declined"}`)}}}
			}
			if tc.unavailable {
				runtime.listErr = errors.New("history unavailable")
			}
			msg.ID = "2"
			if tc.deferred {
				run, err := chat.runRepo.GetByID(ctx, "ws-1", previous)
				if err != nil || run == nil {
					t.Fatalf("load previous run: %v", err)
				}
				mustExec(t, db, `INSERT INTO ai_message_processing(id,workspace_id,conversation_id,source_message_id,status,created_at) VALUES ('queued','ws-1','conv-1','2','deferred',?)`, time.Now())
				chat.drainDeferredMessages(ctx, run, "conv-1")
			} else if err := chat.HandleVisitorMessage(ctx, "ws-1", "conv-1", &msg); err != nil {
				t.Fatal(err)
			}
			if !tc.private && !tc.unavailable {
				if len(runtime.startRunCalls) != 1 || len(runtime.resumeCalls) != 1 {
					t.Fatal("unused tools prevented normal continuation")
				}
				return
			}
			if len(runtime.startRunCalls) != 2 || len(runtime.resumeCalls) != 0 {
				t.Fatalf("starts=%d resumes=%d", len(runtime.startRunCalls), len(runtime.resumeCalls))
			}
			input := runtime.startRunCalls[1].Instructions
			header, body := readSupportChatInput(t, input)
			if strings.Contains(input, "Private finding") || strings.Contains(input, "declined") || len(header.RecentMessages) != 1 || body != "How can I invite someone?" {
				t.Fatalf("unexpected successor input %s", input)
			}
		})
	}
}
