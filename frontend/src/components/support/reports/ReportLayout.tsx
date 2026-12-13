import { useState, type ComponentProps, type ReactNode } from 'react'
import { Table, TableCell, TableHead } from '@/components/ui/table'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { HelpCircleIcon } from '@/lib/icons'
import { formatReportShare, type ReportTrend } from '@/lib/supportReportFormat'
import { cn } from '@/lib/utils'

export function ReportSection({ title, detail, inlineDetail, children }: { title: string; detail?: ReactNode; inlineDetail?: boolean; children: ReactNode }) {
  return (
    <section className="min-w-0">
      <div className={cn('mb-4 flex flex-wrap items-baseline gap-x-4 gap-y-1', !inlineDetail && 'justify-between')}>
        <h2 className="text-[17px] font-semibold tracking-[-0.018em] text-quiet-text-primary">{title}</h2>
        {detail && <div className="text-xs text-quiet-text-tertiary">{detail}</div>}
      </div>
      {children}
    </section>
  )
}

export function ReportMetrics({ children, className }: { children: ReactNode; className?: string }) {
  return <dl className={cn('grid grid-cols-2 gap-x-5 gap-y-6 @2xl:grid-cols-4', className)}>{children}</dl>
}

export function ReportMetric({ label, value, description, trend, warning }: {
  label: ReactNode
  value: ReactNode
  description?: ReactNode
  trend?: ReportTrend
  warning?: boolean
}) {
  return (
    <div className="min-w-0">
      <dt className="text-sm font-medium text-quiet-text-secondary">{label}</dt>
      <dd className={cn('mt-1 text-[30px] leading-tight font-semibold tracking-[-0.035em] tabular-nums text-quiet-text-primary', warning && 'text-quiet-accent')}>{value}</dd>
      {trend && <dd className="mt-1 text-xs tabular-nums"><ReportChange trend={trend} /></dd>}
      {description && <dd className="mt-1 max-w-64 text-xs leading-relaxed text-quiet-text-tertiary">{description}</dd>}
    </div>
  )
}

export function ReportChange({ trend }: { trend: NonNullable<ReportTrend> }) {
  return (
    <span className={cn(
      'text-quiet-text-tertiary',
      trend.tone === 'positive' && 'text-green-700 dark:text-green-400',
      trend.tone === 'negative' && 'text-red-700 dark:text-red-400',
    )}>
      {trend.label}<span className="sr-only"> vs previous period</span>
    </span>
  )
}

export function MetricLabel({ label, definition, iconOnly = false }: { label: string; definition: string; iconOnly?: boolean }) {
  const [open, setOpen] = useState(false)
  return (
    <Tooltip open={open} onOpenChange={setOpen}>
      <TooltipTrigger asChild>
        <button
          type="button"
          aria-label={`About ${label}`}
          onClick={(event) => { event.preventDefault(); setOpen(true) }}
          className="inline-flex max-w-full items-center gap-1 rounded-sm text-inherit [text-align:inherit] hover:text-quiet-text-primary focus-visible:outline-2"
        >
          {!iconOnly && label}
          <HelpCircleIcon aria-hidden="true" className="size-3.5 shrink-0 text-quiet-text-tertiary" />
        </button>
      </TooltipTrigger>
      <TooltipContent className="max-w-72 leading-relaxed">{definition}</TooltipContent>
    </Tooltip>
  )
}

export function ReportTable({ className, ...props }: ComponentProps<typeof Table>) {
  return (
    <Table
      className={cn(
        'tabular-nums [&_tr>*]:pl-0 [&_tr>*]:pr-4 @2xl:[&_tr>*]:pr-9',
        '[&_tr>:first-child]:pl-4 [&_tr>:first-child]:text-left [&_tr>:last-child]:pr-4 @2xl:[&_th:first-child]:min-w-40 [&_tr>:not(:first-child)]:text-right',
        '[&_th]:text-sm [&_td]:text-body [&_th[data-report-percent]]:w-px [&_td[data-report-percent]]:text-sm',
        '[&_tr>:has(+[data-report-percent])]:pr-2 @2xl:[&_tr>:has(+[data-report-percent])]:pr-3',
        '@max-2xl:[&_tr>:first-child]:sticky @max-2xl:[&_tr>:first-child]:left-0 @max-2xl:[&_tr>:first-child]:z-1 @max-2xl:[&_tr>:first-child]:bg-quiet-surface dark:@max-2xl:[&_tr>:first-child]:bg-sidebar',
        '[&_th]:h-9 [&_th]:border-quiet-divider-strong [&_th]:text-quiet-text-secondary [&_td]:border-0 [&_td]:py-2.5',
        className,
      )}
      {...props}
    />
  )
}

export function ReportShareHead({ of }: { of: string }) {
  return <TableHead scope="col" data-report-percent title={`Share of ${of}`}>%<span className="sr-only"> of {of}</span></TableHead>
}

export function ReportShareCell({ count, total, fallbackRate }: { count: number | undefined; total: number; fallbackRate?: number | null }) {
  return <TableCell data-report-percent className="text-quiet-text-tertiary">{formatReportShare(count, total, fallbackRate)}</TableCell>
}
