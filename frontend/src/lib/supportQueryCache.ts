import type { InfiniteData, QueryClient } from '@tanstack/react-query';
import { compareMessageOrder } from '@helpin-ai/shared';
import type { ConversationListResponse, ConversationStatus, MessageSenderType, SupportConversation } from './pmTypes';
import { queryKeys } from './queryKeys';

export type SupportConversationListCache =
  | ConversationListResponse
  | InfiniteData<ConversationListResponse>;

export function isSupportConversationListQueryKey(
  queryKey: readonly unknown[],
  workspaceId: string,
): boolean {
  const qualifier = queryKey[3];
  return (
    Array.isArray(queryKey) &&
    queryKey[0] === 'support' &&
    queryKey[1] === workspaceId &&
    queryKey[2] === 'conversations' &&
    (queryKey.length === 3 || qualifier === 'infinite' || typeof qualifier !== 'string')
  );
}

function isConversationListResponse(value: unknown): value is ConversationListResponse {
  return !!value && typeof value === 'object' && Array.isArray((value as ConversationListResponse).data);
}

function isInfiniteConversationListResponse(
  value: SupportConversationListCache | undefined,
): value is InfiniteData<ConversationListResponse> {
  return !!value && typeof value === 'object' && Array.isArray((value as InfiniteData<ConversationListResponse>).pages);
}

export function extractConversationListConversations(
  current: SupportConversationListCache | undefined,
): SupportConversation[] {
  if (!current) {
    return [];
  }
  if (isInfiniteConversationListResponse(current)) {
    return current.pages.flatMap((page) => page.data ?? []);
  }
  if (isConversationListResponse(current)) {
    return current.data;
  }
  return [];
}

export function getConversationListUnreadCount(
  current: SupportConversationListCache | undefined,
  conversationId: string,
): number {
  return extractConversationListConversations(current).find((conversation) => conversation.id === conversationId)?.unread_count ?? 0;
}

export function getNextConversationIdAfterRemoval(
  conversations: Pick<SupportConversation, 'id'>[],
  conversationId: string,
): string | null {
  // Select from the current cached list before invalidation so row actions can advance without a visible jump.
  const currentIdx = conversations.findIndex((conversation) => conversation.id === conversationId);
  if (currentIdx === -1) {
    return conversations[0]?.id ?? null;
  }
  return conversations[currentIdx + 1]?.id ?? conversations[currentIdx - 1]?.id ?? null;
}

export function updateConversationListUnreadCount(
  current: SupportConversationListCache | undefined,
  conversationId: string,
  unreadCount: number,
): SupportConversationListCache | undefined {
  if (!current) {
    return current;
  }

  if (isInfiniteConversationListResponse(current)) {
    let changed = false;
    const nextPages = current.pages.map((page) => {
      if (!Array.isArray(page.data)) {
        return page;
      }
      const nextData = page.data.map((conversation) => {
        if (conversation.id !== conversationId) {
          return conversation;
        }
        if ((conversation.unread_count ?? 0) === unreadCount) {
          return conversation;
        }
        changed = true;
        return { ...conversation, unread_count: unreadCount };
      });
      return changed ? { ...page, data: nextData } : page;
    });
    return changed ? { ...current, pages: nextPages } : current;
  }

  if (!isConversationListResponse(current)) {
    return current;
  }

  let changed = false;
  const nextData = current.data.map((conversation) => {
    if (conversation.id !== conversationId) {
      return conversation;
    }
    if ((conversation.unread_count ?? 0) === unreadCount) {
      return conversation;
    }
    changed = true;
    return { ...conversation, unread_count: unreadCount };
  });

  return changed ? { ...current, data: nextData } : current;
}

export function updateConversationUnreadCount(
  current: SupportConversation | undefined,
  unreadCount: number,
): SupportConversation | undefined {
  if (!current) {
    return current;
  }
  if ((current.unread_count ?? 0) === unreadCount) {
    return current;
  }
  return { ...current, unread_count: unreadCount };
}

export type SupportPersonalReadPatch = {
  conversationId: string;
  unreadCount: number;
  version: number;
};

function patchConversationPersonalRead(
  conversation: SupportConversation,
  patch: SupportPersonalReadPatch,
): SupportConversation {
  if (conversation.id !== patch.conversationId) return conversation;
  if ((conversation.personal_state_version ?? 0) >= patch.version) return conversation;
  return {
    ...conversation,
    unread_count: Math.max(0, patch.unreadCount),
    personal_state_version: patch.version,
  };
}

export function patchConversationPersonalReadInCache(
  current: SupportConversationListCache | undefined,
  patch: SupportPersonalReadPatch,
): SupportConversationListCache | undefined {
  if (!current) return current;
  if (isInfiniteConversationListResponse(current)) {
    return {
      ...current,
      pages: current.pages.map((page) => ({
        ...page,
        data: page.data.map((conversation) => patchConversationPersonalRead(conversation, patch)),
      })),
    };
  }
  if (!isConversationListResponse(current)) return current;
  return {
    ...current,
    data: current.data.map((conversation) => patchConversationPersonalRead(conversation, patch)),
  };
}

export function patchConversationDetailPersonalRead(
  current: SupportConversation | undefined,
  patch: SupportPersonalReadPatch,
): SupportConversation | undefined {
  if (!current) return current;
  return patchConversationPersonalRead(current, patch);
}

type SupportMessageActivityPatch = {
  conversationId: string;
  messageId?: string;
  isAIHandoff?: boolean;
  timestamp: string;
  message?: {
    content?: unknown;
    sender_type?: unknown;
    sender_display_name?: unknown;
    message_type?: unknown;
    system_event_type?: unknown;
    is_internal?: unknown;
  };
};

export type SupportConversationStatusPatch = {
  conversationId: string;
  waitingSince?: string | null;
  oldStatus?: ConversationStatus | string | null;
  status: ConversationStatus;
  flowState?: SupportConversation['flow_state'];
  updatedAt?: string;
  mailboxId?: string | null;
};

function isPublicReply(message: SupportMessageActivityPatch['message']): boolean {
  return typeof message?.sender_type === 'string' &&
    (message.message_type === undefined || message.message_type === 'reply') &&
    !message.system_event_type && !message.is_internal;
}

function conversationAIControlsResponse(conversation: SupportConversation): boolean {
  return !conversation.human_takeover && (
    conversation.flow_state === 'ai_handling' ||
    (!conversation.flow_state && conversation.ai_state === 'pending')
  );
}

function patchConversationForMessageActivity(
  conversation: SupportConversation,
  patch: SupportMessageActivityPatch,
): SupportConversation {
  if (patch.message?.system_event_type === 'teammate_joined' || patch.message?.system_event_type === 'waiting_marked'
    || patch.message?.system_event_type === 'waiting_stopped') return conversation;
  const activityAt = conversation.list_last_activity_at ?? conversation.list_last_message_at ?? conversation.created_at;
  const advancesActivity = Date.parse(patch.timestamp) > Date.parse(activityAt);
  const isListReply = patch.message && !patch.message.system_event_type &&
    (patch.message.message_type === undefined || patch.message.message_type === 'reply') &&
    typeof patch.message.sender_type === 'string' &&
    (!patch.message.is_internal || (typeof patch.message.content === 'string' && patch.message.content.trim() !== ''));
  const advancesMessage = isListReply && isMessagePatchNewer(conversation.list_last_message_at, conversation.list_last_message_id, patch);
  const advancesPublicMessage = isPublicReply(patch.message) && isMessagePatchNewer(
    conversation.last_public_message_at === undefined ? conversation.list_last_message_at : conversation.last_public_message_at,
    conversation.last_public_message_id === undefined ? conversation.list_last_message_id : conversation.last_public_message_id,
    patch,
  );
  if (!advancesActivity && !advancesMessage && !advancesPublicMessage) return conversation;

  const next: SupportConversation = {
    ...conversation,
    ...(advancesActivity ? { updated_at: patch.timestamp, list_last_activity_at: patch.timestamp } : {}),
    ...(advancesMessage ? {
      list_last_message_id: patch.messageId ?? conversation.list_last_message_id,
      list_last_message_at: patch.timestamp,
    } : {}),
  };

  if (!advancesPublicMessage) {
    return next;
  }

  const senderType = patch.message?.sender_type as MessageSenderType;
  // The handoff reply can arrive before the conversation ownership refresh.
  const handoff = senderType === 'ai' && patch.isAIHandoff === true && conversation.status === 'open';
  const awaitingReply = senderType === 'customer' || handoff;
  const needsHumanReply = awaitingReply && conversation.status !== 'resolved' && conversation.status !== 'spam'
    && (handoff || !conversationAIControlsResponse(conversation));
  const content = typeof patch.message?.content === 'string' ? patch.message.content : '';
  // Realtime carries the full body, not the server's cleaned snippet. Use the
  // subject until the immediately following list refetch resolves rich content.
  const hasMarkup = /<[a-z!/]|&(?:[a-z]+|#\w+);|!?\[[^\]]*\](?:\(|\[)/i.test(content);
  const preview = hasMarkup ? undefined : content || conversation.last_message;
  const senderDisplayName = typeof patch.message?.sender_display_name === 'string'
    ? patch.message.sender_display_name
    : conversation.last_message_sender_display_name;

  return {
    ...next,
    ...(senderType === 'customer' && (conversation.status === 'waiting_on_customer' || conversation.status === 'waiting_on_team')
      && (!conversation.waiting_since || Date.parse(patch.timestamp) >= Date.parse(conversation.waiting_since))
      ? { status: 'open' as const, waiting_since: null, snoozed_until: null } : {}),
    last_message: advancesMessage ? preview : conversation.last_message,
    last_message_sender_type: senderType,
    last_public_message_id: patch.messageId ?? conversation.last_public_message_id,
    last_public_message_at: patch.timestamp,
    last_public_sender_type: senderType,
    last_message_sender_display_name: senderDisplayName,
    awaiting_reply: awaitingReply,
    customer_awaiting_response: awaitingReply,
    needs_human_reply: needsHumanReply,
    last_customer_message_id: senderType === 'customer' && patch.messageId
      ? patch.messageId
      : conversation.last_customer_message_id,
  };
}

function isMessagePatchNewer(currentAt: string | null | undefined, currentId: string | null | undefined, patch: SupportMessageActivityPatch): boolean {
  if (!currentAt) return true;
  const currentTime = Date.parse(currentAt);
  const patchTime = Date.parse(patch.timestamp);
  if (Number.isFinite(currentTime) && Number.isFinite(patchTime)) {
    return compareMessageOrder(patch.timestamp, patch.messageId ?? '', currentAt, currentId ?? '') > 0;
  } else if (patch.timestamp !== currentAt) {
    return patch.timestamp > currentAt;
  }
  if (!patch.messageId || !currentId) return false;
  return patch.messageId > currentId;
}

function moveConversationInList(
  conversations: SupportConversation[] | undefined,
  patch: SupportMessageActivityPatch,
): { conversations: SupportConversation[] | undefined; changed: boolean } {
  if (!Array.isArray(conversations)) {
    return { conversations, changed: false };
  }
  const index = conversations.findIndex((conversation) => conversation.id === patch.conversationId);
  if (index === -1) {
    return { conversations, changed: false };
  }
  const patched = patchConversationForMessageActivity(conversations[index], patch);
  if (patched === conversations[index]) return { conversations, changed: false };
  const next = conversations.slice();
  next.splice(index, 1);
  next.unshift(patched);
  return { conversations: next, changed: true };
}

export function moveConversationToTopForMessageActivity(
  current: SupportConversationListCache | undefined,
  patch: SupportMessageActivityPatch,
): SupportConversationListCache | undefined {
  if (!current) {
    return current;
  }

  if (isInfiniteConversationListResponse(current)) {
    let found: SupportConversation | null = null;
    const pagesWithoutConversation = current.pages.map((page) => {
      if (!Array.isArray(page.data)) {
        return page;
      }
      const index = page.data.findIndex((conversation) => conversation.id === patch.conversationId);
      if (index === -1) {
        return page;
      }
      const patched = patchConversationForMessageActivity(page.data[index], patch);
      if (patched === page.data[index]) return page;
      found = patched;
      return {
        ...page,
        data: page.data.filter((conversation) => conversation.id !== patch.conversationId),
      };
    });

    if (!found || !pagesWithoutConversation[0] || !Array.isArray(pagesWithoutConversation[0].data)) {
      return current;
    }

    const firstPage = pagesWithoutConversation[0];
    return {
      ...current,
      pages: [
        {
          ...firstPage,
          data: [found, ...firstPage.data],
        },
        ...pagesWithoutConversation.slice(1),
      ],
    };
  }

  if (!isConversationListResponse(current)) {
    return current;
  }

  const result = moveConversationInList(current.data, patch);
  return result.changed ? { ...current, data: result.conversations ?? current.data } : current;
}

function patchConversationForStatus(
  conversation: SupportConversation,
  patch: SupportConversationStatusPatch,
): SupportConversation {
  return {
    ...conversation,
    status: patch.status,
    waiting_since: patch.status === 'waiting_on_customer' || patch.status === 'waiting_on_team'
      ? patch.waitingSince ?? (patch.status === conversation.status ? conversation.waiting_since : null)
      : null,
    flow_state: patch.flowState ?? conversation.flow_state,
    mailbox_id: patch.mailboxId === undefined ? conversation.mailbox_id : patch.mailboxId,
    updated_at: patch.updatedAt ?? conversation.updated_at,
  };
}

function updateConversationInListCache(
  current: SupportConversationListCache | undefined,
  conversationId: string,
  update: (conversation: SupportConversation) => SupportConversation,
): SupportConversationListCache | undefined {
  if (!current) {
    return current;
  }

  if (isInfiniteConversationListResponse(current)) {
    let changed = false;
    const pages = current.pages.map((page) => {
      if (!Array.isArray(page.data)) {
        return page;
      }
      let pageChanged = false;
      const data = page.data.map((conversation) => {
        if (conversation.id !== conversationId) {
          return conversation;
        }
        pageChanged = true;
        changed = true;
        return update(conversation);
      });
      return pageChanged ? { ...page, data } : page;
    });
    return changed ? { ...current, pages } : current;
  }

  if (!isConversationListResponse(current)) {
    return current;
  }

  let changed = false;
  const data = current.data.map((conversation) => {
    if (conversation.id !== conversationId) {
      return conversation;
    }
    changed = true;
    return update(conversation);
  });

  return changed ? { ...current, data } : current;
}

export function patchConversationStatusInCache(
  current: SupportConversationListCache | undefined,
  patch: SupportConversationStatusPatch,
): SupportConversationListCache | undefined {
  return updateConversationInListCache(current, patch.conversationId, (conversation) => patchConversationForStatus(conversation, patch));
}

export function patchConversationDetailStatus(
  current: SupportConversation | undefined,
  patch: SupportConversationStatusPatch,
): SupportConversation | undefined {
  if (!current || current.id !== patch.conversationId) {
    return current;
  }
  return patchConversationForStatus(current, patch);
}

export type SupportConversationFieldsPatch = Partial<Pick<SupportConversation, 'priority' | 'assigned_user_id'>>;

/** The conversation as cached by its detail query, or else by any loaded list. */
export function findCachedConversation(queryClient: QueryClient, workspaceId: string, conversationId: string): SupportConversation | undefined {
  const detail = queryClient.getQueryData<SupportConversation>(queryKeys.support.conversation(workspaceId, conversationId));
  if (detail) return detail;
  for (const [queryKey, data] of queryClient.getQueriesData<SupportConversationListCache>({ queryKey: queryKeys.support.conversations(workspaceId) })) {
    if (!isSupportConversationListQueryKey(queryKey, workspaceId)) continue;
    const found = extractConversationListConversations(data).find((conversation) => conversation.id === conversationId);
    if (found) return found;
  }
  return undefined;
}

/**
 * Shows a teammate's change in the open conversation and every loaded list
 * before the server answers. Callers refetch afterwards for derived fields.
 */
export function patchCachedConversation(queryClient: QueryClient, workspaceId: string, conversationId: string, fields: SupportConversationFieldsPatch): void {
  const update = (conversation: SupportConversation): SupportConversation => ({ ...conversation, ...fields });
  queryClient.setQueriesData<SupportConversationListCache>(
    { predicate: (query) => isSupportConversationListQueryKey(query.queryKey, workspaceId) },
    (current) => updateConversationInListCache(current, conversationId, update),
  );
  queryClient.setQueryData(
    queryKeys.support.conversation(workspaceId, conversationId),
    (current: SupportConversation | undefined) => (current?.id === conversationId ? update(current) : current),
  );
}
