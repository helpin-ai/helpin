import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
  configureSessionStorage,
  createMemorySessionStorage,
  getSessionStorage,
} from '@helpin-ai/support-core';
import { authService } from '@/lib/services/authService';
import { useAuthStore } from '../authStore';

const originalStorage = getSessionStorage();
const user = { id: 'alice', email: 'alice@example.com', full_name: 'Alice', created_at: '', updated_at: '' };
const limited = { data: null, error: 'Too many requests', status: 429, retryAt: Date.now() + 15_000 };

beforeEach(() => {
  configureSessionStorage(createMemorySessionStorage({ accessToken: 'access', refreshToken: 'refresh' }));
  vi.spyOn(authService, 'config').mockResolvedValue({ data: null, error: null });
});

afterEach(() => {
  vi.restoreAllMocks();
  configureSessionStorage(originalStorage);
  useAuthStore.setState(useAuthStore.getInitialState(), true);
});

describe('session checks', () => {
  it('keeps the session through repeated 429s and restores the user on retry', async () => {
    const me = vi.spyOn(authService, 'me').mockResolvedValue(limited);
    const { initialize } = useAuthStore.getState();
    await initialize();
    await initialize();

    expect(useAuthStore.getState()).toMatchObject({ user: null, loading: false, serverUnreachable: true, sessionRetryAt: limited.retryAt });
    expect(getSessionStorage().getAccessToken()).toBe('access');
    expect(getSessionStorage().getRefreshToken()).toBe('refresh');

    me.mockResolvedValue({ data: user, error: null });
    await initialize();
    expect(useAuthStore.getState()).toMatchObject({ user, loading: false, serverUnreachable: false });
    expect(useAuthStore.getState().sessionRetryAt).toBeUndefined();
  });

  it('returns to manual retry if the network fails after a rate limit', async () => {
    vi.spyOn(authService, 'me').mockResolvedValueOnce(limited)
      .mockResolvedValueOnce({ data: null, error: 'Network error', isNetworkError: true });
    const { initialize } = useAuthStore.getState();
    await initialize();
    await initialize();
    expect(useAuthStore.getState().serverUnreachable).toBe(true);
    expect(useAuthStore.getState().sessionRetryAt).toBeUndefined();
  });

  it('keeps an existing user when the session check is rate limited', async () => {
    useAuthStore.setState({ user });
    vi.spyOn(authService, 'me').mockResolvedValue(limited);
    await useAuthStore.getState().initialize();
    expect(useAuthStore.getState().user).toBe(user);
  });

  it.each([401, 403])('clears the session when a retry confirms HTTP %i', async (status) => {
    vi.spyOn(authService, 'me').mockResolvedValueOnce(limited)
      .mockResolvedValueOnce({ data: null, error: 'Unauthorized', status });
    const { initialize } = useAuthStore.getState();
    await initialize();
    await initialize();
    expect(useAuthStore.getState()).toMatchObject({ user: null, loading: false, serverUnreachable: false });
    expect(getSessionStorage().getAccessToken()).toBeNull();
    expect(getSessionStorage().getRefreshToken()).toBeNull();
  });
});
