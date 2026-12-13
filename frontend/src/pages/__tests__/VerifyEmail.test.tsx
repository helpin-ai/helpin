// @vitest-environment jsdom
import { act, StrictMode, type ReactNode } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { authService } from '@/lib/services/authService';
import { useAuthStore } from '@/stores/authStore';
import { AuthenticatedLayout } from '@/components/layout/AuthenticatedLayout';
import { TooltipProvider } from '@/components/ui/tooltip';
import { passkeyService } from '@/lib/services/passkeyService';
import Login from '../Login';
import VerifyEmail from '../VerifyEmail';

let token: unknown;
vi.mock('@tanstack/react-router', () => ({
  Link: ({ to, children }: { to: string; children: ReactNode }) => <a href={to}>{children}</a>,
  useSearch: () => ({ token }),
  useNavigate: () => vi.fn(),
  useLocation: () => ({ pathname: '/workspaces', search: {} }),
  Outlet: () => null,
}));
vi.mock('@/components/layout/PublicPageShell', () => ({
  PublicPageShell: ({ children }: { children: ReactNode }) => <main>{children}</main>,
}));

globalThis.IS_REACT_ACT_ENVIRONMENT = true;
const session = { id: 'alice', email: 'alice@example.com', full_name: 'Alice', email_verified: false, created_at: '', updated_at: '' };
const success = { data: { id: 'alice', email_verified: true as const, email_verified_at: '2026-01-01T00:00:00Z' }, error: null };
const expired = { data: null, error: 'expired', status: 400, code: 'expired_verification_link' };
let root: Root;
let page: HTMLDivElement;

async function render() {
  await act(async () => root.render(<StrictMode><VerifyEmail /></StrictMode>));
}

function setInput(input: Element, value: string) {
  act(() => {
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(input, value);
    input.dispatchEvent(new Event('input', { bubbles: true }));
  });
}

beforeEach(() => {
  token = 'first';
  useAuthStore.setState({ user: null, loading: false });
  page = document.createElement('div');
  document.body.appendChild(page);
  root = createRoot(page);
});

afterEach(() => {
  act(() => root.unmount());
  page.remove();
  vi.useRealTimers();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

describe('Email verification', () => {
  it.each(['before', 'after'])('verifies once when the session loads %s the response', async (timing) => {
    useAuthStore.setState({ loading: true });
    const response = Promise.withResolvers<typeof success>();
    const verify = vi.spyOn(authService, 'verifyEmail').mockReturnValue(response.promise);
    await render();
    const restore = () => act(() => useAuthStore.setState({ user: session, loading: false }));
    if (timing === 'before') restore();
    await act(async () => response.resolve(success));
    if (timing === 'after') restore();
    expect(verify).toHaveBeenCalledTimes(1);
    expect(page.textContent).toContain('Email verified');
    expect(page.querySelector('a')?.href).toContain('/workspaces');
    expect(useAuthStore.getState().user).toEqual({ ...session, email_verified: true, email_verified_at: success.data.email_verified_at });
  });

  it('refreshes a stale verification banner when returning to the original tab', async () => {
    useAuthStore.setState({ user: session });
    const me = vi.spyOn(authService, 'me')
      .mockResolvedValueOnce({ data: { ...session, id: 'bob', email_verified: true }, error: null })
      .mockResolvedValueOnce({ data: { ...session, email_verified: true }, error: null });
    await act(async () => root.render(<AuthenticatedLayout auth={useAuthStore.getState()} />));
    expect(page.textContent).toContain('Resend email');
    await act(async () => { window.dispatchEvent(new Event('focus')); });
    expect(page.textContent).toContain('Resend email');
    await act(async () => { window.dispatchEvent(new Event('focus')); });
    expect(page.textContent).not.toContain('Resend email');
    expect(me).toHaveBeenCalledTimes(2);
  });

  it('offers an explicit resend on pending sign-in and clears it when the address changes', async () => {
    vi.stubGlobal('ResizeObserver', class {
      observe() {}
      unobserve() {}
      disconnect() {}
    });
    vi.spyOn(passkeyService, 'isSupported').mockReturnValue(false);
    vi.spyOn(authService, 'signin').mockResolvedValue({
      data: null, error: 'Verify your email', code: 'email_verification_pending', status: 403,
    });
    const request = vi.spyOn(authService, 'requestVerification').mockResolvedValue({ data: { message: 'accepted' }, error: null });
    await act(async () => root.render(<TooltipProvider><Login /></TooltipProvider>));
    const input = page.querySelector('#email')!;
    setInput(input, session.email);
    await act(async () => {
      page.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
    });
    expect(request).not.toHaveBeenCalled();
    const resend = Array.from(page.querySelectorAll('button')).find((button) => button.textContent === 'Resend email')!;
    await act(async () => resend.click());
    expect(request).toHaveBeenCalledWith({ email: session.email });
    setInput(input, 'bob@example.com');
    expect(page.textContent).not.toContain('Check your email');
  });

  it('lets a signed-out user sign in after verification without creating a session', async () => {
    vi.spyOn(authService, 'verifyEmail').mockResolvedValue(success);
    await render();
    expect(page.querySelector('a')?.href).toContain('/login');
    expect(useAuthStore.getState().user).toBeNull();
  });

  it('does not verify or continue into another signed-in account', async () => {
    const other = { ...session, id: 'bob', email: 'bob@example.com' };
    useAuthStore.setState({ user: other });
    vi.spyOn(authService, 'verifyEmail').mockResolvedValue(success);
    await render();
    expect(page.textContent).toContain('different account');
    expect(page.querySelector('a')?.href).toContain('/login');
    expect(useAuthStore.getState().user).toBe(other);
  });

  it('ignores a late response from a previous link', async () => {
    const first = Promise.withResolvers<typeof expired>();
    vi.spyOn(authService, 'verifyEmail').mockReturnValueOnce(first.promise).mockResolvedValueOnce(success);
    await render();
    token = 'second';
    await render();
    await act(async () => first.resolve(expired));
    expect(page.textContent).toContain('Email verified');
  });

  it('retries temporary errors without sending mail', async () => {
    const verify = vi.spyOn(authService, 'verifyEmail')
      .mockResolvedValueOnce({ data: null, error: 'network', isNetworkError: true })
      .mockResolvedValueOnce(success);
    await render();
    expect(page.querySelector('button')?.textContent).toBe('Try again');
    await act(async () => page.querySelector('button')!.click());
    expect(verify).toHaveBeenCalledTimes(2);
    expect(page.textContent).toContain('Email verified');
  });

  it('requests a replacement for the expired link, even when signed into a different account', async () => {
    vi.useFakeTimers();
    useAuthStore.setState({ user: { ...session, id: 'bob' } });
    vi.spyOn(authService, 'verifyEmail').mockResolvedValue(expired);
    const request = vi.spyOn(authService, 'requestVerification').mockResolvedValue({ data: { message: 'accepted' }, error: null });
    await render();
    expect(page.querySelector('input')).toBeNull();
    expect(request).not.toHaveBeenCalled();
    const button = page.querySelector('button')!;
    await act(async () => button.click());
    expect(request).toHaveBeenCalledWith({ token: 'first' });
    expect(page.textContent).toContain('Check your email');
    expect(page.textContent).not.toContain('no longer valid');
    expect(page.textContent).toContain('spam folder');
    expect(button.disabled).toBe(true);
    act(() => vi.advanceTimersByTime(60000));
    expect(button.disabled).toBe(false);
  });

  it.each([undefined, ['a', 'b'], 'unknown'])('recovers without a recognized token (%s)', async (value) => {
    token = value;
    const verify = vi.spyOn(authService, 'verifyEmail').mockResolvedValue({ ...expired, code: 'invalid_verification_link' });
    const request = vi.spyOn(authService, 'requestVerification').mockResolvedValue({ data: { message: 'accepted' }, error: null });
    await render();
    expect(verify).toHaveBeenCalledTimes(value === 'unknown' ? 1 : 0);
    const input = page.querySelector('input')!;
    setInput(input, 'dev@example.com');
    await act(async () => page.querySelector('button')!.click());
    expect(request).toHaveBeenCalledWith({ email: 'dev@example.com' });
  });

  it('permits retry after an unsuccessful resend request', async () => {
    vi.spyOn(authService, 'verifyEmail').mockResolvedValue(expired);
    vi.spyOn(authService, 'requestVerification').mockResolvedValue({ status: 503, data: null, error: 'unavailable' });
    await render();
    await act(async () => page.querySelector('button')!.click());
    expect(page.querySelector('[role=alert]')?.textContent).toContain('try again');
    expect(page.querySelector('button')!.disabled).toBe(false);
  });
});
