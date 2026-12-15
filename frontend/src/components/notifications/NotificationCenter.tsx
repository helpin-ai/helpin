import { useState } from 'react'
import { useDesktopNotificationSettings } from '@/hooks/useDesktopNotificationSettings'
import { AlertCircleIcon, Notification02Icon, TickDouble01Icon, ArchiveIcon, Clock01Icon, Delete01Icon, ViewIcon, ViewOffIcon, ComputerIcon, Cancel01Icon, ArrowRight02Icon, Settings02Icon } from '@/lib/icons'
import { formatDistanceToNow } from 'date-fns'
import { useLocation, useNavigate } from '@tanstack/react-router'
import { useWorkspaceStore } from '@/stores/workspaceStore'
import { openTaskRoute } from '@/components/pm/task-detail/taskRouteNavigation'
import { moduleNotificationTarget, getSettingsNotificationTarget, getNotificationDockTarget, getNotificationTaskRunTarget } from '@/lib/notificationNavigation'
import {
  useNotifications,
  useUnreadCount,
  useMarkAsRead,
  useMarkAsUnread,
  useArchiveNotification,
  useMarkAllAsRead,
  useDeleteNotification,
  useSnoozeNotification,
} from '@/hooks/queries'
import { Button } from '@/components/ui/button'
import { QuickTooltip } from '@/components/ui/quick-tooltip'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { cn } from '@/lib/utils'
import type { Notification, NotificationFilter } from '@/lib/notificationTypes'

const TABS: { key: NotificationFilter; label: string }[] = [
  { key: 'all', label: 'All' },
  { key: 'mentions', label: 'Mentions' },
  { key: 'assigned', label: 'Assigned' },
]

function getTimeAgo(dateStr: string): string {
  try {
    return formatDistanceToNow(new Date(dateStr), { addSuffix: false })
  } catch {
    return ''
  }
}

function getPriorityColor(priority: string): string {
  switch (priority) {
    case 'urgent': return 'bg-red-500'
    case 'high': return 'bg-orange-500'
    case 'normal': return 'bg-blue-500'
    default: return 'bg-muted-foreground/40'
  }
}

function NotificationRow({
  notification,
  onRead,
  onUnread,
  onArchive,
  onDelete,
  onSnooze,
  onNavigate,
}: {
  notification: Notification
  onRead: (id: string) => void
  onUnread: (id: string) => void
  onArchive: (id: string) => void
  onDelete: (id: string) => void
  onSnooze: (id: string, until: string) => void
  onNavigate: (notification: Notification) => void
}) {
  const isUnread = notification.status === 'unread'
  const identifier = notification.entity_snapshot?.identifier || ''
  const isAgentAttention = notification.latest_event_category === 'agent_attention'

  return (
    <div
      className={cn(
        'group relative flex gap-3 px-4 py-3 transition-colors hover:bg-muted/50 cursor-pointer',
        isUnread && 'bg-primary/[0.03]',
        isAgentAttention && 'border-l-2 border-l-amber-500 bg-amber-50/40 dark:bg-amber-500/[0.06]'
      )}
      onClick={() => {
        if (isUnread) onRead(notification.id)
        onNavigate(notification)
      }}
    >
      {/* Unread indicator */}
      <div className="mt-1.5 shrink-0">
        {isUnread ? (
          <div className={cn('h-2 w-2 rounded-full', getPriorityColor(notification.priority))} />
        ) : (
          <div className="h-2 w-2" />
        )}
      </div>

      {/* Content */}
      <div className="min-w-0 flex-1">
        <p className={cn('text-sm leading-snug flex items-center gap-1.5', isUnread ? 'font-medium' : 'text-muted-foreground')}>
          {isAgentAttention && (
            <AlertCircleIcon
              className="h-3.5 w-3.5 shrink-0 text-amber-600 dark:text-amber-400"
              aria-hidden="true"
            />
          )}
          <span className="min-w-0 truncate">{notification.title}</span>
        </p>
        {notification.body && (
          <p className="mt-0.5 text-xs text-muted-foreground line-clamp-1">
            {notification.body}
          </p>
        )}
        <div className="mt-1 flex items-center gap-2 text-[11px] text-muted-foreground">
          {identifier && <span className="font-mono">{identifier}</span>}
          {notification.event_count > 1 && (
            <span>{notification.event_count} updates</span>
          )}
        </div>
      </div>

      {/* Time + actions */}
      <div className="shrink-0 flex flex-col items-end gap-1">
        <span className="text-[11px] text-muted-foreground whitespace-nowrap">
          {getTimeAgo(notification.last_event_at)}
        </span>
        <div className="opacity-0 group-hover:opacity-100 transition-opacity">
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button variant="ghost" size="icon" className="h-6 w-6" onClick={(e) => e.stopPropagation()}>
                <svg className="h-3.5 w-3.5" fill="currentColor" viewBox="0 0 16 16">
                  <circle cx="8" cy="3" r="1.5" />
                  <circle cx="8" cy="8" r="1.5" />
                  <circle cx="8" cy="13" r="1.5" />
                </svg>
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end" className="w-44">
              {isUnread ? (
                <DropdownMenuItem onClick={(e) => { e.stopPropagation(); onRead(notification.id); }}>
                  <ViewIcon className="h-3.5 w-3.5 mr-2" /> Mark as read
                </DropdownMenuItem>
              ) : (
                <DropdownMenuItem onClick={(e) => { e.stopPropagation(); onUnread(notification.id); }}>
                  <ViewOffIcon className="h-3.5 w-3.5 mr-2" /> Mark as unread
                </DropdownMenuItem>
              )}
              <DropdownMenuItem onClick={(e) => { e.stopPropagation(); onArchive(notification.id); }}>
                <ArchiveIcon className="h-3.5 w-3.5 mr-2" /> Archive
              </DropdownMenuItem>
              <DropdownMenuItem onClick={(e) => {
                e.stopPropagation();
                const tomorrow = new Date()
                tomorrow.setDate(tomorrow.getDate() + 1)
                tomorrow.setHours(9, 0, 0, 0)
                onSnooze(notification.id, tomorrow.toISOString())
              }}>
                <Clock01Icon className="h-3.5 w-3.5 mr-2" /> Snooze until tomorrow
              </DropdownMenuItem>
              <DropdownMenuItem onClick={(e) => { e.stopPropagation(); onDelete(notification.id); }} className="text-destructive">
                <Delete01Icon className="h-3.5 w-3.5 mr-2" /> Delete
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        </div>
      </div>
    </div>
  )
}

function getEntityRoute(slug: string, entityType: string, entityId: string): string | null {
  switch (entityType) {
    case 'epic': return `/w/${slug}/pm/epics/${entityId}`
    case 'objective': return `/w/${slug}/pm/objectives/${entityId}`
    case 'sprint': return `/w/${slug}/pm/sprints`
    case 'support_conversation': return `/w/${slug}/support/${entityId}`
    default: return null
  }
}

export function NotificationCenter() {
  const [open, setOpen] = useState(false)
  const [filter, setFilter] = useState<NotificationFilter>('all')
  const workspace = useWorkspaceStore((s) => s.currentWorkspace)
  const wsId = workspace?.id || ''
  const slug = workspace?.slug || ''
  const desktop = useDesktopNotificationSettings()
  const showDesktopPrompt = !!wsId && !open && desktop.shouldPrompt
  const canEnableDesktop = !!desktop.userId && (desktop.permission === 'default' || desktop.permission === 'granted')
    && !(desktop.enabled && desktop.permission === 'granted')
  const navigate = useNavigate()
  const location = useLocation()

  const { data: unreadData } = useUnreadCount(wsId)
  const { data, fetchNextPage, hasNextPage, isFetchingNextPage, isLoading, isError, refetch } = useNotifications(wsId, filter, open)
  const markAsRead = useMarkAsRead(wsId)
  const markAsUnread = useMarkAsUnread(wsId)
  const archive = useArchiveNotification(wsId)
  const markAllRead = useMarkAllAsRead(wsId)
  const deleteNotif = useDeleteNotification(wsId)
  const snooze = useSnoozeNotification(wsId)

  const unreadCount = unreadData?.count ?? 0
  const notifications = data?.pages.flatMap((p) => p.data) ?? []

  const handleNavigate = (notification: Notification) => {
    const dockTarget = getNotificationDockTarget(notification)
    if (dockTarget) {
      setOpen(false)
      window.dispatchEvent(new CustomEvent('helpin:ask-agents', { detail: dockTarget }))
      return
    }
    const target = moduleNotificationTarget(notification.entity_type, notification.entity_id, slug)
    if (target) {
      setOpen(false)
      void navigate({ to: target.path, search: target.search })
      return
    }
    const settingsRoute = getSettingsNotificationTarget(notification, slug)
    if (settingsRoute) {
      setOpen(false)
      navigate({ href: settingsRoute })
      return
    }
    const taskRunTarget = getNotificationTaskRunTarget(notification)
    if (taskRunTarget) {
      if (!slug) return
      setOpen(false)
      openTaskRoute(navigate as never, location as never, slug, taskRunTarget.taskId, { run: taskRunTarget.runId })
      return
    }
    const route = getEntityRoute(slug, notification.entity_type, notification.entity_id)
    if (route) {
      setOpen(false)
      navigate({ to: route })
    }
  }

  return (
    <Popover open={open || showDesktopPrompt} onOpenChange={nextOpen => {
      if (showDesktopPrompt && !nextOpen) desktop.dismissPrompt()
      setOpen(nextOpen)
    }}>
      <PopoverTrigger asChild>
        <Button
          variant="ghost"
          size="icon"
          className="relative h-8 w-8 text-muted-foreground hover:text-foreground"
          aria-label="Notifications"
          onClick={event => {
            if (showDesktopPrompt) {
              event.preventDefault()
              desktop.dismissPrompt()
              setOpen(true)
            }
          }}
        >
          <Notification02Icon className="h-4 w-4" />
          {unreadCount > 0 && (
            <span className="absolute -top-0.5 -right-0.5 flex h-4 min-w-4 items-center justify-center rounded-full bg-primary px-1 text-[10px] font-medium text-primary-foreground">
              {unreadCount > 99 ? '99+' : unreadCount}
            </span>
          )}
        </Button>
      </PopoverTrigger>
      {showDesktopPrompt ? (
        <PopoverContent
          key="desktop-prompt"
          aria-label="Enable desktop notifications"
          align="start"
          sideOffset={8}
          className="relative w-[338px] max-w-[calc(100vw-24px)] gap-0 p-5"
          onOpenAutoFocus={event => event.preventDefault()}
          onCloseAutoFocus={event => event.preventDefault()}
        >
          <Button variant="ghost" size="icon" className="absolute right-1 top-1 h-7 w-7 text-muted-foreground" aria-label="Dismiss notification prompt" onClick={desktop.dismissPrompt}>
            <Cancel01Icon className="h-3.5 w-3.5" />
          </Button>
          <h3 className="pr-3 text-sm font-semibold">Stay updated while working elsewhere</h3>
          <p className="mt-2 text-xs leading-relaxed text-quiet-text-secondary">Get desktop alerts for customer replies and mentions.</p>
          <div className="mt-4 flex items-center gap-2">
            <Button size="sm" disabled={desktop.pending} onClick={() => void desktop.toggle(true)}>{desktop.pending ? 'Enabling…' : 'Enable notifications'}</Button>
            <Button variant="ghost" size="sm" onClick={desktop.dismissPrompt}>Not now</Button>
          </div>
          {desktop.error ? <p role="alert" className="mt-2 text-xs text-destructive">{desktop.error}</p> : null}
        </PopoverContent>
      ) : <PopoverContent
        key="notification-inbox"
        className="flex w-[480px] max-w-[calc(100vw-24px)] max-h-[min(70vh,600px)] flex-col gap-0 overflow-hidden p-0"
        align="end"
        sideOffset={8}
      >
        {/* Header */}
        <div className="flex items-center justify-between border-b px-4 py-3">
          <h3 className="text-sm font-semibold">Notifications</h3>
          <div className="flex items-center gap-1">
            {unreadCount > 0 && (
              <Button
                variant="ghost"
                size="sm"
                className="h-7 gap-1.5 text-xs text-muted-foreground"
                onClick={() => markAllRead.mutate()}
              >
                <TickDouble01Icon className="h-3.5 w-3.5" />
                Mark all read
              </Button>
            )}
            <QuickTooltip label="Notification settings">
              <Button variant="ghost" size="icon" className="h-7 w-7 text-muted-foreground" aria-label="Notification settings" disabled={!slug} onClick={() => {
                setOpen(false)
                void navigate({ to: '/w/$slug/settings/$section', params: { slug, section: 'notifications' } })
              }}>
                <Settings02Icon className="h-4 w-4" />
              </Button>
            </QuickTooltip>
          </div>
        </div>

        {/* Tabs */}
        <div className="flex border-b px-4">
          {TABS.map((tab) => (
            <button
              key={tab.key}
              type="button"
              className={cn(
                'px-3 py-2 text-xs font-medium transition-colors border-b-2',
                filter === tab.key
                  ? 'border-primary text-foreground'
                  : 'border-transparent text-muted-foreground hover:text-foreground'
              )}
              onClick={() => setFilter(tab.key)}
            >
              {tab.label}
            </button>
          ))}
        </div>

        {/* Notification list */}
        <div className="overflow-y-auto overscroll-contain">
          {isLoading ? (
            <p role="status" className="py-12 text-center text-sm text-muted-foreground">Loading notifications…</p>
          ) : isError && !data ? (
            <div className="py-12 text-center text-sm">
              <p>Couldn’t load notifications.</p>
              <Button variant="ghost" size="sm" onClick={() => void refetch()}>Try again</Button>
            </div>
          ) : notifications.length === 0 ? (
            <div className="flex flex-col items-center justify-center py-12 text-muted-foreground">
              <Notification02Icon className="h-8 w-8 mb-2 opacity-40" />
              <p className="text-sm">No notifications</p>
              <p className="text-xs mt-1">You're all caught up</p>
            </div>
          ) : (
            <div className="divide-y">
              {notifications.map((notif) => (
                <NotificationRow
                  key={notif.id}
                  notification={notif}
                  onRead={(id) => markAsRead.mutate(id)}
                  onUnread={(id) => markAsUnread.mutate(id)}
                  onArchive={(id) => archive.mutate(id)}
                  onDelete={(id) => deleteNotif.mutate(id)}
                  onSnooze={(id, until) => snooze.mutate({ notifId: id, until })}
                  onNavigate={handleNavigate}
                />
              ))}
              {hasNextPage && (
                <div className="flex justify-center py-3">
                  <Button
                    variant="ghost"
                    size="sm"
                    className="text-xs"
                    onClick={() => fetchNextPage()}
                    disabled={isFetchingNextPage}
                  >
                    {isFetchingNextPage ? 'Loading...' : 'Load more'}
                  </Button>
                </div>
              )}
            </div>
          )}
        </div>
        {canEnableDesktop ? (
          <div className="shrink-0 border-t">
            <button type="button" disabled={desktop.pending} onClick={() => void desktop.toggle(true)} className="flex w-full items-center gap-2 px-4 py-3 text-left text-xs text-quiet-text-secondary hover:bg-muted/50 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring disabled:opacity-50">
              <ComputerIcon className="h-4 w-4" />
              {desktop.pending ? 'Enabling…' : 'Enable desktop notifications'}
              <ArrowRight02Icon className="ml-auto h-3.5 w-3.5" />
            </button>
            {desktop.error ? <p role="alert" className="px-4 pb-3 text-xs text-destructive">{desktop.error}</p> : null}
          </div>
        ) : desktop.permission === 'denied' ? (
          <p className="shrink-0 border-t px-4 py-3 text-xs text-quiet-text-secondary">Desktop alerts are blocked. Allow notifications in site settings to enable them.</p>
        ) : null}
      </PopoverContent>}
    </Popover>
  )
}
