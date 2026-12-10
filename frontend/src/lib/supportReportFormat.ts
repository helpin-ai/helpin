import { supportChannelLabel } from './supportChannels'
import type { SupportReportParams } from './supportReportTypes'

export type SupportReportRangePreset = '7d' | '30d' | '90d' | 'month'

export const SUPPORT_REPORT_RANGE_OPTIONS: { value: SupportReportRangePreset; label: string }[] = [
  { value: '7d', label: 'Last 7 days' },
  { value: '30d', label: 'Last 30 days' },
  { value: '90d', label: 'Last 90 days' },
  { value: 'month', label: 'This month' },
]

export const SUPPORT_REPORT_TABS = [
  { value: 'overview', label: 'Overview' },
  { value: 'topics', label: 'Topics' },
  { value: 'ai', label: 'AI & self-service' },
  { value: 'team', label: 'Team' },
  { value: 'quality', label: 'Quality' },
] as const

export interface SupportReportSearch {
  tab?: typeof SUPPORT_REPORT_TABS[number]['value']
  period?: SupportReportRangePreset
  inbox?: string
}

export function parseSupportReportSearch(search: Record<string, unknown>): SupportReportSearch {
  return {
    tab: SUPPORT_REPORT_TABS.find(({ value }) => value === search.tab)?.value,
    period: SUPPORT_REPORT_RANGE_OPTIONS.find(({ value }) => value === search.period)?.value,
    inbox: typeof search.inbox === 'string' && search.inbox.trim() ? search.inbox : undefined,
  }
}

function startOfLocalDay(date: Date): Date {
  return new Date(date.getFullYear(), date.getMonth(), date.getDate())
}

/**
 * The preset's period, from a local midnight to now. Ending at now (not the
 * end of today) keeps the comparison with the previous, equally long period
 * fair while today is still in progress. The end is rounded up to the next
 * minute, so everything up to now is included and the period stays the same
 * for the rest of the minute.
 */
export function supportReportRange(preset: SupportReportRangePreset, now = new Date()): { from: Date; to: Date } {
  const to = new Date(now)
  if (to.getSeconds() !== 0 || to.getMilliseconds() !== 0) {
    to.setSeconds(60, 0)
  }
  if (preset === 'month') {
    return { from: new Date(now.getFullYear(), now.getMonth(), 1), to }
  }
  const days = preset === '7d' ? 7 : preset === '30d' ? 30 : 90
  const from = startOfLocalDay(now)
  from.setDate(from.getDate() - (days - 1))
  return { from, to }
}

export function supportReportParams(preset: SupportReportRangePreset, mailboxIds: string[], now = new Date()): SupportReportParams {
  const { from, to } = supportReportRange(preset, now)
  let tz = 'UTC'
  try {
    tz = Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC'
  } catch {
    // Fall back to UTC when the runtime has no timezone data.
  }
  return { from: from.toISOString(), to: to.toISOString(), tz, mailboxIds }
}

/** Formats seconds as a compact duration: 45s, 12m, 2h 5m, 3d 4h. */
export function formatReportDuration(seconds: number | null | undefined): string {
  if (seconds === null || seconds === undefined || !Number.isFinite(seconds)) return '—'
  const total = Math.max(0, Math.round(seconds))
  if (total < 60) return `${total}s`
  const minutes = Math.floor(total / 60)
  if (minutes < 60) return `${minutes}m`
  const hours = Math.floor(minutes / 60)
  const remainingMinutes = minutes % 60
  if (hours < 24) return remainingMinutes ? `${hours}h ${remainingMinutes}m` : `${hours}h`
  const days = Math.floor(hours / 24)
  const remainingHours = hours % 24
  return remainingHours ? `${days}d ${remainingHours}h` : `${days}d`
}

export function formatReportPercent(rate: number | null | undefined): string {
  if (rate === null || rate === undefined || !Number.isFinite(rate)) return '—'
  return `${Math.round(rate * 100)}%`
}

export function formatReportShare(count: number, total: number): string {
  if (total === 0) return '—'
  const share = count / total
  if (share > 0 && share < 0.01) return '<1%'
  if (share > 0.99 && share < 1) return '>99%'
  return formatReportPercent(share)
}

export function formatReportRating(value: number | null | undefined): string {
  if (value === null || value === undefined || !Number.isFinite(value)) return '—'
  return value.toFixed(1)
}

export type ReportTrend = { label: string; tone: 'positive' | 'negative' | 'neutral' } | null

/**
 * Describes the change from the previous period. `better` selects which
 * direction receives the positive color. Omit it for a neutral comparison.
 */
export function describeReportTrend(
  current: number | null | undefined,
  previous: number | null | undefined,
  options: { better?: 'up' | 'down'; kind?: 'count' | 'rate' | 'duration' | 'rating'; includeCount?: boolean } = {},
): ReportTrend {
  if (current === null || current === undefined || previous === null || previous === undefined) return null
  const delta = current - previous
  if (delta === 0) return { label: 'No change', tone: 'neutral' }
  let label: string
  switch (options.kind) {
    case 'rate':
      label = `${delta > 0 ? '+' : '−'}${Math.abs(Math.round(delta * 100))} pts`
      break
    case 'duration':
      label = `${delta > 0 ? '+' : '−'}${formatReportDuration(Math.abs(delta))}`
      break
    case 'rating':
      label = `${delta > 0 ? '+' : '−'}${Math.abs(delta).toFixed(1)}`
      break
    default:
      if (previous === 0) {
        label = `+${delta.toLocaleString()}`
      } else if (options.includeCount) {
        const sign = delta > 0 ? '+' : '−'
        const percent = Math.abs(delta / previous) * 100
        const relative = percent < 1 ? '<1%' : `${Math.round(percent)}%`
        label = `${sign}${Math.abs(delta).toLocaleString()} (${relative})`
      } else {
        const pct = Math.round((delta / previous) * 100)
        label = `${pct > 0 ? '+' : '−'}${Math.abs(pct)}%`
      }
  }
  if (label === '+0%' || label === '−0%' || label === '+0 pts' || label === '−0 pts') return { label: 'No change', tone: 'neutral' }
  const improved = options.better === undefined ? null : (options.better === 'up') === delta > 0
  return { label, tone: improved === null ? 'neutral' : improved ? 'positive' : 'negative' }
}

export function reportChannelLabel(channel: string): string {
  return supportChannelLabel(channel)
}
