import { lazy, Suspense, useEffect, useRef } from 'react'
import { Navigate } from '@tanstack/react-router'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import {
  QuietPageHeader,
  QuietTextAction,
} from '@/components/design-system/quiet'
import { useWorkspaceAccess } from '@/hooks/queries/useSession'
import { useIsMobile } from '@/hooks/use-mobile'
import { useAuthStore } from '@/stores/authStore'
import { useWorkspaceStore } from '@/stores/workspaceStore'
import { ArrowLeft01Icon, ArrowRight01Icon } from '@/lib/icons'
import { cn, timeAgo } from '@/lib/utils'
import {
  improvementPageSize,
  supportImprovementsService as service,
  type ImprovementView,
  type ImprovementLocation,
  type FollowDecision,
} from '@/lib/services/supportImprovementsService'
import type { WorkspaceAccess } from '@/lib/types'
import { conversationCount, reviewAction } from './improvementCopy'
import { ImprovementDetail } from './ImprovementDetail'

const ImprovementReplay = lazy(() => import('./ImprovementReplay'))

type PageNavigation = {
  search: ImprovementLocation
  onNavigate: (search: ImprovementLocation, replace?: boolean) => void
}

export function SupportImprovementsPage({
  search,
  onNavigate,
}: PageNavigation) {
  const workspace = useWorkspaceStore((s) => s.currentWorkspace)
  const userId = useAuthStore((s) => s.user?.id)
  const access = useWorkspaceAccess(workspace?.id ?? '')
  if (access.isError) return <LoadError onRetry={() => void access.refetch()} />
  if (!workspace || !access.data) return <Loading />
  if (
    !access.data.can_review_support_improvements ||
    access.data.membership.user_id !== userId ||
    !access.data.permissions.includes('support.read')
  ) {
    return (
      <Navigate
        to="/w/$slug/support"
        params={{ slug: workspace.slug }}
        replace
      />
    )
  }
  if (search.replay) {
    return (
      <Suspense fallback={<Loading />}>
        <ImprovementReplay
          key={`${workspace.id}:${userId}`}
          wsId={workspace.id}
          slug={workspace.slug}
          canRun={access.data.permissions.includes('support.edit')}
          onClose={() => onNavigate({})}
        />
      </Suspense>
    )
  }
  return (
    <ImprovementWorkspace
      key={`${workspace.id}:${userId}`}
      wsId={workspace.id}
      slug={workspace.slug}
      access={access.data}
      search={search}
      onNavigate={onNavigate}
    />
  )
}

function Loading() {
  return (
    <p role="status" className="p-6 text-sm text-muted-foreground">
      Loading improvements…
    </p>
  )
}

function LoadError({ onRetry }: { onRetry: () => void }) {
  return (
    <div role="alert" className="p-6 text-sm">
      Couldn’t load improvements.{' '}
      <QuietTextAction onClick={onRetry}>Try again</QuietTextAction>
    </div>
  )
}

function ImprovementWorkspace({
  wsId,
  slug,
  access,
  search,
  onNavigate,
}: { wsId: string; slug: string; access: WorkspaceAccess } & PageNavigation) {
  const view = search.view ?? 'review'
  const page = search.page ?? 1
  const pages = {
    review: view === 'review' ? page : 1,
    following: view === 'following' ? page : 1,
  }
  const selectedId = search.item
  const setSelectedId = (id?: string) => onNavigate({ ...search, item: id })
  const mobile = useIsMobile()
  const client = useQueryClient()
  const prefix = ['support-improvements', wsId, access.membership.user_id]
  const lists = [...prefix, 'list']
  const review = useQuery({
    queryKey: [...lists, 'review', pages.review],
    queryFn: () => service.list(wsId, 'review', pages.review),
  })
  const following = useQuery({
    queryKey: [...lists, 'following', pages.following],
    queryFn: () => service.list(wsId, 'following', pages.following),
  })
  const list = view === 'review' ? review : following
  const rows = list.data?.items ?? []
  // A shared link can refer to an item on any page. Recheck membership in
  // this view before displaying the item or enabling its actions.
  const selected = rows.find((row) => row.id === selectedId)
  const offPage = useQuery({
    queryKey: [...lists, view, 'selected', selectedId],
    queryFn: () => service.list(wsId, view, 1, selectedId),
    enabled: list.isSuccess && !!selectedId && !selected,
    retry: false,
  })
  const active = selectedId
    ? (selected ?? offPage.data?.items.find((row) => row.id === selectedId))
    : mobile && view === 'review'
      ? undefined
      : rows[0]
  const location = useRef(search)
  useEffect(() => {
    location.current = search
  }, [search])
  function clearMoved(id: string) {
    if (location.current.item === id)
      onNavigate({ ...location.current, item: undefined }, true)
  }
  const total = list.data?.total ?? 0
  const pageCount = Math.max(1, Math.ceil(total / improvementPageSize))
  // A move or a concurrent change can remove the last item on this page.
  useEffect(() => {
    if (!selectedId && list.isSuccess && page > pageCount)
      onNavigate(
        { view: search.view, page: pageCount === 1 ? undefined : pageCount },
        true,
      )
  }, [list.isSuccess, page, pageCount, search.view, selectedId, onNavigate])
  const detail = useQuery({
    queryKey: [...prefix, 'item', active?.id],
    queryFn: () => service.detail(wsId, active!.id),
    enabled: !!active,
  })
  const refresh = () => client.invalidateQueries({ queryKey: prefix })
  const move = useMutation({
    mutationFn: ({
      id,
      follow,
      decision,
    }: {
      id: string
      follow: boolean
      decision?: FollowDecision
    }) => service.follow(wsId, id, follow, decision),
    onSuccess: async (_, { follow, id }) => {
      clearMoved(id)
      await client.invalidateQueries({ queryKey: lists })
      toast.success(
        follow ? 'Added to Following' : 'Stopped following this item',
      )
    },
    onError: () => toast.error('Couldn’t update Following. Try again.'),
  })
  const switchView = (value: ImprovementView) =>
    onNavigate({ view: value === 'following' ? value : undefined })
  const goToPage = (n: number) =>
    onNavigate({ view: search.view, page: n === 1 ? undefined : n })
  return (
    <div className="flex h-full min-h-0 flex-col overflow-hidden bg-background">
      <QuietPageHeader
        variant="shell"
        title="Support Improvements"
        className="shrink-0 border-b-0"
      />
      <nav
        aria-label="Improvement views"
        className="flex shrink-0 gap-6 border-b border-border px-4 sm:px-6 lg:px-8"
      >
        {(['review', 'following'] as const).map((key) => {
          const result = key === 'review' ? review : following
          return (
            <button
              key={key}
              type="button"
              aria-current={view === key ? 'page' : undefined}
              onClick={() => switchView(key)}
              className={cn(
                'flex items-center gap-2 border-b-2 border-transparent py-2.5 text-sm text-muted-foreground hover:text-foreground',
                view === key && 'border-foreground font-medium text-foreground',
              )}
            >
              {key === 'review' ? 'Needs review' : 'Following'}
              {result.data && (
                <span className="text-xs tabular-nums text-muted-foreground">
                  {result.data.total}
                </span>
              )}
            </button>
          )
        })}
      </nav>
      {list.isPending ? (
        <Loading />
      ) : list.isError ? (
        <LoadError onRetry={() => void list.refetch()} />
      ) : selectedId && !selected && offPage.isPending ? (
        <Loading />
      ) : selectedId && !selected && offPage.isError ? (
        <LoadError onRetry={() => void offPage.refetch()} />
      ) : selectedId && !active ? (
        <p role="status" className="px-6 py-10 text-sm text-muted-foreground">
          This item is no longer available in this view.{' '}
          <QuietTextAction onClick={() => onNavigate({})}>
            Back to Needs review
          </QuietTextAction>
        </p>
      ) : !rows.length && !active ? (
        <p className="px-6 py-10 text-sm text-muted-foreground">
          {view === 'review'
            ? 'No items need review.'
            : 'Items you follow will appear here.'}
        </p>
      ) : (
        <div
          className={cn(
            'flex min-h-0 flex-1',
            view === 'following' && 'flex-col',
          )}
        >
          {view === 'following' && total > 1 && (
            <div className="flex shrink-0 flex-wrap items-center justify-between gap-3 border-b bg-muted/20 px-4 py-2 sm:px-7">
              <label className="flex min-w-0 max-w-full items-center gap-3 text-xs text-muted-foreground">
                Following
                <select
                  aria-label="Select followed item"
                  className="min-w-0 max-w-full truncate rounded-md border bg-background px-2 py-1.5 text-sm text-foreground"
                  value={active?.id ?? ''}
                  onChange={(event) => setSelectedId(event.target.value)}
                >
                  {active && !selected && selectedId && (
                    <option value={active.id}>{active.title}</option>
                  )}
                  {rows.map((item) => (
                    <option key={item.id} value={item.id}>
                      {item.title}
                    </option>
                  ))}
                </select>
              </label>
              {pageCount > 1 && (
                <div className="flex items-center gap-2 text-xs">
                  <QuietTextAction
                    disabled={page === 1}
                    onClick={() => goToPage(page - 1)}
                  >
                    Previous
                  </QuietTextAction>
                  {page} of {pageCount}
                  <QuietTextAction
                    disabled={page >= pageCount}
                    onClick={() => goToPage(page + 1)}
                  >
                    Next
                  </QuietTextAction>
                </div>
              )}
            </div>
          )}
          {view === 'review' && (!mobile || !active) && (
            <aside
              aria-label={
                view === 'review' ? 'Items needing review' : 'Items you follow'
              }
              className="w-full shrink-0 overflow-y-auto md:w-[32%] md:min-w-56 md:max-w-96 md:border-r"
            >
              {rows.map((item) => (
                <button
                  key={item.id}
                  type="button"
                  aria-pressed={active?.id === item.id}
                  onClick={() => setSelectedId(item.id)}
                  className={cn(
                    'block w-full border-b border-border/70 px-4 py-4 text-left hover:bg-muted/40 sm:px-6',
                    active?.id === item.id &&
                      'bg-muted/55 shadow-[inset_3px_0_0_var(--color-primary)]',
                  )}
                >
                  <span className="block text-xs text-muted-foreground">
                    {reviewAction(item)}
                  </span>
                  <span className="my-1 block text-sm font-medium leading-snug">
                    {item.title}
                  </span>
                  <span className="block text-xs text-muted-foreground">
                    {item.conversations_all
                      ? conversationCount(item.conversations_all) + ' · '
                      : ''}
                    Last seen {timeAgo(item.last_seen_at)}
                  </span>
                </button>
              ))}
              {pageCount > 1 && (
                <div className="flex items-center justify-between p-3 text-xs text-muted-foreground">
                  <QuietTextAction
                    aria-label="Previous page"
                    disabled={page === 1}
                    onClick={() => goToPage(page - 1)}
                  >
                    <ArrowLeft01Icon />
                  </QuietTextAction>
                  {page} of {pageCount}
                  <QuietTextAction
                    aria-label="Next page"
                    disabled={page >= pageCount}
                    onClick={() => goToPage(page + 1)}
                  >
                    <ArrowRight01Icon />
                  </QuietTextAction>
                </div>
              )}
            </aside>
          )}
          {active && (
            <section
              aria-label="Improvement details"
              className="min-w-0 flex-1 overflow-y-auto"
              key={active.id}
            >
              {mobile && view === 'review' && (
                <QuietTextAction
                  className="mx-4 mt-3"
                  onClick={() => setSelectedId(undefined)}
                >
                  <ArrowLeft01Icon />
                  {view === 'review' ? 'Needs review' : 'Following'}
                </QuietTextAction>
              )}
              {detail.isError ? (
                <LoadError onRetry={() => void detail.refetch()} />
              ) : !detail.data ? (
                <Loading />
              ) : (
                <ImprovementDetail
                  gap={detail.data}
                  item={active}
                  following={view === 'following'}
                  wsId={wsId}
                  slug={slug}
                  access={access}
                  moving={move.isPending}
                  onMove={(decision) =>
                    move.mutate({
                      decision,
                      id: active.id,
                      follow: view !== 'following',
                    })
                  }
                  onResolved={() => clearMoved(active.id)}
                  onChanged={refresh}
                />
              )}
            </section>
          )}
        </div>
      )}
    </div>
  )
}
