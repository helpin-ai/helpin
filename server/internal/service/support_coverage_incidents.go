package service

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/helpin-ai/helpin/server/internal/model"
)

const coverageOutcomeInstruction = `An unsolicited editorial placement or backlink pitch remains cold outreach after an automated reply, a follow-up or a price question. Preserve genuine support and evaluation of the workspace's own offerings.
Prefer the latest confirmed product behavior over an earlier workaround. related_task_completed means a linked task matching this report was completed after the customer wrote. It is supporting evidence only. A closed task, a resolved conversation, a promise or a workaround cannot establish that a fix shipped. If a teammate confirms the product fix and no later report contradicts it, do not recommend implementing the same fix again or documenting the obsolete workaround. Preserve independent gaps such as missing troubleshooting guidance, inaccurate AI answers or a recurrence after the fix. `

var errCoverageIncidentContext = errors.New("load coverage incident context")

type coverageIncident struct {
	customerAt time.Time
	report     string
	deployment string
	taskCodes  []string
}

// Only the last public teammate response after the customer's last message
// can confirm a shipped fix locally. Ambiguous or mixed outcomes are left to
// the analyzer with the full public exchange.
func coverageIncidentFrom(messages []CoverageConversationMessage) coverageIncident {
	var incident coverageIncident
	for _, m := range messages {
		switch m.SenderType {
		case "customer":
			incident = coverageIncident{customerAt: m.CreatedAt, report: m.Content}
		case "user":
			body := " " + strings.ToLower(strings.ReplaceAll(m.Content, "’", "'"))
			incident.deployment = ""
			if !incident.customerAt.IsZero() && m.CreatedAt.After(incident.customerAt) &&
				containsCoveragePhrase(body, "we've deployed a fix", "we deployed a fix", "we have deployed a fix",
					"we've released a fix", "we released a fix", "we have released a fix", "fix is now live",
					"fix has been deployed", "fix has been released", "we've fixed the bug", "we have fixed the bug",
					"this issue has been fixed", "the issue is now fixed") &&
				!containsCoveragePhrase(body, "not ", "n't ", " still ", " but ", "however", "partial", "workaround",
					"staging", "test environment", " if ", " once ", " when ", "pending", "?", "forwarded message",
					"wrote:", "revert", "rolled back", "didn't", "remains", "another issue", "unrelated") {
				incident.deployment = body
			}
		}
	}
	return incident
}

// A title is only inspected locally. A generic HTTP status or an account
// number alone is too weak to associate a private task with a public issue.
func (incident *coverageIncident) matchTasks(titles []string) bool {
	codes := coverageIncidentKeys(incident.report)
	reportPhrases := coveragePhrases(incident.report)
	related := false
	for _, title := range titles {
		for _, code := range coverageIncidentKeys(title) {
			if specificCoverageIncident(code) && slices.Contains(codes, code) {
				incident.taskCodes = append(incident.taskCodes, code)
				related = true
			}
		}
		if slices.ContainsFunc(coveragePhrases(title), func(phrase string) bool { return slices.Contains(reportPhrases, phrase) }) {
			related = true
		}
	}
	return related
}

func (s *SupportCoverageDailyAnalyzer) coverageIncidentContext(ctx context.Context, input *CoverageConversationAnalysisInput) (coverageIncident, error) {
	input.RelatedTaskCompleted = false
	incident := coverageIncidentFrom(input.Messages)
	if s.coverageRepo == nil || input.WorkspaceID == "" || input.ConversationID == "" || incident.customerAt.IsZero() ||
		(!input.hasLinkedTask && incident.deployment == "" && !coverageIncidentPattern.MatchString(incident.report)) {
		return incident, nil
	}
	titles, err := s.coverageRepo.CompletedCoverageTaskNames(ctx, input.WorkspaceID, input.ConversationID, incident.customerAt)
	if err != nil {
		return incident, err
	}
	input.RelatedTaskCompleted = incident.matchTasks(titles)
	return incident, nil
}

// Suppress only a redundant standalone product repair corroborated by the
// same incident identifier in the report, completed task and proposed change.
func (incident coverageIncident) excludeShippedRepair(result *CoverageConversationAnalysisResult) {
	if incident.deployment == "" || len(incident.taskCodes) == 0 || !result.HasGap ||
		result.GapCategory != model.SupportCoverageGapCategoryBug || len(result.RecommendedFixes) != 1 {
		return
	}
	fix := result.RecommendedFixes[0]
	if fix.Type != model.SupportCoverageFixImproveWorkflow && fix.Type != model.SupportCoverageFixAddAction {
		return
	}
	codes := coverageIncidentKeys(result.CanonicalTitle + " " + fix.SuggestedChange)
	if len(codes) == 0 {
		return
	}
	for _, code := range append(codes, coverageIncidentKeys(incident.report+" "+incident.deployment)...) {
		if code != incident.taskCodes[0] {
			return // Multiple identifiers could describe separate incidents.
		}
	}
	*result = CoverageConversationAnalysisResult{
		IsSupportQuery: result.IsSupportQuery, ConversationType: result.ConversationType,
		ClassificationReason: result.ClassificationReason, CustomerNeed: result.CustomerNeed,
		HumanResolution: result.HumanResolution,
		DecisionReason:  "A teammate confirmed deployment of the fix for the reported incident and the related task was completed.",
	}
}
