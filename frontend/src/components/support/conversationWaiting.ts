import { UserGroupIcon, UserIcon } from '@/lib/icons'

export const waitingOptions = [
  { status: 'waiting_on_customer', label: 'Waiting on customer', tone: 'waiting', icon: UserIcon, color: 'text-amber-700 dark:text-amber-400' },
  { status: 'waiting_on_team', label: 'Waiting on team', tone: 'team', icon: UserGroupIcon, color: 'text-indigo-700 dark:text-indigo-300' },
] as const

export function waitingDuration(since: string | null | undefined, now: number) {
  const start = since ? Date.parse(since) : NaN
  if (!Number.isFinite(start)) return null
  const minutes = Math.max(0, Math.floor((now - start) / 60_000))
  const units = [
    { value: Math.floor(minutes / 1440), word: 'day' },
    { value: Math.floor(minutes / 60) % 24, word: 'hour' },
    { value: minutes % 60, word: 'minute' },
  ].filter(({ value }) => value > 0)
  const parts = units.map(({ value, word }) => value + word[0])
  return {
    short: parts[0],
    precise: parts.join(' ') || '<1m',
    spoken: units.map(({ value, word }) => value + ' ' + word + (value === 1 ? '' : 's')).join(', ') || 'less than a minute',
  }
}
