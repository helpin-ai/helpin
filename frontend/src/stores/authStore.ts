import { toast } from 'sonner';
import { isImpersonationEntry } from '@/lib/impersonationEntry';
import { create } from 'zustand';
import { isDesktopPreferenceStorageKey } from '@/lib/desktopNotifications';
import type { User } from '@/lib/types';
import { authService, type AuthConfig } from '@/lib/services/authService';
import { passkeyService } from '@/lib/services/passkeyService';
import { API_BASE, stopTokenRefreshTimer } from '@/lib/api';
import { queryClient } from '@/lib/queryClient';
import { resetAnalytics } from '@/lib/analytics';
import { resetHelpinIdentity } from '@/lib/helpin';
import {
  clearSession,
  endImpersonation,
  hydrateSessionStorage,
  impersonationEnded,
  isImpersonating,
  markImpersonationEnded,
  writeSession,
} from '@helpin-ai/support-core';

interface AuthState {
  configuration: AuthConfig | null;
  user: User | null;
  loading: boolean;
  serverUnreachable: boolean;
  initialize: () => Promise<void>;
  signIn: (email: string, password: string, rememberMe?: boolean) => Promise<{ error: string | null; verificationRequired?: boolean; requires2FA?: boolean; twoFAToken?: string }>;
  signInWithPasskey: (
    emailHint?: string,
    rememberMe?: boolean,
    options?: { useAutofill?: boolean },
  ) => Promise<{ error: string | null; requires2FA?: boolean; twoFAToken?: string; cancelled?: boolean }>;
  verify2FASignIn: (twoFaToken: string, code: string, useRecoveryCode: boolean, rememberMe?: boolean) => Promise<{ error: string | null }>;
  signUp: (email: string, password: string, fullName: string) => Promise<{ error: string | null; verificationRequired?: boolean; email?: string }>;
  signInDemo: (email?: string) => Promise<{ error: string | null }>;
  signOut: () => Promise<void>;
  updateUser: (data: { full_name?: string; avatar_style?: string; avatar_seed?: string; avatar_background_mode?: string; avatar_background_color?: string }) => Promise<void>;
}

let _initializing = false;
let _configurationRequest: Promise<AuthConfig | null> | null = null;

/**
 * Returns the public auth configuration, fetching it once if it has not loaded.
 * Route guards await this so they never decide on a missing configuration.
 * A failed request resolves to null (conservative defaults) and may be retried.
 */
export function ensureAuthConfiguration(): Promise<AuthConfig | null> {
  const loaded = useAuthStore.getState().configuration;
  if (loaded) return Promise.resolve(loaded);
  if (!_configurationRequest) {
    _configurationRequest = authService.config()
      .then(({ data }) => {
        if (data) useAuthStore.setState({ configuration: data });
        return data ?? null;
      })
      .catch(() => null)
      .finally(() => { _configurationRequest = null; });
  }
  return _configurationRequest;
}

export async function clearClientSession() {
  // A view-as tab shares localStorage and cookies with the operator's own app
  // tabs: end the view-as session and touch nothing else.
  if (isImpersonating() || impersonationEnded()) {
    await endImpersonation(API_BASE);
    queryClient.clear();
    return;
  }
  resetAnalytics();
  await resetHelpinIdentity();
  stopTokenRefreshTimer();
  queryClient.clear();

  await clearSession();

  try {
    // Keep only per-user browser notification choices; remove session and workspace data.
    for (const key of Object.keys(localStorage)) {
      const value = localStorage.getItem(key);
      if (!isDesktopPreferenceStorageKey(key) || (value !== 'true' && value !== 'false')) {
        localStorage.removeItem(key);
      }
    }
  } catch {
    // Ignore storage access failures during logout.
  }

  try {
    sessionStorage.clear();
  } catch {
    // Ignore storage access failures during logout.
  }
}

export async function persistAuthSession(user: User, accessToken: string, refreshToken: string, rememberMe: boolean) {
  await writeSession({ accessToken, refreshToken, rememberMe });
  useAuthStore.setState({ user, serverUnreachable: false });
}

export const useAuthStore = create<AuthState>((set) => ({
  user: null,
  configuration: null,
  loading: true,
  serverUnreachable: false,

  initialize: async () => {
    // The view-as entry page exchanges its code and reloads into view-as mode.
    // Until then this tab must not check, refresh or clear the operator's own
    // session.
    if (isImpersonationEntry && !isImpersonating()) {
      set({ user: null, loading: false, serverUnreachable: false });
      return;
    }
    if (_initializing) return;
    _initializing = true;
    try {
      // Public capabilities are also needed on the login page. A failed config
      // request must not turn off verification or invalidate an existing session.
      await ensureAuthConfiguration();
      await hydrateSessionStorage();
      const { data, error, isNetworkError, status } = await authService.me();
      if (data && !error) {
        set({ user: data, loading: false, serverUnreachable: false });
      } else if (status === 429 || isNetworkError || (isImpersonating() && status !== 401 && status !== 403)) {
        // /auth/me shares the user's rate limit. Keep the session and let the
        // route show Retry until the server can confirm who is signed in.
        set({ loading: false, serverUnreachable: true });
      } else if (isImpersonating() || impersonationEnded()) {
        // The view-as session is over; never clear the operator's own session.
        markImpersonationEnded();
        set({ user: null, loading: false, serverUnreachable: false });
      } else {
        // Genuine auth failure (401, invalid token, etc.) — clear session
        await clearSession();
        set({ user: null, loading: false, serverUnreachable: false });
      }
    } catch {
      set({ user: null, loading: false, serverUnreachable: false });
    } finally {
      _initializing = false;
    }
  },

  signIn: async (email: string, password: string, rememberMe = true) => {
    const { data, error, code } = await authService.signin(email, password, rememberMe);
    if (code === 'email_verification_pending') return { error, verificationRequired: true };
    if (error || !data) return { error: error || 'Sign in failed' };

    if (data.requires_2fa && data.two_fa_token) {
      return { error: null, requires2FA: true, twoFAToken: data.two_fa_token };
    }
    if (!data.user) {
      return { error: 'Sign in failed' };
    }

    await persistAuthSession(data.user, data.access_token ?? '', data.refresh_token ?? '', rememberMe);
    return { error: null };
  },

  signInWithPasskey: async (emailHint?: string, rememberMe = true, options?: { useAutofill?: boolean }) => {
    const { data, error, cancelled } = await passkeyService.beginAuthentication(emailHint, rememberMe, options);
    if (cancelled) return { error: null, cancelled: true };
    if (error || !data) return { error: error || 'Passkey sign in failed' };

    if (data.requires_2fa && data.two_fa_token) {
      return { error: null, requires2FA: true, twoFAToken: data.two_fa_token };
    }
    if (!data.user) {
      return { error: 'Passkey sign in failed' };
    }

    await persistAuthSession(data.user, data.access_token ?? '', data.refresh_token ?? '', rememberMe);
    return { error: null };
  },

  verify2FASignIn: async (twoFaToken: string, code: string, useRecoveryCode: boolean, rememberMe = true) => {
    const { data, error } = await authService.verify2FASignin(twoFaToken, code, useRecoveryCode);
    if (error || !data) return { error: error || 'Verification failed' };

    await persistAuthSession(data.user, data.access_token, data.refresh_token, rememberMe);
    return { error: null };
  },

  signUp: async (email: string, password: string, fullName: string) => {
    const { data, error } = await authService.signup(email, password, fullName);
    if (error || !data) return { error: error || 'Sign up failed' };
    if ('verification_required' in data) {
      // Domain-restricted signup: no session until the email is confirmed.
      return { error: null, verificationRequired: true, email: data.email };
    }
    await persistAuthSession(data.user, data.access_token, data.refresh_token, false);
    const configuration = useAuthStore.getState().configuration;
    if (configuration?.signup_first_user) {
      // The first account has been claimed; later visitors follow the policy.
      set({ configuration: { ...configuration, signup_first_user: false } });
    }
    return { error: null };
  },

  signInDemo: async (email?: string) => {
    const { data, error } = await authService.demoSignin(email);
    if (error || !data) return { error: error || 'Demo sign in failed' };
    if (!data.user) {
      return { error: 'Demo sign in failed' };
    }

    await persistAuthSession(data.user, data.access_token ?? '', data.refresh_token ?? '', false);
    return { error: null };
  },

  signOut: async () => {
    if (isImpersonating()) {
      try { await endImpersonation(API_BASE); } catch {
        toast.error("Could not end the view-as session. Please retry.");
        return;
      }
      set({ user: null });
      return;
    }
    await authService.signout();
    await clearClientSession();
    set({ user: null });
    window.location.replace('/login');
  },

  updateUser: async (data: { full_name?: string; avatar_style?: string; avatar_seed?: string; avatar_background_mode?: string; avatar_background_color?: string }) => {
    const { data: updated, error } = await authService.updateProfile(data);
    if (error || !updated) {
      throw new Error(error || 'Failed to update profile');
    }
    set({ user: updated });
  },
}));

// Verification can finish in another tab or after an account switch. Never
// overwrite a different session or replace its profile with a public response.
export function markEmailVerified(userId: string, verifiedAt?: string) {
  useAuthStore.setState((state) => {
    if (state.user?.id !== userId || state.user.email_verified) return state;
    return { user: { ...state.user, email_verified: true, email_verified_at: verifiedAt } };
  });
}
