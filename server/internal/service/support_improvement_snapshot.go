package service

import (
	"encoding/json"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/helpin-ai/helpin/server/internal/improvement"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

type ImprovementBaseline struct {
	Open               int                    `json:"open"`
	Visible            int                    `json:"visible"`
	Evidence           int                    `json:"evidence"`
	Signals            int                    `json:"other_signals"`
	Conversations      int                    `json:"conversations"`
	Customers          int                    `json:"known_customers"`
	Analyses           int                    `json:"analyses"`
	RepeatAnalyses     int                    `json:"repeat_analyses"`
	RepeatedEvidence   int                    `json:"repeated_evidence"`
	ExplicitExclusions int                    `json:"explicit_exclusions"`
	Drafts             int                    `json:"drafts"`
	Following          int                    `json:"following"`
	Singletons         int                    `json:"singletons"`
	MissingVectors     int                    `json:"missing_vectors"`
	SplitReviews       int                    `json:"split_reviews"`
	Queue              repository.ReplayQueue `json:"queue"`
}

type ImprovementSource struct {
	ConversationID string     `json:"conversation_id"`
	DisplayID      int        `json:"display_id"`
	MessageID      string     `json:"message_id,omitempty"`
	CustomerAt     *time.Time `json:"customer_at,omitempty"`
	Question       string     `json:"question,omitempty"`
	AIAnswer       string     `json:"ai_answer,omitempty"`
	Answer         string     `json:"answer,omitempty"`
	Channel        string     `json:"channel"`
}

type ImprovementPreviewItem struct {
	improvement.Item
	Title           string              `json:"title"`
	Sources         []ImprovementSource `json:"sources,omitempty"`
	AnalysisIDs     []string            `json:"analysis_ids,omitempty"`
	Following       bool                `json:"following"`
	Suggestions     int                 `json:"suggestions"`
	ProposalVersion string              `json:"proposal_version,omitempty"`
	Issues          []ImprovementIssue  `json:"issues,omitempty"`
	Published       string              `json:"published_excerpt,omitempty"`
	messages        []improvementMessage
}

type improvementSnapshot struct {
	baseline ImprovementBaseline
	items    []ImprovementPreviewItem
	blocked  improvement.Boundaries
}

// Build the same representation for a full replay and a single refreshed
// shortlist. Ordering and hashes never depend on database scan order.
func buildImprovementSnapshot(data repository.ReplayInput) improvementSnapshot {
	s := improvementSnapshot{blocked: improvement.Boundaries{}, items: make([]ImprovementPreviewItem, 0, len(data.Gaps))}
	s.baseline = ImprovementBaseline{Open: len(data.Gaps), Evidence: len(data.Evidence), Conversations: len(data.Conversations), Analyses: len(data.Analyses), Queue: data.Queue}
	evidence := map[string][]model.SupportGapEvidence{}
	analyses := map[string][]model.SupportCoverageConversationAnalysis{}
	threads := map[string]repository.ReplayConversation{}
	messages := map[string][]repository.ReplayMessage{}
	docs := map[string][]repository.ReplayArticle{}
	fixes := map[string][]model.SupportCoverageRecommendation{}
	known := map[string]bool{}
	for _, c := range data.Conversations {
		threads[c.ID] = c
		if c.CRMContactID != nil && *c.CRMContactID != "" {
			known[*c.CRMContactID] = true
		}
	}
	s.baseline.Customers = len(known)
	for _, e := range data.Evidence {
		evidence[e.GapID] = append(evidence[e.GapID], e)
	}
	for _, m := range data.Messages {
		messages[m.ConversationID] = append(messages[m.ConversationID], m)
	}
	analyzed := map[string]bool{}
	for _, a := range data.Analyses {
		if a.GapID == nil {
			continue
		}
		if analyzed[a.ConversationID] {
			s.baseline.RepeatAnalyses++
		}
		analyzed[a.ConversationID] = true
		analyses[*a.GapID] = append(analyses[*a.GapID], a)
	}
	for _, f := range data.Recommendations {
		fixes[f.GapID] = append(fixes[f.GapID], f)
	}
	for _, article := range data.Articles {
		docs[article.GapID] = append(docs[article.GapID], article)
	}
	for _, p := range data.Exclusions {
		if p.DecidedBy != nil {
			s.blocked[improvement.Key(p.GapAID, p.GapBID)] = true
			s.baseline.ExplicitExclusions++
		}
	}
	for _, g := range data.Gaps {
		item := ImprovementPreviewItem{
			Item:      improvement.Item{ID: g.ID, Scope: improvement.Scope{Workspace: g.WorkspaceID}, Drafts: g.Drafts, Follows: g.Follows},
			Following: g.Following > 0, Title: improvementExcerpt(g.Title, 200), Suggestions: g.Suggestions,
		}
		if item.Following {
			s.baseline.Following++
		} else {
			s.baseline.Visible++
		}
		s.baseline.Drafts += g.Drafts
		if g.StatusChangedBy != nil || g.IssueResolved != nil || g.Suggestions > g.Drafts {
			item.Decisions++
		}
		var meta struct {
			Split bool `json:"split_review_needed"`
		}
		_ = json.Unmarshal(g.Metadata, &meta)
		if meta.Split {
			s.baseline.SplitReviews++
			item.Hold = "Check independent requests before combining"
		}
		if g.EmbeddingProvider == coverageEmbeddingProviderName && g.EmbeddingVersion == coverageGapEmbeddingVersion && g.EmbeddingDimensions > 0 {
			if v := coverageParseVectorLiteral(g.Embedding); len(v) == g.EmbeddingDimensions {
				item.Vector = v
				item.VectorSpace = strings.Join([]string{g.EmbeddingProvider, g.EmbeddingModel, g.EmbeddingVersion}, ":")
			}
		}
		if len(item.Vector) == 0 {
			s.baseline.MissingVectors++
		}
		parts := []any{improvement.Policy, g.ID, g.UpdatedAt, g.Title, g.EmbeddingTextHash, g.Status, g.Drafts, g.Follows, g.Suggestions}
		// Prefer a verified primary document over an arbitrary linked article.
		if len(docs[g.ID]) > 1 && len(fixes[g.ID]) > 0 {
			target := derefString(fixes[g.ID][0].TargetID)
			if pos := slices.IndexFunc(docs[g.ID], func(d repository.ReplayArticle) bool { return d.DocumentID == target }); pos > 0 {
				docs[g.ID][0], docs[g.ID][pos] = docs[g.ID][pos], docs[g.ID][0]
			}
		}
		for _, d := range docs[g.ID] {
			item.Documents = append(item.Documents, d.DocumentID)
			if item.Facts.Source == "" {
				item.Facts.Source = improvementExcerpt(d.Title, 140)
				item.Published = improvementExcerpt(d.Excerpt, 1300)
			}
			parts = append(parts, d)
		}
		for _, rec := range fixes[g.ID] {
			parts = append(parts, rec.ID, rec.UpdatedAt)
			if item.Facts.Change == "" {
				item.Facts.Change = rec.SuggestedChange
			}
		}
		item.Facts.Missing = firstNonEmptyCoverageString(g.FailureMode, g.GapCategory, g.GapKind)
		byThread := map[string]bool{}
		latest := map[string]model.SupportCoverageConversationAnalysis{}
		for _, a := range analyses[g.ID] {
			item.AnalysisIDs = append(item.AnalysisIDs, a.ID)
			parts = append(parts, a.ID, a.TranscriptHash, a.UpdatedAt)
			if byThread[a.ConversationID] {
				continue
			}
			byThread[a.ConversationID] = true
			latest[a.ConversationID] = a
			if item.Facts.Request == "" {
				item.Facts.Request = a.CustomerNeed
				item.Facts.Failure = a.AIFailure
				item.Facts.Response = a.HumanResolution
				if item.Facts.Change == "" {
					var raw CoverageConversationAnalysisResult
					if json.Unmarshal(a.RawOutput, &raw) == nil {
						for _, rec := range raw.RecommendedFixes {
							if item.Facts.Change == "" || rec.Priority == model.SupportCoverageRecommendationPriorityPrimary {
								item.Facts.Change = rec.SuggestedChange
							}
						}
					}
				}
			} else if a.CustomerNeed != item.Facts.Request {
				item.Facts.Contrary = append(item.Facts.Contrary, a.CustomerNeed+" "+a.AIFailure)
			}
		}
		seen := map[string]bool{}
		audiences := map[string]bool{}
		for _, e := range evidence[g.ID] {
			item.Evidence = append(item.Evidence, e.ID)
			parts = append(parts, e.ID, e.CreatedAt, e.ConversationID, e.MessageID)
			if e.ConversationID == nil {
				s.baseline.Signals++
				continue
			}
			id := *e.ConversationID
			c, ok := threads[id]
			if !ok {
				item.Hold = "Source unavailable"
				continue
			}
			if e.MessageID != nil && !slices.ContainsFunc(messages[id], func(m repository.ReplayMessage) bool { return m.ID == *e.MessageID }) {
				item.Hold = "A linked message is unavailable"
			}
			if seen[id] {
				s.baseline.RepeatedEvidence++
				continue
			}
			seen[id] = true
			audiences[derefString(c.MailboxID)] = true
			item.Conversations = append(item.Conversations, id)
			segment, ok := improvementSegment(messages[id], latest[id], e)
			if !ok {
				item.Hold = "Check the original conversation segment"
				continue
			}
			source, excerpt := improvementPublicExchange(c, segment)
			for _, m := range segment {
				parts = append(parts, m.ID, m.CreatedAt)
			}
			if source.MessageID == "" {
				item.Hold = "No accessible customer question"
			}
			item.Sources = append(item.Sources, source)
			item.messages = append(item.messages, excerpt...)
			if len(item.Sources) == 1 {
				item.Facts.Question = source.Question
				item.Facts.AIAnswer = source.AIAnswer
				item.Facts.Reply = source.Answer
			}
			if item.Facts.Request == "" {
				item.Facts.Request = firstNonEmptyCoverageString(e.Excerpt, source.Question)
			}
			if item.Facts.Response == "" {
				item.Facts.Response = source.Answer
			}
			if len(item.Sources) > 1 && !byThread[id] && source.Question != "" {
				item.Facts.Contrary = append(item.Facts.Contrary, source.Question)
			}
		}
		if len(item.Conversations) == 1 {
			s.baseline.Singletons++
		}
		if len(item.Conversations) == 0 {
			item.Hold = "No conversation evidence"
		}
		if len(audiences) > 1 {
			item.Hold = "Check different inbox audiences"
		}
		if len(item.Facts.Contrary) > 3 {
			item.Hold = "Review all differing requests"
		}
		audience := make([]string, 0, len(audiences))
		for id := range audiences {
			audience = append(audience, id)
		}
		sort.Strings(audience)
		item.Scope.Audience = strings.Join(audience, ",")
		item.Facts.Request = firstNonEmptyCoverageString(item.Facts.Request, item.Title)
		item.Facts = cleanImprovementFacts(item.Facts)
		parts = append(parts, item.Facts, item.Scope, item.messages, item.Sources, item.Hold)
		item.Version = improvement.Fingerprint(parts)
		s.items = append(s.items, item)
	}
	return s
}

// Only use public messages available at the time of the observation. The
// preview must never use a later reply to explain the earlier AI decision.
func improvementSegment(all []repository.ReplayMessage, a model.SupportCoverageConversationAnalysis, e model.SupportGapEvidence) ([]repository.ReplayMessage, bool) {
	var bounds struct {
		Start string `json:"segment_start_message_id"`
		End   string `json:"segment_end_message_id"`
	}
	if len(a.MaterializationMetadata) > 0 && json.Unmarshal(a.MaterializationMetadata, &bounds) != nil {
		return nil, false
	}
	// A repeated analysis may legitimately add messages to the same observation.
	at := a.CreatedAt
	if at.IsZero() {
		at = e.CreatedAt
	}
	cut := sort.Search(len(all), func(i int) bool { return !at.IsZero() && all[i].CreatedAt.After(at) })
	all = all[:cut]
	find := func(id string) int {
		return slices.IndexFunc(all, func(m repository.ReplayMessage) bool { return m.ID == id })
	}
	start, end := 0, len(all)
	if bounds.Start != "" {
		start = find(bounds.Start)
		if start < 0 {
			return nil, false
		}
	} else if e.MessageID != nil {
		pos := find(*e.MessageID)
		if pos < 0 {
			return nil, false
		}
		for k := pos - 1; k >= 0; k-- {
			if all[k].MessageType == "system" {
				start = k + 1
				break
			}
		}
	}
	if bounds.End != "" {
		last := find(bounds.End)
		if last < start {
			return nil, false
		}
		end = last + 1
	} else if bounds.Start == "" && e.MessageID == nil {
		for end > start && all[end-1].MessageType == "system" {
			end--
		}
		for k := end - 1; k >= start; k-- {
			if all[k].MessageType == "system" {
				start = k + 1
				break
			}
		}
	}
	for i := start; i < end; i++ {
		if all[i].MessageType == "system" {
			if bounds.End != "" && i != end-1 {
				return nil, false
			}
			end = i
			break
		}
	}
	return all[start:end], true
}

func improvementPublicExchange(c repository.ReplayConversation, all []repository.ReplayMessage) (ImprovementSource, []improvementMessage) {
	source := ImprovementSource{ConversationID: c.ID, DisplayID: c.DisplayID, Channel: c.Channel}
	var out []improvementMessage
	for _, m := range all {
		body := improvementExcerpt(normalizeCoverageTranscriptContent(m.Content), 440)
		if body == "" {
			continue
		}
		sender := m.SenderType
		if sender == "agent" || sender == "user" {
			sender = "teammate"
		}
		if sender == "customer" {
			if source.MessageID == "" {
				source.MessageID = m.ID
				source.Question = body
			}
			source.CustomerAt = &m.CreatedAt
		}
		if sender == "ai" && source.MessageID != "" {
			source.AIAnswer = body
		}
		if sender == "teammate" && source.MessageID != "" {
			source.Answer = body
		}
		out = append(out, improvementMessage{MessageID: m.ID, Role: sender, Text: body, Channel: c.Channel})
	}
	if len(out) > 10 {
		anchor := slices.IndexFunc(out, func(m improvementMessage) bool { return m.Role == "customer" })
		if anchor >= 0 && anchor < len(out)-8 {
			out = append(append([]improvementMessage{}, out[anchor:min(anchor+2, len(out)-8)]...), out[len(out)-8:]...)
		} else {
			out = out[len(out)-10:]
		}
	}
	return source, out
}
