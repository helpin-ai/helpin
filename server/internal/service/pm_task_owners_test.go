package service

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

func formerOwnerFixture(t *testing.T) (taskTestEnv, *WorkspaceService) {
	t.Helper()
	env := newTaskTestEnv(t)
	ws := NewWorkspaceService(repository.NewWorkspaceRepository(env.db), nil, nil)
	ws.SetTaskService(env.svc)
	for _, name := range []string{"Former", "New", "Other"} {
		email := name + "@example.com"
		seedUser(t, env.db, "user-"+name, email, name, "hash")
		seedWorkspaceMember(t, env.db, "member-"+name, env.wsID, "user-"+name, email, name, model.RoleMember)
	}
	return env, ws
}

func (env taskTestEnv) ownerTask(t *testing.T, name string, owners ...string) string {
	t.Helper()
	task, err := env.svc.Create(context.Background(), model.CreateTaskRequest{
		WorkspaceID: env.wsID, Name: name, WorkflowID: env.wfID, WorkflowStateID: env.stTodo, TeamID: &env.teamID, OwnerMemberIDs: owners,
	}, env.userID)
	if err != nil {
		t.Fatal(err)
	}
	return task.Task.ID
}

func (env taskTestEnv) checkOwners(t *testing.T, id string, want ...string) {
	t.Helper()
	got, err := env.svc.GetByID(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	owners := slices.Clone(got.Task.OwnerMemberIDs)
	slices.Sort(owners)
	slices.Sort(want)
	if !slices.Equal(owners, want) {
		t.Fatalf("owners of %s: got %v, want %v", id, owners, want)
	}
}

func TestPMTaskFormerOwnerRetainedAndRemovable(t *testing.T) {
	ctx := context.Background()
	env, ws := formerOwnerFixture(t)
	id := env.ownerTask(t, "Task", "member-Former", "member-Other")
	if err := ws.RemoveMember(ctx, env.wsID, env.userID, "member-Former"); err != nil {
		t.Fatal(err)
	}
	env.checkOwners(t, id, "member-Former", "member-Other")
	history, err := ws.ListDeactivatedMembers(ctx, env.wsID)
	if err != nil || len(history) != 1 || history[0].DisplayName != "Former" || history[0].Email != "" || history[0].Role != "" {
		t.Fatalf("history: %+v %v", history, err)
	}
	active, err := ws.ListAssignableMembers(ctx, env.wsID)
	if err != nil {
		t.Fatal(err)
	}
	for _, member := range active {
		if member.ID == "member-Former" {
			t.Fatal("deactivated owner in assignment directory")
		}
	}
	if err := env.svc.taskRepo.RemoveFollower(ctx, id, "user-Former"); err != nil {
		t.Fatal(err)
	}
	var initial, retained model.PMTaskOwner
	if err := env.db.First(&initial, "task_id = ? AND user_id = ?", id, "user-Former").Error; err != nil {
		t.Fatal(err)
	}
	_, err = env.svc.Update(ctx, id, model.UpdateTaskRequest{OwnerMemberIDs: []string{"member-Former", "member-New", "member-Other"}, OwnerIDs: []string{"user-Former"}}, env.userID)
	if err != nil {
		t.Fatal(err)
	}
	env.checkOwners(t, id, "member-Former", "member-New", "member-Other")
	if err := env.db.First(&retained, "task_id = ? AND user_id = ?", id, "user-Former").Error; err != nil || !retained.CreatedAt.Equal(initial.CreatedAt) {
		t.Fatalf("assignment replaced: %v", err)
	}
	var followers []string
	if err := env.db.Model(&model.PMTaskFollower{}).Where("task_id = ?", id).Pluck("user_id", &followers).Error; err != nil || slices.Contains(followers, "user-Former") || !slices.Contains(followers, "user-New") {
		t.Fatalf("followers: %v, %v", followers, err)
	}
	duplicate, err := env.svc.Duplicate(ctx, id, env.userID)
	if err != nil {
		t.Fatal(err)
	}
	env.checkOwners(t, duplicate.Task.ID, "member-New", "member-Other")
	_, err = env.svc.Update(ctx, id, model.UpdateTaskRequest{OwnerMemberIDs: []string{"member-New"}}, env.userID)
	if err != nil {
		t.Fatal(err)
	}
	env.checkOwners(t, id, "member-New")
	for _, request := range []model.UpdateTaskRequest{
		{OwnerMemberIDs: []string{"member-Former"}}, {OwnerIDs: []string{"user-Former"}}, {OwnerMemberIDs: []string{"member-missing"}},
	} {
		if _, err = env.svc.Update(ctx, id, request, env.userID); err == nil {
			t.Fatalf("accepted invalid owner %+v", request)
		}
	}
	if err = env.svc.AddOwner(ctx, id, "user-Former", env.userID); err == nil {
		t.Fatal("direct add accepted former owner")
	}
	if _, err = env.svc.Create(ctx, model.CreateTaskRequest{WorkspaceID: env.wsID, Name: "Invalid", WorkflowID: env.wfID, WorkflowStateID: env.stTodo, TeamID: &env.teamID, OwnerMemberIDs: []string{"member-Former"}}, env.userID); err == nil {
		t.Fatal("create accepted former owner")
	}
	env.checkOwners(t, id, "member-New")
	entries, _, err := repository.NewPMActivityRepository(env.db).List(ctx, "task", id, model.PMPagination{})
	if err != nil {
		t.Fatal(err)
	}
	added, removed := 0, 0
	for _, entry := range entries {
		var meta map[string]any
		if err := json.Unmarshal(entry.Activity.Metadata, &meta); err != nil {
			t.Fatal(err)
		}
		if entry.Activity.Action == "owner_added" && meta["new_label"] == "Former" {
			added++
		}
		if entry.Activity.Action == "owner_removed" && meta["old_label"] == "Former" {
			removed++
		}
	}
	if added != 1 || removed != 1 {
		t.Errorf("former owner snapshots: added %d, removed %d", added, removed)
	}
}

func TestPMTaskFormerOwnerFilters(t *testing.T) {
	ctx := context.Background()
	env, ws := formerOwnerFixture(t)
	sole := env.ownerTask(t, "Sole", "member-Former")
	env.ownerTask(t, "Mixed", "member-Former", "member-Other")
	env.ownerTask(t, "Active", "member-New")
	env.ownerTask(t, "Empty")
	if err := ws.RemoveMember(ctx, env.wsID, env.userID, "member-Former"); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		filter []string
		want   []string
	}{
		{[]string{repository.TaskOwnerUnassigned}, []string{"Empty"}},
		{[]string{repository.TaskOwnerNoActive}, []string{"Empty", "Sole"}},
		{[]string{repository.TaskOwnerDeactivated}, []string{"Mixed", "Sole"}},
		{[]string{"member-Former"}, []string{"Mixed", "Sole"}},
		{[]string{"member-New", repository.TaskOwnerNoActive}, []string{"Active", "Empty", "Sole"}},
		{[]string{repository.TaskOwnerUnassigned, repository.TaskOwnerDeactivated}, []string{"Empty", "Mixed", "Sole"}},
	} {
		tasks, _, err := env.svc.ListSummary(ctx, env.wsID, model.PMTaskFilters{OwnerMemberIDs: test.filter}, model.PMPagination{Page: 1, PerPage: 50})
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, task := range tasks {
			names = append(names, task.Name)
		}
		slices.Sort(names)
		if !slices.Equal(names, test.want) {
			t.Errorf("filter %v: got %v, want %v", test.filter, names, test.want)
		}
		columns, err := env.svc.ListByWorkflowState(ctx, env.wfID, model.PMTaskFilters{OwnerMemberIDs: test.filter}, 50)
		if err != nil {
			t.Fatal(err)
		}
		names = nil
		for _, column := range columns {
			for _, task := range column.Tasks {
				names = append(names, task.Name)
			}
		}
		slices.Sort(names)
		if !slices.Equal(names, test.want) {
			t.Errorf("board filter %v: got %v, want %v", test.filter, names, test.want)
		}
	}
	if _, err := env.svc.Update(ctx, sole, model.UpdateTaskRequest{OwnerMemberIDs: []string{}}, env.userID); err != nil {
		t.Fatal(err)
	}
	env.checkOwners(t, sole)
}

func TestWorkspaceServiceRemoveMemberHandoff(t *testing.T) {
	for _, action := range []string{"remove", "reassign"} {
		t.Run(action, func(t *testing.T) {
			ctx := context.Background()
			env, ws := formerOwnerFixture(t)
			sole := env.ownerTask(t, "Sole", "member-Former")
			mixed := env.ownerTask(t, "Mixed", "member-Former", "member-Other", "member-New")
			done := env.ownerTask(t, "Done", "member-Former")
			archived := env.ownerTask(t, "Archived", "member-Former")
			mustExec(t, env.db, "UPDATE pm_tasks SET completed = TRUE WHERE id = ?", done)
			mustExec(t, env.db, "UPDATE pm_tasks SET archived = TRUE WHERE id = ?", archived)
			impact, err := ws.MemberTaskImpact(ctx, env.wsID, env.userID, "member-Former")
			if err != nil || impact.Open != 2 || impact.SoleActive != 1 {
				t.Fatalf("impact: %+v, %v", impact, err)
			}
			if err := ws.OffboardMember(ctx, env.wsID, env.userID, "member-Former", model.MemberTaskHandoff{Action: "reassign", ReplacementMemberID: "invalid"}); err == nil {
				t.Fatal("missing replacement accepted")
			}
			member, err := env.svc.workspaceRepo.GetMembership(ctx, env.wsID, "user-Former")
			if err != nil || member == nil {
				t.Fatalf("failed handoff did not roll back removal: %v", err)
			}
			env.checkOwners(t, sole, "member-Former")
			request := model.MemberTaskHandoff{Action: action}
			if action == "reassign" {
				request.ReplacementMemberID = "member-New"
			}
			if err := ws.OffboardMember(ctx, env.wsID, env.userID, "member-Former", request); err != nil {
				t.Fatal(err)
			}
			member, err = env.svc.workspaceRepo.GetMembership(ctx, env.wsID, "user-Former")
			if err != nil || member != nil {
				t.Fatalf("membership still active: %v", err)
			}
			if action == "reassign" {
				env.checkOwners(t, sole, "member-New")
			} else {
				env.checkOwners(t, sole)
			}
			env.checkOwners(t, mixed, "member-Other", "member-New")
			env.checkOwners(t, done, "member-Former")
			env.checkOwners(t, archived, "member-Former")
		})
	}
}

func TestPMTaskFormerOwnerScopeAndReactivation(t *testing.T) {
	ctx := context.Background()
	env, ws := formerOwnerFixture(t)
	first := env.ownerTask(t, "First", "member-Former")
	second := env.ownerTask(t, "Second", "member-New")
	seedWorkspace(t, env.db, "other", "Other", "other", env.userID)
	seedWorkspaceMember(t, env.db, "foreign", "other", "user-Former", "Former@example.com", "Foreign name", model.RoleMember)
	mustExec(t, env.db, "UPDATE workspace_members SET status = ? WHERE id = ?", model.WorkspaceMemberStatusInactive, "member-Former")
	for _, id := range []string{"member-Former", "user-Former", "foreign"} {
		if _, err := env.svc.Update(ctx, second, model.UpdateTaskRequest{OwnerMemberIDs: []string{id}}, env.userID); err == nil {
			t.Errorf("allowed new owner via %q", id)
		}
	}
	env.checkOwners(t, second, "member-New")
	if _, err := env.svc.Update(ctx, first, model.UpdateTaskRequest{OwnerMemberIDs: []string{"foreign"}}, env.userID); err == nil {
		t.Fatal("accepted foreign membership for retained user")
	}
	if _, err := env.svc.Update(ctx, first, model.UpdateTaskRequest{OwnerMemberIDs: []string{"member-Former", "member-New"}}, env.userID); err != nil {
		t.Fatal(err)
	}
	members, err := ws.ListDeactivatedMembers(ctx, "other")
	if err != nil || len(members) > 0 {
		t.Fatalf("history outside workspace: %v %v", members, err)
	}
	if _, err := ws.MemberTaskImpact(ctx, env.wsID, "user-New", "member-Other"); err == nil {
		t.Fatal("non-admin saw removal impact")
	}
	if err := ws.OffboardMember(ctx, env.wsID, "user-New", "member-Other", model.MemberTaskHandoff{Action: "remove"}); err == nil {
		t.Fatal("non-admin removed a member")
	}
	if err := ws.OffboardMember(ctx, env.wsID, env.userID, "member-Other", model.MemberTaskHandoff{Action: "reassign", ReplacementMemberID: "member-Former"}); err == nil {
		t.Fatal("handoff to inactive member succeeded")
	}
	mustExec(t, env.db, "UPDATE workspace_members SET status = ? WHERE id = ?", model.WorkspaceMemberStatusActive, "member-Former")
	if err := env.svc.AddOwner(ctx, second, "user-Former", env.userID); err != nil {
		t.Fatal(err)
	}
	env.checkOwners(t, second, "member-Former", "member-New")
	members, err = ws.ListDeactivatedMembers(ctx, env.wsID)
	if err != nil || len(members) > 0 {
		t.Fatalf("reactivated user in history list: %v %v", members, err)
	}
}
