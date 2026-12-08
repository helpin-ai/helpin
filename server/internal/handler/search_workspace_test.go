package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/service"
)

type recordingWorkspaceSearcher struct {
	meta    model.InternalCommandContext
	query   string
	types   []string
	limit   int
	offset  int
	perType int
	err     error
}

func (r *recordingWorkspaceSearcher) SearchWorkspaceForActor(_ context.Context, meta model.InternalCommandContext, query string, types []string, limit, offset, perType int) (*service.WorkspaceSearchResult, error) {
	r.meta, r.query, r.types, r.limit, r.offset, r.perType = meta, query, types, limit, offset, perType
	if r.err != nil {
		return nil, r.err
	}
	return &service.WorkspaceSearchResult{Limit: limit, Offset: offset}, nil
}

func (r *recordingWorkspaceSearcher) CountWorkspaceForActor(_ context.Context, meta model.InternalCommandContext, query string, types []string) (*service.WorkspaceSearchCounts, error) {
	r.meta, r.query, r.types = meta, query, types
	if r.err != nil {
		return nil, r.err
	}
	return &service.WorkspaceSearchCounts{Counts: map[string]int{"task": 42}, Capped: []string{}}, nil
}

func searchWorkspaceRequest(target string, actor *authorization.Actor) *http.Request {
	req := httptest.NewRequest(http.MethodGet, target, nil)
	req.Header.Set("X-Workspace-ID", "ws-1")
	if actor != nil {
		req = req.WithContext(authorization.WithActor(req.Context(), actor))
	}
	return req
}

func TestSearchWorkspacePassesActorAndParams(t *testing.T) {
	searcher := &recordingWorkspaceSearcher{}
	h := NewSearchHandler(nil, searcher)
	actor := &authorization.Actor{UserID: "user-1", Role: "member", TeamMemberships: []authorization.TeamRole{{TeamID: "team-1"}}}
	rec := httptest.NewRecorder()

	h.SearchWorkspace(rec, searchWorkspaceRequest("/search/workspace?q=refund&types=task,+support_conversation,&limit=5&offset=10&per_type=3", actor))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if searcher.query != "refund" || searcher.limit != 5 || searcher.offset != 10 || searcher.perType != 3 {
		t.Fatalf("unexpected params: %#v", searcher)
	}
	if len(searcher.types) != 2 || searcher.types[0] != "task" || searcher.types[1] != "support_conversation" {
		t.Fatalf("types = %#v", searcher.types)
	}
	if searcher.meta.WorkspaceID != "ws-1" || searcher.meta.ActorID != "user-1" || searcher.meta.ActorRole != "member" || len(searcher.meta.ActorTeamIDs) != 1 {
		t.Fatalf("meta = %#v", searcher.meta)
	}
	var body service.WorkspaceSearchResult
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
}

func TestSearchWorkspaceRejectsBadRequests(t *testing.T) {
	actor := &authorization.Actor{UserID: "user-1", Role: "member"}
	tests := []struct {
		name   string
		target string
		actor  *authorization.Actor
		err    error
		want   int
	}{
		{name: "missing query", target: "/search/workspace?q=+", actor: actor, want: http.StatusBadRequest},
		{name: "missing actor", target: "/search/workspace?q=a", want: http.StatusForbidden},
		{name: "invalid input from service", target: "/search/workspace?q=a&limit=99", actor: actor, err: &service.CommandError{Kind: service.CommandErrorInvalidInput, Message: "limit"}, want: http.StatusBadRequest},
		{name: "unsupported type", target: "/search/workspace?q=a&types=nope", actor: actor, err: errors.New(`entity_types contains unsupported type "nope"`), want: http.StatusBadRequest},
		{name: "internal failure is sanitized", target: "/search/workspace?q=a", actor: actor, err: errors.New("pq: connection refused"), want: http.StatusInternalServerError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := NewSearchHandler(nil, &recordingWorkspaceSearcher{err: tt.err})
			rec := httptest.NewRecorder()
			h.SearchWorkspace(rec, searchWorkspaceRequest(tt.target, tt.actor))
			if rec.Code != tt.want {
				t.Fatalf("status = %d, want %d, body = %s", rec.Code, tt.want, rec.Body.String())
			}
			if tt.want == http.StatusInternalServerError && strings.Contains(rec.Body.String(), "pq:") {
				t.Fatalf("internal error leaked: %s", rec.Body.String())
			}
		})
	}
}

func TestCountWorkspacePassesActorAndTypes(t *testing.T) {
	searcher := &recordingWorkspaceSearcher{}
	h := NewSearchHandler(nil, searcher)
	actor := &authorization.Actor{UserID: "user-1", Role: "member", TeamMemberships: []authorization.TeamRole{{TeamID: "team-1"}}}
	rec := httptest.NewRecorder()

	h.CountWorkspace(rec, searchWorkspaceRequest("/search/workspace/counts?q=+refund+&types=task,crm_deal", actor))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if searcher.query != "refund" || len(searcher.types) != 2 || searcher.types[1] != "crm_deal" {
		t.Fatalf("unexpected params: %#v", searcher)
	}
	if searcher.meta.ActorID != "user-1" || len(searcher.meta.ActorTeamIDs) != 1 {
		t.Fatalf("meta = %#v", searcher.meta)
	}
	var body service.WorkspaceSearchCounts
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if body.Counts["task"] != 42 {
		t.Fatalf("counts = %#v", body.Counts)
	}
}

func TestCountWorkspaceRejectsBadRequests(t *testing.T) {
	actor := &authorization.Actor{UserID: "user-1", Role: "member"}
	tests := []struct {
		name   string
		target string
		actor  *authorization.Actor
		err    error
		want   int
	}{
		{name: "missing query", target: "/search/workspace/counts?q=", actor: actor, want: http.StatusBadRequest},
		{name: "missing actor", target: "/search/workspace/counts?q=a", want: http.StatusForbidden},
		{name: "unsupported type", target: "/search/workspace/counts?q=a&types=nope", actor: actor, err: errors.New(`entity_types contains unsupported type "nope"`), want: http.StatusBadRequest},
		{name: "internal failure is sanitized", target: "/search/workspace/counts?q=a", actor: actor, err: errors.New("pq: connection refused"), want: http.StatusInternalServerError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := NewSearchHandler(nil, &recordingWorkspaceSearcher{err: tt.err})
			rec := httptest.NewRecorder()
			h.CountWorkspace(rec, searchWorkspaceRequest(tt.target, tt.actor))
			if rec.Code != tt.want {
				t.Fatalf("status = %d, want %d, body = %s", rec.Code, tt.want, rec.Body.String())
			}
			if strings.Contains(rec.Body.String(), "pq:") {
				t.Fatalf("internal error leaked: %s", rec.Body.String())
			}
		})
	}
}
