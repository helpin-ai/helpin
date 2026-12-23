import { useDockPins } from './dock/useDockPins';
import type { StarterSuggestion } from './dock/starterSuggestions';
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { toast } from 'sonner';
import { ArrowDown01Icon, ArrowLeft02Icon, ArrowUpRight01Icon, Cancel01Icon, CheckmarkCircle02Icon, CollapseIcon, ExpandIcon, GlobeIcon, LinkSquare01Icon, LockIcon, MoreVerticalIcon, SlackIcon, UserGroupIcon } from '@/lib/icons';
import { AgentAvatar } from '@/components/agents/AgentAvatar';
import { AskAgentAvatar, type AskAgentAvatarState } from '@/components/agents/AskAgentAvatar';
import { deriveAskAgentAvatarState } from '@/components/agents/askAgentPresence';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
	DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { Skeleton } from '@/components/ui/skeleton';
import { useConfirm } from '@/components/ui/confirm-dialog';
import { cn } from '@/lib/utils';
import { useWorkspaceStore } from '@/stores/workspaceStore';
import { useAuthStore } from '@/stores/authStore';
import { useDockStore } from '@/stores/dockStore';
import { dockChatService } from '@/lib/services/dockChatService';
import { dockChatModuleForContext, type DockChat, type DockChatVisibility, type DockContextMessage, type DockEntityReference, type DockRunSummary } from '@/lib/dockTypes';
import type { CommandBarPageContext } from '@/lib/pmTypes';
import { DockTranscriptViewPicker } from './dock/DockTranscriptViewPicker';
import { DockRoster } from './dock/DockRoster';
import { ChatView } from './dock/ChatView';
import { DockRunView } from './dock/DockRunView';
import { useAgentRunStream, type AgentRunStreamFetchers } from './dock/useAgentRunStream';
import { dockChatDisplayTitle, dockRunContext, dockRunTitle, presentDockRun } from './dock/dockPresentation';
import { slackMessageOrigin } from '@/components/support/SlackMessageSource';
import { buildCodingSessionPath } from '@/lib/codingSessionSurface';
import { AnimatedDockChatTitle } from './dock/AnimatedDockChatTitle';
import { usePageContext } from '@/components/command-bar/pageContext';
import { PublicShareMenuActions } from './PublicShareMenuActions';
import { useDockRoster } from './dock/useDockRoster';
import { useSharedChatLink } from './dock/useSharedChatLink';

type AskAgentsEventDetail = {
  query?: string;
  /** Entity references to attach to the composer, e.g. a CRM selection. */
  references?: DockEntityReference[];
  mode?: 'compose' | 'runs';
  intent?: 'new_chat' | 'resume';
  runId?: string;
  chatId?: string;
};
type DockFocusTarget = 'composer' | 'selection' | 'header';

function useDockChatStreamFetchers(selectedChatId: string | null) {
  return useMemo<AgentRunStreamFetchers>(() => ({
    requestKey: `dock-chat:${selectedChatId}`,
    getSnapshot: (ws, _runId, signal) => selectedChatId
      ? dockChatService.getChatRun(ws, selectedChatId, signal)
      : Promise.resolve({ data: null, error: null }),
    listEvents: (ws, _runId, after, signal) => selectedChatId
      ? dockChatService.listChatRunEvents(ws, selectedChatId, after, signal)
      : Promise.resolve({ data: null, error: null }),
  }), [selectedChatId]);
}

/** Persistent workspace presence layer for chats and user-owned agent runs. */
interface AskAgentsDockProps {
  presentation?: 'floating' | 'embedded';
  requiredPageContext?: CommandBarPageContext | null;
  associatedSupportConversationId?: string;
  associatedCoverageGapId?: string;
  contextMessage?: DockContextMessage;
  starterSuggestions?: StarterSuggestion[];
  readOnly?: boolean;
  readOnlyReason?: string;
  showEmbeddedHeader?: boolean;
  onWorkCompleted?: () => void;
  active?: boolean;
  hideCollapsedTrigger?: boolean;
  onClose?: () => void;
  /** Embedded only: text to place in the chat box once, e.g. a request from a support card. */
  initialDraft?: string;
  onInitialDraftConsumed?: () => void;
}

export function AskAgentsDock({
  presentation = 'floating',
  requiredPageContext,
  associatedSupportConversationId,
  associatedCoverageGapId,
  contextMessage,
  starterSuggestions,
  readOnly = false,
  readOnlyReason,
  showEmbeddedHeader = true,
  onWorkCompleted,
  active = true,
  hideCollapsedTrigger = false,
  onClose,
  initialDraft,
  onInitialDraftConsumed,
}: AskAgentsDockProps = {}) {
  const embedded = presentation === 'embedded';
  const associationId = associatedCoverageGapId ?? associatedSupportConversationId;
  const associationField = associatedCoverageGapId ? 'coverage_gap_id' : 'support_conversation_id';
  const workspace = useWorkspaceStore((state) => state.currentWorkspace);
  const currentUserId = useAuthStore((state) => state.user?.id);
  const pageContext = usePageContext();
  const creationModule = dockChatModuleForContext(requiredPageContext ?? pageContext);
  const {
    collapsed,
    setCollapsed,
    tab: globalTab,
    setTab: setGlobalTab,
    activeChatId: globalActiveChatId,
    setActiveChatId: setGlobalActiveChatId,
    activeRunId: globalActiveRunId,
    setActiveRunId: setGlobalActiveRunId,
    chats,
    upsertChat,
    drafts,
    setDraft,
    clearDraft,
    lastAttentionIds,
    setLastAttentionIds,
  } = useDockStore();
  const [embeddedActiveChatId, setEmbeddedActiveChatId] = useState<string | null>(null);
  const tab = embedded ? 'chats' : globalTab;
  const activeChatId = embedded ? embeddedActiveChatId : globalActiveChatId;
  const activeRunId = embedded ? null : globalActiveRunId;
  const setTab = useCallback((next: 'agents' | 'chats') => {
    if (!embedded) setGlobalTab(next);
  }, [embedded, setGlobalTab]);
  const setActiveChatId = useCallback((chatId: string | null) => {
    if (embedded) setEmbeddedActiveChatId(chatId);
    else setGlobalActiveChatId(chatId);
  }, [embedded, setGlobalActiveChatId]);
  const setActiveRunId = useCallback((runId: string | null) => {
    if (!embedded) setGlobalActiveRunId(runId);
  }, [embedded, setGlobalActiveRunId]);
  const workspaceId = workspace?.id;
  // Support hides the global trigger but shows the associated chat status in
  // its reply composer. A restored chat also supplies the minimized avatar.
  const showChatStatus = hideCollapsedTrigger || !!globalActiveChatId;
  const {
    runs: rosterRuns, seenResults, markResultSeen, runsLoading, chatsLoading, runsError, chatsError,
    nextChatCursor, loadingMoreChats, nextRunCursor, loadingMoreRuns,
    refreshRuns, refreshChats, loadMoreRuns, loadMoreChats, updateChatRunStatus, invalidateChats, archiveChat,
  } = useDockRoster(workspaceId, currentUserId, active, active && (embedded || !collapsed), showChatStatus);
  const pins = useDockPins(workspaceId, currentUserId, active && !embedded && !collapsed);
  const runs = useMemo(() => [...rosterRuns, ...pins.runs.filter(pin => !rosterRuns.some(row => row.run.id === pin.run.id))]
    .map(summary => summary.result?.unseen && seenResults.get('run:' + summary.run.id) === summary.result.id
      ? { ...summary, result: { ...summary.result, unseen: false } } : summary), [rosterRuns, pins.runs, seenResults]);
  const pinnedChatIds = useMemo(() => pins.chats.map(chat => chat.id), [pins.chats]);
  const pinnedRunIds = useMemo(() => pins.runs.map(summary => summary.run.id), [pins.runs]);
  const sharedChatLink = useSharedChatLink(workspaceId, !embedded, !chatsLoading);
  const openChatLink = sharedChatLink.open;
  const [hiddenByModal, setHiddenByModal] = useState(false);
  const [showSessions, setShowSessions] = useState(false);
  useEffect(() => {
    if (!showSessions) return;
    const desktop = window.matchMedia?.('(min-width: 720px)');
    const onResize = () => { if (desktop?.matches) setShowSessions(false); };
    desktop?.addEventListener('change', onResize);
    return () => desktop?.removeEventListener('change', onResize);
  }, [showSessions]);
  const [maximized, setMaximized] = useState(false);
  const [chatScrollRequest, setChatScrollRequest] = useState(0);
  const [pendingDraft, setPendingDraft] = useState<string | undefined>();
  const [pendingReferences, setPendingReferences] = useState<DockEntityReference[] | undefined>();
  const [attentionNudge, setAttentionNudge] = useState(false);
  const [chatPresenceOverride, setChatPresenceOverride] = useState<{
    chatId: string;
    state: AskAgentAvatarState;
  } | null>(null);
  const [chatRunOverride, setChatRunOverride] = useState<{
    chatId: string;
    runId: string | null;
    rosterRunId: string | null;
  } | null>(null);
  const [draftIntent, setDraftChat] = useState<boolean | 'if-empty'>(false);
  const [draftIdentity, setDraftIdentity] = useState({ generation: 0, chatId: null as string | null });
  const [associatedChatError, setAssociatedChatError] = useState<{ associationKey: string; message: string } | null>(null);
  const [associatedChatRetry, setAssociatedChatRetry] = useState(0);
  const textareaRef = useRef<HTMLTextAreaElement | null>(null);
  const panelRef = useRef<HTMLDivElement | null>(null);
  const askTriggerRef = useRef<HTMLButtonElement | null>(null);
  const returnFocusRef = useRef<HTMLElement | null>(null);
  const focusTargetRef = useRef<DockFocusTarget>('header');
  const ensuredAssociationRef = useRef<string | null>(null);
  const draftStoreKey = activeChatId
    ? `chat:${activeChatId}`
    : embedded
      ? `${workspaceId}:${associationField}:${associationId ?? 'unknown'}:draft`
      : 'global:draft';
  const associationKey = workspaceId && associationId
    ? `${workspaceId}:${associationField}:${associationId}`
    : null;

  const orderedRuns = useMemo(() => [...runs].sort((left, right) => {
    const leftPresentation = presentDockRun(left.run.status, left.run.pause_reason, left.attention_kind);
    const rightPresentation = presentDockRun(right.run.status, right.run.pause_reason, right.attention_kind);
    const groupOrder = { needs_you: 0, running: 1, recent: 2 } as const;
    const groupDelta = groupOrder[leftPresentation.group] - groupOrder[rightPresentation.group];
    return groupDelta || Date.parse(right.last_activity_at) - Date.parse(left.last_activity_at);
  }), [runs]);
  const standaloneRuns = useMemo(() => orderedRuns.filter(summary => !summary.run.dock_chat_id), [orderedRuns]);
  const attentionRuns = useMemo(() => orderedRuns.filter((summary) => (
    presentDockRun(summary.run.status, summary.run.pause_reason, summary.attention_kind).group === 'needs_you'
  )), [orderedRuns]);
  // The minimized bar is a live-status surface, not run history. Keep only
  // queued/running work and paused runs that require the user's attention;
  // terminal and passively paused runs remain available in the expanded roster.
  const triggerRuns = useMemo(() => orderedRuns.filter((summary) => {
    const presentation = presentDockRun(summary.run.status, summary.run.pause_reason, summary.attention_kind);
    return presentation.group === 'needs_you'
      || summary.run.status === 'queued'
      || summary.run.status === 'running';
  }), [orderedRuns]);
  const activeRun = standaloneRuns.find((summary) => summary.run.id === activeRunId) ?? null;
  // Keep untouched drafts out of the global roster. An empty support-linked
  // row can still be selected from its support conversation, but it should not
  // appear as an "Untitled chat" in the user's general Ask history.
  const visibleChats = useMemo(() => {
    const linked = sharedChatLink.chat;
    const available = linked && linked.id === activeChatId && !chats.some(chat => chat.id === linked.id) ? [...chats, linked] : chats;
    const withPins = [...available, ...pins.chats.filter(pin => !available.some(chat => chat.id === pin.id))];
    return withPins.filter(chat => pinnedChatIds.includes(chat.id) || chat.id === activeChatId || chat.title.trim() !== '' || chat.last_message_at != null || !!chat.active_run_id)
      .map(chat => chat.result?.unseen && seenResults.get('chat:' + chat.id) === chat.result.id
        ? { ...chat, result: { ...chat.result, unseen: false } } : chat);
  }, [activeChatId, chats, sharedChatLink.chat, pins.chats, pinnedChatIds, seenResults]);
  const activeChat = sharedChatLink.pending || sharedChatLink.error ? null : visibleChats.find((chat) => chat.id === activeChatId) ?? null;
  // Resolve the shortcut once. Later history updates must not replace an
  // unsent draft or switch an existing conversation back to draft mode.
  if (draftIntent === 'if-empty' && !chatsLoading && !pins.loading) {
    setDraftChat(visibleChats.length === 0);
  }
  const draftChat = draftIntent === true;
  const chatViewKey = !embedded && (draftChat || (!!activeChat && activeChat.id === draftIdentity.chatId))
    ? `global:draft:${draftIdentity.generation}`
    : draftChat
    ? embedded
      ? `${workspaceId}:${associationField}:${associationId ?? 'unknown'}:draft`
      : 'global:draft'
    : activeChat?.id ?? draftStoreKey;
  const activeChatMatchesAssociation = Boolean(
    activeChat && activeChat[associationField] === associationId,
  );
  const currentAssociatedChatError = associatedChatError?.associationKey === associationKey
    ? associatedChatError.message
    : null;
  const resolvingAssociatedChat = Boolean(
    embedded && active && associationKey && !activeChatMatchesAssociation && !draftChat && !currentAssociatedChatError,
  );
  const selectedChatId = activeChat?.id ?? null;
  const activeChatRunId = chatRunOverride?.chatId === selectedChatId
    && chatRunOverride.rosterRunId === (activeChat?.active_run_id ?? null)
    ? chatRunOverride.runId
    : activeChat?.active_run_id ?? null;
  const chatStreamFetchers = useDockChatStreamFetchers(selectedChatId);
  const chatStreamActive = active && !showSessions && !draftChat && (embedded || !collapsed) && (embedded || !hiddenByModal) && tab === 'chats' && !!activeChatRunId;
  const chatStreamController = useAgentRunStream(
    workspaceId,
    activeChatRunId,
    chatStreamActive,
    5_000,
    chatStreamFetchers,
  );
  const askAgentState = !chatStreamActive
    ? deriveAskAgentAvatarState({ run: { status: activeChat?.active_run_status } })
    : chatPresenceOverride?.chatId === selectedChatId
    ? chatPresenceOverride.state
    : deriveAskAgentAvatarState({
    run: chatStreamController.session,
    stream: chatStreamController.streamState,
  });
  const handleChatPresenceChange = useCallback((state: AskAgentAvatarState | null) => {
    setChatPresenceOverride(state && selectedChatId ? { chatId: selectedChatId, state } : null);
  }, [selectedChatId]);
  const handleChatRunIdChange = useCallback((runId: string | null) => {
    if (selectedChatId) setChatRunOverride({
      chatId: selectedChatId, runId,
      rosterRunId: useDockStore.getState().chats.find((chat) => chat.id === selectedChatId)?.active_run_id ?? null,
    });
  }, [selectedChatId]);

  const renameChat = useCallback(async (chatId: string, title: string) => {
    if (!workspaceId) return false;
    const result = await dockChatService.updateChat(workspaceId, chatId, { title });
    if (result.error || !result.data) {
      toast.error(result.error ?? 'Failed to rename conversation');
      return false;
    }
    invalidateChats();
    upsertChat(result.data);
    return true;
  }, [invalidateChats, upsertChat, workspaceId]);

  const updateChatVisibility = useCallback(async (chatId: string, visibility: DockChatVisibility) => {
    if (!workspaceId) return false;
    const result = await dockChatService.updateChat(workspaceId, chatId, { visibility });
    if (result.error || !result.data) {
      toast.error(result.error ?? 'Failed to update who can see this chat');
      return false;
    }
    invalidateChats();
    upsertChat(result.data);
    return true;
  }, [invalidateChats, upsertChat, workspaceId]);

  useEffect(() => {
    if (runsLoading || (!embedded && pins.loading)) return;
    const current = useDockStore.getState().activeRunId;
    if (current && standaloneRuns.some((summary) => summary.run.id === current)) return;
    setActiveRunId(standaloneRuns[0]?.run.id ?? null);
  }, [standaloneRuns, runsLoading, setActiveRunId, embedded, pins.loading]);

  useEffect(() => {
    if (embedded || chatsLoading || pins.loading || draftChat || sharedChatLink.pending || sharedChatLink.error) return;
    const current = useDockStore.getState().activeChatId;
    if (current && visibleChats.some((chat) => chat.id === current)) return;
    setActiveChatId(visibleChats[0]?.id ?? null);
  }, [chatsLoading, pins.loading, draftChat, embedded, setActiveChatId, visibleChats, sharedChatLink.pending, sharedChatLink.error]);

  useEffect(() => {
    if (!embedded) return;
    ensuredAssociationRef.current = null;
    setEmbeddedActiveChatId(null);
    setDraftChat(false);
    setAssociatedChatError(null);
  }, [associationId, associationField, embedded]);

  useEffect(() => {
    if (!active || !workspaceId || !associationId || chatsLoading) return;
    const associationKey = `${workspaceId}:${associationField}:${associationId}`;
    const associatedChat = chats.find(
      (chat) => chat[associationField] === associationId,
    );
    if (associatedChat) {
      setDraftChat(false);
      setAssociatedChatError(null);
      ensuredAssociationRef.current = associationKey;
      if (activeChatId !== associatedChat.id) {
        setActiveChatId(associatedChat.id);
      }
      setTab('chats');
      return;
    }
    if (ensuredAssociationRef.current === associationKey) return;
    ensuredAssociationRef.current = associationKey;
    setAssociatedChatError(null);
    void (associatedCoverageGapId
      ? dockChatService.findCoverageGapChat(workspaceId, associatedCoverageGapId)
      : dockChatService.findSupportConversationChat(workspaceId, associationId)).then((result) => {
      if (ensuredAssociationRef.current !== associationKey) return;
      if (result.error) {
        ensuredAssociationRef.current = null;
        const message = result.error;
        setAssociatedChatError({ associationKey, message });
        toast.error(message);
        return;
      }
      if (!result.data) {
        setDraftChat(true);
        setEmbeddedActiveChatId(null);
        setAssociatedChatError(null);
        focusTargetRef.current = 'composer';
        return;
      }
      upsertChat(result.data);
      setDraftChat(false);
      setAssociatedChatError(null);
      setActiveChatId(result.data.id);
      setTab('chats');
      focusTargetRef.current = 'composer';
    });
  }, [active, activeChatId, associationId, associationField, associatedCoverageGapId, chats, chatsLoading, setActiveChatId, setTab, associatedChatRetry, upsertChat, workspaceId]);

  const retryAssociatedChat = useCallback(() => {
    if (!associationKey) return;
    ensuredAssociationRef.current = null;
    setAssociatedChatError(null);
    setAssociatedChatRetry((current) => current + 1);
  }, [associationKey]);

  useEffect(() => {
    if (runsLoading) return;
    const nextIds = attentionRuns.map((summary) => summary.run.id);
    const hasNew = nextIds.some((id) => !lastAttentionIds.includes(id));
    if (hasNew && lastAttentionIds.length > 0) {
      const startTimer = window.setTimeout(() => setAttentionNudge(true), 0);
      const endTimer = window.setTimeout(() => setAttentionNudge(false), 350);
      setLastAttentionIds(nextIds);
      return () => {
        window.clearTimeout(startTimer);
        window.clearTimeout(endTimer);
      };
    }
    setLastAttentionIds(nextIds);
  }, [attentionRuns, lastAttentionIds, runsLoading, setLastAttentionIds]);

  const rememberFocusSource = useCallback((source?: HTMLElement | null) => {
    const active = document.activeElement;
    returnFocusRef.current = source ?? (active instanceof HTMLElement ? active : askTriggerRef.current);
  }, []);

  const openDock = useCallback((
    targetTab?: 'agents' | 'chats',
    focusTarget: DockFocusTarget = targetTab === 'chats' ? 'composer' : 'selection',
    source?: HTMLElement | null,
  ) => {
    rememberFocusSource(source);
    setShowSessions(false);
    focusTargetRef.current = focusTarget;
    if (targetTab) setTab(targetTab);
    setCollapsed(false);
  }, [rememberFocusSource, setCollapsed, setTab]);

  const closeDock = useCallback(() => {
    if (embedded) {
      onClose?.();
      return;
    }
    setMaximized(false);
    setCollapsed(true);
    window.setTimeout(() => {
      const target = returnFocusRef.current;
      if (target?.isConnected) target.focus();
      else askTriggerRef.current?.focus();
    }, 0);
  }, [embedded, onClose, setCollapsed]);

  const newChat = useCallback(() => {
    if (embedded) return;
    setShowSessions(false);
    clearDraft('global:draft');
    setDraftIdentity(current => ({ generation: current.generation + 1, chatId: null }));
    setDraftChat(true);
    setActiveChatId(null);
    setTab('chats');
    focusTargetRef.current = 'composer';
    setCollapsed(false);
  }, [clearDraft, embedded, setActiveChatId, setCollapsed, setTab]);

  const createDraftChat = useCallback(async (options?: { executionEnabled?: boolean }) => {
    if (!workspaceId) return null;
    const supportConversationId = embedded ? associatedSupportConversationId : undefined;
    const moduleId = embedded ? 'support' : creationModule;
    const result = embedded && associatedCoverageGapId
      ? await dockChatService.createChat(workspaceId, '', undefined, moduleId, options?.executionEnabled, associatedCoverageGapId)
      : await dockChatService.createChat(workspaceId, '', supportConversationId, moduleId, options?.executionEnabled);
    if (result.error || !result.data) {
      toast.error(result.error ?? 'Failed to create chat');
      return null;
    }
    invalidateChats();
    upsertChat(result.data);
    setDraftIdentity(current => ({ ...current, chatId: result.data!.id }));
    setActiveChatId(result.data.id);
    setTab('chats');
    return result.data;
  }, [associatedSupportConversationId, associatedCoverageGapId, creationModule, embedded, invalidateChats, setActiveChatId, setTab, upsertChat, workspaceId]);

  useLayoutEffect(() => {
    if (collapsed && !embedded) return;
    if (!panelRef.current) return;
    if (showSessions) {
      panelRef.current.querySelector<HTMLElement>('.agent-dock-roster [aria-current="true"], .agent-dock-roster [aria-selected="true"]')?.focus();
      return;
    }
    const target = focusTargetRef.current;
    if (target === 'composer' && textareaRef.current) {
      textareaRef.current.focus();
      return;
    }
    if (target === 'selection') {
      if (panelRef.current.querySelector('.agent-dock-tab:focus')) return;
      const selected = panelRef.current.querySelector<HTMLElement>('[aria-current="true"]');
      if (selected && !window.matchMedia?.('(max-width: 719px)').matches) {
        selected.focus();
        return;
      }
    }
    panelRef.current.querySelector<HTMLElement>('[data-dock-header]')?.focus();
  }, [activeChatId, activeRunId, collapsed, draftChat, embedded, tab, showSessions]);

  useEffect(() => {
    if (embedded || hiddenByModal) return;
    const onKey = (event: KeyboardEvent) => {
      const target = event.target;
      const editable = target instanceof Element
        && target.matches('input, textarea, select, [contenteditable="true"]');
      if (event.key === '/' && !editable && !event.metaKey && !event.ctrlKey && !event.altKey) {
        event.preventDefault();
        openDock('chats', 'composer');
        if (!useDockStore.getState().activeChatId) {
          if (chatsLoading || pins.loading) setDraftChat('if-empty');
          else newChat();
        }
      } else if (event.key.toLowerCase() === 'n' && !collapsed && !editable && !event.metaKey && !event.ctrlKey && !event.altKey) {
        event.preventDefault();
        void newChat();
      } else if (event.key === 'Escape' && !collapsed) {
        event.preventDefault();
        closeDock();
      }
    };
    document.addEventListener('keydown', onKey);
    return () => document.removeEventListener('keydown', onKey);
  }, [closeDock, collapsed, embedded, hiddenByModal, newChat, openDock, chatsLoading, pins.loading]);

  useEffect(() => {
    if (embedded || collapsed || hiddenByModal) return;
    const onKey = (event: KeyboardEvent) => {
      if (event.key !== 'Tab' || !panelRef.current) return;
      const focusable = Array.from(panelRef.current.querySelectorAll<HTMLElement>(
        'button:not([disabled]), a[href], input:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])',
      )).filter((element) => element.offsetParent !== null);
      if (focusable.length === 0) return;
      const first = focusable[0];
      const last = focusable[focusable.length - 1];
      const active = document.activeElement;
      if (!(active instanceof Node) || !panelRef.current.contains(active)) {
        event.preventDefault();
        (event.shiftKey ? last : first).focus();
      } else if (event.shiftKey && active === first) {
        event.preventDefault();
        last.focus();
      } else if (!event.shiftKey && active === last) {
        event.preventDefault();
        first.focus();
      }
    };
    document.addEventListener('keydown', onKey);
    return () => document.removeEventListener('keydown', onKey);
  }, [collapsed, embedded, hiddenByModal]);

  useEffect(() => {
    if (embedded || collapsed) return;
    const previousBodyOverflow = document.body.style.overflow;
    const previousRootOverflow = document.documentElement.style.overflow;
    document.body.style.overflow = 'hidden';
    document.documentElement.style.overflow = 'hidden';
    return () => {
      document.body.style.overflow = previousBodyOverflow;
      document.documentElement.style.overflow = previousRootOverflow;
    };
  }, [collapsed, embedded]);

  useEffect(() => {
    if (embedded) return;
    const onAsk = (event: Event) => {
      const detail = (event as CustomEvent<AskAgentsEventDetail>).detail ?? {};
      const query = detail.query?.trim();
      const references = detail.references?.length ? detail.references : undefined;
      if (detail.intent === 'new_chat') {
        newChat();
        if (query) setPendingDraft(query);
        if (references) setPendingReferences(references);
        return;
      }
      if (detail.runId) {
        setActiveRunId(detail.runId);
        openDock('agents', 'selection');
        return;
      }
      if (detail.chatId) {
        setDraftChat(false);
        openChatLink(detail.chatId);
        setActiveChatId(detail.chatId);
        openDock('chats', 'composer');
      } else {
        openDock(detail.mode === 'runs' ? 'agents' : 'chats', detail.mode === 'runs' ? 'selection' : 'composer');
      }
      if (query) setPendingDraft(query);
      if (references) setPendingReferences(references);
    };
    window.addEventListener('helpin:ask-agents', onAsk);
    return () => window.removeEventListener('helpin:ask-agents', onAsk);
  }, [embedded, newChat, openDock, openChatLink, setActiveChatId, setActiveRunId]);

  useEffect(() => {
    const compute = () => {
      const dialogs = document.querySelectorAll('[role="dialog"][data-state="open"], [role="alertdialog"][data-state="open"]');
      let hidden = false;
      dialogs.forEach((dialog) => {
        const dockOwned = dialog.closest('[data-helpin-dock], [data-helpin-dock-overlay]');
        if (!dockOwned) hidden = true;
      });
      setHiddenByModal(hidden);
    };
    compute();
    const observer = new MutationObserver(compute);
    observer.observe(document.body, { childList: true, subtree: true, attributes: true, attributeFilter: ['data-state'] });
    return () => observer.disconnect();
  }, []);

  // The support widget mounts a shadow host pinned at the top of the stacking
  // order, so on phones its launcher lands on top of the open dock panel. Flag
  // the open dock for the stylesheet, which drops the host below it there.
  useEffect(() => {
    if (embedded || collapsed || hiddenByModal) return;
    document.body.dataset.helpinDockOpen = 'true';
    return () => { delete document.body.dataset.helpinDockOpen; };
  }, [collapsed, embedded, hiddenByModal]);

  if (!workspaceId || typeof document === 'undefined') return null;

  if (embedded) {
    return (
      <div
        ref={panelRef}
        id="support-agent-sidebar"
        data-helpin-dock="true"
        data-helpin-dock-presentation="embedded"
        className="flex h-full min-h-0 w-full flex-col overflow-hidden bg-[#fffefa] dark:bg-[#1a1b23]"
      >
        {showEmbeddedHeader && <DockPaneHeader
          key={`embedded:${activeChat?.id ?? 'empty'}`}
          tab="chats"
          run={null}
          chat={activeChat}
          workspaceSlug={workspace.slug}
          workspaceName={workspace.name}
          currentUserId={currentUserId}
          askAgentState={askAgentState}
          onClose={closeDock}
          closeLabel="Back to details"
          maximized={false}
          onToggleMaximized={() => {}}
          allowMaximize={false}
          onRenameChat={renameChat}
          onArchiveChat={archiveChat}
          onUpdateVisibility={updateChatVisibility}
          chatPlaceholder={resolvingAssociatedChat
            ? { title: 'Opening chat…', subtitle: 'Loading conversation context' }
            : currentAssociatedChatError
              ? { title: 'Conversation chat', subtitle: 'Unable to open' }
              : undefined}
        />}
        {resolvingAssociatedChat ? (
          <DockChatLoadingPane />
        ) : currentAssociatedChatError ? (
          <DockChatErrorPane message={currentAssociatedChatError} onRetry={retryAssociatedChat} />
        ) : activeChat || draftChat ? (
          <ChatView
            // Creating the first chat must preserve the pending send and run state.
            key={associationKey ?? chatViewKey}
            workspaceId={workspaceId}
            chatId={activeChat?.id}
            rosterRunId={activeChat?.active_run_id}
            result={activeChat?.result}
            onResultSeen={markResultSeen}
            active={active}
            onCreateChat={createDraftChat}
            textareaRef={textareaRef}
            initialDraft={initialDraft}
            onDraftConsumed={onInitialDraftConsumed}
            draftValue={drafts[draftStoreKey] ?? ''}
            onDraftChange={(value) => setDraft(draftStoreKey, value)}
            onChatChanged={() => {
              setDraftChat(false);
              void refreshChats(true);
            }}
            onRunStatusChange={updateChatRunStatus}
            streamController={chatStreamController}
            onPresenceChange={handleChatPresenceChange}
            onRunIdChange={handleChatRunIdChange}
            requiredPageContext={requiredPageContext}
            contextMessage={activeChat?.initial_context ?? contextMessage}
            starterSuggestions={starterSuggestions}
            readOnly={readOnly || Boolean(associatedCoverageGapId && activeChat && activeChat.user_id !== currentUserId)}
            readOnlyReason={readOnlyReason ?? (associatedCoverageGapId && activeChat && activeChat.user_id !== currentUserId ? 'This conversation is managed by a teammate. You can review their work here.' : undefined)}
            onWorkCompleted={onWorkCompleted}
            showComposerShortcutHint={requiredPageContext?.entity_type !== 'support_conversation'}
            scrollToLatestRequest={chatScrollRequest}
          />
        ) : (
          <EmptyChatPane onNewChat={() => void newChat()} />
        )}
      </div>
    );
  }

  return createPortal(
    <div
      data-helpin-dock="true"
      inert={hiddenByModal}
      aria-hidden={hiddenByModal || undefined}
      className={cn('agent-dock-root fixed inset-0 z-[60]', hiddenByModal && 'pointer-events-none opacity-0')}
    >
      {!collapsed ? (
        <button type="button" aria-label="Close agent dock" tabIndex={-1} onClick={closeDock} className="agent-dock-scrim absolute inset-0 bg-[rgba(28,27,25,.10)] backdrop-blur-[1.5px] dark:bg-[#0d0e14]/55" />
      ) : null}

      <div className={cn(
        'agent-dock-anchor pointer-events-none absolute inset-0 flex flex-col items-center justify-end motion-safe:transition-[padding] motion-safe:duration-300 motion-safe:ease-[cubic-bezier(0.22,1,0.36,1)]',
        maximized
          ? 'gap-0 p-0'
          : 'gap-2.5 px-3 pb-[calc(22px+env(safe-area-inset-bottom))]',
      )}>
        {!collapsed ? (
          <div
            ref={panelRef}
            id="agent-dock-panel"
            role="dialog"
            aria-modal="true"
            aria-label="Agent runs and chats"
            data-maximized={maximized || undefined}
            data-sessions={showSessions || undefined}
            tabIndex={-1}
            className={cn(
              'agent-dock-panel pointer-events-auto flex origin-bottom overflow-hidden bg-[#fffefa] will-change-[width,height] motion-safe:transition-[width,height,min-height,border-radius,box-shadow] motion-safe:duration-300 motion-safe:ease-[cubic-bezier(0.22,1,0.36,1)] motion-reduce:transition-none dark:bg-[#1a1b23]',
              maximized
                ? 'h-full w-full min-h-0'
                : 'h-[min(800px,calc(100dvh-104px))] w-[min(1120px,92vw)] min-h-0 rounded-[18px] border border-[#e6e3dd] shadow-[0_30px_70px_-26px_rgba(28,27,25,.5)] dark:border-white/[0.10] dark:shadow-[0px_0px_0px_1px_rgba(255,255,255,0.04)_inset,0px_30px_70px_-20px_rgba(0,0,0,0.7)]',
            )}
          >
            <DockRoster
              key={workspaceId}
              workspaceId={workspaceId}
              onBack={showSessions ? () => setShowSessions(false) : undefined}
              onClose={closeDock}
              tab={tab}
              runs={orderedRuns}
              chats={visibleChats}
              selectedRunId={activeRunId}
              selectedChatId={activeChatId}
              pinnedChatIds={pinnedChatIds}
              pinnedRunIds={pinnedRunIds}
              onTogglePin={pins.togglePin}
              pinDisabled={pins.pending || pins.unavailable}
              loadingRuns={runsLoading}
              loadingChats={chatsLoading}
              runsError={runsError}
              chatsError={chatsError}
              onTabChange={(next) => {
                focusTargetRef.current = 'selection';
                setTab(next);
                if (next === 'agents' && !activeRunId) setActiveRunId(standaloneRuns[0]?.run.id ?? null);
                if (next === 'chats') {
                  if (!activeChatId) setActiveChatId(visibleChats[0]?.id ?? null);
                  setChatScrollRequest((request) => request + 1);
                }
              }}
              onSelectRun={(runId) => { setShowSessions(false); focusTargetRef.current = 'selection'; setActiveRunId(runId); setTab('agents'); }}
              onSelectChat={(chatId) => {
                setShowSessions(false);
                if (!visibleChats.some(chat => chat.id === chatId)) openChatLink(chatId);
                focusTargetRef.current = 'selection';
                setDraftChat(false);
                setActiveChatId(chatId);
                setTab('chats');
                setChatScrollRequest((request) => request + 1);
              }}
              onNewChat={() => void newChat()}
              onRenameChat={renameChat}
              onArchiveChat={async (id) => {
                const archived = await archiveChat(id);
                if (archived) pins.removeArchivedChat(id);
                return archived;
              }}
              hasMoreChats={!!nextChatCursor}
              loadingMoreChats={loadingMoreChats}
              onLoadMoreChats={() => void loadMoreChats()}
              hasMoreRuns={!!nextRunCursor}
              loadingMoreRuns={loadingMoreRuns}
              onLoadMoreRuns={() => void loadMoreRuns()}
              onRetryRuns={() => void refreshRuns()}
              onRetryChats={() => void refreshChats()}
            />
            <section className="agent-dock-detail flex min-w-0 flex-1 flex-col bg-[#fffefa] dark:bg-[#1a1b23]">
              <DockPaneHeader
                onShowSessions={() => setShowSessions(true)}
                key={tab === 'agents' ? `agents:${activeRun?.run.id ?? 'empty'}` : `chats:${activeChat?.id ?? 'empty'}`}
                tab={tab}
                run={activeRun}
                chat={activeChat}
                workspaceSlug={workspace.slug}
                workspaceName={workspace.name}
                currentUserId={currentUserId}
                askAgentState={askAgentState}
                maximized={maximized}
                onToggleMaximized={() => setMaximized((value) => !value)}
                onClose={closeDock}
                onRenameChat={renameChat}
                onArchiveChat={async (id) => {
                  const archived = await archiveChat(id);
                  if (archived) pins.removeArchivedChat(id);
                  return archived;
                }}
                onUpdateVisibility={updateChatVisibility}
              />
              {sharedChatLink.pending || (tab === 'chats' && chatsLoading && !activeChat && !draftChat) ? <DockChatLoadingPane /> : sharedChatLink.error ? <DockChatErrorPane message={sharedChatLink.error} onRetry={sharedChatLink.retry} /> : tab === 'agents' ? (
                activeRun ? (
                  <DockRunView
                    key={activeRun.run.id}
                    workspaceId={workspaceId}
                    summary={activeRun}
                    onResultSeen={markResultSeen}
                    active={active && !hiddenByModal && !showSessions}
                    draft={drafts[`run:${activeRun.run.id}`] ?? ''}
                    onDraftChange={(value) => setDraft(`run:${activeRun.run.id}`, value)}
                    onRunChanged={() => void refreshRuns()}
                    onRunContinued={(runId) => {
                      clearDraft(`run:${activeRun.run.id}`);
                      void refreshRuns().then((nextRuns) => {
                        if (nextRuns.some((summary) => summary.run.id === runId)) setActiveRunId(runId);
                      });
                    }}
                  />
                ) : (
                  <EmptyRunPane onNewChat={() => void newChat()} />
                )
              ) : activeChat || draftChat ? (
                <ChatView
                  key={chatViewKey}
                  workspaceId={workspaceId}
                  chatId={activeChat?.id}
                  rosterRunId={activeChat?.active_run_id}
                  result={activeChat?.result}
                  onResultSeen={markResultSeen}
                  active={active && !hiddenByModal && !showSessions}
                  onCreateChat={createDraftChat}
                  scrollToLatestRequest={chatScrollRequest}
                  textareaRef={textareaRef}
                  initialDraft={pendingDraft}
                  onDraftConsumed={() => setPendingDraft(undefined)}
                  initialReferences={pendingReferences}
                  onReferencesConsumed={() => setPendingReferences(undefined)}
                  draftValue={drafts[draftStoreKey] ?? ''}
                  onDraftChange={(value) => setDraft(draftStoreKey, value)}
                  onChatChanged={() => {
                    setDraftChat(false);
                    void refreshChats(true);
                    void refreshRuns();
                  }}
                  onRunStatusChange={updateChatRunStatus}
                  streamController={chatStreamController}
                  onPresenceChange={handleChatPresenceChange}
                  onRunIdChange={handleChatRunIdChange}
                />
              ) : (
                <EmptyChatPane onNewChat={() => void newChat()} />
              )}
            </section>
          </div>
        ) : null}

        {!maximized && !(hideCollapsedTrigger && collapsed) ? <DockTrigger
          askTriggerRef={askTriggerRef}
          open={!collapsed}
          runs={triggerRuns}
          attentionCount={attentionRuns.length}
          nudge={attentionNudge}
          askAgentState={askAgentState}
          onAsk={(source) => openDock('chats', 'composer', source)}
          onRun={(runId, source) => {
            const chatId = orderedRuns.find(summary => summary.run.id === runId)?.run.dock_chat_id;
            if (chatId) {
              setDraftChat(false);
              openChatLink(chatId);
              openDock('chats', 'header', source);
              return;
            }
            setActiveRunId(runId);
            openDock('agents', 'selection', source);
          }}
          onAttention={(source) => {
            const firstAttention = attentionRuns[0] ?? orderedRuns[0];
            if (firstAttention?.run.dock_chat_id) {
              setDraftChat(false);
              openChatLink(firstAttention.run.dock_chat_id);
              openDock('chats', 'header', source);
              return;
            }
            if (firstAttention) setActiveRunId(firstAttention.run.id);
            openDock('agents', 'selection', source);
          }}
          onToggle={(source) => {
            if (collapsed) openDock(tab, tab === 'chats' ? 'composer' : 'selection', source);
            else closeDock();
          }}
        /> : null}
      </div>
      <div className="sr-only" aria-live="polite">{attentionRuns.length > 0 ? `${attentionRuns.length} agent${attentionRuns.length === 1 ? '' : 's'} need your attention` : ''}</div>
    </div>,
    document.body,
  );
}

function DockPaneHeader({
  onShowSessions,
  tab,
  run,
  chat,
  workspaceSlug,
  workspaceName,
  currentUserId,
  askAgentState,
  maximized,
  onToggleMaximized,
  onClose,
  onRenameChat,
  onArchiveChat,
  onUpdateVisibility,
  closeLabel = 'Minimize',
  allowMaximize = true,
  chatPlaceholder,
}: {
  tab: 'agents' | 'chats';
  run: DockRunSummary | null;
  chat: DockChat | null;
  workspaceSlug?: string;
  workspaceName: string;
  currentUserId?: string;
  askAgentState: AskAgentAvatarState;
  maximized: boolean;
  onToggleMaximized: () => void;
  onClose: () => void;
  onRenameChat: (chatId: string, title: string) => Promise<boolean>;
  onArchiveChat: (chatId: string) => Promise<boolean>;
  onUpdateVisibility: (chatId: string, visibility: DockChatVisibility) => Promise<boolean>;
  onShowSessions?: () => void;
  closeLabel?: string;
  allowMaximize?: boolean;
  chatPlaceholder?: { title: string; subtitle: string };
}) {
  const [editingTitle, setEditingTitle] = useState(false);
  const [title, setTitle] = useState(chat?.title ?? '');
  const headerRun = tab === 'agents' ? run : null;
  const slackChat = tab === 'chats' && chat?.slack_thread ? chat : null;
  const threadLink = slackMessageOrigin(slackChat?.slack_permalink) ? slackChat?.slack_permalink : undefined;
  const presentation = headerRun ? presentDockRun(headerRun.run.status, headerRun.run.pause_reason, headerRun.attention_kind) : null;
  const fullPath = headerRun ? buildCodingSessionPath(workspaceSlug, headerRun.run.id) : null;

  const commitTitle = async () => {
    if (!chat) return;
    const nextTitle = title.trim();
    setEditingTitle(false);
    if (!nextTitle || nextTitle === chat.title) return;
    const updated = await onRenameChat(chat.id, nextTitle);
    if (!updated) setTitle(chat.title);
  };

  return (
    <header data-dock-header tabIndex={-1} className={cn('@container/header flex min-h-[51px] items-center gap-2.5 border-b border-[#f1efea] px-3.5 py-2.5 outline-none dark:border-white/[0.08]', slackChat && 'flex-wrap gap-y-0.5')}>
      {onShowSessions && (
        <button type="button" aria-label="Back to sessions" onClick={onShowSessions} className="agent-dock-show-sessions -ms-2 size-10 shrink-0 place-items-center rounded-lg text-muted-foreground hover:bg-muted">
          <ArrowLeft02Icon className="size-5" />
        </button>
      )}
      {run && tab === 'agents' ? (
        <AgentAvatar name={run.agent.name} presetKey={run.agent.preset_key} iconKey={run.agent.icon_key} className="h-[26px] w-[26px] rounded-[8px] border-0 shadow-none" />
      ) : (
        <AskAgentAvatar state={askAgentState} plateStyle="feather" className="h-[34px] w-[34px]" />
      )}
      <span className="min-w-0 flex-1">
        {editingTitle && chat ? (
          <input
            autoFocus
            aria-label="Conversation title"
            value={title}
            onChange={(event) => setTitle(event.target.value)}
            onBlur={() => void commitTitle()}
            onKeyDown={(event) => {
              if (event.key === 'Enter') void commitTitle();
              if (event.key === 'Escape') { setTitle(chat.title); setEditingTitle(false); }
            }}
            maxLength={120}
            className="block w-full rounded-md border border-[#d8d3c9] bg-[#fffefa] px-1.5 py-1 text-[13.5px] font-semibold text-[#1c1b19] outline-none focus:border-[#a5a29b] dark:border-[#3d3f52] dark:bg-[#1f2029] dark:text-[#eceff4]"
          />
        ) : (
          <span className="block truncate text-[13.5px] font-semibold text-[#1c1b19] dark:text-[#eceff4]">
            {tab === 'agents'
              ? (run ? dockRunTitle(run) : 'Agent runs')
              : <AnimatedDockChatTitle title={dockChatDisplayTitle(chat, chatPlaceholder?.title || 'New chat')} />}
          </span>
        )}
        {tab === 'agents' && run ? (
          <span className="block truncate font-mono text-[10.5px] text-[#a5a29b]">{dockRunContext(run)}</span>
        ) : chat ? (
          <DockChatVisibilityControl
            chat={chat}
            workspaceName={workspaceName}
            editable={!chat.slack_thread && chat.user_id === currentUserId}
            onChange={(visibility) => onUpdateVisibility(chat.id, visibility)}
          />
        ) : (
          <span className="block truncate text-[10.5px] text-[#a5a29b]">{chatPlaceholder?.subtitle || 'Only you can see this'}</span>
        )}
        {slackChat && !threadLink && <span className="block text-[11px] text-quiet-text-tertiary">Thread link unavailable</span>}
      </span>
      {presentation ? (
        <span className="shrink-0 rounded-full px-2 py-[3px] text-[11px] font-semibold" style={{ backgroundColor: presentation.chipBackground, color: presentation.chipForeground }}>
          {presentation.tone === 'done' ? 'Completed' : presentation.label}
        </span>
      ) : null}
      <div className={slackChat ? 'agent-dock-slack-toolbar contents' : 'contents'}>
      {threadLink && (
        <a href={threadLink} target="_blank" rel="noopener noreferrer" aria-label="Open Slack thread"
          title="Open Slack thread" className="inline-flex min-h-8 shrink-0 items-center justify-center gap-1 rounded-sm text-xs text-muted-foreground underline-offset-4 hover:text-foreground hover:underline focus-visible:outline-2 focus-visible:outline-ring @max-[370px]/header:size-8">
          <SlackIcon className="size-3.5" aria-hidden="true" />
          <span className="hidden @min-[370px]/header:inline">Open Slack thread</span>
          <ArrowUpRight01Icon className="hidden size-3 @min-[370px]/header:inline" aria-hidden="true" />
        </a>
      )}
      <DockTranscriptViewPicker />
      <div data-dock-actions className="flex items-center gap-0.5">
      {fullPath ? (
        <a href={fullPath} aria-label="Open full agent session" title="Open full session" className="grid h-8 w-8 place-items-center rounded-md text-[#a5a29b] transition hover:bg-[#f4f2ee] hover:text-[#4b4945] dark:text-[#9ca3b0] dark:hover:bg-[#2c2d3a] dark:hover:text-[#eceff4]">
          <LinkSquare01Icon className="h-3.5 w-3.5" />
        </a>
      ) : null}
      {(tab === 'chats' && chat) || (tab === 'agents' && run) ? (
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <button type="button" aria-label={tab === 'agents' ? 'Agent run actions' : 'Conversation actions'} className="agent-dock-header-action grid h-8 w-8 shrink-0 place-items-center rounded-md text-[#a5a29b] transition hover:bg-[#f4f2ee] hover:text-[#4b4945] dark:text-[#9ca3b0] dark:hover:bg-[#2c2d3a] dark:hover:text-[#eceff4]">
              <MoreVerticalIcon className="h-3.5 w-3.5" />
            </button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end" className="z-[70]">
			<PublicShareMenuActions
				workspaceId={(tab === 'agents' ? run?.run.workspace_id : chat?.workspace_id) ?? ''}
				resourceType={tab === 'agents' ? 'agent_run' : 'dock_chat'}
				resourceId={(tab === 'agents' ? run?.run.id : chat?.id) ?? ''}
			/>
			{tab === 'chats' && chat?.user_id === currentUserId ? <>
				<DropdownMenuSeparator />
				<DropdownMenuItem onSelect={() => { setTitle(chat?.title ?? ''); setEditingTitle(true); }}>Rename</DropdownMenuItem>
				<DropdownMenuItem className="text-destructive" onSelect={() => chat && void onArchiveChat(chat.id)}>Archive</DropdownMenuItem>
			</> : null}
          </DropdownMenuContent>
        </DropdownMenu>
      ) : null}
      {allowMaximize ? <Tooltip>
        <TooltipTrigger asChild>
          <button
            type="button"
            onClick={onToggleMaximized}
            aria-label={maximized ? 'Restore agent dock' : 'Maximize agent dock'}
            className="agent-dock-header-action grid h-8 w-8 shrink-0 place-items-center rounded-md text-[#a5a29b] transition hover:bg-[#f4f2ee] hover:text-[#4b4945] dark:text-[#9ca3b0] dark:hover:bg-[#2c2d3a] dark:hover:text-[#eceff4]"
          >
            {maximized
              ? <CollapseIcon className="h-3.5 w-3.5" />
              : <ExpandIcon className="h-3.5 w-3.5" />}
          </button>
        </TooltipTrigger>
        <TooltipContent side="top" className="z-[70]">{maximized ? 'Restore' : 'Maximize'}</TooltipContent>
      </Tooltip> : null}
      <Tooltip>
        <TooltipTrigger asChild>
          <button type="button" onClick={onClose} aria-label={closeLabel} className="agent-dock-header-action grid h-8 w-8 shrink-0 place-items-center rounded-md text-[#a5a29b] transition hover:bg-[#f4f2ee] hover:text-[#4b4945] dark:text-[#9ca3b0] dark:hover:bg-[#2c2d3a] dark:hover:text-[#eceff4]">
            <Cancel01Icon className="h-3.5 w-3.5" />
          </button>
        </TooltipTrigger>
        <TooltipContent side="top" className="z-[70]">{closeLabel}</TooltipContent>
      </Tooltip>
      </div>
      </div>
    </header>
  );
}

const DOCK_CHAT_MODULE_LABELS: Record<NonNullable<DockChat['module_id']>, string> = {
  support: 'Support',
  crm: 'CRM',
  pm: 'Projects',
  docs: 'Docs',
};

function DockChatVisibilityControl({
  chat,
  workspaceName,
  editable,
  onChange,
}: {
  chat: DockChat;
  workspaceName: string;
  editable: boolean;
  onChange: (visibility: DockChatVisibility) => Promise<boolean>;
}) {
  const [saving, setSaving] = useState(false);
  const confirm = useConfirm();
  const visibility = chat.visibility || 'private';
  const moduleLabel = chat.module_id ? DOCK_CHAT_MODULE_LABELS[chat.module_id] : null;
  const label = visibility === 'workspace'
    ? `Visible to everyone at ${workspaceName || 'this workspace'}`
    : visibility === 'module' && moduleLabel
      ? `Visible to teammates in ${moduleLabel}`
      : 'Only you can see this';
  const Icon = visibility === 'workspace' ? GlobeIcon : visibility === 'module' ? UserGroupIcon : LockIcon;

  if (!editable) {
    return (
      <span className="flex min-w-0 items-center gap-1 text-[10.5px] text-[#8a8781]" title={label}>
        <Icon className="h-3 w-3 shrink-0" />
        <span className="truncate">{label}</span>
      </span>
    );
  }

  const selectVisibility = async (next: DockChatVisibility) => {
    if (next === visibility || saving) return;
    if (next === 'private' && visibility !== 'private') {
      const confirmed = await confirm({
        title: 'Make this chat private?',
        description: 'Teammates who can see it now will lose access to the complete chat history.',
        confirmText: 'Make private',
        variant: 'destructive',
      });
      if (!confirmed) return;
    }
    setSaving(true);
    await onChange(next);
    setSaving(false);
  };

  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <button
          type="button"
          disabled={saving}
          className="flex max-w-full items-center gap-1 text-[10.5px] text-[#8a8781] transition hover:text-[#4b4945] disabled:opacity-60 dark:text-[#9ca3b0] dark:hover:text-[#dce0e5]"
          aria-label={`${label}. Change who can see this chat`}
        >
          <Icon className="h-3 w-3 shrink-0" />
          <span className="truncate">{saving ? 'Updating visibility…' : label}</span>
          <ArrowDown01Icon className="h-3 w-3 shrink-0" />
        </button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" className="z-[70] w-[290px] p-1.5">
        <div className="px-2 pb-2 pt-1">
          <p className="text-xs font-semibold">Who can see this chat?</p>
        </div>
        <DockChatVisibilityItem
          icon={<LockIcon className="h-4 w-4" />}
          label="Only me"
          description="Keep this chat personal."
          selected={visibility === 'private'}
          onSelect={() => void selectVisibility('private')}
        />
        {moduleLabel ? (
          <DockChatVisibilityItem
            icon={<UserGroupIcon className="h-4 w-4" />}
            label={`Teammates in ${moduleLabel}`}
            description={`Anyone with access to ${moduleLabel} can open this chat.`}
            selected={visibility === 'module'}
            onSelect={() => void selectVisibility('module')}
          />
        ) : null}
        <DockChatVisibilityItem
          icon={<GlobeIcon className="h-4 w-4" />}
          label={`Everyone at ${workspaceName || 'this workspace'}`}
          description="All workspace members can open this chat."
          selected={visibility === 'workspace'}
          onSelect={() => void selectVisibility('workspace')}
        />
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function DockChatVisibilityItem({
  icon,
  label,
  description,
  selected,
  onSelect,
}: {
  icon: React.ReactNode;
  label: string;
  description: string;
  selected: boolean;
  onSelect: () => void;
}) {
  return (
    <DropdownMenuItem onSelect={onSelect} className="items-start gap-2.5 rounded-lg px-2 py-2">
      <span className="mt-0.5 text-[#8a8781]">{icon}</span>
      <span className="min-w-0 flex-1">
        <span className="block text-xs font-medium">{label}</span>
        <span className="block text-[10px] leading-4 text-[#8a8781]">{description}</span>
      </span>
      {selected ? <CheckmarkCircle02Icon className="mt-0.5 h-4 w-4 shrink-0" /> : null}
    </DropdownMenuItem>
  );
}

function DockTrigger({
  askTriggerRef,
  open,
  runs,
  attentionCount,
  nudge,
  askAgentState,
  onAsk,
  onRun,
  onAttention,
  onToggle,
}: {
  askTriggerRef: React.RefObject<HTMLButtonElement | null>;
  open: boolean;
  runs: DockRunSummary[];
  attentionCount: number;
  nudge: boolean;
  askAgentState: AskAgentAvatarState;
  onAsk: (source: HTMLButtonElement) => void;
  onRun: (runId: string, source: HTMLButtonElement) => void;
  onAttention: (source: HTMLButtonElement) => void;
  onToggle: (source: HTMLButtonElement) => void;
}) {
  const visible = runs.slice(0, 4);
  return (
    <div
      role="group"
      aria-label="Agent dock"
      className={cn(
        'agent-dock-trigger pointer-events-auto flex min-h-[42px] max-w-[calc(100vw-24px)] items-center rounded-[26px] border border-[#e6e3dd] bg-[#fffefa] py-[4px] pe-1 ps-1 text-[#1c1b19] shadow-[0_12px_30px_-14px_rgba(28,27,25,.45)] transition-[transform,border-color] duration-200 hover:border-[#d2cec5] dark:border-white/[0.10] dark:bg-[#1f2029]/95 dark:text-[#eceff4] dark:backdrop-blur-md dark:hover:border-white/[0.16] dark:shadow-[0px_0px_0px_1px_rgba(255,255,255,0.04)_inset,0px_0.5px_0.5px_0px_rgba(255,255,255,0.12)_inset,0px_12px_32px_-8px_rgba(0,0,0,0.6),0px_2px_6px_0px_rgba(0,0,0,0.35)]',
        nudge && 'agent-dock-attention-nudge',
      )}
    >
      <button
        ref={askTriggerRef}
        type="button"
        aria-expanded={open}
        aria-controls="agent-dock-panel"
        aria-label="Ask Agent"
        onClick={(event) => onAsk(event.currentTarget)}
        className="agent-dock-trigger-segment flex min-h-8 min-w-0 items-center gap-2 rounded-full px-3 outline-none transition hover:bg-[#f4f2ee] focus-visible:ring-2 focus-visible:ring-[#a855f7]/45 dark:hover:bg-[#2c2d3a]"
      >
        <AskAgentAvatar state={askAgentState} plateStyle="feather" className="h-8 w-8" />
        <span className="truncate text-[13.5px] font-medium">Ask Agent</span>
        <kbd className="agent-dock-shortcut rounded-[5px] border border-[#eae7e0] px-[5px] py-px font-mono text-[11px] text-[#a5a29b] dark:border-[#323443] dark:bg-[#252731]/80 dark:text-[#9ca3b0]">/</kbd>
      </button>
      {runs.length > 0 ? (
        <>
          <span className="mx-1 h-[22px] w-px shrink-0 bg-[#eeece7] dark:bg-white/10" />
          <span className="flex shrink-0 items-center">
            {visible.map((summary) => {
              const presentation = presentDockRun(summary.run.status, summary.run.pause_reason, summary.attention_kind);
              return (
                <button
                  key={summary.run.id}
                  type="button"
                  aria-label={`Open ${dockRunTitle(summary)}, ${presentation.label}`}
                  title={`${dockRunTitle(summary)} — ${presentation.label}`}
                  onClick={(event) => onRun(summary.run.id, event.currentTarget)}
                  className="agent-dock-stack-item relative -ms-1.5 flex h-8 w-8 items-center justify-center rounded-[10px] leading-none outline-none first:ms-0 hover:z-[1] focus-visible:z-[2] focus-visible:ring-2 focus-visible:ring-[#a855f7]/45"
                >
                  <span className="relative flex h-[26px] w-[26px] shrink-0 leading-none">
                    {summary.run.dock_chat_id ? (
                      <AskAgentAvatar state={deriveAskAgentAvatarState({ run: summary.run })} plateStyle="feather" className="h-[26px] w-[26px]" />
                    ) : (
                      <AgentAvatar name={summary.agent.name} presetKey={summary.agent.preset_key} iconKey={summary.agent.icon_key} className="h-[26px] w-[26px] rounded-[9px] border-0 shadow-[0_0_0_2px_#fffefa] dark:shadow-[0_0_0_2px_#1f2029]" />
                    )}
                    <span
                      className="absolute -bottom-0.5 -end-0.5 h-2.5 w-2.5 rounded-full border-2 border-[#fffefa] dark:border-[#1f2029]"
                      style={{ backgroundColor: presentation.dot }}
                      data-agent-dock-trigger-status-dot
                    />
                  </span>
                </button>
              );
            })}
            {runs.length > 4 ? (
              <button type="button" aria-label={`Open agents, ${runs.length - 4} more`} onClick={(event) => onRun(runs[4].run.id, event.currentTarget)} className="agent-dock-stack-more -ms-1.5 grid h-8 min-w-8 place-items-center rounded-[10px] bg-[#f0eee9] px-1 text-[10px] font-semibold text-[#6b6862] shadow-[0_0_0_2px_#fffefa] outline-none hover:z-[1] focus-visible:z-[2] focus-visible:ring-2 focus-visible:ring-[#a855f7]/45 dark:bg-[#2c2d3a] dark:text-[#dce0e5] dark:shadow-[0_0_0_2px_#1f2029]">+{runs.length - 4}</button>
            ) : null}
          </span>
          {attentionCount > 0 ? (
            <button type="button" aria-label={`${attentionCount} agent${attentionCount === 1 ? '' : 's'} need your attention`} onClick={(event) => onAttention(event.currentTarget)} className="agent-dock-attention-badge ms-1 flex h-8 shrink-0 items-center gap-1.5 whitespace-nowrap rounded-full border border-[#f5dcb3] bg-[#fff7ea] pe-[11px] ps-[9px] text-[12px] font-semibold text-[#b45309] outline-none hover:bg-[#fff0d7] focus-visible:ring-2 focus-visible:ring-amber-500/45 dark:border-amber-900/60 dark:bg-amber-950/30 dark:text-amber-300">
              <span className="agent-dock-attention-dot h-1.5 w-1.5 rounded-full bg-[#d97706]" />
              <span className="agent-dock-attention-copy">{attentionCount} need you</span>
            </button>
          ) : null}
        </>
      ) : null}
      <button type="button" aria-label={open ? 'Close agent dock' : 'Open agent dock'} aria-expanded={open} aria-controls="agent-dock-panel" onClick={(event) => onToggle(event.currentTarget)} className="agent-dock-toggle grid h-8 w-7 shrink-0 place-items-center rounded-full text-[12px] text-[#a5a29b] outline-none hover:bg-[#f4f2ee] focus-visible:ring-2 focus-visible:ring-[#a855f7]/45 dark:text-[#9ca3b0] dark:hover:bg-[#2c2d3a] dark:hover:text-[#eceff4]">
        <span aria-hidden>{open ? '⌄' : '⌃'}</span>
      </button>
    </div>
  );
}

function EmptyRunPane({ onNewChat }: { onNewChat: () => void }) {
  return (
    <div className="grid min-h-0 flex-1 place-items-center px-6 text-center">
      <div>
        <p className="text-[13px] text-[#8a8781] dark:text-[#9ca3b0]">No agents running. Describe a task in a new chat.</p>
        <button type="button" onClick={onNewChat} className="mt-3 rounded-[9px] bg-[#1c1b19] px-3 py-2 text-[12.5px] font-semibold text-white hover:bg-[#34322e] dark:bg-white dark:text-[#16171d] dark:hover:bg-[#dce0e5]">New chat or task</button>
      </div>
    </div>
  );
}

function EmptyChatPane({ onNewChat }: { onNewChat: () => void }) {
  return (
    <div className="grid min-h-0 flex-1 place-items-center px-6 text-center">
      <div>
        <AskAgentAvatar plateStyle="feather" className="mx-auto mb-2 h-[72px] w-[72px]" />
        <p className="text-[13px] text-[#8a8781] dark:text-[#9ca3b0]">No conversations yet.</p>
        <button type="button" onClick={onNewChat} className="mt-3 rounded-[9px] bg-[#1c1b19] px-3 py-2 text-[12.5px] font-semibold text-white hover:bg-[#34322e] dark:bg-white dark:text-[#16171d] dark:hover:bg-[#dce0e5]">Start a conversation</button>
      </div>
    </div>
  );
}

function DockChatLoadingPane() {
  return (
    <div className="relative min-h-0 flex-1 px-4 py-5" role="status" aria-label="Opening conversation chat">
      <span className="sr-only">Opening conversation chat…</span>
      <div className="space-y-4">
        <div className="flex items-start gap-3">
          <Skeleton className="h-8 w-8 shrink-0 rounded-full" />
          <div className="w-full space-y-2 pt-1">
            <Skeleton className="h-3 w-2/3 rounded" />
            <Skeleton className="h-3 w-5/6 rounded" />
          </div>
        </div>
        <div className="flex justify-end">
          <Skeleton className="h-12 w-4/5 rounded-xl" />
        </div>
        <div className="flex items-start gap-3">
          <Skeleton className="h-8 w-8 shrink-0 rounded-full" />
          <Skeleton className="h-16 w-3/4 rounded-xl" />
        </div>
      </div>
      <Skeleton className="absolute inset-x-4 bottom-4 h-20 rounded-xl" />
    </div>
  );
}

function DockChatErrorPane({ message, onRetry }: { message: string; onRetry: () => void }) {
  return (
    <div className="grid min-h-0 flex-1 place-items-center px-6 text-center">
      <div>
        <p className="text-[13px] font-medium text-[#4b4945] dark:text-[#dce0e5]">Unable to open this conversation chat.</p>
        <p className="mt-1 text-[11.5px] text-[#8a8781] dark:text-[#9ca3b0]">{message}</p>
        <button type="button" onClick={onRetry} className="mt-3 rounded-[9px] border border-[#dedad1] px-3 py-2 text-[12.5px] font-semibold text-[#4b4945] hover:bg-[#f4f2ee] dark:border-[#3d3f52] dark:text-[#dce0e5] dark:hover:bg-[#2c2d3a]">Retry</button>
      </div>
    </div>
  );
}
