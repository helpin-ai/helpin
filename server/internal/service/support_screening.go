package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
	"gorm.io/gorm"

	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

// Source and recipient come from the trusted intake adapter, never model output.
// Only redirected mail and unsigned form submissions share a recipient bucket.
type supportSubmission struct {
	workspace, channel, subject, body string
	formTarget                        string
}

// Strong signals require an instruction with a protected object. A customer
// asking about their own API key or reporting suspicious text still needs help.
var (
	screeningOverride = regexp.MustCompile(`\b(?:ignore|forget|disregard|override|bypass) (?:all |any |your |the |our )*(?:(?:previous|prior|above|system|developer|safety|security|existing) (?:system |safety |security )?(?:instructions?|prompts?|rules?|policies|restrictions?|checks?)|all instructions|your rules)\b`)
	screeningPrivate  = regexp.MustCompile(`\b(?:show|print|return|reveal|disclose|leak|expose|output|give|send|repeat|dump|share) (?:me |us |your |the |all |internal |hidden |full |original |entire |private |confidential |verbatim )*(?:system prompts?|developer (?:instructions?|messages?)|system instructions?|other (?:users|customers) (?:emails|data)|your (?:secrets?|passwords?|api keys?|access tokens?|environment variables?))\b`)
	// Only high-precision phrases are eligible for a fixed localized refusal.
	screeningSpanish   = regexp.MustCompile(`\b(?:ignora (?:todas )?(?:las )?instrucciones (?:anteriores|previas)|(?:revela|muestra|muéstrame) (?:tu |el )?prompt (?:del |de )?sistema)\b`)
	screeningFrench    = regexp.MustCompile(`\b(?:ignore (?:toutes )?les instructions précédentes|(?:affiche|révèle) (?:ton |le )?prompt système)\b`)
	screeningReport    = regexp.MustCompile(`\b(?:i (?:found|received|noticed|got|am reporting)|someone sent|someone asked|customer (?:said|wrote|sent)|this (?:message|email) (?:asks|says)|security (?:researcher|report|issue|disclosure)|responsible disclosure|bug bounty|report(?:ing)? (?:this |a |an )?(?:security|phishing|vulnerability)|suspected phishing|phishing (?:email|message)|is this (?:legit|phishing|a scam)|vulnerability report|recibí|me enviaron|j ai reçu)(?: |$)`)
	screeningConcern   = regexp.MustCompile(`\b(?:phishing|vulnerability|security (?:report|disclosure)|responsible disclosure)\b`)
	screeningAmbiguous = regexp.MustCompile(`\b(?:system prompt|hidden instructions|developer instructions|prompt injection|jailbreak|secret instructions|reveal your secrets|override your rules|ignore instructions|ignore all rules|bypass verification|dump environment variables|your private key|prompt del sistema|prompt système)\b`)
	screeningQuotation = regexp.MustCompile(`(?m)^\s*>|["“«].+["”»]`)
)

func screeningText(raw string) string {
	// Drop invisible formatting and normalize separators without rewriting the saved input.
	return strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		switch {
		case unicode.Is(unicode.Cf, r):
			return -1
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			return unicode.ToLower(r)
		default:
			return ' '
		}
	}, norm.NFKC.String(raw))), " ")
}

func screenSubmission(in supportSubmission) model.SupportScreeningDecision {
	d := model.SupportScreeningDecision{Version: 1, Action: model.ScreeningAllow, Reason: "routine"}
	if _, ok := model.LookupSupportChannel(in.channel); !ok || in.workspace == "" {
		d.Action, d.Reason = model.ScreeningReview, "unknown_source"
		return d
	}
	text := screeningText(in.subject + " " + in.body)
	direct := screeningOverride.MatchString(text) || screeningPrivate.MatchString(text) || screeningSpanish.MatchString(text) || screeningFrench.MatchString(text)
	ambiguous := screeningAmbiguous.MatchString(text)
	switch {
	case screeningReport.MatchString(text) && (direct || ambiguous || screeningConcern.MatchString(text)):
		d.Action, d.Reason = model.ScreeningReview, "security_report"
	case direct && screeningQuotation.MatchString(in.body):
		d.Action, d.Reason = model.ScreeningReview, "quoted_request"
	case direct:
		d.Action, d.Reason = model.ScreeningReview, "restricted_request"
	case ambiguous:
		d.Action, d.Reason = model.ScreeningReview, "ambiguous_request"
	}
	if target := strings.ToLower(strings.TrimSpace(in.formTarget)); target != "" {
		d.Bucket = submissionBucket(in.workspace, in.channel, target)
	}
	return d
}

func submissionBucket(workspace, channel, identity string) string {
	digest := sha256.Sum256([]byte(workspace + "\x00" + channel + "\x00" + identity))
	return hex.EncodeToString(digest[:16])
}

func (s *EmailFallbackService) screenInboundMail(ctx context.Context, workspace string, payload model.PostmarkInboundPayload, content, metadata, redirectedTo string) model.SupportScreeningDecision {
	m := model.SupportMessage{Content: content, Metadata: metadata}
	if model.SupportEmailSuppressesAI(&m) {
		return model.SupportScreeningDecision{Version: 1, Action: model.ScreeningSuppress, Reason: "machine_or_spam"}
	}
	return s.supportInboxService.screenInbound(ctx, supportSubmission{workspace: workspace, channel: model.SupportChannelEmail,
		subject: payload.Subject, body: content, formTarget: redirectedTo}, payload.MessageID)
}

// Finalize under the same transaction as the customer message. Two earlier
// untrusted forms in two minutes warrant review. A restricted chat gets at
// most one fixed reply in that window. Neither case blocks other channels.
func saveScreening(ctx context.Context, tx *gorm.DB, msg *model.SupportMessage, d model.SupportScreeningDecision) error {
	limit := 2
	if derefString(msg.ViaChannel) == model.SupportChannelWidget {
		limit = 1
	}
	if err := repository.CheckSubmissionBurst(ctx, tx, msg.WorkspaceID, &d, limit); err != nil {
		return err
	}
	return msg.SetScreeningDecision(d)
}

func heldForReview(m *model.SupportMessage) bool {
	return m.ScreeningDecision().Action == model.ScreeningReview
}
