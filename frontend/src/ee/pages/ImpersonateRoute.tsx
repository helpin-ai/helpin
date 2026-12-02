import { useEffect, useRef, useState } from 'react'
import { takeImpersonationCode } from '@/lib/impersonationEntry'
import { exchangeImpersonationCode, impersonateNavigation } from '@/ee/lib/impersonationExchange'

/** ImpersonateRoute opens a view-as tab from the admin console's link. */
export default function ImpersonateRoute() {
  const [failed, setFailed] = useState(false)
  const started = useRef(false)

  useEffect(() => {
    if (started.current) return
    started.current = true
    // Takes the code and removes it from the URL before any request is made.
    void exchangeImpersonationCode(takeImpersonationCode()).then((ok) => {
      if (ok) impersonateNavigation.enterApp()
      else setFailed(true)
    })
  }, [])

  return (
    <main className="flex min-h-screen items-center justify-center p-6">
      <div className="max-w-md space-y-2 text-left">
        {failed ? (
          <>
            <h1 className="text-[20px] font-semibold tracking-[-0.018em]">This view-as-user link has expired or was already used</h1>
            <p className="text-sm leading-[1.6] text-muted-foreground">Start a new session from the admin console.</p>
          </>
        ) : (
          <p className="text-sm text-muted-foreground">Opening the app as the user…</p>
        )}
      </div>
    </main>
  )
}
