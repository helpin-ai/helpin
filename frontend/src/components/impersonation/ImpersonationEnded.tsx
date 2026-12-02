import { useEffect } from 'react'

/** ImpersonationEnded replaces the app once a "view as user" session is over. */
export function ImpersonationEnded() {
  useEffect(() => {
    // Works when the admin console opened this tab; otherwise the page stays.
    window.close()
  }, [])
  return (
    <main className="flex min-h-screen items-center justify-center p-6">
      <div className="max-w-md space-y-2 text-left">
        <h1 className="text-[20px] font-semibold tracking-[-0.018em]">View-as session ended</h1>
        <p className="text-sm leading-[1.6] text-muted-foreground">You can close this tab.</p>
      </div>
    </main>
  )
}
