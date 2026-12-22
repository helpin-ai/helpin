import { createContext } from 'react'

export const Clock = createContext(0)

const formatter = new Intl.RelativeTimeFormat('en')
export function relativeTime(at: number, now: number) {
  const minutes = Math.abs(at - now) / 60_000
  const future = at > now
  if (minutes < 1) return future ? 'in less than a minute' : 'just now'
  const unit = minutes >= 1440 ? 'day' : minutes >= 60 ? 'hour' : 'minute'
  const amount = minutes / (unit === 'day' ? 1440 : unit === 'hour' ? 60 : 1)
  return formatter.format(
    future ? Math.round(amount) : -Math.floor(amount),
    unit,
  )
}
