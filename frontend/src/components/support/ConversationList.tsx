import { useMemo, useCallback, useState, memo, useEffect, useRef, type UIEvent } from 'react';
import { rateLimitMessage, retryTime, useRetryCountdown } from '@helpin-ai/support-core';
import { conversationRetryAt } from '@/lib/supportConversationError';
import { useRequestTypes } from '@/hooks/queries/useCustomFields';
import {
  ArrowDown01Icon,
  CheckmarkCircle02Icon,
  FilterHorizontalIcon,
  Message01Icon,
  PlusSignIcon,
  Search01Icon,
  Settings02Icon,
} from '@/lib/icons';
import { Input } from '@/components/ui/input';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Label } from '@/components/ui/label';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Switch } from '@/components/ui/switch';
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@/components/ui/tooltip';
import { useCreateSupportInboxView, useHasAnySupportConversation, useInfiniteConversations, useInboxScopes, useSupportInboxViews, useSupportTags, useUpdateSupportBuiltinInboxView, useUpdateSupportInboxView } from '@/hooks/queries/useSupport';
import { supportInboxBuiltinViewKey, useSupportInboxStore, type NavFilter } from '@/stores/supportInboxStore';
import { useSupportPresenceStore } from '@/stores/supportPresenceStore';
import { useSupportInboxCelebrationStore } from '@/stores/supportInboxCelebrationStore';
import { inboxClearNames, inboxClearScopeFor } from './inboxCleared/inboxClearedScope';
import { useInboxClearedDetection } from './inboxCleared/useInboxClearedDetection';
import { ConversationRow } from './ConversationRow';
import { EmptyState } from './EmptyState';
import {
  buildConversationListRequestFilters,
  buildSupportInboxViewFilters,
  defaultAIStatesForNav,
  defaultConversationListFiltersForNav,
  defaultStatesForNav,
  filterChangeCountFromBaseline,
  filterSupportConversations,
  parseSupportInboxViewFilters,
  statesEqual,
  stringArraysEqual,
} from '@/lib/supportInboxFilters';
import type { SupportConversation, SupportInboxScope, SupportInboxView } from '@/lib/pmTypes';
import { cn } from '@/lib/utils';
import { waitingOptions } from './conversationWaiting';
import { SupportViewFilters } from './SupportViewFilters';
import { useSLAPolicies } from '@/hooks/queries/useSupportOperations';
import { SupportInboxPanelHeader } from './SupportInboxPanelHeader';
import { workspaceSidebarSafeInsetClassName } from '@/components/design-system/quiet';
import { ConversationBulkToolbar } from './ConversationBulkToolbar';
import { adjacentConversationId, onSupportShortcut } from '@/lib/supportShortcuts';
import { useConversationSelection } from './useConversationSelection';

function InboxRateLimit({ retryAt, resolved, remaining, onReady }: {
  retryAt: number;
  resolved?: number;
  remaining: number;
  onReady: () => void;
}) {
  const seconds = useRetryCountdown(retryAt, onReady);
  const message = resolved === undefined
    ? rateLimitMessage(seconds)
    : `${resolved.toLocaleString('en-US')} of ${(resolved + remaining).toLocaleString('en-US')} resolved. `
      + `Retry the remaining ${remaining.toLocaleString('en-US')} ${retryTime(seconds)}.`;
  return <p className="border-b border-border/60 px-3 py-2 text-sm tabular-nums" role="timer">{message}</p>;
}

const SkeletonRow = memo(function SkeletonRow() {
  return (
    <div className="flex items-center gap-3 px-3 py-2.5">
      <div className="h-9 w-9 shrink-0 animate-pulse rounded-full bg-muted" />
      <div className="flex-1 space-y-1.5">
        <div className="flex items-center justify-between gap-2">
          <div className="h-3.5 w-28 animate-pulse rounded bg-muted" />
          <div className="h-3 w-10 animate-pulse rounded bg-muted" />
        </div>
        <div className="h-3 w-40 animate-pulse rounded bg-muted" />
      </div>
    </div>
  );
});

function emptyCopyForNavFilter(navFilter: string, searchQuery: string): { title: string; subtitle: string } {
  if (searchQuery.trim()) {
    return {
      title: 'No matching conversations',
      subtitle: 'Try another customer, subject, or email.',
    };
  }
  switch (navFilter) {
    case 'mine':
      return {
        title: 'Nothing for you',
        subtitle: 'Assigned conversations and mentions will appear here.',
      };
    case 'waiting':
      return {
        title: 'No waiting conversations',
        subtitle: 'Conversations you mark as waiting on a customer or your team will appear here.',
      };
    case 'snoozed':
      return {
        title: 'Nothing snoozed',
        subtitle: 'Snoozed conversations wait here until their time comes or the customer replies.',
      };
    case 'resolved':
      return {
        title: 'No resolved conversations',
        subtitle: 'Resolved conversations will appear here.',
      };
    case 'spam':
      return {
        title: 'No spam',
        subtitle: 'Spam conversations will appear here.',
      };
    case 'ai_active':
      return {
        title: 'No active AI conversations',
        subtitle: 'AI-handled conversations will appear here.',
      };
    case 'resolved_by_ai':
      return {
        title: 'No AI resolutions yet',
        subtitle: 'Resolved AI conversations will appear here.',
      };
    case 'inbox':
    default:
      return {
        title: 'Inbox is clear',
        subtitle: 'New conversations needing a teammate will appear here.',
      };
  }
}

function titleForView(navFilter: NavFilter): string {
  switch (navFilter) {
    case 'inbox':
      return 'Inbox';
    case 'mine':
      return 'Mine';
    case 'waiting':
      return 'Waiting';
    case 'snoozed':
      return 'Snoozed';
    case 'resolved':
      return 'Resolved';
    case 'spam':
      return 'Spam';
    case 'ai_active':
      return 'AI Handling';
    case 'resolved_by_ai':
      return 'AI Resolved';
  }
}

export type SupportInboxEmptyState = 'onboarding' | 'inbox-zero' | null;

interface ConversationListProps {
  workspaceId: string;
  userId?: string;
  autoSelectFirst?: boolean;
  onConversationOpen?: (conversationId: string) => void;
  onInboxEmptyStateChange?: (state: SupportInboxEmptyState) => void;
  onWidgetSettingsClick?: () => void;
  onCreateConversationClick?: () => void;
  onSearchClick?: () => void;
  onViewCreated?: (view: SupportInboxView) => void;
  canCreateSharedViews?: boolean;
  canEditConversations?: boolean;
}

export function ConversationList({
  workspaceId,
  userId,
  autoSelectFirst = true,
  onConversationOpen,
  onInboxEmptyStateChange,
  onWidgetSettingsClick,
  onCreateConversationClick,
  onSearchClick,
  onViewCreated,
  canCreateSharedViews = false,
  canEditConversations = false,
}: ConversationListProps) {
  const searchQuery = useSupportInboxStore((s) => s.searchQuery);
  const navFilter = useSupportInboxStore((s) => s.navFilter);
  const activeCustomViewId = useSupportInboxStore((s) => s.activeCustomViewId);
  const customViewDirty = useSupportInboxStore((s) => s.customViewDirty);
  const selectedMailboxId = useSupportInboxStore((s) => s.selectedMailboxId);
  const conversationListFilters = useSupportInboxStore((s) => s.conversationListFilters);
  const setConversationListFilter = useSupportInboxStore((s) => s.setConversationListFilter);
  const setConversationMailboxFilters = useSupportInboxStore((s) => s.setConversationMailboxFilters);
  const markCustomViewClean = useSupportInboxStore((s) => s.markCustomViewClean);
  const applyCustomView = useSupportInboxStore((s) => s.applyCustomView);
  const builtinViewFilters = useSupportInboxStore((s) => s.builtinViewFilters);
  const setBuiltinViewFilter = useSupportInboxStore((s) => s.setBuiltinViewFilter);
  const syncRouteState = useSupportInboxStore((s) => s.syncRouteState);
  const selectConversation = useSupportInboxStore((s) => s.selectConversation);
  const selectedConversationId = useSupportInboxStore((s) => s.selectedConversationId);
  const handoffConversationId = useSupportInboxStore((s) => s.conversationHandoff?.fromConversationId ?? null);
  const [saveViewOpen, setSaveViewOpen] = useState(false);
  const [filterPopoverOpen, setFilterPopoverOpen] = useState(false);
  const [saveViewName, setSaveViewName] = useState('');
  const [saveViewShared, setSaveViewShared] = useState(canCreateSharedViews);
  const wsSend = useSupportPresenceStore((s) => s.wsSend);
  const wsConnected = useSupportPresenceStore((s) => s.wsConnected);
  const createInboxView = useCreateSupportInboxView(workspaceId);
  const { requestTypes } = useRequestTypes(workspaceId);
  const requestTypeNames = useMemo(() => new Map(requestTypes.map((requestType) => [requestType.id, requestType.name])), [requestTypes]);
  const updateInboxView = useUpdateSupportInboxView(workspaceId);
  const updateBuiltinInboxView = useUpdateSupportBuiltinInboxView(workspaceId);
  const { data: inboxScopes } = useInboxScopes(workspaceId);
  const { data: customViews = [] } = useSupportInboxViews(workspaceId, !!activeCustomViewId);
  const { data: supportTags = [] } = useSupportTags(workspaceId);
  const { data: slaPolicies } = useSLAPolicies(workspaceId);

  const handleSelect = useCallback((id: string) => {
    if (onConversationOpen) {
      onConversationOpen(id);
    } else {
      selectConversation(id);
    }
  }, [onConversationOpen, selectConversation]);

  const filters = useMemo(() => buildConversationListRequestFilters({
    navFilter,
    selectedMailboxId,
    searchQuery,
    listFilters: conversationListFilters,
  }), [conversationListFilters, navFilter, searchQuery, selectedMailboxId]);
  const selectionScope = JSON.stringify([workspaceId, userId, activeCustomViewId, navFilter, selectedMailboxId, conversationListFilters, filters]);
  const selection = useConversationSelection(selectionScope);
  const [actionScope, setActionScope] = useState<string | null>(null);
  if (actionScope !== null && actionScope !== selectionScope) setActionScope(null);
  const bulkActionPending = actionScope === selectionScope;
  const selectionActive = selection.items.size > 0 || selection.loading;
  // Each waiting reason has an independent cursor and total. Both groups
  // are reachable even if the first one contains hundreds of conversations.
  const grouped = navFilter === 'waiting';
  const [collapsed, setCollapsed] = useState<Record<string, boolean>>({});
  const primary = useInfiniteConversations(workspaceId,
    grouped ? { ...filters, statuses: 'waiting_on_customer' } : filters);
  const team = useInfiniteConversations(workspaceId, { ...filters, statuses: 'waiting_on_team' }, grouped);
  const { data: response, fetchNextPage } = primary;
  const teamResponse = grouped ? team.data : undefined;
  const isLoading = primary.isLoading || (grouped && team.isLoading);
  const isFetching = primary.isFetching || (grouped && team.isFetching);
  const isFetchingNextPage = primary.isFetchingNextPage || (grouped && team.isFetchingNextPage);
  const hasNextPage = primary.hasNextPage || (grouped && team.hasNextPage);
  const error = primary.error || (grouped && team.error);
  const listRetryAt = Math.max(conversationRetryAt(primary.error) ?? 0, conversationRetryAt(grouped && team.error) ?? 0);
  const retryAt = Math.max(listRetryAt, selection.rateLimit?.retryAt ?? 0);
  function retryLimitedReads() {
    for (const query of grouped ? [primary, team] : [primary]) {
      if (!conversationRetryAt(query.error) || query.isFetching) continue;
      if (query.isFetchNextPageError) void query.fetchNextPage();
      else void query.refetch();
    }
  }
  const conversations = useMemo(() => {
    const rows = response?.pages.flatMap(page => page.data ?? []) ?? [];
    if (!teamResponse) return rows;
    const combined = [...rows, ...teamResponse.pages.flatMap(page => page.data ?? [])];
    return [...new Map(combined.map(row => [row.id, row])).values()];
  }, [response, teamResponse]);

  const filterConversations = useCallback((items: SupportConversation[]) => {
    const hasExplicitStateFilters = !statesEqual(conversationListFilters.states, defaultStatesForNav(navFilter));
    const hasExplicitAIStateFilters = !stringArraysEqual(conversationListFilters.aiStates, defaultAIStatesForNav(navFilter));
    const shouldSkipSidebarViewFilter = navFilter === 'mine' || hasExplicitStateFilters || ((navFilter === 'ai_active' || navFilter === 'resolved_by_ai') && hasExplicitAIStateFilters);
    return filterSupportConversations(items, {
      navFilter,
      mailboxScope: selectedMailboxId === 'all' && conversationListFilters.mailboxIds.length === 0 && navFilter === 'inbox' ? 'shared' : selectedMailboxId,
      mailboxScopes: conversationListFilters.mailboxIds,
      userId,
      searchQuery: '',
      sortOrder: conversationListFilters.sort,
      skipViewFilter: shouldSkipSidebarViewFilter,
      states: conversationListFilters.states,
      aiStates: conversationListFilters.aiStates,
      sla: conversationListFilters.sla,
      priorities: conversationListFilters.priorities,
      requestTypeIds: conversationListFilters.requestTypeIds,
    });
  }, [conversationListFilters.requestTypeIds, conversationListFilters.priorities, conversationListFilters.aiStates, conversationListFilters.mailboxIds, conversationListFilters.sla, conversationListFilters.sort, conversationListFilters.states, navFilter, selectedMailboxId, userId]);
  const matches = useMemo(() => filterConversations(conversations), [conversations, filterConversations]);
  const filteredConversations = useMemo(
    () => grouped ? matches.filter(row => !collapsed[row.status]) : matches,
    [matches, grouped, collapsed],
  );

  // J and K move through the list in its current order. The previous order
  // tells where to continue after the open conversation leaves the list.
  // Remembers where conversations last were, so j/k continue from the place
  // of one that left the list, even after later list updates.
  const lastListIdsRef = useRef<string[]>([]);
  const lastIndexRef = useRef(new Map<string, number>());
  useEffect(() => {
    const ids = filteredConversations.map((conversation) => conversation.id);
    const positions = lastIndexRef.current;
    lastListIdsRef.current.forEach((id, index) => {
      if (!ids.includes(id)) positions.set(id, index);
    });
    ids.forEach((id) => positions.delete(id));
    while (positions.size > 200) positions.delete(positions.keys().next().value as string);
    lastListIdsRef.current = ids;
  }, [filteredConversations]);
  useEffect(() => onSupportShortcut((detail) => {
    if (detail.action !== 'next' && detail.action !== 'previous') return;
    detail.handled = true;
    const ids = filteredConversations.map((conversation) => conversation.id);
    const lastIndex = detail.conversationId ? lastIndexRef.current.get(detail.conversationId) : undefined;
    const id = adjacentConversationId(ids, detail.conversationId, detail.action, lastIndex);
    if (!id) return;
    handleSelect(id);
    requestAnimationFrame(() => {
      document.querySelector(`[data-conversation-id="${CSS.escape(id)}"]`)?.scrollIntoView({ block: 'nearest' });
    });
  }), [filteredConversations, handleSelect]);
  const allLoadedSelected = filteredConversations.length > 0 && filteredConversations.every((conversation) => selection.items.has(conversation.id));
  const totalMatches = (response?.pages[0]?.total ?? 0) + (teamResponse?.pages[0]?.total ?? 0);
  const { loading: selectionLoading, toggle: toggleSelection } = selection;
  const handleToggleSelection = useCallback((id: string) => {
    if (bulkActionPending || selectionLoading) return;
    const conversation = filteredConversations.find((item) => item.id === id);
    if (conversation) toggleSelection(conversation);
  }, [bulkActionPending, filteredConversations, selectionLoading, toggleSelection]);
  const mailboxMoveOptions = useMemo(
    () => [inboxScopes?.shared_inbox, ...(inboxScopes?.mailboxes ?? [])].filter(Boolean) as SupportInboxScope[],
    [inboxScopes]
  );
  const teamInboxFilterOptions = inboxScopes?.mailboxes ?? [];
  const selectedMailboxName = useMemo(() => {
    if (selectedMailboxId === 'all') return null;
    if (selectedMailboxId === inboxScopes?.shared_inbox?.id || selectedMailboxId === 'shared') {
      return inboxScopes?.shared_inbox?.name ?? 'Shared Inbox';
    }
    return inboxScopes?.mailboxes?.find((mailbox) => mailbox.id === selectedMailboxId)?.name ?? null;
  }, [inboxScopes, selectedMailboxId]);
  const viewTitle = titleForView(navFilter);
  const activeCustomViewName = activeCustomViewId
    ? customViews.find((view) => view.id === activeCustomViewId)?.name ?? null
    : null;
  const listTitle = activeCustomViewName ?? (selectedMailboxName
    ? navFilter === 'inbox'
      ? `${selectedMailboxName} inbox`
      : `${selectedMailboxName}: ${viewTitle}`
    : viewTitle);
  const currentViewFilters = useMemo(() => buildSupportInboxViewFilters({
    navFilter,
    selectedMailboxId,
    searchQuery,
    listFilters: conversationListFilters,
  }), [conversationListFilters, navFilter, searchQuery, selectedMailboxId]);
  const currentBuiltinViewKey = activeCustomViewId ? null : supportInboxBuiltinViewKey(navFilter, selectedMailboxId);
  const builtinBaseline = useMemo(() => {
    const savedFilters = currentBuiltinViewKey ? builtinViewFilters[currentBuiltinViewKey] : undefined;
    if (savedFilters) {
      const parsed = parseSupportInboxViewFilters(savedFilters, navFilter);
      return {
        searchQuery: parsed.searchQuery,
        filters: parsed.listFilters,
      };
    }
    return {
      searchQuery: '',
      filters: defaultConversationListFiltersForNav(navFilter),
    };
  }, [builtinViewFilters, currentBuiltinViewKey, navFilter]);
  const defaultBaseline = useMemo(() => ({
    searchQuery: '',
    filters: defaultConversationListFiltersForNav(navFilter),
  }), [navFilter]);
  const builtinFilterChangeCount = activeCustomViewId ? 0 : filterChangeCountFromBaseline({
    searchQuery,
    listFilters: conversationListFilters,
    baselineSearchQuery: builtinBaseline.searchQuery,
    baselineFilters: builtinBaseline.filters,
  });
  const customFilterChangeCount = activeCustomViewId && customViewDirty ? filterChangeCountFromBaseline({
    searchQuery,
    listFilters: conversationListFilters,
    baselineSearchQuery: defaultBaseline.searchQuery,
    baselineFilters: defaultBaseline.filters,
  }) : 0;
  const activeFilterCount = activeCustomViewId ? (customViewDirty ? Math.max(1, customFilterChangeCount) : 0) : builtinFilterChangeCount;
  const canSaveCurrentView = activeCustomViewId ? customViewDirty : builtinFilterChangeCount > 0;
  const canUpdateCurrentView = activeCustomViewId ? customViewDirty : builtinFilterChangeCount > 0;
  // The skeleton covers a view whose list hasn't loaded since switching to it,
  // so an old empty list doesn't flash "empty". A view that empties while
  // open (the viewer resolved the last conversation) shows its empty state
  // straight away, even while the list refetches.
  const listViewKey = JSON.stringify([workspaceId, filters]);
  const [loadedListViewKey, setLoadedListViewKey] = useState<string | null>(null);
  if (!isFetching && !isLoading && loadedListViewKey !== listViewKey) setLoadedListViewKey(listViewKey);
  const isSwitchingEmptyList = loadedListViewKey !== listViewKey && !!isFetching && !isFetchingNextPage && filteredConversations.length === 0;
  const shouldShowListSkeleton = isLoading || isSwitchingEmptyList;
  const shouldShowEmptyState = !shouldShowListSkeleton && matches.length === 0 && !error && !hasNextPage;
  const isDefaultInboxEmpty =
    shouldShowEmptyState &&
    navFilter === 'inbox' &&
    selectedMailboxId === 'all' &&
    !searchQuery.trim();
  // An empty Inbox only means "set up support" when the workspace has no
  // conversations at all; otherwise everything is resolved/waiting (inbox zero).
  const { data: hasAnyConversation } = useHasAnySupportConversation(workspaceId, isDefaultInboxEmpty);
  const inboxEmptyState: SupportInboxEmptyState = !isDefaultInboxEmpty || hasAnyConversation === undefined
    ? null
    : hasAnyConversation ? 'inbox-zero' : 'onboarding';
  const shouldShowOnboardingEmptyState = inboxEmptyState === 'onboarding';

  useEffect(() => {
    onInboxEmptyStateChange?.(inboxEmptyState);
  }, [onInboxEmptyStateChange, inboxEmptyState]);

  // Only a built-in inbox with its default filters counts as cleared; an
  // emptied search or filtered subset does not.
  const isFilteredView = !!activeCustomViewId || builtinFilterChangeCount > 0 || !!searchQuery.trim();
  const clearScope = useMemo(
    () => (isFilteredView ? null : inboxClearScopeFor(navFilter, selectedMailboxId)),
    [isFilteredView, navFilter, selectedMailboxId],
  );
  const clearInboxName = clearScope?.scope === 'shared' ? inboxScopes?.shared_inbox?.name ?? null : selectedMailboxName;
  const clearNames = useMemo(
    () => (clearScope ? inboxClearNames(clearScope, clearInboxName) : { inbox: 'The inbox', inboxInSentence: 'the inbox' }),
    [clearInboxName, clearScope],
  );
  const visibleConversationIds = useMemo(
    () => (filteredConversations.length === 0 && hasNextPage ? ['more-on-server'] : filteredConversations.map((conversation) => conversation.id)),
    [filteredConversations, hasNextPage],
  );
  useInboxClearedDetection({
    workspaceId,
    userId,
    scope: clearScope,
    names: clearNames,
    conversationIds: visibleConversationIds,
    settled: !shouldShowListSkeleton && !error,
  });
  const isCelebratingClear = useSupportInboxCelebrationStore(
    (s) => !!clearScope && s.celebration?.scopeKey === clearScope.scopeKey,
  );

  useEffect(() => {
    if (!autoSelectFirst || selectionActive || selectedConversationId || shouldShowListSkeleton || error || filteredConversations.length === 0) return;
    const firstConversation = filteredConversations[0];
    selectConversation(firstConversation.id);
  }, [autoSelectFirst, error, filteredConversations, selectConversation, selectedConversationId, selectionActive, shouldShowListSkeleton]);

  useEffect(() => {
    if (!wsSend || !wsConnected || filteredConversations.length === 0) return;
    wsSend('support:presence:sync', {
      conversation_ids: filteredConversations.map((conversation) => conversation.id),
    });
  }, [filteredConversations, wsConnected, wsSend]);

  const handleListScroll = useCallback((event: UIEvent<HTMLDivElement>) => {
    if (grouped || !hasNextPage || isFetchingNextPage || listRetryAt) {
      return;
    }
    const target = event.currentTarget;
    const distanceFromBottom = target.scrollHeight - target.scrollTop - target.clientHeight;
    if (distanceFromBottom <= 80) {
      fetchNextPage();
    }
  }, [grouped, fetchNextPage, hasNextPage, isFetchingNextPage, listRetryAt]);

  const handleSaveView = useCallback(() => {
    const name = saveViewName.trim();
    if (!name) return;
    createInboxView.mutate({
      name,
      is_shared: canCreateSharedViews && saveViewShared,
      filters: buildSupportInboxViewFilters({
        navFilter,
        selectedMailboxId,
        searchQuery,
        listFilters: conversationListFilters,
      }),
    }, {
      onSuccess: (view) => {
        setSaveViewOpen(false);
        setSaveViewName('');
        setSaveViewShared(canCreateSharedViews);
        onViewCreated?.(view);
      },
    });
  }, [
    canCreateSharedViews,
    conversationListFilters,
    createInboxView,
    navFilter,
    onViewCreated,
    saveViewName,
    saveViewShared,
    searchQuery,
    selectedMailboxId,
  ]);

  const handleUpdateView = useCallback(() => {
    if (!activeCustomViewId) {
      if (!currentBuiltinViewKey) return;
      updateBuiltinInboxView.mutate({
        view_key: currentBuiltinViewKey,
        filters: currentViewFilters,
      }, {
        onSuccess: (view) => {
          if (view.view_key) {
            setBuiltinViewFilter(view.view_key, view.filters);
          }
        },
      });
      return;
    }
    updateInboxView.mutate({
      id: activeCustomViewId,
      filters: currentViewFilters,
    }, {
      onSuccess: (view) => {
        if (view) {
          applyCustomView(view);
        } else {
          markCustomViewClean();
        }
      },
    });
  }, [
    activeCustomViewId,
    applyCustomView,
    currentBuiltinViewKey,
    currentViewFilters,
    markCustomViewClean,
    setBuiltinViewFilter,
    updateBuiltinInboxView,
    updateInboxView,
  ]);

  const handleResetFilters = useCallback(() => {
    if (activeCustomViewId) {
      const activeView = customViews.find((view) => view.id === activeCustomViewId);
      if (activeView) {
        applyCustomView(activeView);
        return;
      }
    }

    syncRouteState({
      navFilter,
      selectedMailboxId,
      statusFilter: 'all',
      searchQuery: builtinBaseline.searchQuery,
      activeCustomViewId: null,
      conversationListFilters: builtinBaseline.filters,
    });
  }, [
    activeCustomViewId,
    applyCustomView,
    builtinBaseline.filters,
    builtinBaseline.searchQuery,
    customViews,
    navFilter,
    selectedMailboxId,
    syncRouteState,
  ]);

  const renderRow = (conversation: SupportConversation) => (
    <ConversationRow
      key={conversation.id}
      workspaceId={workspaceId}
      conversation={conversation}
      moveOptions={mailboxMoveOptions}
      onSelectConversation={handleSelect}
      isTransitioningOut={handoffConversationId === conversation.id}
      onToggleSelection={handleToggleSelection}
      isBulkSelected={selection.items.has(conversation.id)}
      selectionActive={selectionActive}
      selectionDisabled={bulkActionPending || selection.loading}
      requestTypeName={conversation.request_type_id ? requestTypeNames.get(conversation.request_type_id) : undefined}
    />
  );

  return (
    <div className="flex h-full min-h-0 min-w-0 flex-col bg-muted/30 md:border-r dark:border-sidebar-border dark:bg-background"
      onKeyDownCapture={(event) => {
        // Menus and dialogs handle their own Escape; a tooltip on a toolbar
        // button must not swallow the shortcut for clearing row selection.
        if (event.key !== 'Escape' || !selectionActive || bulkActionPending) return;
        if ((event.target as HTMLElement).closest('[role="menu"], [role="dialog"], [role="alertdialog"], [data-slot="popover-content"]')) return;
        event.preventDefault();
        event.stopPropagation();
        selection.clear();
      }}
    >
      {/* Filter toolbar */}
      <SupportInboxPanelHeader
        className={cn(
          workspaceSidebarSafeInsetClassName,
          'gap-1.5 bg-muted/30 px-2 dark:bg-card',
        )}
      >
        <TooltipProvider>
          {selectionActive ? <ConversationBulkToolbar
            key={selectionScope}
            workspaceId={workspaceId}
            userId={userId}
            conversations={[...selection.items.values()]}
            loadedCount={filteredConversations.length}
            allLoadedSelected={allLoadedSelected}
            hasMore={!!hasNextPage}
            loadingSelection={selection.loading}
            canEdit={canEditConversations}
            moveOptions={mailboxMoveOptions}
            onSelectLoaded={() => selection.selectLoaded(filteredConversations)}
            onClear={selection.clear}
            onBusyChange={(busy) => setActionScope((previous) => busy ? selectionScope : previous === selectionScope ? null : previous)}
            onCompleted={selection.removeCompleted}
          /> : <>
          <div className="min-w-0 flex-1 px-1.5 text-sm font-medium">
            <div className="truncate">{listTitle}</div>
          </div>
          <Tooltip>
            <TooltipTrigger asChild>
              <Button
                variant="ghost"
                size="icon"
                className="h-7 w-7 shrink-0"
                aria-label="New conversation"
                onClick={onCreateConversationClick}
              >
                <PlusSignIcon className="h-3.5 w-3.5" />
              </Button>
            </TooltipTrigger>
            <TooltipContent side="bottom">
              <span className="text-xs">New conversation</span>
            </TooltipContent>
          </Tooltip>
          <Popover
            open={filterPopoverOpen}
            onOpenChange={setFilterPopoverOpen}
          >
            <Tooltip>
              <TooltipTrigger asChild>
                <PopoverTrigger asChild>
                  <Button
                    variant="ghost"
                    size="icon"
                    className={cn('relative h-7 w-7 shrink-0', activeFilterCount > 0 && 'text-primary')}
                    aria-label="Conversation filters"
                  >
                    <FilterHorizontalIcon className="h-3.5 w-3.5" />
                    {activeFilterCount > 0 && (
                      <span className="absolute right-0.5 top-0.5 h-1.5 w-1.5 rounded-full bg-primary" />
                    )}
                  </Button>
                </PopoverTrigger>
              </TooltipTrigger>
              <TooltipContent side="bottom">
                <span className="text-xs">Filter conversations</span>
              </TooltipContent>
            </Tooltip>
            <PopoverContent side="right" align="start" sideOffset={8} className="w-[380px] p-3">
              <div className="mb-3 flex items-center justify-between gap-3">
                <div className="min-w-0 text-sm font-semibold">
                  <span className="block truncate">{`${listTitle} filters`}</span>
                </div>
                {activeFilterCount > 0 && (
                  <Button
                    variant="ghost"
                    size="sm"
                    className="h-7 px-2 text-xs"
                    onClick={handleResetFilters}
                  >
                    Reset
                  </Button>
                )}
              </div>
                <div className="space-y-4">
                  <SupportViewFilters
                    conversationListFilters={conversationListFilters}
                    navFilter={navFilter}
                    selectedMailboxId={selectedMailboxId}
                    setConversationListFilter={setConversationListFilter}
                    setConversationMailboxFilters={setConversationMailboxFilters}
                    supportTags={supportTags}
                    teamInboxFilterOptions={teamInboxFilterOptions}
                    slaEnabled={slaPolicies?.some(policy => policy.enabled) ?? true}
                    requestTypes={requestTypes}
                  />
                  {(canSaveCurrentView || canUpdateCurrentView) && (
                    <div className="space-y-2 border-t pt-3">
                      {canUpdateCurrentView && (
                        <TooltipProvider>
                          <Tooltip>
                            <TooltipTrigger asChild>
                              <Button
                                variant="default"
                                size="sm"
                                className="w-full justify-center"
                                disabled={activeCustomViewId ? updateInboxView.isPending : updateBuiltinInboxView.isPending}
                                onClick={handleUpdateView}
                                title="Updates this view for you only."
                              >
                                Update view
                              </Button>
                            </TooltipTrigger>
                            <TooltipContent side="top">
                              <span className="text-xs">Updates this view for you only.</span>
                            </TooltipContent>
                          </Tooltip>
                        </TooltipProvider>
                      )}
                      <Button
                        variant="outline"
                        size="sm"
                        className="w-full justify-center"
                        onClick={() => {
                          setFilterPopoverOpen(false);
                          setSaveViewShared(canCreateSharedViews);
                          setSaveViewOpen(true);
                        }}
                      >
                        Save as new view
                      </Button>
                    </div>
                  )}
                </div>
              </PopoverContent>
          </Popover>
          <Tooltip>
            <TooltipTrigger asChild>
              <Button
                variant="ghost"
                size="icon"
                className="h-7 w-7 shrink-0"
                aria-label="Search conversations"
                onClick={onSearchClick}
              >
                <Search01Icon className="h-3.5 w-3.5" />
              </Button>
            </TooltipTrigger>
            <TooltipContent side="bottom">
              <span className="text-xs">Search conversations</span>
            </TooltipContent>
          </Tooltip>
          </>}
        </TooltipProvider>
      </SupportInboxPanelHeader>
      {retryAt > 0 && (
        <InboxRateLimit retryAt={retryAt} resolved={selection.rateLimit?.resolved}
          remaining={selection.items.size} onReady={retryLimitedReads} />
      )}
      {selectionActive && hasNextPage && !selection.allMatches && (
        <div className="border-b border-border/60 px-3 py-1.5 text-xs">
          {selection.loading ? <span role="status" className="text-muted-foreground">Selecting conversations… {selection.loadedCount}</span> : (
            <button
              type="button"
              className="text-foreground underline underline-offset-2 disabled:opacity-50"
              disabled={bulkActionPending}
              onClick={() => void selection.selectAllMatches(workspaceId, filters, filterConversations)}
            >
              Select all{totalMatches ? ` ${totalMatches.toLocaleString()}` : ''} matching conversations
            </button>
          )}
        </div>
      )}
      <Dialog open={saveViewOpen} onOpenChange={setSaveViewOpen}>
        <DialogContent aria-describedby={undefined}>
          <DialogHeader>
            <DialogTitle creation>Save new view</DialogTitle>
          </DialogHeader>
          <div className="space-y-4">
            <div className="space-y-2">
              <Label htmlFor="support-view-name">Name</Label>
              <Input
                id="support-view-name"
                autoFocus
                value={saveViewName}
                onChange={(event) => setSaveViewName(event.target.value)}
                onKeyDown={(event) => {
                  if (event.key === 'Enter') {
                    event.preventDefault();
                    handleSaveView();
                  }
                }}
              />
            </div>
            {canCreateSharedViews && (
              <div className="flex items-center justify-between rounded-md border px-3 py-2">
                <Label htmlFor="support-view-shared" className="text-sm font-medium">
                  Shared with workspace
                </Label>
                <Switch
                  id="support-view-shared"
                  checked={saveViewShared}
                  onCheckedChange={setSaveViewShared}
                />
              </div>
            )}
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => setSaveViewOpen(false)}>
              Cancel
            </Button>
            <Button onClick={handleSaveView} disabled={!saveViewName.trim() || createInboxView.isPending}>
              Save
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Keep the scroll offset when activity sorting moves a row to the top.
          Browser scroll anchoring can otherwise follow that row and jump the list. */}
      <div
        className="flex-1 min-h-0 overflow-y-auto pb-16 [overflow-anchor:none]"
        data-support-conversation-scroll
        onScroll={handleListScroll}
      >
        {shouldShowListSkeleton && (
          <div>
            <SkeletonRow />
            <SkeletonRow />
            <SkeletonRow />
            <SkeletonRow />
            <SkeletonRow />
          </div>
        )}
        {error && !conversationRetryAt(error) && (
          <p className="p-4 text-sm text-destructive">{error.message}</p>
        )}
        {shouldShowEmptyState && isCelebratingClear && (
          <EmptyState
            icon={CheckmarkCircle02Icon}
            title={`${clearNames.inbox} is clear`}
            subtitle="New conversations will land here."
          />
        )}
        {shouldShowEmptyState && !isCelebratingClear && (
          <EmptyState
            icon={Message01Icon}
            title={emptyCopyForNavFilter(navFilter, searchQuery).title}
            subtitle={emptyCopyForNavFilter(navFilter, searchQuery).subtitle}
            actions={
              shouldShowOnboardingEmptyState && onWidgetSettingsClick && onCreateConversationClick ? (
                <>
                  <Button size="sm" className="w-full justify-center" onClick={onWidgetSettingsClick}>
                    <Settings02Icon className="h-4 w-4" />
                    Install widget
                  </Button>
                  <Button size="sm" variant="outline" className="w-full justify-center" onClick={onCreateConversationClick}>
                    <PlusSignIcon className="h-4 w-4" />
                    Create test
                  </Button>
                </>
              ) : undefined
            }
            actionsClassName="w-full md:hidden"
          />
        )}
        {grouped ? waitingOptions.map(({ status, label, icon: Icon, color }) => {
          const query = status === 'waiting_on_customer' ? primary : team;
          const rows = matches.filter(row => row.status === status);
          if (!rows.length && !query.hasNextPage) return null;
          return (
            <section key={status} aria-label={label}>
              <button
                type="button" aria-expanded={!collapsed[status]}
                className="sticky top-0 z-20 flex min-h-9 w-full items-center gap-1.5 border-b border-quiet-divider-strong bg-muted px-3 text-left text-xs font-semibold text-quiet-text-secondary hover:bg-quiet-hover focus-visible:outline-2 focus-visible:outline-ring dark:bg-card"
                onClick={() => setCollapsed(previous => ({ ...previous, [status]: !previous[status] }))}
              >
                <ArrowDown01Icon className={cn('size-4 shrink-0 text-quiet-text-tertiary transition-transform', collapsed[status] && '-rotate-90')} />
                <Icon className={cn('size-3.5 shrink-0', color)} aria-hidden="true" />
                {label}
                <span className="font-normal tabular-nums text-quiet-text-tertiary">{query.data?.pages[0]?.total ?? rows.length}</span>
              </button>
              {!collapsed[status] && rows.map(renderRow)}
              {!collapsed[status] && query.hasNextPage && (
                <Button variant="ghost" size="sm" className="w-full text-xs" disabled={query.isFetchingNextPage || !!listRetryAt}
                  onClick={() => void query.fetchNextPage()}>
                  {query.isFetchingNextPage ? 'Loading...' : 'Load more'}
                </Button>
              )}
            </section>
          );
        }) : filteredConversations.map(renderRow)}
        {!grouped && hasNextPage && (
          <div className="flex justify-center px-3 py-3">
            <Button
              variant="ghost"
              size="sm"
              className="text-xs"
              onClick={() => fetchNextPage()}
              disabled={isFetchingNextPage || !!listRetryAt}
            >
              {isFetchingNextPage ? 'Loading...' : 'Load more'}
            </Button>
          </div>
        )}
      </div>
    </div>
  );
}
