import { useEffect, useState } from 'react'
import { endImpersonation, readImpersonation } from '@helpin-ai/support-core'
import { API_BASE } from '@/lib/api'

function minutesLeft(expiresAt: string): number {
  return Math.max(0, Math.ceil((Date.parse(expiresAt) - Date.now()) / 60_000))
}

/** ImpersonationBanner sits on every page of a read-only "view as user" tab. */
export function ImpersonationBanner() {
  const session = readImpersonation()
  const [, tick] = useState(0)
  const [ending, setEnding] = useState(false)

  const [endFailed, setEndFailed] = useState(false)

  useEffect(() => {
    const id = window.setInterval(() => tick((value) => value + 1), 30_000)
    return () => window.clearInterval(id)
  }, [])

  if (!session) return null
  const end = async () => {
    setEnding(true)
    setEndFailed(false)
    try {
      await endImpersonation(API_BASE)
    } catch {
      setEndFailed(true)
      setEnding(false)
    }
  }

  return (
    <div
      role="status"
      className="sticky top-0 z-50 border-b border-amber-300 bg-amber-100 px-4 py-2 text-amber-950 dark:border-amber-500/40 dark:bg-amber-950 dark:text-amber-50"
    >
      <div className="mx-auto flex max-w-screen-2xl flex-wrap items-center justify-center gap-x-2 text-sm">
        <span>
          Viewing as <span className="font-semibold">{session.user.email}</span>
        </span>
        <span aria-hidden="true">·</span>
        <span>read-only</span>
        <span aria-hidden="true">·</span>
        <span>{minutesLeft(session.session_expires_at)} min left</span>
        <span aria-hidden="true">·</span>
        <button
          type="button"
          onClick={() => void end()}
          disabled={ending}
          className="font-semibold underline underline-offset-2 hover:no-underline focus-visible:outline-2 focus-visible:outline-offset-2 disabled:opacity-60"
        >
          {ending ? 'Ending…' : 'End'}
        </button>
        {endFailed && <span role="alert">Could not confirm the session ended. Retry here or end it in the admin console.</span>}
      </div>
    </div>
  )
}
