package improvement

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

func renewal(id, thread string) Item {
	return Item{ID: id, Scope: Scope{Workspace: "workspace", Audience: "public"}, Facts: Facts{Request: "Turn off renewal", Change: "Explain automatic renewal controls"}, Conversations: []string{thread}, Vector: []float32{1, 0}, VectorSpace: "existing-v1"}
}

func decisions(queries []Query, vote func(string, string) string) map[string]Assessment {
	out := map[string]Assessment{}
	for _, q := range queries {
		a := Assessment{Fingerprint: q.Fingerprint}
		for _, c := range q.Candidates {
			a.Decisions = append(a.Decisions, Verdict{ID: c.ID, Verdict: vote(q.ID, c.ID), Confidence: .98, Scope: "Direct subscription", Reason: "Apply the renewal controls", Change: "Explain how to disable automatic renewal"})
		}
		a.Escalated = a.Ambiguous()
		out[q.Fingerprint] = a
	}
	return out
}

func TestOneFixAcrossRevisionsAndIndependentRefund(t *testing.T) {
	rows := []Item{renewal("a", "t1"), renewal("b", "t1"), renewal("c", "t2"), renewal("d", "t1")}
	rows[1].Facts.Request = "Where can I stop my next charge?"
	rows[1].Facts.Missing = "account action"
	rows[1].Documents = []string{"doc-2"}
	rows[0].Documents = []string{"doc-1"}
	rows[2].Facts.Request = "Comment arrêter le renouvellement ?"
	rows[2].Vector = []float32{.80, .60}
	rows[3].Facts.Request = "Am I eligible for a refund?"
	rows[3].Facts.Change = "Explain refund eligibility"
	rows[3].Documents = []string{"doc-1"}
	var expected Report
	for i := range 8 {
		idx, err := NewIndex(rows, nil)
		if err != nil {
			t.Fatal(err)
		}
		qs := idx.Queries()
		if len(qs) != 3 || len(qs[2].Candidates) != 3 {
			t.Fatalf("retrieval %+v", qs)
		}
		a := decisions(qs, func(source, candidate string) string {
			if source == "d" || candidate == "d" {
				return Related
			}
			return Same
		})
		got := idx.Reconcile(qs, a)
		if got.Remaining != 2 || got.Combined != 2 || got.Mapping[0].Conversations != 2 || got.Mapping[3].Target != "d" {
			t.Fatalf("incorrect groups: %+v", got)
		}
		if i == 0 {
			expected = got
		} else if !reflect.DeepEqual(got, expected) {
			t.Fatalf("unstable grouping: %+v", got)
		}
		rows = append(rows[1:], rows[0])
		if i == 3 {
			slices.Reverse(rows)
		}
	}
}

func TestCompleteGroupAndExplicitBoundaries(t *testing.T) {
	for _, test := range []string{"chain", "decision", "authorization", "pending review", "draft", "inbox", "conflicting policy", "partial", "failed judge", "stale"} {
		t.Run(test, func(t *testing.T) {
			rows := []Item{renewal("a", "one"), renewal("b", "two"), renewal("c", "three")}
			blocked := Boundaries{}
			switch test {
			case "decision":
				blocked[Key("a", "c")] = true
			case "authorization":
				rows[2].Scope.Permission = "billing_admin"
			case "pending review":
				rows[2].Hold = "Incomplete evidence"
			case "draft":
				rows[0].Drafts = 1
				rows[2].Follows = 1
			case "inbox":
				rows[2].Scope.Audience = "private"
			case "conflicting policy":
				rows[2].Scope.Policy = "separate contract"
			}
			idx, err := NewIndex(rows, blocked)
			if err != nil {
				t.Fatal(err)
			}
			qs := idx.Queries()
			a := decisions(qs, func(src, dst string) string {
				if src == "c" && dst == "a" {
					if test == "chain" {
						return Different
					}
					if test == "partial" {
						return Partial
					}
				}
				return Same
			})
			q := qs[len(qs)-1]
			if test == "failed judge" {
				a[q.Fingerprint] = Assessment{Error: "unavailable"}
			}
			if test == "stale" {
				q.Candidates[0].ID = "foreign"
			}
			r := idx.Reconcile(qs, a)
			if r.Remaining < 2 || r.Mapping[2].Target == "a" {
				t.Fatalf("unsafe consolidation: %+v", r)
			}
		})
	}
	a, b := renewal("a", "one"), renewal("b", "two")
	b.Scope.Workspace = "other"
	if _, err := NewIndex([]Item{a, b}, nil); err == nil {
		t.Fatal("mixed workspace snapshot accepted")
	}
}

func TestRankingIsRetrievalOnly(t *testing.T) {
	a, b := renewal("a", "first"), renewal("b", "other")
	b.Incoming = true
	idx, _ := NewIndex([]Item{a, b}, nil)
	qs := idx.Queries()
	if r := idx.Reconcile(qs, nil); r.Remaining != 2 || r.Pending != 1 || r.Attached != 0 {
		t.Fatal(r)
	}
	for _, vote := range []string{Same, Related, Different, Partial, Uncertain} {
		result := idx.Reconcile(qs, decisions(qs, func(string, string) string { return vote }))
		if (result.Attached == 1) != (vote == Same) {
			t.Fatalf("vote %s: %+v", vote, result)
		}
	}
	a.Vector = nil
	a.Facts = Facts{Request: "Fix E_TIMEOUT_57 on an import"}
	b.Facts = Facts{Request: "Import fails with E_TIMEOUT_57"}
	idx, _ = NewIndex([]Item{a, b}, nil)
	if len(idx.Queries()) == 0 {
		t.Fatal("missed error code when embeddings unavailable")
	}
}

func TestArrivalsRequireEarlierEvidence(t *testing.T) {
	earlier, newer, future := renewal("z", "one"), renewal("a", "two"), renewal("b", "three")
	earlier.Observed, newer.Observed, future.Observed = 4, 5, 6
	earlier.Incoming, newer.Incoming = true, true
	idx, err := NewIndex([]Item{future, newer, earlier}, nil)
	if err != nil {
		t.Fatal(err)
	}
	queries := idx.Arrivals()
	if len(queries) != 1 || queries[0].ID != "a" || len(queries[0].Candidates) != 1 || queries[0].Candidates[0].ID != "z" {
		t.Fatal(queries)
	}
	report := idx.Reconcile(queries, decisions(queries, func(a, b string) string { return Same }))
	if report.Attached != 1 || report.Combined != 0 || report.Mapping[0].Target != "z" {
		t.Fatal(report)
	}
}

func TestSplitIsNotAQueueReduction(t *testing.T) {
	multi, other := renewal("multi", "one"), renewal("one", "two")
	multi.Parts = 2
	multi.Hold = "Two independent corrections"
	idx, _ := NewIndex([]Item{multi, other}, nil)
	r := idx.Reconcile(idx.Queries(), nil)
	if r.Items != 2 || r.Remaining != 3 || r.Splits != 1 || r.Additional != 1 || r.Combined != 0 || r.Mapping[0].Outcome != "split" || r.Mapping[0].Target != "multi" {
		t.Fatal(r)
	}
}

func TestIndependentOverlapAndProtectedDestination(t *testing.T) {
	for _, test := range []string{"other overlap", "uncertain", "low positive", "other group member", "protected"} {
		t.Run(test, func(t *testing.T) {
			rows := []Item{renewal("a", "first"), renewal("b", "two"), renewal("c", "three")}
			if test == "protected" {
				for i := range rows {
					rows[i].Drafts = 1
				}
			}
			idx, _ := NewIndex(rows, nil)
			qs := idx.Queries()
			votes := decisions(qs, func(source, candidate string) string {
				if source == "b" {
					if test == "other group member" {
						return Same
					}
					return Different
				}
				if candidate == "b" {
					if test == "uncertain" {
						return Uncertain
					}
					return Partial
				}
				return Same
			})
			if test == "low positive" {
				a := votes[qs[1].Fingerprint]
				a.Decisions[0].Confidence = .91
				a.Escalated = true
				votes[qs[1].Fingerprint] = a
			}
			r := idx.Reconcile(qs, votes)
			m := r.Mapping[2]
			if (m.Outcome == "combine") != (test == "other overlap") {
				t.Fatalf("unexpected result %+v", m)
			}
			if test == "protected" && (m.Target != "c" || m.ReviewTarget != "a" || r.Combined != 0) {
				t.Fatal("draft conflict unresolved or hidden")
			}
		})
	}
	for _, v := range []Verdict{{Verdict: Different, Confidence: .9}, {Verdict: Related, Confidence: .87}} {
		if (Judgment{Decisions: []Verdict{v}}).Ambiguous() {
			t.Fatal("a clear separation was escalated")
		}
	}
	for _, v := range []Verdict{{Verdict: Uncertain, Confidence: .99}, {Verdict: Same, Confidence: .91}, {Verdict: Related, Confidence: .35}} {
		if !(Judgment{Decisions: []Verdict{v}}).Ambiguous() {
			t.Fatal("ambiguous decision was not escalated")
		}
	}
}

func TestImprovementThreadBeyondFirstShortlist(t *testing.T) {
	var rows []Item
	for _, id := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j"} {
		rows = append(rows, renewal(id, "one-thread"))
	}
	idx, _ := NewIndex(rows, nil)
	qs := idx.Queries()
	if len(qs) != 9 || len(qs[8].Candidates) != 9 {
		t.Fatal("thread predecessors truncated")
	}
	votes := decisions(qs, func(string, string) string { return Same })
	r := idx.Reconcile(qs, votes)
	if r.Combined != 9 || r.Remaining != 1 || r.Mapping[0].Conversations != 1 {
		t.Fatalf("wrong recurrence %+v", r)
	}
	delete(votes, qs[5].Fingerprint)
	if r := idx.Reconcile(qs, votes); r.Combined >= 9 {
		t.Fatal("incomplete group accepted")
	}
}

func TestImprovementIndependentPartsInheritDecisions(t *testing.T) {
	a, parent := renewal("a", "first"), renewal("bundle", "second")
	parent.Parts = 2
	parent.Hold = "two corrections"
	c, d := renewal("c", "second"), renewal("d", "second")
	c.Origin, d.Origin = parent.ID, parent.ID
	d.Facts.Request = "Refund my last charge"
	d.Facts.Change = "Evaluate repayment policy"
	for _, keep := range []bool{false, true} {
		idx, _ := NewIndex([]Item{parent, c, a, d}, Boundaries{Key("a", "bundle"): keep})
		qs := idx.Queries()
		for _, q := range qs {
			if q.Origin != parent.ID || len(q.Candidates) != 1 || q.Candidates[0].ID != "a" {
				t.Fatalf("siblings compared %+v", q)
			}
			altered := q
			altered.Origin = "elsewhere"
			if _, _, err := idx.Inputs(altered); err == nil {
				t.Fatal("accepted wrong parent")
			}
		}
		votes := decisions(qs, func(s, dst string) string {
			if s == "c" {
				return Same
			}
			return Different
		})
		r := idx.Reconcile(qs, votes)
		if len(r.Mapping) != 2 || len(r.Changes) != 2 || r.Items != 2 || r.Splits != 1 || r.Additional != 1 || r.Remaining+r.Combined != 3 || r.Changes[1].Target != "d" {
			t.Fatalf("lost original or partial %+v", r)
		}
		if (r.Changes[0].Target == "a") == keep {
			t.Fatalf("keep-separate decision ignored %+v", r)
		}
	}
}

func TestReviewKeepsSpecificQuestionAndDirectEvidence(t *testing.T) {
	idx, _ := NewIndex([]Item{renewal("a", "first"), renewal("b", "second"), renewal("c", "third")}, nil)
	qs := idx.Queries()
	votes := decisions(qs, func(source, candidate string) string {
		if source == "b" {
			return Different
		}
		if candidate == "a" {
			return Uncertain
		}
		return Same
	})
	key := qs[1].Fingerprint
	check := votes[key]
	check.Decisions[0].Reason = "Does the renewal setting apply to the reseller plan?"
	votes[key] = check
	got := idx.Reconcile(qs, votes)
	m := got.Mapping[2]
	if got.Combined != 0 || got.Remaining != 3 || m.Target != "c" || m.ReviewTarget != "b" || !strings.Contains(m.Reason, "reseller plan?") {
		t.Fatalf("misleading review: %+v", m)
	}
	slices.Reverse(check.Decisions)
	if other := idx.Reconcile(qs, votes); !reflect.DeepEqual(got, other) {
		t.Fatal("the model's answer order changed case selection")
	}
	check.Decisions[0].Confidence = .8
	if result := idx.Reconcile(qs, votes); result.Mapping[2].ReviewTarget != "" || result.Combined > 0 {
		t.Fatal("a low confidence decision became a reviewed match")
	}
	check.Decisions[0].Confidence = .98
	check.Decisions[1].Verdict = Same
	if result := idx.Reconcile(qs, votes); result.Mapping[2].ReviewTarget != "" || result.Combined > 0 {
		t.Fatal("competing choices were presented as a single match")
	}
}
