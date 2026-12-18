package improvement

import (
	"sort"
	"strings"
)

const (
	Same      = "same"
	Related   = "related"
	Partial   = "partial"
	Different = "different"
	Uncertain = "uncertain"
)

// A verdict references an actual shortlisted candidate. Scope and change
// describe the proposed correction, never an answer to send to a customer.
type Verdict struct {
	ID         string  `json:"id"`
	Verdict    string  `json:"verdict"`
	Confidence float64 `json:"confidence"`
	Scope      string  `json:"scope"`
	Reason     string  `json:"reason"`
	Change     string  `json:"change"`
}

type Judgment struct {
	Decisions []Verdict `json:"decisions"`
}

// JudgmentError is a finite diagnostic code. Never include a model answer,
// a candidate ID, or any of the evidence in a receipt.
type JudgmentError string

func (e JudgmentError) Error() string { return string(e) }

// Validate requires complete coverage of the specific shortlist. A technical
// failure does not count as a vote for either a merge or a separation.
func (j Judgment) Validate(candidates []Candidate) error {
	want := map[string]bool{}
	for _, c := range candidates {
		want[c.ID] = true
	}
	if len(candidates) == 0 || len(j.Decisions) != len(candidates) {
		return JudgmentError("candidate_count")
	}
	for _, d := range j.Decisions {
		switch {
		case !want[d.ID]:
			return JudgmentError("candidate_id")
		case !(d.Confidence >= 0 && d.Confidence <= 1):
			return JudgmentError("confidence")
		case strings.TrimSpace(d.Reason) == "":
			return JudgmentError("reason")
		case len(d.Reason) > 1200 || len(d.Scope) > 800 || len(d.Change) > 1200:
			return JudgmentError("answer_length")
		}
		delete(want, d.ID)
		switch d.Verdict {
		case Same:
			if strings.TrimSpace(d.Scope) == "" || strings.TrimSpace(d.Change) == "" {
				return JudgmentError("shared_change")
			}
		case Related, Partial, Different, Uncertain:
		default:
			return JudgmentError("verdict")
		}
	}
	return nil
}

// A borderline distinction between two different kinds of nonmatch does
// not justify a second paid decision. The stricter threshold still applies
// to every positive edge, including those returned by the adjudicator.
func (v Verdict) unresolved() bool {
	if v.Verdict == Uncertain {
		return true
	}
	if v.Verdict == Same {
		return v.Confidence < MinimumConfidence
	}
	return v.Confidence < .80
}

func (j Judgment) Ambiguous() bool { return j.Escalation() != "" }

func (j Judgment) Escalation() string {
	same := 0
	reason := ""
	for _, d := range j.Decisions {
		if d.Verdict == Same {
			same++
		}
		if d.unresolved() {
			reason = "low_confidence"
		}
		if d.Verdict == Uncertain {
			return "uncertain"
		}
	}
	if same > 1 {
		return "competing"
	}
	return reason
}

type Usage struct {
	ChargedMicrousd int64  `json:"charged_microusd"`
	Unsettled       bool   `json:"unsettled,omitempty"`
	Operation       string `json:"operation"`
	Model           string `json:"model"`
	Input           int    `json:"input_tokens"`
	Cached          int    `json:"cached_input_tokens"`
	Output          int    `json:"output_tokens"`
	Latency         int64  `json:"latency_ms"`
	Failure         string `json:"failure,omitempty"`
	Validation      string `json:"validation,omitempty"`
}

type Assessment struct {
	Fingerprint string `json:"fingerprint"`
	Judgment
	Usage            []Usage `json:"usage"`
	Escalated        bool    `json:"escalated"`
	EscalationReason string  `json:"escalation_reason,omitempty"`
	Error            string  `json:"error,omitempty"`
}

type Mapping struct {
	ID            string `json:"id"`
	Target        string `json:"target"`
	ReviewTarget  string `json:"review_target,omitempty"`
	Outcome       string `json:"outcome"`
	Reason        string `json:"reason,omitempty"`
	Scope         string `json:"scope,omitempty"`
	Change        string `json:"change,omitempty"`
	Conversations int    `json:"conversations"`
}

type Report struct {
	Items      int       `json:"items"`
	Remaining  int       `json:"remaining"`
	Pending    int       `json:"pending"`
	Unresolved int       `json:"unresolved"`
	Combined   int       `json:"combined"`
	Attached   int       `json:"attached"`
	Splits     int       `json:"splits"`
	Additional int       `json:"additional_items"`
	Excluded   int       `json:"excluded"`
	Mapping    []Mapping `json:"mapping"`
	Changes    []Mapping `json:"changes,omitempty"`
}

// Reconcile never mutates the snapshot. The only allowed combination is a
// complete set of independently supported edges to all existing members.
// Repeated application and input permutations yield the same membership.
func (idx *Index) Reconcile(queries []Query, assessed map[string]Assessment) Report {
	report := Report{Items: len(idx.order), Remaining: len(idx.order)}
	pending := map[string]bool{}
	blocked := map[string]string{}
	edges := map[Pair]Verdict{}
	direct := map[string][]Verdict{}
	for _, q := range queries {
		a, ok := assessed[q.Fingerprint]
		if !ok {
			pending[q.ID] = true
			continue
		}
		if q.Fingerprint == "" || q.Fingerprint != idx.queryHash(q) || a.Fingerprint != q.Fingerprint || a.Error != "" || a.Judgment.Validate(q.Candidates) != nil {
			blocked[q.ID] = "Comparison unavailable"
			continue
		}
		if a.Ambiguous() && !a.Escalated {
			blocked[q.ID] = "Needs a second decision"
			continue
		}
		var partial, unresolved *Verdict
		// Traverse the requested shortlist order, even if a model returned
		// the same decisions in reverse. An unresolved alternative prevents a
		// combination but should not hide a verified pair from the reviewer.
		byID := make(map[string]*Verdict, len(a.Decisions))
		for i := range a.Decisions {
			byID[a.Decisions[i].ID] = &a.Decisions[i]
		}
		for _, candidate := range q.Candidates {
			d := byID[candidate.ID]
			switch {
			case d.unresolved():
				if unresolved == nil || d.Verdict == Uncertain && unresolved.Verdict != Uncertain {
					unresolved = d
				}
			case d.Verdict == Partial:
				if partial == nil {
					partial = d
				}
			case d.Verdict == Same:
				edges[Key(q.ID, d.ID)] = *d
				direct[q.ID] = append(direct[q.ID], *d)
			}
		}
		// A partial overlap with a different item must not veto an exact
		// fix. The complete-group check still rejects a partial member.
		if unresolved != nil {
			blocked[q.ID] = "Confirm which conditions apply. " + unresolved.Reason
		} else if partial != nil && len(direct[q.ID]) == 0 {
			blocked[q.ID] = "Check the separate part of the request. " + partial.Reason
		}
	}
	groups := map[string][]string{}
	owners := map[string]string{}
	// A held or unresolved item must not become the destination for a
	// different source during this pass.
	for _, id := range idx.order {
		item := idx.entries[id].item
		m := Mapping{ID: id, Target: id, Outcome: "unchanged", Change: item.Facts.Change, Scope: item.Facts.Conditions}
		switch {
		case item.Exclusion != "" && !protected(item):
			m.Outcome, m.Reason = "excluded", item.Exclusion
			report.Excluded++
			report.Remaining--
		case item.Parts > 1:
			m.Outcome, m.Reason = "split", "Review each proposed change separately"
			report.Splits++
			report.Additional += item.Parts - 1
			report.Remaining += item.Parts - 1
		case item.Hold != "" || item.Exclusion != "":
			m.Outcome, m.Reason = "review", item.Hold
			if m.Reason == "" {
				m.Reason = "Preserve the prior review"
			}
		case pending[id]:
			m.Outcome = "pending"
			report.Pending++
		case blocked[id] != "":
			m.Outcome, m.Reason = "review", blocked[id]
		default:
			options := map[string]bool{}
			conflict := false
			for pair := range edges {
				var other string
				if pair.A == id {
					other = pair.B
				} else if pair.B == id {
					other = pair.A
				} else {
					continue
				}
				if owner := owners[other]; owner != "" {
					options[owner] = true
				} else if edges[Key(other, id)].ID == other {
					// The shortlisted predecessor itself still needs review.
					conflict = true
				}
			}
			if conflict {
				m.Outcome, m.Reason = "review", "Review a possible destination first"
			} else if len(options) > 1 {
				m.Outcome, m.Reason = "review", "Several fixes might apply"
			} else if len(options) == 1 {
				for owner := range options {
					reason := ""
					for _, member := range groups[owner] {
						if !idx.blocked.Allowed(item, idx.entries[member].item) || edges[Key(member, id)].Verdict != Same {
							reason = "The change was not verified against every request"
							break
						}
					}
					if reason != "" {
						m.Outcome, m.Reason = "review", reason
						break
					}
					proof := edges[Key(id, owner)]
					if protected(item) {
						// Show the proposed destination without consolidating anything.
						m.ReviewTarget, m.Scope, m.Change = owner, proof.Scope, proof.Change
						m.Outcome = "review"
						switch {
						case item.Drafts > 0:
							m.Reason = "Compare the existing draft before combining these items"
						case item.Follows > 0:
							m.Reason = "Confirm how to preserve the people following this item"
						default:
							m.Reason = "Check the earlier review decision before combining these items"
						}
						break
					}
					m.Target, m.Scope, m.Change, m.Reason = owner, proof.Scope, proof.Change, proof.Reason
					if item.Incoming {
						m.Outcome = "attach"
						report.Attached++
					} else {
						m.Outcome = "combine"
						report.Combined++
					}
					report.Remaining--
				}
			}
		}
		if m.Outcome == "review" {
			if proofs := direct[id]; m.ReviewTarget == "" && len(proofs) == 1 {
				// This is an evidence link only. Do not select an unverified
				// group representative, change membership or count a reduction.
				m.ReviewTarget = proofs[0].ID
			}
			report.Unresolved++
		}
		if m.Outcome == "unchanged" || m.Outcome == "attach" || m.Outcome == "combine" {
			groups[m.Target] = append(groups[m.Target], id)
			owners[id] = m.Target
		}
		if item.Origin != "" {
			// Its parent already contributes every split to Remaining.
			report.Items--
			report.Remaining--
			report.Changes = append(report.Changes, m)
		} else {
			report.Mapping = append(report.Mapping, m)
		}
	}
	counts := map[string]int{}
	for owner, members := range groups {
		unique := map[string]bool{}
		for _, mid := range members {
			for _, thread := range idx.entries[mid].item.Conversations {
				if thread != "" {
					unique[thread] = true
				}
			}
		}
		counts[owner] = len(unique)
	}
	finish := func(mapping []Mapping) {
		for i, m := range mapping {
			n, ok := counts[m.Target]
			if !ok {
				n = len(idx.entries[m.ID].item.Conversations)
			}
			mapping[i].Conversations = n
		}
		sort.Slice(mapping, func(i, j int) bool { return mapping[i].ID < mapping[j].ID })
	}
	finish(report.Mapping)
	finish(report.Changes)
	return report
}
