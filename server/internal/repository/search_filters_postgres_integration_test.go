//go:build integration

package repository

import (
	"context"
	"os"
	"sort"
	"testing"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/helpin-ai/helpin/server/internal/model"
)

type searchFiltersFixture struct {
	db          *gorm.DB
	workspaceID string
	teamA       string
	teamB       string
	memberA     string
	tasks       map[string]string // name -> id
}

// setupSearchFiltersPostgres seeds one workspace with tasks across states,
// teams and owners. Matching uses Postgres-only functions, so it needs a
// migrated disposable database.
func setupSearchFiltersPostgres(t *testing.T) searchFiltersFixture {
	t.Helper()
	dsn := os.Getenv("SUPPORT_OPS_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set SUPPORT_OPS_TEST_DATABASE_URL to a migrated disposable PostgreSQL database")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	f := searchFiltersFixture{db: db, workspaceID: uuid.NewString(), teamA: uuid.NewString(), teamB: uuid.NewString(), memberA: uuid.NewString(), tasks: map[string]string{}}
	exec := func(stmt string, args ...any) {
		t.Helper()
		if err := db.Exec(stmt, args...).Error; err != nil {
			t.Fatalf("exec %q: %v", stmt, err)
		}
	}
	workflowID := uuid.NewString()
	states := map[string]string{"backlog": uuid.NewString(), "started": uuid.NewString(), "done": uuid.NewString()}
	userA, userB, memberB := uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec(`INSERT INTO pm_workflows (id, workspace_id, name) VALUES (?, ?, 'Flow')`, workflowID, f.workspaceID)
	for stateType, id := range states {
		exec(`INSERT INTO pm_workflow_states (id, workflow_id, name, state_type) VALUES (?, ?, ?, ?)`, id, workflowID, stateType, stateType)
	}
	exec(`INSERT INTO workspace_members (id, workspace_id, user_id, email, display_name) VALUES (?, ?, ?, 'ana@example.com', 'Ana'), (?, ?, ?, 'billing-bot@example.com', 'Billing Bot')`,
		f.memberA, f.workspaceID, userA, memberB, f.workspaceID, userB)
	exec(`INSERT INTO pm_epics (id, workspace_id, name) VALUES (?, ?, 'Billing revamp')`, uuid.NewString(), f.workspaceID)

	type task struct {
		name     string
		state    string
		team     *string
		owner    string
		archived bool
	}
	for i, tk := range []task{
		{name: "Log in flow broken", state: "started", team: &f.teamA, owner: userA},
		{name: "Fix billing", state: "done", team: &f.teamB, owner: userB},
		{name: "Billing export", state: "backlog", team: &f.teamA},
		{name: "Old billing task", state: "started", team: &f.teamA, archived: true},
		{name: "Login page", state: "started"},
	} {
		id := uuid.NewString()
		f.tasks[tk.name] = id
		exec(`INSERT INTO pm_tasks (id, workspace_id, display_id, name, workflow_id, workflow_state_id, team_id, archived) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			id, f.workspaceID, i+1, tk.name, workflowID, states[tk.state], tk.team, tk.archived)
		if tk.owner != "" {
			exec(`INSERT INTO pm_task_owners (task_id, user_id) VALUES (?, ?)`, id, tk.owner)
		}
	}
	t.Cleanup(func() {
		ids := make([]string, 0, len(f.tasks))
		for _, id := range f.tasks {
			ids = append(ids, id)
		}
		db.Exec(`DELETE FROM pm_task_owners WHERE task_id IN ?`, ids)
		db.Exec(`DELETE FROM pm_tasks WHERE workspace_id = ?`, f.workspaceID)
		db.Exec(`DELETE FROM pm_epics WHERE workspace_id = ?`, f.workspaceID)
		db.Exec(`DELETE FROM workspace_members WHERE workspace_id = ?`, f.workspaceID)
		db.Exec(`DELETE FROM pm_workflow_states WHERE workflow_id = ?`, workflowID)
		db.Exec(`DELETE FROM pm_workflows WHERE id = ?`, workflowID)
	})
	return f
}

func (f searchFiltersFixture) names(t *testing.T, tasks []model.BoardTask) []string {
	t.Helper()
	byID := map[string]string{}
	for name, id := range f.tasks {
		byID[id] = name
	}
	names := make([]string, 0, len(tasks))
	for _, task := range tasks {
		names = append(names, byID[task.ID])
	}
	sort.Strings(names)
	return names
}

func TestTaskListFiltersPostgres(t *testing.T) {
	f := setupSearchFiltersPostgres(t)
	repo := NewPMTaskRepository(f.db)
	str := func(v string) *string { return &v }
	archived := false

	tests := []struct {
		name    string
		filters model.PMTaskFilters
		want    []string
	}{
		{name: "several state types", filters: model.PMTaskFilters{StateType: str("started,done"), Archived: &archived}, want: []string{"Fix billing", "Log in flow broken", "Login page"}},
		{name: "unassigned", filters: model.PMTaskFilters{OwnerMemberIDs: []string{TaskOwnerUnassigned}, Archived: &archived}, want: []string{"Billing export", "Login page"}},
		{name: "teammate or unassigned", filters: model.PMTaskFilters{OwnerMemberIDs: []string{f.memberA, TaskOwnerUnassigned}, Archived: &archived}, want: []string{"Billing export", "Log in flow broken", "Login page"}},
		{name: "words ignore punctuation", filters: model.PMTaskFilters{Search: str("LOG-IN")}, want: []string{"Log in flow broken"}},
		{name: "words with a filter", filters: model.PMTaskFilters{Search: str("billing"), StateType: str("done")}, want: []string{"Fix billing"}},
		{name: "symbols only fall back to plain matching", filters: model.PMTaskFilters{Search: str("--")}, want: []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tasks, total, err := repo.List(context.Background(), f.workspaceID, tt.filters, model.PMPagination{Page: 1, PerPage: 50})
			if err != nil {
				t.Fatalf("List: %v", err)
			}
			got := f.names(t, tasks)
			if len(got) != len(tt.want) || int(total) != len(tt.want) {
				t.Fatalf("tasks = %v (total %d), want %v", got, total, tt.want)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Fatalf("tasks = %v, want %v", got, tt.want)
				}
			}
		})
	}
}

func TestSearchCountMatchesPostgres(t *testing.T) {
	f := setupSearchFiltersPostgres(t)
	repo := NewSearchRepository(f.db)
	ctx := context.Background()
	types := []string{"task", "epic", "sprint", "workspace_member"}

	tests := []struct {
		name      string
		query     string
		displayID int
		teams     []string
		want      map[string]int
	}{
		{name: "every type, archived left out", query: "billing", want: map[string]int{"task": 2, "epic": 1, "sprint": 0, "workspace_member": 1}},
		{name: "team tasks limited to the member's teams", query: "billing", teams: []string{f.teamA}, want: map[string]int{"task": 1, "epic": 1, "sprint": 0, "workspace_member": 1}},
		{name: "no teams keeps tasks without a team", query: "login", teams: []string{}, want: map[string]int{"task": 1, "epic": 0, "sprint": 0, "workspace_member": 0}},
		{name: "exact task key", query: "ZZ-5", displayID: 5, want: map[string]int{"task": 1, "epic": 0, "sprint": 0, "workspace_member": 0}},
		{name: "symbols only", query: "--", want: map[string]int{"task": 0, "epic": 0, "sprint": 0, "workspace_member": 0}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := repo.CountMatches(ctx, f.workspaceID, tt.query, tt.displayID, types, tt.teams)
			if err != nil {
				t.Fatalf("CountMatches: %v", err)
			}
			for entityType, want := range tt.want {
				if got[entityType] != want {
					t.Fatalf("counts = %v, want %v", got, tt.want)
				}
			}
		})
	}

	// Counts agree with what search returns.
	resp, err := repo.SearchLimit(ctx, f.workspaceID, "billing", 0, 50)
	if err != nil {
		t.Fatalf("SearchLimit: %v", err)
	}
	counts, err := repo.CountMatches(ctx, f.workspaceID, "billing", 0, types, nil)
	if err != nil {
		t.Fatalf("CountMatches: %v", err)
	}
	if len(resp.Tasks) != counts["task"] || len(resp.Epics) != counts["epic"] || len(resp.Members) != counts["workspace_member"] {
		t.Fatalf("search returned %d tasks, %d epics, %d members; counts %v", len(resp.Tasks), len(resp.Epics), len(resp.Members), counts)
	}
}
