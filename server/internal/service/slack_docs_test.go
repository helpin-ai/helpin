package service

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

func TestSlackDocsDiscoveryAndDestination(t *testing.T) {
	db := setupDocsDeletionTestDB(t)
	for _, id := range []string{"internal", "external", "restricted"} {
		space := model.DocsSpace{ID: id, Name: id, Slug: id, WorkspaceID: "ws", Type: model.SpaceTypeInternal, Visibility: model.SpaceVisibilityWorkspaceWide, CreatedBy: "owner"}
		if id == "external" {
			space.Type = model.SpaceTypeExternalCapable
		}
		if id == "restricted" {
			space.Visibility = model.SpaceVisibilityTeamOnly
		}
		if err := db.Create(&space).Error; err != nil {
			t.Fatal(err)
		}
		mustExec(t, db, "INSERT INTO docs_collections(id,workspace_id,space_id,name,created_by) VALUES (?,'ws',?,'Onboarding','owner')", id+"-collection", id)
	}
	mustExec(t, db, "INSERT INTO docs_space_teams(space_id,team_id) VALUES ('restricted','another-team')")
	spaces := repository.NewDocsSpaceRepository(db)
	collections := repository.NewDocsCollectionRepository(db)
	docs := repository.NewDocsDocumentRepository(db)
	svc := NewInternalCommandService(nil, nil, nil, nil, nil, nil, nil, nil)
	svc.SetDocsOrganizationServices(NewDocsSpaceService(spaces, nil), NewDocsCollectionService(collections, spaces, nil, false))
	svc.SetDocsCreateDependencies(NewDocsDocumentService(docs, spaces, nil, false), nil)
	guard, runDB, meta := setupDockExecutionGuardTest(t)
	svc.agentRunRepo = guard.agentRunRepo
	svc.authz = authorization.NewAuthzService(nil, nil, nil)
	meta.WorkspaceID, meta.TargetID, meta.ActorID, meta.ActorRole, meta.AgentID = "ws", "ws", "writer", model.RoleMember, "ask-agent"
	input := model.AgentRunInputPayload{
		AllowedTools: appendPresetTools(slackDocsReadTools, slackDocsWriteTools, []string{"publish_document"}),
		Trigger:      &model.AgentRunTriggerContext{ActorID: &meta.ActorID, TriggerType: dockChatTriggerType, Context: json.RawMessage(`{"dock_chat_id":"dock-1","slack_thread":true}`)},
	}
	mustExec(t, runDB, "UPDATE agent_runs SET workspace_id=?,target_id=?,input=? WHERE id=?", meta.WorkspaceID, meta.TargetID, mustJSON(input), meta.RunID)
	ctx := authorization.WithActor(context.Background(), internalCommandActor(meta))
	for _, command := range []string{"docs.list_spaces", "docs.list_collections"} {
		rows, err := svc.Execute(ctx, meta, command, json.RawMessage(`{}`))
		if err != nil || strings.Contains(string(rows), "restricted") || !strings.Contains(string(rows), "external") || !strings.Contains(string(rows), "internal") {
			t.Fatalf("%s discovery returned %s, %v", command, rows, err)
		}
	}
	create := func(space, collection string) error {
		_, err := svc.Execute(ctx, meta, "docs.create_document", mustJSON(map[string]string{"space_id": space, "collection_id": collection, "title": "Getting started"}))
		return err
	}
	if err := create("restricted", "restricted-collection"); err == nil {
		t.Fatal("created in an inaccessible space")
	}
	if err := create("external", "internal-collection"); err == nil {
		t.Fatal("created across spaces")
	}
	for _, id := range []string{"external", "internal"} {
		if err := create(id, id+"-collection"); err != nil {
			t.Fatal(err)
		}
		var draft model.DocsDocument
		if err := db.Where("space_id = ?", id).First(&draft).Error; err != nil {
			t.Fatal(err)
		}
		if draft.Status != model.DocStatusDraft || draft.CollectionID == nil || *draft.CollectionID != id+"-collection" {
			t.Fatalf("wrong destination or status: %+v", draft)
		}
	}
	privateDraft := model.DocsDocument{ID: "private", WorkspaceID: "ws", SpaceID: "internal", Status: model.DocStatusDraft, Title: "Another draft", Visibility: model.SpaceVisibilityWorkspaceWide, CreatedBy: "other"}
	if err := db.Create(&privateDraft).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Execute(ctx, meta, "docs.publish_document", mustJSON(map[string]string{"document_id": "private"})); err == nil || !strings.Contains(err.Error(), "document not found") {
		t.Fatalf("published another member's draft: %v", err)
	}
	viewer := internalCommandActor(meta)
	viewer.Role = model.RoleViewer
	if _, err := svc.Execute(authorization.WithActor(ctx, viewer), meta, "docs.create_document", mustJSON(map[string]string{"space_id": "internal", "title": "Private"})); err == nil {
		t.Fatal("write succeeded after edit permission was revoked")
	}

}

func TestSlackDocsToolPermissions(t *testing.T) {
	authz := authorization.NewAuthzService(nil, nil, nil)
	svc := NewInternalCommandService(nil, nil, nil, nil, nil, nil, nil, nil)
	catalog := providerCommandNames(svc)
	for _, tc := range []struct {
		role  string
		write bool
	}{{model.RoleViewer, false}, {model.RoleMember, true}} {
		access, err := slackMemberAccess(context.Background(), authz, &authorization.Actor{Role: tc.role})
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range appendPresetTools(slackDocsReadTools, slackDocsWriteTools) {
			if catalog[name] == "" {
				t.Errorf("missing runtime command for %s", name)
			}
			want := tc.write || slices.Contains(slackDocsReadTools, name)
			if access.allowsDocsTool(name) != want {
				t.Errorf("%s access to %s should be %t", tc.role, name, want)
			}
		}
	}
	if (slackAccess{Docs: true, DocsEdit: true}).allowsDocsTool("publish_document") {
		t.Fatal("editing allowed publishing")
	}
}

func TestSlackDocsAndTaskDraftRouting(t *testing.T) {
	for text, task := range map[string]bool{"draft a runbook about a bug": false, "create a task to update the article": true, "draft an article on tasks": false} {
		if slackDraftRequest(text, "bot") != task {
			t.Errorf("wrong routing for %q", text)
		}
	}
}
