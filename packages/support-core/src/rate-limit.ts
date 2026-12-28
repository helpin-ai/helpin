import { useEffect, useEffectEvent, useState } from 'react'

// Older API deployments don't expose Retry-After to cross-origin clients.
export function rateLimitRetryAt(header: string | null = null): number {
  const now = Date.now()
  if (header && /^\d+$/.test(header)) {
    const delay = Number(header) * 1000
    if (Number.isSafeInteger(delay)) return now + Math.max(1000, delay)
  }
  const date = header ? Date.parse(header) : NaN
  return date > now ? date : now + 60_000
}

export function retryTime(seconds: number): string {
  if (seconds <= 0) return 'now'
  return `in ${seconds} second${seconds === 1 ? '' : 's'}`
}

export function rateLimitMessage(seconds: number): string {
  return `Too many requests. Try again ${retryTime(seconds)}.`
}

export function secondsUntil(retryAt: number): number {
  return Math.max(0, Math.ceil((retryAt - Date.now()) / 1000))
}

// Use a deadline so background tabs catch up without replaying missed ticks.
export function useRetryCountdown(retryAt: number | undefined, onReady?: () => void): number {
  const [seconds, setSeconds] = useState(() => retryAt ? secondsUntil(retryAt) : 0)
  const ready = useEffectEvent(() => onReady?.())
  useEffect(() => {
    if (!retryAt) return
    let timer: ReturnType<typeof setTimeout>
    const tick = () => {
      const remaining = secondsUntil(retryAt)
      setSeconds(remaining)
      if (remaining === 0) ready()
      else timer = setTimeout(tick, retryAt - Date.now() - (remaining - 1) * 1000)
    }
    timer = setTimeout(tick, 0)
    return () => clearTimeout(timer)
  }, [retryAt])
  return retryAt ? seconds : 0
}
