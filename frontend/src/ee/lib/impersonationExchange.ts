import { writeImpersonation, type ImpersonationSession } from '@helpin-ai/support-core'
import { API_BASE } from '@/lib/api'

/**
 * exchangeImpersonationCode trades the one-time code for a read-only token
 * and keeps it in this tab's sessionStorage only. Cookies are never sent or
 * set, so the operator's own app session is untouched. No code means no request.
 */
export async function exchangeImpersonationCode(code: string | null): Promise<boolean> {
  if (!code) return false
  try {
    const response = await fetch(`${API_BASE}/auth/impersonation/exchange`, {
      method: 'POST',
      credentials: 'omit',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ code }),
    })
    if (!response.ok) return false
    const data = (await response.json()) as ImpersonationSession
    if (!data?.access_token || !data.session_expires_at || !data.user?.id) return false
    writeImpersonation({
      access_token: data.access_token,
      expires_at: data.expires_at,
      session_id: data.session_id,
      session_expires_at: data.session_expires_at,
      user: { id: data.user.id, email: data.user.email, full_name: data.user.full_name },
      operator_email: data.operator_email,
    })
    return true
  } catch {
    return false
  }
}

/** impersonateNavigation is replaceable in tests, where jsdom can't navigate. */
export const impersonateNavigation = {
  // A full load starts the app fresh in view-as mode.
  enterApp: () => window.location.replace('/'),
}
