//go:build integration

package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

func TestImprovementCompletedTaskPostgres(t *testing.T) {
	db, ws, a, _ := rebuildFixture(t)
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if err := db.Exec(sql, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	at := time.Now().UTC().Truncate(time.Second).Add(-4 * time.Hour)
	other, convo := uuid.NewString(), uuid.NewString()
	seedCoverageRunWorkspace(t, db, other)
	seedCoverageRunConversation(t, db, ws, convo, 1, at)
	addTask := func(workspace, title string, completed bool, when time.Time, num int) string {
		t.Helper()
		task, workflow, state := uuid.NewString(), uuid.NewString(), uuid.NewString()
		exec("INSERT INTO pm_workflows (id,workspace_id,name) VALUES (?,?,'Incidents')", workflow, workspace)
		exec("INSERT INTO pm_workflow_states (id,workflow_id,name,state_type) VALUES (?,?,'In review','started')", state, workflow)
		exec(`INSERT INTO pm_tasks(id,workspace_id,display_id,name,workflow_id,workflow_state_id,completed,completed_at) VALUES (?,?,?,?,?,?,?,?)`,
			task, workspace, num, title, workflow, state, completed, when)
		return task
	}
	const taskName = "Internal only EXP_904"
	link := func(workspace, task string, reverse bool) {
		t.Helper()
		left, right, from, to := "support_conversation", "task", convo, task
		if reverse {
			left, right, from, to = right, left, to, from
		}
		exec(`INSERT INTO crm_associations(workspace_id,from_object_type,from_object_id,to_object_type,to_object_id) VALUES (?,?,?,?,?)`,
			workspace, left, from, right, to)
	}
	for i, task := range []string{
		addTask(ws, taskName, false, at.Add(time.Hour), 1),
		addTask(ws, taskName, true, at.Add(-time.Hour), 2),
		addTask(other, taskName, true, at.Add(time.Hour), 1),
		addTask(ws, "Internal only EXP_905", true, at.Add(time.Hour), 3),
	} {
		link(ws, task, i%2 == 0)
	}
	fake := &fakeCoverageEnrichmentLLM{resp: `{"conversation_type":"support_query","has_gap":true,"gap_kind":"action","gap_category":"bug","customer_need":"Export a report","ai_failure":"Export failed","canonical_title":"Export error EXP_904","human_resolution":"Repair shipped","recommended_fixes":[{"type":"improve_workflow","priority":"primary","rationale":"Restore exports","suggested_change":"Repair EXP_904"}],"confidence":0.95}`}
	a.llmProvider = fake
	input := CoverageConversationAnalysisInput{WorkspaceID: ws, ConversationID: convo, HasHumanReply: true, Messages: []CoverageConversationMessage{
		{SenderType: "customer", Content: "Unable to export with EXP_904", CreatedAt: at},
		{SenderType: "user", Content: "We have deployed a fix. Please try again.", CreatedAt: at.Add(2 * time.Hour)},
	}}
	check := func(wantRelated, wantGap bool) {
		t.Helper()
		result, raw, err := a.AnalyzeConversation(ctx, input)
		if err != nil {
			t.Fatal(err)
		}
		var saved CoverageConversationAnalysisResult
		var sent CoverageConversationAnalysisInput
		request := fake.request.Messages[0].Content
		if json.Unmarshal([]byte(request), &sent) != nil || sent.RelatedTaskCompleted != wantRelated ||
			json.Unmarshal(raw, &saved) != nil || saved.HasGap != wantGap || result.HasGap != wantGap {
			t.Fatalf("related=%v gap=%v saved=%v, expected %v %v", sent.RelatedTaskCompleted, result.HasGap, saved.HasGap, wantRelated, wantGap)
		}
		if strings.Contains(request, "Internal only") || strings.Contains(string(raw), "Internal only") {
			t.Fatal("private task details escaped local comparison")
		}
	}
	check(false, true)
	matched := addTask(ws, taskName, true, at.Add(time.Hour), 4)
	link(other, matched, false)
	check(false, true)
	link(ws, matched, true)
	check(true, false)
	input.Messages[1].Content = "We are investigating"
	check(true, true)
	input.Messages[1].Content = "We have deployed a fix."
	input.Messages = append(input.Messages, CoverageConversationMessage{SenderType: "customer", CreatedAt: at.Add(3 * time.Hour), Content: "EXP_904 is still happening"})
	check(false, true)
	input.Messages = input.Messages[:2]
	exec("DELETE FROM crm_associations WHERE workspace_id=? AND from_object_id=?", ws, matched)
	exec("UPDATE support_conversations SET linked_task_id=? WHERE workspace_id=? AND id=?", matched, ws, convo)
	check(true, false)
	link(ws, matched, false)
	titles, err := a.coverageRepo.CompletedCoverageTaskNames(ctx, ws, convo, at)
	if err != nil || len(titles) != 2 {
		t.Fatalf("scope or deduplication failed, got %d titles, err %v", len(titles), err)
	}
	exec("UPDATE pm_tasks SET completed=false WHERE workspace_id=? AND id=?", ws, matched)
	check(false, true)
}

func TestImprovementRebuildQueuePriorityPostgres(t *testing.T) {
	db, ws, a, provider := rebuildFixture(t)
	ctx := context.Background()
	repo := a.coverageRepo
	now := time.Now().UTC().Truncate(time.Second)
	// Separate inboxes force a meaningful sort between independent groups.
	var conversations []string
	for i, kind := range []string{"actionable", "manual", "one-off", "old error"} {
		id := uuid.NewString()
		conversations = append(conversations, id)
		at := now.Add(-time.Duration([]int{5, 2, 7, 24 * 45}[i]) * time.Hour)
		seedCoverageRunConversation(t, db, ws, id, i+1, at)
		if err := db.Exec("UPDATE support_conversations SET mailbox_id=gen_random_uuid() WHERE id=?", id).Error; err != nil {
			t.Fatal(err)
		}
		if provider.responses == nil {
			provider.responses = make(map[string]string)
		}
		if i >= 2 {
			provider.responses[id] = strings.Replace(coverageTestGapJSON, `"gap_category":"knowledge"`, `"gap_category":"incorrect_knowledge"`, 1)
			continue
		}
		if err := db.Exec("UPDATE support_messages SET sender_type='ai' WHERE conversation_id=? AND sender_type='agent'", id).Error; err != nil {
			t.Fatal(err)
		}
		text := "Open Settings, select the billing tab and choose Change address."
		if kind == "manual" {
			text = "I approved a special exception."
			if err := db.Exec("UPDATE support_messages SET content=? WHERE conversation_id=? AND sender_type='customer'", "Can I speak to a human?", id).Error; err != nil {
				t.Fatal(err)
			}
		}
		reply := uuid.NewString()
		if err := db.Exec(`INSERT INTO support_messages (id,workspace_id,conversation_id,sender_type,message_type,content,created_at)
			VALUES (?,?,?,'user','reply',?,?)`, reply, ws, id, text, at).Error; err != nil {
			t.Fatal(err)
		}
		// Even an overeager response must not promote the requested human.
		provider.responses[id] = strings.Replace(coverageTestGapJSON, "{", `{"avoidable_reply_id":"`+reply+`",`, 1)
	}
	run, err := repo.StartImprovementRebuild(ctx, ws, uuid.NewString())
	if err != nil {
		t.Fatal(err)
	}
	page := completeTestRebuild(t, a, run)
	if page.Total != 4 || page.Outdated {
		t.Fatalf("expected four items %+v", page.Run)
	}
	if err := repo.PublishImprovementRebuild(ctx, ws, run.ID, run.Generation, false); err != nil {
		t.Fatal(err)
	}
	actor := authorization.Actor{WorkspaceID: ws, Role: model.RoleOwner, UserID: uuid.NewString(), WorkspaceMemberID: uuid.NewString()}
	check := func(order ...int) {
		t.Helper()
		results, err := repo.ImprovementList(ctx, actor, model.ImprovementFilter{View: "needs_action", Page: 1}, repository.ImprovementMatches{})
		if err != nil || len(results.Items) != 4 {
			t.Fatalf("unexpected results %+v %v", results, err)
		}
		for index, source := range order {
			var conversation string
			item := results.Items[index]
			if err := db.Raw("SELECT conversation_id FROM support_gap_evidence WHERE workspace_id=? AND gap_id=?", ws, item.ID).Scan(&conversation).Error; err != nil {
				t.Fatal(err)
			}
			if conversation != conversations[source] || (item.HumanAfterAI30d > 0) != (source < 2) {
				t.Fatalf("wrong priority at %d, wanted source %d (got %q), observed %d", index, source, conversation, item.HumanAfterAI30d)
			}
		}
	}
	check(0, 2, 1, 3)
	// The problem was recent but the preventable intervention was historical.
	if err := db.Exec(`UPDATE support_coverage_conversation_analyses
		SET materialization_metadata=jsonb_set(materialization_metadata,'{avoidable_reply_at}',to_jsonb(?::text))
		WHERE workspace_id=? AND conversation_id=?`, now.AddDate(0, 0, -31).Format(time.RFC3339), ws, conversations[0]).Error; err != nil {
		t.Fatal(err)
	}
	check(2, 1, 0, 3)
}
