// Package improvement compares concrete changes to support behavior. It has
// no database, provider or delivery side effects. Pending observations and
// historical items share the same retrieval and reconciliation policy.
package improvement

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"sort"
	"strings"
	"unicode"
)

const (
	Policy = "same-fix-v4"
	// Keep the normal shortlist small. Allow additional strong or
	// same-conversation evidence so a long thread is not arbitrarily
	// partitioned into groups of six.
	regularLimit      = 5
	Limit             = 16
	MinimumConfidence = .92
)

// Facts is the model-visible description. Keep identity, customer details,
// permissions and private metadata out of the model input.
type Facts struct {
	Request    string   `json:"request"`
	Question   string   `json:"customer_excerpt,omitempty"`
	AIAnswer   string   `json:"ai_excerpt,omitempty"`
	Reply      string   `json:"teammate_excerpt,omitempty"`
	Failure    string   `json:"ai_failure,omitempty"`
	Response   string   `json:"observed_response,omitempty"`
	Missing    string   `json:"missing,omitempty"`
	Change     string   `json:"proposed_change,omitempty"`
	Conditions string   `json:"conditions,omitempty"`
	Source     string   `json:"source,omitempty"`
	Unknowns   string   `json:"unknowns,omitempty"`
	Contrary   []string `json:"other_evidence,omitempty"`
}

// Only use trusted data for hard boundaries. Labels guessed by a model (such
// as "content" versus "action") are evidence for the judge, not access rules.
type Scope struct {
	Workspace   string
	Audience    string
	Product     string
	Entitlement string
	Policy      string
	Permission  string
}

type Item struct {
	ID string `json:"id"`
	// Origin is set only for a proposed part of a multi-request item.
	// Siblings must not be joined back together by a similarity score.
	Origin        string    `json:"origin_id,omitempty"`
	Version       string    `json:"version"`
	Facts         Facts     `json:"facts"`
	Scope         Scope     `json:"-"`
	Vector        []float32 `json:"-"`
	VectorSpace   string    `json:"-"`
	Documents     []string  `json:"documents,omitempty"`
	Conversations []string  `json:"conversations,omitempty"`
	Evidence      []string  `json:"evidence,omitempty"`
	Drafts        int       `json:"drafts,omitempty"`
	Follows       int       `json:"follows,omitempty"`
	Decisions     int       `json:"decisions,omitempty"`
	// Hold records with missing evidence, mixed scope or independent issues.
	Parts     int    `json:"parts,omitempty"`
	Hold      string `json:"hold,omitempty"`
	Exclusion string `json:"exclusion,omitempty"`
	// An observation awaiting attachment has no persistent gap yet.
	Observed int64 `json:"-"`
	Incoming bool  `json:"incoming,omitempty"`
}

func (item Item) OriginalID() string {
	if item.Origin != "" {
		return item.Origin
	}
	return item.ID
}

type Pair struct{ A, B string }

func Key(a, b string) Pair {
	if b < a {
		a, b = b, a
	}
	return Pair{a, b}
}

type Boundaries map[Pair]bool

func (b Boundaries) Allowed(a, c Item) bool {
	x, y := a.Scope, c.Scope
	if a.ID == "" || c.ID == "" || a.ID == c.ID || a.OriginalID() == c.OriginalID() || x.Workspace == "" || x.Workspace != y.Workspace ||
		x.Audience != y.Audience || a.Hold != "" || c.Hold != "" || a.Parts > 1 || c.Parts > 1 || a.Exclusion != "" || c.Exclusion != "" || b[Key(a.ID, c.ID)] || b[Key(a.OriginalID(), c.OriginalID())] {
		return false
	}
	for _, pair := range [][2]string{{x.Product, y.Product}, {x.Entitlement, y.Entitlement}, {x.Policy, y.Policy}, {x.Permission, y.Permission}} {
		if pair[0] != pair[1] && (pair[0] != "" || pair[1] != "") {
			return false
		}
	}
	return true
}

func Fingerprint(input any) string {
	b, err := json.Marshal(input)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func (item Item) fingerprint() string {
	return Fingerprint(struct {
		Item     Item
		Scope    Scope
		Observed int64
	}{item, item.Scope, item.Observed})
}

type Candidate struct {
	ID       string  `json:"id"`
	Origin   string  `json:"origin_id,omitempty"`
	Score    float64 `json:"score"`
	Thread   bool    `json:"same_thread,omitempty"`
	Document bool    `json:"shared_source,omitempty"`
}

type Query struct {
	ID          string      `json:"source_id"`
	Origin      string      `json:"origin_id,omitempty"`
	Candidates  []Candidate `json:"candidates"`
	Fingerprint string      `json:"fingerprint"`
}

type Index struct {
	order   []string
	entries map[string]*entry
	blocked Boundaries
	weights map[string]float64
}

type entry struct {
	item          Item
	terms         map[string]bool
	request       map[string]bool
	requestVolume float64
	ordered       []string
	volume        float64
	norm          float64
	fingerprint   string
}

// NewIndex is immutable for a replay. Feed it a per-workspace snapshot, with
// any accepted or pending findings included before building the shortlist.
func NewIndex(items []Item, blocked Boundaries) (*Index, error) {
	idx := &Index{entries: map[string]*entry{}, blocked: blocked, weights: map[string]float64{}}
	var workspace string
	for _, item := range items {
		if workspace == "" {
			workspace = item.Scope.Workspace
		}
		if workspace == "" || item.Scope.Workspace != workspace || item.ID == "" || idx.entries[item.ID] != nil {
			return nil, errors.New("invalid or duplicate item in improvement snapshot")
		}
		e := &entry{item: item, terms: terms(item.Facts), request: terms(Facts{Request: item.Facts.Request}), fingerprint: item.fingerprint()}
		for _, v := range item.Vector {
			e.norm += float64(v) * float64(v)
		}
		e.norm = math.Sqrt(e.norm)
		idx.entries[item.ID] = e
		idx.order = append(idx.order, item.ID)
		for t := range e.terms {
			idx.weights[t]++
		}
	}
	// Downweight common product names. Rare codes, actions and identifiers
	// are useful even when there is no current embedding for one side.
	for t, count := range idx.weights {
		idx.weights[t] = 1 + math.Log((1+float64(len(items)))/(1+count))
	}
	for _, e := range idx.entries {
		ordered := make([]string, 0, len(e.terms))
		for t := range e.terms {
			ordered = append(ordered, t)
		}
		sort.Strings(ordered)
		e.ordered = ordered
		for _, t := range ordered {
			e.volume += idx.weights[t]
			if e.request[t] {
				e.requestVolume += idx.weights[t]
			}
		}
	}
	sort.Slice(idx.order, func(i, j int) bool {
		a, b := idx.entries[idx.order[i]].item, idx.entries[idx.order[j]].item
		if a.Incoming != b.Incoming {
			return !a.Incoming
		}
		if a.Incoming && a.Observed != b.Observed {
			return a.Observed < b.Observed
		}
		if (a.Origin == "") != (b.Origin == "") {
			return a.Origin == ""
		}
		if protected(a) != protected(b) {
			return protected(a)
		}
		if len(a.Conversations) != len(b.Conversations) {
			return len(a.Conversations) > len(b.Conversations)
		}
		return a.ID < b.ID
	})
	return idx, nil
}

func protected(item Item) bool { return item.Drafts+item.Decisions+item.Follows > 0 }

func terms(f Facts) map[string]bool {
	tokens := strings.FieldsFunc(strings.ToLower(f.Request+" "+f.Change+" "+f.Conditions), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r) && r != '_'
	})
	out := map[string]bool{}
	for _, t := range tokens {
		if len(t) < 3 {
			continue
		}
		switch t {
		case "the", "and", "for", "how", "can", "with", "that", "customers", "customer", "from", "this", "their", "they", "what", "need", "when", "add", "are", "should", "user", "users", "have", "into", "does", "about", "could", "would", "article", "explain", "support", "answer", "documentation", "update", "request", "help", "missing":
			continue
		}
		out[t] = true
	}
	return out
}

func intersects(a, b []string) bool {
	for _, x := range a {
		if x != "" && slices.Contains(b, x) {
			return true
		}
	}
	return false
}

func (idx *Index) rank(a, b *entry) (Candidate, bool) {
	if !idx.blocked.Allowed(a.item, b.item) || a.item.Incoming && b.item.Observed > a.item.Observed {
		return Candidate{}, false
	}
	sameThread := intersects(a.item.Conversations, b.item.Conversations)
	sharedSource := intersects(a.item.Documents, b.item.Documents)
	cosine := 0.0
	if a.norm > 0 && b.norm > 0 && len(a.item.Vector) == len(b.item.Vector) && a.item.VectorSpace != "" && a.item.VectorSpace == b.item.VectorSpace {
		for i, v := range a.item.Vector {
			cosine += float64(v) * float64(b.item.Vector[i])
		}
		cosine = math.Min(1, math.Max(0, cosine/(a.norm*b.norm)))
	}
	common, weight := 0, 0.0
	requestHits, requestWeight := 0, 0.0
	for _, t := range a.ordered {
		if b.terms[t] {
			common++
			weight += idx.weights[t]
			if a.request[t] && b.request[t] {
				requestHits++
				requestWeight += idx.weights[t]
			}
		}
	}
	overlap := 0.0
	if common > 0 {
		overlap = weight / math.Sqrt(a.volume*b.volume)
	}
	// A long proposed fix can dilute an otherwise strong overlap in
	// the customer requests. Give that signal its own normalization.
	requestOverlap := 0.0
	if requestHits >= 2 {
		requestOverlap = requestWeight / math.Sqrt(a.requestVolume*b.requestVolume)
	}
	exact := strings.TrimSpace(a.item.Facts.Request) != "" && strings.EqualFold(strings.TrimSpace(a.item.Facts.Request), strings.TrimSpace(b.item.Facts.Request))
	if !sameThread && !exact && cosine < .64 && overlap < .34 && requestOverlap < .42 && !(sharedSource && (overlap >= .09 || cosine >= .45)) {
		return Candidate{}, false
	}
	score := .60*cosine + .23*overlap + .17*requestOverlap
	if sharedSource {
		score += .05
	}
	if exact {
		score += .36
	}
	if sameThread {
		score += 2
	}
	return Candidate{ID: b.item.ID, Origin: b.item.Origin, Score: math.Round(score*1e6) / 1e6, Thread: sameThread, Document: sharedSource}, true
}

// Queries considers each unordered pair at most once. Processing priority is
// independent of arrival order. Only earlier items may become the canonical ID.
func (idx *Index) Queries() []Query {
	return idx.queries(false)
}

// Arrivals replays a withheld observation against earlier evidence. Established
// records can be proposed as a destination but never merged in this run.
func (idx *Index) Arrivals() []Query { return idx.queries(true) }

func (idx *Index) queries(onlyIncoming bool) []Query {
	var queries []Query
	for i, id := range idx.order {
		source := idx.entries[id]
		if onlyIncoming && !source.item.Incoming {
			continue
		}
		var candidates []Candidate
		for _, other := range idx.order[:i] {
			if c, ok := idx.rank(source, idx.entries[other]); ok {
				candidates = append(candidates, c)
			}
		}
		if len(candidates) == 0 {
			continue
		}
		sort.SliceStable(candidates, func(i, j int) bool {
			if candidates[i].Score == candidates[j].Score {
				return candidates[i].ID < candidates[j].ID
			}
			return candidates[i].Score > candidates[j].Score
		})
		// One ordered query includes all close predecessors up to a hard
		// limit. Additional weak topic neighbours cannot fill those slots.
		keep := min(regularLimit, len(candidates))
		for keep < min(len(candidates), Limit) && (candidates[keep].Thread || candidates[keep].Score >= .72) {
			keep++
		}
		candidates = candidates[:keep]
		q := Query{ID: id, Origin: source.item.Origin, Candidates: candidates}
		q.Fingerprint = idx.queryHash(q)
		queries = append(queries, q)
	}
	return queries
}

func (idx *Index) queryHash(q Query) string {
	a := idx.entries[q.ID]
	if a == nil || a.item.Origin != q.Origin || len(q.Candidates) == 0 || len(q.Candidates) > Limit {
		return ""
	}
	hashes := []string{Policy, a.fingerprint}
	seen := map[string]bool{}
	for _, c := range q.Candidates {
		b := idx.entries[c.ID]
		if b == nil || b.item.Origin != c.Origin || seen[c.ID] || !idx.blocked.Allowed(a.item, b.item) || a.item.Incoming && b.item.Observed > a.item.Observed {
			return ""
		}
		seen[c.ID] = true
		hashes = append(hashes, b.fingerprint)
	}
	return Fingerprint(hashes)
}

func (idx *Index) Inputs(q Query) (Item, []Item, error) {
	if q.Fingerprint == "" || q.Fingerprint != idx.queryHash(q) {
		return Item{}, nil, errors.New("improvement comparison changed")
	}
	candidates := make([]Item, 0, len(q.Candidates))
	for _, c := range q.Candidates {
		candidates = append(candidates, idx.entries[c.ID].item)
	}
	return idx.entries[q.ID].item, candidates, nil
}
