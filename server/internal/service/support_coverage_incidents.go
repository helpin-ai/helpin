package service

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

const coverageOutcomeInstruction = `Classify the direction and stage of the request. An unsolicited editorial placement or backlink pitch remains cold outreach after an automated reply, a follow-up or a question about rates. A proposed collaboration alone does not establish a customer relationship. Preserve support and evaluation of the workspace's own offerings, including paid services and issues with agreed work, orders, access, invoices or fulfillment. When the evidence is ambiguous, keep the request for analysis.
Prefer the latest confirmed product behavior over an earlier workaround. related_task_completed means a linked task matching this report was completed after the customer wrote. It is supporting evidence only. A closed task, a resolved conversation, a promise or a workaround cannot establish that a fix shipped. incident_fix_confirmed means a teammate publicly confirmed the repair for this specific incident after the report and the associated task was completed. If the repair is confirmed and no later report contradicts it, do not recommend implementing the same fix again or documenting the obsolete workaround. Preserve independent gaps such as missing troubleshooting guidance, inaccurate AI answers or a recurrence after the fix. `

var errCoverageIncidentContext = errors.New("load coverage incident context")

const coverageIncidentWindow = 30 * 24 * time.Hour

type coverageIncident struct {
	customerAt   time.Time
	report       string
	deployment   string
	deployedAt   time.Time
	lastReply    time.Time
	corroborated bool
	taskCodes    []string
}

// Only the last substantive public reply after the customer's last report
// can confirm a shipped fix locally. Ambiguous or mixed outcomes are left to
// the analyzer with the full public exchange.
func coverageIncidentFrom(messages []CoverageConversationMessage) coverageIncident {
	var incident coverageIncident
	for _, m := range messages {
		if m.MessageType == "system" {
			continue
		}
		body := " " + strings.ToLower(strings.ReplaceAll(m.Content, "’", "'"))
		switch strings.Trim(body, " .!\n\t") {
		case "thanks", "thank you", "thanks so much", "thank you so much", "you're welcome", "happy to help", "thanks, that worked", "thanks, it works now":
			continue
		}
		switch m.SenderType {
		case "customer":
			incident = coverageIncident{customerAt: m.CreatedAt, report: m.Content}
		case "user":
			incident.lastReply = m.CreatedAt
			incident.deployment = ""
			incident.deployedAt = time.Time{}
			// A conventional closing after a full sentence is not a
			// condition on the deployment itself.
			for _, closing := range []string{". please let us know if the issue persists.", ". let us know if you still have trouble.", ". please let us know if it happens again."} {
				body = strings.TrimSuffix(strings.TrimSpace(body), closing)
			}
			body = " " + body
			if !incident.customerAt.IsZero() && m.CreatedAt.After(incident.customerAt) &&
				containsCoveragePhrase(body, "we've deployed a fix", "we deployed a fix", "we have deployed a fix",
					"we've released a fix", "we released a fix", "we have released a fix", "fix is now live",
					"fix has been deployed", "fix has been released", "we've fixed the bug", "we have fixed the bug",
					"this issue has been fixed", "the issue is now fixed", "we've fixed the issue", "we have fixed the issue", "we have pushed a fix", "the fix is live") &&
				!containsCoveragePhrase(body, "not ", "n't ", " still ", " but ", "however", "partial", "workaround",
					"staging", "test environment", " if ", " once ", " when ", "pending", "?", "forwarded message",
					"wrote:", "revert", "rolled back", "didn't", "remains", "another issue", "unrelated", "testing", "notified us that", " will ", " would ") {
				incident.deployment = body
				incident.deployedAt = m.CreatedAt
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
				if oneCoverageCode(title, code) {
					incident.taskCodes = append(incident.taskCodes, code)
				}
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
	input.IncidentFixConfirmed = false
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
	if incident.deployment == "" {
		code := crossThreadIncidentCode(incident.report)
		if code == "" {
			return incident, nil
		}
		until := incident.customerAt.Add(coverageIncidentWindow)
		rows, err := s.coverageRepo.RelatedCoverageIncidentReplies(ctx, input.WorkspaceID, input.ConversationID, code, incident.customerAt, until)
		if err != nil {
			return incident, err
		}
		if corroboratedIncident(rows, code, incident, until) {
			incident.taskCodes = []string{code}
			// Never copy any part of another conversation into this finding.
			incident.corroborated = true
			input.IncidentFixConfirmed = true
		}
	} else if len(incident.taskCodes) > 0 {
		input.IncidentFixConfirmed = oneCoverageCode(incident.report+" "+incident.deployment, incident.taskCodes[0])
	}
	return incident, nil
}

func oneCoverageCode(text, expected string) bool {
	codes := coverageIncidentKeys(text)
	return len(codes) > 0 && !slices.ContainsFunc(codes, func(code string) bool { return code != expected })
}

// Cross-thread matching requires a named machine error or a long version
// identifier in an actual failure report. Plain references and status codes
// are too common across otherwise independent incidents.
func crossThreadIncidentCode(report string) string {
	codes := coverageIncidentKeys(report)
	if len(codes) == 0 || !specificCoverageIncident(codes[0]) || !oneCoverageCode(report, codes[0]) {
		return ""
	}
	code := codes[0]
	if !containsCoveragePhrase(strings.ToLower(report), "failed", "failure", "error", "unable", "cannot", "can't", "broken", "unsupported", "not supported", "no longer supported", "deprecated", "expired", "stops", "rejected", "not working", "invalid", "blocked") {
		return ""
	}
	if strings.HasPrefix(code, "version") || strings.HasPrefix(code, "revision") {
		if len(code) < 13 {
			return ""
		}
	} else if len(code) < 6 || strings.HasPrefix(code, "code") || strings.HasPrefix(code, "error") || !strings.ContainsAny(coverageIncidentPattern.FindString(report), "_-") {
		return ""
	}
	return code
}

func corroboratedIncident(rows []repository.CoverageIncidentReply, code string, source coverageIncident, until time.Time) bool {
	confirmed := false
	taskID := ""
	for len(rows) > 0 {
		first := rows[0]
		var messages []model.SupportMessage
		for len(rows) > 0 && rows[0].ConversationID == first.ConversationID && rows[0].TaskID == first.TaskID {
			m := rows[0]
			rows = rows[1:]
			messages = append(messages, model.SupportMessage{ID: m.ID, SenderType: m.SenderType, MessageType: m.MessageType, SystemEventType: m.SystemEventType, Content: m.Content, CreatedAt: m.CreatedAt, Metadata: m.Metadata})
		}
		if !oneCoverageCode(first.TaskName, code) {
			continue
		}
		if taskID != "" && first.TaskID != taskID {
			return false
		}
		taskID = first.TaskID
		segments := coverageConversationSegments(messages)
		if len(segments) == 0 {
			continue
		}
		var public []CoverageConversationMessage
		for _, m := range segments[len(segments)-1].PublicMessages {
			public = append(public, CoverageConversationMessage{SenderType: m.SenderType, Content: m.Content, CreatedAt: m.CreatedAt})
		}
		other := coverageIncidentFrom(public)
		if crossThreadIncidentCode(other.report) != code {
			continue
		}
		if !other.customerAt.Before(first.CompletedAt) || !other.customerAt.Before(until) || other.customerAt.Before(source.customerAt.Add(-coverageIncidentWindow)) {
			return false
		}
		if other.deployment == "" {
			continue
		}
		if !oneCoverageCode(other.report+" "+other.deployment, code) || !other.deployedAt.After(source.customerAt) ||
			!other.deployedAt.After(source.lastReply) || other.deployedAt.After(until) {
			return false
		}
		confirmed = true
	}
	return confirmed
}

// Suppress only a redundant standalone repair or obsolete workaround corroborated by the
// same incident identifier in the report, completed task and proposed change.
func (incident coverageIncident) excludeShippedRepair(result *CoverageConversationAnalysisResult) {
	if (!incident.corroborated && incident.deployment == "") || len(incident.taskCodes) == 0 || !result.HasGap || len(result.RecommendedFixes) != 1 {
		return
	}
	fix := result.RecommendedFixes[0]
	change := strings.ToLower(fix.SuggestedChange)
	if containsCoveragePhrase(change, "escalat", "diagnos", "detect", "troubleshoot", "recurr", "monitor", "prevent", "if it", "check ", "notify", "alert ", "incorrect answer", "status page", "automatically retry", "regression test") {
		return
	}
	repair := result.GapCategory == model.SupportCoverageGapCategoryBug &&
		(fix.Type == model.SupportCoverageFixImproveWorkflow || fix.Type == model.SupportCoverageFixAddAction)
	workaround := result.GapCategory == model.SupportCoverageGapCategoryKnowledge &&
		(fix.Type == model.SupportCoverageFixUpdateArticle || fix.Type == model.SupportCoverageFixCreateArticle) &&
		containsCoveragePhrase(change, "temporary workaround", "retry after the fix", "retry once the fix", "retry after deployment", "retry once the outage") &&
		!containsCoveragePhrase(change, " and ", " or ")
	if !repair && !workaround {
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
