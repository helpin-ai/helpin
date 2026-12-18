package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/improvement"
	"github.com/helpin-ai/helpin/server/internal/llm"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

// ImprovementReplay exposes only snapshot reads and isolated evaluations.
// It intentionally has no API for changing an improvement or sending a reply.
type ImprovementReplay struct {
	repo     *repository.SupportCoverageRepository
	provider llm.Provider
}

func (s *SupportCoverageService) CanReadImprovement(ctx context.Context, actor authorization.Actor, gapID, suggestionID string) (bool, error) {
	return s.coverageRepo.CanReadImprovement(ctx, actor, gapID, suggestionID)
}

func NewImprovementReplay(repo *repository.SupportCoverageRepository, provider llm.Provider) *ImprovementReplay {
	return &ImprovementReplay{repo: repo, provider: provider}
}

var (
	ErrImprovementChanged = errors.New("improvement evidence changed")
	ErrImprovementBusy    = errors.New("improvement evaluation in progress")
	ErrImprovementInvalid = errors.New("invalid improvement evaluation")
)

type ImprovementCheck struct {
	Kind   string            `json:"kind"`
	Query  improvement.Query `json:"query"`
	Budget int64             `json:"budget_microusd"`
}

type ImprovementCheckResult struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
	improvement.Assessment
	Extraction *ImprovementExtraction      `json:"extraction,omitempty"`
	Baseline   *ImprovementBaselineVerdict `json:"baseline,omitempty"`
	Proposal   *ImprovementProposal        `json:"proposal,omitempty"`
	Cached     bool                        `json:"cached,omitempty"`
}

// This identifies the report logic separately from the paid model
// inputs. Replaying a presentation or reconciliation change must reuse
// identical assessments while still producing a distinct snapshot ID.
const improvementReportVersion = "review-v3"

type ImprovementPreview struct {
	ReportVersion    string                              `json:"report_version"`
	RetainedUsage    *repository.RetainedEvaluationUsage `json:"retained_usage,omitempty"`
	Policy           string                              `json:"policy"`
	Revision         string                              `json:"revision"`
	CapturedAt       time.Time                           `json:"captured_at"`
	Baseline         ImprovementBaseline                 `json:"baseline"`
	Items            []ImprovementPreviewItem            `json:"items"`
	Changes          []ImprovementPreviewItem            `json:"changes,omitempty"`
	Analyses         []improvement.Query                 `json:"analyses"`
	Arrivals         []improvement.Query                 `json:"arrivals"`
	AttachmentReport improvement.Report                  `json:"attachment_report"`
	Comparisons      []improvement.Query                 `json:"comparisons"`
	Results          []ImprovementCheckResult            `json:"results"`
	Report           improvement.Report                  `json:"report"`
}

type previewRun struct {
	*ImprovementPreview
	index    *improvement.Index
	arrivals *improvement.Index
	byID     map[string]*ImprovementPreviewItem
}

func (s *ImprovementReplay) read(ctx context.Context, a authorization.Actor, keys []string) (map[string]ImprovementCheckResult, error) {
	cached, err := s.repo.ReadEvaluations(ctx, a, improvement.Policy, keys)
	if err != nil {
		return nil, err
	}
	out := map[string]ImprovementCheckResult{}
	for _, row := range cached {
		var v ImprovementCheckResult
		if err := json.Unmarshal(row.Result, &v); err != nil || v.Fingerprint != row.Fingerprint {
			return nil, errors.New("invalid cached comparison")
		}
		if v.Baseline != nil {
			// Reconstruct the prior decision threshold on older receipts.
			v.Baseline.Decided = v.Baseline.Confidence >= coverageJudgeMinConfidence && v.Baseline.Confidence <= 1
		}
		v.Cached = true
		out[row.Fingerprint] = v
	}
	return out, nil
}

func (s *ImprovementReplay) prepare(ctx context.Context, a authorization.Actor, ids []string) (*previewRun, error) {
	data, err := s.repo.ReadImprovementReplay(ctx, a, ids)
	if err != nil {
		return nil, err
	}
	snap := buildImprovementSnapshot(data)
	if len(ids) > 0 && len(snap.items) != len(ids) {
		return nil, ErrImprovementChanged
	}
	run := &previewRun{ImprovementPreview: &ImprovementPreview{
		ReportVersion: improvementReportVersion, Policy: improvement.Policy, CapturedAt: time.Now().UTC(), Baseline: snap.baseline, Items: snap.items,
		Analyses: []improvement.Query{}, Results: []ImprovementCheckResult{},
	}, byID: make(map[string]*ImprovementPreviewItem, len(snap.items))}
	keys := make([]string, 0, len(run.Items))
	for _, item := range run.Items {
		if item.Hold != "" || item.Exclusion != "" {
			continue
		}
		key := extractionKey(item)
		keys = append(keys, key)
		run.Analyses = append(run.Analyses, improvement.Query{ID: item.ID, Fingerprint: key})
	}
	cached, err := s.read(ctx, a, keys)
	if err != nil {
		return nil, err
	}
	items := make([]improvement.Item, 0, len(run.Items))
	versions := []string{improvement.Policy, improvementReportVersion}
	for i := range run.Items {
		row := &run.Items[i]
		run.byID[row.ID] = row
		versions = append(versions, row.ID, row.Version)
		if result, ok := cached[extractionKey(*row)]; ok {
			run.Results = append(run.Results, result)
			if result.Error != "" || result.Extraction == nil {
				row.Hold = "Analysis unavailable"
			} else {
				applyImprovementExtraction(row, *result.Extraction)
			}
		}
		if row.Hold == "" && row.Exclusion == "" {
			row.ProposalVersion = proposalKey(*row)
		}
		items = append(items, row.Item)
		run.Changes = append(run.Changes, improvementParts(*row)...)
	}
	for i := range run.Changes {
		child := &run.Changes[i]
		run.byID[child.ID] = child
		items = append(items, child.Item)
	}
	// A reviewer decision changes the snapshot even if no text was edited.
	for _, p := range data.Exclusions {
		if p.DecidedBy != nil {
			versions = append(versions, p.GapAID, p.GapBID, p.DecidedAt.UTC().Format(time.RFC3339Nano))
		}
	}
	run.Revision = improvement.Fingerprint(versions)
	run.index, err = improvement.NewIndex(items, snap.blocked)
	if err != nil {
		return nil, err
	}
	// The separate arrival simulation treats each unreviewed singleton as
	// an incoming observation. Only evidence already seen at that time may
	// be its destination. This never contributes to the backlog reduction.
	for i := range items {
		it := &items[i]
		row := run.byID[it.ID]
		it.Observed, row.Citations = arrivalEvidence(row)
		if it.Observed == 0 {
			it.Hold = "No customer message time"
		}
		it.Incoming = len(it.Conversations) == 1 && it.Drafts+it.Follows+it.Decisions == 0 && it.Observed != 0
	}
	run.arrivals, err = improvement.NewIndex(items, snap.blocked)
	return run, err
}

// Include the timestamps that actually determine availability in the private
// report. An observation can depend on a later clarification even when the
// representative question came first. Never return the raw transcript.
func arrivalEvidence(row *ImprovementPreviewItem) (int64, []ImprovementCitation) {
	var observed int64
	for _, source := range row.Sources {
		if source.CustomerAt != nil {
			observed = max(observed, source.CustomerAt.UnixMicro())
		}
	}
	var citations []ImprovementCitation
	if len(row.Issues) == 0 {
		return observed, nil
	}
	cited := make(map[string]bool)
	for _, issue := range row.Issues {
		for _, id := range issue.MessageIDs {
			cited[id] = true
		}
	}
	for _, m := range row.messages {
		if m.Role != "customer" || m.at.IsZero() || !cited[m.MessageID] || !slices.Contains(row.Conversations, m.thread) {
			continue
		}
		delete(cited, m.MessageID)
		observed = max(observed, m.at.UnixMicro())
		citations = append(citations, ImprovementCitation{ConversationID: m.thread, MessageID: m.MessageID, CustomerAt: m.at})
	}
	return observed, citations
}

// Preview never starts a model, creates a draft or touches shared evidence.
// A repeated read with identical inputs reuses already validated decisions.
func (s *ImprovementReplay) Preview(ctx context.Context, a authorization.Actor) (*ImprovementPreview, error) {
	run, err := s.prepare(ctx, a, nil)
	if err != nil {
		return nil, err
	}
	run.Comparisons = run.index.Queries()
	run.Arrivals = run.arrivals.Arrivals()
	keys := []string{}
	for _, q := range run.Comparisons {
		keys = append(keys, q.Fingerprint, baselineKey(q))
	}
	for _, q := range run.Arrivals {
		keys = append(keys, q.Fingerprint)
	}
	for _, rows := range [][]ImprovementPreviewItem{run.Items, run.Changes} {
		for _, item := range rows {
			if item.ProposalVersion != "" {
				keys = append(keys, item.ProposalVersion)
			}
		}
	}
	cached, err := s.read(ctx, a, keys)
	if err != nil {
		return nil, err
	}
	evaluated := map[string]improvement.Assessment{}
	for _, key := range keys {
		if result, ok := cached[key]; ok {
			run.Results = append(run.Results, result)
			if result.Kind == "compare" || result.Kind == "attach" {
				evaluated[key] = result.Assessment
			}
		}
	}
	run.Report = run.index.Reconcile(run.Comparisons, evaluated)
	run.AttachmentReport = run.arrivals.Reconcile(run.Arrivals, evaluated)
	for _, report := range []improvement.Report{run.Report, run.AttachmentReport} {
		if len(report.Mapping) != len(run.Items) || len(report.Changes) != len(run.Changes) || report.Items != len(run.Items) || report.Remaining+report.Combined+report.Attached+report.Excluded != len(run.Items)+report.Additional {
			return nil, errors.New("unreconciled improvement snapshot")
		}
	}
	run.RetainedUsage, err = s.repo.RetainedEvaluationUsage(ctx, a, run.Policy)
	if err != nil {
		return nil, err
	}
	return run.ImprovementPreview, nil
}

// Check re-reads only the requested membership. The client can select IDs but
// never supply model text, choose a provider or override an access boundary.
func (s *ImprovementReplay) Check(ctx context.Context, a authorization.Actor, request ImprovementCheck) (ImprovementCheckResult, error) {
	q := request.Query
	result := ImprovementCheckResult{Kind: request.Kind, ID: q.ID}
	if q.ID == "" || len(q.Fingerprint) != 64 || len(q.Candidates) > improvement.Limit || request.Budget <= 0 || request.Budget > 1000000 {
		return result, ErrImprovementInvalid
	}
	// Virtual IDs never go to SQL. Resolve every candidate from its
	// authorized original, then verify both IDs against the rebuilt index.
	ids := []string{firstNonEmptyCoverageString(q.Origin, q.ID)}
	seen := map[string]bool{q.ID: true}
	for _, c := range q.Candidates {
		if c.ID == "" || seen[c.ID] {
			return result, ErrImprovementInvalid
		}
		seen[c.ID] = true
		id := firstNonEmptyCoverageString(c.Origin, c.ID)
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	run, err := s.prepare(ctx, a, ids)
	if err != nil {
		return result, err
	}
	source := run.byID[q.ID]
	if source == nil || source.Origin != q.Origin {
		return result, ErrImprovementChanged
	}
	switch request.Kind {
	case "analyze":
		if len(q.Candidates) != 0 || q.Origin != "" || q.Fingerprint != extractionKey(*source) {
			return result, ErrImprovementChanged
		}
		result.Fingerprint = q.Fingerprint
	case "compare", "baseline", "attach":
		if request.Kind == "attach" {
			run.index = run.arrivals
			if incoming, _, err := run.index.Inputs(q); err != nil || !incoming.Incoming {
				return result, ErrImprovementChanged
			}
		}
		if _, _, err := run.index.Inputs(q); err != nil {
			return result, ErrImprovementChanged
		}
		result.Fingerprint = q.Fingerprint
		if request.Kind == "baseline" {
			result.Fingerprint = baselineKey(q)
		}
	case "propose":
		if len(q.Candidates) != 0 || source.Hold != "" || source.Exclusion != "" || q.Fingerprint != source.ProposalVersion {
			return result, ErrImprovementChanged
		}
		result.Fingerprint = proposalKey(*source)
	default:
		return result, ErrImprovementInvalid
	}
	if prior, err := s.read(ctx, a, []string{result.Fingerprint}); err != nil {
		return result, err
	} else if v, ok := prior[result.Fingerprint]; ok {
		return v, nil
	}
	if request.Kind == "analyze" && (source.Hold != "" || source.Exclusion != "") {
		return result, ErrImprovementChanged
	}
	lease, err := s.repo.ClaimEvaluation(ctx, a, improvement.Policy, result.Fingerprint)
	if err != nil {
		return result, err
	}
	if lease == "" {
		return result, ErrImprovementBusy
	}
	budget := &CompletionBudget{RemainingMicrousd: request.Budget}
	judge := improvementJudge{provider: s.provider, budget: budget, lease: lease}
	switch request.Kind {
	case "analyze":
		extraction, usage, failure := judge.extract(ctx, *source)
		result.Usage, result.Error = usage, failure
		if failure == "" {
			result.Extraction = &extraction
		}
	case "compare", "attach":
		result.Assessment = judge.assess(ctx, run.index, q)
	case "baseline":
		result.Baseline, result.Usage, result.Error = judge.baseline(ctx, run.index, q)
	case "propose":
		result.Proposal, result.Usage, result.Error = judge.propose(ctx, *source)
	}
	// Finish the receipt even if a browser disconnects during completion.
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 4*time.Second)
	defer cancel()
	payload, err := json.Marshal(result)
	if err != nil {
		return result, err
	}
	if err := s.repo.SaveEvaluation(saveCtx, a, improvement.Policy, result.Fingerprint, lease, payload, result.Error); err != nil {
		return result, fmt.Errorf("save private evaluation: %w", err)
	}
	return result, nil
}
