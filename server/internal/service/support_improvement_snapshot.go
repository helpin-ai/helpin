package service

import (
	"encoding/json"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/helpin-ai/helpin/server/internal/improvement"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

type ImprovementBaseline struct {
	Open               int                        `json:"open"`
	Visible            int                        `json:"visible"`
	Evidence           int                        `json:"evidence"`
	Signals            int                        `json:"other_signals"`
	Conversations      int                        `json:"conversations"`
	Customers          int                        `json:"known_customers"`
	Analyses           int                        `json:"analyses"`
	RepeatAnalyses     int                        `json:"repeat_analyses"`
	RepeatedEvidence   int                        `json:"repeated_evidence"`
	ExplicitExclusions int                        `json:"explicit_exclusions"`
	Drafts             int                        `json:"drafts"`
	Following          int                        `json:"following"`
	Singletons         int                        `json:"singletons"`
	MissingVectors     int                        `json:"missing_vectors"`
	SplitReviews       int                        `json:"split_reviews"`
	Withheld           *repository.ReplayWithheld `json:"withheld,omitempty"`
	Queue              repository.ReplayQueue     `json:"queue"`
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
	Warning        string     `json:"warning,omitempty"`
}

// ImprovementCitation records when the cited customer turn became available.
// The source excerpt can represent only one of several turns in a thread.
type ImprovementCitation struct {
	ConversationID string    `json:"conversation_id"`
	MessageID      string    `json:"message_id"`
	CustomerAt     time.Time `json:"customer_at"`
}

type ImprovementPreviewItem struct {
	improvement.Item
	Title           string                `json:"title"`
	Sources         []ImprovementSource   `json:"sources,omitempty"`
	Citations       []ImprovementCitation `json:"citations,omitempty"`
	AnalysisIDs     []string              `json:"analysis_ids,omitempty"`
	Following       bool                  `json:"following"`
	Suggestions     int                   `json:"suggestions"`
	ProposalVersion string                `json:"proposal_version,omitempty"`
	Issues          []ImprovementIssue    `json:"issues,omitempty"`
	Published       string                `json:"published_excerpt,omitempty"`
	messages        []improvementMessage
	threadEvidence  map[string][]string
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
	s.baseline = ImprovementBaseline{Open: len(data.Gaps), Evidence: len(data.Evidence), Conversations: len(data.Conversations), Analyses: len(data.Analyses), Queue: data.Queue, Withheld: data.Withheld}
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
			Item:           improvement.Item{ID: g.ID, Scope: improvement.Scope{Workspace: g.WorkspaceID}, Drafts: g.Drafts, Follows: g.Follows},
			threadEvidence: map[string][]string{}, Following: g.Following > 0, Title: improvementExcerpt(g.Title, 200), Suggestions: g.Suggestions,
		}
		if item.Following {
			s.baseline.Following++
		} else {
			s.baseline.Visible++
		}
		s.baseline.Drafts += g.Drafts
		if g.SeparateDecision {
			item.Decisions++
		}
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
				item.Published = improvementPassage(d.Excerpt, item.Title, 1300)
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
		anchors, later := improvementAnalysisAnchors(evidence[g.ID], latest, messages)
		seen := map[string]bool{}
		audiences := map[string]bool{}
		names := map[string]bool{}
		for _, e := range evidence[g.ID] {
			item.Evidence = append(item.Evidence, e.ID)
			parts = append(parts, e.ID, e.CreatedAt, e.ConversationID, e.MessageID)
			if e.ConversationID == nil {
				s.baseline.Signals++
				continue
			}
			id := *e.ConversationID
			item.threadEvidence[id] = append(item.threadEvidence[id], e.ID)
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
			anchor := e
			if original, ok := anchors[id]; ok && later[id] {
				anchor = original
			}
			segment, warning := improvementSegment(messages[id], latest[id], anchor)
			if warning != "" {
				// The thread is readable, but the original range is not reliable.
				// Give reviewers a way back without substituting a later reply.
				item.Hold = "Check the original conversation segment"
				item.Sources = append(item.Sources, ImprovementSource{
					ConversationID: id, DisplayID: c.DisplayID, Channel: c.Channel, Warning: warning,
				})
				collectImprovementNames(names, c, nil)
				continue
			}
			collectImprovementNames(names, c, segment)
			request := firstNonEmptyCoverageString(latest[id].CustomerNeed, item.Title, e.Excerpt)
			source, excerpt := improvementPublicExchange(c, segment, request)
			if len(excerpt) == 1 && standaloneAutomatedMail(messages[id], source) {
				excerpt[0].automatedMail = true
				parts = append(parts, "standalone_automated_mail", source.MessageID)
			}
			for _, m := range segment {
				parts = append(parts, m.ID, m.CreatedAt)
			}
			if source.MessageID == "" {
				item.Hold = "No accessible customer question"
				source.Warning = "No public customer question was found in the linked messages."
			} else if later[id] {
				source.Warning = "This review covers the original request. The conversation includes later activity."
			}
			item.Sources = append(item.Sources, source)
			item.messages = append(item.messages, excerpt...)
			if len(item.Sources) == 1 {
				item.Facts.Question = source.Question
				item.Facts.AIAnswer = source.AIAnswer
				item.Facts.Reply = source.Answer
			}
			if item.Facts.Request == "" {
				// Legacy evidence can be a teammate's answer, email signature
				// or closing acknowledgement. It is not a customer need.
				item.Facts.Request = firstNonEmptyCoverageString(item.Title, source.Question)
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
		redactImprovementNames(&item, names)
		item.Facts = cleanImprovementFacts(item.Facts)
		parts = append(parts, item.Facts, item.Scope, item.messages, item.Sources, item.Hold)
		item.Version = improvement.Fingerprint(parts)
		s.items = append(s.items, item)
	}
	return s
}

const improvementCustomerExcerptLimit = 540

// A delivery flag alone can describe a contact form or a forwarded report.
// Only corroborate an independent automated verdict for a complete,
// standalone email. Inspect the full thread, including later public replies.
func standaloneAutomatedMail(thread []repository.ReplayMessage, source ImprovementSource) bool {
	if source.Channel != "email" || source.MessageID == "" {
		return false
	}
	found := false
	for _, m := range thread {
		if m.MessageType == "system" {
			continue
		}
		if found || !m.AutomatedEmail || m.SenderType != "customer" || m.MessageType != "reply" ||
			m.ID != source.MessageID || len([]rune(m.Content)) > improvementCustomerExcerptLimit ||
			strings.ContainsAny(m.Content, "?？¿؟") || improvementSignature.MatchString(m.Content) ||
			improvementContactFields.MatchString(m.Content) || strings.Contains(source.Question, "…") {
			return false
		}
		found = true
	}
	return found
}

// A teammate reply or resolution can be added well after the analysis,
// even when the thread has been reopened. Keep those signals in the audit,
// but only recover the original exchange from an exact analysis link.
func improvementAnalysisAnchors(evidence []model.SupportGapEvidence, latest map[string]model.SupportCoverageConversationAnalysis, messages map[string][]repository.ReplayMessage) (map[string]model.SupportGapEvidence, map[string]bool) {
	anchors := map[string]model.SupportGapEvidence{}
	later := map[string]bool{}
	for _, e := range evidence {
		id := derefString(e.ConversationID)
		a, ok := latest[id]
		if !ok || a.ID == "" || a.CreatedAt.IsZero() {
			continue
		}
		switch e.EvidenceType {
		case model.SupportCoverageGapSourceDailyConversationAnalysis:
			if e.SourceKey == coverageEvidenceSourceKey(a.ID) {
				anchors[id] = e
			}
		case model.SupportEventHumanReplyAfterAI, model.SupportEventConversationResolved:
			if e.MessageID != nil && slices.ContainsFunc(messages[id], func(m repository.ReplayMessage) bool {
				return m.ID == *e.MessageID && m.CreatedAt.After(a.CreatedAt) && (m.SenderType == "user" || m.SenderType == "agent" || m.MessageType == "system")
			}) {
				later[id] = true
			}
		}
	}
	return anchors, later
}

// Only use public messages available at the time of the observation. The
// preview must never use a later reply to explain the earlier AI decision.
func improvementSegment(all []repository.ReplayMessage, a model.SupportCoverageConversationAnalysis, e model.SupportGapEvidence) ([]repository.ReplayMessage, string) {
	var bounds struct {
		Start string `json:"segment_start_message_id"`
		End   string `json:"segment_end_message_id"`
	}
	if len(a.MaterializationMetadata) > 0 && json.Unmarshal(a.MaterializationMetadata, &bounds) != nil {
		return nil, "The original message range could not be read."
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
			return nil, "The first message for this request is unavailable."
		}
	} else if e.MessageID != nil {
		pos := find(*e.MessageID)
		if pos < 0 {
			return nil, "The linked message was unavailable at the time of this request."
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
			return nil, "The last message for this request is unavailable or out of order."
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
				return nil, "The linked messages span separate resolutions. Check which request this item should cover."
			}
			end = i
			break
		}
	}
	return all[start:end], ""
}

// Public replies can include a sender signature, a greeting or a copied
// contact form. Use display names solely to suppress identifying text.
func collectImprovementNames(names map[string]bool, c repository.ReplayConversation, all []repository.ReplayMessage) {
	add := func(name string) {
		name = strings.TrimSpace(name)
		if len(name) < 3 || len(name) > 160 || len(names) >= 64 {
			return
		}
		switch strings.ToLower(name) {
		case "customer", "visitor", "agent", "support", "admin", "user", "unknown", "system":
			return
		}
		names[name] = true
	}
	add(derefString(c.CustomerName))
	for _, m := range all {
		if m.SenderType != "ai" {
			add(derefString(m.SenderDisplayName))
		}
	}
}

func redactImprovementNames(row *ImprovementPreviewItem, names map[string]bool) {
	if len(names) == 0 {
		return
	}
	patterns := make([]string, 0, len(names))
	for s := range names {
		patterns = append(patterns, regexp.QuoteMeta(s))
	}
	sort.Slice(patterns, func(i, j int) bool {
		if len(patterns[i]) == len(patterns[j]) {
			return patterns[i] < patterns[j]
		}
		return len(patterns[i]) > len(patterns[j])
	})
	// Word edges must work for names outside ASCII too.
	matcher, err := regexp.Compile("(?i)(?:^|[^\\pL\\pN])(" + strings.Join(patterns, "|") + ")($|[^\\pL\\pN])")
	if err != nil {
		row.Hold = "Check sender details"
		return
	}
	mask := func(value *string) {
		if *value == "" {
			return
		}
		spans := matcher.FindAllStringSubmatchIndex(*value, -1)
		for i := len(spans) - 1; i >= 0; i-- {
			a, b := spans[i][2], spans[i][3]
			*value = (*value)[:a] + "[redacted]" + (*value)[b:]
		}
	}
	f := &row.Facts
	for _, s := range []*string{&row.Title, &f.Request, &f.Question, &f.AIAnswer, &f.Reply, &f.Failure, &f.Response, &f.Change, &f.Conditions, &f.Unknowns} {
		mask(s)
	}
	for i := range f.Contrary {
		mask(&f.Contrary[i])
	}
	for i := range row.Sources {
		s := &row.Sources[i]
		mask(&s.Question)
		mask(&s.AIAnswer)
		mask(&s.Answer)
	}
	for i := range row.messages {
		mask(&row.messages[i].Text)
	}
}

// Select the strongest customer turn for this issue, then stop pairing
// replies at the next customer turn. A later question can concern a different
// product or policy even if nobody closed the conversation in between.
func improvementPublicExchange(c repository.ReplayConversation, all []repository.ReplayMessage, request string) (ImprovementSource, []improvementMessage) {
	source := ImprovementSource{ConversationID: c.ID, DisplayID: c.DisplayID, Channel: c.Channel}
	var out []improvementMessage
	focus := coverageSearchObjectTokens(request).strong
	anchor, best := -1, -1
	for _, m := range all {
		sender := m.SenderType
		if sender == "agent" || sender == "user" {
			sender = "teammate"
		}
		if sender != "customer" && sender != "ai" && sender != "teammate" {
			continue
		}
		if m.MessageType != "" && m.MessageType != "reply" {
			continue
		}
		limit := 400
		if sender == "customer" {
			limit = improvementCustomerExcerptLimit
		} else if sender == "ai" {
			limit = 360
		}
		body := improvementPassage(m.Content, request, limit)
		if body == "" {
			continue
		}
		if sender == "customer" {
			terms := coverageSearchObjectTokens(body).strong
			score := 0
			for token := range terms {
				if focus[token] {
					score += 4
				}
			}
			if len(terms) > 1 {
				score++
			}
			if strings.ContainsAny(body, "?？¿") {
				score++
			}
			if score > best {
				best = score
				anchor = len(out)
				source.Question = body
				source.MessageID = m.ID
				source.CustomerAt = &m.CreatedAt
			}
		}
		out = append(out, improvementMessage{at: m.CreatedAt, thread: c.ID, MessageID: m.ID, Role: sender, Text: body, Channel: c.Channel})
	}
	if anchor < 0 {
		return source, nil
	}
	out[anchor].Focus = true
	// Prefer a concrete response to a short acknowledgement or sign-off.
	bestReply := map[string]int{}
	end := min(len(out), anchor+10)
	for _, m := range out[anchor+1 : end] {
		if m.Role == "customer" && (source.AIAnswer != "" || source.Answer != "") {
			break
		}
		if m.Role == "customer" {
			continue
		}
		terms := coverageSearchObjectTokens(m.Text).strong
		score := 1 + min(len(terms), 20)
		for token := range terms {
			if focus[token] {
				score += 10
			}
		}
		if bestReply[m.Role] >= score {
			continue
		}
		bestReply[m.Role] = score
		switch m.Role {
		case "ai":
			source.AIAnswer = m.Text
		case "teammate":
			source.Answer = m.Text
		}
	}
	if len(out) > 10 {
		start := end - 10
		out = out[start : start+10]
	}
	return source, out
}
