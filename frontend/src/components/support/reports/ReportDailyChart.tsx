import { useState, type KeyboardEvent } from 'react'
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@/components/ui/tooltip'
import type { SupportReportDay } from '@/lib/supportReportTypes'
import { formatReportDuration } from '@/lib/supportReportFormat'
import { cn } from '@/lib/utils'
import { ReportSection } from './ReportLayout'

function shortDate(date: string): string {
  const [year, month, day] = date.split('-').map(Number)
  return new Date(year, month - 1, day).toLocaleDateString(undefined, { month: 'short', day: 'numeric' })
}

function DayStats({ day }: { day: SupportReportDay }) {
  const rows: [string, string][] = [
    ['Created', String(day.conversations_created)],
    ['Resolved', String(day.conversations_resolved)],
    ['Resolved by AI', String(day.resolved_by_ai)],
    ['First response (team)', formatReportDuration(day.median_first_human_response_seconds)],
  ]
  return (
    <>
      <div className="font-semibold">{shortDate(day.date)}</div>
      <dl className="grid grid-cols-[auto_auto] gap-x-4 gap-y-0.5" data-testid="report-day-stats">
        {rows.map(([label, value]) => (
          <div key={label} className="contents">
            <dt className="opacity-70">{label}</dt>
            <dd className="text-right tabular-nums">{value}</dd>
          </div>
        ))}
      </dl>
    </>
  )
}

function chartCeiling(peak: number) {
  const magnitude = 10 ** Math.floor(Math.log10(Math.max(1, peak)))
  const step = [1, 2, 4, 5, 8, 10].find((factor) => factor * magnitude >= peak) ?? 10
  return step * magnitude
}

function ChartLegend() {
  return (
    <div className="flex items-center gap-4 text-quiet-text-secondary">
      <span className="inline-flex items-center gap-1.5"><span className="size-2 rounded-[2px] bg-quiet-text-secondary" />Created</span>
      <span className="inline-flex items-center gap-1.5"><span className="size-2 rounded-[2px] bg-quiet-positive" />Resolved</span>
    </div>
  )
}

export function ReportDailyChart({ days }: { days: SupportReportDay[] }) {
  const [active, setActive] = useState<number | null>(null)
  const [focusDay, setFocusDay] = useState(0)
  const peak = Math.max(0, ...days.map((day) => Math.max(day.conversations_created, day.conversations_resolved)))
  const ceiling = chartCeiling(peak)
  const ticks = ceiling > 1 ? [ceiling, Math.floor(ceiling / 2), 0] : [1, 0]
  const gridTemplateColumns = `repeat(${days.length}, minmax(0, 1fr))`
  const labelStep = Math.max(1, Math.ceil(days.length / 8))

  function moveFocus(event: KeyboardEvent<HTMLButtonElement>, index: number) {
    const next = { ArrowRight: index + 1, ArrowLeft: index - 1, Home: 0, End: days.length - 1 }[event.key]
    if (next === undefined) return
    event.preventDefault()
    const buttons = event.currentTarget.parentElement?.querySelectorAll('button')
    buttons?.[Math.max(0, Math.min(next, days.length - 1))]?.focus()
  }

  return (
    <ReportSection title="Conversations per day" detail={peak > 0 && <ChartLegend />}>
      {peak === 0 ? (
        <p className="text-sm text-quiet-text-tertiary">No conversations were created or resolved in this period.</p>
      ) : (
        <div className="overflow-x-auto pb-1 pt-2">
          <div className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-2" style={{ minWidth: days.length * 10 + 32 }}>
            <div className="relative min-w-5 text-right text-[11px] tabular-nums text-quiet-text-tertiary" aria-hidden="true">
              {ticks.map((tick) => <span key={tick} className="absolute right-0 translate-y-1/2" style={{ bottom: `${100 * tick / ceiling}%` }}>{tick.toLocaleString()}</span>)}
            </div>
            <div className="relative h-40 min-w-0 @2xl:h-48">
              {ticks.map((tick) => (
                <div key={tick} aria-hidden="true" className="pointer-events-none absolute inset-x-0 border-t border-quiet-divider-light" style={{ bottom: `${100 * tick / ceiling}%` }} />
              ))}
              <TooltipProvider delayDuration={0}>
                <div
                  role="group"
                  aria-label="Conversations created and resolved per day"
                  className="relative grid h-full"
                  style={{ gridTemplateColumns }}
                  onPointerLeave={(event) => {
                    if (event.pointerType === 'mouse' && !event.currentTarget.contains(document.activeElement)) setActive(null)
                  }}
                >
                  {days.map((day, index) => (
                    <Tooltip key={day.date} open={active === index}>
                      <TooltipTrigger asChild>
                        <button
                          type="button"
                          className={cn('flex h-full min-w-0 items-end justify-center gap-px px-px focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-quiet-text-secondary', active === index && 'bg-quiet-hover')}
                          tabIndex={index === Math.min(focusDay, days.length - 1) ? 0 : -1}
                          onPointerEnter={(event) => { if (event.pointerType === 'mouse') setActive(index) }}
                          onClick={() => setActive(index)}
                          onFocus={() => { setFocusDay(index); setActive(index) }}
                          onBlur={() => setActive(null)}
                          onKeyDown={(event) => moveFocus(event, index)}
                          aria-label={`${shortDate(day.date)}, ${day.conversations_created} created, ${day.conversations_resolved} resolved`}
                          data-testid="report-day"
                        >
                          <span className="w-1/2 max-w-3 rounded-t-[2px] bg-quiet-text-secondary" style={{ height: `${100 * day.conversations_created / ceiling}%`, minHeight: day.conversations_created ? 1 : 0 }} />
                          <span className="w-1/2 max-w-3 rounded-t-[2px] bg-quiet-positive" style={{ height: `${100 * day.conversations_resolved / ceiling}%`, minHeight: day.conversations_resolved ? 1 : 0 }} />
                        </button>
                      </TooltipTrigger>
                      <TooltipContent
                        side="top"
                        sideOffset={4}
                        onEscapeKeyDown={() => setActive(null)}
                        onPointerDownOutside={() => setActive(null)}
                        className="flex-col items-stretch gap-1 py-2"
                      >
                        <DayStats day={day} />
                      </TooltipContent>
                    </Tooltip>
                  ))}
                </div>
              </TooltipProvider>
            </div>
            <div aria-hidden="true" className="col-start-2 grid text-[11px] whitespace-nowrap text-quiet-text-tertiary" style={{ gridTemplateColumns }}>
              {days.map((day, index) => (
                <span key={day.date} className={cn('relative h-4', index % (labelStep * 2) !== 0 && 'invisible @2xl:visible')}>
                  {index % labelStep === 0 && index < days.length - labelStep / 2 && <span className={index === 0 ? '' : 'absolute left-1/2 -translate-x-1/2'}>{shortDate(day.date)}</span>}
                </span>
              ))}
            </div>
          </div>
        </div>
      )}
    </ReportSection>
  )
}
