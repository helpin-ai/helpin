package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

func TestSlackPendingApprovalShowsActionAndReply(t *testing.T) {
	run := &model.AgentRun{PauseReason: model.AgentRunPauseReasonHumanApproval}
	interaction := &model.AgentRunInteraction{Title: stringPointer("Approve tool call"), RequestPayload: json.RawMessage(`{"tool_name":"publish_document","input":{"document_id":"doc-1","secret":"never show raw tool arguments"}}`)}
	text := slackPendingRequestText(run, interaction)
	for _, want := range []string{"Publish document", "helpin://documents/doc-1", "configured audience", "approve", "Slack thread"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in %s", want, text)
		}
	}
	if strings.Contains(text, "Open the agent run") || strings.Contains(text, "secret") {
		t.Fatalf("unexpected redirect or raw input: %s", text)
	}
	interaction.Summary = stringPointer(strings.Repeat("summary ", 1000))
	interaction.RequestPayload = json.RawMessage(`{}`)
	if text = slackPendingRequestText(run, interaction); !strings.Contains(text, "Reply “approve”") || len([]rune(text)) > 3800 {
		t.Fatal("long summary hid approval instructions")
	}
}

func TestSlackPendingQuestionShowsChoices(t *testing.T) {
	interaction := &model.AgentRunInteraction{RequestPayload: json.RawMessage(`{"questions":[{"question":"Which article should I update?","options":[{"label":"Getting started"},{"label":"Troubleshooting"}]}]}`)}
	text := slackPendingRequestText(&model.AgentRun{PauseReason: model.AgentRunPauseReasonHumanInput}, interaction)
	for _, want := range []string{"Which article", "Getting started", "Troubleshooting", "Reply with your answer"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q", want)
		}
	}
}

func TestSlackApprovalRepliesUseExplicitIntent(t *testing.T) {
	for _, tc := range []struct{ content, want string }{
		{"approve", model.AgentRunResumeIntentApprove}, {"Approved!", model.AgentRunResumeIntentApprove},
		{"approve <page_context>thread data</page_context>", model.AgentRunResumeIntentApprove},
		{"do not approve", model.AgentRunResumeIntentRequestChanges}, {"don't approve", model.AgentRunResumeIntentRequestChanges},
		{"approve after I review", model.AgentRunResumeIntentRequestChanges}, {"is this approved?", model.AgentRunResumeIntentRequestChanges},
		{"change the title before approval", model.AgentRunResumeIntentRequestChanges},
		{"<page_context>approve</page_context>", model.AgentRunResumeIntentRequestChanges},
	} {
		t.Run(tc.content, func(t *testing.T) {
			if got := slackApprovalReplyIntent(tc.content); got != tc.want {
				t.Fatalf("intent=%q, want %q", got, tc.want)
			}
		})
	}
}

func TestSlackApprovalReplyResumesRuntimeAsLinkedMember(t *testing.T) {
	for _, tc := range []struct{ content, intent string }{{"approve", model.AgentRunResumeIntentApprove}, {"do not approve", model.AgentRunResumeIntentRequestChanges}} {
		t.Run(tc.content, func(t *testing.T) {
			db := newInteractiveApprovalTestDB(t)
			mustExec(t, db, "ALTER TABLE agent_run_messages ADD COLUMN client_message_id TEXT")
			mustExec(t, db, "ALTER TABLE agent_run_messages ADD COLUMN dock_chat_id TEXT")
			mustExec(t, db, "ALTER TABLE agent_run_messages ADD COLUMN dock_chat_sequence INTEGER")
			mustExec(t, db, "ALTER TABLE agent_run_messages ADD COLUMN delivery_status TEXT NOT NULL DEFAULT 'sent'")
			messages := repository.NewAgentRunMessageRepository(db)
			runs := repository.NewAgentRunRepository(db)
			seedAgentRuntimeSignalAgent(t, db, time.Now().UTC())
			run := seedAgentRuntimeSignalRun(t, runs, model.AgentRunStatusPaused, model.AgentRunPauseReasonHumanApproval, "pending", time.Now().UTC())
			client := &fakeAgentRuntimeSignalClient{}
			service := &DockChatService{agentService: &AgentService{agentRepo: repository.NewAgentRepository(db), runRepo: runs, runMessageRepo: messages, agentRuntimeClient: client}}
			chat := &model.DockChat{WorkspaceID: "ws-1", UserID: "user-1", SlackThread: true}
			message, err := service.sendDockRunMessage(context.Background(), chat, run, "user-1", tc.content, "slack-reply")
			if err != nil {
				t.Fatal(err)
			}
			if message == nil || len(client.resumeCalls) != 1 {
				t.Fatal("reply did not resume exactly once")
			}
			req := client.resumeCalls[0].req
			if req.Intent != tc.intent || req.ExternalActorID != "user-1" || req.Content != tc.content {
				t.Fatalf("incorrect resume: %+v", req)
			}
		})
	}
}

func TestPendingSlackRequestIsBoundToCurrentMembersTurn(t *testing.T) {
	db := newInteractiveApprovalTestDB(t)
	for _, statement := range []string{
		"ALTER TABLE agent_run_messages ADD COLUMN dock_chat_id TEXT",
		"ALTER TABLE agent_run_messages ADD COLUMN delivery_status TEXT NOT NULL DEFAULT 'sent'",
		"CREATE TABLE dock_chats(id TEXT PRIMARY KEY, workspace_id TEXT, user_id TEXT, slack_thread BOOLEAN, active_run_id TEXT, visibility TEXT)",
	} {
		mustExec(t, db, statement)
	}
	runs := repository.NewAgentRunRepository(db)
	run := seedAgentRuntimeSignalRun(t, runs, model.AgentRunStatusPaused, model.AgentRunPauseReasonHumanApproval, "pending", time.Now().UTC())
	input := model.AgentRunInputPayload{AllowedTools: []string{"publish_document"}, Trigger: &model.AgentRunTriggerContext{ActorID: stringPointer("user-1"), TriggerType: dockChatTriggerType, Context: json.RawMessage(`{"dock_chat_id":"chat","slack_thread":true}`)}}
	mustExec(t, db, "UPDATE agent_runs SET target_type='workspace',target_id='ws-1',dock_chat_id='chat',input=? WHERE id=?", mustJSON(input), run.ID)
	mustExec(t, db, "INSERT INTO dock_chats VALUES ('chat','ws-1','user-1',true,?,'private')", run.ID)
	mustExec(t, db, "INSERT INTO agent_run_messages(id,workspace_id,run_id,dock_chat_id,role,actor_user_id,content,message_type,sequence_no) VALUES ('turn','ws-1',?,'chat','user','user-1','Publish the article','prompt',1)", run.ID)
	mustExec(t, db, `INSERT INTO agent_run_interactions(id,workspace_id,run_id,runtime_kind,interaction_kind,status,request_schema_version,request_payload) VALUES ('pending','ws-1',?,'native_sdk','approval_request','pending','helpin.v1',CAST('{"title":"Publish article","summary":"Publish the selected article"}' AS BLOB))`, run.ID)
	service := &DockChatService{chatRepo: repository.NewDockChatRepository(db), runRepo: runs, runMessageRepo: repository.NewAgentRunMessageRepository(db), agentService: &AgentService{runRepo: runs, interactionRepo: repository.NewAgentRunInteractionRepository(db)}}
	text, err := service.PendingSlackRequest(context.Background(), "ws-1", "user-1", "chat", "turn")
	if err != nil || !strings.Contains(text, "Publish article") || !strings.Contains(text, "Reply “approve”") {
		t.Fatalf("pending request: %q, %v", text, err)
	}
	for _, tc := range []struct{ workspace, user, chat, turn string }{
		{"ws-1", "another-user", "chat", "turn"}, {"another-workspace", "user-1", "chat", "turn"}, {"ws-1", "user-1", "chat", "another-turn"},
	} {
		if _, err := service.PendingSlackRequest(context.Background(), tc.workspace, tc.user, tc.chat, tc.turn); err == nil {
			t.Fatalf("foreign request exposed: %+v", tc)
		}
	}
	mustExec(t, db, "INSERT INTO agent_run_messages(id,workspace_id,run_id,dock_chat_id,role,actor_user_id,content,message_type,sequence_no) VALUES ('new-turn','ws-1',?,'chat','user','user-1','Do not publish','prompt',2)", run.ID)
	if _, err := service.PendingSlackRequest(context.Background(), "ws-1", "user-1", "chat", "turn"); !errors.Is(err, errSlackAgentSuperseded) {
		t.Fatalf("old turn displayed a newer approval: %v", err)
	}
}
