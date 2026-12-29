import type { CustomerPortalCompanyRole, ConversationPriority, SupportActionResult, SupportBulkActionResponse, SupportCompanySLA, SupportConversationActions, SupportSLAPolicy, SupportSLAPolicyInput, SupportSLATier, WidgetOriginSettings, WidgetSigningSecretResponse } from '@/lib/pmTypes';
import type { SupportAttachmentPolicy } from '@/lib/supportAttachmentFiles';
import { api } from '../api';
import type { AssignableMember } from '../types';
import type {
  SupportConversation,
  SupportEmailVerification,
  SupportConversationUserState,
  SupportMessage,
  SupportMessagePage,
  SupportSharedItem,
  CreateConversationRequest,
  CreateConversationWithMessageRequest,
  CreateConversationWithMessageResponse,
  CreateMessageRequest,
  CreateTaskFromConversationRequest,
  CreateTaskFromConversationResponse,
  LinkTaskRequest,
  AssignConversationAgentRequest,
  AssignConversationUserRequest,
  UpdateConversationCRMContactRequest,
  UpdateConversationCRMCompanyRequest,
  UpdateConversationCustomerNameRequest,
  UpdateConversationEmailRecipientsRequest,
  AgentRun,
  ConversationStatus,
  SupportInstallationResponse,
  SupportInboxSettings,
  CustomerPortalAccessSummary,
  CustomerPortalCompanyAccess,
  CustomerPortalConversationContext,
  CustomerPortalRole,
  CustomerPortalContactAccess,
  CustomerPortalContactAccessValue,
  SupportRoutingUsageStatus,
  ConversationListResponse,
  UnreadStats,
  VisitorContextResponse,
  SupportTeammatePresenceStatus,
  SupportAIRewriteDraftRequest,
  SupportReplyEmailPreview,
  SupportReplyEmailPreviewRequest,
  SupportReplyTestEmailResult,
  SupportAIRewriteDraftResponse,
  SupportInboxScopeListResponse,
  SupportInboxView,
  SupportInboxViewCount,
  CreateSupportInboxViewRequest,
  UpdateSupportInboxViewRequest,
  UpdateSupportInboxBuiltinViewRequest,
  SupportWorkspaceUnreadCount,
  SupportMailbox,
  CreateSupportMailboxRequest,
  UpdateSupportMailboxRequest,
  SupportMailboxMember,
  SupportEmailRoute,
  SupportInboxAlias,
  CreateSupportEmailRouteRequest,
  SupportEmailSender,
  CreateSupportEmailSenderRequest,
  SetSupportEmailSenderDefaultRequest,
  UpdateSupportEmailSenderRequest,
  SupportEmailSenderDomain,
  CreateSupportEmailSenderDomainRequest,
  SupportTriageRule,
  CreateSupportTriageRuleRequest,
  UpdateSupportTriageRuleRequest,
  SupportConversationTriage,
  SupportMessageActionResponse,
  SupportMessageEmailDetail,
  SupportCannedResponse,
  CreateCannedResponseRequest,
  UpdateCannedResponseRequest,
  SupportMessageInfo,
  UpdateSupportNoteRequest,
  SupportTag,
  SupportConversationSearchParams,
  SupportConversationSearchResponse,
  SendSupportConversationTranscriptResponse,
  RecordSupportInboxClearRequest,
  SupportInboxClearStats,
} from '../pmTypes';

const qs = (workspaceId: string) => `?workspace_id=${encodeURIComponent(workspaceId)}`;

export const supportService = {
  searchConversations: (workspaceId: string, params: SupportConversationSearchParams) => {
    const query = new URLSearchParams({ workspace_id: workspaceId });
    Object.entries(params).forEach(([key, value]) => {
      if (value === undefined || value === null) return;
      const stringValue = String(value).trim();
      if (!stringValue) return;
      query.set(key, stringValue);
    });
    return api.get<SupportConversationSearchResponse>(`/support/inbox/search?${query.toString()}`);
  },
  listConversations: (
    workspaceId: string,
    filters?: {
      status?: string;
      statuses?: string;
      priority?: string;
      filter?: string;
      mailbox_id?: string | null;
      mailbox_ids?: string;
      ai_state?: string;
      ai?: string;
      flow_state?: string;
      search?: string;
      assigned_to?: string;
      sort?: string;
      tag_ids?: string;
      system_tags?: string;
      sla?: string;
      request_type_ids?: string;
      page?: number;
      per_page?: number;
    },
  ) => {
    let path = `/support/inbox/conversations${qs(workspaceId)}`;
    if (filters?.status) path += `&status=${encodeURIComponent(filters.status)}`;
    if (filters?.statuses) path += `&statuses=${encodeURIComponent(filters.statuses)}`;
    if (filters?.priority) path += `&priority=${encodeURIComponent(filters.priority)}`;
    if (filters?.filter) path += `&filter=${encodeURIComponent(filters.filter)}`;
    if (filters?.mailbox_id && filters.mailbox_id !== 'all') path += `&mailbox_id=${encodeURIComponent(filters.mailbox_id)}`;
    if (filters?.mailbox_ids) path += `&mailbox_ids=${encodeURIComponent(filters.mailbox_ids)}`;
    if (filters?.ai_state) path += `&ai_state=${encodeURIComponent(filters.ai_state)}`;
    if (filters?.ai) path += `&ai=${encodeURIComponent(filters.ai)}`;
    if (filters?.flow_state) path += `&flow_state=${encodeURIComponent(filters.flow_state)}`;
    if (filters?.search?.trim()) path += `&search=${encodeURIComponent(filters.search.trim())}`;
    if (filters?.assigned_to) path += `&assigned_to=${encodeURIComponent(filters.assigned_to)}`;
    if (filters?.sort) path += `&sort=${encodeURIComponent(filters.sort)}`;
    if (filters?.tag_ids) path += `&tag_ids=${encodeURIComponent(filters.tag_ids)}`;
    if (filters?.system_tags) path += `&system_tags=${encodeURIComponent(filters.system_tags)}`;
    if (filters?.sla) path += `&sla=${encodeURIComponent(filters.sla)}`;
    if (filters?.request_type_ids) path += `&request_type_ids=${encodeURIComponent(filters.request_type_ids)}`;
    if (filters?.page) path += `&page=${encodeURIComponent(String(filters.page))}`;
    if (filters?.per_page) path += `&per_page=${encodeURIComponent(String(filters.per_page))}`;
    return api.get<ConversationListResponse>(path);
  },
  listInboxScopes: (workspaceId: string) =>
    api.get<SupportInboxScopeListResponse>(`/support/inbox/mailboxes/scopes${qs(workspaceId)}`),
  listInboxViews: (workspaceId: string) =>
    api.get<SupportInboxView[]>(`/support/inbox/views${qs(workspaceId)}`),
  listBuiltinInboxViews: (workspaceId: string) =>
    api.get<SupportInboxView[]>(`/support/inbox/views/builtin${qs(workspaceId)}`),
  listInboxViewCounts: (workspaceId: string) =>
    api.get<SupportInboxViewCount[]>(`/support/inbox/views/counts${qs(workspaceId)}`),
  createInboxView: (workspaceId: string, payload: CreateSupportInboxViewRequest) =>
    api.post<SupportInboxView>(`/support/inbox/views${qs(workspaceId)}`, payload),
  updateInboxView: (workspaceId: string, viewId: string, payload: UpdateSupportInboxViewRequest) =>
    api.put<SupportInboxView>(`/support/inbox/views/${viewId}${qs(workspaceId)}`, payload),
  updateBuiltinInboxView: (workspaceId: string, viewKey: string, payload: UpdateSupportInboxBuiltinViewRequest) =>
    api.put<SupportInboxView>(`/support/inbox/views/builtin/${encodeURIComponent(viewKey)}${qs(workspaceId)}`, payload),
  deleteInboxView: (workspaceId: string, viewId: string) =>
    api.del(`/support/inbox/views/${viewId}${qs(workspaceId)}`),
  listWorkspaceUnread: () =>
    api.get<SupportWorkspaceUnreadCount[]>(`/support/workspace-unread`),
  listMailboxes: (workspaceId: string) =>
    api.get<SupportMailbox[]>(`/support/inbox/mailboxes${qs(workspaceId)}`),
  createMailbox: (workspaceId: string, payload: CreateSupportMailboxRequest) =>
    api.post<SupportMailbox>(`/support/inbox/mailboxes${qs(workspaceId)}`, payload),
  updateMailbox: (workspaceId: string, mailboxId: string, payload: UpdateSupportMailboxRequest) =>
    api.put<SupportMailbox>(`/support/inbox/mailboxes/${mailboxId}${qs(workspaceId)}`, payload),
  archiveMailbox: (workspaceId: string, mailboxId: string) =>
    api.post<SupportMailbox>(`/support/inbox/mailboxes/${mailboxId}/archive${qs(workspaceId)}`, {}),
  reorderMailboxes: (workspaceId: string, mailboxIds: string[]) =>
    api.post(`/support/inbox/mailboxes/reorder${qs(workspaceId)}`, { mailbox_ids: mailboxIds }),
  listMailboxMembers: (workspaceId: string, mailboxId: string) =>
    api.get<SupportMailboxMember[]>(`/support/inbox/mailboxes/${mailboxId}/members${qs(workspaceId)}`),
  listInboxAliases: (workspaceId: string) => api.get<SupportInboxAlias[]>(`/support/inbox/email-aliases${qs(workspaceId)}`),
  createInboxAlias: (workspaceId: string, alias: { email: string; mailbox_id: string | null }) => api.post<SupportInboxAlias>(`/support/inbox/email-aliases${qs(workspaceId)}`, alias),
  updateInboxAlias: (workspaceId: string, id: string, alias: { email: string; mailbox_id: string | null }) => api.put<SupportInboxAlias>(`/support/inbox/email-aliases/${id}${qs(workspaceId)}`, alias),
  deleteInboxAlias: (workspaceId: string, id: string) => api.del(`/support/inbox/email-aliases/${id}${qs(workspaceId)}`),
  listEmailRoutes: (workspaceId: string) =>
    api.get<SupportEmailRoute[]>(`/support/inbox/email-routes${qs(workspaceId)}`),
  createEmailRoute: (workspaceId: string, payload: CreateSupportEmailRouteRequest) =>
    api.post<SupportEmailRoute>(`/support/inbox/email-routes${qs(workspaceId)}`, payload),
  sendEmailRouteTest: (workspaceId: string, routeId: string, sourceAddress: string) =>
    api.post<SupportEmailRoute>(`/support/inbox/email-routes/${routeId}/send-test${qs(workspaceId)}`, {
      source_address: sourceAddress,
    }),
  disableEmailRoute: (workspaceId: string, routeId: string) =>
    api.post(`/support/inbox/email-routes/${routeId}/disable${qs(workspaceId)}`, {}),
  listEmailSenders: (workspaceId: string) =>
    api.get<SupportEmailSender[]>(`/support/inbox/email-senders${qs(workspaceId)}`),
  createEmailSender: (workspaceId: string, payload: CreateSupportEmailSenderRequest) =>
    api.post<SupportEmailSender>(`/support/inbox/email-senders${qs(workspaceId)}`, payload),
  verifyEmailSender: (workspaceId: string, senderId: string) =>
    api.post<SupportEmailSender>(`/support/inbox/email-senders/${senderId}/verify-dns${qs(workspaceId)}`, {}),
  setDefaultEmailSender: (workspaceId: string, senderId: string, payload: SetSupportEmailSenderDefaultRequest) =>
    api.post<SupportEmailSender>(`/support/inbox/email-senders/${senderId}/set-default${qs(workspaceId)}`, payload),
  updateEmailSender: (workspaceId: string, senderId: string, payload: UpdateSupportEmailSenderRequest) =>
    api.put<SupportEmailSender>(`/support/inbox/email-senders/${senderId}${qs(workspaceId)}`, payload),
  disableEmailSender: (workspaceId: string, senderId: string) =>
    api.post(`/support/inbox/email-senders/${senderId}/disable${qs(workspaceId)}`, {}),
  listEmailSenderDomains: (workspaceId: string) =>
    api.get<SupportEmailSenderDomain[]>(`/support/inbox/email-sender-domains${qs(workspaceId)}`),
  createEmailSenderDomain: (workspaceId: string, payload: CreateSupportEmailSenderDomainRequest) =>
    api.post<SupportEmailSenderDomain>(`/support/inbox/email-sender-domains${qs(workspaceId)}`, payload),
  verifyEmailSenderDomain: (workspaceId: string, domainId: string) =>
    api.post<SupportEmailSenderDomain>(`/support/inbox/email-sender-domains/${domainId}/verify${qs(workspaceId)}`, {}),
  activateEmailSenderDomain: (workspaceId: string, domainId: string) =>
    api.post<SupportEmailSenderDomain>(`/support/inbox/email-sender-domains/${domainId}/activate${qs(workspaceId)}`, {}),
  deactivateEmailSenderDomain: (workspaceId: string, domainId: string) =>
    api.post(`/support/inbox/email-sender-domains/${domainId}/deactivate${qs(workspaceId)}`, {}),
  listTriageRules: (workspaceId: string) =>
    api.get<SupportTriageRule[]>(`/support/inbox/triage-rules${qs(workspaceId)}`),
  createTriageRule: (workspaceId: string, payload: CreateSupportTriageRuleRequest) =>
    api.post<SupportTriageRule>(`/support/inbox/triage-rules${qs(workspaceId)}`, payload),
  updateTriageRule: (workspaceId: string, ruleId: string, payload: UpdateSupportTriageRuleRequest) =>
    api.put<SupportTriageRule>(`/support/inbox/triage-rules/${ruleId}${qs(workspaceId)}`, payload),
  deleteTriageRule: (workspaceId: string, ruleId: string) =>
    api.del(`/support/inbox/triage-rules/${ruleId}${qs(workspaceId)}`),
  listCannedResponses: (workspaceId: string) =>
    api.get<SupportCannedResponse[]>(`/support/inbox/canned-responses${qs(workspaceId)}`),
  searchCannedResponses: (workspaceId: string, query: string) =>
    api.get<SupportCannedResponse[]>(`/support/inbox/canned-responses/search${qs(workspaceId)}&q=${encodeURIComponent(query)}`),
  createCannedResponse: (workspaceId: string, payload: CreateCannedResponseRequest) =>
    api.post<SupportCannedResponse>(`/support/inbox/canned-responses${qs(workspaceId)}`, payload),
  updateCannedResponse: (workspaceId: string, responseId: string, payload: UpdateCannedResponseRequest) =>
    api.put<SupportCannedResponse>(`/support/inbox/canned-responses/${responseId}${qs(workspaceId)}`, payload),
  deleteCannedResponse: (workspaceId: string, responseId: string) =>
    api.del(`/support/inbox/canned-responses/${responseId}${qs(workspaceId)}`),
  listTags: (workspaceId: string) =>
    api.get<SupportTag[]>(`/support/inbox/tags${qs(workspaceId)}`),
  createTag: (workspaceId: string, payload: { name: string; color?: string }) =>
    api.post<SupportTag>(`/support/inbox/tags${qs(workspaceId)}`, payload),
  updateTag: (workspaceId: string, tagId: string, payload: { name?: string; color?: string }) =>
    api.put<SupportTag>(`/support/inbox/tags/${tagId}${qs(workspaceId)}`, payload),
  deleteTag: (workspaceId: string, tagId: string) =>
    api.del(`/support/inbox/tags/${tagId}${qs(workspaceId)}`),
  addConversationTag: (workspaceId: string, conversationId: string, tagId: string) =>
    api.post<{ message: string }>(`/support/inbox/conversations/${conversationId}/tags/${tagId}${qs(workspaceId)}`, {}),
  removeConversationTag: (workspaceId: string, conversationId: string, tagId: string) =>
    api.del<{ message: string }>(`/support/inbox/conversations/${conversationId}/tags/${tagId}${qs(workspaceId)}`),
  getConversation: (workspaceId: string, id: string) =>
    api.get<SupportConversation>(`/support/inbox/conversations/${id}${qs(workspaceId)}`),
  listConversationAssignees: (workspaceId: string, conversationId: string) =>
    api.get<AssignableMember[]>(`/support/inbox/conversations/${conversationId}/assignees${qs(workspaceId)}`),
  createConversation: (workspaceId: string, payload: CreateConversationRequest) =>
    api.post<SupportConversation>(`/support/inbox/conversations${qs(workspaceId)}`, payload),
  createConversationWithMessage: (workspaceId: string, payload: CreateConversationWithMessageRequest) =>
    api.post<CreateConversationWithMessageResponse>(`/support/inbox/conversations/create-and-send${qs(workspaceId)}`, payload),
  listConversationMessages: (workspaceId: string, conversationId: string) =>
    api.get<SupportMessage[]>(`/support/inbox/conversations/${conversationId}/messages${qs(workspaceId)}`),
  listConversationMessagePage: (workspaceId: string, conversationId: string, limit: number, cursor?: string) => {
    const cursorQuery = cursor ? `&cursor=${encodeURIComponent(cursor)}` : '';
    return api.get<SupportMessagePage>(
      `/support/inbox/conversations/${conversationId}/message-pages${qs(workspaceId)}&limit=${limit}${cursorQuery}`,
    );
  },
  listConversationSharedItems: (workspaceId: string, conversationId: string) =>
    api.get<SupportSharedItem[]>(`/support/inbox/conversations/${conversationId}/shared-items${qs(workspaceId)}`),
  sendConversationTranscript: (workspaceId: string, conversationId: string, payload: { email?: string }) =>
    api.post<SendSupportConversationTranscriptResponse>(`/support/inbox/conversations/${conversationId}/transcript${qs(workspaceId)}`, payload),
  emailVerification: (workspaceId: string, id: string) =>
    api.get<SupportEmailVerification>(`/support/inbox/conversations/${id}/email-verification${qs(workspaceId)}`),
  requestEmailVerification: (workspaceId: string, id: string, email: string) =>
    api.post<SupportEmailVerification>(`/support/inbox/conversations/${id}/email-verification${qs(workspaceId)}`, { expected_email: email }),
  createConversationMessage: (workspaceId: string, conversationId: string, payload: CreateMessageRequest) =>
    api.post<SupportMessage>(`/support/inbox/conversations/${conversationId}/messages${qs(workspaceId)}`, payload),
  sendConversationReply: async (workspaceId: string, conversationId: string, payload: CreateMessageRequest) => {
    const response = await api.post<SupportMessage>(`/support/inbox/conversations/${conversationId}/translation/sends${qs(workspaceId)}`, payload);
    if (response.isMissingRoute) {
      return api.post<SupportMessage>(`/support/inbox/conversations/${conversationId}/messages${qs(workspaceId)}`, payload);
    }
    return response;
  },
  deleteConversationMessage: (workspaceId: string, conversationId: string, messageId: string, undo = false) => {
    let path = `/support/inbox/conversations/${conversationId}/messages/${messageId}${qs(workspaceId)}`;
    if (undo) path += '&undo=1';
    return api.del<SupportMessageActionResponse>(path);
  },
  updateConversationNote: (workspaceId: string, conversationId: string, messageId: string, payload: UpdateSupportNoteRequest) =>
    api.patch<SupportMessage>(`/support/inbox/conversations/${conversationId}/messages/${messageId}${qs(workspaceId)}`, payload),
  getConversationMessageInfo: (workspaceId: string, conversationId: string, messageId: string) =>
    api.get<SupportMessageInfo>(`/support/inbox/conversations/${conversationId}/messages/${messageId}${qs(workspaceId)}`),
  rewriteNewDraft: (workspaceId: string, payload: SupportAIRewriteDraftRequest) =>
    api.post<SupportAIRewriteDraftResponse>(`/support/inbox/rewrite-draft${qs(workspaceId)}`, payload),
  rewriteConversationDraft: (workspaceId: string, conversationId: string, payload: SupportAIRewriteDraftRequest) =>
    api.post<SupportAIRewriteDraftResponse>(`/support/inbox/conversations/${conversationId}/rewrite-draft${qs(workspaceId)}`, payload),
  previewReplyEmail: (workspaceId: string, conversationId: string, payload: SupportReplyEmailPreviewRequest) =>
    api.post<SupportReplyEmailPreview>(`/support/inbox/conversations/${conversationId}/reply-email/preview${qs(workspaceId)}`, payload),
  sendReplyTestEmail: (workspaceId: string, conversationId: string, payload: SupportReplyEmailPreviewRequest) =>
    api.post<SupportReplyTestEmailResult>(`/support/inbox/conversations/${conversationId}/reply-email/test${qs(workspaceId)}`, payload),
  previewConversationFollowUps: (workspaceId: string) =>
    api.get<{ candidates: number; daily_limit: number; lookback_days: number; sample: Pick<SupportConversation, 'id' | 'display_id' | 'subject'>[] }>(`/support/inbox/installations/follow-up-preview${qs(workspaceId)}`),

  cancelConversationFollowUp: (workspaceId: string, conversationId: string, followUpId: string) =>
    api.post<SupportConversation>(`/support/inbox/conversations/${conversationId}/follow-up/cancel${qs(workspaceId)}`, { follow_up_id: followUpId }),

  updateConversationStatus: (workspaceId: string, conversationId: string, status: ConversationStatus) =>
    api.put<SupportConversation>(`/support/inbox/conversations/${conversationId}/status${qs(workspaceId)}`, { status }),
  updateConversationPriority: (workspaceId: string, conversationId: string, priority: ConversationPriority) =>
    api.put<SupportConversation>(`/support/inbox/conversations/${conversationId}/priority${qs(workspaceId)}`, { priority }),
  snoozeConversation: (workspaceId: string, conversationId: string, until: string) =>
    api.post<SupportConversation>(`/support/inbox/conversations/${conversationId}/snooze${qs(workspaceId)}`, { until }),
  unsnoozeConversation: (workspaceId: string, conversationId: string) =>
    api.del<SupportConversation>(`/support/inbox/conversations/${conversationId}/snooze${qs(workspaceId)}`),
  applyMacro: (workspaceId: string, conversationId: string, macroId: string) =>
    api.post<{ conversation: SupportConversation; result: SupportActionResult }>(
      `/support/inbox/conversations/${conversationId}/macros/${macroId}/apply${qs(workspaceId)}`,
    ),
  bulkConversationActions: (workspaceId: string, conversationIds: string[], actions: SupportConversationActions) =>
    api.post<SupportBulkActionResponse>(`/support/inbox/conversations/bulk${qs(workspaceId)}`, { conversation_ids: conversationIds, actions }),
  listSLAPolicies: (workspaceId: string) =>
    api.get<SupportSLAPolicy[]>(`/support/sla-policies${qs(workspaceId)}`),
  createSLAPolicy: (workspaceId: string, input: SupportSLAPolicyInput) =>
    api.post<SupportSLAPolicy>(`/support/sla-policies${qs(workspaceId)}`, input),
  updateSLAPolicy: (workspaceId: string, policyId: string, input: SupportSLAPolicyInput) =>
    api.put<SupportSLAPolicy>(`/support/sla-policies/${policyId}${qs(workspaceId)}`, input),
  deleteSLAPolicy: (workspaceId: string, policyId: string) =>
    api.del<void>(`/support/sla-policies/${policyId}${qs(workspaceId)}`),
  reorderSLAPolicies: (workspaceId: string, policyIds: string[]) =>
    api.post<SupportSLAPolicy[]>(`/support/sla-policies/reorder${qs(workspaceId)}`, { policy_ids: policyIds }),
  listSLATeammates: (workspaceId: string) =>
    api.get<AssignableMember[]>(`/support/sla-teammates${qs(workspaceId)}`),
  listSLATiers: (workspaceId: string) =>
    api.get<SupportSLATier[]>(`/support/sla-tiers${qs(workspaceId)}`),
  createSLATier: (workspaceId: string, input: { name: string; description: string }) =>
    api.post<SupportSLATier>(`/support/sla-tiers${qs(workspaceId)}`, input),
  updateSLATier: (workspaceId: string, tierId: string, input: { name: string; description: string }) =>
    api.put<SupportSLATier>(`/support/sla-tiers/${tierId}${qs(workspaceId)}`, input),
  deleteSLATier: (workspaceId: string, tierId: string) =>
    api.del<void>(`/support/sla-tiers/${tierId}${qs(workspaceId)}`),
  reorderSLATiers: (workspaceId: string, tierIds: string[]) =>
    api.post<SupportSLATier[]>(`/support/sla-tiers/reorder${qs(workspaceId)}`, { tier_ids: tierIds }),
  setCompanySLATier: (workspaceId: string, companyIds: string[], tierId: string | null) =>
    api.put<{ updated: number }>(`/support/sla-companies/tier${qs(workspaceId)}`, { company_ids: companyIds, tier_id: tierId }),
  companySLA: (workspaceId: string, companyId: string) =>
    api.get<SupportCompanySLA>(`/support/sla-companies/${companyId}${qs(workspaceId)}`),
  customizeCompanySLA: (workspaceId: string, companyId: string) =>
    api.post<SupportSLAPolicy[]>(`/support/sla-companies/${companyId}/custom-sla${qs(workspaceId)}`),
  removeCompanySLA: (workspaceId: string, companyId: string) =>
    api.del<void>(`/support/sla-companies/${companyId}/custom-sla${qs(workspaceId)}`),
  recordInboxClear: (workspaceId: string, payload: RecordSupportInboxClearRequest) =>
    api.post<SupportInboxClearStats>(`/support/inbox-clears${qs(workspaceId)}`, payload),
  linkConversationTask: (workspaceId: string, conversationId: string, payload: LinkTaskRequest) =>
    api.post(`/support/inbox/conversations/${conversationId}/link-task${qs(workspaceId)}`, payload),
  createTaskFromConversation: (
    workspaceId: string,
    conversationId: string,
    payload: CreateTaskFromConversationRequest,
  ) => api.post<CreateTaskFromConversationResponse>(
    `/support/inbox/conversations/${conversationId}/create-task${qs(workspaceId)}`,
    payload,
  ),
  changeConversationAIControl: (workspaceId: string, conversationId: string, payload: { action: 'pause' | 'return'; expected_version: number; confirm_human_request?: boolean }) =>
    api.post<{ updated: boolean }>(`/support/inbox/conversations/${conversationId}/ai-control?workspace_id=${workspaceId}`, payload),

  assignConversationAgent: (workspaceId: string, conversationId: string, payload: AssignConversationAgentRequest) =>
    api.post(`/support/inbox/conversations/${conversationId}/assign-agent${qs(workspaceId)}`, payload),
  assignConversationUser: (workspaceId: string, conversationId: string, payload: AssignConversationUserRequest) =>
    api.post(`/support/inbox/conversations/${conversationId}/assign-user${qs(workspaceId)}`, payload),
  updateConversationCRMContact: (workspaceId: string, conversationId: string, payload: UpdateConversationCRMContactRequest) =>
    api.put<SupportConversation>(`/support/inbox/conversations/${conversationId}/crm-contact${qs(workspaceId)}`, payload),
  updateConversationCRMCompany: (workspaceId: string, conversationId: string, payload: UpdateConversationCRMCompanyRequest) =>
    api.put<SupportConversation>(`/support/inbox/conversations/${conversationId}/crm-company${qs(workspaceId)}`, payload),
  updateConversationCustomerName: (workspaceId: string, conversationId: string, payload: UpdateConversationCustomerNameRequest) =>
    api.put<SupportConversation>(`/support/inbox/conversations/${conversationId}/customer-name${qs(workspaceId)}`, payload),
  updateConversationEmailRecipients: (workspaceId: string, conversationId: string, payload: UpdateConversationEmailRecipientsRequest) =>
    api.put<SupportConversation>(`/support/inbox/conversations/${conversationId}/email-recipients${qs(workspaceId)}`, payload),
  runAgent: (workspaceId: string, conversationId: string) =>
    api.post<AgentRun>(`/support/inbox/conversations/${conversationId}/run-agent${qs(workspaceId)}`, {}),

  // Visitor context
  getVisitorContext: (workspaceId: string, conversationId: string) =>
    api.get<VisitorContextResponse>(`/support/inbox/conversations/${conversationId}/visitor-context${qs(workspaceId)}`),

  // Unread
  getUnreadStats: (workspaceId: string, mailboxId?: string | null) => {
    let path = `/support/inbox/unread-stats${qs(workspaceId)}`;
    if (mailboxId && mailboxId !== 'all') path += `&mailbox_id=${encodeURIComponent(mailboxId)}`;
    return api.get<UnreadStats>(path);
  },
  listTeammatePresence: (workspaceId: string) =>
    api.get<SupportTeammatePresenceStatus[]>(`/support/inbox/teammates/presence${qs(workspaceId)}`),
  updateMyTeammatePresence: (workspaceId: string, manualStatus: 'online' | 'away' | 'offline' | null) =>
    api.put<SupportTeammatePresenceStatus>(`/support/inbox/me/presence${qs(workspaceId)}`, { manual_status: manualStatus }),
  markConversationRead: (workspaceId: string, conversationId: string, throughMessageId?: string) =>
    api.post<SupportConversationUserState>(`/support/inbox/conversations/${conversationId}/read${qs(workspaceId)}`, {
      through_message_id: throughMessageId ?? '',
    }),
  markConversationUnread: (workspaceId: string, conversationId: string) =>
    api.post<SupportConversationUserState>(`/support/inbox/conversations/${conversationId}/unread${qs(workspaceId)}`, {}),
  moveConversation: (workspaceId: string, conversationId: string, mailboxId: string | null) =>
    api.post<SupportConversation>(`/support/inbox/conversations/${conversationId}/move${qs(workspaceId)}`, { mailbox_id: mailboxId }),
  dismissConversationTriage: (workspaceId: string, conversationId: string) =>
    api.post<SupportConversationTriage>(`/support/inbox/conversations/${conversationId}/triage/dismiss${qs(workspaceId)}`, {}),
  updateConversationSubject: (workspaceId: string, conversationId: string, subject: string) =>
    api.put<SupportConversation>(`/support/inbox/conversations/${conversationId}/subject${qs(workspaceId)}`, { subject }),
  deleteConversation: (workspaceId: string, conversationId: string) =>
    api.del(`/support/inbox/conversations/${conversationId}${qs(workspaceId)}`),

  // Installation settings
  getInstallation: (workspaceId: string) =>
    api.get<SupportInstallationResponse>(`/support/inbox/installations${qs(workspaceId)}`),
  getRoutingUsageStatus: (workspaceId: string) =>
    api.get<SupportRoutingUsageStatus>(`/support/inbox/routing-usage${qs(workspaceId)}`),
  updateInstallationSettings: (workspaceId: string, settings: Partial<SupportInboxSettings & WidgetOriginSettings>) =>
    api.patch<SupportInstallationResponse>(`/support/inbox/installations${qs(workspaceId)}`, settings),
  regenerateWidgetKey: (workspaceId: string) =>
    api.post<SupportInstallationResponse>(`/support/inbox/installations/regenerate-key${qs(workspaceId)}`, {}),
  revealWidgetSigningSecret: (workspaceId: string) =>
    api.post<WidgetSigningSecretResponse>(`/support/inbox/installations/reveal-secret${qs(workspaceId)}`, {}),
  rotateWidgetSigningSecret: (workspaceId: string) =>
    api.post<WidgetSigningSecretResponse>(`/support/inbox/installations/rotate-secret${qs(workspaceId)}`, {}),

  getAttachmentPolicy: (workspaceId: string) =>
    api.get<SupportAttachmentPolicy>(`/support/inbox/attachments/policy${qs(workspaceId)}`),

  // Customer portal access (support admins)
  getPortalAccessSummary: (workspaceId: string) =>
    api.get<CustomerPortalAccessSummary>(`/support/inbox/portal/access${qs(workspaceId)}`),
  getContactPortalAccess: (workspaceId: string, contactId: string) =>
    api.get<CustomerPortalContactAccess>(`/support/inbox/portal/contacts/${encodeURIComponent(contactId)}/access${qs(workspaceId)}`),
  setContactPortalAccess: (workspaceId: string, contactId: string, portalAccess: CustomerPortalContactAccessValue | null) =>
    api.put<CustomerPortalContactAccess>(`/support/inbox/portal/contacts/${encodeURIComponent(contactId)}/access${qs(workspaceId)}`, { portal_access: portalAccess }),
  setContactPortalRole: (workspaceId: string, contactId: string, portalRole: CustomerPortalRole | null) =>
    api.put<CustomerPortalContactAccess>(`/support/inbox/portal/contacts/${encodeURIComponent(contactId)}/role${qs(workspaceId)}`, { portal_role: portalRole }),
  getCompanyPortalAccess: (workspaceId: string, companyId: string) =>
    api.get<CustomerPortalCompanyAccess>(`/support/inbox/portal/companies/${encodeURIComponent(companyId)}${qs(workspaceId)}`),
  setCompanyPortalRole: (workspaceId: string, companyId: string, defaultRole: CustomerPortalRole | null) =>
    api.put<CustomerPortalCompanyAccess>(`/support/inbox/portal/companies/${encodeURIComponent(companyId)}${qs(workspaceId)}`, { default_role: defaultRole }),
  setCompanyMemberRole: (workspaceId: string, companyId: string, contactId: string, role: CustomerPortalCompanyRole | null) =>
    api.put<CustomerPortalCompanyAccess>(`/support/inbox/portal/companies/${encodeURIComponent(companyId)}/members/${encodeURIComponent(contactId)}/role${qs(workspaceId)}`, { role }),
  setCompanyTeamSettings: (workspaceId: string, companyId: string, settings: { admin_invites: boolean; invite_any_domain: boolean }) =>
    api.put<CustomerPortalCompanyAccess>(`/support/inbox/portal/companies/${encodeURIComponent(companyId)}/team-settings${qs(workspaceId)}`, settings),
  addCompanyPortalDomainMembers: (workspaceId: string, companyId: string) =>
    api.post<{ added: number; company: CustomerPortalCompanyAccess }>(`/support/inbox/portal/companies/${encodeURIComponent(companyId)}/members/from-domain${qs(workspaceId)}`, {}),
  setCompanyPortalMember: (workspaceId: string, companyId: string, contactId: string, member: boolean) =>
    api.put<CustomerPortalCompanyAccess>(`/support/inbox/portal/companies/${encodeURIComponent(companyId)}/members/${encodeURIComponent(contactId)}${qs(workspaceId)}`, { member }),
  getConversationPortalContext: (workspaceId: string, conversationId: string) =>
    api.get<CustomerPortalConversationContext>(`/support/inbox/conversations/${encodeURIComponent(conversationId)}/portal-context${qs(workspaceId)}`),
  resendPortalConfirmation: (workspaceId: string, conversationId: string) =>
    api.post<void>(`/support/inbox/conversations/${encodeURIComponent(conversationId)}/portal-confirmation${qs(workspaceId)}`, {}),
  /**
   * @deprecated Use WebSocket `support:typing:start` / `support:typing:stop` messages instead.
   * Kept as HTTP fallback for clients without an active WebSocket connection.
   */
  sendTypingIndicator: (workspaceId: string, conversationId: string, isTyping: boolean, content?: string) =>
    api.post(`/support/inbox/conversations/${conversationId}/typing${qs(workspaceId)}`, { is_typing: isTyping, ...(content && { content }) }),
  /**
   * @deprecated Use WebSocket `support:viewing:start` / `support:viewing:stop` messages instead.
   * Kept as HTTP fallback for clients without an active WebSocket connection.
   */
  sendViewingPresence: (workspaceId: string, conversationId: string, viewing: boolean) =>
    api.post(`/support/inbox/conversations/${conversationId}/viewing${qs(workspaceId)}`, { viewing }),

  getMessageSlackSource: (workspaceId: string, messageId: string) =>
    api.get<{ permalink: string }>(`/support/inbox/messages/${messageId}/slack-source${qs(workspaceId)}`),

  // Email details for an individual message (only when via_channel === 'email').
  getMessageEmailDetail: (workspaceId: string, messageId: string) =>
    api.get<SupportMessageEmailDetail>(`/support/inbox/messages/${messageId}/email${qs(workspaceId)}`),

  // Interactions raised by the conversation's AI chat run (e.g. child-launch
  // approvals a teammate must resolve).
  listAIRunInteractions: (workspaceId: string, conversationId: string) =>
    api.get<{ run_id: string; interactions: import('@/lib/pmTypes').CodingSessionInteraction[] }>(
      `/support/inbox/conversations/${conversationId}/ai-run/interactions${qs(workspaceId)}`,
    ),
  cancelAIRun: (workspaceId: string, conversationId: string, runId: string) =>
    api.post<import('@/lib/pmTypes').AgentRun>(
      `/support/inbox/conversations/${conversationId}/ai-run/${runId}/cancel${qs(workspaceId)}`, {},
    ),
  resolveAIRunInteraction: (
    workspaceId: string,
    conversationId: string,
    interactionId: string,
    payload: { response_payload: Record<string, unknown>; followup_message?: string },
  ) =>
    api.post(
      `/support/inbox/conversations/${conversationId}/ai-run/interactions/${interactionId}/resolve${qs(workspaceId)}`,
      payload,
    ),
};
