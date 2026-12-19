import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import {
  QuietPrimaryAction,
  QuietTextAction,
} from '@/components/design-system/quiet'
import { QuietDropdown } from '@/components/design-system/quiet-dropdown'
import { ArrowDown01Icon } from '@/lib/icons'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import {
  supportImprovementsService as service,
  type RebuildAction,
  type RebuildRun,
} from '@/lib/services/supportImprovementsService'
import { Stamp } from './ImprovementTime'
import { RebuildEvidence } from './RebuildEvidence'
import { RecordLink } from './ImprovementEvidence'

const actionLabels = {
  add: 'Add to Needs action',
  archive: 'Archive old item',
  keep: 'Keep existing item',
  attach: 'Link to existing item',
  resolved: 'Keep resolved',
  ignored: 'Keep ignored',
}

const failures: Record<string, string> = {
  allowance:
    'The workspace has reached its AI allowance. Resume when more usage is available.',
  disabled: 'Analysis is disabled for this workspace.',
  configuration: 'Check the AI model configuration before resuming.',
  worker: 'The background worker couldn’t start. Try resuming the rebuild.',
}

const isRunning = (run?: RebuildRun | null) =>
  run && ['queued', 'analyzing', 'reconciling'].includes(run.status)

function count(n: number, singular: string, plural = singular + 's') {
  return n.toLocaleString() + ' ' + (n === 1 ? singular : plural)
}

function summary(run: RebuildRun) {
  return (
    'Needs action will have ' +
    count(run.preserved + run.added, 'item') +
    '. ' +
    count(run.retired, 'old item') +
    ' will be archived. Existing tasks, drafts, and decisions stay in place.'
  )
}

type Confirmation = 'apply' | 'undo' | 'discard'
function rebuildHeader(
  run: RebuildRun | null | undefined,
  confirming: Confirmation | null,
) {
  if (!run)
    return [
      'Rebuild improvements',
      'Reanalyze eligible customer conversations from oldest to newest using the current AI and knowledge base.',
    ]
  if (confirming === 'discard')
    return [
      'Discard this rebuild?',
      'Saved progress will be removed. The current queue will stay as it is.',
    ]
  if (confirming === 'undo')
    return [
      'Restore the previous queue?',
      'This will restore the queue from before the rebuild. Undo is available only while the result is unchanged.',
    ]
  if (confirming === 'apply') return ['Apply this rebuild?', summary(run)]
  switch (run.status) {
    case 'ready':
      return [
        'Review the rebuilt queue',
        'Review what will change before replacing Needs action. Your current queue is still live.',
      ]
    case 'failed':
      return [
        'Rebuild paused',
        failures[run.failure ?? ''] ??
          'A check couldn’t finish. Completed analyses are saved. The current queue is unchanged.',
      ]
    case 'applied':
      return [
        'Rebuild applied',
        'The updated queue is live for this workspace.',
      ]
    default:
      return [
        'Rebuilding improvements',
        'You can close this window. Come back here to review the results before anything changes.',
      ]
  }
}

const sections: Record<string, string> = {
  all: 'All changes',
  findings: 'Rebuilt improvements',
  archive: 'Items to archive',
  keep: 'Items to keep',
}

export function ImprovementRebuild({
  wsId,
  slug,
  userId,
  onClose,
  onRebuilt,
}: {
  wsId: string
  slug: string
  userId: string
  onClose: () => void
  onRebuilt: () => void
}) {
  const client = useQueryClient()
  const prefix = ['improvement-rebuild', wsId, userId]
  const [page, setPage] = useState(1)
  const [section, setSection] = useState('all')
  const [confirming, setConfirming] = useState<Confirmation | null>(null)
  const [startAgain, setStartAgain] = useState(false)
  const preview = useQuery({
    queryKey: [...prefix, section, page],
    queryFn: () =>
      service.rebuildPreview(wsId, page, section === 'all' ? '' : section),
    refetchInterval: (q) => {
      const current = q.state.data
      if (isRunning(current?.run)) return 4000
      return current?.run?.status === 'ready' && !current.outdated
        ? 30_000
        : false
    },
    staleTime: 0,
    enabled: !confirming,
    retry: 1,
    gcTime: 0,
  })
  const run = preview.data?.run
  const change = useMutation({
    mutationFn: ({
      action,
      current,
    }: {
      action: RebuildAction
      current?: RebuildRun | null
    }) => service.changeRebuild(wsId, action, current),
    onSuccess: async (_, { action }) => {
      setConfirming(null)
      setStartAgain(false)
      setPage(1)
      setSection('all')
      if (action === 'undo' || action === 'apply') {
        onRebuilt()
        toast.success(
          action === 'apply'
            ? 'Improvements rebuilt'
            : 'Previous queue restored',
        )
      }
      if (action === 'discard' || action === 'undo') {
        onClose()
        return
      }
      await client.invalidateQueries({ queryKey: prefix })
    },
    onError: async () => {
      setConfirming(null)
      await client.invalidateQueries({ queryKey: prefix })
    },
  })
  const busy = change.isPending || preview.isFetching
  const send = (action: RebuildAction) =>
    change.mutate({ action, current: run })
  const initial = !run || startAgain
  const ready = run?.status === 'ready'
  const outdated = ready && preview.data?.outdated
  const failed = run?.status === 'failed'
  const running = isRunning(run)
  const checking =
    run?.status === 'reconciling' ||
    (failed && run.processed === run.total && run.groups > 0)
  const pages = Math.max(1, Math.ceil((preview.data?.total ?? 0) / 20))
  const progress = run && (checking ? run.compared : run.processed)
  const total = run && (checking ? run.groups : run.total)
  const hasChanges = run && run.groups + run.retired > 0
  const [title, description] = rebuildHeader(initial ? null : run, confirming)
  async function reviewBeforeApproval() {
    const refreshed = await preview.refetch()
    const current = refreshed.data?.run
    if (
      refreshed.isSuccess &&
      !refreshed.data.outdated &&
      current?.status === 'ready' &&
      current.id === run?.id &&
      current.generation === run.generation
    )
      setConfirming('apply')
  }
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !change.isPending) onClose()
      }}
    >
      <DialogContent className="flex max-h-[90dvh] flex-col gap-4 overflow-y-auto sm:max-w-[640px]">
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
          <DialogDescription>
            {preview.isPending
              ? 'Checking for a previous rebuild…'
              : preview.isError
                ? 'Couldn’t load the rebuild status.'
                : outdated && !confirming
                  ? 'The queue or its source conversations changed after this comparison.'
                  : description}
          </DialogDescription>
        </DialogHeader>
        {preview.isError ? (
          <Button variant="outline" onClick={() => void preview.refetch()}>
            Retry
          </Button>
        ) : (
          preview.data &&
          !confirming &&
          (initial ? (
            <div className="space-y-2 border-y py-4 text-sm">
              <p>
                AI will group reports that need the same fix and check them
                against existing work, resolved issues, and ignored issues.
              </p>
              <p className="text-muted-foreground">
                This uses AI and can take time. Resolved conversations and
                conversations quiet for seven days are eligible. You’ll review
                the results before applying them.
              </p>
            </div>
          ) : outdated ? (
            <div role="alert" className="space-y-1 border-y py-4 text-sm">
              <p className="font-medium text-quiet-accent">
                This preview is out of date
              </p>
              <p className="leading-relaxed text-quiet-text-secondary">
                Refresh the comparison to see current totals and review the
                changes. This reuses the saved analysis and leaves Needs action
                unchanged.
              </p>
            </div>
          ) : running || failed ? (
            <div
              className="space-y-2 border-y py-4 text-sm"
              role="status"
              aria-live="polite"
            >
              <p className="font-medium">
                {run.status === 'queued'
                  ? 'Finding eligible conversations…'
                  : checking
                    ? 'Comparing with existing work'
                    : 'Analyzing customer exchanges'}
              </p>
              {!!total && (
                <>
                  <progress
                    className="block h-1.5 w-full accent-primary"
                    value={progress ?? 0}
                    max={total}
                  />
                  <p>
                    {checking
                      ? count(progress ?? 0, 'report') + ' checked'
                      : count(progress ?? 0, 'exchange') + ' processed'}{' '}
                    · {count(total - (progress ?? 0), 'remaining', 'remaining')}
                  </p>
                </>
              )}
              <p className="text-xs text-muted-foreground">
                A reopened conversation can contain more than one exchange.
              </p>
              <p className="text-xs text-muted-foreground">
                Last update <Stamp at={run.updated_at} />
              </p>
            </div>
          ) : (
            <>
              <div className="shrink-0 border-y py-3 text-sm tabular-nums">
                <p className="font-medium">
                  {ready
                    ? 'Needs action after approval'
                    : 'Needs action after rebuilding'}{' '}
                  · {count(run.preserved + run.added, 'item')}
                </p>
                <p className="mt-1 text-muted-foreground">
                  {run.added.toLocaleString()} new ·{' '}
                  {run.preserved.toLocaleString()} kept ·{' '}
                  {run.retired.toLocaleString()} archived
                </p>
                {run.groups > run.added && (
                  <p className="mt-1 text-xs">
                    {count(run.groups - run.added, 'match', 'matches')} linked
                    to existing improvements
                  </p>
                )}
                {run.excluded > 0 && (
                  <p className="mt-1 text-xs">
                    {count(run.excluded, 'exchange')} left out because the
                    source changed.
                  </p>
                )}
              </div>
              {ready &&
                (!hasChanges ? (
                  <p className="text-sm">No changes to apply.</p>
                ) : (
                  <>
                    {run.groups + run.retired + run.preserved > 20 && (
                      <div className="flex items-center justify-between gap-2">
                        <QuietDropdown
                          label="Filter proposed changes"
                          searchMode="off"
                          selected={[section]}
                          options={Object.entries(sections).map(
                            ([value, label]) => ({ value, label }),
                          )}
                          onSelect={(value) => {
                            setSection(value)
                            setPage(1)
                          }}
                          trigger={
                            <Button variant="outline" size="sm">
                              {sections[section]}
                              <ArrowDown01Icon aria-hidden="true" />
                            </Button>
                          }
                        />
                        <span className="text-xs text-muted-foreground">
                          {count(preview.data.total, 'result')}
                        </span>
                      </div>
                    )}
                    <ul
                      className="min-h-24 divide-y overflow-y-auto"
                      aria-label="Proposed changes"
                      key={`${run.id}-${run.generation}-${section}-${page}`}
                    >
                      {preview.data.items.map((item) => (
                        <li
                          key={item.id}
                          className="py-3 first:pt-0 [overflow-wrap:anywhere]"
                        >
                          <div className="mb-1 flex flex-wrap items-center gap-x-2 text-xs">
                            <span className="font-medium">
                              {actionLabels[item.action]}
                            </span>
                            {item.matched_id && (
                              <RecordLink
                                href={`/w/${slug}/support/improvements?item=${item.matched_id}${item.action === 'resolved' || item.action === 'ignored' ? '&view=' + item.action : ''}`}
                              >
                                {item.matched_title || 'Open improvement'}
                              </RecordLink>
                            )}
                          </div>
                          <p className="break-words text-sm font-medium">
                            {item.title}
                          </p>
                          {item.reason && (
                            <p className="mt-1 break-words text-xs leading-relaxed text-muted-foreground">
                              {item.reason}
                            </p>
                          )}
                          <RebuildEvidence
                            wsId={wsId}
                            userId={userId}
                            slug={slug}
                            run={run}
                            item={item}
                          />
                        </li>
                      ))}
                    </ul>
                    {pages > 1 && (
                      <div className="flex items-center justify-between border-t pt-2 text-xs">
                        <Button
                          variant="outline"
                          size="sm"
                          disabled={busy || page <= 1}
                          onClick={() => setPage(page - 1)}
                        >
                          Previous
                        </Button>
                        <span>
                          Page {page} of {pages}
                        </span>
                        <Button
                          variant="outline"
                          size="sm"
                          disabled={busy || page >= pages}
                          onClick={() => setPage(page + 1)}
                        >
                          Next
                        </Button>
                      </div>
                    )}
                  </>
                ))}
              {run.status === 'applied' && (
                <p className="text-xs text-muted-foreground">
                  Applied <Stamp at={run.updated_at} />. You can undo this
                  rebuild while the queue is unchanged.
                </p>
              )}
            </>
          ))
        )}
        {change.isError && (
          <p role="alert" className="text-sm text-destructive">
            {change.error.message}
          </p>
        )}
        {!preview.isError && preview.data && (
          <DialogFooter className="shrink-0 flex-wrap gap-2">
            {confirming ? (
              <>
                <Button
                  variant="outline"
                  disabled={busy}
                  onClick={() => setConfirming(null)}
                >
                  Back
                </Button>
                <QuietPrimaryAction
                  disabled={busy}
                  onClick={() => send(confirming)}
                >
                  {confirming === 'apply'
                    ? 'Confirm replacement'
                    : confirming === 'discard'
                      ? 'Discard rebuild'
                      : 'Restore queue'}
                </QuietPrimaryAction>
              </>
            ) : initial ? (
              <>
                <Button
                  variant="outline"
                  onClick={() =>
                    startAgain ? setStartAgain(false) : onClose()
                  }
                >
                  Cancel
                </Button>
                <QuietPrimaryAction
                  disabled={busy}
                  onClick={() => send('start')}
                >
                  Start preview
                </QuietPrimaryAction>
              </>
            ) : run.status === 'applied' ? (
              <>
                <QuietTextAction
                  disabled={busy}
                  onClick={() => setStartAgain(true)}
                >
                  New rebuild
                </QuietTextAction>
                <Button
                  variant="outline"
                  disabled={busy}
                  onClick={() => setConfirming('undo')}
                >
                  Undo rebuild
                </Button>
                <QuietPrimaryAction onClick={onClose}>Done</QuietPrimaryAction>
              </>
            ) : (
              <>
                <QuietTextAction
                  disabled={change.isPending}
                  onClick={() => setConfirming('discard')}
                >
                  Discard
                </QuietTextAction>
                {ready && !outdated && (
                  <Button
                    variant="outline"
                    disabled={busy}
                    onClick={() => send('refresh')}
                  >
                    Refresh comparison
                  </Button>
                )}
                {outdated ? (
                  <QuietPrimaryAction
                    disabled={busy}
                    onClick={() => send('refresh')}
                  >
                    Refresh comparison
                  </QuietPrimaryAction>
                ) : ready && hasChanges ? (
                  <QuietPrimaryAction
                    disabled={busy}
                    onClick={() => void reviewBeforeApproval()}
                  >
                    Apply rebuild
                  </QuietPrimaryAction>
                ) : failed ? (
                  <QuietPrimaryAction
                    disabled={busy}
                    onClick={() => send('resume')}
                  >
                    Resume rebuild
                  </QuietPrimaryAction>
                ) : (
                  <Button variant="outline" onClick={onClose}>
                    Close
                  </Button>
                )}
              </>
            )}
          </DialogFooter>
        )}
      </DialogContent>
    </Dialog>
  )
}
