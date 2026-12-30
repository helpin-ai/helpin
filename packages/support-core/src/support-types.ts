export type ConversationStatus = 'open' | 'waiting_on_customer' | 'waiting_on_team' | 'resolved' | 'spam'
export type ConversationPriority = 'low' | 'medium' | 'high' | 'urgent'
export type TicketSource = 'widget' | 'internal' | 'email' | 'api'
export type MessageSenderType = 'customer' | 'user' | 'agent' | 'ai'
export type SupportConversationTriageStatus =
  | 'not_run'
  | 'suggested'
  | 'auto_moved'
  | 'dismissed'
  | 'overridden'
export type SupportConversationTriageSource = 'rule' | 'ai'
export type SupportConversationTriageFeedbackAction = 'accepted' | 'dismissed' | 'corrected'

export interface SupportConversationTriage {
  id: string
  workspace_id: string
  conversation_id: string
  status: SupportConversationTriageStatus
  intent?: string | null
  confidence?: number | null
  reason?: string | null
  classifier_source: SupportConversationTriageSource
  suggested_mailbox_id?: string | null
  auto_moved: boolean
  locked_at?: string | null
  evaluated_at?: string | null
  feedback_action?: SupportConversationTriageFeedbackAction | null
  created_at: string
  updated_at: string
}

/** AI draft-rewrite operations offered in the composer (mirrors web). */
export type SupportAIRewriteOperation = 'expand' | 'rephrase' | 'fix_grammar' | 'more_friendly' | 'more_formal'

export interface SupportAIRewriteDraftRequest {
  content: string
  operation: SupportAIRewriteOperation
}

export interface SupportAIRewriteDraftResponse {
  content: string
  operation: SupportAIRewriteOperation
  provider: string
  model: string
}

/** Widget installation + settings. Only the fields the mobile app needs are typed. */
export interface SupportInstallation {
  id: string
  workspace_id: string
  widget_key: string
  active: boolean
  settings: {
    /** When true, replies to an offline widget visitor are delivered by email. */
    email_fallback_enabled?: boolean
    [key: string]: unknown
  }
  created_at: string
  updated_at: string
}

/** A saved canned response / shortcut. `short_code` starts with `!` (e.g. `!thanks`). */
export interface SupportCannedResponse {
  id: string
  workspace_id: string
  short_code: string
  content: string
  tag: string
  created_by_id: string | null
  created_at: string
  updated_at: string
}

export interface CreateSupportCannedResponseRequest {
  short_code: string
  content: string
  tag?: string
  /** Deprecated compatibility field still accepted by older API processes. */
  title?: string
}

export type UpdateSupportCannedResponseRequest = CreateSupportCannedResponseRequest

/** A workspace-scoped, user-authored support tag. `color` is a hex string (e.g. `#2563eb`). */
export interface SupportTag {
  id: string
  workspace_id?: string
  name: string
  color?: string | null
}

export interface SendSupportConversationTranscriptResponse {
  success: boolean
  message: string
  email: string
}

/** Atomic outbound-conversation contract shared with the web support inbox. */
export interface CreateConversationWithMessageRequest {
  mailbox_id?: string | null
  subject: string
  customer_name?: string
  customer_email?: string
  crm_contact_id?: string
  channels?: ('chat' | 'email')[]
  content: string
  attachment_ids?: string[]
  tag_ids?: string[]
  cc_emails?: string[]
  bcc_emails?: string[]
}

export interface CreateConversationWithMessageResponse {
  conversation: SupportConversation
  message: SupportMessage
}

export interface UpdateConversationEmailRecipientsRequest {
  primary_recipient_email?: string
  primary_recipient_name?: string
  cc_emails?: string[]
  confirm_primary?: boolean
}

export interface CreateTaskFromConversationRequest {
  team_id: string
  name?: string
  description?: string
  task_type?: 'feature' | 'bug' | 'chore'
  priority?: 'none' | 'low' | 'medium' | 'high' | 'urgent'
}

export interface CreateTaskFromConversationResponse {
  task_id: string
  display_id: number
  task_key: string
  task_name: string
  summary?: string
  copied_contact_associations: number
  copied_company_associations: number
  copied_deal_associations: number
}

export type SupportRunInteractionKind =
  | 'request_user_input'
  | 'approval_request'
  | 'command_execution_approval'
  | 'file_change_approval'
  | 'permissions_approval'
  | 'review_checkpoint'
  | 'auth_required'

export interface SupportRunInteraction {
  id?: string
  interaction_id?: string
  interaction_kind: SupportRunInteractionKind
  status: 'pending' | 'resolved' | 'cancelled'
  request_schema_version: string
  response_schema_version?: string
  request_payload: Record<string, unknown>
  response_payload?: Record<string, unknown>
  title?: string
  summary?: string
  resolved_at?: string
  resolved_by?: string
}

export interface SupportAIRunInteractionsResponse {
  run_id: string
  interactions: SupportRunInteraction[]
}

export interface ResolveSupportRunInteractionRequest {
  response_payload: Record<string, unknown>
  followup_message?: string
}

export type SupportAgentRunStatus = 'queued' | 'running' | 'paused' | 'completed' | 'failed' | 'cancelled'
export type SupportAgentRunApprovalState = 'not_required' | 'pending' | 'approved' | 'changes_requested' | string

export interface SupportAgentRun {
  id: string
  workspace_id: string
  agent_id: string
  conversation_id?: string
  target_type: string
  target_id: string
  runtime_kind: string
  invocation_mode: string
  approval_state: SupportAgentRunApprovalState
  pause_reason: string
  status: SupportAgentRunStatus
  execution_stage?: string
  input: Record<string, unknown>
  output_summary: Record<string, unknown>
  tokens_used: number
  error_message?: string
  started_at?: string
  completed_at?: string
  created_at: string
  updated_at: string
}

export interface SupportAgentRunMessage {
  id: string
  workspace_id: string
  run_id: string
  dock_chat_sequence?: number
  client_message_id?: string
  role: string
  content: string
  message_type: string
  sequence_no: number
  created_at: string
}

export interface SupportDockChat {
  id: string
  workspace_id: string
  user_id: string
  title: string
  visibility: 'private' | 'module' | 'workspace'
  module_id?: 'support' | 'crm' | 'pm' | 'docs' | null
  support_conversation_id?: string | null
  active_run_id?: string | null
  active_run_status?: SupportAgentRunStatus | null
  last_message_at?: string | null
  archived_at?: string | null
  created_at: string
  updated_at: string
}

export interface SupportDockChatDetail {
  chat: SupportDockChat
  run?: SupportAgentRun | null
  accepted_message?: SupportAgentRunMessage | null
  plan_ids: string[]
}

export interface SupportDockChatMessageListResponse {
  messages: SupportAgentRunMessage[]
  next_before?: number | null
}

export interface SupportDockPageContext {
  entity_type: 'support_conversation'
  entity_id: string
  display_title: string
}

export interface SendSupportDockChatMessageRequest {
  client_message_id: string
  content: string
  page_context: SupportDockPageContext
}

export interface SupportConversation {
  id: string
  workspace_id: string
  mailbox_id?: string | null
  display_id: number
  subject: string
  status: ConversationStatus
  flow_state?:
    | 'ai_handling'
    | 'waiting_for_human'
    | 'queued_for_human'
    | 'after_hours_queue'
    | 'assigned_to_human'
    | 'resolved_by_ai'
    | 'resolved_by_human'
    | null
  priority: ConversationPriority
  customer_name?: string
  customer_email?: string
  primary_recipient_state?: 'confirmed' | 'unconfirmed'
  suggested_primary_recipient_email?: string | null
  suggested_primary_recipient_name?: string | null
  email_cc?: string[]
  email_thread_participants?: string[]
  email_unsubscribed?: boolean
  anonymous_id?: string
  opened_by_user_id?: string
  assigned_user_id?: string
  assigned_agent_id?: string
  linked_task_id?: string
  source: TicketSource
  crm_contact_id?: string
  ai_state?: 'pending' | 'resolved' | 'escalated' | null
  ai_resolved_at?: string
  ai_escalated_at?: string
  ai_resolution_type?: 'confirmed' | 'assumed' | null
  ai_turn_count?: number
  ai_active_run_id?: string
  customer_requested_human_at?: string
  last_message?: string
  /** Sender type of the most recent message: 'contact' | 'user' | 'agent' | 'system'. */
  last_message_sender_type?: string | null
  last_message_sender_display_name?: string | null
  /** True when the latest inbound message is still awaiting a team reply. */
  waiting_since?: string | null
  needs_human_reply?: boolean
  snoozed_until?: string | null
  awaiting_reply?: boolean
  /** Product-owned system tags on the conversation, e.g. 'ai_handoff', 'ai_resolved'. */
  system_tags?: string[]
  /** User-authored, workspace-scoped tags with optional colours. */
  tags?: SupportTag[]
  unread_count?: number
  mailbox_name?: string | null
  mailbox_handle?: string | null
  mailbox_icon?: string | null
  country_code?: string | null
  country_name?: string | null
  team_last_seen_at?: string
  contact_last_seen_at?: string
  triage?: SupportConversationTriage | null
  created_at: string
  updated_at: string
}

export interface UnreadStats {
  total: number
  my_inbox: number
  unassigned: number
  ai_active: number
  // Per-view unread + total (workload) counts — the sidebar/drawer badges.
  // Verified against server/internal/model.UnreadStats (support_inbox.go:179).
  inbox: number
  mine: number
  waiting: number
  inbox_total: number
  mine_total: number
  waiting_total: number
  snoozed_total?: number
  ai_active_total: number
}

export interface SupportInboxScope {
  id: string
  name: string
  handle: string
  icon: string
  is_shared: boolean
  is_default: boolean
  unread_count: number
  /** Total (workload) count — the number the sidebar badge shows; unread drives the dot. */
  total_count?: number
  active: boolean
  linked_team_id?: string | null
}

export interface SupportInboxScopeListResponse {
  shared_inbox: SupportInboxScope
  mailboxes: SupportInboxScope[]
}

export interface SupportMailbox {
  archived_forwarding?: {
    inbound_address: string;
    source_address?: string | null;
    since: string;
    count: number;
    last_received_at?: string;
  };
  id: string
  workspace_id: string
  name: string
  handle: string
  icon: string
  description?: string | null
  routing_prompt?: string | null
  triage_eligible: boolean
  linked_team_id?: string | null
  linked_team_name?: string | null
  visibility_mode: 'members_only'
  assignment_mode: 'manual' | 'specific_member' | 'round_robin'
  assignment_member_ids?: string[] | null
  position: number
  active: boolean
  member_count?: number
  unread_count?: number
  created_by_id: string
  created_at: string
  updated_at: string
}

export interface SupportMailboxMember {
  workspace_member_id: string
  user_id?: string | null
  email: string
  display_name: string
  avatar_url?: string | null
  avatar_style?: string | null
  avatar_seed?: string | null
  avatar_background_mode?: string | null
  avatar_background_color?: string | null
  role: string
}

export interface SupportTeammatePresenceStatus {
  user_id: string
  status: 'online' | 'away' | 'offline'
  source: 'auto' | 'manual'
  manual_status?: 'online' | 'away' | 'offline'
  last_seen_at?: string
}

export interface ConversationListMeta {
  unread: UnreadStats
}

export interface ConversationListResponse {
  data: SupportConversation[]
  total: number
  page: number
  per_page: number
  total_pages: number
  meta: ConversationListMeta
}

export interface SupportSearchHighlightRange {
  start: number
  end: number
}

export interface SupportSearchHighlight {
  field: string
  text: string
  ranges: SupportSearchHighlightRange[]
}

export interface SupportConversationSearchResult {
  conversation: SupportConversation
  display_id: number
  matched_fields: string[]
  snippet: string
  highlights: SupportSearchHighlight[]
  score: number
}

export interface SupportConversationSearchMeta {
  sort: 'relevance' | 'newest' | 'oldest' | string
  query: string
  total_capped: boolean
  total_cap: number
}

export interface SupportConversationSearchResponse {
  data: SupportConversationSearchResult[]
  total: number
  page: number
  per_page: number
  total_pages: number
  meta: SupportConversationSearchMeta
}

export interface SupportConversationSearchParams {
  q?: string
  sort?: 'relevance' | 'newest' | 'oldest'
  assigned_to?: string
  mailbox_ids?: string
  tag_ids?: string
  customer_email?: string
  created_from?: string
  created_to?: string
  statuses?: string
  priorities?: string
  title?: string
  ai?: string
  page?: number
  per_page?: number
}

export interface SupportMessagePage {
  data: SupportMessage[]
  has_more: boolean
  next_cursor?: string
}

export interface SupportAttachmentPayload {
  id: string
  file_key: string
  file_name: string
  file_type: string
  file_size: number
  url: string
}

/** Metadata returned while initiating an outbound support attachment upload. */
export interface SupportAttachmentUpload {
  id: string
  workspace_id: string
  conversation_id?: string
  message_id?: string
  file_name: string
  file_size: number
  content_type: string
  storage_key: string
  public_url: string
  is_uploaded: boolean
  uploaded_by_type: 'user' | 'customer'
  uploaded_by_id?: string
  created_at: string
}

export interface SupportAttachmentInitResponse {
  attachment: SupportAttachmentUpload
  upload_url: string
  public_url: string
}

export interface SupportMessage {
  id: string
  workspace_id: string
  conversation_id: string
  sender_type: MessageSenderType
  sender_user_id?: string
  sender_agent_id?: string
  sender_display_name?: string
  sender_avatar_url?: string
  content: string
  /** "reply" | "csat_survey" | "system" — server/internal/model/support_inbox.go:293. */
  message_type?: string
  /**
   * For system messages (`message_type === 'system'`), the specific event —
   * e.g. 'assigned', 'agent_assigned', 'resolved', 'ai_escalated',
   * 'triage_routed', 'tag_added'. Drives humanized narration + badges.
   */
  system_event_type?: string
  is_internal: boolean
  metadata?: string
  via_channel?: 'email' | 'widget' | null
  email_notified_at?: string
  email_read_at?: string
  /** Postmark delivery lifecycle for outbound email replies. */
  email_delivery_status?: 'sent' | 'delivered' | 'opened' | 'bounced' | 'spam_complaint' | string
  /** Inbound email envelope addresses (customer messages received by email). */
  email_from?: string
  email_reply_to?: string
  email_to?: string
  email_cc?: string[]
  email_bcc?: string[]
  email_delivery_error?: string
  cancellable_until?: string
  email_visible_text?: string
  email_quoted_text?: string
  email_has_quoted_content?: boolean
  email_projection_confidence?: 'high' | 'medium' | 'none'
  email_projection_version?: number
  attachments?: SupportAttachmentPayload[]
  /**
   * Sanitized HTML body — only populated for inbound email messages
   * (via_channel === 'email') from the linked support_email_logs row.
   * Backend already marks quoted-reply wrappers with
   * `data-helpin-quote="true"` (server/internal/email/inboundhtml/convert.go)
   * so the frontend can collapse them; see thread/thread-helpers.ts#splitQuotedHtml.
   * Was missing from this type until Task 13 — verified against the web
   * client's canonical type at frontend/src/lib/pm-types/support.ts:554.
   */
  html_body?: string
  /** Markdown-friendly plaintext body — present only for inbound email messages. */
  stripped_text?: string
  created_at: string
  updated_at: string
  /** Client-only optimistic-send flag; never set by the backend. */
  pending?: boolean
}

export interface SupportMessageActionResponse {
  id: string
  markdown?: string
  email_already_sent: boolean
}

export interface SupportMessageInfo {
  id: string
  sent_at: string
  sender: {
    id?: string
    name: string
    type: string
    avatar_url?: string
  }
  from: string
  to_email?: string
  cc_emails?: string[]
  bcc_emails?: string[]
  origin: string
  type: string
  email_delivery_status?: string
  email_delivery_status_label?: string
  delivered?: {
    channel: string
    delivered_at: string
  } | null
  not_delivered_reason?: string | null
  read: boolean
  read_at?: string | null
  edited: boolean
  translated: boolean
  automated: boolean
}

export interface AssignableMember {
  id: string
  user_id?: string
  role: string
  email: string
  display_name: string
  avatar_url?: string
  avatar_style?: string
  avatar_seed?: string
  avatar_background_mode?: string
  avatar_background_color?: string
}

/**
 * Per-view count from GET /support/inbox/views/counts.
 * Verified against server/internal/model/support_inbox_view.go:47-51.
 * `view_id` matches a builtin or custom view's `id` (see SupportInboxView).
 */
export interface SupportInboxViewCount {
  view_id: string
  total_count: number
  unread_count: number
}

/**
 * A builtin or custom inbox view from GET /support/inbox/views (custom) or
 * /support/inbox/views/builtin (builtin). Verified against
 * server/internal/model/support_inbox_view.go:15-25.
 * Builtin views carry `view_key` = "nav:<navFilter>" (e.g. "nav:waiting") or
 * "team:<mailboxId>"; custom views have no `view_key`.
 */
export interface SupportInboxView {
  id: string
  workspace_id: string
  name: string
  filters: unknown
  is_shared: boolean
  view_type: string
  view_key?: string | null
  created_by: string
  created_at: string
  updated_at: string
}
