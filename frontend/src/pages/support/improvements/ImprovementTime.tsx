import { useContext, useEffect, useState, type ReactNode } from 'react'

import { Clock, relativeTime } from './improvementClock'

export function ImprovementClock({ children }: { children: ReactNode }) {
  const [now, setNow] = useState(Date.now)
  useEffect(() => {
    const refresh = () => {
      if (!document.hidden) setNow(Date.now())
    }
    const tick = window.setInterval(refresh, 60_000)
    document.addEventListener('visibilitychange', refresh)
    return () => {
      window.clearInterval(tick)
      document.removeEventListener('visibilitychange', refresh)
    }
  }, [])
  return <Clock.Provider value={now}>{children}</Clock.Provider>
}

const local = new Intl.DateTimeFormat(undefined, {
  year: 'numeric',
  month: 'short',
  day: 'numeric',
  hour: 'numeric',
  minute: '2-digit',
})
export function Stamp({
  at,
  upcoming = false,
}: {
  at: string
  upcoming?: boolean
}) {
  const now = useContext(Clock)
  const value = Date.parse(at)
  if (!Number.isFinite(value)) return null
  return (
    <time dateTime={at} title={local.format(value)}>
      {now
        ? relativeTime(value, upcoming ? now : Math.max(now, value))
        : local.format(value)}
    </time>
  )
}
