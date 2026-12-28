"use client"

import * as React from "react"

import { useTableSurface } from "@/hooks/useTableSurface"
import { cn } from "@/lib/utils"

type TableProps = React.ComponentProps<"table"> & {
  /** Opt into a scrollable sheet. Widths are in visual column order, in pixels. */
  scrollColumns?: readonly number[]
  /** Zero-based. A selection checkbox may precede the pinned field. */
  stickyColumn?: 0 | 1
  /** Reserve the last scrollColumns width for actions. Only data columns grow. */
  fixedActionColumn?: boolean
}

// Keep long paths and DNS values readable in the space beside the sticky cell.
function getColumnWidths(columns: readonly number[], stickyColumn: number) {
  const stickyWidth = `min(var(--table-name-max), ${columns[stickyColumn]}px)`
  return columns.map((width, index) => {
    if (index === stickyColumn) return stickyWidth
    if (width <= 120) return `${width}px`
    return `min(${width}px, max(120px, var(--table-width) - ${stickyWidth}))`
  })
}

function Table({ className, scrollColumns, stickyColumn = 0, fixedActionColumn, children, style, ...props }: TableProps) {
  const surface = useTableSurface()
  const widths = scrollColumns && getColumnWidths(scrollColumns, stickyColumn)
  const minWidth = widths && `calc(${widths.join(" + ")})`
  // Keep the leading checkbox (if present) and trailing menu out of the flexible area.
  const dataWidth = fixedActionColumn && scrollColumns
    ? scrollColumns.slice(stickyColumn, -1).reduce((sum, width) => sum + width, 0)
    : 0
  return (
    <div
      data-slot="table-container"
      className="relative w-full overflow-x-auto"
      {...(widths && {
        ref: surface,
        role: "region",
        "aria-label": props["aria-label"],
        tabIndex: 0,
        "data-table-surface": "records",
        "data-sticky-column": stickyColumn,
      })}
    >
      <table
        data-slot="table"
        className={cn("w-full caption-bottom text-table tabular-nums", className)}
        style={widths ? { minWidth, ...style } : style}
        {...props}
      >
        {widths && scrollColumns && (
          <colgroup>
            {widths.map((minimum, index) => {
              const width = dataWidth && index >= stickyColumn && index < widths.length - 1
                ? `calc(${minimum} + max(0px, var(--table-width) - ${minWidth}) * ${scrollColumns[index] / dataWidth})`
                : minimum
              return <col key={index} style={{ width }} />
            })}
          </colgroup>
        )}
        {children}
      </table>
    </div>
  )
}

function TableHeader({ className, ...props }: React.ComponentProps<"thead">) {
  return (
    <thead
      data-slot="table-header"
      className={cn(
        "bg-[var(--table-header-bg)] [&_tr]:border-b [&_tr]:border-[var(--table-border-header)] [&_tr]:hover:bg-transparent",
        className
      )}
      {...props}
    />
  )
}

function TableBody({ className, ...props }: React.ComponentProps<"tbody">) {
  return (
    <tbody
      data-slot="table-body"
      className={cn("[&_tr:last-child]:border-0", className)}
      {...props}
    />
  )
}

function TableFooter({ className, ...props }: React.ComponentProps<"tfoot">) {
  return (
    <tfoot
      data-slot="table-footer"
      className={cn(
        "border-t border-[var(--table-border-header)] bg-[var(--table-surface)] font-medium [&>tr]:last:border-b-0",
        className
      )}
      {...props}
    />
  )
}

function TableRow({ className, ...props }: React.ComponentProps<"tr">) {
  return (
    <tr
      data-slot="table-row"
      className={cn(
        "border-b border-[var(--table-border-subtle)] transition-colors hover:bg-[var(--table-row-hover)] has-aria-expanded:bg-[var(--table-row-hover)] data-[state=selected]:bg-[var(--table-row-selected)]",
        className
      )}
      {...props}
    />
  )
}

function TableHead({ className, ...props }: React.ComponentProps<"th">) {
  return (
    <th
      data-slot="table-head"
      className={cn(
        "h-[36px] border-r border-[var(--table-border-subtle)] last:border-r-0 px-2.5 text-left align-middle text-table font-medium whitespace-nowrap text-muted-foreground [&:has([role=checkbox])]:border-r-0 [&:has([role=checkbox])]:pr-0",
        className
      )}
      {...props}
    />
  )
}

function TableCell({ className, ...props }: React.ComponentProps<"td">) {
  return (
    <td
      data-slot="table-cell"
      className={cn(
        "h-[36px] border-r border-[var(--table-border-subtle)] last:border-r-0 px-2.5 py-1.5 align-middle text-table whitespace-nowrap [&:has([role=checkbox])]:border-r-0 [&:has([role=checkbox])]:pr-0",
        className
      )}
      {...props}
    />
  )
}

function TableCaption({
  className,
  ...props
}: React.ComponentProps<"caption">) {
  return (
    <caption
      data-slot="table-caption"
      className={cn("mt-3 text-table text-muted-foreground", className)}
      {...props}
    />
  )
}

export {
  Table,
  TableHeader,
  TableBody,
  TableFooter,
  TableHead,
  TableRow,
  TableCell,
  TableCaption,
}
