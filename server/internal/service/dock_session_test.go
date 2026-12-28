package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
	"gorm.io/gorm"
)

func createSessionReadTables(t *testing.T, db *gorm.DB) {
	t.Helper()
	if err := db.AutoMigrate(&model.DockSessionRead{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`CREATE TABLE agent_run_messages (id TEXT PRIMARY KEY, workspace_id TEXT,run_id TEXT,dock_chat_id TEXT,role TEXT,message_type TEXT,dock_chat_sequence INTEGER,created_at DATETIME, content TEXT,tool_invocations BLOB,delivery_status TEXT)`).Error; err != nil {
		t.Fatal(err)
	}
}

func TestDockSessionChatSeenIsPerViewerAndAnswer(t *testing.T) {
	db := newTestDB(t)
	createSessionReadTables(t, db)
	ctx := context.Background()
	exec := func(query string, args ...any) {
		t.Helper()
		if err := db.Exec(query, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE TABLE agent_runs (id TEXT PRIMARY KEY,workspace_id TEXT,status TEXT,pause_reason TEXT,created_at DATETIME)`)
	exec(`CREATE TABLE dock_chats (id TEXT PRIMARY KEY,workspace_id TEXT,user_id TEXT,visibility TEXT,active_run_id TEXT,archived_at DATETIME)`)
	exec(`INSERT INTO agent_runs VALUES ('run','ws-1','paused',?,CURRENT_TIMESTAMP)`, model.AgentRunPauseReasonUserMessage)
	exec(`INSERT INTO dock_chats VALUES ('chat','ws-1','user-1','workspace','run',NULL)`)
	svc := &DockChatService{chatRepo: repository.NewDockChatRepository(db), runRepo: repository.NewAgentRunRepository(db), authz: authorization.NewAuthzService(db, dockChatMemberRepo{}, dockChatModuleRepo{})}
	insert := func(id, role, typ string, seq int, at time.Time, tools []byte) {
		t.Helper()
		exec(`INSERT INTO agent_run_messages VALUES (?,'ws-1','run','chat',?,?,?,?,'body',?,'sent')`, id, role, typ, seq, at, tools)
	}
	check := func(viewer, id string, unseen, blocked bool) {
		t.Helper()
		runID := "run"
		chats := []model.DockChat{{ID: "chat", ActiveRunID: &runID}}
		if err := svc.hydrateDockRoster(ctx, "ws-1", viewer, chats); err != nil {
			t.Fatal(err)
		}
		result := chats[0].Result
		if id == "" && result == nil {
			return
		}
		if result == nil || result.ID != id || result.Unseen != unseen || result.Blocked != blocked {
			t.Fatalf("%s wanted %q unseen=%v blocked=%v got %+v", viewer, id, unseen, blocked, result)
		}
	}
	now := time.Now().UTC()
	insert("old", "assistant", "assistant_final", 1, now.Add(-time.Hour), nil)
	check("user-1", "old", false, false)
	check("user-2", "old", false, false)
	future := now.Add(time.Hour)
	insert("first", "assistant", "assistant_final", 2, future, nil)
	check("user-1", "first", true, false)
	for range 2 {
		if err := svc.MarkSessionSeen(ctx, "ws-1", "user-2", "chat", "chat", "first"); err != nil {
			t.Fatal(err)
		}
	}
	check("user-1", "first", true, false)
	check("user-2", "first", false, false)
	insert("prompt", "user", "message", 3, future, nil)
	insert("progress", "assistant", "assistant_progress", 4, future, nil)
	check("user-2", "", false, false)
	insert("second", "assistant", "assistant_final", 5, future, nil)
	if err := svc.MarkSessionSeen(ctx, "ws-1", "user-2", "chat", "chat", "first"); !errors.Is(err, ErrDockResultChanged) {
		t.Fatalf("stale ack: %v", err)
	}
	check("user-2", "second", true, false)
	if err := svc.MarkSessionSeen(ctx, "ws-1", "user-2", "chat", "chat", "second"); err != nil {
		t.Fatal(err)
	}
	if err := svc.runRepo.MarkDockResultSeen(ctx, model.DockSessionRead{WorkspaceID: "ws-1", UserID: "user-2", Scope: "run", Sequence: 2, Through: future}); err != nil {
		t.Fatal(err)
	}
	check("user-2", "second", false, false)
	exec(`UPDATE dock_chats SET visibility='private'`)
	for _, scope := range [][2]string{{"ws-1", "user-2"}, {"ws-2", "user-1"}} {
		if err := svc.MarkSessionSeen(ctx, scope[0], scope[1], "chat", "chat", "second"); !errors.Is(err, ErrDockChatNotFound) {
			t.Fatalf("scope bypass: %v", err)
		}
	}
	insert("tool", "assistant", "message", 6, future, []byte(`[{"tool_name":"mcp__helpin__finish_turn","status":"completed","input":{"outcome":"blocked"}}]`))
	insert("blocked", "assistant", "assistant_final", 7, future, nil)
	check("user-1", "blocked", false, true)
	insert("retry", "user", "message", 8, future, nil)
	insert("last", "assistant", "assistant_final", 9, future, nil)
	check("user-1", "last", true, false)
	insert("failed", "assistant", "assistant_final", 10, future, nil)
	exec(`UPDATE agent_run_messages SET delivery_status='failed' WHERE id='failed'`)
	check("user-1", "last", true, false)
	detail, err := svc.GetChat(ctx, "ws-1", "user-1", "chat")
	if err != nil || detail.Chat.Result == nil || detail.Chat.Result.ID != "last" || !detail.Chat.Result.Unseen {
		t.Fatalf("direct link did not return the unread answer: %+v %v", detail, err)
	}
	exec(`UPDATE agent_runs SET status='failed'`)
	check("user-1", "", false, false)
}

func TestDockSessionStandaloneRequiresCompletedOwnedRun(t *testing.T) {
	agent, db := setupAgentRunActivityTest(t)
	if err := db.AutoMigrate(&model.DockSessionRead{}); err != nil {
		t.Fatal(err)
	}
	svc := &DockChatService{agentService: agent, runRepo: agent.runRepo}
	ctx := context.Background()
	owner := "me"
	completed := time.Now().UTC().Add(time.Hour)
	run := model.AgentRun{ID: "run", WorkspaceID: "ws", AgentID: "agent", TriggeredByUserID: &owner, Status: model.AgentRunStatusCompleted, CompletedAt: &completed, Input: []byte(`{}`), OutputSummary: []byte(`{}`)}
	if err := agent.runRepo.Create(ctx, &run); err != nil {
		t.Fatal(err)
	}
	check := func(unseen bool) string {
		t.Helper()
		list, err := agent.summarizeDockRuns(ctx, "ws", owner, []model.AgentRun{run})
		if err != nil {
			t.Fatal(err)
		}
		result := list.Runs[0].Result
		if result == nil || result.Unseen != unseen {
			t.Fatalf("result=%+v want unseen=%v", result, unseen)
		}
		return result.ID
	}
	id := check(true)
	if err := svc.MarkSessionSeen(ctx, "ws", "other", "run", run.ID, id); !errors.Is(err, ErrDockRunNotFound) {
		t.Fatalf("scope bypass: %v", err)
	}
	if err := svc.MarkSessionSeen(ctx, "ws", owner, "run", run.ID, id); err != nil {
		t.Fatal(err)
	}
	check(false)
	run.Status = model.AgentRunStatusFailed
	if standaloneResult(&run) != nil {
		t.Fatal("failed run presented as done")
	}
}
