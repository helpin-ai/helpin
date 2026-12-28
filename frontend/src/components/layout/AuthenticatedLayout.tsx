import { monitorAppUpdates } from '@/lib/appUpdates'
import { Outlet, useLocation } from '@tanstack/react-router'
import { useEffect, useRef, useState } from 'react'
import { isImpersonating } from '@helpin-ai/support-core'
import { EmailVerificationBanner } from '@/components/auth/EmailVerificationBanner'
import { SessionRetry } from '@/components/auth/SessionRetry'
import { ImpersonationBanner } from '@/components/impersonation/ImpersonationBanner'
import { getAuthenticatedLayoutStyle } from '@/lib/authenticatedLayout'
import { shouldShowEmailVerificationBanner } from '@/lib/emailVerificationBanner'
import { authService } from '@/lib/services/authService'
import { markEmailVerified, useAuthStore } from '@/stores/authStore'

interface AuthenticatedLayoutProps {
  auth: {
    user: unknown | null
    loading: boolean
    serverUnreachable: boolean
  }
}

export function AuthenticatedLayout({ auth }: AuthenticatedLayoutProps) {
  const user = useAuthStore((state) => state.user)
  const configuration = useAuthStore((state) => state.configuration)
  const [topBannerHeight, setTopBannerHeight] = useState(0)
  const topBannerRef = useRef<HTMLDivElement>(null)
  const location = useLocation()
  const viewingAsUser = isImpersonating()
  const showEmailVerificationBanner = !viewingAsUser && shouldShowEmailVerificationBanner({
    emailVerified: user?.email_verified,
    verificationRequired: configuration?.email_verification_required,
    pathname: location.pathname,
    search: location.search as Record<string, unknown>,
  })
  const showTopBanner = viewingAsUser || showEmailVerificationBanner

  // The verification link often opens in a separate tab during onboarding.
  useEffect(() => {
    if (viewingAsUser || user?.email_verified !== false || configuration?.email_verification_required === false) return
    let active = true
    const refreshVerification = async () => {
      const { data } = await authService.me()
      if (active && data?.id === user.id && data.email_verified) {
        markEmailVerified(data.id, data.email_verified_at)
      }
    }
    window.addEventListener('focus', refreshVerification)
    return () => {
      active = false
      window.removeEventListener('focus', refreshVerification)
    }
  }, [viewingAsUser, user?.id, user?.email_verified, configuration?.email_verification_required])

  const signedIn = !!auth.user
  useEffect(() => {
    if (signedIn && import.meta.env.PROD) return monitorAppUpdates()
  }, [signedIn])

  useEffect(() => {
    if (!showTopBanner) return

    const node = topBannerRef.current
    if (!node) return

    const updateHeight = () => setTopBannerHeight(node.getBoundingClientRect().height)
    updateHeight()

    if (typeof ResizeObserver === 'undefined') {
      window.addEventListener('resize', updateHeight)
      return () => window.removeEventListener('resize', updateHeight)
    }

    const observer = new ResizeObserver(updateHeight)
    observer.observe(node)
    return () => observer.disconnect()
  }, [showTopBanner])

  if (auth.loading) {
    return (
      <div className="flex items-center justify-center min-h-screen">
        <div className="animate-spin rounded-full h-8 w-8 border-b-2 border-primary" />
      </div>
    )
  }

  if (auth.serverUnreachable && !auth.user) {
    return <SessionRetry />
  }

  return (
    <div style={getAuthenticatedLayoutStyle(showTopBanner ? topBannerHeight : 0)}>
      {showTopBanner && (
        <div ref={topBannerRef}>
          {viewingAsUser ? <ImpersonationBanner /> : (
            <EmailVerificationBanner
              emailVerified={user?.email_verified}
              onVerified={() => user && markEmailVerified(user.id)}
            />
          )}
        </div>
      )}
      <Outlet />
    </div>
  )
}
