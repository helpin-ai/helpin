import { useState } from 'react'

type Direction = 'ascending' | 'descending'
export type ReportSort = { label: string; direction: Direction }

export interface ReportColumnHeading {
  label: string
  shortLabel?: string
  firstDirection?: Direction
  className?: string
  definition?: string
  showSortTooltip?: boolean
}

export interface ReportSortColumn<Row> extends ReportColumnHeading {
  value: (row: Row) => string | number | null
}

const names = new Intl.Collator(undefined, { numeric: true, sensitivity: 'base' })

export function nextDirection(column: ReportColumnHeading, sort: ReportSort): Direction {
  if (sort.label !== column.label) return column.firstDirection ?? 'descending'
  return sort.direction === 'ascending' ? 'descending' : 'ascending'
}

export function useReportTableSort<Row>(rows: Row[], columns: ReportSortColumn<Row>[], defaultLabel: string) {
  const [selected, setSelected] = useState<ReportSort>({ label: defaultLabel, direction: 'descending' })
  // A filter can remove the CSAT column when the new period has no ratings.
  const column = columns.find((item) => item.label === selected.label) ?? columns.find((item) => item.label === defaultLabel)!
  const sort: ReportSort = column.label === selected.label ? selected : { label: column.label, direction: column.firstDirection ?? 'descending' }
  const sortedRows = [...rows].sort((a, b) => {
    const left = column.value(a)
    const right = column.value(b)
    if (left === right) return 0
    if (left === null) return 1
    if (right === null) return -1
    const order = typeof left === 'number' && typeof right === 'number' ? left - right : names.compare(String(left), String(right))
    return sort.direction === 'ascending' ? order : -order
  })
  function onSort(column: ReportColumnHeading) {
    setSelected({ label: column.label, direction: nextDirection(column, sort) })
  }
  return { sortedRows, sort, onSort }
}
