package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/helpin-ai/helpin/server/internal/deployment"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
	"github.com/helpin-ai/helpin/server/internal/websocket"
)

const cannedResponseShortCodeIndex = "idx_support_canned_responses_ws_short_code"

var (
	ErrCannedResponseDuplicate = errors.New("shortcut already exists")
	ErrCannedResponseInvalid   = errors.New("invalid shortcut")
)

type defaultCannedResponse struct {
	ShortCode string
	Content   string
	Tag       string
}

var defaultSupportCannedResponses = []defaultCannedResponse{
	{
		ShortCode: "!hello",
		Content: `Hi {{customer.first_name | fallback: "there"}},

Thanks for reaching out. I'm checking this now and will get back to you shortly.`,
		Tag: "General",
	},
	{
		ShortCode: "!thanks",
		Content:   "Thanks for sending this over - that helps 👍",
		Tag:       "General",
	},
	{
		ShortCode: "!closing",
		Content:   "I'm going to close this for now, but reply here anytime if you need more help.",
		Tag:       "General",
	},
	{
		ShortCode: "!needinfo",
		Content:   "Could you send a little more detail about what you're seeing?\n\nA screenshot, error message, or the steps you took would help us investigate.",
		Tag:       "Support",
	},
	{
		ShortCode: "!steps",
		Content:   "Could you try these steps and let me know what happens?\n\n1. Refresh the page\n2. Sign out and back in\n3. Try again",
		Tag:       "Support",
	},
	{
		ShortCode: "!bug",
		Content:   "Thanks for reporting this.\n\nI can reproduce the issue from your description and I'm sharing it with our team to investigate.",
		Tag:       "Support",
	},
	{
		ShortCode: "!escalate",
		Content:   "I'm going to escalate this to the right teammate so we can take a closer look.\n\nWe'll keep you updated here.",
		Tag:       "Support",
	},
	{
		ShortCode: "!invoice",
		Content:   "I can help with that.\n\nCould you confirm the billing email or invoice number so I can look it up?",
		Tag:       "Billing",
	},
	{
		ShortCode: "!refund",
		Content:   "I can check the refund status for you.\n\nPlease send the order ID or billing email, and I'll take a look.",
		Tag:       "Billing",
	},
	{
		ShortCode: "!pricing",
		Content:   "Happy to help with pricing.\n\nCould you share your team size and what you're looking to use the product for?",
		Tag:       "Sales",
	},
	{
		ShortCode: "!demo",
		Content:   "We'd be happy to walk you through it. What day and time works best for a quick demo?",
		Tag:       "Sales",
	},
	{
		ShortCode: "!followup",
		Content: `Hi {{customer.first_name | fallback: "there"}},

Just checking in to see if you had a chance to review my last message.`,
		Tag: "Follow-up",
	},
}

// parseSettings unmarshals the JSONB settings string, applying defaults for missing fields.
func parseSettings(raw string) model.SupportInboxSettings {
	defaults := model.DefaultSupportInboxSettings()
	// Existing installations without the timing field retain their handoff policy.
	defaults.EmailCaptureTiming = ""
	if raw == "" {
		raw = "{}"
	}
	if err := json.Unmarshal([]byte(raw), &defaults); err != nil {
		return model.DefaultSupportInboxSettings()
	}
	if defaults.EmailCaptureTiming == "" {
		defaults.EmailCaptureTiming = "before_handoff"
		if !defaults.RequireEmailBeforeChat {
			defaults.EmailCaptureTiming = "never"
		}
	}
	// Refresh saved copies of the original default while preserving custom messages.
	if defaults.EmailHandoffMessage == "Thanks for getting in touch. I've passed your message to our support team, and someone from the team will reply to this email as soon as they can.\n\nIf there's anything you'd like to add in the meantime, just reply here." {
		defaults.EmailHandoffMessage = model.DefaultEmailHandoffMessage
	}
	if defaults.EmailHandoffMessageAfterHours == "Thanks for getting in touch. I've passed your message to our support team.\n\nThe team is away right now and back {next_open}. Someone will reply to this email once they're back.\n\nIf there's anything you'd like to add in the meantime, just reply here." {
		defaults.EmailHandoffMessageAfterHours = model.DefaultEmailHandoffMessageAfterHours
	}
	if defaults.DelayedTeamReplyMessage == "Our team hasn’t been able to reply yet. You don’t need to keep this chat open. We’ll email you when someone responds." {
		defaults.DelayedTeamReplyMessage = model.DefaultSupportInboxSettings().DelayedTeamReplyMessage
	}
	defaults.EmailFallbackEnabled = true
	if !defaults.ForwardedEmailDetectionEnabled && defaults.ForwardedEmailDetectionMode == "" && defaults.ForwardedEmailMinConfidence == 0 {
		defaults.ForwardedEmailDetectionEnabled = true
		defaults.ForwardedEmailDetectionMode = "high_confidence_any_sender"
		defaults.ForwardedEmailMinConfidence = forwardedEmailDefaultMinConfidence
	}
	if defaults.ForwardedEmailDetectionMode == "" {
		defaults.ForwardedEmailDetectionMode = "high_confidence_any_sender"
	}
	if defaults.ForwardedEmailMinConfidence <= 0 {
		defaults.ForwardedEmailMinConfidence = forwardedEmailDefaultMinConfidence
	}
	return defaults
}

// mergeSettingsUpdate applies non-nil patch fields onto current settings.
func mergeSettingsUpdate(current model.SupportInboxSettings, patch model.UpdateInstallationSettingsRequest) model.SupportInboxSettings {
	if patch.AllowCrossCustomerMerge != nil {
		current.AllowCrossCustomerMerge = *patch.AllowCrossCustomerMerge
	}
	if patch.TranslationIncomingEnabled != nil {
		current.TranslationIncomingEnabled = *patch.TranslationIncomingEnabled
	}
	if patch.TranslationOutgoingEnabled != nil {
		current.TranslationOutgoingEnabled = *patch.TranslationOutgoingEnabled
	}
	if patch.TranslationCustomerLanguage != nil {
		current.TranslationCustomerLanguage = *patch.TranslationCustomerLanguage
	}
	if patch.TranslationEnabled != nil {
		current.TranslationEnabled = *patch.TranslationEnabled
	}
	if patch.DefaultAgentLanguage != nil {
		current.DefaultAgentLanguage = *patch.DefaultAgentLanguage
	}
	if patch.RequireEmailBeforeChat != nil {
		current.RequireEmailBeforeChat = *patch.RequireEmailBeforeChat
	}
	if patch.RequirePhoneAfterEmail != nil {
		current.RequirePhoneAfterEmail = *patch.RequirePhoneAfterEmail
	}
	if patch.PrivacyNoticeEnabled != nil {
		current.PrivacyNoticeEnabled = *patch.PrivacyNoticeEnabled
	}
	if patch.PrivacyPolicyURL != nil {
		current.PrivacyPolicyURL = strings.TrimSpace(*patch.PrivacyPolicyURL)
	}
	if patch.PrivacyNoticeText != nil {
		current.PrivacyNoticeText = strings.TrimSpace(*patch.PrivacyNoticeText)
	}
	if patch.WelcomeMessage != nil {
		current.WelcomeMessage = *patch.WelcomeMessage
	}
	if patch.QuickOptions != nil {
		current.QuickOptions = withQuickOptionIDs(*patch.QuickOptions)
	}
	if patch.QuickOptionsShowWhenClosed != nil {
		current.QuickOptionsShowWhenClosed = *patch.QuickOptionsShowWhenClosed
	}
	if patch.QuickOptionsShowGreeting != nil {
		current.QuickOptionsShowGreeting = *patch.QuickOptionsShowGreeting
	}
	if patch.AIEnabled != nil {
		current.AIEnabled = *patch.AIEnabled
	}
	if patch.AIAgentID != nil {
		trimmed := strings.TrimSpace(*patch.AIAgentID)
		if trimmed == "" {
			current.AIAgentID = nil
		} else {
			current.AIAgentID = &trimmed
		}
	}
	if patch.AIConfidenceThreshold != nil {
		current.AIConfidenceThreshold = *patch.AIConfidenceThreshold
	}
	if patch.AIReplyChannels != nil {
		current.AIReplyChannels = *patch.AIReplyChannels
	}
	if patch.AIResponseMode != nil {
		current.AIResponseMode = *patch.AIResponseMode
	}
	if patch.PortalAIMode != nil {
		current.PortalAIMode = *patch.PortalAIMode
	}
	if patch.PortalAIAgentID != nil {
		if value := strings.TrimSpace(*patch.PortalAIAgentID); value != "" {
			current.PortalAIAgentID = &value
		} else {
			current.PortalAIAgentID = nil
		}
	}
	if patch.AIPreRouterMode != nil {
		current.AIPreRouterMode = *patch.AIPreRouterMode
	}
	if patch.AIMaxFollowups != nil {
		current.AIMaxFollowups = *patch.AIMaxFollowups
	}
	if patch.AIFollowUpEnabled != nil {
		current.AIFollowUpEnabled = *patch.AIFollowUpEnabled
	}
	if patch.AIEmailCodeCheckEnabled != nil {
		current.AIEmailCodeCheckEnabled = *patch.AIEmailCodeCheckEnabled
	}
	if patch.AIFollowUpSecondDelayHours != nil {
		current.AIFollowUpSecondDelayHours = *patch.AIFollowUpSecondDelayHours
	}
	if patch.AIFollowUpDelayHours != nil {
		current.AIFollowUpDelayHours = *patch.AIFollowUpDelayHours
	}
	if patch.AIFollowUpCloseHours != nil {
		current.AIFollowUpCloseHours = *patch.AIFollowUpCloseHours
	}
	if patch.AIFollowUpMaxPerConversation != nil {
		current.AIFollowUpMaxPerConversation = *patch.AIFollowUpMaxPerConversation
	}
	if patch.AIAutoResolveTimeout != nil {
		current.AIAutoResolveTimeout = *patch.AIAutoResolveTimeout
	}
	if patch.ShowTalkToHuman != nil {
		current.ShowTalkToHuman = *patch.ShowTalkToHuman
	}
	if patch.DelayedTeamReplyMinutes != nil {
		current.DelayedTeamReplyMinutes = *patch.DelayedTeamReplyMinutes
	}
	if patch.DelayedTeamReplyMessage != nil {
		current.DelayedTeamReplyMessage = strings.TrimSpace(*patch.DelayedTeamReplyMessage)
	}
	if patch.DelayedTeamReplyMessageNoEmail != nil {
		current.DelayedTeamReplyMessageNoEmail = strings.TrimSpace(*patch.DelayedTeamReplyMessageNoEmail)
	}
	if patch.EscalationMessage != nil {
		current.EscalationMessage = *patch.EscalationMessage
	}
	if patch.EscalationMessageBusy != nil {
		current.EscalationMessageBusy = *patch.EscalationMessageBusy
	}
	if patch.EscalationMessageAfterHours != nil {
		current.EscalationMessageAfterHours = *patch.EscalationMessageAfterHours
	}
	if patch.EmailHandoffMessage != nil {
		current.EmailHandoffMessage = strings.TrimSpace(*patch.EmailHandoffMessage)
	}
	if patch.EmailHandoffMessageAfterHours != nil {
		current.EmailHandoffMessageAfterHours = strings.TrimSpace(*patch.EmailHandoffMessageAfterHours)
	}
	if patch.HandoffBehavior != nil {
		current.HandoffBehavior = *patch.HandoffBehavior
	}
	if patch.HandoffTeamID != nil {
		current.HandoffTeamID = patch.HandoffTeamID
	}
	if patch.DefaultMailboxID != nil {
		current.DefaultMailboxID = patch.DefaultMailboxID
	}
	if patch.AIHandoffMailboxID != nil {
		current.AIHandoffMailboxID = patch.AIHandoffMailboxID
	}
	if patch.TriageEnabled != nil {
		current.TriageEnabled = *patch.TriageEnabled
	}
	if patch.TriageAutoMoveEnabled != nil {
		current.TriageAutoMoveEnabled = *patch.TriageAutoMoveEnabled
	}
	if patch.TriageConfidenceThreshold != nil {
		current.TriageConfidenceThreshold = *patch.TriageConfidenceThreshold
	}
	if patch.TriageWidgetEnabled != nil {
		current.TriageWidgetEnabled = *patch.TriageWidgetEnabled
	}
	if patch.TriageEmailEnabled != nil {
		current.TriageEmailEnabled = *patch.TriageEmailEnabled
	}
	if patch.TriageInternalEnabled != nil {
		current.TriageInternalEnabled = *patch.TriageInternalEnabled
	}
	if patch.TriageFallbackBehavior != nil {
		current.TriageFallbackBehavior = *patch.TriageFallbackBehavior
	}
	if patch.TriageRerunOnMeaningChange != nil {
		current.TriageRerunOnMeaningChange = *patch.TriageRerunOnMeaningChange
	}
	if patch.TriageDailyBudget != nil {
		current.TriageDailyBudget = *patch.TriageDailyBudget
	}
	if patch.TriageSkipSpamConversations != nil {
		current.TriageSkipSpamConversations = *patch.TriageSkipSpamConversations
	}
	if patch.TriageDeduplicateFirstMessage != nil {
		current.TriageDeduplicateFirstMessage = *patch.TriageDeduplicateFirstMessage
	}
	if patch.AIPriorityEnabled != nil {
		current.AIPriorityEnabled = *patch.AIPriorityEnabled
	}
	if patch.BusinessHoursEnabled != nil {
		current.BusinessHoursEnabled = *patch.BusinessHoursEnabled
	}
	if patch.BusinessHoursTimezone != nil {
		current.BusinessHoursTimezone = *patch.BusinessHoursTimezone
	}
	if patch.BusinessHoursSchedule != nil {
		current.BusinessHoursSchedule = patch.BusinessHoursSchedule
	}
	if patch.OutsideHoursMessage != nil {
		current.OutsideHoursMessage = *patch.OutsideHoursMessage
	}
	if patch.ReplyTimePreset != nil {
		current.ReplyTimePreset = strings.TrimSpace(*patch.ReplyTimePreset)
	}
	if patch.ClearReplyTimeCustomMinutes != nil && *patch.ClearReplyTimeCustomMinutes {
		current.ReplyTimeCustomMinutes = nil
	} else if patch.ReplyTimeCustomMinutes != nil {
		minutes := *patch.ReplyTimeCustomMinutes
		current.ReplyTimeCustomMinutes = &minutes
	}
	if patch.ClearSpecialNotice != nil && *patch.ClearSpecialNotice {
		current.SpecialNoticeText = nil
	} else if patch.SpecialNoticeText != nil {
		trimmed := strings.TrimSpace(*patch.SpecialNoticeText)
		if trimmed == "" {
			current.SpecialNoticeText = nil
		} else {
			current.SpecialNoticeText = &trimmed
		}
	}
	current.EmailFallbackEnabled = true
	if patch.EmailFallbackDelaySecs != nil {
		current.EmailFallbackDelaySecs = *patch.EmailFallbackDelaySecs
	}
	if patch.EmailFallbackFromName != nil {
		current.EmailFallbackFromName = *patch.EmailFallbackFromName
	}
	if patch.EmailFallbackMaxDeliveryAgeSecs != nil {
		current.EmailFallbackMaxDeliveryAgeSecs = *patch.EmailFallbackMaxDeliveryAgeSecs
	}
	if patch.ForwardedEmailDetectionEnabled != nil {
		current.ForwardedEmailDetectionEnabled = *patch.ForwardedEmailDetectionEnabled
	}
	if patch.ForwardedEmailDetectionMode != nil {
		current.ForwardedEmailDetectionMode = strings.TrimSpace(*patch.ForwardedEmailDetectionMode)
	}
	if patch.ForwardedEmailMinConfidence != nil {
		current.ForwardedEmailMinConfidence = *patch.ForwardedEmailMinConfidence
	}
	if patch.PortalEnabled != nil {
		current.PortalEnabled = *patch.PortalEnabled
	}
	if patch.PortalAnonymousIntakeEnabled != nil {
		current.PortalAnonymousIntakeEnabled = *patch.PortalAnonymousIntakeEnabled
	}
	if patch.PortalIntakeEnabled != nil {
		current.PortalIntakeEnabled = *patch.PortalIntakeEnabled
	}
	if patch.PortalShowReplyBy != nil {
		current.PortalShowReplyBy = *patch.PortalShowReplyBy
	}
	if patch.PortalCCMode != nil {
		current.PortalCCMode = strings.TrimSpace(*patch.PortalCCMode)
	}
	if patch.HelpAssistantEnabled != nil {
		current.HelpAssistantEnabled = *patch.HelpAssistantEnabled
	}
	if patch.PortalAccessMode != nil {
		current.PortalAccessMode = strings.TrimSpace(*patch.PortalAccessMode)
	}
	if patch.AIDisplayName != nil {
		current.AIDisplayName = strings.TrimSpace(*patch.AIDisplayName)
	}
	if patch.WidgetName != nil {
		current.WidgetName = *patch.WidgetName
	}
	if patch.WidgetAvatarURL != nil {
		current.WidgetAvatarURL = *patch.WidgetAvatarURL
	}
	if patch.WidgetHelpSpaceIDs != nil {
		current.WidgetHelpSpaceIDs = append([]string(nil), patch.WidgetHelpSpaceIDs...)
	}
	if patch.BrandColor != nil {
		current.BrandColor = *patch.BrandColor
	}
	if patch.ShowBranding != nil {
		current.ShowBranding = *patch.ShowBranding
	}
	if patch.ColorScheme != nil {
		current.ColorScheme = *patch.ColorScheme
	}
	if patch.ButtonColor != nil {
		current.ButtonColor = *patch.ButtonColor
	}
	if patch.ButtonIconColor != nil {
		current.ButtonIconColor = *patch.ButtonIconColor
	}
	if patch.LogoURL != nil {
		current.LogoURL = *patch.LogoURL
	}
	if patch.LauncherPosition != nil {
		current.LauncherPosition = *patch.LauncherPosition
	}
	if patch.LauncherIcon != nil {
		current.LauncherIcon = *patch.LauncherIcon
	}
	if patch.CSATEnabled != nil {
		current.CSATEnabled = *patch.CSATEnabled
	}
	if patch.FileUploadsEnabled != nil {
		current.FileUploadsEnabled = *patch.FileUploadsEnabled
	}
	if patch.ForceVisitorIdentity != nil {
		current.ForceVisitorIdentity = *patch.ForceVisitorIdentity
	}
	if patch.EmailCaptureTiming != nil {
		current.EmailCaptureTiming = *patch.EmailCaptureTiming
		current.RequireEmailBeforeChat = current.EmailCaptureTiming != "never"
	} else if patch.RequireEmailBeforeChat != nil {
		// Older settings clients can still turn capture on/off without losing the timing.
		if !*patch.RequireEmailBeforeChat {
			current.EmailCaptureTiming = "never"
		} else if current.EmailCaptureTiming == "never" {
			current.EmailCaptureTiming = "before_handoff"
		}
	}
	return current
}

var hexColorRegex = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// withQuickOptionIDs keeps each option's ID stable across saves, so a widget
// holding cached config still routes. The editor creates IDs because autosave
// never reloads the form; a missing, malformed or repeated ID is replaced.
func withQuickOptionIDs(next []model.SupportWidgetQuickOption) []model.SupportWidgetQuickOption {
	seen := make(map[string]bool, len(next))
	options := make([]model.SupportWidgetQuickOption, 0, len(next))
	for _, option := range next {
		if id, err := uuid.Parse(option.ID); err == nil && !seen[id.String()] {
			option.ID = id.String()
		} else {
			option.ID = uuid.NewString()
		}
		seen[option.ID] = true
		option.Label = strings.TrimSpace(option.Label)
		if option.MailboxID != nil && strings.TrimSpace(*option.MailboxID) == "" {
			option.MailboxID = nil
		}
		options = append(options, option)
	}
	return options
}

// validateQuickOptionReferences checks that each newly referenced inbox is
// active and each newly referenced tag exists. References already saved were
// checked when added; one archived or deleted since must not block unrelated
// saves, and sending a message skips it.
func (s *SupportInboxService) validateQuickOptionReferences(ctx context.Context, workspaceID string, saved, options []model.SupportWidgetQuickOption) error {
	savedRefs := map[string]bool{}
	for _, option := range saved {
		if option.MailboxID != nil {
			savedRefs[*option.MailboxID] = true
		}
		for _, tagID := range option.TagIDs {
			savedRefs[tagID] = true
		}
	}
	var knownTags map[string]bool
	for _, option := range options {
		if option.MailboxID != nil && !savedRefs[*option.MailboxID] {
			if s.mailboxRepo == nil {
				return fmt.Errorf("support mailbox repository is unavailable")
			}
			mailbox, err := s.mailboxRepo.GetByID(ctx, workspaceID, strings.TrimSpace(*option.MailboxID))
			if err != nil {
				return fmt.Errorf("validate quick option inbox: %w", err)
			}
			if mailbox == nil || !mailbox.Active {
				return fmt.Errorf("quick option %q must use an active inbox", option.Label)
			}
		}
		if len(option.TagIDs) == 0 {
			continue
		}
		if knownTags == nil {
			if s.tagRepo == nil {
				return fmt.Errorf("support tag repository is unavailable")
			}
			tags, err := s.tagRepo.ListByWorkspace(ctx, workspaceID)
			if err != nil {
				return fmt.Errorf("validate quick option tags: %w", err)
			}
			knownTags = make(map[string]bool, len(tags))
			for _, tag := range tags {
				knownTags[tag.ID] = true
			}
		}
		for _, tagID := range option.TagIDs {
			if !knownTags[tagID] && !savedRefs[tagID] {
				return fmt.Errorf("quick option %q uses a tag that doesn't exist", option.Label)
			}
		}
	}
	return nil
}

// validateSettings checks settings field constraints.
func (s *SupportInboxService) validateSettings(ctx context.Context, workspaceID string, settings model.SupportInboxSettings) error {
	if len([]rune(settings.AIDisplayName)) > 80 || strings.ContainsAny(settings.AIDisplayName, "\r\n") {
		return fmt.Errorf("AI assistant name must be a single line of at most 80 characters")
	}
	switch settings.EmailCaptureTiming {
	case "after_ai_reply", "before_handoff", "never":
	default:
		return fmt.Errorf("invalid email capture timing")
	}
	if settings.PrivacyNoticeEnabled {
		policyURL, err := url.Parse(settings.PrivacyPolicyURL)
		if err != nil || policyURL.Hostname() == "" || (policyURL.Scheme != "https" && policyURL.Scheme != "http") || policyURL.User != nil {
			return fmt.Errorf("privacy policy URL must be a valid http or https URL")
		}
	}
	if len(settings.QuickOptions) > model.SupportWidgetQuickOptionMax {
		return fmt.Errorf("add at most %d quick options", model.SupportWidgetQuickOptionMax)
	}
	for _, option := range settings.QuickOptions {
		if length := len([]rune(option.Label)); length == 0 || length > model.SupportWidgetQuickOptionLabelMaxLen || strings.ContainsAny(option.Label, "\r\n") {
			return fmt.Errorf("quick option labels must be a single line of 1 to %d characters", model.SupportWidgetQuickOptionLabelMaxLen)
		}
	}
	if settings.PrivacyNoticeEnabled && strings.TrimSpace(settings.PrivacyNoticeText) == "" {
		return fmt.Errorf("privacy notice text is required")
	}
	if len([]rune(settings.PrivacyNoticeText)) > 500 {
		return fmt.Errorf("privacy notice text must be at most 500 characters")
	}

	if settings.AIConfidenceThreshold < 0 || settings.AIConfidenceThreshold > 1 {
		return fmt.Errorf("ai_confidence_threshold must be between 0.0 and 1.0")
	}
	if settings.TriageConfidenceThreshold < 0 || settings.TriageConfidenceThreshold > 1 {
		return fmt.Errorf("triage_confidence_threshold must be between 0.0 and 1.0")
	}
	if settings.BrandColor != "" && !hexColorRegex.MatchString(settings.BrandColor) {
		return fmt.Errorf("brand_color must be a valid hex color (e.g. #6366F1)")
	}
	if settings.ButtonColor != "" && !hexColorRegex.MatchString(settings.ButtonColor) {
		return fmt.Errorf("button_color must be a valid hex color (e.g. #000000)")
	}
	if settings.ButtonIconColor != "" && !hexColorRegex.MatchString(settings.ButtonIconColor) {
		return fmt.Errorf("button_icon_color must be a valid hex color (e.g. #FFFFFF)")
	}
	validColorScheme := map[string]bool{"system": true, "light": true, "dark": true}
	if settings.ColorScheme != "" && !validColorScheme[settings.ColorScheme] {
		return fmt.Errorf("color_scheme must be system, light, or dark")
	}
	validHandoff := map[string]bool{"unassigned": true, "assign_to_team": true, "round_robin": true}
	if !validHandoff[settings.HandoffBehavior] {
		return fmt.Errorf("handoff_behavior must be unassigned, assign_to_team, or round_robin")
	}
	validTriageFallback := map[string]bool{"shared": true, "default": true}
	if !validTriageFallback[settings.TriageFallbackBehavior] {
		return fmt.Errorf("triage_fallback_behavior must be shared or default")
	}
	if settings.HandoffBehavior == "assign_to_team" && (settings.HandoffTeamID == nil || *settings.HandoffTeamID == "") {
		return fmt.Errorf("handoff_team_id is required when handoff_behavior is assign_to_team")
	}
	if s.mailboxRepo != nil {
		for fieldName, mailboxID := range map[string]*string{
			"default_mailbox_id":    settings.DefaultMailboxID,
			"ai_handoff_mailbox_id": settings.AIHandoffMailboxID,
		} {
			if mailboxID == nil || strings.TrimSpace(*mailboxID) == "" {
				continue
			}
			mailbox, err := s.mailboxRepo.GetByID(ctx, workspaceID, strings.TrimSpace(*mailboxID))
			if err != nil {
				return fmt.Errorf("validate %s: %w", fieldName, err)
			}
			if mailbox == nil || !mailbox.Active {
				return fmt.Errorf("%s must reference an active mailbox", fieldName)
			}
		}
	}
	validPosition := map[string]bool{"bottom_right": true, "bottom_left": true}
	if !validPosition[settings.LauncherPosition] {
		return fmt.Errorf("launcher_position must be bottom_right or bottom_left")
	}
	validIcon := map[string]bool{"chat_bubble": true, "question_mark": true, "help": true}
	if !validIcon[settings.LauncherIcon] {
		return fmt.Errorf("launcher_icon must be chat_bubble, question_mark, or help")
	}
	if settings.AIReplyChannels != "" && settings.AIReplyChannels != "chat" && settings.AIReplyChannels != "email" && settings.AIReplyChannels != "both" {
		return fmt.Errorf("ai_reply_channels must be chat, email, or both")
	}
	validResponseMode := map[string]bool{"ai_first": true, "internal_note": true, "off": true}
	if settings.AIResponseMode != "" && !validResponseMode[settings.AIResponseMode] {
		return fmt.Errorf("ai_response_mode must be ai_first, internal_note, or off")
	}
	validPreRouterMode := map[string]bool{
		model.SupportAIPreRouterModeOff:     true,
		model.SupportAIPreRouterModeShadow:  true,
		model.SupportAIPreRouterModeEnabled: true,
	}
	if !validPreRouterMode[settings.AIPreRouterMode] {
		return fmt.Errorf("ai_pre_router_mode must be off, shadow, or enabled")
	}
	if settings.ReplyTimePreset != "" && !model.IsValidSupportReplyTimePreset(settings.ReplyTimePreset) {
		return fmt.Errorf("reply_time_preset must be few_minutes, few_hours, same_day, or custom")
	}
	if settings.ReplyTimePreset == model.SupportReplyTimePresetCustom {
		if settings.ReplyTimeCustomMinutes == nil {
			return fmt.Errorf("reply_time_custom_minutes is required when reply_time_preset is custom")
		}
		if !model.IsValidSupportReplyTimeCustomMinutes(*settings.ReplyTimeCustomMinutes) {
			return fmt.Errorf("reply_time_custom_minutes must be between %d and %d", model.SupportReplyTimeCustomMinutesMin, model.SupportReplyTimeCustomMinutesMax)
		}
	}
	if settings.SpecialNoticeText != nil && len(*settings.SpecialNoticeText) > model.SupportSpecialNoticeMaxLength {
		return fmt.Errorf("special_notice_text must be %d characters or fewer", model.SupportSpecialNoticeMaxLength)
	}
	if settings.AIMaxFollowups < 0 || settings.AIMaxFollowups > 50 {
		return fmt.Errorf("ai_max_followups must be between 0 and 50")
	}
	if settings.AIFollowUpSecondDelayHours < 1 || settings.AIFollowUpSecondDelayHours > 720 || settings.AIFollowUpDelayHours < 1 || settings.AIFollowUpDelayHours > 720 || settings.AIFollowUpCloseHours < 1 || settings.AIFollowUpCloseHours > 720 || settings.AIFollowUpMaxPerConversation < 1 || settings.AIFollowUpMaxPerConversation > 5 {
		return fmt.Errorf("AI follow-up delays must be 1–720 hours and conversation limit 1–5")
	}
	if settings.AIAutoResolveTimeout < 0 {
		return fmt.Errorf("ai_auto_resolve_timeout must be >= 0")
	}
	if settings.EmailFallbackDelaySecs < 10 || settings.EmailFallbackDelaySecs > 600 {
		return fmt.Errorf("email_fallback_delay_secs must be between 10 and 600")
	}
	if settings.EmailFallbackMaxDeliveryAgeSecs < 120 || settings.EmailFallbackMaxDeliveryAgeSecs > 1800 {
		return fmt.Errorf("email_fallback_max_delivery_age_secs must be between 120 and 1800")
	}
	if settings.EmailFallbackMaxDeliveryAgeSecs < settings.EmailFallbackDelaySecs {
		return fmt.Errorf("email_fallback_max_delivery_age_secs must be greater than or equal to email_fallback_delay_secs")
	}
	if settings.TriageDailyBudget < 0 {
		return fmt.Errorf("triage_daily_budget must be >= 0")
	}
	if settings.AIEnabled {
		if settings.AIAgentID == nil || strings.TrimSpace(*settings.AIAgentID) == "" {
			return fmt.Errorf("ai_agent_id is required when ai_enabled is true")
		}
		if s == nil || s.agentRepo == nil {
			return fmt.Errorf("support agent validation is unavailable")
		}
		agent, err := s.agentRepo.GetByID(ctx, workspaceID, strings.TrimSpace(*settings.AIAgentID))
		if err != nil {
			return fmt.Errorf("get support ai agent: %w", err)
		}
		if agent == nil {
			return fmt.Errorf("selected support ai agent was not found")
		}
		if err := validateAgentTarget(agent, "support_conversation"); err != nil {
			return fmt.Errorf("selected ai agent must support support conversations: %w", err)
		}
	}
	return nil
}

// isOnline computes whether the widget is currently within business hours.
func isOnline(s model.SupportInboxSettings) bool {
	return resolveSupportAvailability(s, time.Now()).IsWithinOfficeHours
}

func weekdayKey(day time.Weekday) string {
	switch day {
	case time.Monday:
		return "mon"
	case time.Tuesday:
		return "tue"
	case time.Wednesday:
		return "wed"
	case time.Thursday:
		return "thu"
	case time.Friday:
		return "fri"
	case time.Saturday:
		return "sat"
	default:
		return "sun"
	}
}

func defaultOutsideHoursMessage(settings model.SupportInboxSettings) string {
	if strings.TrimSpace(settings.OutsideHoursMessage) != "" {
		return settings.OutsideHoursMessage
	}
	return model.DefaultSupportInboxSettings().OutsideHoursMessage
}

func isWithinBusinessHours(settings model.SupportInboxSettings, localNow time.Time) bool {
	currentMinutes := localNow.Hour()*60 + localNow.Minute()
	for _, window := range businessHoursWindows(settings.BusinessHoursSchedule[weekdayKey(localNow.Weekday())]) {
		if currentMinutes >= window.start && currentMinutes < window.end {
			return true
		}
	}
	return false
}

func nextBusinessHoursStart(settings model.SupportInboxSettings, localNow time.Time) *time.Time {
	loc := localNow.Location()
	for dayOffset := 0; dayOffset < 8; dayOffset += 1 {
		candidateDay := localNow.AddDate(0, 0, dayOffset)
		for _, window := range businessHoursWindows(settings.BusinessHoursSchedule[weekdayKey(candidateDay.Weekday())]) {
			candidateStart := time.Date(
				candidateDay.Year(),
				candidateDay.Month(),
				candidateDay.Day(),
				window.start/60,
				window.start%60,
				0,
				0,
				loc,
			)
			if candidateStart.After(localNow) {
				return &candidateStart
			}
		}
	}

	return nil
}

// buildWidgetAvailability returns the widget-facing availability snapshot.
//
// IsOnline reflects ACTUAL teammate presence (hasOnlineAgent) rather than
// business hours alone. Presence trumps hours (matching the escalation path):
//
//   - A teammate online => a fully consistent ONLINE snapshot regardless of
//     hours: online StatusText and no offline "back later" framing
//     (NextOnlineAt / OutsideHoursMessage cleared). This avoids the
//     contradictory "IsOnline=true but StatusText='Offline now'" state that the
//     widget would otherwise render.
//   - Nobody online => the business-hours snapshot with IsOnline forced false.
//     Within hours we surface the reply-time expectation instead of claiming
//     "Online now"; outside hours keeps the offline copy, NextOnlineAt, and
//     OutsideHoursMessage unchanged.
//
// Invariant: IsOnline == true iff StatusText is an online message and
// NextOnlineAt is empty.
func buildWidgetAvailability(settings model.SupportInboxSettings, now time.Time, hasOnlineAgent bool) model.WidgetConfigAvailability {
	if hasOnlineAgent {
		return resolveSupportOnlineAvailability(settings, nil)
	}

	snapshot := resolveSupportAvailability(settings, now)
	availability := snapshot.WidgetAvailability
	availability.IsOnline = false
	if snapshot.IsWithinOfficeHours {
		// Within hours but no teammate online: don't claim "Online now" —
		// surface the reply-time expectation instead.
		availability.StatusText = availability.ReplyTimeText
	}
	return availability
}

// GetInstallation returns the installation and its parsed settings for a workspace.
// If no installation exists yet, one is auto-created with default settings and a new widget key.
func (s *SupportInboxService) GetInstallation(ctx context.Context, workspaceID string) (*model.SupportWidgetInstallation, *model.SupportInboxSettings, error) {
	inst, err := s.installationRepo.GetByWorkspace(ctx, workspaceID)
	if err != nil {
		return nil, nil, err
	}
	if inst == nil {
		widgetKey, err := generateSecureToken(16)
		if err != nil {
			return nil, nil, fmt.Errorf("generate widget key: %w", err)
		}
		secretKey, err := generateSecureToken(32)
		if err != nil {
			return nil, nil, fmt.Errorf("generate secret key: %w", err)
		}

		defaults := model.DefaultSupportInboxSettings()
		defaults.AIAgentID = s.defaultSupportAgentID(ctx, workspaceID)
		raw, err := json.Marshal(defaults)
		if err != nil {
			return nil, nil, fmt.Errorf("marshal default settings: %w", err)
		}

		inst = &model.SupportWidgetInstallation{
			WorkspaceID:              workspaceID,
			WidgetKey:                widgetKey,
			SecretKey:                secretKey,
			AllowedOrigins:           model.DocsStringArray(s.websiteOriginDefaults(ctx, workspaceID)),
			IdentityVerificationMode: deployment.WidgetIdentityMode,
			Settings:                 string(raw),
			Active:                   true,
		}
		if err := s.installationRepo.Create(ctx, inst); err != nil {
			// A concurrent first request created it; use that one.
			if isUniqueConstraintViolation(err) {
				if existing, getErr := s.installationRepo.GetByWorkspace(ctx, workspaceID); getErr == nil && existing != nil {
					settings := parseSettings(existing.Settings)
					return existing, &settings, nil
				}
			}
			return nil, nil, fmt.Errorf("create widget installation: %w", err)
		}

		slog.InfoContext(ctx, "auto-created support widget installation", "workspace_id", workspaceID, "installation_id", inst.ID)
		return inst, &defaults, nil
	}
	settings := parseSettings(inst.Settings)
	return inst, &settings, nil
}

func (s *SupportInboxService) GetRoutingUsageStatus(ctx context.Context, workspaceID string) (*model.SupportRoutingUsageStatus, error) {
	_, settings, err := s.GetInstallation(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	if settings == nil {
		defaults := model.DefaultSupportInboxSettings()
		settings = &defaults
	}

	now := time.Now().UTC()
	startOfDay := now.Truncate(24 * time.Hour)
	resetAt := startOfDay.Add(24 * time.Hour)
	used := int64(0)
	if s != nil && s.triageEventRepo != nil {
		count, countErr := s.triageEventRepo.CountAIEvaluationsSince(ctx, workspaceID, startOfDay)
		if countErr != nil {
			return nil, countErr
		}
		used = count
	}

	var remaining *int
	exhausted := false
	if settings.TriageDailyBudget > 0 {
		value := settings.TriageDailyBudget - int(used)
		if value < 0 {
			value = 0
		}
		remaining = &value
		exhausted = int(used) >= settings.TriageDailyBudget
	}

	return &model.SupportRoutingUsageStatus{
		TriageEnabled:  settings.TriageEnabled,
		DailyBudget:    settings.TriageDailyBudget,
		UsedToday:      int(used),
		RemainingToday: remaining,
		ResetAt:        resetAt,
		Exhausted:      exhausted,
	}, nil
}

// UpdateInstallationSettings merges, validates, and saves settings.
func (s *SupportInboxService) UpdateInstallationSettings(ctx context.Context, workspaceID string, req model.UpdateInstallationSettingsRequest) (*model.SupportWidgetInstallation, *model.SupportInboxSettings, error) {
	for range 3 {
		inst, settings, err := s.updateInstallationSettings(ctx, workspaceID, req)
		if !errors.Is(err, repository.ErrInstallationSettingsChanged) {
			return inst, settings, err
		}
	}
	return nil, nil, repository.ErrInstallationSettingsChanged
}

func (s *SupportInboxService) updateInstallationSettings(ctx context.Context, workspaceID string, req model.UpdateInstallationSettingsRequest) (*model.SupportWidgetInstallation, *model.SupportInboxSettings, error) {
	inst, err := s.installationRepo.GetByWorkspace(ctx, workspaceID)
	if err != nil {
		return nil, nil, err
	}
	if inst == nil {
		return nil, nil, fmt.Errorf("no widget installation found for this workspace")
	}

	previous := *inst
	current := parseSettings(inst.Settings)
	merged := mergeSettingsUpdate(current, req)
	if req.BusinessHoursSchedule != nil {
		schedule, err := normalizeBusinessHoursSchedule(merged.BusinessHoursSchedule)
		if err != nil {
			return nil, nil, err
		}
		merged.BusinessHoursSchedule = schedule
	}
	if merged.TranslationCustomerLanguage != "" && supportTranslationLanguages[merged.TranslationCustomerLanguage] == "" {
		return nil, nil, fmt.Errorf("unsupported customer translation language")
	}
	if supportTranslationLanguages[merged.DefaultAgentLanguage] == "" {
		return nil, nil, fmt.Errorf("unsupported default translation language")
	}
	if err := s.validatePortalSettings(ctx, workspaceID, merged, req); err != nil {
		return nil, nil, err
	}
	if merged.DelayedTeamReplyMinutes < 1 || merged.DelayedTeamReplyMinutes > 1440 {
		return nil, nil, fmt.Errorf("delayed team reply wait must be between 1 and 1440 minutes")
	}
	defaults := model.DefaultSupportInboxSettings()
	if strings.TrimSpace(merged.DelayedTeamReplyMessage) == "" {
		merged.DelayedTeamReplyMessage = defaults.DelayedTeamReplyMessage
	}
	if strings.TrimSpace(merged.DelayedTeamReplyMessageNoEmail) == "" {
		merged.DelayedTeamReplyMessageNoEmail = defaults.DelayedTeamReplyMessageNoEmail
	}
	if len([]rune(merged.DelayedTeamReplyMessage)) > 2000 || len([]rune(merged.DelayedTeamReplyMessageNoEmail)) > 2000 {
		return nil, nil, fmt.Errorf("delayed team reply messages must be at most 2000 characters")
	}
	if strings.TrimSpace(merged.EmailHandoffMessage) == "" {
		merged.EmailHandoffMessage = defaults.EmailHandoffMessage
	}
	if strings.TrimSpace(merged.EmailHandoffMessageAfterHours) == "" {
		merged.EmailHandoffMessageAfterHours = defaults.EmailHandoffMessageAfterHours
	}
	if len([]rune(merged.EmailHandoffMessage)) > 2000 || len([]rune(merged.EmailHandoffMessageAfterHours)) > 2000 {
		return nil, nil, fmt.Errorf("email handoff messages must be at most 2000 characters")
	}

	if req.AllowedOrigins != nil {
		origins, err := normalizeAllowedOrigins(*req.AllowedOrigins)
		if err != nil {
			return nil, nil, err
		}
		inst.AllowedOrigins = model.DocsStringArray(origins)
	}
	if req.IdentityVerificationMode != nil {
		mode := strings.TrimSpace(*req.IdentityVerificationMode)
		if mode != model.IdentityVerificationModeReportOnly && mode != model.IdentityVerificationModeEnforced {
			return nil, nil, fmt.Errorf("identity_verification_mode must be report_only or enforced")
		}
		if mode == model.IdentityVerificationModeEnforced && len(inst.AllowedOrigins) == 0 {
			return nil, nil, fmt.Errorf("allowed_origins is required before identity enforcement")
		}
		inst.IdentityVerificationMode = mode
	}
	if s.entitlementSvc != nil {
		if !merged.ShowBranding {
			if err := s.entitlementSvc.RequireFeature(ctx, workspaceID, EntitlementFeatureRemoveBranding); err != nil {
				return nil, nil, err
			}
		}
		if merged.TriageEnabled || merged.TriageAutoMoveEnabled {
			if err := s.entitlementSvc.RequireFeature(ctx, workspaceID, EntitlementFeatureAIConversationRouting); err != nil {
				return nil, nil, err
			}
		}
		if strings.TrimSpace(merged.HandoffBehavior) == "round_robin" {
			if err := s.entitlementSvc.RequireFeature(ctx, workspaceID, EntitlementFeatureRoundRobinAssignment); err != nil {
				return nil, nil, err
			}
		}
	}
	if err := s.validateSettings(ctx, workspaceID, merged); err != nil {
		return nil, nil, err
	}
	if req.QuickOptions != nil {
		if err := s.validateQuickOptionReferences(ctx, workspaceID, current.QuickOptions, merged.QuickOptions); err != nil {
			return nil, nil, err
		}
	}

	raw, err := json.Marshal(merged)
	if err != nil {
		return nil, nil, fmt.Errorf("marshal settings: %w", err)
	}
	inst.Settings = string(raw)

	stopPortalAI := current.PortalEnabled && current.PortalAIMode != "off" && (!merged.PortalEnabled || merged.PortalAIMode == "off")
	if stopPortalAI {
		var stopped []model.SupportConversation
		err = s.conversationRepo.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			if err := repository.NewSupportInboxInstallationRepository(tx).UpdateSettings(ctx, inst, previous); err != nil {
				return err
			}
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
				Where("workspace_id = ? AND channel = ? AND (ai_state = ? OR flow_state = ? OR ai_active_run_id IS NOT NULL)", workspaceID, "portal", "pending", model.SupportConversationFlowStateAIHandling).
				Find(&stopped).Error; err != nil {
				return err
			}
			if len(stopped) == 0 {
				return nil
			}
			ids := make([]string, 0, len(stopped))
			for _, conv := range stopped {
				ids = append(ids, conv.ID)
			}
			return tx.Model(&model.SupportConversation{}).Where("workspace_id = ? AND id IN ?", workspaceID, ids).
				Updates(map[string]any{"human_takeover": true, "assigned_agent_id": nil,
					"ai_state": "escalated", "flow_state": model.SupportConversationFlowStateWaitingForHuman,
					"ai_active_run_id": nil, "ai_control_version": gorm.Expr("ai_control_version + 1")}).Error
		})
		if err != nil {
			return nil, nil, err
		}
		if s.supportAIService != nil {
			for _, conv := range stopped {
				s.supportAIService.cancelControlledRun(ctx, workspaceID, conv.ID, derefString(conv.AIActiveRunID))
			}
		}
	} else if err := s.installationRepo.UpdateSettings(ctx, inst, previous); err != nil {
		return nil, nil, err
	}

	// Broadcast config update to all connected widget clients in this workspace
	if configResp, err := s.buildWidgetConfigResponse(ctx, inst); err == nil {
		configData, _ := json.Marshal(configResp)
		s.wsPublisher.Publish(websocket.Event{
			Action:      "config_updated",
			Entity:      "support_widget",
			EntityID:    inst.ID,
			WorkspaceID: workspaceID,
			Data:        configData,
		})
	} else {
		slog.ErrorContext(ctx, "failed to build updated support widget config", "error", err, "workspace_id", workspaceID)
	}

	slog.InfoContext(ctx, "updated support installation settings", "workspace_id", workspaceID)
	return inst, &merged, nil
}

// RegenerateWidgetKey generates a new widget key + secret key.
// If no installation exists yet, one is created with default settings.
// Regenerating also rotates the identity signing secret, so it is audited.
func (s *SupportInboxService) RegenerateWidgetKey(ctx context.Context, workspaceID, actorUserID string) (*model.SupportWidgetInstallation, *model.SupportInboxSettings, error) {
	inst, err := s.installationRepo.GetByWorkspace(ctx, workspaceID)
	if err != nil {
		return nil, nil, err
	}

	// No installation yet — create one (handles edge cases where seeding was missed).
	if inst == nil {
		inst, settings, err := s.GetInstallation(ctx, workspaceID)
		if err != nil {
			return nil, nil, fmt.Errorf("create widget installation: %w", err)
		}
		return inst, settings, nil
	}

	newWidgetKey, err := generateSecureToken(16)
	if err != nil {
		return nil, nil, fmt.Errorf("generate widget key: %w", err)
	}
	newSecretKey, err := generateSecureToken(32)
	if err != nil {
		return nil, nil, fmt.Errorf("generate secret key: %w", err)
	}

	if err := s.installationRepo.RegenerateKeys(ctx, inst.ID, newWidgetKey, newSecretKey, actorUserID); err != nil {
		return nil, nil, err
	}

	inst.WidgetKey = newWidgetKey
	inst.SecretKey = newSecretKey

	settings := parseSettings(inst.Settings)
	slog.InfoContext(ctx, "regenerated support widget keys", "workspace_id", workspaceID, "installation_id", inst.ID)
	return inst, &settings, nil
}

// RevealWidgetSecret returns the current identity signing secret for an
// administrator and records the access. The secret is never logged.
func (s *SupportInboxService) RevealWidgetSecret(ctx context.Context, workspaceID, actorUserID string) (string, error) {
	if strings.TrimSpace(actorUserID) == "" {
		return "", fmt.Errorf("an authenticated administrator is required")
	}
	inst, err := s.installationRepo.GetByWorkspace(ctx, workspaceID)
	if err != nil {
		return "", err
	}
	if inst == nil || strings.TrimSpace(inst.SecretKey) == "" {
		return "", fmt.Errorf("no signing secret found for this workspace")
	}
	if err := s.installationRepo.RecordSecretReveal(ctx, inst, actorUserID); err != nil {
		return "", err
	}
	slog.InfoContext(ctx, "revealed support widget signing secret",
		"workspace_id", workspaceID,
		"installation_id", inst.ID,
		"actor_user_id", actorUserID,
	)
	return inst.SecretKey, nil
}

// RotateWidgetSecret rotates the S2S/signing secret without changing the public widget key.
func (s *SupportInboxService) RotateWidgetSecret(ctx context.Context, workspaceID, actorUserID string) (string, error) {
	inst, err := s.installationRepo.GetByWorkspace(ctx, workspaceID)
	if err != nil {
		return "", err
	}
	if inst == nil {
		return "", fmt.Errorf("no widget installation found for this workspace")
	}
	secretKey, err := generateSecureToken(32)
	if err != nil {
		return "", fmt.Errorf("generate secret key: %w", err)
	}
	if err := s.installationRepo.RotateSecret(ctx, inst.ID, secretKey, actorUserID); err != nil {
		return "", err
	}
	slog.InfoContext(ctx, "rotated support widget server/signing secret",
		"workspace_id", workspaceID,
		"installation_id", inst.ID,
		"actor_user_id", actorUserID,
	)
	return secretKey, nil
}

// SeedWorkspaceDefaults creates default support inbox data for a new workspace.
func (s *SupportInboxService) SeedWorkspaceDefaults(ctx context.Context, workspaceID, actorID string) error {
	if s.installationRepo != nil {
		existing, err := s.installationRepo.GetByWorkspace(ctx, workspaceID)
		if err != nil {
			return fmt.Errorf("check existing installation: %w", err)
		}
		if existing == nil {
			widgetKey, err := generateSecureToken(16)
			if err != nil {
				return fmt.Errorf("generate widget key: %w", err)
			}
			secretKey, err := generateSecureToken(32)
			if err != nil {
				return fmt.Errorf("generate secret key: %w", err)
			}

			defaults := model.DefaultSupportInboxSettings()
			defaults.AIAgentID = s.defaultSupportAgentID(ctx, workspaceID)
			raw, err := json.Marshal(defaults)
			if err != nil {
				return fmt.Errorf("marshal default settings: %w", err)
			}

			inst := &model.SupportWidgetInstallation{
				WorkspaceID:              workspaceID,
				WidgetKey:                widgetKey,
				SecretKey:                secretKey,
				AllowedOrigins:           model.DocsStringArray(s.websiteOriginDefaults(ctx, workspaceID)),
				IdentityVerificationMode: deployment.WidgetIdentityMode,
				Settings:                 string(raw),
				Active:                   true,
			}
			if err := s.installationRepo.Create(ctx, inst); err != nil {
				return fmt.Errorf("create widget installation: %w", err)
			}

			slog.InfoContext(ctx, "seeded support widget installation", "workspace_id", workspaceID, "installation_id", inst.ID)
		}
	}
	if err := s.seedDefaultCannedResponses(ctx, workspaceID, actorID); err != nil {
		return fmt.Errorf("seed default shortcuts: %w", err)
	}
	return nil
}

// defaultSupportAgentID returns the workspace's built-in Support Agent, or nil
// when it has not been seeded yet.
func (s *SupportInboxService) defaultSupportAgentID(ctx context.Context, workspaceID string) *string {
	if s.agentRepo == nil {
		return nil
	}
	agent, err := s.agentRepo.GetSystemByPreset(ctx, workspaceID, model.AgentPresetSupportAgent)
	if err != nil {
		slog.WarnContext(ctx, "look up default support agent", "error", err, "workspace_id", workspaceID)
		return nil
	}
	if agent == nil {
		return nil
	}
	return &agent.ID
}

// BindDefaultSupportAgent points a new installation at the built-in Support
// Agent when no agent has been chosen. AI replies stay off until an admin
// turns them on; this only removes the "pick an agent" step in front of
// that switch. It never replaces an agent that is already set.
func (s *SupportInboxService) BindDefaultSupportAgent(ctx context.Context, workspaceID string) error {
	if s.installationRepo == nil {
		return nil
	}
	inst, err := s.installationRepo.GetByWorkspace(ctx, workspaceID)
	if err != nil {
		return fmt.Errorf("get widget installation: %w", err)
	}
	if inst == nil {
		return nil
	}
	settings := parseSettings(inst.Settings)
	if strings.TrimSpace(derefString(settings.AIAgentID)) != "" {
		return nil
	}
	agentID := s.defaultSupportAgentID(ctx, workspaceID)
	if agentID == nil {
		return nil
	}
	settings.AIAgentID = agentID
	raw, err := json.Marshal(settings)
	if err != nil {
		return fmt.Errorf("marshal support settings: %w", err)
	}
	inst.Settings = string(raw)
	if err := s.installationRepo.Update(ctx, inst); err != nil {
		return fmt.Errorf("bind default support agent: %w", err)
	}
	slog.InfoContext(ctx, "bound default support agent", "workspace_id", workspaceID, "agent_id", *agentID)
	return nil
}

func (s *SupportInboxService) seedDefaultCannedResponses(ctx context.Context, workspaceID, actorID string) error {
	if s.cannedResponseRepo == nil {
		return nil
	}
	existing, err := s.cannedResponseRepo.List(ctx, workspaceID)
	if err != nil {
		return err
	}
	if len(existing) > 0 {
		return nil
	}
	for _, def := range defaultSupportCannedResponses {
		response := &model.SupportCannedResponse{
			WorkspaceID: workspaceID,
			ShortCode:   def.ShortCode,
			Content:     def.Content,
			Tag:         def.Tag,
			CreatedByID: actorID,
		}
		if err := s.cannedResponseRepo.Create(ctx, response); err != nil {
			if isDuplicateCannedResponseError(err) {
				continue
			}
			return err
		}
	}
	slog.InfoContext(ctx, "seeded support shortcut defaults", "workspace_id", workspaceID, "count", len(defaultSupportCannedResponses))
	return nil
}

// ListCannedResponses returns all canned responses for a workspace.
func (s *SupportInboxService) ListCannedResponses(ctx context.Context, workspaceID string) ([]model.SupportCannedResponse, error) {
	return s.cannedResponseRepo.List(ctx, workspaceID)
}

// SearchCannedResponses returns canned responses matching a query.
func (s *SupportInboxService) SearchCannedResponses(ctx context.Context, workspaceID, query string) ([]model.SupportCannedResponse, error) {
	return s.cannedResponseRepo.Search(ctx, workspaceID, query)
}

// normalizeCannedResponseRequest validates a shortcut. requireBody checks
// that it inserts text or runs actions; updates check that after merging in
// the stored actions.
func normalizeCannedResponseRequest(req model.CannedResponseRequest, requireBody bool) (model.CannedResponseRequest, error) {
	req.ShortCode = strings.TrimSpace(req.ShortCode)
	req.Content = strings.TrimSpace(req.Content)
	if req.Tag != nil {
		tag := strings.TrimSpace(*req.Tag)
		req.Tag = &tag
	}
	if req.Actions != nil {
		actions, err := NormalizeSupportConversationActions(*req.Actions)
		if err != nil {
			return req, fmt.Errorf("%w: %s", ErrCannedResponseInvalid, strings.TrimPrefix(err.Error(), ErrSupportActionsInvalid.Error()+": "))
		}
		req.Actions = &actions
	}
	if req.ShortCode == "" {
		return req, fmt.Errorf("%w: shortcut and content are required", ErrCannedResponseInvalid)
	}
	// A macro with actions may insert no text.
	if requireBody && req.Content == "" && (req.Actions == nil || req.Actions.Empty()) {
		return req, fmt.Errorf("%w: shortcut and content are required", ErrCannedResponseInvalid)
	}
	if !strings.HasPrefix(req.ShortCode, "!") || strings.ContainsAny(req.ShortCode, " \t\r\n") {
		return req, fmt.Errorf("%w: shortcut must start with ! and contain no spaces", ErrCannedResponseInvalid)
	}
	if len(req.ShortCode) < 2 {
		return req, fmt.Errorf("%w: shortcut must have at least one character after !", ErrCannedResponseInvalid)
	}
	if req.Tag == nil || *req.Tag == "" {
		tag := "General"
		req.Tag = &tag
	}
	return req, nil
}

// isDuplicateCannedResponseError detects a race-condition violation of the
// (workspace_id, short_code) unique index. The pre-flight GetByShortCode check
// covers the common case; this fallback only fires when two creates land
// between that lookup and the INSERT.
func isDuplicateCannedResponseError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return true
	}
	return strings.Contains(strings.ToLower(err.Error()), cannedResponseShortCodeIndex)
}

// CreateCannedResponse creates a new canned response.
func (s *SupportInboxService) CreateCannedResponse(ctx context.Context, workspaceID string, req model.CannedResponseRequest, createdByID string) (*model.SupportCannedResponse, error) {
	req, err := normalizeCannedResponseRequest(req, true)
	if err != nil {
		return nil, err
	}
	if err := s.validateMacroReferences(ctx, workspaceID, req.Actions); err != nil {
		return nil, err
	}
	existing, err := s.cannedResponseRepo.GetByShortCode(ctx, workspaceID, req.ShortCode)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		return nil, ErrCannedResponseDuplicate
	}

	response := &model.SupportCannedResponse{
		WorkspaceID: workspaceID,
		ShortCode:   req.ShortCode,
		Content:     req.Content,
		Tag:         *req.Tag,
		CreatedByID: createdByID,
	}
	if req.Actions != nil {
		response.Actions = *req.Actions
	}
	if err := s.cannedResponseRepo.Create(ctx, response); err != nil {
		if isDuplicateCannedResponseError(err) {
			return nil, ErrCannedResponseDuplicate
		}
		return nil, fmt.Errorf("create canned response: %w", err)
	}
	return response, nil
}

// UpdateCannedResponse updates an existing canned response.
func (s *SupportInboxService) UpdateCannedResponse(ctx context.Context, workspaceID, id string, req model.CannedResponseRequest) (*model.SupportCannedResponse, error) {
	req, err := normalizeCannedResponseRequest(req, false)
	if err != nil {
		return nil, err
	}
	if err := s.validateMacroReferences(ctx, workspaceID, req.Actions); err != nil {
		return nil, err
	}
	response, err := s.cannedResponseRepo.GetByID(ctx, workspaceID, id)
	if err != nil {
		return nil, err
	}
	if response == nil {
		return nil, fmt.Errorf("canned response not found")
	}
	existing, err := s.cannedResponseRepo.GetByShortCode(ctx, workspaceID, req.ShortCode)
	if err != nil {
		return nil, err
	}
	if existing != nil && existing.ID != id {
		return nil, ErrCannedResponseDuplicate
	}

	response.ShortCode = req.ShortCode
	response.Content = req.Content
	response.Tag = *req.Tag
	if req.Actions != nil {
		response.Actions = *req.Actions
	}
	if response.Content == "" && response.Actions.Empty() {
		return nil, fmt.Errorf("%w: shortcut and content are required", ErrCannedResponseInvalid)
	}

	if err := s.cannedResponseRepo.Update(ctx, response); err != nil {
		if isDuplicateCannedResponseError(err) {
			return nil, ErrCannedResponseDuplicate
		}
		return nil, fmt.Errorf("update canned response: %w", err)
	}
	return response, nil
}

// validateMacroReferences checks that a macro's tags, inbox and assignee
// exist in the workspace, so it does not fail halfway when used. Inbox
// access for the assignee is checked when the macro runs.
func (s *SupportInboxService) validateMacroReferences(ctx context.Context, workspaceID string, actions *model.SupportConversationActions) error {
	if actions == nil || actions.Empty() {
		return nil
	}
	invalid := func(message string) error { return fmt.Errorf("%w: %s", ErrCannedResponseInvalid, message) }
	if len(actions.AddTagIDs)+len(actions.RemoveTagIDs) > 0 && s.tagRepo != nil {
		tags, err := s.tagRepo.ListByWorkspace(ctx, workspaceID)
		if err != nil {
			return err
		}
		known := make(map[string]bool, len(tags))
		for _, tag := range tags {
			known[tag.ID] = true
		}
		for _, id := range append(append([]string{}, actions.AddTagIDs...), actions.RemoveTagIDs...) {
			if !known[id] {
				return invalid("a tag in the actions no longer exists")
			}
		}
	}
	if actions.MailboxID != nil && *actions.MailboxID != "shared" && s.mailboxRepo != nil {
		mailboxes, err := s.mailboxRepo.ListByWorkspace(ctx, workspaceID, false)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(mailboxes, func(mailbox model.SupportMailbox) bool { return mailbox.ID == *actions.MailboxID }) {
			return invalid("the inbox in the actions does not exist")
		}
	}
	if actions.AssignUserID != nil && *actions.AssignUserID != "" && s.workspaceRepo != nil {
		members, err := s.workspaceRepo.ListSupportAssignableMembers(ctx, workspaceID, nil)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(members, func(member model.AssignableMember) bool {
			return member.UserID != nil && *member.UserID == *actions.AssignUserID
		}) {
			return invalid("the assignee cannot be assigned support conversations")
		}
	}
	return nil
}

// DeleteCannedResponse deletes a canned response.
func (s *SupportInboxService) DeleteCannedResponse(ctx context.Context, workspaceID, id string) error {
	return s.cannedResponseRepo.Delete(ctx, workspaceID, id)
}

// ErrPortalReplyDeliveryUnavailable reports that anonymous portal intake
// cannot be enabled because agents could not reply to submitters by email.
var ErrPortalReplyDeliveryUnavailable = errors.New("requests without sign-in need outbound email: an application email sender for confirmations, plus Redis and the Postmark reply server so agents can reply")

func (s *SupportInboxService) validatePortalSettings(ctx context.Context, workspaceID string, merged model.SupportInboxSettings, req model.UpdateInstallationSettingsRequest) error {
	switch merged.PortalAccessMode {
	case model.SupportPortalAccessModeApprovedContacts, model.SupportPortalAccessModeAnyVerifiedEmail, model.SupportPortalAccessModeCompanyMembers:
	default:
		return fmt.Errorf("unsupported portal access mode")
	}
	switch merged.PortalCCMode {
	case "", model.SupportPortalCCColleagues, model.SupportPortalCCAny:
	default:
		return fmt.Errorf("portal_cc_mode must be empty, colleagues or any")
	}
	if merged.PortalAIMode != model.SupportPortalAIModeOff && merged.PortalAIMode != model.SupportPortalAIModeInternalNote {
		return fmt.Errorf("portal_ai_mode must be off or internal_note: people answer portal requests, and AI can only suggest replies privately")
	}
	if merged.PortalAIMode != model.SupportPortalAIModeOff {
		agentID := strings.TrimSpace(derefString(merged.PortalAIAgentID))
		if agentID == "" {
			agentID = strings.TrimSpace(derefString(merged.AIAgentID))
		}
		if agentID == "" || s.agentRepo == nil {
			return fmt.Errorf("a support agent is required for portal AI")
		}
		agent, err := s.agentRepo.GetByID(ctx, workspaceID, agentID)
		if err != nil || agent == nil {
			return fmt.Errorf("selected portal AI agent was not found")
		}
		if err := validateAgentTarget(agent, "support_conversation"); err != nil {
			return fmt.Errorf("selected portal AI agent must support conversations: %w", err)
		}
	}
	// Only a request that turns anonymous intake on is refused, so unrelated
	// saves keep working if delivery is later unconfigured; the portal itself
	// stops offering intake at runtime in that case.
	if req.PortalAnonymousIntakeEnabled != nil && *req.PortalAnonymousIntakeEnabled && !s.PortalIntakeEmailAvailable() {
		return ErrPortalReplyDeliveryUnavailable
	}
	return nil
}

// PortalReplyDeliveryAvailable reports whether agent replies on portal
// requests can reach customers by email.
func (s *SupportInboxService) PortalReplyDeliveryAvailable() bool {
	return s.emailFallbackService.ReplyDeliveryAvailable()
}

// SetPortalConfirmationEmailReady registers the check for the application
// sender that emails portal confirmations and intake receipts.
func (s *SupportInboxService) SetPortalConfirmationEmailReady(ready func() bool) {
	s.portalConfirmationEmailReady = ready
}

// PortalIntakeEmailAvailable reports whether anonymous portal intake can
// email its submitter: a confirmation or receipt from the application sender,
// and later agent replies through support email.
func (s *SupportInboxService) PortalIntakeEmailAvailable() bool {
	return s.portalConfirmationEmailReady != nil && s.portalConfirmationEmailReady() && s.PortalReplyDeliveryAvailable()
}
