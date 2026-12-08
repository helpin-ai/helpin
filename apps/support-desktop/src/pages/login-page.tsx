import { useState, type FormEvent } from 'react'
import { useNavigate } from '@tanstack/react-router'
import { toast } from 'sonner'
import { PublicPageShell } from '@/components/layout/PublicPageShell'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardFooter, CardHeader, CardTitle } from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { workspacesService } from '@/lib/services/workspacesService'
import { useAuthStore } from '@/stores/authStore'
import { pickLandingWorkspace } from '@desktop/lib/landingWorkspace'
import { openWorkspaceWebUrl } from '@desktop/lib/webApp'

// Same look and copy as the web sign-in page (frontend/src/pages/Login.tsx).
// Passkey and Google sign-in need the browser, so the app offers email,
// password and the authenticator step only.
export function LoginPage() {
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [rememberMe, setRememberMe] = useState(true)
  const [twoFaToken, setTwoFaToken] = useState<string | null>(null)
  const [twoFactorCode, setTwoFactorCode] = useState('')
  const [useRecoveryCode, setUseRecoveryCode] = useState(false)
  const [loading, setLoading] = useState(false)
  const navigate = useNavigate()
  const signIn = useAuthStore((state) => state.signIn)
  const verify2FASignIn = useAuthStore((state) => state.verify2FASignIn)

  const navigateAfterSignIn = async () => {
    const { data: workspaces } = await workspacesService.list()
    const landing = pickLandingWorkspace(workspaces ?? [], useAuthStore.getState().user)
    if (!landing) {
      navigate({ to: '/no-workspace' })
      return
    }
    navigate({ to: '/w/$slug/support', params: { slug: landing.slug } })
  }

  const handleSubmit = async (event: FormEvent) => {
    event.preventDefault()
    setLoading(true)

    try {
      if (twoFaToken) {
        const result = await verify2FASignIn(twoFaToken, twoFactorCode, useRecoveryCode, rememberMe)
        if (result.error) {
          toast.error(result.error)
          return
        }

        await navigateAfterSignIn()
        return
      }

      const result = await signIn(email, password, rememberMe)
      if (result.error) {
        toast.error(result.error)
        return
      }

      if (result.requires2FA && result.twoFAToken) {
        setTwoFaToken(result.twoFAToken)
        setTwoFactorCode('')
        setUseRecoveryCode(false)
        toast.success('Password accepted. Enter your authenticator code.')
        return
      }

      await navigateAfterSignIn()
    } finally {
      setLoading(false)
    }
  }

  return (
    <PublicPageShell websiteLinks={false}>
      <Card className="w-full">
        <CardHeader className="text-center">
          <CardTitle role="heading" aria-level={1} className="text-2xl">{twoFaToken ? 'Verify it’s you' : 'Welcome back'}</CardTitle>
          <CardDescription>
            {twoFaToken
              ? useRecoveryCode
                ? 'Enter one of your saved recovery codes.'
                : 'Enter the 6-digit code from your authenticator app.'
              : 'Sign in to your Helpin workspace.'}
          </CardDescription>
        </CardHeader>
        <form onSubmit={handleSubmit}>
          <CardContent className="space-y-4">
            {twoFaToken ? (
              <>
                <div className="rounded-lg border bg-muted/30 px-3 py-2 text-sm text-muted-foreground">
                  Signing in as <span className="font-medium text-foreground">{email}</span>
                </div>
                <div className="space-y-2">
                  <Label htmlFor="two-factor-code">{useRecoveryCode ? 'Recovery Code' : 'Authenticator Code'}</Label>
                  <Input
                    id="two-factor-code"
                    inputMode={useRecoveryCode ? 'text' : 'numeric'}
                    autoComplete="one-time-code"
                    placeholder={useRecoveryCode ? 'ABCD1234' : '123456'}
                    value={twoFactorCode}
                    onChange={(event) => setTwoFactorCode(event.target.value)}
                    required
                  />
                  <div className="flex items-center justify-between text-sm">
                    <button
                      type="button"
                      className="text-primary hover:underline"
                      onClick={() => {
                        setUseRecoveryCode((value) => !value)
                        setTwoFactorCode('')
                      }}
                    >
                      {useRecoveryCode ? 'Use authenticator code' : 'Use recovery code'}
                    </button>
                    <button
                      type="button"
                      className="text-muted-foreground hover:text-foreground"
                      onClick={() => {
                        setTwoFaToken(null)
                        setTwoFactorCode('')
                        setUseRecoveryCode(false)
                      }}
                    >
                      Back
                    </button>
                  </div>
                </div>
              </>
            ) : (
              <>
                <div className="space-y-2">
                  <Label htmlFor="email">Email</Label>
                  <Input
                    id="email"
                    name="email"
                    type="email"
                    autoComplete="username"
                    placeholder="you@example.com"
                    value={email}
                    onChange={(event) => setEmail(event.target.value)}
                    required
                  />
                </div>
                <div className="space-y-2">
                  <div className="flex items-center justify-between">
                    <Label htmlFor="password">Password</Label>
                    {/* Password reset happens in the web app, in the browser. */}
                    <button type="button" className="text-sm text-primary hover:underline" onClick={() => openWorkspaceWebUrl('/forgot-password')}>
                      Forgot password?
                    </button>
                  </div>
                  <Input
                    id="password"
                    name="password"
                    type="password"
                    autoComplete="current-password"
                    placeholder="••••••••"
                    value={password}
                    onChange={(event) => setPassword(event.target.value)}
                    required
                  />
                </div>
                <div className="flex items-center gap-2">
                  <Checkbox id="remember-me" checked={rememberMe} onCheckedChange={(checked) => setRememberMe(checked === true)} />
                  <Label htmlFor="remember-me" className="cursor-pointer text-sm font-normal">Remember me</Label>
                </div>
              </>
            )}
          </CardContent>
          <CardFooter className="mt-4 flex flex-col gap-4">
            <Button type="submit" className="w-full" disabled={loading}>
              {loading ? (twoFaToken ? 'Verifying...' : 'Signing in...') : (twoFaToken ? 'Verify and continue' : 'Sign in')}
            </Button>
          </CardFooter>
        </form>
      </Card>
    </PublicPageShell>
  )
}
