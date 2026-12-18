package improvement

import (
	"reflect"
	"testing"
)

func TestColdStartRetrievesChangesWithoutHistoryOrEmbeddings(t *testing.T) {
	tests := []struct{ name, first, second, change string }{
		{"transport", "Where is my suitcase after changing trains at the terminal?",
			"Mi equipaje no llegó a la estación de destino", "Describe lost baggage collection"},
		{"education", "My instructor has not received my assignment after the deadline",
			"The upload button disappeared before I could submit the essay", "Request submission extension"},
		{"library", "予約した本の受取場所を変更したい", "本の受取場所を変更できますか", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			scope := Scope{Workspace: tt.name}
			items := []Item{
				{ID: "one", Scope: scope, Conversations: []string{"a"}, Facts: Facts{Request: tt.first, Change: tt.change}},
				{ID: "two", Scope: scope, Conversations: []string{"b"}, Facts: Facts{Request: tt.second, Change: tt.change}},
			}
			idx, err := NewIndex(items, nil)
			if err != nil {
				t.Fatal(err)
			}
			q := idx.Queries()
			if len(q) != 1 || len(q[0].Candidates) != 1 {
				t.Fatalf("missed candidate without prior data: %+v", q)
			}
			if r := idx.Reconcile(q, nil); r.Pending != 1 || r.Remaining != 2 {
				t.Fatalf("similarity decided a merge: %+v", r)
			}
			if r := idx.Reconcile(q, decisions(q, func(string, string) string { return Different })); r.Remaining != 2 {
				t.Fatalf("ignored differing conditions: %+v", r)
			}
		})
	}
}

func TestCandidateScoresIgnoreInaccessibleAndFutureHistory(t *testing.T) {
	a := Item{ID: "a", Scope: Scope{Workspace: "new"}, Facts: Facts{Request: "move train booking departure"}, Observed: 1}
	b := Item{ID: "b", Scope: a.Scope, Facts: Facts{Request: "change train booking date"}, Observed: 2}
	get := func(rows []Item, arrivals bool) Query {
		t.Helper()
		index, err := NewIndex(rows, nil)
		if err != nil {
			t.Fatal(err)
		}
		queries := index.Queries()
		if arrivals {
			queries = index.Arrivals()
		}
		for _, q := range queries {
			if q.ID == "b" {
				return q
			}
		}
		t.Fatal("lost the original pair")
		return Query{}
	}
	extra := Item{ID: "c", Scope: a.Scope, Facts: Facts{Request: "train booking"}, Observed: 3}
	extra.Scope.Audience = "different inbox"
	if !reflect.DeepEqual(get([]Item{a, b}, false), get([]Item{a, b, extra}, false)) {
		t.Error("another inbox influenced the shortlist")
	}
	extra.Scope = a.Scope
	b.Incoming = true
	if !reflect.DeepEqual(get([]Item{a, b}, true), get([]Item{a, b, extra}, true)) {
		t.Error("a later conversation influenced the arrival shortlist")
	}
}
