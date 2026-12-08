import type { SupportConversationSearchResult } from '@/lib/pmTypes';
import { crmContactService, crmDealService } from '@/lib/services/crmService';
import { pmTaskService } from '@/lib/services/pmTaskService';
import type { WorkspaceSearchItem } from '@/lib/services/searchService';
import { supportService } from '@/lib/services/supportService';
import {
  contactSearchParams,
  dealSearchParams,
  supportSearchParams,
  taskSearchParams,
  type SearchFilter,
  type SearchFilterGroup,
} from '@/lib/searchFilters';

export interface FilteredSearchPage {
  items: WorkspaceSearchItem[];
  total: number;
}

/** Same title fallback as the workspace search endpoint uses for conversations. */
export function conversationSearchItem(result: SupportConversationSearchResult): WorkspaceSearchItem {
  const { conversation } = result;
  return {
    entity_type: 'support_conversation',
    id: conversation.id,
    key: result.display_id > 0 ? String(result.display_id) : undefined,
    title: conversation.subject?.trim() || conversation.customer_name?.trim() || conversation.customer_email?.trim() || 'Conversation',
    context: result.snippet?.trim() || undefined,
  };
}

/**
 * Filtered results come from each app's own list, which applies the filters, access rules
 * and an exact total. Without words, newest first.
 */
export async function searchFilteredGroup(
  workspaceId: string,
  group: SearchFilterGroup,
  q: string,
  filters: SearchFilter[],
  page: { page: number; perPage: number },
): Promise<FilteredSearchPage> {
  const search = q.trim() || undefined;
  switch (group) {
    case 'support_conversation': {
      const { data, error } = await supportService.searchConversations(workspaceId, {
        q: search,
        ...supportSearchParams(filters),
        sort: search ? undefined : 'newest',
        page: page.page,
        per_page: page.perPage,
      });
      if (error || !data) throw new Error(error ?? 'Search failed');
      return { items: data.data.map(conversationSearchItem), total: data.total };
    }
    case 'task': {
      const { data, error } = await pmTaskService.list(workspaceId, {
        search,
        ...taskSearchParams(filters),
        archived: false,
        page: page.page,
        per_page: page.perPage,
      });
      if (error || !data) throw new Error(error ?? 'Search failed');
      return {
        items: data.data.map((task) => ({ entity_type: 'task', id: task.id, key: task.task_key || undefined, title: task.name })),
        total: data.total,
      };
    }
    case 'crm_deal': {
      const { data, error } = await crmDealService.list(workspaceId, { search, ...dealSearchParams(filters), page: page.page, per_page: page.perPage });
      if (error || !data) throw new Error(error ?? 'Search failed');
      return {
        items: data.data.map((deal) => ({
          entity_type: 'crm_deal',
          id: deal.id,
          title: deal.name,
          context: deal.amount != null ? `${deal.amount.toFixed(2)} ${deal.currency}` : undefined,
        })),
        total: data.total,
      };
    }
    case 'crm_contact': {
      const { data, error } = await crmContactService.list(workspaceId, { search, ...contactSearchParams(filters), page: page.page, per_page: page.perPage });
      if (error || !data) throw new Error(error ?? 'Search failed');
      return {
        items: data.data.map((contact) => ({
          entity_type: 'crm_contact',
          id: contact.id,
          title: [contact.first_name, contact.last_name].filter(Boolean).join(' ') || contact.email || 'Contact',
          context: contact.email || undefined,
        })),
        total: data.total,
      };
    }
  }
}
