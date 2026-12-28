import { create } from 'zustand'
import {
  clearSession,
  getAccessToken,
  getRefreshToken,
  hydrateSessionStorage,
  rateLimitRetryAt,
} from '@helpin-ai/support-core'
import { authService } from '@mobile/lib/services/auth-service'
import { unregisterPush } from '@mobile/push/push-registration'
import { useWorkspaceStore } from '@mobile/stores/workspace-store'
import type { User } from '@mobile/lib/types'

interface AuthState {
  user: User | null
  loading: boolean
  serverUnreachable: boolean
  sessionRetryAt?: number
}

const signedOut = { user: null, loading: false, serverUnreachable: false, sessionRetryAt: undefined }

export const useAuthStore = create<AuthState>(() => ({ ...signedOut, loading: true }))

export async function bootstrapAuth(): Promise<void> {
  await hydrateSessionStorage()
  if (!getAccessToken() && !getRefreshToken()) {
    useAuthStore.setState(signedOut)
    return
  }
  const { data, error, isNetworkError, status, retryAt } = await authService.me()
  if (data && !error) {
    useAuthStore.setState({ ...signedOut, user: data })
  } else if (status === 429 || isNetworkError) {
    // A temporary failure to check the session must leave both tokens intact.
    const sessionRetryAt = status === 429 ? retryAt ?? rateLimitRetryAt() : undefined
    useAuthStore.setState({ loading: false, serverUnreachable: true, sessionRetryAt })
  } else {
    // Genuine auth failure (401, invalid token) — clear session
    await clearSession()
    useAuthStore.setState(signedOut)
  }
}

export async function signOut(): Promise<void> {
  // Unregister the device's push token BEFORE the session is cleared —
  // DELETE /user/push-devices needs the still-valid auth header. Failures
  // are swallowed internally by unregisterPush(): sign-out must never fail
  // or hang because a push-device delete didn't go through.
  await unregisterPush()
  // clearSession() can throw (e.g. a storage adapter failure) — the finally
  // block below ensures the app-visible auth/workspace state clears
  // regardless, so the user always lands back on the login screen instead of
  // getting stuck mid-sign-out.
  try {
    await clearSession()
  } finally {
    useAuthStore.setState(signedOut)
    // Tear down realtime: RootRealtimeMount (router.tsx) keys its websocket on
    // useWorkspaceStore's currentWorkspace.id. Leaving it populated after the
    // tokens are cleared would keep a token-less socket looping reconnect
    // attempts forever on the login screen.
    useWorkspaceStore.getState().setCurrentWorkspace(null)
  }
}
