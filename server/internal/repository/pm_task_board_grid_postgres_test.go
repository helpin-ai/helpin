//go:build integration

package repository

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"
)

// TestBoardGridPostgres runs every board grid layout on migrated PostgreSQL, which rejects
// SQL that SQLite accepts (the member column page shipped such a query). It reuses the
// migrated-database fixture from the contact privacy tests.
func TestBoardGridPostgres(t *testing.T) {
	db := contactPrivacyDB(t)
	ctx := context.Background()
	workspace := uuid.NewString()
	seedContactPrivacyWorkspace(t, db, workspace)

	user, member, workflow := uuid.NewString(), uuid.NewString(), uuid.NewString()
	todo, doing := uuid.NewString(), uuid.NewString()
	privacyExec(t, db, `INSERT INTO users (id,email,full_name,password_hash) VALUES (?,?,'Grid user','test-only')`, user, user+"@example.invalid")
	privacyExec(t, db, `INSERT INTO workspace_members (id,workspace_id,user_id,email,display_name) VALUES (?,?,?,?,'Grid user')`, member, workspace, user, user+"@example.invalid")
	privacyExec(t, db, `INSERT INTO pm_workflows (id,workspace_id,name) VALUES (?,?,'Grid')`, workflow, workspace)
	privacyExec(t, db, `INSERT INTO pm_workflow_states (id,workflow_id,name,state_type,position) VALUES (?,?,'To do','unstarted',0),(?,?,'Doing','started',1)`, todo, workflow, doing, workflow)
	tasks := []struct{ state, owner string }{{doing, user}, {doing, user}, {todo, ""}}
	for i, task := range tasks {
		id := uuid.NewString()
		privacyExec(t, db, `INSERT INTO pm_tasks (id,workspace_id,display_id,name,workflow_id,workflow_state_id,position,estimate) VALUES (?,?,?,?,?,?,?,2)`,
			id, workspace, i+1, fmt.Sprintf("task %d", i+1), workflow, task.state, i)
		if task.owner != "" {
			privacyExec(t, db, `INSERT INTO pm_task_owners (task_id,user_id,created_at) VALUES (?,?,now())`, id, task.owner)
		}
	}

	repo := NewPMTaskRepository(db)
	for _, columns := range []string{BoardGridColumnsState, BoardGridColumnsStateType} {
		for groupBy := range _boardGridGroupExprs {
			q := BoardGridQuery{WorkspaceID: workspace, WorkflowID: workflow, Columns: columns, GroupBy: groupBy}
			if _, err := repo.ListBoardGrid(ctx, q, 1); err != nil {
				t.Fatalf("ListBoardGrid %s by %s: %v", columns, groupBy, err)
			}
		}
	}

	q := BoardGridQuery{WorkspaceID: workspace, WorkflowID: workflow, Columns: BoardGridColumnsStateType, GroupBy: BoardGridGroupOwner}
	cells, err := repo.ListBoardGrid(ctx, q, 1)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, cell := range cells {
		got[cell.Group+"|"+cell.Column] = fmt.Sprintf("%d/%d/%v", len(cell.Tasks), cell.TaskCount, cell.HasMore)
	}
	if want := map[string]string{member + "|started": "1/2/true", "|unstarted": "1/1/false"}; fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("cells = %v, want %v", got, want)
	}

	page, total, err := repo.ListBoardGridCell(ctx, q, member, "started", 1, 10)
	if err != nil {
		t.Fatal(err)
	}
	if total != 2 || len(page) != 1 || page[0].Name != "task 2" {
		t.Fatalf("cell page = %d of %d (%+v), want task 2 of 2", len(page), total, taskIDsFromBoardTasks(page))
	}
}
