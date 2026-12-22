import { useState } from 'react'
import { rateLimitMessage, useRetryCountdown } from '@helpin-ai/support-core'
import { QuietPrimaryAction } from '@/components/design-system/quiet'
import { useAuthStore } from '@/stores/authStore'

export function SessionRetry() {
  const [retrying, setRetrying] = useState(false)
  const retryAt = useAuthStore((state) => state.sessionRetryAt)
  const seconds = useRetryCountdown(retryAt, retry)

  async function retry() {
    setRetrying(true)
    try {
      await useAuthStore.getState().initialize()
    } finally {
      setRetrying(false)
    }
  }

  return (
    <div className="flex min-h-dvh flex-col items-center justify-center gap-4 p-6 text-center">
      {retryAt ? (
        <h1 className="max-w-sm text-xl font-semibold tabular-nums">
          {seconds ? rateLimitMessage(seconds) : 'Retrying…'}
        </h1>
      ) : (
        <>
          <div role="status" className="max-w-sm space-y-2">
            <h1 className="text-xl font-semibold">Couldn’t check your session</h1>
            <p className="text-body text-quiet-text-secondary">Check your connection and try again.</p>
          </div>
          <QuietPrimaryAction onClick={retry} disabled={retrying}>
            {retrying ? 'Retrying…' : 'Retry'}
          </QuietPrimaryAction>
        </>
      )}
    </div>
  )
}
