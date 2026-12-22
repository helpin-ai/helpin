// @vitest-environment jsdom
import { act } from 'react';
import { createRoot } from 'react-dom/client';
import { expect, it, vi } from 'vitest';
import { RedirectsTab } from '../RedirectsTab';

vi.mock('@/hooks/queries', () => ({
  useDocsSpaces: () => ({ data: [] }),
  useDocsCollections: () => ({ data: [] }),
  useDocsDocuments: () => ({ data: [] }),
}));

vi.mock('@/lib/services/docsRedirectService', () => ({
  docsRedirectService: {
    list: async () => {
      await new Promise(resolve => setTimeout(resolve, 10));
      return { data: { items: [], total: 0 } };
    },
  },
}));

it('keeps focus while searching and clearing an empty redirect list', async () => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true);
  vi.useFakeTimers();
  const host = document.createElement('div');
  document.body.append(host);
  const root = createRoot(host);
  const advance = (ms: number) => act(async () => { await vi.advanceTimersByTimeAsync(ms); });
  try {
    await act(async () => root.render(<RedirectsTab workspaceId="ws-1" editable={false} />));
    await advance(10);
    expect(host.textContent).toContain('No redirects yet');
    const input = host.querySelector<HTMLInputElement>('input[type="search"]')!;
    input.focus();
    act(() => {
      Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(input, '/missing');
      input.dispatchEvent(new Event('input', { bubbles: true }));
    });
    await advance(300);
    expect(document.activeElement).toBe(input);
    await advance(10);
    expect(host.textContent).toContain('No matching redirects');
    expect(document.activeElement).toBe(input);
    act(() => host.querySelector<HTMLButtonElement>('[aria-label="Clear search"]')!.click());
    await advance(300);
    expect(document.activeElement).toBe(input);
    await advance(10);
    expect(host.textContent).toContain('No redirects yet');
    expect(input.value).toBe('');
    expect(document.activeElement).toBe(input);
  } finally {
    act(() => root.unmount());
    host.remove();
    vi.useRealTimers();
    vi.unstubAllGlobals();
  }
});
