package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestBoardGridQueryValidatesLayout(t *testing.T) {
	tests := []struct {
		name   string
		query  string
		wantOK bool
	}{
		{name: "valid layout", query: "workspace_id=ws&workflow_id=wf&columns=state_type&group_by=owner", wantOK: true},
		{name: "missing workflow", query: "workspace_id=ws&columns=state&group_by=owner"},
		{name: "unknown columns", query: "workspace_id=ws&workflow_id=wf&columns=members&group_by=owner"},
		{name: "unknown group", query: "workspace_id=ws&workflow_id=wf&columns=state&group_by=label_id"},
		{name: "sql in group", query: "workspace_id=ws&workflow_id=wf&columns=state&group_by=priority;drop"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			q, ok := boardGridQuery(rec, httptest.NewRequest(http.MethodGet, "/pm/tasks/board/grid?"+tt.query, nil))
			if ok != tt.wantOK {
				t.Fatalf("ok = %v, want %v (status %d)", ok, tt.wantOK, rec.Code)
			}
			if !ok && rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400", rec.Code)
			}
			if ok && (q.Columns != "state_type" || q.GroupBy != "owner") {
				t.Fatalf("query = %+v", q)
			}
		})
	}
}
