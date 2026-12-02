import { useId, useState, type FormEvent } from 'react'
import { useRouter } from '@tanstack/react-router'
import { useQueryClient } from '@tanstack/react-query'

import { QuietPrimaryAction, QuietUnderlineInput } from '@/components/design-system/quiet'
import { Label } from '@/components/ui/label'

import { adminKeys } from '../hooks/useAdmin'
import { AdminApiError, adminApi } from '../lib/adminApi'

export function SignInPage() {
  const id = useId()
  const router = useRouter()
  const queryClient = useQueryClient()
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [code, setCode] = useState('')
  const [error, setError] = useState<string | null>(null)
  const [pending, setPending] = useState(false)

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    setPending(true)
    setError(null)
    try {
      const me = await adminApi.signIn(email.trim(), password, code.trim())
      queryClient.setQueryData(adminKeys.me(), me)
      router.history.push('/users')
    } catch (err) {
      if (err instanceof AdminApiError && err.code === 'totp_not_enrolled') {
        setError('Turn on two-factor authentication in the main Helpin app (Settings → Security), then sign in here.')
      } else {
        setError(err instanceof Error ? err.message : 'Sign-in failed.')
      }
    } finally {
      setPending(false)
    }
  }

  const field = 'space-y-1.5'
  return (
    <main className="flex min-h-screen items-start justify-center bg-background px-4 pt-[18vh] text-quiet-text-primary">
      <form onSubmit={submit} className="w-full max-w-sm space-y-6" aria-labelledby={`${id}-title`}>
        <div>
          <h1 id={`${id}-title`} className="text-[20px] font-semibold tracking-[-0.018em]">
            Helpin admin console
          </h1>
          <p className="mt-1.5 text-sm text-quiet-text-tertiary">Sign in with your password and authenticator code.</p>
        </div>
        <div className={field}>
          <Label htmlFor={`${id}-email`}>Email</Label>
          <QuietUnderlineInput id={`${id}-email`} type="email" autoComplete="username" required value={email} onChange={(e) => setEmail(e.target.value)} />
        </div>
        <div className={field}>
          <Label htmlFor={`${id}-password`}>Password</Label>
          <QuietUnderlineInput
            id={`${id}-password`}
            type="password"
            autoComplete="current-password"
            required
            value={password}
            onChange={(e) => setPassword(e.target.value)}
          />
        </div>
        <div className={field}>
          <Label htmlFor={`${id}-code`}>Authentication code</Label>
          <QuietUnderlineInput
            id={`${id}-code`}
            inputMode="numeric"
            autoComplete="one-time-code"
            required
            value={code}
            onChange={(e) => setCode(e.target.value)}
          />
        </div>
        {error ? (
          <p role="alert" className="text-[12.5px] text-quiet-accent">
            {error}
          </p>
        ) : null}
        <QuietPrimaryAction type="submit" disabled={pending}>
          {pending ? 'Signing in…' : 'Sign in'}
        </QuietPrimaryAction>
      </form>
    </main>
  )
}
