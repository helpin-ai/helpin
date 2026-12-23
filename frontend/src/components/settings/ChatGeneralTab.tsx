import { PrivacyNoticeSettings } from './chat-widget/PrivacyNoticeSettings';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card';
import { SettingsSection } from './SettingsSection';
import { QuietSelect } from '@/components/design-system/quiet-select';
import { Select as AISelect, SelectTrigger as AISelectTrigger, SelectValue as AISelectValue, SelectContent as AISelectContent, SelectItem as AISelectItem } from '@/components/design-system/quiet-dropdown-select';
import { SupportAIPreview } from "./SupportAIPreview";
import { WidgetOriginSettings } from './chat-widget/WidgetOriginSettings';
import { brandingDescription } from '@edition';
import { AIReplyChannelsSelect, getAIReplyChannels, type AIReplyChannels } from './chat-widget/AIReplyChannelsSelect';
import { AIFollowUpSettings } from './chat-widget/AIFollowUpSettings';
import { useState } from 'react';
import { isDefaultWelcomeMessage } from '@helpin-ai/widget-core';
import { QuietUnderlineInput, QuietUnderlineTextarea } from '@/components/design-system/quiet';
import { SettingsRow, SettingsSubheading, SettingsSwitch } from './SettingsFields';
import { BrandingSummary, SettingsChoices, SettingsImage, ThemeSetting } from './SettingsBranding';
import { useSettingsAutosave } from '@/hooks/useSettingsAutosave';
import { SettingsAutosaveGuard } from './SettingsAutosaveGuard';
import { SettingsSaveBar } from './SettingsSaveBar';
import { settingsToolbarRef } from './settingsToolbarRef';
import { SettingsSaveStatus } from './SettingsSaveStatus';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { TimezoneSelector } from './TimezoneSelector';
import { Switch } from '@/components/ui/switch';
import { HelpSpacesPicker } from './HelpSpacesPicker';
import { toggleHelpSpaceId } from './helpSpaces';
import { Skeleton } from '@/components/ui/skeleton';
import { Textarea } from '@/components/ui/textarea';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { DEFAULT_PRIVACY_NOTICE_TEXT, getPrivacyPolicyURL, formatReplyTimeCopy, SPECIAL_NOTICE_MAX_LENGTH } from '@helpin-ai/shared';
import { toast } from 'sonner';
import { Shield01Icon, CursorPointer01Icon, Copy01Icon, CodeIcon, Message01Icon, HelpCircleIcon, PaintBoardIcon, Key01Icon, BotIcon, UserIcon, StarIcon, GlobeIcon } from '@/lib/icons';
import { useChatSettings, useUpdateChatSettings, useRegenerateWidgetKey, useDocsSpaces } from '@/hooks/queries';
import { useWorkspaceBilling } from '@edition';
import { useSupportAgents, useSupportMailboxes } from '@/hooks/queries/useSupport';
import { useWorkspaceTeams } from '@/hooks/useWorkspaceTeams';
import { WidgetPreview } from './WidgetPreview';
import { CodeBlock } from '@/components/ui/code-block';
import { BrandColorPicker } from '@/components/pm/ColorPicker';
import { useAuthStore } from '@/stores/authStore';
import { useWorkspaceStore } from '@/stores/workspaceStore';
import { cn } from '@/lib/utils';
import type { BusinessHoursDay, SupportWidgetQuickOption } from '@/lib/pmTypes';
import { canRemoveHelpinBranding, COLOR_SCHEME_OPTIONS, DEFAULT_EMAIL_FALLBACK_DELAY_SECS, ICON_OPTIONS, NO_AGENT_VALUE } from './chat-widget/constants';
import { PreviewLayout } from './chat-widget/PreviewLayout';
import { BusinessHoursEditor } from './chat-widget/BusinessHoursEditor';
import { businessHoursDayIssue } from './chat-widget/businessHours';
import {
  buildPreviewAvailability,
  normalizeBusinessHoursSchedule,
  previewEscalationMessage,
  sortHelpSpaceIds,
  type ChatSettingsDraft,
} from './chat-widget/utils';
import { DelayedTeamReplySettings } from './chat-widget/DelayedTeamReplySettings';
import { DEFAULT_DELAYED_TEAM_REPLY_MINUTES, DEFAULT_DELAYED_TEAM_REPLY_MESSAGE, DEFAULT_DELAYED_TEAM_REPLY_MESSAGE_NO_EMAIL } from './chat-widget/delayedTeamReply';
import { EmailHandoffSettings } from './chat-widget/EmailHandoffSettings';
import { DEFAULT_EMAIL_HANDOFF_MESSAGE, DEFAULT_EMAIL_HANDOFF_MESSAGE_AFTER_HOURS } from './chat-widget/emailHandoff';
import { CHAT_WIDGET_ESCALATION_TABS } from './chat-widget/escalationTabs';
import {
  CHAT_WIDGET_AI_RESPONSE_MODES,
  DEFAULT_CHAT_WIDGET_AI_RESPONSE_MODE,
  getChatWidgetAIResponseModeForUI,
  isChatWidgetAIResponseModeActive,
  isChatWidgetAIFirst,
} from './chat-widget/responseModes';
import { getChatWidgetAIAssistantEnableBlocker } from './chat-widget/aiAssistantReadiness';
import { DEFAULT_AI_HANDOFF_FOLLOWUPS, formatAIHandoffFollowupOption } from './chat-widget/handoffFollowups';
import { buildWidgetInstallPrompt, type WidgetInstallFramework } from './chat-widget/installPrompts';
import { WidgetInstallAIPrompt } from './chat-widget/WidgetInstallAIPrompt';
import { CuratedGuidanceField } from './CuratedGuidanceField';
import { WelcomeMessageSettings } from './chat-widget/WelcomeMessageSettings';
import { QuickOptionsSettings } from './chat-widget/QuickOptionsSettings';

/* ── Main component ──────────────────────────────────────────────────── */

type ChatGeneralTabMode = 'chat-widget' | 'ai-assistant';


export function ChatGeneralTab({ workspaceId, mode = 'chat-widget', canManageSigningSecret = false }: {
  workspaceId: string;
  mode?: ChatGeneralTabMode;
  canManageSigningSecret?: boolean;
}) {
  return <ChatGeneralSettings key={`${workspaceId}:${mode}`} workspaceId={workspaceId} mode={mode} canManageSigningSecret={canManageSigningSecret} />;
}

function ChatGeneralSettings({ workspaceId, mode, canManageSigningSecret }: { workspaceId: string; mode: ChatGeneralTabMode; canManageSigningSecret: boolean }) {
  const publicConfig = useAuthStore((s) => s.configuration);
  const widgetHost = publicConfig?.public_widget_url || window.location.origin;
  const sdkURL = publicConfig?.public_sdk_url || `${widgetHost}/sdk/lib.js`;
  const workspace = useWorkspaceStore((s) => s.currentWorkspace);
  const isAIAssistantPage = mode === 'ai-assistant';
  const { data, isLoading, refetch: refetchSettings } = useChatSettings(workspaceId);
  const { data: docsSpaces = [], isLoading: docsSpacesLoading } = useDocsSpaces(workspaceId);
  const { data: billing, isLoading: billingLoading } = useWorkspaceBilling(workspaceId);
  const updateMutation = useUpdateChatSettings(workspaceId);
  const regenerateKeyMutation = useRegenerateWidgetKey(workspaceId);
  const { teams } = useWorkspaceTeams(workspaceId);
  const { data: supportAgents = [] } = useSupportAgents(workspaceId);
  const { data: supportMailboxes = [] } = useSupportMailboxes(workspaceId);

  const [snippetTab, setSnippetTab] = useState<WidgetInstallFramework>('html');

  // Identity state
  const [emailCaptureTiming, setEmailCaptureTiming] = useState<'after_ai_reply' | 'before_handoff' | 'never'>('after_ai_reply');
  const [requirePhone, setRequirePhone] = useState(false);
  const [welcomeMessage, setWelcomeMessage] = useState('');
  const [quickOptions, setQuickOptions] = useState<SupportWidgetQuickOption[]>([]);
  const [quickOptionsShowWhenClosed, setQuickOptionsShowWhenClosed] = useState(true);
  const [quickOptionsShowGreeting, setQuickOptionsShowGreeting] = useState(true);
  const [privacyNoticeEnabled, setPrivacyNoticeEnabled] = useState(false);
  const [privacyPolicyUrl, setPrivacyPolicyUrl] = useState('');
  const [privacyNoticeText, setPrivacyNoticeText] = useState(DEFAULT_PRIVACY_NOTICE_TEXT);

  // Appearance state
  const [brandColor, setBrandColor] = useState('#6366F1');
  const [showBranding, setShowBranding] = useState(true);
  const [launcherPosition, setLauncherPosition] = useState('bottom_right');
  const [launcherIcon, setLauncherIcon] = useState('chat_bubble');
  const [colorScheme, setColorScheme] = useState('light');
  const [buttonColor, setButtonColor] = useState('#000000');
  const [buttonIconColor, setButtonIconColor] = useState('#FFFFFF');
  const [logoUrl, setLogoUrl] = useState('');
  const [aiDisplayName, setAIDisplayName] = useState('');
  const [widgetName, setWidgetName] = useState('');
  const [widgetAvatarUrl, setWidgetAvatarUrl] = useState('');
  const [widgetHelpSpaceIds, setWidgetHelpSpaceIds] = useState<string[]>([]);


  // AI & Routing state
  const [aiEnabled, setAiEnabled] = useState(false);
  const [aiEnableAttempted, setAiEnableAttempted] = useState(false);
  const [aiAgentId, setAiAgentId] = useState(NO_AGENT_VALUE);
  const [confidenceThreshold, setConfidenceThreshold] = useState('0.7');
  const [aiReplyChannels, setAiReplyChannels] = useState<AIReplyChannels>('chat');
  const [aiResponseMode, setAiResponseMode] = useState(DEFAULT_CHAT_WIDGET_AI_RESPONSE_MODE);
  const [aiFollowUpEnabled, setAiFollowUpEnabled] = useState(true);
  const [aiEmailCodeCheck, setAiEmailCodeCheck] = useState(false);
  const [aiFollowUpDelay, setAiFollowUpDelay] = useState(24);
  const [aiFollowUpClose, setAiFollowUpClose] = useState(1);
  const [aiFollowUpSecondDelay, setAiFollowUpSecondDelay] = useState(24);
  const [aiMaxFollowups, setAiMaxFollowups] = useState(DEFAULT_AI_HANDOFF_FOLLOWUPS);
  const [showTalkToHuman, setShowTalkToHuman] = useState(true);
  const [escalationMessage, setEscalationMessage] = useState('Let me connect you with a team member who can help further.');
  const [escalationMessageBusy, setEscalationMessageBusy] = useState('');
  const [escalationMessageAfterHours, setEscalationMessageAfterHours] = useState('');
  const [emailHandoffMessage, setEmailHandoffMessage] = useState(DEFAULT_EMAIL_HANDOFF_MESSAGE);
  const [emailHandoffMessageAfterHours, setEmailHandoffMessageAfterHours] = useState(DEFAULT_EMAIL_HANDOFF_MESSAGE_AFTER_HOURS);
  const [delayedTeamReplyMinutes, setDelayedTeamReplyMinutes] = useState(DEFAULT_DELAYED_TEAM_REPLY_MINUTES);
  const [delayedTeamReplyMessage, setDelayedTeamReplyMessage] = useState(DEFAULT_DELAYED_TEAM_REPLY_MESSAGE);
  const [delayedTeamReplyMessageNoEmail, setDelayedTeamReplyMessageNoEmail] = useState(DEFAULT_DELAYED_TEAM_REPLY_MESSAGE_NO_EMAIL);
  const [handoffBehavior, setHandoffBehavior] = useState('unassigned');
  const [handoffTeamId, setHandoffTeamId] = useState<string | null>(null);
  const [aiHandoffMailboxId, setAiHandoffMailboxId] = useState<string | null>(null);
  const [businessHoursEnabled, setBusinessHoursEnabled] = useState(false);
  const [timezone, setTimezone] = useState('America/New_York');
  const [schedule, setSchedule] = useState<Record<string, BusinessHoursDay>>({});
  const [outsideMessage, setOutsideMessage] = useState('');
  const [replyTimePreset, setReplyTimePreset] = useState<string>('few_minutes');
  const [replyTimeCustomMinutes, setReplyTimeCustomMinutes] = useState<number | null>(null);
  const [specialNoticeText, setSpecialNoticeText] = useState<string>('');
  const [emailFallbackDelaySecs, setEmailFallbackDelaySecs] = useState(DEFAULT_EMAIL_FALLBACK_DELAY_SECS);
  const [emailFallbackFromName, setEmailFallbackFromName] = useState('');
  const [emailFallbackMaxDeliveryAgeMins, setEmailFallbackMaxDeliveryAgeMins] = useState(10);
  const [csatEnabled, setCsatEnabled] = useState(false);
  const [fileUploadsEnabled, setFileUploadsEnabled] = useState(true);
  const [forceVisitorIdentity, setForceVisitorIdentity] = useState(false);

  // Accordion state
  const [greetingOpen, setGreetingOpen] = useState(false);
  const [privacyOpen, setPrivacyOpen] = useState(false);

  const canRemoveBranding = canRemoveHelpinBranding(billing);
  const effectiveShowBranding = canRemoveBranding ? showBranding : true;

  const [hydrated, setHydrated] = useState(false);
  const [savedQuickOptions, setSavedQuickOptions] = useState<Pick<ChatSettingsDraft, 'quick_options' | 'quick_options_show_when_closed' | 'quick_options_show_greeting'>>({});

  // Load the saved settings into the form once, before the first paint.
  if (data?.settings && !billingLoading && !hydrated) {
    const s = data.settings;
    const normalizedSchedule = normalizeBusinessHoursSchedule(s.business_hours_schedule);
    const sortedHelpSpaceIds = sortHelpSpaceIds(s.widget_help_space_ids);

    setHydrated(true);

    setEmailCaptureTiming(s.email_capture_timing ?? (s.require_email_before_chat ? 'before_handoff' : 'never'));
    setRequirePhone(s.require_phone_after_email);
    setWelcomeMessage(s.welcome_message);
    setSavedQuickOptions({
      quick_options: s.quick_options ?? [],
      quick_options_show_when_closed: s.quick_options_show_when_closed ?? true,
      quick_options_show_greeting: s.quick_options_show_greeting ?? true,
    });
    setQuickOptions(s.quick_options ?? []);
    setQuickOptionsShowWhenClosed(s.quick_options_show_when_closed ?? true);
    setQuickOptionsShowGreeting(s.quick_options_show_greeting ?? true);
    setPrivacyNoticeEnabled(s.privacy_notice_enabled ?? false);
    setPrivacyPolicyUrl(s.privacy_policy_url ?? '');
    setPrivacyNoticeText(s.privacy_notice_text || DEFAULT_PRIVACY_NOTICE_TEXT);
    setBrandColor(s.brand_color);
    setShowBranding(canRemoveBranding ? s.show_branding : true);
    setLauncherPosition(s.launcher_position);
    setLauncherIcon(s.launcher_icon);
    setColorScheme(s.color_scheme || 'light');
    setButtonColor(s.button_color || '#000000');
    setButtonIconColor(s.button_icon_color || '#FFFFFF');
    setLogoUrl(s.logo_url || '');
    setWidgetName(s.widget_name || '');
    setAIDisplayName(s.ai_display_name || '');
    setWidgetAvatarUrl(s.widget_avatar_url || '');
    setWidgetHelpSpaceIds(sortedHelpSpaceIds);
    setAiEnabled(s.ai_enabled && isChatWidgetAIResponseModeActive(s.ai_response_mode));
    setAiAgentId(s.ai_agent_id ?? NO_AGENT_VALUE);
    setConfidenceThreshold(String(s.ai_confidence_threshold));
    setAiResponseMode(getChatWidgetAIResponseModeForUI(s.ai_response_mode));
    setAiReplyChannels(getAIReplyChannels(s.ai_reply_channels));
    setAiFollowUpEnabled(s.ai_follow_up_enabled ?? true);
    setAiEmailCodeCheck(s.ai_email_code_check_enabled ?? false);
    setAiFollowUpDelay(s.ai_follow_up_delay_hours ?? 24);
    setAiFollowUpClose(s.ai_follow_up_close_hours ?? 1);
    setAiFollowUpSecondDelay(s.ai_follow_up_second_delay_hours ?? 24);
    setAiMaxFollowups(s.ai_max_followups ?? DEFAULT_AI_HANDOFF_FOLLOWUPS);
    setShowTalkToHuman(s.show_talk_to_human);
    setEscalationMessage(s.escalation_message || 'Let me connect you with a team member who can help further.');
    setEscalationMessageBusy(s.escalation_message_busy ?? '');
    setEscalationMessageAfterHours(s.escalation_message_after_hours ?? '');
    setEmailHandoffMessage(s.email_handoff_message || DEFAULT_EMAIL_HANDOFF_MESSAGE);
    setEmailHandoffMessageAfterHours(s.email_handoff_message_after_hours || DEFAULT_EMAIL_HANDOFF_MESSAGE_AFTER_HOURS);
    setDelayedTeamReplyMinutes(s.delayed_team_reply_minutes ?? DEFAULT_DELAYED_TEAM_REPLY_MINUTES);
    setDelayedTeamReplyMessage(s.delayed_team_reply_message ?? DEFAULT_DELAYED_TEAM_REPLY_MESSAGE);
    setDelayedTeamReplyMessageNoEmail(s.delayed_team_reply_message_no_email ?? DEFAULT_DELAYED_TEAM_REPLY_MESSAGE_NO_EMAIL);
    setHandoffBehavior(s.handoff_behavior);
    setHandoffTeamId(s.handoff_team_id);
    setAiHandoffMailboxId(s.ai_handoff_mailbox_id);
    setBusinessHoursEnabled(s.business_hours_enabled);
    setTimezone(s.business_hours_timezone);
    setSchedule(normalizedSchedule);
    setOutsideMessage(s.outside_hours_message);
    setReplyTimePreset(s.reply_time_preset ?? 'few_minutes');
    setReplyTimeCustomMinutes(s.reply_time_custom_minutes ?? null);
    setSpecialNoticeText(s.special_notice_text ?? '');
    setEmailFallbackDelaySecs(s.email_fallback_delay_secs ?? DEFAULT_EMAIL_FALLBACK_DELAY_SECS);
    setEmailFallbackFromName(s.email_fallback_from_name ?? '');
    setEmailFallbackMaxDeliveryAgeMins(Math.round((s.email_fallback_max_delivery_age_secs ?? 600) / 60));
    setCsatEnabled(s.csat_enabled);
    setFileUploadsEnabled(s.file_uploads_enabled ?? true);
    setForceVisitorIdentity(s.force_visitor_identity ?? false);
  }

  const aiAssistantEnableBlocker = getChatWidgetAIAssistantEnableBlocker({
    aiAgentId,
    supportAgentCount: supportAgents.length,
  });
  const showAIAssistantEnableBlocker = Boolean(aiAssistantEnableBlocker && (aiEnableAttempted || aiEnabled));

  const businessHoursSchedule = normalizeBusinessHoursSchedule(schedule);
  // Days whose times cannot be saved show their own message; saving waits until they are fixed.
  const scheduleHasIssue = businessHoursEnabled && Object.values(businessHoursSchedule).some((day) => businessHoursDayIssue(day) !== null);
  const privacyNoticeError = privacyNoticeEnabled && !getPrivacyPolicyURL(privacyPolicyUrl)
    ? 'Enter a valid Privacy Policy URL to save your changes.'
    : privacyNoticeEnabled && !privacyNoticeText.trim()
      ? 'Enter notice text to save your changes.'
      : undefined;
  const settingsDraft: ChatSettingsDraft = {
    email_capture_timing: emailCaptureTiming,
    require_email_before_chat: emailCaptureTiming !== 'never',
    require_phone_after_email: requirePhone,
    welcome_message: welcomeMessage,
    quick_options: quickOptions,
    quick_options_show_when_closed: quickOptionsShowWhenClosed,
    quick_options_show_greeting: quickOptionsShowGreeting,
    privacy_notice_enabled: privacyNoticeEnabled,
    privacy_policy_url: privacyPolicyUrl.trim(),
    privacy_notice_text: privacyNoticeText.trim(),
    widget_name: widgetName,
    ai_display_name: aiDisplayName,
    widget_avatar_url: widgetAvatarUrl,
    widget_help_space_ids: sortHelpSpaceIds(widgetHelpSpaceIds),
    brand_color: brandColor,
    show_branding: effectiveShowBranding,
    launcher_position: launcherPosition,
    launcher_icon: launcherIcon,
    color_scheme: colorScheme,
    button_color: buttonColor,
    button_icon_color: buttonIconColor,
    logo_url: logoUrl,
    ai_enabled: aiEnabled && !aiAssistantEnableBlocker,
    ai_agent_id: aiAgentId === NO_AGENT_VALUE ? '' : aiAgentId,
    ai_confidence_threshold: parseFloat(confidenceThreshold),
    ai_response_mode: aiResponseMode,
    ai_reply_channels: aiReplyChannels,
    ai_max_followups: aiMaxFollowups,
    ai_follow_up_enabled: aiFollowUpEnabled,
    ai_email_code_check_enabled: aiEmailCodeCheck,
    ai_follow_up_delay_hours: aiFollowUpDelay,
    ai_follow_up_close_hours: aiFollowUpClose,
    ai_follow_up_second_delay_hours: aiFollowUpSecondDelay,
    ai_follow_up_max_per_conversation: data?.settings.ai_follow_up_max_per_conversation ?? 2,
    ai_auto_resolve_timeout: data?.settings.ai_auto_resolve_timeout ?? 24,
    show_talk_to_human: showTalkToHuman,
    escalation_message: escalationMessage,
    escalation_message_busy: escalationMessageBusy || undefined,
    escalation_message_after_hours: escalationMessageAfterHours || undefined,
    email_handoff_message: emailHandoffMessage,
    email_handoff_message_after_hours: emailHandoffMessageAfterHours,
    delayed_team_reply_minutes: delayedTeamReplyMinutes,
    delayed_team_reply_message: delayedTeamReplyMessage,
    delayed_team_reply_message_no_email: delayedTeamReplyMessageNoEmail,
    handoff_behavior: handoffBehavior,
    handoff_team_id: handoffBehavior === 'assign_to_team' ? handoffTeamId : null,
    default_mailbox_id: data?.settings.default_mailbox_id ?? null,
    ai_handoff_mailbox_id: aiHandoffMailboxId,
    business_hours_enabled: businessHoursEnabled,
    business_hours_timezone: timezone,
    business_hours_schedule: businessHoursSchedule,
    outside_hours_message: outsideMessage,
    reply_time_preset: replyTimePreset,
    reply_time_custom_minutes: replyTimePreset === 'custom' ? replyTimeCustomMinutes : null,
    special_notice_text: specialNoticeText.trim() ? specialNoticeText : null,
    email_fallback_enabled: true,
    email_fallback_delay_secs: emailFallbackDelaySecs,
    email_fallback_from_name: emailFallbackFromName,
    email_fallback_max_delivery_age_secs: Math.max(
      emailFallbackDelaySecs,
      Math.max(2, Math.min(30, emailFallbackMaxDeliveryAgeMins)) * 60,
    ),
    forwarded_email_detection_enabled: data?.settings.forwarded_email_detection_enabled ?? true,
    forwarded_email_detection_mode: data?.settings.forwarded_email_detection_mode ?? 'high_confidence_any_sender',
    forwarded_email_min_confidence: data?.settings.forwarded_email_min_confidence ?? 80,
    csat_enabled: csatEnabled,
    file_uploads_enabled: fileUploadsEnabled,
    force_visitor_identity: forceVisitorIdentity,
  };
  const autosave = useSettingsAutosave({
    scopeKey: workspaceId,
    enabled: hydrated && !billingLoading && !privacyNoticeError && !scheduleHasIssue && quickOptions.every((option) => option.label.trim()),
    value: settingsDraft,
    // The hook captures this baseline only once after the form is hydrated.
    // Later query refreshes must not replace edits made while a save is pending.
    savedValue: hydrated ? settingsDraft : null,
    save: async (draft: ChatSettingsDraft) => {
      const patch = { ...draft };
      if (JSON.stringify(draft.quick_options) === JSON.stringify(savedQuickOptions.quick_options)) delete patch.quick_options;
      if (draft.quick_options_show_when_closed === savedQuickOptions.quick_options_show_when_closed) delete patch.quick_options_show_when_closed;
      if (draft.quick_options_show_greeting === savedQuickOptions.quick_options_show_greeting) delete patch.quick_options_show_greeting;
      await updateMutation.mutateAsync(patch);
      setSavedQuickOptions(draft);
    },
    delayMs: 800,
  });


  const handleAIEnabledChange = (checked: boolean) => {
    if (checked) {
      if (aiAssistantEnableBlocker) {
        setAiEnableAttempted(true);
        setAiEnabled(false);
        return;
      }
      setAiEnableAttempted(false);
      setAiEnabled(true);
      return;
    }
    setAiEnableAttempted(false);
    setAiEnabled(false);
  };

  const handleAIAgentChange = (value: string) => {
    setAiAgentId(value);
    if (value && value !== NO_AGENT_VALUE) {
      setAiEnableAttempted(false);
    }
  };


  const toggleHelpSpace = (spaceId: string, enabled: boolean) => {
    setWidgetHelpSpaceIds((current) => toggleHelpSpaceId(current, spaceId, enabled));
  };


  const copyToClipboard = async (text: string, label: string) => {
    try {
      await navigator.clipboard.writeText(text);
      toast.success(`${label} copied`);
    } catch {
      toast.error(`Couldn't copy ${label.toLowerCase()}`);
    }
  };

  const handleLogoFileSelect = (file: File) => {
    if (!file.type.startsWith('image/')) {
      toast.error('Please select an image file (PNG, JPG, SVG)');
      return;
    }
    if (file.size > 2 * 1024 * 1024) {
      toast.error('Image must be under 2MB');
      return;
    }
    const reader = new FileReader();
    reader.onload = () => {
      setLogoUrl(reader.result as string);
    };
    reader.readAsDataURL(file);
  };

  if (isLoading || billingLoading) {
    return (
      <div className="space-y-6">
        <Skeleton className="h-48 w-full rounded-lg" />
        <Skeleton className="h-48 w-full rounded-lg" />
        <Skeleton className="h-64 w-full rounded-lg" />
      </div>
    );
  }

  if (!data) {
    return <div role="alert" className="space-y-3 text-sm"><p>Could not load support settings.</p><Button variant="outline" onClick={() => void refetchSettings()}>Retry</Button></div>;
  }

  const widgetKey = data?.widget_key ?? '';
  const htmlSnippet = `<!-- Step 1: Install the pixel — add before closing </body> tag -->

<script type="text/javascript">
  (function () {
    window.helpin = window.helpin || function () {
      (window.helpinQ = window.helpinQ || []).push(arguments);
    };
    var t = document.createElement('script'),
        s = document.getElementsByTagName('script')[0];
    t.defer = true;
    t.id = 'helpin-widget';
    t.setAttribute('data-widget-key', '${widgetKey}');
    t.setAttribute('data-host', '${widgetHost}');
    t.setAttribute('data-support-only', 'true');
    t.src = '${sdkURL}';
    s.parentNode.insertBefore(t, s);
  })();
</script>

<!-- Step 2: Identify logged-in users & capture leads (optional) -->

<script type="text/javascript">
  // Identify a logged-in user
  helpin('id', {
    id: 'your-internal-user-id',
    email: 'user@example.com',
    first_name: 'Jane',
    last_name: 'Doe',
    company: {
      id: 'company-123',
      name: 'Acme Inc',
      created_at: '2024-01-15T00:00:00Z'
    }
  });

  // Capture a lead (e.g. from a signup form)
  helpin('lead', {
    email: 'visitor@example.com',
    first_name: 'New',
    last_name: 'Lead',
    company: {
      id: 'company-123',
      name: 'Acme Inc',
      created_at: '2024-01-15T00:00:00Z'
    }
  });
</script>`;

  const reactSnippet = `// 1. Install the packages
npm install @helpin-ai/react @helpin-ai/sdk-js

// 2. Wrap your app with HelpinProvider
import { createClient, HelpinProvider } from '@helpin-ai/react';

const client = createClient({
  widgetKey: '${widgetKey}',
  host: '${widgetHost}',
  widgetRuntimeUrl: '${sdkURL}',
  supportOnly: true,
});

function App() {
  return (
    <HelpinProvider client={client}>
      {/* Your app */}
    </HelpinProvider>
  );
}

// 3. Identify users (optional)
import { useEffect } from 'react';
import { useHelpin } from '@helpin-ai/react';

function Dashboard() {
  const { id, lead } = useHelpin();

  useEffect(() => {
    // Identify a logged-in user
    id({
      id: 'user-123',
      email: 'user@example.com',
      first_name: 'Jane',
      last_name: 'Doe',
      company: {
        id: 'company-123',
        name: 'Acme Inc',
        created_at: '2024-01-15T00:00:00Z',
      },
    });

    // Or capture a lead
    lead({
      email: 'visitor@example.com',
      first_name: 'New',
      last_name: 'Lead',
      company: {
        id: 'company-123',
        name: 'Acme Inc',
        created_at: '2024-01-15T00:00:00Z',
      },
    });
  }, []);
}`;

  const vueSnippet = `// 1. Install the packages
npm install @helpin-ai/vue @helpin-ai/sdk-js

// 2. Install the plugin in main.ts
import { createApp } from 'vue';
import { createClient, HelpinPlugin } from '@helpin-ai/vue';
import App from './App.vue';

const client = createClient({
  widgetKey: '${widgetKey}',
  host: '${widgetHost}',
  widgetRuntimeUrl: '${sdkURL}',
  supportOnly: true,
});

createApp(App)
  .use(HelpinPlugin, { client })
  .mount('#app');

// 3. Identify users from a descendant component (optional)
<script setup lang="ts">
import { onMounted } from 'vue';
import { useHelpin } from '@helpin-ai/vue';

const helpin = useHelpin();

onMounted(() => {
  void helpin.id({
    id: 'user-123',
    email: 'user@example.com',
    first_name: 'Jane',
    last_name: 'Doe',
  });
});
</script>`;

  const nextjsSnippet = `// 1. Install the packages
npm install @helpin-ai/nextjs @helpin-ai/sdk-js

// 2. Create a Client Component provider (app/providers.tsx)
'use client';

import { useMemo } from 'react';
import { createClient, HelpinProvider } from '@helpin-ai/nextjs';

export function Providers({ children }) {
  const client = useMemo(() => createClient({
    widgetKey: '${widgetKey}',
    host: '${widgetHost}',
  widgetRuntimeUrl: '${sdkURL}',
  supportOnly: true,
  }), []);

  return <HelpinProvider client={client}>{children}</HelpinProvider>;
}

// 3. Wrap your app from app/layout.tsx
import { Providers } from './providers';

export default function RootLayout({ children }) {
  return (
    <html>
      <body><Providers>{children}</Providers></body>
    </html>
  );
}

// 4. Identify users from a Client Component (optional)
'use client';
import { useEffect } from 'react';
import { useHelpin } from '@helpin-ai/nextjs';

function Dashboard() {
  const { id } = useHelpin();

  useEffect(() => {
    void id({
      id: 'user-123',
      email: 'user@example.com',
      first_name: 'Jane',
      last_name: 'Doe',
      company: {
        id: 'company-123',
        name: 'Acme Inc',
        created_at: '2024-01-15T00:00:00Z',
      },
    });
  }, [id]);
}`;

  const installPrompt = buildWidgetInstallPrompt({
    framework: snippetTab,
    widgetKey,
    host: widgetHost,
    runtimeURL: sdkURL,
  });

  // Derive help spaces for the widget preview
  const previewHelpSpaces = docsSpaces
    .filter(space => widgetHelpSpaceIds.includes(space.id))
    .map(space => ({ id: space.id, name: space.name, slug: space.slug }));

  const previewHost = widgetHost;
  const previewAvailability = buildPreviewAvailability({
    businessHoursEnabled,
    timezone,
    schedule,
    outsideMessage,
    replyTimePreset,
    replyTimeCustomMinutes,
    specialNoticeText: specialNoticeText.trim() || null,
  });
  const handoffMailboxName = aiHandoffMailboxId
    ? supportMailboxes.find((mailbox) => mailbox.id === aiHandoffMailboxId)?.name ?? 'Selected inbox'
    : 'Shared Inbox';
  const handoffTeamName = handoffTeamId
    ? teams.find((team) => team.id === handoffTeamId)?.name ?? null
    : null;
  const handoffSummaryElement = (() => {
    if (handoffBehavior === 'round_robin') {
      return (
        <>
          When AI hands off to a human, the conversation moves to <strong>{handoffMailboxName}</strong> and is assigned by <strong>round robin</strong>.
        </>
      );
    }
    if (handoffBehavior === 'assign_to_team') {
      return (
        <>
          When AI hands off to a human, the conversation moves to <strong>{handoffMailboxName}</strong> and is assigned to <strong>{handoffTeamName || 'the selected team'}</strong>.
        </>
      );
    }
    return (
      <>
        When AI hands off to a human, the conversation moves to <strong>{handoffMailboxName}</strong> and remains <strong>unassigned</strong>.
      </>
    );
  })();
  const routingAssignmentHref = workspace?.slug
    ? `/w/${workspace.slug}/settings/inboxes-routing?tab=routing`
    : null;
  const aiFirst = isChatWidgetAIFirst(settingsDraft.ai_enabled === true, aiResponseMode, aiReplyChannels);

  // Shared preview element used by both views
  const previewElement = (
    <WidgetPreview
      brandColor={brandColor}
      showBranding={effectiveShowBranding}
      launcherPosition={launcherPosition}
      launcherIcon={launcherIcon}
      welcomeMessage={welcomeMessage}
      quickOptions={quickOptions.filter((option) => option.label.trim()).map(({ id, label }) => ({ id, label }))}
      showQuickOptionsWhenClosed={quickOptionsShowWhenClosed}
      showQuickOptionsGreeting={quickOptionsShowGreeting}
      privacyNotice={{ enabled: privacyNoticeEnabled, policyUrl: privacyPolicyUrl, text: privacyNoticeText }}
      initialView={privacyOpen || greetingOpen ? 'conversation' : 'home'}
      workspaceName={widgetName || workspace?.name}
      aiDisplayName={aiDisplayName}
      avatarUrl={widgetAvatarUrl}
      workspaceLogoUrl={widgetAvatarUrl || workspace?.logo_url}
      colorScheme={colorScheme}
      buttonColor={buttonColor}
      buttonIconColor={buttonIconColor}
      logoUrl={logoUrl}
      helpSpaces={previewHelpSpaces}
      availability={previewAvailability}
      aiFirst={aiFirst}
      showTalkToHuman={showTalkToHuman}
      escalationMessage={escalationMessage}
      widgetKey={widgetKey}
      host={previewHost}
    />
  );

  const saveIndicator = (
    <SettingsSaveBar>
      <SettingsAutosaveGuard isDirty={autosave.isDirty} error={autosave.error} onRetry={autosave.retry} />
      {!isAIAssistantPage && <span className="mr-auto text-xs text-muted-foreground">Changes save automatically</span>}
      <SettingsSaveStatus status={autosave.status} error={autosave.error} onRetry={autosave.retry} />
    </SettingsSaveBar>
  );

  const aiAssistantHref = workspace?.slug
    ? `/w/${workspace.slug}/settings/support-ai-assistant`
    : null;
  // Fallback copy shown in the textarea placeholders — reused so the preview
  // reflects what customers will actually see when a field is left blank.
  const ESCALATION_DEFAULT_PLACEHOLDER = 'Let me connect you with a team member who can help further.';
  const ESCALATION_BUSY_PLACEHOLDER = "I've notified the team. Everyone's helping other customers right now - expect a reply within {reply_time}.";
  const ESCALATION_AFTER_HOURS_PLACEHOLDER = "I've passed this on to the team. We're away right now and back {next_open}.";

  const escalationPreviewDefault = previewEscalationMessage(
    escalationMessage || ESCALATION_DEFAULT_PLACEHOLDER,
    replyTimePreset,
    replyTimeCustomMinutes,
  );
  const escalationPreviewBusy = previewEscalationMessage(
    escalationMessageBusy || ESCALATION_BUSY_PLACEHOLDER,
    replyTimePreset,
    replyTimeCustomMinutes,
  );
  const escalationPreviewAfterHours = previewEscalationMessage(
    escalationMessageAfterHours || ESCALATION_AFTER_HOURS_PLACEHOLDER,
    replyTimePreset,
    replyTimeCustomMinutes,
  );
  const businessHoursSettingsHref = workspace?.slug ? `/w/${workspace.slug}/settings/chat-general` : null;

  const aiSetupSection = (
    <>
      <Card className="gap-5 rounded-lg border-border/70">
        <CardHeader className="flex flex-row items-start justify-between gap-4">
          <div className="space-y-1">
            <CardTitle role="heading" aria-level={2} className="text-sm font-semibold text-quiet-text-primary">AI responses</CardTitle>
            <p id="ai-enabled-help" className="text-sm text-quiet-text-secondary">Use your support agent to handle incoming customer messages.</p>
          </div>
          <div className="flex shrink-0 items-center gap-2">
            <Label htmlFor="ai-assistant-enabled" className="text-sm">{aiEnabled && !aiAssistantEnableBlocker ? 'On' : 'Off'}</Label>
            <Switch id="ai-assistant-enabled" aria-label="Enable AI assistant" aria-describedby="ai-enabled-help" checked={aiEnabled && !aiAssistantEnableBlocker} onCheckedChange={handleAIEnabledChange} />
          </div>
        </CardHeader>
        <CardContent className="space-y-5">
          {showAIAssistantEnableBlocker && aiAssistantEnableBlocker && (
            <p role="alert" className="text-sm text-destructive">{aiAssistantEnableBlocker}</p>
          )}
          <div className="grid gap-x-8 gap-y-5 sm:grid-cols-2">
            <div className="min-w-0 space-y-2">
              <Label htmlFor="ai-support-agent">Support agent</Label>
              <AISelect value={aiAgentId} onValueChange={handleAIAgentChange}>
                <AISelectTrigger id="ai-support-agent" aria-label="Support agent" variant="underline" className="w-full"><AISelectValue placeholder="Select a support agent…" /></AISelectTrigger>
                <AISelectContent>
                  <AISelectItem value={NO_AGENT_VALUE}>No support agent selected</AISelectItem>
                  {supportAgents.map((agent) => <AISelectItem key={agent.id} value={agent.id}>{agent.name}</AISelectItem>)}
                </AISelectContent>
              </AISelect>
              {supportAgents.length === 0 && <p className="text-xs text-quiet-text-secondary">Create a support agent before enabling AI responses.</p>}
            </div>
            <div className="min-w-0 space-y-2">
              <Label htmlFor="ai-response-mode">Response mode</Label>
              <AISelect value={aiResponseMode} onValueChange={setAiResponseMode}>
                <AISelectTrigger id="ai-response-mode" aria-label="Response mode" aria-describedby="ai-response-mode-help" variant="underline" className="w-full"><AISelectValue /></AISelectTrigger>
                <AISelectContent>{CHAT_WIDGET_AI_RESPONSE_MODES.map((mode) => <AISelectItem key={mode.value} value={mode.value}>{mode.label}</AISelectItem>)}</AISelectContent>
              </AISelect>
              <p id="ai-response-mode-help" className="text-xs text-quiet-text-secondary">{aiResponseMode === 'ai_first' ? 'Replies are sent directly to the customer.' : 'Suggestions stay private for your team to review.'}</p>
            </div>
            <div className="min-w-0 space-y-2">
              <Label htmlFor="ai-reply-channels">Channels</Label>
              <AIReplyChannelsSelect value={aiReplyChannels} onChange={setAiReplyChannels} />
            </div>
            <div className="min-w-0 space-y-2">
              <Label htmlFor="ai-confidence">Minimum confidence</Label>
              <AISelect value={confidenceThreshold} onValueChange={setConfidenceThreshold}>
                <AISelectTrigger id="ai-confidence" aria-label="Minimum confidence" aria-describedby="ai-confidence-help" variant="underline" className="w-full"><AISelectValue /></AISelectTrigger>
                <AISelectContent>{[0.1, 0.2, 0.3, 0.4, 0.5, 0.6, 0.7, 0.8, 0.9, 1.0].map(v => <AISelectItem key={v} value={String(v)}>{(v * 100).toFixed(0)}%</AISelectItem>)}</AISelectContent>
              </AISelect>
              <p id="ai-confidence-help" className="text-xs text-quiet-text-secondary">Higher confidence means fewer AI answers and more human handoffs.</p>
            </div>
          </div>
          {aiReplyChannels !== 'chat' && (
            <div className="flex items-start justify-between gap-4 border-t border-quiet-divider pt-5">
              <div className="space-y-2">
                <Label htmlFor="ai-email-code-check">Check the code before replying by email</Label>
                <p id="ai-email-code-check-help" className="text-xs text-quiet-text-secondary">When help articles don't explain how something works, the AI checks your connected repository and answers only what it confirms. Otherwise it hands off with what it found.</p>
              </div>
              <Switch id="ai-email-code-check" aria-describedby="ai-email-code-check-help" checked={aiEmailCodeCheck} onCheckedChange={setAiEmailCodeCheck} />
            </div>
          )}
        </CardContent>
      </Card>

    </>
  );

  const aiHandoffSection = (
    <>
      <SettingsSection title="Human handoff" description="Reply limits, customer messages, and team routing.">
        <div className="space-y-5 pt-4">
          <div className="grid gap-6 sm:grid-cols-2">
            <div className="min-w-0 space-y-2">
              <Label htmlFor="ai-handoff-limit">Hand off after</Label>
              <AISelect value={String(aiMaxFollowups)} onValueChange={(value) => setAiMaxFollowups(Number(value))}>
                <AISelectTrigger id="ai-handoff-limit" aria-label="Hand off after" aria-describedby="ai-handoff-help" variant="underline" className="w-full"><AISelectValue /></AISelectTrigger>
                <AISelectContent>{[1, 2, 3, 4, 5, 6, 7, 8, 9, 10].map(value => <AISelectItem key={value} value={String(value)}>{formatAIHandoffFollowupOption(value)}</AISelectItem>)}</AISelectContent>
              </AISelect>
              <p id="ai-handoff-help" className="text-xs text-quiet-text-secondary">Counts AI follow-up replies about the same issue. A new issue starts the count again.</p>
            </div>
            <div className="flex items-start justify-between gap-4">
              <div className="space-y-2">
                <Label htmlFor="ai-talk-to-human">Show “Talk to Human”</Label>
                <p className="text-xs text-quiet-text-secondary">Let customers ask for a teammate from the chat widget and from AI emails.</p>
              </div>
              <Switch id="ai-talk-to-human" checked={showTalkToHuman} onCheckedChange={setShowTalkToHuman} />
            </div>
          </div>
          <div className="min-w-0 space-y-3 border-t border-quiet-divider pt-5">
            <h3 className="text-sm font-semibold text-quiet-text-primary">Customer handoff messages</h3>
            <Tabs defaultValue="default" className="gap-2">
              <div className="min-w-0">
                <TabsList variant="quiet" aria-label="Handoff message type" className="w-full flex-wrap gap-x-5 gap-y-0">
                  {CHAT_WIDGET_ESCALATION_TABS.map((tab) => (
                    <TabsTrigger key={tab.value} value={tab.value} className="flex-none">
                      {tab.label}
                    </TabsTrigger>
                  ))}
                </TabsList>
                <TabsContent value="email" className="mt-0">
                  <EmailHandoffSettings
                    message={emailHandoffMessage}
                    messageAfterHours={emailHandoffMessageAfterHours}
                    onMessageChange={setEmailHandoffMessage}
                    onMessageAfterHoursChange={setEmailHandoffMessageAfterHours}
                  />
                </TabsContent>
                <TabsContent value="delayed_team_reply" className="mt-0">
                  <DelayedTeamReplySettings
                    minutes={delayedTeamReplyMinutes}
                    message={delayedTeamReplyMessage}
                    messageNoEmail={delayedTeamReplyMessageNoEmail}
                    onMinutesChange={setDelayedTeamReplyMinutes}
                    onMessageChange={setDelayedTeamReplyMessage}
                    onMessageNoEmailChange={setDelayedTeamReplyMessageNoEmail}
                  />
                </TabsContent>
                <TabsContent value="default" className="mt-0">
                  <Textarea
                    id="escalation-msg"
                    aria-label="Default escalation message"
                    value={escalationMessage}
                    onChange={(e) => setEscalationMessage(e.target.value)}
                    placeholder="Let me connect you with a team member who can help further."
                    rows={3}
                    className="rounded-none border-0 border-b border-quiet-field bg-transparent px-0 shadow-none focus-visible:border-quiet-text-primary focus-visible:ring-0 focus-visible:ring-offset-0"
                  />
                  {/\{(?:reply_time|next_open)\}/.test(escalationMessage || ESCALATION_DEFAULT_PLACEHOLDER) && (<p className="py-2 text-xs text-muted-foreground">
                    Preview: <span className="italic">&ldquo;{escalationPreviewDefault}&rdquo;</span>
                  </p>)}
                </TabsContent>
                <TabsContent value="busy" className="mt-0">
                  <Textarea
                    id="escalation-msg-busy"
                    aria-label="Team busy escalation message"
                    value={escalationMessageBusy}
                    onChange={(e) => setEscalationMessageBusy(e.target.value)}
                    placeholder="I've notified the team. Everyone's helping other customers right now - expect a reply within {reply_time}."
                    rows={3}
                    className="rounded-none border-0 border-b border-quiet-field bg-transparent px-0 shadow-none focus-visible:border-quiet-text-primary focus-visible:ring-0 focus-visible:ring-offset-0"
                  />
                  {/\{(?:reply_time|next_open)\}/.test(escalationMessageBusy || ESCALATION_BUSY_PLACEHOLDER) && (<p className="py-2 text-xs text-muted-foreground">
                    Preview: <span className="italic">&ldquo;{escalationPreviewBusy}&rdquo;</span>
                  </p>)}
                </TabsContent>
                <TabsContent value="after_hours" className="mt-0">
                  <Textarea
                    id="escalation-msg-ah"
                    aria-label="After hours escalation message"
                    value={escalationMessageAfterHours}
                    onChange={(e) => setEscalationMessageAfterHours(e.target.value)}
                    placeholder="I've passed this on to the team. We're away right now and back {next_open}."
                    rows={3}
                    className="rounded-none border-0 border-b border-quiet-field bg-transparent px-0 shadow-none focus-visible:border-quiet-text-primary focus-visible:ring-0 focus-visible:ring-offset-0"
                  />
                  {/\{(?:reply_time|next_open)\}/.test(escalationMessageAfterHours || ESCALATION_AFTER_HOURS_PLACEHOLDER) && (<p className="py-2 text-xs text-muted-foreground">
                    Preview: <span className="italic">&ldquo;{escalationPreviewAfterHours}&rdquo;</span> <span className="text-muted-foreground">(example — actual time depends on your business hours schedule)</span>
                  </p>)}
                  {!businessHoursEnabled && (
                    <p className="px-3 pb-2 text-xs text-muted-foreground">
                      Enable business hours so customers see an accurate return time.
                      {businessHoursSettingsHref ? (
                        <>
                          {' '}
                          <a href={businessHoursSettingsHref} className="font-medium text-primary hover:underline">
                            Set up business hours
                          </a>
                        </>
                      ) : null}
                    </p>
                  )}
                </TabsContent>
              </div>
              <p className="text-xs text-muted-foreground">
                Use <code>{'{reply_time}'}</code> for busy messages and <code>{'{next_open}'}</code> for after-hours messages.
              </p>
            </Tabs>

          </div>
          <div className="space-y-3 border-t border-quiet-divider pt-5">
            <h3 className="text-sm font-semibold text-quiet-text-primary">Team routing</h3>
            <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
              <p className="min-w-0 text-sm text-quiet-text-secondary">{handoffSummaryElement}</p>
              {routingAssignmentHref ? (
                <Button asChild variant="ghost" size="sm" className="shrink-0 self-start"><a href={routingAssignmentHref}>Configure routing &amp; assignment</a></Button>
              ) : <p className="text-xs text-quiet-text-secondary">Open a workspace to configure routing &amp; assignment.</p>}
            </div>
          </div>
        </div>
      </SettingsSection>
      <AIFollowUpSettings enabled={aiFollowUpEnabled} delayHours={aiFollowUpDelay} closeHours={aiFollowUpClose} secondDelayHours={aiFollowUpSecondDelay} onEnabledChange={setAiFollowUpEnabled} onDelayChange={setAiFollowUpDelay} onCloseChange={setAiFollowUpClose} onSecondDelayChange={setAiFollowUpSecondDelay} />
    </>
  );

  const chatWidgetAIAssistantCard = (
    <div className="rounded-lg border border-border/70 bg-card">
      <div className="flex items-center justify-between gap-3 px-4 py-3.5">
        <BotIcon className="size-[18px] shrink-0 text-quiet-text-secondary" />
        <div className="min-w-0 flex-1">
          <h2 className="text-sm font-semibold text-quiet-text-primary">AI assistant</h2>
          <p className="mt-0.5 text-xs text-quiet-text-secondary">
            {aiEnabled && !aiAssistantEnableBlocker ? (aiResponseMode === 'ai_first' ? 'Replies directly' : 'Adds internal notes') : 'Off'} · Replies, confidence and handoff settings
          </p>
        </div>
        {aiAssistantHref ? (
          <Button asChild variant="outline" size="sm" className="shrink-0">
            <a href={aiAssistantHref}>Configure</a>
          </Button>
        ) : null}
      </div>
    </div>
  );

  if (isAIAssistantPage) {
    return (
      <div className="space-y-4">
        <SettingsAutosaveGuard isDirty={autosave.isDirty} error={autosave.error} onRetry={autosave.retry} />
        <Tabs defaultValue="setup">
          <div ref={settingsToolbarRef} className="sticky top-0 z-10 flex flex-wrap items-center justify-between gap-x-4 gap-y-2 bg-background">
            <TabsList variant="line" aria-label="AI assistant settings" className="max-w-full overflow-x-auto">
              <TabsTrigger value="setup">Setup</TabsTrigger>
              <TabsTrigger value="answers">Preferred answers</TabsTrigger>
              <TabsTrigger value="handoff">Handoff &amp; follow-up</TabsTrigger>
            </TabsList>
            <div className="ml-auto flex min-w-0 max-w-full flex-wrap items-center justify-end gap-3">
              <SettingsSaveStatus status={autosave.status} error={autosave.error} onRetry={autosave.retry} />
              {data?.settings.ai_agent_id && (
                <SupportAIPreview key={`${workspaceId}:${data.settings.ai_agent_id}`} workspaceId={workspaceId} agentId={data.settings.ai_agent_id} />
              )}
            </div>
          </div>
          <TabsContent value="setup" className="mt-4">{aiSetupSection}</TabsContent>
          <TabsContent value="answers" className="mt-4">
            <CuratedGuidanceField
              key={aiAgentId}
              workspaceId={workspaceId}
              agentId={aiAgentId === NO_AGENT_VALUE ? undefined : aiAgentId}
            />
          </TabsContent>
          <TabsContent value="handoff" className="mt-4 space-y-4">{aiHandoffSection}</TabsContent>
        </Tabs>
      </div>
    );
  }

  const timingOptions = [
    { value: 'after_ai_reply', label: 'After first AI reply' },
    { value: 'before_handoff', label: 'Before handoff to a teammate' },
    { value: 'never', label: 'Don’t ask' },
  ];
  const positionOptions = [
    { value: 'bottom_left', label: 'Bottom left' },
    { value: 'bottom_right', label: 'Bottom right' },
  ];
  const Launcher = ICON_OPTIONS.find(option => option.value === launcherIcon)?.icon ?? Message01Icon;
  const greeting = isDefaultWelcomeMessage(welcomeMessage)
    ? aiFirst ? 'Default AI greeting' : 'Default team greeting'
    : welcomeMessage;
  const greetingError = quickOptions.some(option => !option.label.trim());
  const origins = data.allowed_origins ?? [];

  /* ── Main settings view ────────────────────────────────────────────── */

  return (
    <PreviewLayout preview={previewElement}>
        <div className="space-y-3 p-4">
          {saveIndicator}
          <SettingsSection title="Allowed websites" icon={GlobeIcon} defaultOpen={!origins.length}
            summary={origins.includes('*') ? 'All websites allowed' : origins.length
              ? `${origins.length} allowed ${origins.length === 1 ? 'website' : 'websites'}`
              : 'Add a website to connect the widget'}
            bodyClassName="py-4">
            <WidgetOriginSettings key={workspaceId} workspaceId={workspaceId} installation={data} canManageSigningSecret={canManageSigningSecret} />
          </SettingsSection>

          <SettingsSection title="Install the widget" icon={CodeIcon} summary="Embed the widget on your website" bodyClassName="space-y-4 py-4">
            {data && !data.allowed_origins?.length && (
              <p role="status" className="text-sm text-quiet-accent">
                Add your website under Allowed websites first, or the widget can't connect.
              </p>
            )}
            {!widgetKey ? (
              <div className="flex flex-col items-center gap-3 py-6 text-center">
                <div className="flex h-12 w-12 items-center justify-center rounded-full bg-muted">
                  <Key01Icon className="h-6 w-6 text-muted-foreground" />
                </div>
                <div>
                  <p className="text-sm font-medium">No API key found</p>
                  <p className="text-xs text-muted-foreground mt-1">
                    Generate an API key to embed the chat widget on your website.
                  </p>
                </div>
                <Button
                  onClick={() => regenerateKeyMutation.mutate(undefined, {
                    onSuccess: () => toast.success('Widget API key generated'),
                    onError: (err: unknown) => toast.error(err instanceof Error ? err.message : 'Failed to generate key'),
                  })}
                  disabled={regenerateKeyMutation.isPending}
                  size="sm"
                >
                  {regenerateKeyMutation.isPending ? 'Generating...' : 'Generate API Key'}
                </Button>
              </div>
            ) : (
              <>
                <div className="space-y-2">
                  <Label className="text-sm">Widget Key</Label>
                  <div className="flex items-center gap-2">
                    <Input value={widgetKey} readOnly className="font-mono text-sm" />
                    <Button type="button" variant="outline" size="icon" className="shrink-0" aria-label="Copy widget key" onClick={() => void copyToClipboard(widgetKey, 'Widget key')}>
                      <Copy01Icon className="h-4 w-4" />
                    </Button>
                  </div>
                </div>

                <div className="space-y-3">
                  <Label className="text-sm">Installation Method</Label>
                  <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
                    {([
                      { id: 'html' as const, label: 'HTML / JS', icon: (
                        <img src="/icons/html-js.svg" alt="HTML/JS" className="h-4 w-4" />
                      )},
                      { id: 'react' as const, label: 'React', icon: (
                        <img src="/icons/react.png" alt="React" className="h-4 w-4" />
                      )},
                      { id: 'vue' as const, label: 'Vue', icon: (
                        <CodeIcon className="h-4 w-4 text-emerald-600 dark:text-emerald-400" />
                      )},
                      { id: 'nextjs' as const, label: 'Next.js', icon: (
                        <img src="/icons/nextjs.svg" alt="Next.js" className="h-4 w-4 dark:invert" />
                      )},
                    ] as const).map(tab => (
                      <button
                        type="button"
                        key={tab.id}
                        onClick={() => setSnippetTab(tab.id)}
                        aria-pressed={snippetTab === tab.id}
                        className={cn(
                          'flex items-center justify-center gap-1.5 rounded-md border px-3 py-2 text-xs transition-colors',
                          snippetTab === tab.id
                            ? 'border-primary/30 bg-primary/5 font-medium text-foreground shadow-sm'
                            : 'border-border/60 bg-background text-muted-foreground hover:border-border hover:text-foreground'
                        )}
                      >
                        {tab.icon}
                        {tab.label}
                      </button>
                    ))}
                  </div>
                  <Tabs defaultValue="manual" className="gap-3">
                    <TabsList className="grid h-9 w-full grid-cols-2 bg-muted/60 p-1">
                      <TabsTrigger value="manual" className="h-7 text-xs">Manual setup</TabsTrigger>
                      <TabsTrigger value="ai" className="h-7 text-xs">Install with AI</TabsTrigger>
                    </TabsList>
                    <TabsContent value="manual" className="mt-0 space-y-2">
                      <CodeBlock
                        code={
                          snippetTab === 'html' ? htmlSnippet
                          : snippetTab === 'react' ? reactSnippet
                          : snippetTab === 'vue' ? vueSnippet
                          : nextjsSnippet
                        }
                        language={snippetTab === 'html' ? 'markup' : 'typescript'}
                        showLineNumbers
                      />
                      <p className="text-xs text-muted-foreground">
                        {snippetTab === 'html'
                          ? 'Add the pixel once, then identify logged-in users when their session is ready.'
                          : snippetTab === 'react'
                          ? 'Install the React SDK and place HelpinProvider at the application root.'
                          : snippetTab === 'vue'
                          ? 'Install the Vue SDK and register HelpinPlugin in your application bootstrap.'
                          : 'Initialize Helpin from a Client Component so server rendering remains safe.'}
                      </p>
                    </TabsContent>
                    <TabsContent value="ai" className="mt-0">
                      <WidgetInstallAIPrompt
                        prompt={installPrompt}
                        onCopy={() => void copyToClipboard(installPrompt, 'AI installation prompt')}
                      />
                    </TabsContent>
                  </Tabs>
                </div>
              </>
            )}
          </SettingsSection>

          <SettingsSection
            title="Appearance" icon={PaintBoardIcon} defaultOpen={origins.length > 0} bodyClassName="py-1"
            summary={<BrandingSummary color={brandColor}>
              {widgetName || workspace?.name || 'Support'} · {COLOR_SCHEME_OPTIONS.find(option => option.value === colorScheme)?.label} · {positionOptions.find(option => option.value === launcherPosition)?.label}
            </BrandingSummary>}
          >
            <SettingsSubheading>Identity</SettingsSubheading>
            <SettingsImage label="Widget logo" description="512 × 512 px recommended · Up to 2 MB"
              accept="image/png,image/jpeg,image/svg+xml" url={logoUrl} allowDrop
              onFile={handleLogoFileSelect} onRemove={() => setLogoUrl('')} />
            {widgetAvatarUrl && (
              <p className="pb-2 text-xs text-quiet-text-secondary">
                Conversations still show the previous avatar.{' '}
                <button type="button" className="font-medium text-quiet-text-primary underline underline-offset-2" onClick={() => setWidgetAvatarUrl('')}>
                  Use the logo instead
                </button>
              </p>
            )}
            <SettingsRow label="Display name" htmlFor="widget-display-name" hint="Visitors see this in the header and conversations. Leave blank to use the workspace name.">
              <QuietUnderlineInput id="widget-display-name" value={widgetName} onChange={event => setWidgetName(event.target.value)} placeholder={workspace?.name || 'Support'} />
            </SettingsRow>
            <SettingsRow label="AI assistant name" htmlFor="ai-display-name" description="Visitors still see the AI label.">
              <QuietUnderlineInput id="ai-display-name" value={aiDisplayName} maxLength={80} onChange={event => setAIDisplayName(event.target.value)} placeholder="Helpin AI" />
            </SettingsRow>

            <SettingsSubheading>Colors and theme</SettingsSubheading>
            <ThemeSetting value={colorScheme} onChange={setColorScheme} />
            <SettingsRow label="Primary color" htmlFor="widget-brand-color" description="Links and accents">
              <BrandColorPicker label="Primary color" id="widget-brand-color" value={brandColor} onChange={setBrandColor} />
            </SettingsRow>

            <SettingsSubheading>Launcher</SettingsSubheading>
            <SettingsRow label="Position">
              <SettingsChoices label="Launcher position" options={positionOptions} value={launcherPosition} onChange={setLauncherPosition} />
            </SettingsRow>
            <SettingsRow label="Button icon">
              <div className="flex flex-wrap items-center gap-3">
                <SettingsChoices label="Launcher icon" options={ICON_OPTIONS} iconsOnly value={launcherIcon} onChange={setLauncherIcon} />
                <span aria-hidden className="grid size-8 place-items-center rounded-full border border-black/10"
                  style={{ backgroundColor: buttonColor, color: buttonIconColor }}>
                  <Launcher className="size-4" />
                </span>
              </div>
            </SettingsRow>
            <SettingsRow label="Button color" htmlFor="widget-button-color">
              <BrandColorPicker label="Button color" id="widget-button-color" value={buttonColor} onChange={setButtonColor} />
            </SettingsRow>
            <SettingsRow label="Icon color" htmlFor="widget-icon-color">
              <BrandColorPicker label="Icon color" id="widget-icon-color" value={buttonIconColor} onChange={setButtonIconColor} />
            </SettingsRow>
            <SettingsSwitch className="mt-2 border-t border-quiet-divider-strong" label="Show “Powered by Helpin”" description={brandingDescription(billing)}
              checked={effectiveShowBranding} disabled={!canRemoveBranding} onCheckedChange={checked => setShowBranding(!canRemoveBranding || checked)} />
          </SettingsSection>

          <SettingsSection title="Greeting and quick options" icon={CursorPointer01Icon}
            defaultOpen={greetingError} onOpenChange={setGreetingOpen}
            summary={greetingError ? <span className="text-quiet-danger-action">Add a label to each option to save changes.</span> : (
              <span className="block truncate">
                {quickOptions.length > 0 && `${quickOptions.length} ${quickOptions.length === 1 ? 'option' : 'options'} · `}{greeting}
              </span>
            )}>
            <WelcomeMessageSettings value={welcomeMessage} aiFirst={aiFirst} onChange={setWelcomeMessage} />
            <QuickOptionsSettings
              workspaceId={workspaceId}
              options={quickOptions}
              showWhenClosed={quickOptionsShowWhenClosed}
              onChange={setQuickOptions}
              onShowWhenClosedChange={setQuickOptionsShowWhenClosed}
              showGreeting={quickOptionsShowGreeting}
              onShowGreetingChange={setQuickOptionsShowGreeting}
            />
          </SettingsSection>

          <SettingsSection title="Contact details" icon={UserIcon} bodyClassName="py-1"
            summary={emailCaptureTiming === 'never' ? 'Email collection off' : (
              <>{forceVisitorIdentity ? 'Email required' : 'Email optional'} · {timingOptions.find(option => option.value === emailCaptureTiming)?.label}</>
            )}>
            <SettingsRow label="Ask for email" htmlFor="email-capture-timing">
              <QuietSelect id="email-capture-timing" label="Ask for email" variant="underline"
                value={emailCaptureTiming} onChange={value => setEmailCaptureTiming(value as typeof emailCaptureTiming)}
                options={timingOptions} />
            </SettingsRow>
            {emailCaptureTiming !== 'never' && (
              <>
                <SettingsSwitch id="email-capture-required" label="Require email to continue" checked={forceVisitorIdentity} onCheckedChange={setForceVisitorIdentity} />
                <SettingsSwitch id="email-capture-phone" label="Ask for a phone number" description="Optional for visitors, after the email step."
                  checked={requirePhone} onCheckedChange={setRequirePhone} className="border-t border-quiet-divider-strong" />
              </>
            )}
          </SettingsSection>

          <SettingsSection title="Privacy notice" icon={Shield01Icon} bodyClassName="py-1"
            defaultOpen={Boolean(privacyNoticeError)} onOpenChange={setPrivacyOpen}
            summary={privacyNoticeError ? <span className="text-quiet-danger-action">{privacyNoticeError}</span>
              : privacyNoticeEnabled ? 'Shown before the first message' : 'Off'}>
            <PrivacyNoticeSettings
              enabled={privacyNoticeEnabled}
              policyUrl={privacyPolicyUrl}
              text={privacyNoticeText}
              error={privacyNoticeError}
              onEnabledChange={setPrivacyNoticeEnabled}
              onPolicyUrlChange={setPrivacyPolicyUrl}
              onTextChange={setPrivacyNoticeText}
            />
          </SettingsSection>

          <SettingsSection title="Help center" icon={HelpCircleIcon} bodyClassName="py-4"
            summary="Choose spaces for the widget Help tab and portal suggestions">
            <HelpSpacesPicker spaces={docsSpaces} loading={docsSpacesLoading} selectedIds={widgetHelpSpaceIds} onToggle={toggleHelpSpace} />
          </SettingsSection>
          {chatWidgetAIAssistantCard}
          <SettingsSection title="Availability" icon={Message01Icon} bodyClassName="py-1"
            defaultOpen={scheduleHasIssue} summary={scheduleHasIssue
              ? <span className="text-quiet-danger-action">Check your business hours.</span>
              : <>{businessHoursEnabled ? timezone : 'Schedule off'} · {formatReplyTimeCopy(replyTimePreset, replyTimeCustomMinutes ?? 0)}</>}>
            <SettingsSwitch label="Enable availability schedule" checked={businessHoursEnabled} onCheckedChange={setBusinessHoursEnabled}
              description="After AI handoff, your team’s availability and reply times follow this schedule." />
            {businessHoursEnabled && (
              <>
                <SettingsRow label="Timezone" htmlFor="support-timezone">
                  <TimezoneSelector id="support-timezone" value={timezone} onChange={setTimezone} variant="underline" />
                </SettingsRow>
                <SettingsSubheading>Business hours</SettingsSubheading>
                <BusinessHoursEditor schedule={businessHoursSchedule} onChange={setSchedule} />
                <SettingsRow label="Outside hours message" htmlFor="outside-msg">
                  <QuietUnderlineTextarea id="outside-msg" value={outsideMessage} onChange={event => setOutsideMessage(event.target.value)}
                    placeholder="We’re currently offline. Leave a message and we’ll get back to you!" />
                </SettingsRow>
              </>
            )}
            <SettingsSubheading>Reply expectations</SettingsSubheading>
            <SettingsRow label="Expected reply time" htmlFor="reply-time-preset" description="Shown during business hours.">
              <QuietSelect id="reply-time-preset" label="Expected reply time" value={replyTimePreset} onChange={setReplyTimePreset} variant="underline"
                options={[
                  { value: 'few_minutes', label: 'Usually a few minutes' },
                  { value: 'few_hours', label: 'Usually a few hours' },
                  { value: 'same_day', label: 'Within a day' },
                  { value: 'custom', label: 'Custom…' },
                ]} />
            </SettingsRow>
            {replyTimePreset === 'custom' && (
              <SettingsRow label="Custom time" htmlFor="reply-time-custom-minutes">
                <div className="flex items-center gap-2">
                  <QuietUnderlineInput id="reply-time-custom-minutes" type="number" min={1} max={10080}
                    value={replyTimeCustomMinutes ?? ''} className="w-24" placeholder="30"
                    onChange={event => setReplyTimeCustomMinutes(event.target.value === '' ? null : Number(event.target.value))} />
                  <span className="text-xs text-quiet-text-secondary">minutes</span>
                </div>
              </SettingsRow>
            )}
            <SettingsRow label="Preview">
              <p className="text-xs text-quiet-text-secondary">“{formatReplyTimeCopy(replyTimePreset, replyTimeCustomMinutes ?? 0)}”</p>
            </SettingsRow>
            <SettingsRow label="Outage or maintenance banner" htmlFor="special-notice" className="mt-2 border-t border-quiet-divider-strong py-4"
              description="Show a temporary notice across the widget. Leave empty to hide it.">
              <QuietUnderlineTextarea id="special-notice" aria-describedby="special-notice-description" value={specialNoticeText}
                onChange={event => setSpecialNoticeText(event.target.value)} maxLength={SPECIAL_NOTICE_MAX_LENGTH}
                placeholder="Our team is catching up on a backlog. Replies may be slower today." />
              <p className="mt-1 text-right text-xs text-quiet-text-secondary tabular-nums">{specialNoticeText.length} / {SPECIAL_NOTICE_MAX_LENGTH}</p>
            </SettingsRow>
          </SettingsSection>
          <SettingsSection title="Chat features" icon={StarIcon} bodyClassName="py-1"
            summary={`File uploads ${fileUploadsEnabled ? 'on' : 'off'} · CSAT surveys ${csatEnabled ? 'on' : 'off'} · Fallback emails`}>
            <SettingsSwitch label="File uploads" description="Allow visitors to upload images, documents and other files up to 100 MB each."
              checked={fileUploadsEnabled} onCheckedChange={setFileUploadsEnabled} />
            <SettingsSwitch id="chat-csat-enabled" label="CSAT surveys" checked={csatEnabled} onCheckedChange={setCsatEnabled}
              className="border-t border-quiet-divider-strong"
              description="Ask customers to rate resolved conversations in the widget and customer portal. Ratings appear in the conversation and in Reports." />
            <SettingsSubheading>Fallback emails</SettingsSubheading>
            <p className="mt-1 text-xs leading-relaxed text-quiet-text-secondary">Visitors who disconnect before your team replies receive an email automatically.</p>
            <SettingsRow label="From name" htmlFor="email-fallback-from-name">
              <QuietUnderlineInput id="email-fallback-from-name" value={emailFallbackFromName}
                onChange={event => setEmailFallbackFromName(event.target.value)} placeholder={workspace?.name || 'Workspace name'} />
            </SettingsRow>
            <SettingsRow label="Delay before sending" htmlFor="email-fallback-delay" description="Seconds after the latest team reply.">
              <QuietUnderlineInput id="email-fallback-delay" aria-describedby="email-fallback-delay-description" type="number" min={10} max={600}
                className="w-24" value={emailFallbackDelaySecs} onChange={event => setEmailFallbackDelaySecs(Number(event.target.value) || DEFAULT_EMAIL_FALLBACK_DELAY_SECS)} />
            </SettingsRow>
            <SettingsRow label="Send window" htmlFor="email-fallback-send-window" description="Minutes before an unread reply becomes too old to email.">
              <QuietUnderlineInput id="email-fallback-send-window" aria-describedby="email-fallback-send-window-description" type="number" min={2} max={30}
                className="w-24" value={emailFallbackMaxDeliveryAgeMins} onChange={event => setEmailFallbackMaxDeliveryAgeMins(Number(event.target.value) || 10)} />
            </SettingsRow>
          </SettingsSection>
        </div>
    </PreviewLayout>
  );
}
