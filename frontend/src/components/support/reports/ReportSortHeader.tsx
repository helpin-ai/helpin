import { TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { ArrowDown02Icon, ArrowUp02Icon } from '@/lib/icons'
import { cn } from '@/lib/utils'
import { MetricLabel } from './ReportLayout'

import { nextDirection, type ReportColumnHeading, type ReportSort } from './useReportTableSort'

export function ReportSortHeader({ columns, sort, onSort }: {
  columns: ReportColumnHeading[]
  sort: ReportSort
  onSort: (column: ReportColumnHeading) => void
}) {
  return (
    <TableHeader>
      <TableRow>
        {columns.map((column) => {
          const active = sort.label === column.label
          const direction = active ? sort.direction : nextDirection(column, sort)
          const Icon = direction === 'ascending' ? ArrowUp02Icon : ArrowDown02Icon
          return (
            <TableHead key={column.label} scope="col" aria-sort={active ? sort.direction : undefined} className={cn('text-right', column.className)}>
              <button type="button" aria-label={column.label}
                title={column.showSortTooltip === false ? undefined : `Sort by ${column.label.toLowerCase()}, ${nextDirection(column, sort)}`}
                onClick={() => onSort(column)}
                className="group inline-flex min-h-7 cursor-pointer items-center gap-1 rounded-sm hover:text-quiet-text-primary focus-visible:outline-2">
                {column.shortLabel ?? column.label}
                <span aria-hidden="true" className={cn(!active && 'opacity-0 group-hover:opacity-70 group-focus-visible:opacity-70')}>
                  <Icon className="size-3" />
                </span>
              </button>
              {column.definition && <span className="ml-1 inline-flex align-middle"><MetricLabel label={column.label} definition={column.definition} iconOnly /></span>}
            </TableHead>
          )
        })}
      </TableRow>
    </TableHeader>
  )
}
