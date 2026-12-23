import { useId, useMemo, useState } from 'react';
import { ArrowDown01Icon, ArrowLeft02Icon, BotIcon, BubbleChatIcon, Cancel01Icon, GlobeIcon, MoreHorizontalIcon, PinIcon, PinOffIcon, PlusSignIcon, UserGroupIcon } from '@/lib/icons';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import type { DockChat, DockRunSummary } from '@/lib/dockTypes';
import { cn } from '@/lib/utils';
import { useAuthStore } from '@/stores/authStore';
import { AnimatedDockChatTitle } from './AnimatedDockChatTitle';
import { relativeDockTime } from './dockPresentation';
import { groupDockSessions, sessionGroups, type DockSession, type SessionFilter, type SessionGroup } from './dockSessions';

interface DockRosterProps {
  workspaceId: string;
  onBack?: () => void;
  onClose?: () => void;
  pinnedChatIds?: string[];
  pinnedRunIds?: string[];
  pinDisabled?: boolean;
  onTogglePin?: (kind: 'chat' | 'run', id: string, pinned: boolean) => void;
  tab: 'agents' | 'chats';
  runs: DockRunSummary[];
  chats: DockChat[];
  selectedRunId: string | null;
  selectedChatId: string | null;
  loadingRuns?: boolean;
  loadingChats?: boolean;
  runsError?: string | null;
  chatsError?: string | null;
  onTabChange: (tab: 'agents' | 'chats') => void;
  onSelectRun: (runId: string) => void;
  onSelectChat: (chatId: string) => void;
  onNewChat: () => void;
  onRenameChat: (chatId: string, title: string) => Promise<boolean>;
  onArchiveChat: (chatId: string) => Promise<boolean>;
  hasMoreChats?: boolean;
  loadingMoreChats?: boolean;
  onLoadMoreChats?: () => void;
  hasMoreRuns?: boolean;
  loadingMoreRuns?: boolean;
  onLoadMoreRuns?: () => void;
  onRetryRuns: () => void;
  onRetryChats: () => void;
}

const filters = { all: 'All', chats: 'Chats', agents: 'Agent runs' } as const;
const filterKeys = Object.keys(filters) as SessionFilter[];
const groupKeys = Object.keys(sessionGroups) as SessionGroup[];

export function DockRoster(props: DockRosterProps) {
  const id = useId();
  const [filterByType, setFilterByType] = useState(false);
  // Keyboard shortcuts and deep links can open the other kind of session.
  const filter = filterByType ? props.tab : 'all';
  const [collapsed, setCollapsed] = useState<Partial<Record<SessionGroup, boolean>>>({});
  const { chats, runs, pinnedChatIds, pinnedRunIds } = props;
  const groups = useMemo(() => groupDockSessions({ chats, runs, pinnedChatIds, pinnedRunIds }, filter),
    [chats, runs, pinnedChatIds, pinnedRunIds, filter]);
  const showChats = filter !== 'agents';
  const showRuns = filter !== 'chats';
  const empty = groupKeys.every(key => !groups[key].length);
  const loading = (showChats && props.loadingChats) || (showRuns && props.loadingRuns);
  const more = (showChats && props.hasMoreChats) || (showRuns && props.hasMoreRuns);
  const loadingMore = (showChats && props.loadingMoreChats) || (showRuns && props.loadingMoreRuns);
  const loadMore = () => {
    if (showChats && props.hasMoreChats && !props.loadingMoreChats) props.onLoadMoreChats?.();
    if (showRuns && props.hasMoreRuns && !props.loadingMoreRuns) props.onLoadMoreRuns?.();
  };
  const selectFilter = (next: SessionFilter) => {
    setFilterByType(next !== 'all');
    if (next !== 'all') props.onTabChange(next);
  };
  return (
    <aside aria-label="Sessions" className="agent-dock-roster flex min-h-0 w-[326px] shrink-0 flex-col border-e border-[#f1efea] bg-[#fbfaf8] dark:border-white/[0.08] dark:bg-[#16171d]">
      {props.onBack && (
        <div className="flex items-center justify-between border-b border-border px-2">
          <button type="button" onClick={props.onBack} className="flex min-h-11 items-center gap-1.5 px-2 text-[13px] font-semibold">
            <ArrowLeft02Icon className="size-4" /> Sessions
          </button>
          <button type="button" aria-label="Minimize" onClick={props.onClose} className="grid size-11 place-items-center text-muted-foreground">
            <Cancel01Icon className="size-4" />
          </button>
        </div>
      )}
      <div className="agent-dock-roster-controls flex flex-col gap-2.5 px-3 pb-2.5 pt-3">
        <button
          type="button"
          aria-label="New chat or task"
          onClick={() => { if (filter === 'agents') setFilterByType(false); props.onNewChat(); }}
          className="agent-dock-new-chat flex min-h-10 w-full items-center gap-2.5 rounded-[9px] border border-[#e6e3dd] bg-[#fffefa] px-3 py-2 text-start text-[12.5px] font-semibold text-[#4b4945] transition-colors hover:border-[#d8d3c9] hover:bg-[#f4f2ee] focus-visible:ring-2 focus-visible:ring-[#a855f7]/35 dark:border-white/[0.09] dark:bg-[#1f2029] dark:text-[#eceff4] dark:hover:bg-[#252731]"
        >
          <span className="agent-dock-new-chat-icon grid h-5 w-5 place-items-center rounded-[6px] bg-[#f0eee9] text-[#6f6b64] dark:bg-[#2c2d3a] dark:text-[#dce0e5]" aria-hidden><PlusSignIcon className="h-3.5 w-3.5" /></span>
          <span className="agent-dock-roster-copy truncate">New chat or task</span>
          <kbd className="agent-dock-roster-copy ms-auto rounded border border-[#d8d3c9] bg-[#f7f5f1] px-1 font-mono text-[10.5px] font-medium text-[#8a8781] dark:border-[#3d3f52] dark:bg-[#252731] dark:text-[#9ca3b0]">N</kbd>
        </button>
        <div className="agent-dock-tab-list flex rounded-[9px] bg-[#f0eee9] p-[3px] dark:bg-[#1f2029]" role="tablist" aria-label="Dock views">
          {filterKeys.map((key, index) => (
            <button
              key={key}
              id={`${id}-${key}`}
              type="button"
              role="tab"
              aria-controls={id}
              aria-selected={filter === key}
              tabIndex={filter === key ? 0 : -1}
              onClick={() => selectFilter(key)}
              onKeyDown={(event) => {
                const next = event.key === 'Home' ? 0 : event.key === 'End' ? filterKeys.length - 1
                  : event.key === 'ArrowRight' ? (index + 1) % filterKeys.length
                  : event.key === 'ArrowLeft' ? (index + filterKeys.length - 1) % filterKeys.length : null;
                if (next === null) return;
                event.preventDefault();
                selectFilter(filterKeys[next]);
                (event.currentTarget.parentElement?.children[next] as HTMLElement)?.focus();
              }}
              className={cn(
                'agent-dock-tab min-w-0 flex-1 rounded-[7px] py-1.5 text-[12px] font-semibold transition-colors focus-visible:ring-2 focus-visible:ring-ring',
                filter === key
                  ? 'bg-[#fffefa] text-[#1c1b19] shadow-sm dark:bg-[#2c2d3a] dark:text-white'
                  : 'text-[#706d66] hover:text-[#4b4945] dark:text-[#9ca3b0] dark:hover:text-[#dce0e5]',
              )}
            >{filters[key]}</button>
          ))}
        </div>
      </div>
      <div
        id={id}
        role="tabpanel"
        aria-labelledby={`${id}-${filter}`}
        className="min-h-0 flex-1 overflow-y-auto overscroll-contain pb-2"
        onScroll={({ currentTarget }) => {
          if (currentTarget.scrollHeight - currentTarget.scrollTop - currentTarget.clientHeight < 120) loadMore();
        }}
      >
        {showChats && props.chatsError && <RosterError message={props.chatsError} onRetry={props.onRetryChats} />}
        {showRuns && props.runsError && <RosterError message={props.runsError} onRetry={props.onRetryRuns} />}
        {empty && !(showChats && props.chatsError) && !(showRuns && props.runsError) && (
          <RosterMessage>{loading ? 'Loading sessions…' : filter === 'agents' ? 'No agent runs yet.'
            : filter === 'chats' ? 'No conversations yet. Start one above.' : 'No sessions yet. Start a chat or task above.'}</RosterMessage>
        )}
        {groupKeys.map(key => {
          const rows = groups[key];
          if (!rows.length) return null;
          const groupId = `${id}-${key}`;
          return (
            <section key={key} data-session-group={key} aria-labelledby={groupId} className="pb-1.5">
              <button
                type="button"
                id={groupId}
                aria-expanded={!collapsed[key]}
                aria-controls={groupId + '-rows'}
                onClick={() => setCollapsed(previous => ({ ...previous, [key]: !previous[key] }))}
                className="agent-dock-group-header sticky top-0 z-[3] flex w-full items-center gap-[7px] bg-[#fbfaf8] px-3.5 pb-1.5 pt-2.5 text-[10.5px] font-bold uppercase tracking-[.09em] text-[#716d65] hover:text-[#383530] focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring dark:bg-[#16171d] dark:text-[#a2aab9] dark:hover:text-white"
              >
                <span aria-hidden className="h-1.5 w-1.5 rounded-full bg-[var(--session-color)]" />
                <span>{sessionGroups[key]}</span>
                <span className="font-medium tabular-nums tracking-normal">{rows.length}</span>
                <ArrowDown01Icon className={cn('ms-auto h-3.5 w-3.5 transition-transform', collapsed[key] && '-rotate-90')} />
              </button>
              <div id={groupId + '-rows'} hidden={collapsed[key]}>
                {rows.map(row => <SessionRow key={row.kind + row.id} row={row} roster={props} />)}
              </div>
            </section>
          );
        })}
        {more && <button type="button" disabled={!!loadingMore} onClick={loadMore} className="w-full py-2 text-[12px] font-medium text-muted-foreground hover:underline">{loadingMore ? 'Loading more…' : 'Load more'}</button>}
      </div>
    </aside>
  );
}

function SessionRow({ row, roster }: { row: DockSession; roster: DockRosterProps }) {
  const { chat, group, id, kind, pinned, title, badge, time } = row;
  const [renaming, setRenaming] = useState(false);
  const [renameValue, setRenameValue] = useState('');
  const currentUserId = useAuthStore(state => state.user?.id);
  const selected = kind === 'chat' ? roster.tab === 'chats' && roster.selectedChatId === id
    : roster.tab === 'agents' && roster.selectedRunId === id;
  const Icon = kind === 'chat' ? BubbleChatIcon : BotIcon;
  const label = `${title}, ${badge ?? sessionGroups[group]}`;
  return (
    <div className={cn(
      'agent-dock-roster-row group relative flex min-h-[38px] min-w-0 items-center px-3.5 pe-10 hover:bg-[#f4f2ee] dark:hover:bg-[#21222c]',
      selected && 'bg-[#f4f2ee] shadow-[inset_2px_0_0_var(--session-color)] dark:bg-[#252731]',
    )}>
      {renaming ? (
        <input
          autoFocus
          aria-label="Conversation title"
          value={renameValue}
          onChange={event => setRenameValue(event.target.value)}
          onBlur={() => {
            setRenaming(false);
            if (renameValue.trim() && renameValue.trim() !== chat?.title) void roster.onRenameChat(id, renameValue.trim());
          }}
          onKeyDown={event => {
            if (event.key === 'Enter') event.currentTarget.blur();
            if (event.key === 'Escape') { event.stopPropagation(); setRenaming(false); }
          }}
          className="min-w-0 flex-1 rounded border border-border bg-background px-1.5 py-1 text-[12px] focus-visible:ring-2 focus-visible:ring-ring"
          maxLength={120}
        />
      ) : (
        <button
          type="button"
          aria-label={label}
          aria-description={[row.subtitle, pinned && 'Pinned'].filter(Boolean).join(', ') || undefined}
          title={row.subtitle ? title + ' · ' + row.subtitle : label}
          aria-current={selected ? 'true' : undefined}
          className="flex min-w-0 flex-1 items-center gap-[9px] py-[9px] text-start focus-visible:ring-2 focus-visible:ring-ring"
          onClick={() => kind === 'chat' ? roster.onSelectChat(id) : roster.onSelectRun(id)}
        >
          <Icon className={cn('size-[15px] shrink-0', group === 'working' || group === 'done' ? 'text-[var(--session-color)]' : 'text-[#817e77] dark:text-[#a2aab9]')} />
          {row.subtitle && <span className="sr-only">{row.subtitle}</span>}
          <span className={cn('min-w-0 flex-1 truncate text-[12.5px] leading-5 text-[#1c1b19] dark:text-[#eceff4]', selected || group === 'done' ? 'font-semibold' : 'font-medium')}>
            {kind === 'chat' ? <AnimatedDockChatTitle title={title} /> : title}
          </span>
          {badge && <span className={cn('shrink-0 rounded-[5px] px-1.5 py-0.5 text-[10.5px] font-semibold leading-4',
            group === 'needs_you' ? 'bg-[#fff1d9] text-[#975009] dark:bg-amber-950/60 dark:text-amber-300'
              : badge === 'Failed' ? 'bg-destructive/10 text-destructive'
              : 'bg-[#eeece7] text-[#68645e] dark:bg-[#2c2d3a] dark:text-[#bfc4cf]')}>{badge}</span>}
          {pinned && <span className="shrink-0 text-muted-foreground"><PinIcon className="size-3" /><span className="sr-only">Pinned</span></span>}
          <time className={rosterTimeClass} dateTime={time} data-agent-dock-chat-time={kind === 'chat' || undefined}>{relativeDockTime(time)}</time>
        </button>
      )}
      {chat && <ChatVisibility chat={chat} />}
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <button type="button" aria-label={`Actions for ${title}`} className={rosterMenuClass}><MoreHorizontalIcon className="h-3.5 w-3.5" /></button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="z-[70]" data-helpin-dock-overlay="true">
          <DropdownMenuItem disabled={roster.pinDisabled} onSelect={() => roster.onTogglePin?.(kind, id, !pinned)}>
            {pinned ? <PinOffIcon className="h-3.5 w-3.5" /> : <PinIcon className="h-3.5 w-3.5" />}
            {pinned ? 'Unpin' : 'Pin'}
          </DropdownMenuItem>
          {chat && chat.user_id === currentUserId && <>
            <DropdownMenuItem onSelect={() => { setRenaming(true); setRenameValue(chat.title); }}>Rename</DropdownMenuItem>
            <DropdownMenuItem className="text-destructive" onSelect={() => void roster.onArchiveChat(id)}>Archive</DropdownMenuItem>
          </>}
        </DropdownMenuContent>
      </DropdownMenu>
    </div>
  );
}

// Time and actions share the same trailing slot without shifting the title.
const rosterTimeClass = 'agent-dock-roster-copy pointer-events-none absolute end-2 top-1/2 w-7 -translate-y-1/2 text-center font-mono text-[10.5px] text-[#77736c] dark:text-[#9ca3b0] transition-opacity group-hover:opacity-0 group-focus-within:opacity-0 group-has-[[data-state=open]]:opacity-0 [@media(hover:none)]:opacity-0';

const rosterMenuClass = 'agent-dock-chat-menu absolute end-2 top-1/2 z-[2] grid h-7 w-7 -translate-y-1/2 place-items-center rounded-md bg-[#f4f2ee] text-[#8a8781] opacity-0 transition-[opacity,color,background-color] hover:bg-[#eae7e0] hover:text-[#4b4945] group-hover:opacity-100 group-focus-within:opacity-100 focus:opacity-100 data-[state=open]:opacity-100 [@media(hover:none)]:opacity-100 dark:bg-[#21222c] dark:text-[#9ca3b0] dark:hover:bg-[#2c2d3a] dark:hover:text-[#eceff4]';

function ChatVisibility({ chat }: { chat: DockChat }) {
  if (chat.visibility !== 'workspace' && chat.visibility !== 'module') return null;
  const moduleNames: Record<string, string> = { support: 'Support', crm: 'CRM', pm: 'Projects', docs: 'Knowledge' };
  const label = chat.visibility === 'workspace' ? 'Shared with everyone in this workspace' : `Shared with teammates who have access to ${moduleNames[chat.module_id ?? ''] ?? 'this module'}`;
  const Icon = chat.visibility === 'workspace' ? GlobeIcon : UserGroupIcon;
  return <Tooltip><TooltipTrigger asChild><span tabIndex={0} role="img" aria-label={label} className="ms-2 shrink-0 text-[#8a8781] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"><Icon className="h-3.5 w-3.5" aria-hidden /></span></TooltipTrigger><TooltipContent className="z-[80]">{label}</TooltipContent></Tooltip>;
}

function RosterMessage({ children }: { children: React.ReactNode }) {
  return <p className="agent-dock-roster-copy px-5 py-10 text-center text-[12.5px] leading-5 text-[#8a8781] dark:text-[#9ca3b0]">{children}</p>;
}

function RosterError({ message, onRetry }: { message: string; onRetry: () => void }) {
  return (
    <div className="agent-dock-roster-copy px-4 py-8 text-center text-[12px] text-[#8a8781] dark:text-[#9ca3b0]">
      <p className="line-clamp-3">{message}</p>
      <button type="button" onClick={onRetry} className="mt-2 font-semibold text-[#1c1b19] hover:underline dark:text-[#eceff4]">Try again</button>
    </div>
  );
}
