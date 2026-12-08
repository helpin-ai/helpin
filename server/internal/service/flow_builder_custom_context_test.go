package service

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
	"gorm.io/gorm"
)

func newCustomFlowFixture(t *testing.T) (*gorm.DB, *InternalCommandService, model.InternalCommandContext) {
	t.Helper()
	db, tools, _ := newFlowBuilderToolFixture(t)
	for _, sql := range []string{
		`INSERT INTO dock_chats VALUES('chat','ws','owner','Flow','private','{}','run',NULL,CURRENT_TIMESTAMP)`,
		`ALTER TABLE agents ADD COLUMN allowed_targets BLOB`, `ALTER TABLE agents ADD COLUMN active_version_id TEXT`,
		`ALTER TABLE agents ADD COLUMN team_id TEXT`, `ALTER TABLE agents ADD COLUMN preset_key TEXT`,
		`ALTER TABLE agents ADD COLUMN preset_version_key TEXT`,
		`CREATE TABLE agent_team_access(agent_id TEXT, team_id TEXT, created_at DATETIME)`,
		`CREATE TABLE agent_versions(id TEXT,workspace_id TEXT,agent_id TEXT,version_key TEXT,allowed_targets BLOB,deleted_at DATETIME)`,
		`INSERT INTO agents(id,workspace_id,name,is_system,allowed_targets) VALUES('reviewer','ws','Code Reviewer',true,CAST('["repository","workspace"]' AS BLOB))`,
		`INSERT INTO git_repositories(id,workspace_id,integration_id,full_name,permissions) VALUES('repo','ws','git','example/web-app',CAST('{}' AS BLOB))`,
	} {
		if err := db.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	return db, tools, model.InternalCommandContext{WorkspaceID: "ws", ActorID: "owner", RunID: "run"}
}

func addFlowFixtureRepositories(t *testing.T, db *gorm.DB) {
	t.Helper()
	if err := db.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<3000)
		INSERT INTO git_repositories(id,workspace_id,integration_id,full_name,permissions)
		SELECT 'noise-'||i,'ws','git',printf('example/unrelated-%04d',i),CAST('{}' AS BLOB) FROM n`).Error; err != nil {
		t.Fatal(err)
	}
}

func TestCustomFlowContextStaysBoundedAndDisambiguates(t *testing.T) {
	db, svc, meta := newCustomFlowFixture(t)
	ctx := context.Background()
	contextTool := func(input string) json.RawMessage {
		t.Helper()
		r, err := svc.executeFlowBuilderContext(ctx, meta, json.RawMessage(input))
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	small := contextTool("{}")
	addFlowFixtureRepositories(t, db)
	if big := contextTool("{}"); !bytes.Equal(small, big) || len(big) > 4096 {
		t.Fatalf("first response grew or exceeded 4KiB: %d / %d", len(small), len(big))
	}
	t.Logf("initial context with 1 or 3001 repositories: %d bytes", len(small))
	if err := db.Exec(`INSERT INTO git_repositories(id,workspace_id,integration_id,full_name) VALUES('repo2','ws','git','other/web-app'),('foreign','outside','git','private/web-app')`).Error; err != nil {
		t.Fatal(err)
	}
	raw := contextTool(`{"lookups":[{"kind":"repositories","query":"WEB-APP"},{"kind":"agents","query":"code reviewer","target_type":"repository"}]}`)
	var response struct{ Lookups []customFlowPage }
	if err := json.Unmarshal(raw, &response); err != nil || len(response.Lookups) != 2 {
		t.Fatalf("lookups: %s", raw)
	}
	repos, agents := response.Lookups[0].Choices, response.Lookups[1].Choices
	if len(repos) != 2 || repos[0].Name != "example/web-app" || repos[1].Name != "other/web-app" || len(agents) != 1 || agents[0].ID != "reviewer" {
		t.Fatalf("incorrect choices: %s", raw)
	}
	raw = contextTool(`{"lookups":[{"kind":"repositories","query":"unrelated","offset":16},{"kind":"repositories","query":"%"},{"kind":"agents","query":"code reviewer","target_type":"crm_deal"}]}`)
	if err := json.Unmarshal(raw, &response); err != nil {
		t.Fatal(err)
	}
	if len(response.Lookups[0].Choices) != 16 || response.Lookups[0].Next != 32 || response.Lookups[0].Choices[0].Name != "example/unrelated-0017" || len(response.Lookups[1].Choices) != 0 || len(response.Lookups[2].Choices) != 0 {
		t.Fatalf("pagination or filters: %s", raw)
	}
	if err := db.Exec(`UPDATE dock_chats SET flow_builder='{"draft":{"name":"Old draft","action_type":"start_agent_run","action_config":{"agent_id":"reviewer"}},"labels":{"reviewer":"Code Reviewer","irrelevant":"Unrelated team label"}}' WHERE id='chat'`).Error; err != nil {
		t.Fatal(err)
	}
	edited := string(contextTool("{}"))
	if !strings.Contains(edited, "Code Reviewer") || strings.Contains(edited, "Unrelated team label") {
		t.Fatalf("incorrect edit labels: %s", edited)
	}
	if _, err := svc.executeFlowBuilderContext(ctx, meta, json.RawMessage(`{"lookups":[{"kind":"states"}]}`)); err == nil {
		t.Fatal("unscoped state search succeeded")
	}
}

func TestCustomFlowSetupAndPreview(t *testing.T) {
	for _, tc := range []struct {
		name, partial, complete string
		expected                []string
	}{
		{"pull request", `{"name":"Review PRs","trigger_type":"github.pull_request_opened","trigger_config":{"repo_full_name":"missing"},"action_type":"start_agent_run","action_config":{"agent_id":"missing","target_type":"repository","target_id":"missing"}}`,
			`{"name":"Review PRs","trigger_type":"github.pull_request_opened","trigger_config":{"repo_full_name":"example/web-app"},"action_type":"start_agent_run","action_config":{"agent_id":"reviewer","target_type":"repository","target_id":"repo"}}`, []string{"trigger_config.repo_full_name", "action_config.agent_id", "action_config.target_id"}},
		{"Monday schedule", `{"name":"Monday review","trigger_type":"cron","trigger_config":{"schedule":"30 3 * * 1"},"action_type":"start_agent_run"}`,
			`{"name":"Monday review","trigger_type":"cron","trigger_config":{"schedule":"30 3 * * 1"},"action_type":"start_agent_run","action_config":{"agent_id":"reviewer","target_type":"workspace","target_id":"ws"}}`, []string{"action_config.agent_id", "action_config.target_type"}},
		{"workflow state", `{"name":"Advance approved work","trigger_type":"agent_run.approved","action_type":"move_to_state"}`,
			`{"name":"Advance approved work","trigger_type":"agent_run.approved","workflow_id":"workflow","trigger_config":{"state_id":"from"},"action_type":"move_to_state","action_config":{"target_state_id":"to"}}`, []string{"workflow_id"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, svc, meta := newCustomFlowFixture(t)
			ctx := context.Background()
			addFlowFixtureRepositories(t, db)
			check := func(draft string) flowFieldIssues {
				t.Helper()
				resp, err := svc.executeFlowBuilderContext(ctx, meta, json.RawMessage(`{"draft":`+draft+`}`))
				if err != nil {
					t.Fatal(err)
				}
				var result struct{ Issues flowFieldIssues }
				if err = json.Unmarshal(resp, &result); err != nil || result.Issues == nil {
					t.Fatalf("invalid check: %s", resp)
				}
				return result.Issues
			}
			issues := check(tc.partial)
			if len(issues) != len(tc.expected) {
				t.Fatalf("unexpected issues: %v", issues)
			}
			for _, field := range tc.expected {
				if !slices.ContainsFunc(issues, func(i flowFieldIssue) bool { return i.Field == field }) {
					t.Fatalf("%s absent from %v", field, issues)
				}
			}
			_, err := svc.executePreviewFlow(ctx, meta, json.RawMessage(tc.partial))
			if err == nil || err.Error() != issues.err().Error() {
				t.Fatalf("setup and preview disagree: %v vs %v", issues, err)
			}
			if tc.name == "workflow state" {
				next := check(`{"name":"Advance approved work","workflow_id":"workflow","trigger_type":"agent_run.approved","action_type":"move_to_state"}`)
				if len(next) != 2 || next[0].Field != "trigger_config" || next[1].Field != "action_config.target_state_id" {
					t.Fatalf("expected both workflow state choices: %v", next)
				}
				r, err := svc.executeFlowBuilderContext(ctx, meta, json.RawMessage(`{"lookups":[{"kind":"states","workflow_id":"workflow","query":"Done"}]}`))
				if err != nil || !strings.Contains(string(r), `"id":"to"`) {
					t.Fatalf("state lookup: %s (%v)", r, err)
				}
			}
			if issues := check(tc.complete); len(issues) > 0 {
				t.Fatal(issues)
			}
			chat, err := svc.dockChatRepo.GetByID(ctx, "ws", "chat")
			if err != nil || chat.FlowBuilder.Draft != nil || chat.FlowBuilder.Revision != "" {
				t.Fatalf("setup or failed preview mutated conversation: %v", err)
			}
			receipt, err := svc.executePreviewFlow(ctx, meta, json.RawMessage(tc.complete))
			if err != nil {
				t.Fatal(err)
			}
			var review struct {
				Approval struct{ Action struct{ Revision string } }
			}
			if err := json.Unmarshal(receipt, &review); err != nil || review.Approval.Action.Revision == "" {
				t.Fatalf("invalid receipt %s", receipt)
			}
			if tc.name == "Monday schedule" && (!strings.Contains(string(receipt), "Asia/Kolkata") || !strings.Contains(string(receipt), "T09:00:00+05:30")) {
				t.Fatalf("incorrect local time: %s", receipt)
			}
		})
	}
}

func TestCustomFlowAgentChoicesHonorTeamsAndVersionTargets(t *testing.T) {
	db, svc, _ := newCustomFlowFixture(t)
	for _, sql := range []string{
		`UPDATE agents SET team_id='blocked' WHERE id='reviewer'`,
		`INSERT INTO agents(id,workspace_id,name,is_system,team_id,active_version_id,allowed_targets) VALUES('granted','ws','Shared',false,'blocked','active',CAST('["task"]' AS BLOB)),('denied','ws','Other',false,'mine',NULL,CAST('["repository"]' AS BLOB))`,
		`INSERT INTO agent_versions VALUES('active','ws','granted','v2',CAST('["repository"]' AS BLOB),NULL)`,
		`INSERT INTO agent_team_access VALUES('granted','mine',NULL),('denied','blocked',NULL)`,
	} {
		if err := db.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	actor := &authorization.Actor{TeamMemberships: []authorization.TeamRole{{TeamID: "mine"}}}
	page, err := svc.flowBuilderChat.customFlowChoices(context.Background(), "ws", actor, repository.FlowBuilderLookup{Kind: "agents", TargetType: "repository"})
	if err != nil || len(page.Choices) != 1 || page.Choices[0].ID != "granted" {
		t.Fatalf("wrong visible agents: %+v, %v", page, err)
	}
}
