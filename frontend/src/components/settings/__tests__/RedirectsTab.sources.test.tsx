// @vitest-environment jsdom
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { TooltipProvider } from '@/components/ui/tooltip';
import { redirectSourceLabel } from '@/lib/docsRedirectSources';
import { RedirectsTab } from '../RedirectsTab';

const get = vi.hoisted(() => vi.fn());
vi.mock('@/lib/api', () => ({ api: { get } }));
vi.mock('@/hooks/queries', () => ({
  useDocsSpaces: () => ({ data: [] }),
  useDocsCollections: () => ({ data: [] }),
  useDocsDocuments: () => ({ data: [] }),
}));

describe('redirect source labels', () => {
  it.each([
    ['manual', null, 'Manual (legacy)'],
    ['manual', 'manual', 'Manual'],
    ['manual', 'mcp', 'MCP'],
    ['manual', 'cli', 'CLI'],
    ['manual', 'api', 'API'],
    ['imported', 'helpscout_public', 'Help Scout'],
    ['imported', 'csv', 'CSV import'],
    ['imported', null, 'Imported'],
    ['imported', 'new-provider', 'new-provider'],
    ['auto_article_move', null, 'Article move'],
    ['auto_collection_rename', null, 'Collection rename'],
    ['slug_change', null, 'Slug change'],
  ] as const)('labels %s from %s', (type, source_system, expected) => {
    expect(redirectSourceLabel({ type, source_system })).toBe(expected);
  });
});

describe('redirect source filter', () => {
  let root: Root;
  const click = async (selector: string) => {
    await act(async () => document.querySelector<HTMLElement>(selector)!.click());
  };
  const lastQuery = () => new URL(get.mock.lastCall![0], 'https://example.test').searchParams;
  const row = {
    id: 'one', type: 'imported', source_system: 'helpscout', created_at: '2026-01-01',
    source_path: '/article/old', target_collection_slug: 'guides',
  };
  const results = { data: { items: [row], total: 25 } };
  const openSource = () => click('button[aria-label="Filter by source"]');

  beforeEach(async () => {
    vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true);
    vi.stubGlobal('ResizeObserver', class { observe() {} unobserve() {} disconnect() {} });
    HTMLElement.prototype.scrollIntoView = vi.fn();
    get.mockResolvedValue(results);
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    await act(async () => root.render(
      <TooltipProvider><RedirectsTab workspaceId="ws" editable /></TooltipProvider>,
    ));
  });

  afterEach(() => {
    act(() => root.unmount());
    document.body.innerHTML = '';
    vi.unstubAllGlobals();
    get.mockReset();
  });

  it('keeps the selected page after the initial search debounce interval', async () => {
    const next = [...document.querySelectorAll('button')].find(button => button.textContent === 'Next')!;
    await act(async () => next.click());
    await act(async () => { await new Promise(resolve => setTimeout(resolve, 350)); });
    expect(lastQuery().get('page')).toBe('2');
  });

  it('uses one Source column and resets pagination and selection when filtering', async () => {
    const headers = [...document.querySelectorAll('th')].map(th => th.textContent);
    expect(headers).toContain('Source');
    expect(headers).not.toContain('Type');
    expect(document.querySelector('tbody')?.textContent).toContain('Help Scout');
    const next = [...document.querySelectorAll('button')].find(button => button.textContent === 'Next')!;
    await act(async () => next.click());
    expect(lastQuery().get('page')).toBe('2');
    await click('tbody [role="checkbox"]');
    expect(document.body.textContent).toContain('Delete 1');
    get.mockResolvedValueOnce({ data: { items: [], total: 0 } });
    await openSource();
    await click('[cmdk-item][data-value="mcp"]');
    expect(lastQuery().get('source')).toBe('mcp');
    expect(lastQuery().get('page')).toBe('1');
    expect(document.body.textContent).not.toContain('Delete 1');
    expect(document.body.textContent).toContain('No matching redirects');
    await click('[aria-label="Remove Source filter"]');
    expect(lastQuery().has('source')).toBe(false);
    expect(document.querySelector('tbody')?.textContent).toContain('Help Scout');
  });

  it('hides the previous results if the selected source fails to load', async () => {
    get.mockResolvedValueOnce({ error: 'Offline' });
    await openSource();
    await click('[cmdk-item][data-value="mcp"]');
    expect(document.querySelector('tbody')).toBeNull();
    expect(document.querySelector('[role="alert"]')?.textContent).toContain('Couldn’t load redirects');
    get.mockResolvedValueOnce({ data: { items: [], total: 0 } });
    const retry = [...document.querySelectorAll('button')].find(button => button.textContent === 'Retry')!;
    await act(async () => retry.click());
    expect(lastQuery().get('source')).toBe('mcp');
    expect(document.body.textContent).toContain('No matching redirects');
  });

  it('keeps the active source when an earlier request finishes late', async () => {
    let finish!: (data: typeof results) => void;
    get.mockReturnValueOnce(new Promise<typeof results>(resolve => { finish = resolve; }));
    await openSource();
    await click('[cmdk-item][data-value="helpscout"]');
    get.mockResolvedValueOnce({ data: { items: [{ ...row, type: 'manual', source_system: 'cli' }], total: 1 } });
    await openSource();
    await click('[cmdk-item][data-value="cli"]');
    await act(async () => finish(results));
    expect(document.querySelector('tbody')?.textContent).toContain('CLI');
    expect(document.querySelector('tbody')?.textContent).not.toContain('Help Scout');
  });
});
