package service

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/model"
)

type stubWorkspaceSearchProvider struct {
	response *model.SearchResponse
	counts   map[string]int
}

func (s stubWorkspaceSearchProvider) SearchLimit(context.Context, string, string, int) (*model.SearchResponse, error) {
	return s.response, nil
}

func (s stubWorkspaceSearchProvider) CountMatches(_ context.Context, _, _ string, types []string, _ []string) (map[string]int, error) {
	counts := map[string]int{}
	for _, entityType := range types {
		counts[entityType] = s.counts[entityType]
	}
	return counts, nil
}

func TestSearchWorkspaceRanksExactTaskKeyAndPaginates(t *testing.T) {
	env := newPMCommandTestEnv(t)
	env.service.workspaceSearch = stubWorkspaceSearchProvider{response: &model.SearchResponse{
		Tasks: []model.SearchResult{{ID: "task-488", Name: "Attribution follow-up", TaskKey: "USE-488"}},
	}}

	out, err := env.service.Execute(context.Background(), env.meta("workspace", env.workspaceID), "workspace.search", json.RawMessage(`{"query":"USE-488","entity_types":["task"],"limit":1,"offset":0}`))
	if err != nil {
		t.Fatalf("search workspace: %v", err)
	}
	var result struct {
		Results []struct {
			EntityType   string   `json:"entity_type"`
			ID           string   `json:"id"`
			MarkdownLink string   `json:"markdown_link"`
			Key          string   `json:"key"`
			MatchedOn    []string `json:"matched_on"`
		} `json:"results"`
		Limit  int `json:"limit"`
		Offset int `json:"offset"`
	}
	if err := json.Unmarshal(out, &result); err != nil {
		t.Fatalf("decode search result: %v", err)
	}
	if len(result.Results) != 1 || result.Results[0].EntityType != "task" || result.Results[0].ID != "task-488" || result.Results[0].Key != "USE-488" || result.Limit != 1 || result.Offset != 0 {
		t.Fatalf("unexpected search result: %#v", result)
	}
	if result.Results[0].MarkdownLink != "[USE-488](helpin://tasks/task-488)" {
		t.Fatalf("search markdown_link = %q", result.Results[0].MarkdownLink)
	}
	foundExactKey := false
	for _, matchedOn := range result.Results[0].MatchedOn {
		foundExactKey = foundExactKey || matchedOn == "exact_key"
	}
	if !foundExactKey {
		t.Fatalf("exact task key was not ranked explicitly: %#v", result.Results[0].MatchedOn)
	}
}

func TestSearchWorkspaceRejectsInaccessibleRequestedType(t *testing.T) {
	env := newPMCommandTestEnv(t)
	env.service.SetAuthorizationService(authorization.NewAuthzService(nil, nil, nil))
	meta := env.meta("workspace", env.workspaceID)
	meta.ActorRole = "role-without-crm-access"

	allowed := env.service.allowedWorkspaceSearchTypes(meta)
	if allowed["crm_company"] || allowed["support_conversation"] {
		t.Fatalf("restricted types unexpectedly searchable: %#v", allowed)
	}
}

func TestSearchWorkspaceForActorDropsInaccessibleTypes(t *testing.T) {
	env := newPMCommandTestEnv(t)
	env.service.SetAuthorizationService(authorization.NewAuthzService(nil, nil, nil))
	env.service.workspaceSearch = stubWorkspaceSearchProvider{response: &model.SearchResponse{
		Tasks: []model.SearchResult{{ID: "task-1", Name: "Refund webhook", TaskKey: "USE-1"}},
	}}
	meta := env.meta("workspace", env.workspaceID)
	meta.ActorRole = "role-without-crm-access"

	result, err := env.service.SearchWorkspaceForActor(context.Background(), meta, "refund", []string{"task", "crm_company", "support_conversation"}, 10, 0, 0)
	if err != nil {
		t.Fatalf("search workspace for actor: %v", err)
	}
	if len(result.SearchedEntityTypes) != 1 || result.SearchedEntityTypes[0] != "task" {
		t.Fatalf("searched types = %#v, want only task", result.SearchedEntityTypes)
	}
	if len(result.Results) != 1 || result.Results[0].ID != "task-1" {
		t.Fatalf("results = %#v", result.Results)
	}
}

func TestSearchWorkspaceForActorReturnsEmptyWhenNoTypeIsReadable(t *testing.T) {
	env := newPMCommandTestEnv(t)
	env.service.SetAuthorizationService(authorization.NewAuthzService(nil, nil, nil))
	meta := env.meta("workspace", env.workspaceID)
	meta.ActorRole = "role-without-crm-access"

	result, err := env.service.SearchWorkspaceForActor(context.Background(), meta, "acme", []string{"crm_company"}, 10, 0, 0)
	if err != nil {
		t.Fatalf("search workspace for actor: %v", err)
	}
	if len(result.Results) != 0 || len(result.SearchedEntityTypes) != 0 {
		t.Fatalf("expected empty result, got %#v", result)
	}
}

func TestSearchWorkspaceCommandStillRejectsInaccessibleType(t *testing.T) {
	env := newPMCommandTestEnv(t)
	env.service.SetAuthorizationService(authorization.NewAuthzService(nil, nil, nil))
	meta := env.meta("workspace", env.workspaceID)
	meta.ActorRole = "role-without-crm-access"

	_, err := env.service.searchWorkspace(context.Background(), meta, workspaceSearchInput{Query: "acme", EntityTypes: []string{"crm_company"}, Limit: 10}, false)
	if err == nil {
		t.Fatal("expected inaccessible type error for the agent command path")
	}
}

func TestSearchWorkspaceForActorValidatesInput(t *testing.T) {
	env := newPMCommandTestEnv(t)
	meta := env.meta("workspace", env.workspaceID)
	tests := []struct {
		name    string
		query   string
		limit   int
		offset  int
		perType int
	}{
		{name: "empty query", query: "  ", limit: 10},
		{name: "limit too high", query: "a", limit: 51},
		{name: "negative offset", query: "a", limit: 10, offset: -1},
		{name: "per type too high", query: "a", limit: 10, perType: 51},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := env.service.SearchWorkspaceForActor(context.Background(), meta, tt.query, nil, tt.limit, tt.offset, tt.perType); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func TestCapWorkspaceSearchItemsPerTypeKeepsTopOfEachType(t *testing.T) {
	items := []workspaceSearchItem{
		{EntityType: "support_conversation", ID: "c1"},
		{EntityType: "support_conversation", ID: "c2"},
		{EntityType: "support_conversation", ID: "c3"},
		{EntityType: "document", ID: "d1"},
		{EntityType: "support_conversation", ID: "c4"},
		{EntityType: "document", ID: "d2"},
	}
	got := capWorkspaceSearchItemsPerType(items, 2)
	want := []string{"c1", "c2", "d1", "d2"}
	if len(got) != len(want) {
		t.Fatalf("got %d items, want %d: %#v", len(got), len(want), got)
	}
	for i, id := range want {
		if got[i].ID != id {
			t.Fatalf("item %d = %q, want %q", i, got[i].ID, id)
		}
	}
	if uncapped := capWorkspaceSearchItemsPerType(items[:3], 0); len(uncapped) != 3 {
		t.Fatalf("zero limit should not cap, got %d", len(uncapped))
	}
}

func TestCountWorkspaceForActorCountsOnlyReadableTypes(t *testing.T) {
	env := newPMCommandTestEnv(t)
	env.service.SetAuthorizationService(authorization.NewAuthzService(nil, nil, nil))
	env.service.workspaceSearch = stubWorkspaceSearchProvider{counts: map[string]int{"task": 7, "epic": 2}}
	meta := env.meta("workspace", env.workspaceID)
	meta.ActorRole = "role-without-crm-access"

	result, err := env.service.CountWorkspaceForActor(context.Background(), meta, " refund ", []string{"task", "epic", "crm_company", "support_conversation"})
	if err != nil {
		t.Fatalf("count workspace for actor: %v", err)
	}
	if len(result.Counts) != 2 || result.Counts["task"] != 7 || result.Counts["epic"] != 2 {
		t.Fatalf("counts = %#v, want task and epic only", result.Counts)
	}
	if len(result.Capped) != 0 {
		t.Fatalf("capped = %#v", result.Capped)
	}
}

func TestCountWorkspaceForActorRejectsBadInput(t *testing.T) {
	env := newPMCommandTestEnv(t)
	meta := env.meta("workspace", env.workspaceID)
	if _, err := env.service.CountWorkspaceForActor(context.Background(), meta, "  ", nil); err == nil {
		t.Fatal("empty query should fail")
	}
	if _, err := env.service.CountWorkspaceForActor(context.Background(), meta, "a", []string{"nope"}); err == nil {
		t.Fatal("unsupported type should fail")
	}
}
