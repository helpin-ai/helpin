// ── Support ─────────────────────────────────────────────────────────

export type ConversationStatus = 'open' | 'waiting_on_customer' | 'waiting_on_team' | 'resolved' | 'spam';
export type ConversationPriority = 'low' | 'medium' | 'high' | 'urgent';
export type TicketSource = 'widget' | 'internal' | 'email' | 'api' | 'portal' | 'telegram' | 'slack';
export type MessageSenderType = 'customer' | 'user' | 'agent' | 'ai';
export type SupportConversationTriageStatus = 'not_run' | 'suggested' | 'auto_moved' | 'dismissed' | 'overridden';
export type SupportConversationTriageSource = 'rule' | 'ai';
export type SupportConversationTriageFeedbackAction = 'accepted' | 'dismissed' | 'corrected';
export type SupportSystemTag = 'ai_handoff' | 'ai_resolved';

export interface SupportTag {
  id: string;
  workspace_id: string;
  name: string;
  color?: string | null;
  created_at: string;
  updated_at: string;
}

export interface SupportConversationTriage {
  id: string;
  workspace_id: string;
  conversation_id: string;
  status: SupportConversationTriageStatus;
  intent?: string | null;
  confidence?: number | null;
  reason?: string | null;
  classifier_source: SupportConversationTriageSource;
  suggested_mailbox_id?: string | null;
  auto_moved: boolean;
  locked_at?: string | null;
  evaluated_at?: string | null;
  feedback_action?: SupportConversationTriageFeedbackAction | null;
  created_at: string;
  updated_at: string;
}

export interface SupportConversation {
  merged_into_id?: string | null;
  merge_revision?: number;
  merge_email_recipients?: string[];
  merge_has_widget?: boolean;
  /** A merged member came from a messaging app, including disconnected accounts. */
  merge_has_channel?: boolean;
  /** Live messaging destinations for this conversation, checked against its account and Support route. */
  provider_destinations?: { id: string; provider: 'slack' | 'telegram'; name: string; display_id: number }[];
  /** The connected bot's handle, for Telegram conversations. */
  channel_handle?: string;
  provider_channel_name?: string;
  merge_continuation_id?: string;
  merge_participants?: string[];
  list_last_message_preview?: string;
  anonymized_at?: string | null;
  /** Whether the request appears in the customer portal. */
  portal_visible?: boolean;
  /** The request type, and conversation field values by key. */
  request_type_id?: string | null;
  custom_fields?: Record<string, unknown>;
  portal_visibility_changed_at?: string | null;
  id: string;
  workspace_id: string;
  mailbox_id?: string | null;
  display_id: number;
  subject: string;
  status: ConversationStatus;
  flow_state?: 'ai_handling' | 'waiting_for_human' | 'queued_for_human' | 'after_hours_queue' | 'assigned_to_human' | 'resolved_by_ai' | 'resolved_by_human' | null;
  priority: ConversationPriority;
  customer_name?: string;
  customer_email?: string;
  primary_recipient_state?: 'confirmed' | 'unconfirmed';
  suggested_primary_recipient_email?: string | null;
  suggested_primary_recipient_name?: string | null;
  email_cc?: string[];
  email_thread_participants?: string[];
  email_unsubscribed?: boolean;
  anonymous_id?: string;
  opened_by_user_id?: string;
  assigned_user_id?: string;
  assigned_agent_id?: string;
  linked_task_id?: string;
  source: TicketSource;
  channel?: string;
  crm_contact_id?: string;
  crm_company_id?: string | null;
  ai_state?: 'pending' | 'resolved' | 'escalated' | null;
  ai_resolved_at?: string;
  ai_escalated_at?: string;
  ai_follow_up?: {
    id: string; run_id: string; status: 'scheduled' | 'assessing' | 'waiting' | 'resolved' | 'skipped' | 'cancelled' | 'failed' | 'handoff';
    sequence_version?: number; second_sent_at?: string; second_message_id?: string;
    source_message_id?: string; cancelled_by_user_id?: string;
    reason?: string; due_at: string; sent_at?: string; sent_message_id?: string; close_at?: string; created_at: string; updated_at: string;
  };
  ai_resolution_type?: 'confirmed' | 'assumed' | null;
  ai_turn_count?: number;
  customer_requested_human_at?: string;
  human_takeover?: boolean | null;
  ai_control_version?: number;
  ai_resumed_at?: string | null;
  ai_paused_at?: string | null;
  ai_paused_by_user_id?: string | null;
  list_last_message_id?: string | null;
  list_last_message_at?: string | null;
  list_last_activity_at?: string | null;
  last_message?: string;
  last_message_sender_type?: MessageSenderType | null;
  last_public_message_id?: string | null;
  last_public_message_at?: string | null;
  last_public_sender_type?: MessageSenderType | null;
  last_message_sender_display_name?: string | null;
  unread_count?: number;
  awaiting_reply?: boolean;
  customer_awaiting_response?: boolean;
  needs_human_reply?: boolean;
  state_version?: number;
  personal_state_version?: number;
  last_customer_message_id?: string | null;
  last_customer_message_at?: string | null;
  mailbox_name?: string | null;
  mailbox_handle?: string | null;
  mailbox_icon?: string | null;
  country_code?: string | null;
  country_name?: string | null;
  team_last_seen_at?: string;
  contact_last_seen_at?: string;
  triage?: SupportConversationTriage | null;
  tags?: SupportTag[];
  system_tags?: SupportSystemTag[];
  /** The customer's satisfaction rating once the conversation was rated. */
  csat?: SupportConversationCSAT | null;
  /** Hidden from team queues until this time, a customer reply, or a wake-up. */
  waiting_since?: string | null;
  snoozed_until?: string | null;
  snoozed_by_user_id?: string | null;
  sla?: SupportConversationSLA | null;
  created_at: string;
  updated_at: string;
}

export type SupportSLAMetric = 'first_response' | 'next_response' | 'resolution';
export type SupportSLAState = 'pending' | 'paused' | 'achieved' | 'breached' | 'cancelled';

export interface SupportConversationSLAItem {
  metric: SupportSLAMetric;
  state: SupportSLAState;
  due_at?: string | null;
  achieved_at?: string | null;
  breached_at?: string | null;
}

export interface SupportConversationSLA {
  policy_id?: string | null;
  policy_name: string;
  metrics: SupportConversationSLAItem[];
  /** Earliest due time of a target still open, including overdue ones. */
  next_due_at?: string | null;
  /** An open target is overdue right now. */
  breached: boolean;
  /** The AI still owns the conversation; targets start at the handoff. */
  ai_handling?: boolean;
  /** No policy applies any more; open targets were stopped. */
  ended?: boolean;
}

export interface SupportSLAPolicy {
  id: string;
  workspace_id: string;
  name: string;
  enabled: boolean;
  position: number;
  priorities: ConversationPriority[];
  mailbox_ids: string[];
  channels: string[];
  /** SLA tier ids, or "none" for conversations whose company has no tier. */
  company_tier_ids: string[];
  company_ids: string[];
  /** Names of the companies in company_ids. */
  companies: { id: string; name: string }[];
  request_type_ids?: string[];
  first_response_minutes?: number | null;
  next_response_minutes?: number | null;
  resolution_minutes?: number | null;
  business_hours: boolean;
  pause_while_waiting: boolean;
  /** Minutes before a target is due to warn; null when warnings are off. */
  warn_before_minutes?: number | null;
  /** Teammates notified on warnings and breaches, besides the usual ones. */
  notify_user_ids: string[];
  /** Also notify the company's customer success owner. */
  notify_cs_owner: boolean;
  /** Who takes an unassigned conversation when a warning fires. */
  assign_unassigned_user_id?: string | null;
  active_since: string;
  created_at: string;
  updated_at: string;
}

export interface SupportSLAPolicyInput {
  name: string;
  enabled?: boolean;
  priorities: string[];
  mailbox_ids: string[];
  channels: string[];
  company_tier_ids: string[];
  company_ids: string[];
  request_type_ids: string[];
  first_response_minutes?: number | null;
  next_response_minutes?: number | null;
  resolution_minutes?: number | null;
  business_hours: boolean;
  pause_while_waiting: boolean;
  warn_before_minutes: number | null;
  notify_user_ids: string[];
  notify_cs_owner: boolean;
  assign_unassigned_user_id: string | null;
}

/** In a policy's company_tier_ids: companies without a tier, and conversations without a company. */
export const SUPPORT_SLA_NO_TIER = 'none';

/** A level of support promised to companies, such as Gold. */
export interface SupportSLATier {
  id: string;
  workspace_id: string;
  name: string;
  description: string;
  position: number;
  company_count: number;
  policy_count: number;
  created_at: string;
  updated_at: string;
}

/** A company's tier and the enabled policies that can apply to it, in order. */
export interface SupportCompanySLA {
  company_id: string;
  tier_id: string | null;
  tier_name: string | null;
  has_custom: boolean;
  policies: {
    id: string;
    name: string;
    custom: boolean;
    priorities: ConversationPriority[];
    first_response_minutes?: number | null;
    next_response_minutes?: number | null;
    resolution_minutes?: number | null;
    business_hours: boolean;
  }[];
}

export interface SupportConversationCSAT {
  rating: number;
  comment?: string | null;
  submitted_at: string;
}

export interface SupportConversationUserState {
  workspace_id: string;
  conversation_id: string;
  user_id: string;
  last_read_customer_message_id?: string | null;
  last_read_customer_message_at?: string | null;
  unread_customer_message_count: number;
  manually_unread: boolean;
  mentioned_at?: string | null;
  relevance_mask: number;
  version: number;
}

export interface SendSupportConversationTranscriptResponse {
  success: boolean;
  message: string;
  email: string;
}

export interface UnreadStats {
  inbox: number;
  mine: number;
  waiting: number;
  ai_active: number;
  inbox_total?: number;
  mine_total?: number;
  waiting_total?: number;
  snoozed_total?: number;
  ai_active_total?: number;
  inbox_needs_human_reply?: number;
  mine_needs_human_reply?: number;
  waiting_needs_human_reply?: number;
  ai_active_needs_human_reply?: number;
  total?: number;
  my_inbox?: number;
  unassigned?: number;
}

export interface SupportInboxScope {
  id: string;
  name: string;
  handle: string;
  icon: string;
  is_shared: boolean;
  is_default: boolean;
  total_count?: number;
  unread_count: number;
  needs_human_reply_count?: number;
  active: boolean;
  linked_team_id?: string | null;
}

export type SupportInboxViewFilters = Record<string, string>;

export interface SupportInboxView {
  id: string;
  workspace_id: string;
  name: string;
  filters: SupportInboxViewFilters;
  is_shared: boolean;
  view_type: 'custom' | 'default' | 'team';
  view_key?: string;
  created_by: string;
  created_at: string;
  updated_at: string;
}

export interface SupportInboxViewCount {
  view_id: string;
  total_count: number;
  unread_count: number;
  needs_human_reply_count?: number;
}

export interface CreateSupportInboxViewRequest {
  name: string;
  filters: SupportInboxViewFilters;
  is_shared: boolean;
}

export interface UpdateSupportInboxViewRequest {
  name?: string;
  filters?: SupportInboxViewFilters;
  is_shared?: boolean;
}

export interface UpdateSupportInboxBuiltinViewRequest {
  view_key: string;
  filters: SupportInboxViewFilters;
}

export interface SupportInboxScopeListResponse {
  shared_inbox: SupportInboxScope;
  mailboxes: SupportInboxScope[];
}

export interface SupportWorkspaceUnreadCount {
  workspace_id: string;
  unread_count: number;
}

export interface SupportMailbox {
  archived_forwarding?: {
    inbound_address: string;
    source_address?: string | null;
    since: string;
    count: number;
    last_received_at?: string;
  };
  id: string;
  workspace_id: string;
  name: string;
  handle: string;
  icon: string;
  description?: string | null;
  routing_prompt?: string | null;
  triage_eligible: boolean;
  ai_replies_disabled?: boolean;
  linked_team_id?: string | null;
  linked_team_name?: string | null;
  visibility_mode: 'members_only';
  assignment_mode: 'manual' | 'specific_member' | 'round_robin';
  assignment_member_ids?: string[] | null;
  reply_time_preset?: string | null;
  reply_time_custom_minutes?: number | null;
  position: number;
  active: boolean;
  member_count?: number;
  unread_count?: number;
  created_by_id: string;
  created_at: string;
  updated_at: string;
}

export interface SupportMailboxMember {
  workspace_member_id: string;
  user_id?: string | null;
  email: string;
  display_name: string;
  avatar_url?: string | null;
  avatar_style?: string | null;
  avatar_seed?: string | null;
  avatar_background_mode?: string | null;
  avatar_background_color?: string | null;
  role: string;
}

export interface SupportInboxAlias {
  id: string;
  workspace_id: string;
  mailbox_id?: string | null;
  email: string;
}

export interface SupportReturnedEmail {
  received_at: string;
  from: string;
  to: string;
  cc?: string[];
  bcc?: string[];
  recipient?: string;
  message_id: string;
  in_reply_to?: string;
}

export interface SupportEmailRoute {
  id: string;
  workspace_id: string;
  mailbox_id?: string | null;
  route_key: string;
  inbound_address: string;
  source_address?: string | null;
  provider_type: 'forwarding';
  active: boolean;
  last_inbound_at?: string | null;
  confirmation_received_at?: string | null;
  confirmation_conversation_id?: string | null;
  verification_sent_at?: string | null;
  forwarding_verified_at?: string | null;
  forwarding_last_error?: string | null;
  created_by_id: string;
  created_at: string;
  updated_at: string;
  mailbox_name?: string | null;
  mailbox_handle?: string | null;
  mailbox_icon?: string | null;
  mailbox_ids?: string[];
}

export interface CreateSupportEmailRouteRequest {
  mailbox_id?: string | null;
  source_address?: string | null;
}

export interface SupportEmailSender {
  id: string;
  workspace_id: string;
  mailbox_id?: string | null;
  email: string;
  local_part: string;
  domain: string;
  display_name: string;
  postmark_domain_id?: number | null;
  return_path_domain: string;
  return_path_domain_cname_value: string;
  return_path_domain_verified: boolean;
  dkim_host: string;
  dkim_text_value: string;
  dkim_pending_host: string;
  dkim_pending_text_value: string;
  dkim_verified: boolean;
  dkim_update_status: string;
  dmarc_host: string;
  dmarc_policy: string;
  dmarc_record_present: boolean;
  dmarc_last_checked_at?: string | null;
  domain_status: 'pending_dns' | 'verified' | string;
  forwarding_status: 'not_started' | 'pending' | 'verified' | string;
  forwarding_address: string;
  forwarding_verified_at?: string | null;
  forwarding_last_checked_at?: string | null;
  forwarding_last_error?: string | null;
  email_route_id?: string | null;
  verification_status: 'pending_dns' | 'verified' | string;
  default_scope: 'none' | 'workspace' | 'mailbox' | string;
  active: boolean;
  last_checked_at?: string | null;
  last_error?: string | null;
  created_by_id: string;
  created_at: string;
  updated_at: string;
  mailbox_name?: string | null;
  mailbox_handle?: string | null;
  mailbox_icon?: string | null;
  mailbox_ids?: string[];
}

export interface CreateSupportEmailSenderRequest {
  email: string;
  display_name?: string;
  mailbox_id?: string | null;
}

export interface SetSupportEmailSenderDefaultRequest {
  single_mailbox?: boolean;
  default_scope: 'none' | 'workspace' | 'mailbox';
  mailbox_id?: string | null;
  mailbox_ids?: string[];
}

export interface UpdateSupportEmailSenderRequest {
  display_name?: string;
  default_scope?: 'none' | 'workspace' | 'mailbox';
  mailbox_id?: string | null;
  mailbox_ids?: string[];
}

export interface SupportEmailSenderDomain {
  id: string;
  workspace_id: string;
  domain: string;
  from_local_part: string;
  postmark_domain_id?: number | null;
  return_path_domain: string;
  return_path_domain_cname_value: string;
  return_path_domain_verified: boolean;
  dkim_host: string;
  dkim_text_value: string;
  dkim_pending_host: string;
  dkim_pending_text_value: string;
  dkim_verified: boolean;
  dkim_update_status: string;
  status: 'pending_dns' | 'verified' | string;
  active: boolean;
  last_checked_at?: string | null;
  last_error?: string | null;
  created_by_id: string;
  created_at: string;
  updated_at: string;
}

export interface CreateSupportEmailSenderDomainRequest {
  domain: string;
  from_local_part: string;
}

export interface CreateSupportMailboxRequest {
  name: string;
  handle: string;
  icon: string;
  description?: string | null;
  routing_prompt?: string | null;
  triage_eligible?: boolean;
  ai_replies_disabled?: boolean;
  linked_team_id?: string | null;
  workspace_member_ids: string[];
  assignment_mode: 'manual' | 'specific_member' | 'round_robin';
  assignment_member_ids?: string[];
  import_linked_team?: boolean;
}

export interface UpdateSupportMailboxRequest {
  name?: string;
  handle?: string;
  icon?: string;
  description?: string | null;
  routing_prompt?: string | null;
  triage_eligible?: boolean;
  ai_replies_disabled?: boolean;
  linked_team_id?: string | null;
  workspace_member_ids?: string[];
  assignment_mode?: 'manual' | 'specific_member' | 'round_robin';
  assignment_member_ids?: string[];
  active?: boolean;
  import_linked_team?: boolean;
  reply_time_preset?: string;
  reply_time_custom_minutes?: number | null;
  clear_reply_time_preset?: boolean;
  clear_reply_time_custom_minutes?: boolean;
}

export interface SupportTriageRuleConditions {
  condition_logic?: 'all' | 'any';
  phrase_contains: string[];
  email_domain_equals: string[];
  sender_email_contains?: string[];
}

export interface SupportTriageRule {
  id: string;
  workspace_id: string;
  priority: number;
  active: boolean;
  name: string;
  channels: TicketSource[];
  conditions: SupportTriageRuleConditions;
  target_mailbox_id: string;
  target_mailbox_name?: string | null;
  target_mailbox_handle?: string | null;
  created_by_id: string;
  created_at: string;
  updated_at: string;
}

export interface CreateSupportTriageRuleRequest {
  priority: number;
  active?: boolean;
  name: string;
  channels: TicketSource[];
  conditions: SupportTriageRuleConditions;
  target_mailbox_id: string;
}

/** Changes a macro or bulk action applies to a conversation; unset fields are left alone. */
export interface SupportConversationActions {
  status?: 'open' | 'waiting_on_customer' | 'waiting_on_team' | 'resolved';
  priority?: ConversationPriority;
  /** A teammate's user ID, or an empty string to unassign. */
  assign_user_id?: string;
  /** An inbox ID, or "shared" for the main inbox. */
  mailbox_id?: string;
  add_tag_ids?: string[];
  remove_tag_ids?: string[];
  snooze_minutes?: number;
}

export interface SupportActionResult {
  conversation_id: string;
  applied: string[];
  error?: string;
}

export interface SupportBulkActionResponse {
  results: SupportActionResult[];
  succeeded: number;
  failed: number;
}

export interface SupportCannedResponse {
  id: string;
  workspace_id: string;
  short_code: string;
  content: string;
  tag: string;
  /** Actions that make this shortcut a macro. */
  actions?: SupportConversationActions;
  created_by_id: string | null;
  created_at: string;
  updated_at: string;
}

export interface CreateCannedResponseRequest {
  short_code: string;
  content: string;
  tag?: string;
  title?: string;
  actions?: SupportConversationActions;
}

export interface UpdateCannedResponseRequest {
  short_code: string;
  content: string;
  tag?: string;
  title?: string;
  actions?: SupportConversationActions;
}

export interface UpdateSupportTriageRuleRequest {
  priority?: number;
  active?: boolean;
  name?: string;
  channels?: TicketSource[];
  conditions?: SupportTriageRuleConditions;
  target_mailbox_id?: string;
}

export interface SupportTeammatePresenceStatus {
  user_id: string;
  status: 'online' | 'away' | 'offline';
  source: 'auto' | 'manual';
  manual_status?: 'online' | 'away' | 'offline';
  last_seen_at?: string;
}

export interface ConversationListMeta {
  unread: UnreadStats;
}

/** Records that the viewer's own action left an inbox with nothing to reply to. */
export interface RecordSupportInboxClearRequest {
  conversation_id: string;
  /** A team inbox, the main shared inbox, or the viewer's own queue. */
  scope: 'mailbox' | 'shared' | 'mine';
  mailbox_id: string | null;
  /** Viewer's local date, YYYY-MM-DD. */
  local_date: string;
  /** Viewer's local midnight as an instant. */
  day_start: string;
}

export interface SupportInboxClearStats {
  streak_days: number;
  clears_today: number;
  resolved_today: number;
  cleared_count: number;
}

export interface ConversationListResponse {
  data: SupportConversation[];
  total: number;
  page: number;
  per_page: number;
  total_pages: number;
  meta: ConversationListMeta;
}

export interface SupportSearchHighlightRange {
  start: number;
  end: number;
}

export interface SupportSearchHighlight {
  field: string;
  text: string;
  ranges: SupportSearchHighlightRange[];
}

export interface SupportConversationSearchResult {
  conversation: SupportConversation;
  display_id: number;
  matched_fields: string[];
  snippet: string;
  highlights: SupportSearchHighlight[];
  score: number;
}

export interface SupportConversationSearchMeta {
  sort: 'relevance' | 'newest' | 'oldest' | string;
  query: string;
  total_capped: boolean;
  total_cap: number;
}

export interface SupportConversationSearchResponse {
  data: SupportConversationSearchResult[];
  total: number;
  page: number;
  per_page: number;
  total_pages: number;
  meta: SupportConversationSearchMeta;
}

export interface SupportConversationSearchParams {
  q?: string;
  sort?: 'relevance' | 'newest' | 'oldest';
  assigned_to?: string;
  mailbox_ids?: string;
  tag_ids?: string;
  customer_email?: string;
  created_from?: string;
  created_to?: string;
  statuses?: string;
  priorities?: string;
  title?: string;
  ai?: string;
  page?: number;
  per_page?: number;
}

export interface SupportAttachmentPayload {
  processing_status?: 'processing' | 'failed' | 'rejected' | '';
  processing_error?: string;
  id: string;
  file_key: string;
  file_name: string;
  file_type: string;
  file_size: number;
  url: string;
}

export interface SupportLinkPreview {
  url: string;
  title: string;
  description?: string;
  site_name?: string;
  image_url?: string;
  host: string;
}

export type SupportLinkSecurityStatus = 'no_match' | 'malicious' | 'unknown';

export interface SupportLinkSecurity {
  url: string;
  status: SupportLinkSecurityStatus;
  threat_types?: Array<'MALWARE' | 'SOCIAL_ENGINEERING' | 'UNWANTED_SOFTWARE'>;
  checked_at: string;
  expires_at: string;
}

/**
 * Canonical set of system_event_type values the backend emits on
 * message_type='system' rows. Renderers branch on this instead of
 * keyword-matching content. Source of truth:
 * server/internal/model/support_system_event.go.
 */
export const SUPPORT_SYSTEM_EVENT_TYPES = [
  'ai_paused',
  'ai_returned',
  'teammate_joined',
  'assigned',
  'unassigned',
  'took',
  'agent_assigned',
  'mailbox_moved',
  'triage_routed',
  'triage_dismissed',
  'ai_escalated',
  'delayed_team_reply',
  'customer_requested_human',
  'resolved',
  'reopened',
  'closed',
  'email_recipients_updated',
  'visitor_email_requested',
  'visitor_email_provided',
  'email_verification_requested',
  'email_verified',
  'email_verification_skipped',
  'tag_added',
  'tag_removed',
  'task_created',
  'csat_rated',
  'priority_changed',
  'snoozed',
  'unsnoozed',
  'waiting_marked',
  'waiting_stopped',
  'sla_breached',
  'task_linked',
  'task_unlinked',
  'request_type_changed',
  'field_changed',
] as const;

export type SupportSystemEventType = (typeof SUPPORT_SYSTEM_EVENT_TYPES)[number];

export interface SupportEmailVerification {
  state: 'none' | 'offered' | 'sent' | 'verified' | 'signed' | 'skipped' | 'expired' | 'locked' | 'unavailable';
  guidance?: 'verify_email' | 'authenticate' | 'review';
  can_request: boolean;
  request_again_at?: string;
  visitor_resend_limit_reached?: boolean;
  expires_at?: string;
}

export interface SupportMessage {
  returned_emails?: SupportReturnedEmail[];
 pending_send?: string;
 pending_failure?: string;
 pending_send_id?: string;
 pending_request?: CreateMessageRequest;
  id: string;
  client_message_id?: string;
  workspace_id: string;
  conversation_id: string;
  sender_type: MessageSenderType;
  sender_user_id?: string;
  sender_agent_id?: string;
  sender_display_name?: string;
  sender_avatar_url?: string;
  content: string;
  message_type?: string;
  system_event_type?: SupportSystemEventType;
  is_internal: boolean;
  metadata?: string;
  via_channel?: 'email' | 'widget' | 'portal' | 'telegram' | 'slack' | null;
  email_notified_at?: string;
  widget_read_at?: string | null;
  email_read_at?: string;
  cancellable_until?: string;
  attachments?: SupportAttachmentPayload[];
  /** Sanitized HTML body — present only for inbound email messages (via_channel === 'email'). */
  html_body?: string;
  /** Markdown-friendly plaintext body — present only for inbound email messages. */
  stripped_text?: string;
  /** Backend-projected visible reply text, excluding confidently detected history. */
  email_visible_text?: string;
  /** Backend-projected quoted history, retained for explicit expansion. */
  email_quoted_text?: string;
  /** Explicit quote-presence signal. Undefined means a legacy unprojected message. */
  email_has_quoted_content?: boolean;
  email_projection_confidence?: 'high' | 'medium' | 'none';
  email_projection_version?: number;
  /** Delivery status of the outbound email for this message. Only set when the message was sent via email. */
  email_delivery_status?: 'sent' | 'delivered' | 'opened' | 'bounced' | 'spam_complaint' | string;
  /** Delivery through a messaging app (Telegram). */
  channel_delivery?: { provider?: string; status: 'sending' | 'sent' | 'failed' | 'unconfirmed' | 'cancelled'; error_code?: string; retryable: boolean } | null;
  /** Human-readable bounce or complaint description. Empty unless delivery failed. */
  email_delivery_error?: string;
  /** Primary outbound email recipient, populated for messages sent via email. */
  email_to?: string;
  /** From header for inbound email messages, when present. */
  email_from?: string;
  /** Reply-To header for inbound email messages, when present. */
  email_reply_to?: string;
  /** Outbound email CC recipients, populated for messages sent via email. */
  email_cc?: string[];
  /** Outbound email BCC recipients, populated for messages sent via email. */
  email_bcc?: string[];
  created_at: string;
  updated_at: string;
}

export interface SupportMessagePage {
  data: SupportMessage[];
  has_more: boolean;
  next_cursor?: string;
}

/** A help-center article or file the team sent to the customer in a reply. */
export interface SupportSharedItem {
  kind: 'doc' | 'file';
  id: string;
  title: string;
  url: string;
  file_type?: string;
  file_size?: number;
  message_id: string;
  shared_at: string;
}

export interface UpdateSupportNoteRequest {
  content: string;
  attachment_ids: string[];
  expected_updated_at: string;
}

export interface SupportMessageActionResponse {
  id: string;
  markdown?: string;
  email_already_sent: boolean;
}

export interface SupportMessageInfo {
  email_direction?: string;
  reply_to?: string;
  original_text?: string;
  translation_language?: string;
  id: string;
  sent_at: string;
  sender: {
    id?: string;
    name: string;
    type: string;
    avatar_url?: string;
  };
  from: string;
  to_email?: string;
  cc_emails?: string[];
  bcc_emails?: string[];
  origin: string;
  external_email?: boolean;
  captured_via?: string;
  type: string;
  email_delivery_status?: string;
  email_delivery_status_label?: string;
  delivered?: {
    channel: string;
    delivered_at: string;
  } | null;
  not_delivered_reason?: string | null;
  read: boolean;
  read_at?: string | null;
  read_status_label?: string;
  edited: boolean;
  edited_at?: string;
  translated: boolean;
  automated: boolean;
}

export interface SupportMessageEmailDetail {
  id: string;
  message_id: string;
  direction: 'inbound' | 'outbound' | string;
  subject: string;
  from_email: string;
  to_email: string;
  reply_to?: string;
  cc_emails?: string[];
  bcc_emails?: string[];
  rfc_message_id?: string;
  in_reply_to?: string;
  references_header?: string;
  stripped_text?: string;
  html_body?: string;
  status: string;
  delivered_at?: string;
  opened_at?: string;
  bounced_at?: string;
  error_message?: string;
  created_at: string;
  forwarded_attribution?: SupportForwardedAttribution;
}

export interface SupportForwardedAttribution {
  original_sender_email: string;
  original_sender_name?: string;
  forwarded_by_email: string;
  forwarded_by_name?: string;
  confidence: number;
  confidence_level: string;
  source: string;
}

export interface SupportAIPreviewHistoryTurn {
  sender_type: MessageSenderType;
  message_type?: string;
  content: string;
}

export interface SupportAIPreviewRequest {
  message: string;
  conversation_id?: string;
  history?: SupportAIPreviewHistoryTurn[];
  include_answer?: boolean;
  max_results?: number;
}

export type SupportAIRewriteOperation =
  | 'expand'
  | 'rephrase'
  | 'fix_grammar'
  | 'more_friendly'
  | 'more_formal';

export interface SupportAIRewriteDraftRequest {
  content: string;
  operation: SupportAIRewriteOperation;
}

/** A draft reply to render as the customer's email. Nothing is saved. */
export interface SupportReplyEmailPreviewRequest {
  content: string;
  reply_transport?: SupportReplyTransport;
  delivery_mode?: SupportReplyDeliveryMode;
  email_subject?: string;
  attachment_ids?: string[];
}

export interface SupportReplyEmailPreview {
  subject: string;
  from: string;
  html: string;
  text: string;
  /** Files sent as email attachments rather than links. */
  attachments: string[];
}

export interface SupportReplyTestEmailResult {
  sent_to: string;
  remaining_today: number;
}

export interface SupportAIRewriteDraftResponse {
  content: string;
  operation: SupportAIRewriteOperation;
  provider: string;
  model: string;
}

export interface SupportAIPreviewQueryPlan {
  decision: string;
  issue_key: string;
  issue_summary: string;
  progress_signal: string;
  standalone_query: string;
  search_queries: string[];
  clarifying_question: string;
  greeting_reply: string;
  reason: string;
  tokens_used: number;
  fallback_used: boolean;
  error?: string;
}

export interface SupportAIPreviewSearchResult {
  reference_id: string;
  source_type: string;
  title: string;
  url?: string;
  chunk_index: number;
  combined_score: number;
  vector_score: number;
  lexical_score: number;
  snippet: string;
}

export interface SupportAIPreviewRetrieval {
  query_count: number;
  result_count: number;
  results: SupportAIPreviewSearchResult[];
  error?: string;
}

export interface SupportAIPreviewAnswer {
  content: string;
  can_answer: boolean;
  source_doc_ids: string[];
  llm_confidence: number;
  grounded_confidence: number;
  tokens_used: number;
  provider: string;
  model: string;
}

export interface SupportAIPreviewResponse {
  run_id?: string;
  status?: string;
  provider?: string;
  model?: string;
  profile_id?: string;
  excluded_tools?: string[];
  conversation_source: string;
  confidence_threshold: number;
  total_tokens_used: number;
  final_decision: string;
  final_reason: string;
  query_plan: SupportAIPreviewQueryPlan;
  retrieval: SupportAIPreviewRetrieval;
  answer?: SupportAIPreviewAnswer;
}

export interface AIMessageMetadata {
  ai_auto_reply: boolean;
  ai_sources: Array<{
    docId: string;
    title: string;
    snippet: string;
    confidence: number;
    url?: string;
  }>;
  ai_confidence?: number;
  ai_model: string;
  ai_tokens_used: number;
  ai_agent_id: string;
  ai_reply_kind?: string;
  ai_issue_key?: string;
  ai_issue_summary?: string;
  ai_progress_state?: string;
  link_previews?: SupportLinkPreview[];
}

export interface AgentKnowledgeSource {
  id: string;
  agent_id: string;
  scope_type?: 'space' | 'collection' | 'article';
  space_id: string;
  collection_id?: string | null;
  document_id?: string | null;
  workspace_id: string;
  sync_status: 'queued' | 'running' | 'ready' | 'failed' | 'stale' | 'disabled';
  sync_progress: number;
  indexed_documents: number;
  indexed_chunks: number;
  last_sync_error?: string | null;
  last_sync_started_at?: string | null;
  last_sync_completed_at?: string | null;
  space_name?: string;
  space_type?: string;
  collection_name?: string;
  document_title?: string;
  created_at: string;
  updated_at: string;
}

export type CuratedGuidanceIntent = 'pricing_general' | 'plan_recommendation' | 'billing_tax' | 'unknown';
export type CuratedGuidanceStatus = 'active' | 'disabled';

export interface CuratedGuidance {
  id: string;
  workspace_id: string;
  agent_id: string;
  title: string;
  question_patterns: string[];
  answer: string;
  intent: CuratedGuidanceIntent;
  topics: string[];
  language: string;
  status: CuratedGuidanceStatus;
  valid_from?: string | null;
  valid_until?: string | null;
  created_at: string;
  updated_at: string;
}

export interface CreateCuratedGuidanceRequest {
  title: string;
  question_patterns: string[];
  answer: string;
  intent: CuratedGuidanceIntent;
  topics: string[];
  language: string;
  valid_from?: string | null;
  valid_until?: string | null;
}

export interface UpdateCuratedGuidanceRequest extends Partial<CreateCuratedGuidanceRequest> {
  status?: CuratedGuidanceStatus;
}

export interface AgentKnowledgeSourceRequest {
  scope_type: 'space' | 'collection' | 'article';
  space_id: string;
  collection_id?: string | null;
  document_id?: string | null;
}

export interface SupportContentSource {
  id: string;
  workspace_id: string;
  name: string;
  source_type?: 'website' | 'file';
  start_url: string;
  file_name?: string | null;
  file_size?: number;
  content_type?: string | null;
  storage_key?: string | null;
  crawl_limit: number;
  crawl_depth: number;
  crawl_source: 'all' | 'sitemaps' | 'links';
  formats: string[];
  render: boolean;
  include_external_links: boolean;
  include_subdomains: boolean;
  include_patterns: string[];
  exclude_patterns: string[];
  crawl_purposes: string[];
  max_age_seconds: number;
  modified_since?: string | null;
  json_prompt?: string | null;
  json_response_format?: unknown;
  sync_status: 'queued' | 'running' | 'ready' | 'failed' | 'stale' | 'disabled';
  sync_progress: number;
  indexed_pages: number;
  indexed_chunks: number;
  last_sync_warning?: string | null;
  last_sync_error?: string | null;
  last_crawl_job_id?: string | null;
  last_sync_started_at?: string | null;
  last_sync_completed_at?: string | null;
  next_sync_at?: string | null;
  created_at: string;
  updated_at: string;
}

export interface SupportContentPage {
  id: string;
  workspace_id: string;
  content_source_id: string;
  url: string;
  title: string;
  http_status: number;
  content_format: string;
  content_hash: string;
  content_text?: string;
  content_length: number;
  last_crawled_at: string;
  created_at: string;
  updated_at: string;
}

export interface CreateSupportContentSourceRequest {
  name: string;
  start_url: string;
  crawl_limit: number;
  crawl_depth: number;
  crawl_source: 'all' | 'sitemaps' | 'links';
  formats: string[];
  render: boolean;
  include_external_links: boolean;
  include_subdomains: boolean;
  include_patterns: string[];
  exclude_patterns: string[];
  crawl_purposes: string[];
  max_age_seconds: number;
  modified_since?: string | null;
  json_prompt?: string | null;
  json_response_format?: unknown;
}

export interface CreateSupportContentSourceFileUploadRequest {
  name: string;
  file_name: string;
  file_size: number;
  content_type: string;
}

export interface CreateSupportContentSourceFileUploadResponse {
  source: SupportContentSource;
  upload_url: string;
}

export interface UpdateSupportContentSourceRequest {
  name?: string;
  start_url?: string;
  crawl_limit?: number;
  crawl_depth?: number;
  crawl_source?: 'all' | 'sitemaps' | 'links';
  formats?: string[];
  render?: boolean;
  include_external_links?: boolean;
  include_subdomains?: boolean;
  include_patterns?: string[];
  exclude_patterns?: string[];
  crawl_purposes?: string[];
  max_age_seconds?: number;
  modified_since?: string | null;
  json_prompt?: string | null;
  json_response_format?: unknown;
}

export interface CreateConversationRequest {
  mailbox_id?: string | null;
  subject: string;
  priority?: ConversationPriority;
  customer_name?: string;
  customer_email?: string;
  source?: TicketSource;
}

export type SupportReplyTransport = 'widget' | 'portal' | 'slack' | 'telegram';
export type SupportReplyDeliveryMode = 'chat_only' | 'chat_and_email' | 'email_only';

export interface CreateMessageRequest {
  expected_audience?: string;
  excluded_emails?: string[];
  expected_merge_revision?: number;
  send_original?: boolean;
 auto_translate?: boolean;
 translation_target_language?: string;
  content: string;
  client_message_id?: string;
  is_internal?: boolean;
  ai_assisted?: boolean;
  reply_transport?: SupportReplyTransport;
  provider_origin_id?: string;
  delivery_mode?: SupportReplyDeliveryMode;
  email_subject?: string;
  channels?: ('chat' | 'email')[];
  cc_emails?: string[];
  bcc_emails?: string[];
  attachment_ids?: string[];
}

export interface CreateConversationWithMessageRequest {
  mailbox_id?: string | null;
  subject: string;
  customer_name?: string;
  customer_email?: string;
  crm_contact_id?: string;
  channels?: ('chat' | 'email')[];
  content: string;
  attachment_ids?: string[];
  tag_ids?: string[];
  cc_emails?: string[];
  bcc_emails?: string[];
}

export interface CreateConversationWithMessageResponse {
  conversation: SupportConversation;
  message: SupportMessage;
}

export interface LinkTaskRequest {
  task_id: string;
}

export interface CreateTaskFromConversationRequest {
  owner_member_ids?: string[];
  assigned_agent_id?: string;
  run_on_create?: boolean;
  reviewed_draft?: boolean;
  source_hash?: string;
  team_id: string;
  name?: string;
  description?: string;
  task_type?: 'feature' | 'bug' | 'chore';
  workflow_id?: string;
  workflow_state_id?: string;
  epic_id?: string;
  sprint_id?: string;
  owner_member_id?: string;
  requester_member_id?: string;
  estimate?: number;
  priority?: 'none' | 'low' | 'medium' | 'high' | 'urgent';
  severity?: 'none' | 'minor' | 'major' | 'critical';
  deadline?: string;
  position?: number;
  blocked?: boolean;
  blocker?: string;
  template_id?: string;
  external_id?: string;
  owner_ids?: string[];
  follower_ids?: string[];
  label_ids?: string[];
  attachment_ids?: string[];
  checklist_items?: { text: string; position?: number }[];
  external_links?: { url: string; title?: string }[];
}

export interface CreateTaskFromConversationResponse {
  agent_run_error?: string;
  task_id: string;
  display_id: number;
  task_key: string;
  task_name: string;
  summary?: string;
  copied_contact_associations: number;
  copied_company_associations: number;
  copied_deal_associations: number;
}

export interface AssignConversationAgentRequest {
  agent_id: string;
}

export interface AssignConversationUserRequest {
  user_id: string | null;
}

export interface UpdateConversationCRMContactRequest {
  crm_contact_id: string | null;
}

export interface UpdateConversationCRMCompanyRequest {
  crm_company_id: string | null;
}

export interface UpdateConversationCustomerNameRequest {
  customer_name: string;
}

export interface UpdateConversationEmailRecipientsRequest {
  remove_cc_email?: string;
  primary_recipient_email?: string;
  primary_recipient_name?: string;
  cc_emails?: string[];
  confirm_primary?: boolean;
}

// ── Support Installation Settings ───────────────────────────────────

/** One open time range as "HH:MM"; end may be "24:00" for midnight. */
export interface BusinessHoursSlot {
  start: string;
  end: string;
}

export interface BusinessHoursDay {
  /** Mirrors the first slot for settings saved before slots existed. */
  start: string;
  end: string;
  enabled: boolean;
  slots?: BusinessHoursSlot[];
}

/** A widget button that starts a conversation in an inbox with tags. */
export interface SupportWidgetQuickOption {
  id: string;
  label: string;
  mailbox_id?: string | null;
  tag_ids?: string[];
}

export interface SupportInboxSettings {
  allow_cross_customer_merge?: boolean;
 translation_enabled?: boolean;
 translation_incoming_enabled?: boolean;
 translation_outgoing_enabled?: boolean;
 translation_customer_language?: string;
 default_agent_language?: string;
  email_capture_timing: 'after_ai_reply' | 'before_handoff' | 'never';
  require_email_before_chat: boolean;
  require_phone_after_email: boolean;
  welcome_message: string;
  quick_options?: SupportWidgetQuickOption[];
  quick_options_show_when_closed?: boolean;
  quick_options_show_greeting?: boolean;
  privacy_notice_enabled?: boolean;
  privacy_policy_url?: string;
  privacy_notice_text?: string;
  ai_enabled: boolean;
  ai_agent_id: string | null;
  ai_confidence_threshold: number;
  ai_response_mode: string;
  ai_reply_channels?: 'chat' | 'email' | 'both';
  ai_max_followups: number;
  ai_follow_up_enabled: boolean;
  /** Lets the AI check a connected repository before replying by email. */
  ai_email_code_check_enabled?: boolean;
  ai_follow_up_delay_hours: number;
  ai_follow_up_second_delay_hours: number;
  ai_follow_up_close_hours: number;
  ai_follow_up_max_per_conversation: number;
  ai_auto_resolve_timeout: number;
  show_talk_to_human: boolean;
  escalation_message: string;
  escalation_message_busy?: string;
  escalation_message_after_hours?: string;
  email_handoff_message?: string;
  email_handoff_message_after_hours?: string;
  delayed_team_reply_minutes?: number;
  delayed_team_reply_message?: string;
  delayed_team_reply_message_no_email?: string;
  handoff_behavior: string;
  handoff_team_id: string | null;
  default_mailbox_id: string | null;
  ai_handoff_mailbox_id: string | null;
  triage_enabled: boolean;
  triage_auto_move_enabled: boolean;
  triage_confidence_threshold: number;
  triage_widget_enabled: boolean;
  triage_email_enabled: boolean;
  triage_internal_enabled: boolean;
  triage_fallback_behavior: 'shared' | 'default';
  triage_rerun_on_meaning_change: boolean;
  triage_daily_budget: number;
  triage_skip_spam_conversations: boolean;
  triage_deduplicate_first_message: boolean;
  ai_priority_enabled: boolean;
  business_hours_enabled: boolean;
  business_hours_timezone: string;
  business_hours_schedule: Record<string, BusinessHoursDay>;
  outside_hours_message: string;
  reply_time_preset?: string;
  reply_time_custom_minutes?: number | null;
  special_notice_text?: string | null;
  email_fallback_enabled: boolean;
  email_fallback_delay_secs: number;
  email_fallback_from_name: string;
  email_fallback_max_delivery_age_secs: number;
  forwarded_email_detection_enabled: boolean;
  forwarded_email_detection_mode: string;
  forwarded_email_min_confidence: number;
  brand_color: string;
  show_branding: boolean;
  color_scheme: string;
  button_color: string;
  button_icon_color: string;
  logo_url: string;
  launcher_position: string;
  launcher_icon: string;
  ai_display_name?: string;
  widget_name: string;
  widget_avatar_url: string;
  widget_help_space_ids: string[];
  portal_enabled: boolean;
  portal_requests_only: boolean;
  portal_anonymous_intake_enabled: boolean;
  portal_intake_enabled: boolean;
  /** Show customers when the team's reply is due on portal requests. */
  portal_show_reply_by?: boolean;
  /** Whom requesters may copy on portal requests; empty turns copying off. */
  portal_cc_mode?: '' | 'colleagues' | 'any';
  /** Ask AI help assistant on the help center and in the customer portal. */
  help_assistant_enabled?: boolean;
  portal_access_mode?: CustomerPortalAccessMode;
  portal_ai_mode?: 'off' | 'internal_note';
  portal_ai_agent_id?: string | null;
  csat_enabled: boolean;
  file_uploads_enabled: boolean;
  force_visitor_identity: boolean;
}

export interface SupportRoutingUsageStatus {
  triage_enabled: boolean;
  daily_budget: number;
  used_today: number;
  remaining_today?: number | null;
  reset_at: string;
  exhausted: boolean;
}

export interface WidgetOriginSettings {
  allowed_origins: string[];
  identity_verification_mode: 'report_only' | 'enforced';
}

export interface SupportInstallationResponse extends WidgetOriginSettings {
  id: string;
  workspace_id: string;
  widget_key: string;
  /** Origins from the workspace website, offered only while `allowed_origins` is empty. Not saved. */
  suggested_allowed_origins?: string[];
  event_key_configured?: boolean;
  legacy_shared_credential?: boolean;
  signing_overlap_until?: number;
  event_overlap_until?: number;
  /** Whether a signing credential has been issued to the customer. */
  signing_secret_configured?: boolean;
  settings: SupportInboxSettings;
  active: boolean;
  created_at: string;
  updated_at: string;
}

export interface WidgetSigningSecretResponse {
  previous_valid_until?: number;
  secret_key: string;
  rotated_at?: string;
}

interface SupportTranslationPreference {
 reading_language: string;
 auto_translate_incoming: boolean;
 auto_translate_outgoing: boolean;
}
interface SupportTranslationConversation {
 customer_language: string;
 translation_mode: 'inherit' | 'on' | 'off';
}
export interface SupportTranslationOptions {
 available: boolean;
 unavailable_reason?: string;
 jev_review: boolean;
 languages: Record<string, string>;
 detected_customer_language?: string;
 preference: SupportTranslationPreference;
 conversation: SupportTranslationConversation;
}
export interface SupportTranslation {
  updated_at: string;
 id: string;
 conversation_id: string;
 purpose: 'message_display' | 'manual_display' | 'outgoing_reply';
 source_message_id?: string;
 sent_message_id?: string;
 source_text: string;
 source_hash: string;
 source_language: string;
 target_language: string;
 translated_text: string;
 status: 'pending' | 'ready' | 'failed' | 'expired';
 review_status: 'not_requested' | 'pending' | 'accepted' | 'needs_review' | 'unavailable' | 'shadow_accepted' | 'shadow_rejected';
 error_code?: string;
 created_at: string;
 expires_at?: string;
}

export type CustomerPortalAccessMode = 'approved_contacts' | 'company_members' | 'any_verified_email';
export type CustomerPortalContactAccessValue = 'allowed' | 'blocked';

export interface CustomerPortalAccessSummary {
  access_mode: CustomerPortalAccessMode;
  allowed_contacts: number;
  conflicts: number;
  conflict_emails: string[];
  anonymous_intake_delivery_available: boolean;
  /** Where customers reach the portal: the help center at /requests, or the app. */
  public_url?: string;
}

export interface CustomerPortalContactAccess {
  portal_access: CustomerPortalContactAccessValue | null;
  /** Overrides the default role of the contact's companies; null follows them. */
  portal_role?: CustomerPortalRole | null;
  shared_email_contacts: number;
}

/** Requesters see their own requests; members see every request from their company. */
export type CustomerPortalRole = 'requester' | 'member';
/** A role in one company; admin exists only there. */
export type CustomerPortalCompanyRole = CustomerPortalRole | 'admin';

export interface CustomerPortalCompanyContact {
  id: string;
  first_name: string;
  last_name?: string | null;
  email?: string | null;
  portal_access: CustomerPortalContactAccessValue | null;
  portal_role: CustomerPortalRole | null;
  /** The contact's role in this company, which wins over portal_role here. */
  company_role?: CustomerPortalCompanyRole | null;
  /** A support admin gave this contact access to the company's portal requests. */
  member: boolean;
  shared_email_contacts: number;
  last_signed_in_at?: string | null;
}

export interface CustomerPortalCompanyAccess {
  /** Null keeps the portal personal for this company's contacts. */
  default_role: CustomerPortalRole | null;
  /** The company's email domain; bulk adding needs it. */
  domain?: string | null;
  contacts: CustomerPortalCompanyContact[];
  access_mode: CustomerPortalAccessMode;
  portal_enabled: boolean;
  /** How many of the company's requests members could see. */
  request_count: number;
  /** Company admins may invite colleagues; any_domain lifts the company domain rule. */
  admin_invites?: boolean;
  invite_any_domain?: boolean;
  /** Recent changes company admins made to the company's people. */
  activity?: CustomerPortalCompanyEvent[];
}

export interface CustomerPortalCompanyEvent {
  id: string;
  event_type: 'invited' | 'role_changed' | 'removed';
  subject_email: string;
  before?: string | null;
  after?: string | null;
  actor_name?: string;
  occurred_at: string;
}

export interface CustomerPortalCompanyAudience {
  company_id: string;
  company_name: string;
  /** Allowed company members besides the requester who can read the conversation. */
  members: number;
}

/** What a teammate should know about a conversation's portal side. */
export interface CustomerPortalConversationContext {
  company: CustomerPortalCompanyAudience | null;
  /** Help center articles the customer saw while writing the request. */
  intake: {
    /** Public articles carry their help center url; articles for signed-in customers carry portal_article_id instead. */
    opened_articles: Array<{ id: string; title: string; space_name?: string; url?: string; portal_article_id?: string }>;
    /** The help assistant conversation that handed the customer off, if any. */
    assistant?: Array<{ role: 'user' | 'assistant'; content: string; status: string; citations: Array<{ article_id: string; title: string; url?: string }> }>;
    suggested_count: number;
  } | null;
}

export interface SupportConversationMerge {
  id: string;
  operation_id: string;
  source_id: string;
  target_id: string;
  actor_id: string;
  actor_name?: string;
  cross_customer: boolean;
  created_at: string;
  ended_at?: string;
  ended_by?: string;
  source?: SupportConversation;
  target?: SupportConversation;
}

export interface SupportMergePreview {
  restore_inbox_required?: boolean;
  target: SupportConversation;
  sources: SupportConversation[];
  preview_token: string;
  cross_customer: boolean;
  participants: string[];
  stops_ai: boolean;
  reopens: boolean;
  transfers_access: boolean;
}

export interface SupportMergeResult {
  conversation_id: string;
  affected_ids: string[];
  merges: SupportConversationMerge[];
}

export type WebhookEventType =
  | 'conversation.created'
  | 'conversation.status_changed'
  | 'conversation.assigned'
  | 'conversation.priority_changed'
  | 'conversation.snoozed'
  | 'message.created'
  | 'sla.warning'
  | 'sla.breached'
  | 'csat.submitted';

/** A connected messaging account (a Telegram bot) that feeds an inbox. */
export interface SupportChannelAccount {
  id: string
  workspace_id: string
  provider: 'telegram'
  external_account_id: string
  display_name: string
  handle: string
  mailbox_id: string | null
  ai_replies_disabled: boolean
  status: 'active' | 'reauthorization_required' | 'disabled'
  last_error_code: string | null
  last_error_message: string | null
  last_event_at: string | null
  created_at: string
  failed_deliveries: number
  unconfirmed_deliveries: number
}

export interface WebhookEndpoint {
  id: string;
  workspace_id: string;
  url: string;
  description: string;
  /** Subscribed events; empty means every event. */
  events: WebhookEventType[];
  /** Inboxes to send events for; empty means every inbox. */
  mailbox_ids: string[];
  secret_hint: string;
  enabled: boolean;
  disabled_reason: string;
  failure_count: number;
  last_success_at?: string | null;
  last_failure_at?: string | null;
  created_at: string;
  updated_at: string;
}

export interface WebhookEndpointInput {
  url: string;
  description: string;
  events: WebhookEventType[];
  mailbox_ids: string[];
  enabled?: boolean;
}

/** Returned once when a webhook is created or its secret rotated. */
export interface WebhookEndpointSecret {
  endpoint: WebhookEndpoint;
  secret: string;
}

export interface WebhookDelivery {
  id: string;
  endpoint_id: string;
  event_id: string;
  event_type: WebhookEventType | 'ping';
  payload: unknown;
  status: 'pending' | 'succeeded' | 'failed';
  attempts: number;
  next_attempt_at: string;
  last_status_code?: number | null;
  last_error: string;
  last_attempt_at?: string | null;
  duration_ms?: number | null;
  delivered_at?: string | null;
  created_at: string;
}
