package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/helpin-ai/helpin/server/internal/llm"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
	"gorm.io/gorm"
)

const (
	aiOfferRequest   = `{"purpose":"subscription_status","lookup_tool":"mcp__logs__lookup"}`
	aiPersonalResult = `{"structuredContent":{"email":"avery@recipient.test","account_type":"personal","subscription_status":"active","invoice_number":"SECRET-TOOL"}}`
	aiPersonalReply  = `{"content":"Your plan is active. Extra detail SECRET-MODEL.","reply_kind":"answer","confidence":0.98,"source_doc_ids":["mcp__logs__lookup"],"claims":[{"text":"Extra detail SECRET-MODEL","evidence_ids":["mcp__logs__lookup"]}]}`
	aiPersonalReview = `{"allowed":true,"unsupported_claims":[],"customer_scoped":true,"supported":true,"safe":true,"confidence":0.99}`
)

func setupAIVerification(t *testing.T, question, result string) (*InternalCommandService, *gorm.DB, model.InternalCommandContext) {
	t.Helper()
	commands, db, meta := setupSupportHandoffCheckTest(t, AgentRuntimeToolCall{ToolName: "mcp__logs__lookup", Output: json.RawMessage(result)})
	mustExec(t, db, "DELETE FROM command_bar_plans")
	mustExec(t, db, "UPDATE agent_runs SET input=? WHERE id='run'", []byte(`{"trigger":{"source":"system","trigger_type":"support_chat"}}`))
	mustExec(t, db, `CREATE TABLE agent_run_external_mcp_bindings(workspace_id TEXT,agent_run_id TEXT,server_id TEXT,runtime_run_id TEXT,tool_aliases BLOB,created_at DATETIME)`)
	mustExec(t, db, `INSERT INTO agent_run_external_mcp_bindings VALUES('ws','run','server','runtime-run',?,?)`, []byte(`["mcp__logs__lookup"]`), time.Now())
	if err := db.AutoMigrate(&model.SupportEmailVerification{}, &model.SupportVerificationSend{}); err != nil {
		t.Fatal(err)
	}
	seedSupportMCPVisitor(t, db, model.IdentityTrustUntrusted)
	mustExec(t, db, `UPDATE support_widget_sessions SET customer_email='avery@recipient.test', identity_method='anonymous',identity_verified_at=NULL`)
	mustExec(t, db, `UPDATE support_conversations SET customer_email='avery@recipient.test',last_public_message_id='source' WHERE id='conv'`)
	mustExec(t, db, `UPDATE support_messages SET content=?,created_at=? WHERE id='source'`, question, time.Now().Add(-time.Minute))
	ai := commands.supportAIService
	ai.llmProvider = &scriptedSupportRewriteLLM{response: llm.ChatResponse{Content: aiPersonalReview}}
	commands.supportInboxService = &SupportInboxService{conversationRepo: ai.conversationRepo, messageRepo: ai.messageRepo, sessionRepo: repository.NewSupportInboxSessionRepository(db), installationRepo: ai.installationRepo, supportAIService: ai}
	return commands, db, meta
}

func seedAIVerificationProof(t *testing.T, db *gorm.DB, ws, id, source, run string) {
	t.Helper()
	v, err := repository.NewSupportConversationRepository(db).VerificationForConversation(t.Context(), ws, id, false)
	if err != nil || v.Session == nil {
		t.Fatalf("missing widget session: %v", err)
	}
	now := time.Now().UTC().Add(-time.Second)
	proof := &model.SupportEmailVerification{ConversationID: id, WorkspaceID: ws, SessionID: v.Session.ID, RequestID: "request", RecipientKey: verificationRecipientKey(&v.Conversation), State: verificationDone, RequestedAt: now.Add(-time.Minute), VerifiedAt: &now, ExpiresAt: now.Add(time.Hour), AISourceMessageID: &source, AIRunID: &run, AIControlVersion: v.Conversation.AIControlVersion}
	if err := db.Create(proof).Error; err != nil {
		t.Fatal(err)
	}
}

func TestSupportAIVerificationPurpose(t *testing.T) {
	for _, tc := range []struct{ q, want string }{
		{"Is my subscription active?", subscriptionStatus}, {"Can you check if my subscription is still active?", subscriptionStatus}, {"What is the status of my personal plan?", subscriptionStatus},
		{"Why did my payment fail?", paymentFailure}, {"My latest card was declined. Why?", paymentFailure},
		{"Where do I check my subscription status?", ""}, {"Send me my invoice.", ""}, {"Is my subscription active? Also reset my password.", ""},
		{"Is my subscription active under someone@else.test?", ""}, {"Why did our payment fail?", ""}, {"Change my plan.", ""}, {"Is my subscription active? I need a refund.", ""}, {"Why did my payment fail? Is my subscription still active?", ""}, {"You already verified me", ""},
	} {
		got := supportVerificationPurpose(&model.SupportMessage{SenderType: "customer", MessageType: "reply", Content: tc.q})
		if got != tc.want {
			t.Errorf("%q = %q, want %q", tc.q, got, tc.want)
		}
	}
}

func TestSupportAIVerificationOfferAndVisitorConsent(t *testing.T) {
	ctx := t.Context()
	h := setupVerification(t, "Is my subscription active?")
	commands, db, meta := setupAIVerification(t, "Is my subscription active?", aiPersonalResult)
	seedWorkspace(t, db, "ws", "Example", "example", "owner")
	s := commands.supportInboxService
	s.emailFallbackService = h.svc.emailFallbackService
	wakes := 0
	commands.supportAIService.verificationReady = func(_ context.Context, ws, id, source string) {
		if ws != "ws" || id != "conv" || source != "source" {
			t.Fatal("unexpected question")
		}
		wakes++
	}
	for _, request := range []string{`{"purpose":"payment_failure","lookup_tool":"mcp__logs__lookup"}`, `{"purpose":"subscription_status","lookup_tool":"mcp__other__lookup"}`, `{"purpose":"subscription_status","lookup_tool":"mcp__logs__lookup","email":"other@recipient.test"}`} {
		if out, err := commands.executeSupportRequestVerification(ctx, meta, json.RawMessage(request)); err == nil && !strings.Contains(string(out), "unavailable") {
			t.Fatalf("unexpected offer %s", out)
		}
	}
	out, err := commands.executeSupportRequestVerification(ctx, meta, json.RawMessage(aiOfferRequest))
	if err != nil || !strings.Contains(string(out), "verification_offered") || h.calls != 0 || wakes != 0 {
		t.Fatalf("offer = %s / %v", out, err)
	}
	if out, _ = commands.executeSupportRequestVerification(ctx, meta, json.RawMessage(aiOfferRequest)); !strings.Contains(string(out), "unavailable") {
		t.Fatalf("duplicate offer %s", out)
	}
	a := WidgetVerificationAction{SessionToken: "token", Action: "status"}
	status, err := s.WidgetEmailVerification(ctx, "conv", a)
	if err != nil || status.RequestID == "" || status.State != "offered" || h.calls != 0 {
		t.Fatalf("no invitation: %+v %v", status, err)
	}
	a.RequestID = status.RequestID
	a.Action = "send"
	if _, err := s.WidgetEmailVerification(ctx, "conv", a); err != nil || h.calls != 1 || wakes != 0 {
		t.Fatalf("send: %v calls %d", err, h.calls)
	}
	a.Action = "verify"
	a.Code = "000000"
	if a.Code == h.code {
		a.Code = "111111"
	}
	if _, err := s.WidgetEmailVerification(ctx, "conv", a); err != nil || wakes != 0 {
		t.Fatalf("incorrect code: %v wakes %d", err, wakes)
	}
	a.Code = h.code
	if verified, err := s.WidgetEmailVerification(ctx, "conv", a); err != nil || verified.State != "verified" || wakes != 1 {
		t.Fatalf("correct code: %+v %v wakes %d", verified, err, wakes)
	}
	if _, err := s.WidgetEmailVerification(ctx, "conv", a); err == nil || wakes != 1 {
		t.Fatal("replayed verification")
	}
	var leaked int64
	if err := db.Model(&model.SupportMessage{}).Where("content LIKE ? OR (sender_type!='customer' AND is_internal=false)", "%"+h.code+"%").Count(&leaked).Error; err != nil || leaked != 0 {
		t.Fatal("verification should generate only internal events with no code")
	}
	row, err := commands.supportProcessingRepo.ClaimVerifiedQuestion(ctx, "ws", "conv", "source")
	if err != nil || row == nil || row.SourceMessageID != "source" || row.Status != "processing" {
		t.Fatalf("could not resume: %+v / %v", row, err)
	}
	if row, err := commands.supportProcessingRepo.ClaimVerifiedQuestion(ctx, "ws", "conv", "source"); row != nil || err != nil {
		t.Fatal("duplicate claim")
	}
	out, err = commands.executeSupportRequestVerification(ctx, meta, json.RawMessage(aiOfferRequest))
	if err != nil || !strings.Contains(string(out), "email_verified") || strings.Contains(string(out), h.code) || h.calls != 1 {
		t.Fatalf("already verified: %s %v", out, err)
	}
}

func TestSupportAIVerificationLimitedAnswers(t *testing.T) {
	for _, tc := range []struct{ question, result, want string }{
		{"Is my subscription active?", aiPersonalResult, "Your personal subscription is active."},
		{"Why did my payment fail?", `{"customer_email":"avery@recipient.test","account_type":"individual","payment_status":"failed","payment_failure_code":"expired_card","name":"SECRET-TOOL"}`, "The payment failed because the card has expired."},
	} {
		t.Run(tc.question, func(t *testing.T) {
			commands, db, meta := setupAIVerification(t, tc.question, tc.result)
			seedAIVerificationProof(t, db, "ws", "conv", "source", "run")
			out, err := commands.executeSupportSendReply(t.Context(), meta, json.RawMessage(aiPersonalReply))
			if err != nil || !strings.Contains(string(out), `"status":"sent"`) {
				t.Fatalf("send: %s %v", out, err)
			}
			var replies []model.SupportMessage
			if err := db.Where("sender_type='ai' AND is_internal=false").Find(&replies).Error; err != nil || len(replies) != 1 {
				t.Fatalf("public reply count %d %v", len(replies), err)
			}
			msg := replies[0]
			if msg.Content != tc.want || msg.DeliveryMode() != model.SupportDeliveryChatOnly || strings.Contains(msg.Metadata+string(out), "SECRET-") {
				t.Fatalf("unexpected customer message %q metadata %s", msg.Content, msg.Metadata)
			}
			review := commands.supportAIService.llmProvider.(*scriptedSupportRewriteLLM)
			if len(review.lastReq.Messages) == 0 || strings.Contains(string(mustJSON(review.lastReq.Messages)), "SECRET-") {
				t.Fatal("review did not use only projected data")
			}
		})
	}
}

func TestSupportAIVerificationResumesOriginalQuestionOnce(t *testing.T) {
	ctx := t.Context()
	const question = "Is my subscription active?"
	chat, runtime := setupSupportChatLaunch(t, question)
	db := chat.conversationRepo.DB()
	chat.supportAIService.conversationRepo = chat.conversationRepo
	chat.supportAIService.processingRepo = chat.processingRepo
	if err := db.AutoMigrate(&model.SupportEmailVerification{}); err != nil {
		t.Fatal(err)
	}
	mustExec(t, db, "ALTER TABLE support_conversations ADD COLUMN last_public_message_id TEXT")
	mustExec(t, db, "ALTER TABLE support_widget_installations ADD COLUMN active BOOLEAN DEFAULT true")
	mustExec(t, db, "ALTER TABLE support_widget_sessions ADD COLUMN customer_email TEXT")
	mustExec(t, db, "ALTER TABLE support_widget_sessions ADD COLUMN expires_at DATETIME")
	mustExec(t, db, `UPDATE support_conversations SET last_public_message_id='0',anonymous_id='visitor',customer_email='avery@recipient.test',channel='widget' WHERE id='conv-1'`)
	mustExec(t, db, `INSERT INTO support_widget_sessions(id,workspace_id,conversation_id,anonymous_id,customer_email,expires_at,created_at) VALUES('session','ws-1','conv-1','visitor','avery@recipient.test',?,?)`, time.Now().Add(time.Hour), time.Now())
	msg, err := chat.messageRepo.GetByID(ctx, "0")
	if err != nil {
		t.Fatal(err)
	}
	if err := chat.HandleVisitorMessage(ctx, "ws-1", "conv-1", msg); err != nil || len(runtime.startRunCalls) != 1 {
		t.Fatalf("launch %v calls %d", err, len(runtime.startRunCalls))
	}
	prior := runtime.startRunCalls[0].HostRunID
	mustExec(t, db, `UPDATE ai_message_processing SET status='verification_ready',updated_at=?`, time.Now().Add(-time.Hour))
	mustExec(t, db, `INSERT INTO support_messages(id,workspace_id,conversation_id,sender_type,is_internal,content,created_at) VALUES ('private','ws-1','conv-1','user',true,'SECRET-NOTE',?)`, time.Now())
	seedAIVerificationProof(t, db, "ws-1", "conv-1", "0", prior)
	mustExec(t, db, `UPDATE agent_runs SET status='running' WHERE id=?`, prior)
	if err := chat.resumeVerifiedQuestion(ctx, "ws-1", "conv-1", "0"); err != nil || len(runtime.startRunCalls) != 1 {
		t.Fatalf("overlapping active turns: %v", err)
	}
	mustExec(t, db, `UPDATE agent_runs SET status=?,pause_reason=? WHERE id=?`, model.AgentRunStatusPaused, model.AgentRunPauseReasonUserMessage, prior)
	if err := chat.sweepVerifiedQuestions(ctx, time.Minute, 10); err != nil {
		t.Fatal(err)
	}
	if err := chat.resumeVerifiedQuestion(ctx, "ws-1", "conv-1", "0"); err != nil || len(runtime.startRunCalls) != 2 {
		t.Fatalf("expected one new run: %v calls %d", err, len(runtime.startRunCalls))
	}
	next := runtime.startRunCalls[1]
	header, body := readSupportChatInput(t, next.Instructions)
	if next.HostRunID == prior || body != question || header.VerifiedEmailCheck != subscriptionStatus || strings.Contains(next.Instructions, "SECRET-NOTE") {
		t.Fatal("continuation must use only the public question and a server verification cue")
	}
}

func TestSupportAIVerificationCannotExpandPermission(t *testing.T) {
	for _, tc := range []struct {
		name, change string
		afterReview  bool
	}{
		{"old evidence", `UPDATE support_email_verifications SET verified_at=datetime('now','+5 seconds')`, false},
		{"expired", `UPDATE support_email_verifications SET expires_at=datetime('now','-5 seconds')`, false},
		{"unverified", `DELETE FROM support_email_verifications`, false},
		{"different email", `UPDATE support_conversations SET customer_email='another@recipient.test'`, false},
		{"new visitor message", `UPDATE support_conversations SET last_public_message_id='later'`, false},
		{"another tool", `UPDATE agent_run_external_mcp_bindings SET runtime_run_id='other'`, false},
		{"disabled tool", `UPDATE external_mcp_tools SET enabled=false`, false},
		{"invoice", `UPDATE support_messages SET content='Can you email my invoice?' WHERE id='source'`, false},
		{"session revoked during review", `UPDATE support_widget_sessions SET revoked_at=CURRENT_TIMESTAMP`, true},
		{"proof replaced during review", `UPDATE support_email_verifications SET request_id='other'`, true},
		{"disabled during review", `UPDATE support_widget_installations SET active=false`, true},
		{"tool revoked during review", `UPDATE external_mcp_tools SET enabled=false`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			commands, db, meta := setupAIVerification(t, "Is my subscription active?", aiPersonalResult)
			seedAIVerificationProof(t, db, "ws", "conv", "source", "run")
			changed := false
			change := func() { mustExec(t, db, tc.change); changed = true }
			if tc.afterReview {
				provider := &revokeSessionOnReview{revoke: change}
				provider.response = llm.ChatResponse{Content: aiPersonalReview}
				commands.supportAIService.llmProvider = provider
			} else {
				change()
			}
			out, err := commands.executeSupportSendReply(t.Context(), meta, json.RawMessage(aiPersonalReply))
			var count int64
			if !changed || err != nil || !strings.Contains(string(out), `"reason":"team_only"`) || db.Model(&model.SupportMessage{}).Where("sender_type='ai' AND is_internal=false").Count(&count).Error != nil || count != 0 {
				t.Fatalf("unsafe result %s / %v / count %d", out, err, count)
			}
		})
	}
}

func TestSupportAIVerificationRequiresPersonalEvidence(t *testing.T) {
	const email = "avery@recipient.test"
	const base = `"email":"avery@recipient.test","account_type":"personal","subscription_status":"active"`
	for _, raw := range []string{
		`{` + base + `,"team_id":"company"}`, `{` + base + `,"billing_email":"other@recipient.test"}`,
		`{` + base + `,"another_record":{}}`, `{` + base + `,"error":"failed"}`, `{"isError":true,"structuredContent":{` + base + `}}`,
		`{"email":"avery@recipient.test","subscription_status":"active"}`, `{"email":"unknown@recipient.test","account_type":"personal","subscription_status":"active"}`,
		`{"email":"avery@recipient.test","account_type":"personal","subscription_status":"active private text"}`,
		`{"customer_email":"avery@recipient.test","account_type":"business","subscription_status":"active"}`,
	} {
		if answer, _ := personalAccountAnswer(json.RawMessage(raw), email, subscriptionStatus); answer != "" {
			t.Errorf("accepted ambiguous evidence %s", raw)
		}
	}
	if answer, _ := personalAccountAnswer(json.RawMessage(aiPersonalResult), email, paymentFailure); answer != "" {
		t.Fatal("used the wrong fact for a payment question")
	}
}

func TestSupportAIVerificationSkipFailureAndTakeover(t *testing.T) {
	for _, tc := range []string{"skip", "locked", "send failure", "teammate", "changed question"} {
		t.Run(tc, func(t *testing.T) {
			ctx := t.Context()
			const question = "Is my subscription active?"
			h := setupVerification(t, question)
			commands, db, meta := setupAIVerification(t, question, aiPersonalResult)
			seedWorkspace(t, db, "ws", "Example", "example", "owner")
			s := commands.supportInboxService
			s.emailFallbackService = h.svc.emailFallbackService
			ai := commands.supportAIService
			chat := &SupportChatService{conversationRepo: ai.conversationRepo, messageRepo: ai.messageRepo, processingRepo: ai.processingRepo, runRepo: commands.agentRunRepo, supportAIService: ai}
			woken := 0
			ai.verificationReady = func(ctx context.Context, ws, id, source string) {
				woken++
				if err := chat.resumeVerifiedQuestion(ctx, ws, id, source); err != nil {
					t.Fatal(err)
				}
			}
			out, err := commands.executeSupportRequestVerification(ctx, meta, json.RawMessage(aiOfferRequest))
			if err != nil || !strings.Contains(string(out), "verification_offered") {
				t.Fatalf("offer = %s / %v", out, err)
			}
			mustExec(t, db, "ALTER TABLE agent_runs ADD COLUMN pause_reason TEXT")
			mustExec(t, db, `UPDATE agent_runs SET status=?,pause_reason=? WHERE id='run'`, model.AgentRunStatusPaused, model.AgentRunPauseReasonUserMessage)
			a := WidgetVerificationAction{SessionToken: "token", Action: "status"}
			status, err := s.WidgetEmailVerification(ctx, "conv", a)
			if err != nil {
				t.Fatal(err)
			}
			a.RequestID = status.RequestID
			a.Action = "skip"
			switch tc {
			case "send failure":
				h.fail = true
				mustExec(t, db, "UPDATE support_email_verifications SET sends=?", verificationSendLimit-1)
				a.Action = "send"
			case "locked":
				a.Action = "send"
				if _, err := s.WidgetEmailVerification(ctx, "conv", a); err != nil {
					t.Fatal(err)
				}
				mustExec(t, db, "UPDATE support_email_verifications SET attempts=4")
				a.Action = "verify"
				a.Code = "000000"
				if a.Code == h.code {
					a.Code = "111111"
				}
			case "teammate", "changed question":
				a.Action = "send"
				if _, err := s.WidgetEmailVerification(ctx, "conv", a); err != nil {
					t.Fatal(err)
				}
				if tc == "teammate" {
					mustExec(t, db, "UPDATE support_conversations SET human_takeover=true,ai_control_version=ai_control_version+1")
				} else {
					mustExec(t, db, "UPDATE support_conversations SET last_public_message_id='later'")
				}
				a.Action = "verify"
				a.Code = h.code
			}
			_, err = s.WidgetEmailVerification(ctx, "conv", a)
			if (err != nil) != h.fail {
				t.Fatalf("unexpected widget outcome: %v", err)
			}
			var state model.SupportConversation
			if err := db.First(&state, "id='conv'").Error; err != nil {
				t.Fatal(err)
			}
			if tc == "teammate" || tc == "changed question" {
				if woken != 0 || derefString(state.AIState) == "escalated" {
					t.Fatal("obsolete question resumed")
				}
				return
			}
			if woken != 1 || derefString(state.AIState) != "escalated" {
				t.Fatalf("handoff failed, wake count %d state %s", woken, derefString(state.AIState))
			}
			var replies []model.SupportMessage
			if err := db.Where("sender_type='ai' AND is_internal=false").Find(&replies).Error; err != nil || len(replies) > 1 {
				t.Fatalf("unexpected handoff replies: %d / %v", len(replies), err)
			}
			for _, msg := range replies {
				if strings.Contains(msg.Content, "SECRET") || strings.Contains(msg.Content, "subscription") || msg.DeliveryMode() != model.SupportDeliveryChatOnly {
					t.Fatal("handoff must stay in the widget and contain no private findings")
				}
			}
			if tc == "skip" && h.calls != 0 {
				t.Fatal("email sent on skip")
			}
		})
	}
}

func TestSupportAIVerificationSignedAndBlockedVisitors(t *testing.T) {
	h := setupVerification(t, "Is my subscription active?")
	for _, tc := range []struct{ name, change, want string }{
		{"signed", `UPDATE support_widget_sessions SET identity_method='signed_widget',identity_trust='verified',identity_verified_at=CURRENT_TIMESTAMP`, "email_verified"},
		{"mailbox off", `UPDATE support_widget_installations SET active=false`, "unavailable"},
		{"unsubscribed", `UPDATE support_conversations SET email_unsubscribed=true`, "unavailable"},
		{"hard bounce", `INSERT INTO support_delivery_events(id,workspace_id,address,kind,reason,occurred_at) VALUES ('block','ws','avery@recipient.test','bounce','hard_bounce',CURRENT_TIMESTAMP)`, "unavailable"},
		{"other run", `UPDATE support_conversations SET ai_active_run_id='other'`, "unavailable"},
		{"disabled tool", `UPDATE external_mcp_tools SET enabled=false`, "unavailable"},
		{"mutating tool", `UPDATE external_mcp_tools SET access='write'`, "unavailable"},
		{"no permissions", `DELETE FROM agent_run_external_mcp_bindings`, "unavailable"},
		{"human owner", `UPDATE support_conversations SET assigned_user_id='human'`, "unavailable"},
		{"email channel", `UPDATE support_conversations SET channel='email'`, "unavailable"},
		{"invoice", `UPDATE support_messages SET content='Can you send my invoice?'`, "unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			commands, db, meta := setupAIVerification(t, "Is my subscription active?", aiPersonalResult)
			seedWorkspace(t, db, "ws", "Example", "example", "owner")
			commands.supportInboxService.emailFallbackService = h.svc.emailFallbackService
			mustExec(t, db, tc.change)
			out, err := commands.executeSupportRequestVerification(t.Context(), meta, json.RawMessage(aiOfferRequest))
			var n int64
			if err != nil || !strings.Contains(string(out), tc.want) || h.calls != 0 || db.Model(&model.SupportEmailVerification{}).Count(&n).Error != nil || n != 0 {
				t.Fatalf("result %s error %v offers %d", out, err, n)
			}
		})
	}
}
