import { lazy, Suspense, useEffect, useRef } from 'react'
import { Navigate } from '@tanstack/react-router'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import {
  QuietPageHeader,
  QuietTextAction,
} from '@/components/design-system/quiet'
import { Tabs, TabsList, TabsTrigger, TabsContent } from '@/components/ui/tabs'
import { useWorkspaceAccess } from '@/hooks/queries/useSession'
import { useIsMobile } from '@/hooks/use-mobile'
import { useTitle } from '@/hooks/useTitle'
import { useAuthStore } from '@/stores/authStore'
import { useWorkspaceStore } from '@/stores/workspaceStore'
import {
  ArrowLeft01Icon,
  ArrowRight01Icon,
  Search01Icon,
  BulbIcon,
} from '@/lib/icons'
import { ImprovementClock } from './ImprovementTime'
import { ImprovementAnalysis } from './ImprovementAnalysis'
import { ImprovementFilters, ImprovementRow } from './ImprovementFilters'
import './improvements.css'
import {
  improvementPageSize,
  supportImprovementsService as service,
  type ImprovementView,
  type ImprovementLocation,
} from '@/lib/services/supportImprovementsService'
import type { WorkspaceAccess } from '@/lib/types'
import { ImprovementDetail } from './ImprovementDetail'

const views = {
  needs_action: {
    label: 'Needs action',
    empty: 'No improvements need action.',
  },
  resolved: {
    label: 'Resolved',
    empty: 'No improvements have been resolved yet.',
  },
  ignored: { label: 'Ignored', empty: 'No improvements have been ignored.' },
  following: {
    label: 'Following',
    empty: 'Items you follow will appear here.',
  },
} as const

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
  const canReview =
    !access.isError &&
    !!workspace &&
    !!access.data?.can_review_support_improvements &&
    access.data.membership.user_id === userId &&
    access.data.permissions.includes('support.read')
  useTitle(canReview ? 'Support Improvements' : 'Support')
  if (access.isError)
    return (
      <LoadError
        message="Couldn’t check your access."
        onRetry={() => void access.refetch()}
      />
    )
  if (!workspace || !access.data) return <Loading />
  if (!canReview) {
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
      Loading…
    </p>
  )
}

function LoadError({
  onRetry,
  message = 'Couldn’t load improvements.',
}: {
  onRetry: () => void
  message?: string
}) {
  return (
    <div role="alert" className="p-6 text-sm">
      {message} <QuietTextAction onClick={onRetry}>Try again</QuietTextAction>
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
  const view: ImprovementView = search.view ?? 'needs_action'
  const page = search.page ?? 1
  const selectedId = search.item
  const setSelectedId = (id?: string) => onNavigate({ ...search, item: id })
  const mobile = useIsMobile()
  const client = useQueryClient()
  const prefix = ['support-improvements', wsId, access.membership.user_id]
  const lists = [...prefix, 'list']
  const filters =
    view === 'following'
      ? {}
      : {
          q: search.q,
          category: search.category,
          work: search.work,
          sort: search.sort,
        }
  const list = useQuery({
    queryKey: [...lists, view, page, filters],
    queryFn: () => service.list(wsId, view, page, undefined, filters),
    refetchOnWindowFocus: 'always',
  })
  const rows = list.data?.items ?? []
  // A shared link can refer to an item on any page. Recheck membership in
  // this view before displaying the item or enabling its actions.
  const selected = rows.find((row) => row.id === selectedId)
  const offPage = useQuery({
    queryKey: [...lists, view, 'selected', selectedId, filters],
    queryFn: () => service.list(wsId, view, 1, selectedId, filters),
    refetchOnWindowFocus: 'always',
    enabled: list.isSuccess && !!selectedId && !selected,
    retry: false,
  })
  const active = selectedId
    ? (selected ?? offPage.data?.items.find((row) => row.id === selectedId))
    : mobile && view !== 'following'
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
        { ...search, page: pageCount === 1 ? undefined : pageCount },
        true,
      )
  }, [list.isSuccess, page, pageCount, search, selectedId, onNavigate])
  const detail = useQuery({
    queryKey: [...prefix, 'item', active?.id],
    queryFn: () => service.detail(wsId, active!.id),
    enabled: !!active,
    // Docs and task links open in a separate tab. Re-read their native state on return.
    refetchOnWindowFocus: 'always',
    refetchOnMount: 'always',
  })
  const refresh = () => client.invalidateQueries({ queryKey: prefix })
  const unfollow = useMutation({
    mutationFn: (id: string) => service.follow(wsId, id, false),
    onSuccess: async (_, id) => {
      clearMoved(id)
      await client.invalidateQueries({ queryKey: lists })
      toast.success('Stopped following this item')
    },
    onError: () => toast.error('Couldn’t update Following. Try again.'),
  })
  const goToPage = (n: number) =>
    onNavigate({ ...search, item: undefined, page: n === 1 ? undefined : n })
  const update = (patch: ImprovementLocation) =>
    onNavigate({ ...search, ...patch, item: undefined, page: undefined }, true)
  const filtered = !!(
    search.q?.trim() ||
    search.category?.length ||
    search.work?.length
  )
  const counts = list.data?.counts
  const emptyWorkspace = counts && !Object.values(counts).some(Boolean)
  const following = view === 'following'
  const nav = (
    <TabsList
      variant="quiet"
      aria-label="Improvement views"
      className={following ? 'px-5' : 'navtabs'}
    >
      {(['needs_action', 'resolved', 'ignored'] as const).map((key) => (
        <TabsTrigger key={key} value={key}>
          <span>{views[key].label}</span>
          {counts && <span className="tabn">{counts[key]}</span>}
        </TabsTrigger>
      ))}
      {following && <TabsTrigger value="following">Following</TabsTrigger>}
    </TabsList>
  )
  const issue = active && (
    <section
      aria-label="Improvement details"
      className="detail"
      key={active.id}
    >
      {mobile && !following && (
        <QuietTextAction
          className="mx-4 mt-3"
          onClick={() => setSelectedId(undefined)}
        >
          <ArrowLeft01Icon />
          {views[view].label}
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
          moving={unfollow.isPending}
          onUnfollow={() => unfollow.mutate(active.id)}
          onDecision={() => clearMoved(active.id)}
          onChanged={refresh}
        />
      )}
    </section>
  )
  const listError = list.isError ? (
    <LoadError onRetry={() => void list.refetch()} />
  ) : list.isPending ? (
    <Loading />
  ) : null
  const unavailable = !!selectedId && !selected && !active
  const notice =
    unavailable &&
    (offPage.isPending ? (
      <Loading />
    ) : offPage.isError ? (
      <LoadError onRetry={() => void offPage.refetch()} />
    ) : (
      <p role="status" className="px-6 py-10 text-sm text-muted-foreground">
        This item is no longer available in this view.{' '}
        <QuietTextAction onClick={() => onNavigate({})}>
          Back to Needs action
        </QuietTextAction>
      </p>
    ))
  const visibleList = !mobile || (!active && !unavailable)
  return (
    <ImprovementClock>
      <Tabs
        className="impr-page"
        value={view}
        onValueChange={(key) =>
          onNavigate({
            ...filters,
            view: key === 'resolved' || key === 'ignored' ? key : undefined,
          })
        }
      >
        <QuietPageHeader
          variant="shell"
          title="Support Improvements"
          description="See what AI couldn’t resolve and how to fix it."
          className="impr-header"
          actions={
            <ImprovementAnalysis
              slug={slug}
              wsId={wsId}
              userId={access.membership.user_id}
              canRebuild={
                access.permissions.includes('support.edit') &&
                ['admin', 'owner'].includes(access.membership.role)
              }
              onRebuilt={() => {
                onNavigate({})
                void refresh()
              }}
            />
          }
        />
        {following ? (
          <>
            {nav}
            <TabsContent value="following" className="min-h-0 flex flex-col">
              {listError || notice || (
                <>
                  {view === 'following' && total > 1 && (
                    <div className="flex shrink-0 flex-wrap items-center justify-between gap-3 border-b bg-muted/20 px-4 py-2 sm:px-7">
                      <label className="flex min-w-0 max-w-full items-center gap-3 text-xs text-muted-foreground">
                        Following
                        <select
                          aria-label="Select followed item"
                          className="min-w-0 max-w-full truncate rounded-md border bg-background px-2 py-1.5 text-sm text-foreground"
                          value={active?.id ?? ''}
                          onChange={(event) =>
                            setSelectedId(event.target.value)
                          }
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

                  {issue ?? (
                    <p className="p-6 text-sm text-muted-foreground">
                      {views.following.empty}
                    </p>
                  )}
                </>
              )}
            </TabsContent>
          </>
        ) : (
          <>
            {visibleList && (
              <ImprovementFilters search={search} onChange={update} />
            )}
            <div className={mobile ? 'columns mobile' : 'columns'}>
              {visibleList && (
                <aside aria-label={views[view].label} className="queue">
                  <div className="toolbar">{nav}</div>
                  <TabsContent
                    value={view}
                    key={JSON.stringify([view, page, filters])}
                    className="rows"
                    onKeyDown={(e) => {
                      if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp') return
                      const buttons = Array.from(
                        e.currentTarget.querySelectorAll<HTMLButtonElement>(
                          'button.row',
                        ),
                      )
                      const index = buttons.indexOf(
                        e.target as HTMLButtonElement,
                      )
                      if (index < 0) return
                      e.preventDefault()
                      const next = index + (e.key === 'ArrowDown' ? 1 : -1)
                      if (buttons[next]) {
                        buttons[next].focus()
                        if (!mobile)
                          onNavigate({ ...search, item: rows[next].id }, true)
                      }
                    }}
                  >
                    {listError ||
                      (rows.length ? (
                        rows.map((item) => (
                          <button
                            type="button"
                            className={
                              'row' + (item.id === active?.id ? ' current' : '')
                            }
                            key={item.id}
                            aria-pressed={item.id === active?.id}
                            onClick={() => setSelectedId(item.id)}
                          >
                            <ImprovementRow item={item} />
                          </button>
                        ))
                      ) : (
                        <div role="status" className="impr-empty">
                          {filtered ? <Search01Icon /> : <BulbIcon />}
                          <h2>
                            {filtered
                              ? 'No matching improvements'
                              : emptyWorkspace
                                ? 'No improvements yet'
                                : views[view].empty}
                          </h2>
                          {filtered ? (
                            <>
                              <p>
                                {emptyWorkspace
                                  ? 'Try another search or remove a filter.'
                                  : 'Check the other tabs for matches.'}
                              </p>
                              <QuietTextAction
                                onClick={() =>
                                  update({
                                    work: undefined,
                                    category: undefined,
                                    q: undefined,
                                  })
                                }
                              >
                                Clear search and filters
                              </QuietTextAction>
                            </>
                          ) : emptyWorkspace ? (
                            <p>
                              Improvements will appear here after Helpin
                              analyzes customer conversations.
                            </p>
                          ) : view !== 'needs_action' ? (
                            <QuietTextAction onClick={() => onNavigate({})}>
                              Back to Needs action
                            </QuietTextAction>
                          ) : null}
                        </div>
                      ))}
                  </TabsContent>
                  {total > 0 && (
                    <div className="pager">
                      <span aria-live="polite">
                        {total} improvement{total === 1 ? '' : 's'}
                      </span>
                      {pageCount > 1 && (
                        <div>
                          <button
                            aria-label="Previous page"
                            type="button"
                            disabled={page === 1}
                            onClick={() => goToPage(page - 1)}
                          >
                            <ArrowLeft01Icon />
                          </button>
                          Page {page} of {pageCount}
                          <button
                            aria-label="Next page"
                            type="button"
                            disabled={page >= pageCount}
                            onClick={() => goToPage(page + 1)}
                          >
                            <ArrowRight01Icon />
                          </button>
                        </div>
                      )}
                    </div>
                  )}
                </aside>
              )}
              {notice || issue}
            </div>
          </>
        )}
      </Tabs>
    </ImprovementClock>
  )
}
