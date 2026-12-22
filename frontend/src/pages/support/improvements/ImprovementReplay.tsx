import { useEffect, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { QuietPageTitle } from '@/components/design-system/quiet'
import {
  checkImprovement,
  exportImprovementReplay,
  getImprovementReplay,
  previewJobs,
  previewStep,
  type PreviewItem,
  type ReplayMapping,
  type ReplayKind,
  type ReplaySnapshot,
} from '@/lib/services/supportImprovementReplay'
import { RecordLink } from './ImprovementEvidence'

const controls =
  'h-9 rounded-md border bg-background px-3 text-sm text-foreground shadow-sm focus-visible:outline-2 disabled:opacity-50'
const action = `${controls} cursor-pointer hover:bg-muted disabled:cursor-default`
const labels: Record<ReplayMapping['outcome'], string> = {
  unchanged: 'Unchanged',
  split: 'Separate changes',
  combine: 'Combine',
  attach: 'Attach',
  review: 'Needs a decision',
  pending: 'Awaiting comparison',
  excluded: 'Set aside',
}

export default function ImprovementReplay({
  wsId,
  slug,
  canRun,
  onClose,
}: {
  wsId: string
  slug: string
  canRun: boolean
  onClose: () => void
}) {
  const snapshot = useQuery({
    queryKey: ['improvement-replay', wsId, slug],
    queryFn: () => getImprovementReplay(wsId),
    staleTime: 0,
    gcTime: 0,
    retry: false,
    // Surface a failed refresh promptly, including an offline refetch after
    // a paid check. Reconnecting must never resume a paid loop on its own.
    networkMode: 'always',
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  })
  const [kind, setKind] = useState<ReplayKind>('compare')
  const [focused, setFocused] = useState('')
  const [limit, setLimit] = useState('1')
  const [budget, setBudget] = useState('0.10')
  const [running, setRunning] = useState(false)
  const [message, setMessage] = useState('')
  const controlsRef = useRef<HTMLElement>(null)
  const stop = useRef(false)
  const mounted = useRef(true)
  useEffect(() => {
    mounted.current = true
    return () => {
      stop.current = true
      mounted.current = false
    }
  }, [])
  const data = snapshot.data
  const allJobs = data ? previewJobs(data, kind) : []
  const jobs = focused ? allJobs.filter((q) => q.source_id === focused) : allJobs
  const requested = focused ? 1 : Number(limit)
  const count = Math.min(jobs.length, Math.floor(requested))
  const ceiling = Math.floor(Number(budget) * 1_000_000)
  const allowed =
    canRun &&
    !running &&
    !snapshot.isFetching &&
    !snapshot.isError &&
    Number.isInteger(requested) &&
    requested <= 2500 &&
    count > 0 &&
    ceiling >= 10000 &&
    ceiling <= 100_000_000
  async function run() {
    if (!allowed || !data) return
    stop.current = false
    setRunning(true)
    let spent = 0
    let completed = 0
    let deferred = 0
    let consecutive = 0
    const status = (done: boolean) => {
      const progress = done
        ? `${completed} checked`
        : `${completed + deferred} of ${count} checked`
      return `${progress}${deferred ? ` · ${deferred} deferred` : ''} · $${(spent / 1e6).toFixed(4)} used`
    }
    let problem = ''
    setMessage('Checking evidence…')
    try {
      for (const q of jobs.slice(0, count)) {
        if (stop.current) {
          problem = 'Stopped at your request.'
          break
        }
        if (spent >= ceiling) {
          problem = 'Usage limit reached.'
          break
        }
        const result = await checkImprovement(wsId, kind, q, ceiling - spent)
        if (!mounted.current) return
        if (
          result.kind !== kind ||
          result.id !== q.source_id ||
          !result.fingerprint ||
          (kind !== 'baseline' && result.fingerprint !== q.fingerprint)
        ) {
          problem = 'Unexpected receipt. Checks paused. Only confirmed usage is shown.'
          break
        }
        const step = previewStep(result, consecutive)
        spent += step.spent
        consecutive = step.consecutive
        if (!result.error) completed++
        else if (result.error !== 'budget') deferred++
        if (step.problem) {
          problem = step.problem
          break
        }
        setMessage(status(false))
      }
    } catch {
      problem = 'The check was interrupted. Only confirmed usage is shown.'
    } finally {
      if (mounted.current) {
        const confirmed = `${status(true)}.`
        setMessage(`${confirmed} ${problem}`)
        const current = await snapshot.refetch()
        if (mounted.current) {
          if (current.isSuccess && current.data.revision !== data.revision)
            problem += ' The source data changed. Review the refreshed snapshot.'
          if (current.isError || problem) {
            // The final receipt can have been saved after a disconnect.
            // Never leave the original batch allowance armed on a retry.
            setBudget('')
            problem += ' Enter a new usage limit to run more checks.'
          }
          setMessage(`${confirmed} ${problem.trim()}`)
          setRunning(false)
        }
      }
    }
  }

  return (
    <main className="h-full min-h-0 min-w-0 flex-1 overflow-y-auto bg-background text-foreground">
      <div className="mx-auto max-w-[1400px] space-y-6 p-5 md:p-8">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <button
            className="text-sm text-muted-foreground hover:text-foreground"
            onClick={onClose}
          >
            ← Support Improvements
          </button>
          <div className="flex gap-2">
            <button
              className={action}
              disabled={running || snapshot.isFetching}
              onClick={() => void snapshot.refetch()}
            >
              Refresh
            </button>
            {data && (
              <button
                className={action}
                disabled={running || snapshot.isFetching || snapshot.isError}
                onClick={() => exportImprovementReplay(data, slug)}
              >
                Download private report
              </button>
            )}
          </div>
        </div>
        <header>
          <QuietPageTitle>Improvement comparison</QuietPageTitle>
          <p className="mt-1 text-sm text-muted-foreground">
            Private preview for {slug}. No changes to the queue, articles or customer replies.
          </p>
        </header>
        {snapshot.isLoading && <p role="status">Reading accessible conversations…</p>}
        {snapshot.isError && (
          <div className="space-y-2">
            {message && <p role="status">{message}</p>}
            <p role="alert">
              Couldn’t load the latest snapshot. Refresh to see saved checks. Refreshing won’t
              run any checks.
            </p>
          </div>
        )}
        {data && !snapshot.isError && (
          <>
            <Summary data={data} arrivals={kind === 'attach'} />
            {canRun && (
              <section
                ref={controlsRef}
                aria-label="Run checks"
                className="space-y-3 rounded-xl border p-4"
              >
                <div className="flex flex-wrap items-end gap-3">
                  <label className="grid gap-1 text-xs">
                    Check
                    <select
                      className={controls}
                      value={kind}
                      onChange={(e) => {
                        setMessage('')
                        setKind(e.target.value as ReplayKind)
                      }}
                      disabled={running}
                    >
                      <option value="analyze">Analyze requests</option>
                      <option value="compare">Compare existing items</option>
                      <option value="attach">Simulate new conversations</option>
                      <option value="baseline">Check previous prompt</option>
                      <option value="propose">Suggest changes</option>
                    </select>
                  </label>
                  <label className="grid gap-1 text-xs">
                    Number of checks
                    <input
                      className={`${controls} w-28`}
                      type="number"
                      min="1"
                      max="2500"
                      disabled={running || !!focused}
                      value={focused ? 1 : limit}
                      onChange={(e) => setLimit(e.target.value)}
                    />
                  </label>
                  <label className="grid gap-1 text-xs">
                    Usage limit (USD)
                    <input
                      className={`${controls} w-28`}
                      type="number"
                      min="0.01"
                      max="100"
                      step="0.01"
                      disabled={running}
                      value={budget}
                      onChange={(e) => setBudget(e.target.value)}
                    />
                  </label>
                  {running ? (
                    <button
                      className={action}
                      onClick={() => {
                        stop.current = true
                        setMessage('Stopping after the current check…')
                      }}
                    >
                      Stop after this check
                    </button>
                  ) : (
                    <button
                      disabled={!allowed}
                      className="h-9 rounded-md bg-primary px-4 text-sm font-medium text-primary-foreground disabled:opacity-50"
                      onClick={() => void run()}
                    >
                      {count === 1 ? 'Run 1 check' : `Run ${count > 0 ? count : 0} checks`}
                    </button>
                  )}
                  <span className="pb-2 text-sm text-muted-foreground">
                    {jobs.length} available
                  </span>
                </div>
                {focused && (
                  <div className="flex items-center gap-2 text-sm">
                    <span className="min-w-0 truncate">
                      Selected item ·{' '}
                      {[...data.items, ...(data.changes ?? [])].find((i) => i.id === focused)
                        ?.title ?? 'Unavailable'}
                    </span>
                    <button
                      className={action}
                      disabled={running}
                      onClick={() => setFocused('')}
                    >
                      Clear selection
                    </button>
                  </div>
                )}
                {kind === 'attach' && (
                  <p className="text-xs text-muted-foreground">
                    Simulate one conversation at a time against earlier requests. These results
                    are counted separately from proposed combinations.
                  </p>
                )}
                <p className="text-xs text-muted-foreground">
                  The usage limit applies to this run. Checks use the workspace’s AI allowance.
                  Successful results are reused for 48 hours while the evidence stays the same.
                </p>
                {data.retained_usage && (
                  <p className="text-xs text-muted-foreground">
                    Saved usage since {new Date(data.retained_usage.from).toLocaleString()} · $
                    {(data.retained_usage.charged_microusd / 1e6).toFixed(6)} for your{' '}
                    {data.retained_usage.checks} checks, including earlier evidence.
                    {data.retained_usage.unsettled > 0 && (
                      <strong> Some charges still need confirmation.</strong>
                    )}
                  </p>
                )}
                {message && (
                  <p role="status" className="text-sm">
                    {message}
                  </p>
                )}
              </section>
            )}
            <Comparison
              data={data}
              slug={slug}
              arrivals={kind === 'attach'}
              onChoose={
                canRun && !running
                  ? (id) => {
                      setFocused(id)
                      controlsRef.current?.scrollIntoView({ block: 'nearest' })
                      controlsRef.current
                        ?.querySelector('select')
                        ?.focus({ preventScroll: true })
                      setMessage('')
                    }
                  : undefined
              }
            />
          </>
        )}
      </div>
    </main>
  )
}

function Summary({ data, arrivals }: { data: ReplaySnapshot; arrivals: boolean }) {
  const { baseline: b, report: r } = data
  const calls = data.results.flatMap((r) => r.usage ?? [])
  const models = [...new Set(calls.map((c) => c.model).filter(Boolean))]
  const a = data.attachment_report
  const summary = arrivals
    ? [
        ['Open items', b.open],
        ['Cases with candidates', data.arrivals?.length ?? 0],
        ['Simulated attachments', a.attached],
        ['Awaiting comparison', a.pending],
        ['Need a decision', a.unresolved ?? 0],
        ['Separate changes', r.splits ?? 0],
      ]
    : [
        ['Open items', b.open],
        ['Proposed combinations', r.combined],
        ['Awaiting comparison', r.pending],
        ['Need a decision', r.unresolved],
        ['Set aside', r.excluded],
        ['Items after preview', r.remaining],
      ]
  return (
    <section aria-label="Snapshot summary">
      <dl className="grid grid-cols-2 gap-4 rounded-xl border px-5 py-4 sm:grid-cols-3 xl:grid-cols-6">
        {summary.map(([label, value]) => (
          <div key={label}>
            <dt className="text-xs text-muted-foreground">{label}</dt>
            <dd className="mt-1 text-xl font-semibold tabular-nums">{value}</dd>
          </div>
        ))}
      </dl>
      <details className="mt-3 text-sm">
        <summary className="cursor-pointer text-muted-foreground">
          {b.conversations} distinct conversations · {b.known_customers} known customers ·{' '}
          {b.repeat_analyses} repeat analyses
        </summary>
        <div className="mt-2 grid gap-2 text-sm text-muted-foreground">
          <p>
            {b.visible} in Needs review, {b.following} followed, {b.drafts} active drafts,{' '}
            {b.explicit_exclusions} decisions to keep separate.
          </p>
          {b.withheld && b.withheld.spam + b.withheld.merged + b.withheld.missing > 0 && (
            <p>
              Items omitted because a linked conversation is spam ({b.withheld.spam}), merged (
              {b.withheld.merged}) or unavailable ({b.withheld.missing}). No items were deleted.
            </p>
          )}
          <p>
            {b.evidence} evidence records, {b.other_signals} other signals, {b.singletons} items
            with one conversation and {b.missing_vectors} without usable embeddings.
          </p>
          <p>
            {b.queue.pending} possible duplicates · {b.queue.eligible} ready
            {b.queue.needs_review !== undefined && (
              <>
                {' '}
                · {b.queue.in_progress} in progress · {b.queue.waiting} waiting to retry ·{' '}
                {b.queue.needs_review} awaiting human review
              </>
            )}
            . {b.queue.stale} outdated pairs are excluded.
          </p>
          <p>
            {r.splits ?? 0} items contain separate changes, adding {r.additional_items ?? 0}{' '}
            proposed items.
          </p>
          <p>
            {data.attachment_report?.attached ?? 0} simulated attachments ·{' '}
            {data.attachment_report?.pending ?? 0} still to check.
          </p>
          <p>
            {data.analyses.length} eligible for analysis · {data.comparisons?.length ?? 0}{' '}
            shortlists · {data.results.filter((r) => r.escalated).length} second opinions ·{' '}
            {data.results.filter((r) => r.error).length} deferred checks.
          </p>
          <p>
            {calls.length} model calls{models.length ? ` · ${models.join(', ')}` : ''}
          </p>
          <p>
            {data.policy} · {data.revision.slice(0, 10)} ·{' '}
            {new Date(data.captured_at).toLocaleString()}
          </p>
        </div>
      </details>
    </section>
  )
}

function Comparison({
  data,
  slug,
  arrivals,
  onChoose,
}: {
  data: ReplaySnapshot
  slug: string
  arrivals: boolean
  onChoose?: (id: string) => void
}) {
  const [filter, setFilter] = useState('all')
  const [text, setText] = useState('')
  const [selected, setSelected] = useState('')
  const items = new Map([...data.items, ...(data.changes ?? [])].map((item) => [item.id, item]))
  const report = arrivals ? data.attachment_report : data.report
  const parts = new Map<string, ReplayMapping[]>()
  for (const change of report?.changes ?? []) {
    const origin = items.get(change.id)?.origin_id
    if (origin) parts.set(origin, [...(parts.get(origin) ?? []), change])
  }
  const previous = new Map(
    data.results.filter((r) => r.kind === 'baseline').map((r) => [r.id, r]),
  )
  const matches = (report?.mapping ?? [])
    .flatMap((row) => [row, ...(parts.get(row.id) ?? [])])
    .filter((row) => {
      if (
        filter === 'review_pair'
          ? !row.review_target
          : filter !== 'all' && row.outcome !== filter
      )
        return false
      const item = items.get(row.id)
      return (
        item &&
        [item.title, item.facts.request, item.id, item.facts.proposed_change].some((t) =>
          t?.toLowerCase().includes(text.trim().toLowerCase()),
        )
      )
    })
  const active = matches.find((m) => m.id === selected) ?? matches[0]
  const current = items.get(active?.id)
  const targetID = active?.review_target ?? active?.target
  const target = active && targetID !== active.id ? items.get(targetID) : undefined
  const original = items.get(current?.origin_id ?? '')
  const analysis = data.results.find(
    (r) => r.kind === 'analyze' && r.id === (current?.origin_id ?? current?.id),
  )
  const query = (arrivals ? data.arrivals : data.comparisons)?.find(
    (q) => q.source_id === active?.id,
  )
  const assessment = data.results.find(
    (r) => r.kind === (arrivals ? 'attach' : 'compare') && r.id === active?.id,
  )
  const control = !arrivals && active ? previous.get(active.id) : undefined
  const oldChoice = control?.baseline?.decided
    ? items.get(control.baseline.match_id)
    : undefined
  const proposal = data.results.find(
    (r) => r.kind === 'propose' && r.id === active?.id,
  )?.proposal
  return (
    <section aria-label="Inspect evidence">
      <div className="mb-3 flex flex-wrap items-center gap-2">
        <input
          type="search"
          aria-label="Find an improvement"
          value={text}
          onChange={(e) => setText(e.target.value)}
          placeholder="Find an improvement"
          className={controls}
        />
        <select
          aria-label="Filter by outcome"
          value={filter}
          onChange={(e) => setFilter(e.target.value)}
          className={controls}
        >
          <option value="all">All outcomes</option>
          <option value="review_pair">Possible matches for review</option>
          {Object.entries(labels).map(([v, label]) => (
            <option key={v} value={v}>
              {label}
            </option>
          ))}
        </select>
        <span className="text-sm text-muted-foreground">
          {matches.length} {matches.length === 1 ? 'result' : 'results'}
        </span>
      </div>
      {!active || !current ? (
        <p className="py-6 text-sm text-muted-foreground">No matching improvements.</p>
      ) : (
        <div className="grid grid-cols-1 overflow-hidden rounded-xl border lg:grid-cols-[minmax(18rem,36%)_minmax(0,1fr)]">
          <div className="max-h-64 divide-y overflow-y-auto border-b lg:max-h-[65vh] lg:border-r lg:border-b-0">
            {matches.map((row) => (
              <button
                type="button"
                className="block w-full px-4 py-3 text-left hover:bg-muted/50 aria-pressed:bg-muted"
                key={row.id}
                aria-pressed={row.id === active.id}
                onClick={() => setSelected(row.id)}
              >
                {items.get(row.id)?.origin_id && (
                  <span className="block text-xs text-muted-foreground">Proposed part</span>
                )}
                <span className="line-clamp-2 text-sm font-medium">
                  {items.get(row.id)?.title}
                </span>
                <span className="mt-1 block text-xs text-muted-foreground">
                  {row.review_target ? 'Compare these two items' : labels[row.outcome]}
                </span>
              </button>
            ))}
          </div>
          <div
            key={current.id}
            className="min-w-0 space-y-5 overflow-y-auto p-5 text-sm leading-6 [overflow-wrap:anywhere] lg:max-h-[65vh]"
          >
            {original && (
              <button
                type="button"
                className="text-left text-muted-foreground hover:underline"
                onClick={() => {
                  setFilter('all')
                  setText('')
                  setSelected(original.id)
                }}
              >
                Part of {original.title}
              </button>
            )}
            {active.reason && (
              <div className="rounded-lg bg-muted p-3">
                <p className="font-medium">
                  {labels[active.outcome]} · {active.conversations}{' '}
                  {active.conversations === 1 ? 'conversation' : 'conversations'}
                </p>
                <p>{active.reason}</p>
                {active.scope && <p>{active.scope}</p>}
                {active.change && <p className="mt-2">{active.change}</p>}
              </div>
            )}
            {onChoose && (
              <button className={action} onClick={() => onChoose(current.id)}>
                Select for one check
              </button>
            )}
            <Evidence item={current} slug={slug} />
            {analysis?.extraction?.reason && !original && (
              <p className="text-muted-foreground">{analysis.extraction.reason}</p>
            )}
            {analysis?.error && (
              <p>Analysis deferred ({analysis.error}). Check the original evidence.</p>
            )}
            {target && (
              <div className="border-t pt-4">
                <h3 className="mb-1 text-xs font-medium text-muted-foreground">
                  {active.review_target
                    ? 'Compare these requests before deciding'
                    : 'Proposed destination'}
                </h3>
                <Evidence item={target} slug={slug} />
              </div>
            )}
            {current.issues && current.issues.length > 1 && (
              <div className="space-y-2 border-t pt-4">
                <h3 className="font-semibold">Independent changes</h3>
                {parts.has(current.id)
                  ? parts.get(current.id)?.map((part) => (
                      <button
                        type="button"
                        className="block w-full rounded-md border p-3 text-left hover:bg-muted"
                        key={part.id}
                        onClick={() => {
                          setFilter('all')
                          setText('')
                          setSelected(part.id)
                        }}
                      >
                        <span className="block">
                          {items.get(part.id)?.facts.proposed_change}
                        </span>
                        <span className="text-xs text-muted-foreground">
                          {labels[part.outcome]}
                        </span>
                      </button>
                    ))
                  : current.issues.map((issue, i) => (
                      <p key={i}>
                        {issue.change} {issue.conditions}
                      </p>
                    ))}
              </div>
            )}
            {proposal && (
              <div className="space-y-2 border-t pt-4">
                <h3 className="font-semibold">Suggested change</h3>
                <p>{proposal.change}</p>
                <p>{proposal.basis}</p>
                {proposal.unknowns && <p>{proposal.unknowns}</p>}
                <p>{proposal.test}</p>
              </div>
            )}
            {assessment?.error && (
              <p>Comparison deferred ({assessment.error}). No match was accepted.</p>
            )}
            {control && (
              <div className="space-y-2 border-t pt-4">
                <h3 className="font-semibold">Previous prompt</h3>
                {control.error || !control.baseline ? (
                  <p>No valid result was returned.</p>
                ) : !control.baseline.decided ? (
                  <p>The previous prompt was uncertain.</p>
                ) : oldChoice ? (
                  <p>
                    Picked{' '}
                    <RecordLink href={improvementLink(slug, oldChoice)}>
                      {oldChoice.title}
                    </RecordLink>
                    .
                  </p>
                ) : (
                  <p>Found no matching request.</p>
                )}
              </div>
            )}
            {query?.candidates?.length ? (
              <div className="space-y-3 border-t pt-4">
                <h3 className="font-semibold">Candidates</h3>
                {query.candidates.map((c) => {
                  const decision = assessment?.decisions?.find((d) => d.id === c.id)
                  const other = items.get(c.id)
                  return (
                    other && (
                      <details key={c.id} className="rounded-md border px-3 py-2">
                        <summary className="cursor-pointer">
                          {other.title}{' '}
                          {oldChoice?.id === other.id && <span>· Previous choice </span>}
                          <span className="text-muted-foreground">
                            ·{' '}
                            {decision?.verdict ?? (assessment?.error ? 'Deferred' : 'Pending')}
                          </span>
                        </summary>
                        {decision && <p className="my-2">{decision.reason}</p>}
                        <Evidence item={other} slug={slug} />
                      </details>
                    )
                  )
                })}
              </div>
            ) : null}
          </div>
        </div>
      )}
    </section>
  )
}

function improvementLink(slug: string, item: PreviewItem) {
  return `/w/${slug}/support/improvements?${item.following ? 'view=following&' : ''}item=${encodeURIComponent(item.origin_id ?? item.id)}`
}

function Evidence({ item, slug }: { item: PreviewItem; slug: string }) {
  const f = item.facts
  return (
    <div className="space-y-2">
      <h2 className="text-base font-semibold">
        <RecordLink href={improvementLink(slug, item)}>{item.title}</RecordLink>
      </h2>
      {!!(item.drafts || item.follows || item.decisions) && (
        <p className="text-xs text-muted-foreground">
          Protected · {item.drafts ?? 0} drafts · {item.follows ?? 0} follows ·{' '}
          {item.decisions ? 'Prior review' : 'No prior decision'}
        </p>
      )}
      {f.request !== item.title && <p>{f.request}</p>}
      {f.ai_failure && <p>{f.ai_failure}</p>}
      {f.conditions && (
        <p>
          <strong>Applies to</strong> {f.conditions}
        </p>
      )}
      {f.unknowns && (
        <p>
          <strong>Still to verify</strong> {f.unknowns}
        </p>
      )}
      {f.proposed_change && <p className="font-medium">{f.proposed_change}</p>}
      {item.documents?.[0] && f.source && (
        <p>
          {item.issues?.[0]?.source_quote && item.issues.length === 1
            ? 'Published passage in '
            : 'Article to verify · '}
          <RecordLink href={`/w/${slug}/docs/documents/${item.documents[0]}`}>
            {f.source}
          </RecordLink>
        </p>
      )}
      {item.issues?.[0]?.source_quote && item.issues.length === 1 && (
        <blockquote className="border-l-2 pl-3 text-muted-foreground">
          {item.issues[0].source_quote}
        </blockquote>
      )}
      {item.sources?.map((s) => {
        const cited =
          item.citations?.filter((c) => c.conversation_id === s.conversation_id) ?? []
        const last = Math.max(...cited.map((c) => Date.parse(c.customer_at)))
        return (
          <details key={s.conversation_id} className="text-muted-foreground">
            <summary className="cursor-pointer">
              <RecordLink href={`/w/${slug}/support/${s.conversation_id}`}>
                Conversation #{s.display_id}
              </RecordLink>
              {s.customer_at && <> · {new Date(s.customer_at).toLocaleDateString()}</>}
            </summary>
            <div className="my-2 space-y-2 border-l-2 pl-3">
              {s.warning && <p>{s.warning}</p>}
              {cited.length > 1 && Number.isFinite(last) && (
                <p className="text-xs">
                  Based on {cited.length} customer messages through{' '}
                  {new Date(last).toLocaleString()}.
                </p>
              )}
              {s.question && (
                <p>
                  <strong>Customer</strong> {s.question}
                </p>
              )}
              {s.ai_answer && (
                <p>
                  <strong>AI</strong> {s.ai_answer}
                </p>
              )}
              {s.answer && (
                <p>
                  <strong>Teammate</strong> {s.answer}
                </p>
              )}
            </div>
          </details>
        )
      })}
    </div>
  )
}
