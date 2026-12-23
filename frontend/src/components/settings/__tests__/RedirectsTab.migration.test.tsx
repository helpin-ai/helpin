// @vitest-environment jsdom
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { TooltipProvider } from '@/components/ui/tooltip';
import { redirectCsv } from '@/lib/docsRedirectCsv';
import { RedirectsTab } from '../RedirectsTab';

const api = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), patch: vi.fn() }));
vi.mock('@/lib/api', () => ({ api }));

const base = 'https://docs.example.test/help';
const destination = {
  path: '/articles/intro-aabbccdd', title: 'Intro', public_id: 'aabbccdd', kind: 'article',
  space_id: 's1', space_name: 'Guides', locale: 'en', collection_slug: 'docs',
};
const rule = {
  id: 'one', type: 'manual', source_system: 'cli', source_path: '/old', target_path: destination.path,
  target_collection_slug: 'docs', created_at: '2026-01-01', status: 'published', destination,
};
const list = { items: [rule], base_url: base, total: 1, missing: 0, published: 1 };
const batch = { id: 'backup', created: 1, updated: 0, filename: 'pages.csv', created_at: '2026-01-01' };
let root: Root;
const button = (label: string) => [...document.querySelectorAll('button')].find(item => item.textContent?.trim() === label)!;
const click = (label: string) => act(async () => button(label).click());
const select = (selector: string) => act(async () => document.querySelector<HTMLElement>(selector)!.click());
const advance = (ms: number) => act(async () => { await vi.advanceTimersByTimeAsync(ms); });

beforeEach(async () => {
  vi.useFakeTimers();
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true);
  vi.stubGlobal('ResizeObserver', class { observe() {} unobserve() {} disconnect() {} });
  HTMLElement.prototype.scrollIntoView = vi.fn();
  const host = document.createElement('div');
  document.body.append(host);
  root = createRoot(host);
  api.get.mockResolvedValue({ data: list });
  await act(async () => root.render(<TooltipProvider><RedirectsTab workspaceId="ws" editable /></TooltipProvider>));
});

afterEach(() => {
  act(() => root.unmount());
  document.body.innerHTML = '';
  vi.unstubAllGlobals();
  vi.useRealTimers();
  vi.resetAllMocks();
});

it('links old paths and exact destinations under the configured mount and saves the verified path', async () => {
  const links = [...document.querySelectorAll<HTMLAnchorElement>('tbody a')];
  expect(links.map(link => link.href)).toEqual([base + '/old', base + destination.path]);
  const targetCell = links[1].closest('td');
  expect(targetCell?.textContent).toContain(destination.title);
  expect(targetCell?.textContent).toContain(destination.path);
  expect(links.every(link => link.target === '_blank' && link.rel.includes('noopener'))).toBe(true);
  api.get.mockResolvedValueOnce({ data: [destination] });
  api.post.mockResolvedValueOnce({ data: { rows: [{ source_path: '/old', destination, before: rule }] } });
  api.patch.mockResolvedValue({ data: rule });
  await select('[aria-label="Edit redirect /old"]');
  expect(button('Save changes').disabled).toBe(true);
  await advance(260);
  expect(button('Save changes').disabled).toBe(false);
  const dialog = document.querySelector<HTMLElement>('[data-slot="dialog-content"]')!;
  expect(dialog.textContent).toContain('Destination URL');
  expect(dialog.textContent?.split(destination.path)).toHaveLength(2);
  expect(dialog.textContent).toContain(base + destination.path);
  expect(dialog.textContent).not.toMatch(/301|One hop|Current destination/);
  expect(dialog.querySelector('a[aria-label="Open destination in a new tab"]')?.getAttribute('href')).toBe(base + destination.path);
  expect(dialog.querySelector('button[aria-label="Copy destination"]')).not.toBeNull();
  await click('Save changes');
  expect(api.patch).toHaveBeenCalledWith('/docs/redirects/one?workspace_id=ws', { source_path: '/old', target_path: destination.path });
});

it('shows only the verified path and its copy action when the Help Center has no domain', async () => {
  api.get.mockResolvedValueOnce({ data: { ...list, base_url: '' } });
  await act(async () => root.render(<TooltipProvider><RedirectsTab workspaceId="other" editable /></TooltipProvider>));
  api.get.mockResolvedValueOnce({ data: [destination] });
  api.post.mockResolvedValueOnce({ data: { rows: [{ source_path: '/old', destination, before: rule }] } });
  await select('[aria-label="Edit redirect /old"]');
  await advance(260);
  const dialog = document.querySelector<HTMLElement>('[data-slot="dialog-content"]')!;
  expect(dialog.textContent).toContain('Destination path');
  expect(dialog.textContent?.split(destination.path)).toHaveLength(2);
  expect(dialog.textContent).toContain('Copy path');
  expect(dialog.querySelector('a, [aria-label="Copy destination"]')).toBeNull();
});

it('keeps blocked rows out of the selected import and asks for confirmation before writing', async () => {
  const csv = 'source_path,target_path\n/a,/articles/intro\n/b,/missing\n';
  const review = { token: 'checked', rows: [
    { row: 1, action: 'create', source_path: '/a', target_path: '/articles/intro', destination },
    { row: 2, action: 'blocked', source_path: '/b', target_path: '/missing', problem: 'Missing page' },
  ] };
  api.post.mockResolvedValueOnce({ data: review }).mockResolvedValueOnce({ data: batch });
  await click('Import CSV');
  const input = document.querySelector<HTMLInputElement>('input[type=file]')!;
  Object.defineProperty(input, 'files', { value: [{ name: 'pages.csv', arrayBuffer: async () => new TextEncoder().encode(csv).buffer }] });
  await act(async () => input.dispatchEvent(new Event('change', { bubbles: true })));
  expect(document.body.textContent).toContain('Missing page');
  expect(document.querySelector<HTMLButtonElement>('[aria-label="Select row 2"]')!.disabled).toBe(true);
  await click('Apply 1 redirect');
  expect(api.post).toHaveBeenCalledTimes(1);
  expect(api.post).toHaveBeenCalledWith('/docs/redirects/preview?workspace_id=ws', { csv });
  await click('Apply changes');
  expect(api.post).toHaveBeenLastCalledWith('/docs/redirects/imports?workspace_id=ws', {
    csv, filename: 'pages.csv', token: 'checked', selected_rows: [1],
  });
});

it('shows ambiguous choices, disables the current page and rechecks the CSV after a fix', async () => {
  const csv = 'source_path,target_path\n/old,/docs/intro\n';
  const row = { row: 1, action: 'blocked', source_path: '/old', target_path: '/docs/intro', problem: 'Multiple matches',
    candidates: [{ ...destination, path: '/old', space_name: 'Old space' }, destination] };
  const fixed = { row: 1, action: 'create', source_path: '/old', target_path: destination.path, destination };
  const blocked = { data: { rows: [row], token: 'blocked' } };
  const ready = { data: { rows: [fixed], token: 'checked' } };
  api.post.mockResolvedValueOnce(blocked).mockResolvedValueOnce(blocked).mockResolvedValueOnce(ready).mockResolvedValueOnce(ready);
  api.get.mockResolvedValueOnce({ data: row.candidates });
  await click('Import CSV');
  const input = document.querySelector<HTMLInputElement>('input[type=file]')!;
  Object.defineProperty(input, 'files', { value: [{ name: 'pages.csv', arrayBuffer: async () => new TextEncoder().encode(csv).buffer }] });
  await act(async () => input.dispatchEvent(new Event('change', { bubbles: true })));
  await click('Fix');
  await advance(260);
  const choices = [...document.querySelectorAll<HTMLButtonElement>('[role=dialog] button')].filter(el => el.textContent?.includes('Intro'));
  expect(choices[0].disabled).toBe(true);
  await act(async () => choices[1].click());
  await advance(260);
  await click('Use destination');
  expect(api.post).toHaveBeenLastCalledWith('/docs/redirects/preview?workspace_id=ws', { csv: redirectCsv([fixed]) });
  expect(button('Apply 1 redirect').disabled).toBe(false);
  expect(api.patch).not.toHaveBeenCalled();
});

it.each([true, false])('guards restore when the backup conflict flag is %s', async conflict => {
  api.get.mockResolvedValueOnce({ data: [batch] }).mockResolvedValueOnce({ data: {
    ...batch, changes: [{ after: rule, before: null, conflict }],
  } });
  await click('History');
  await click('View backup');
  expect(button('Restore backup').disabled).toBe(conflict);
  expect(document.body.textContent).not.toContain('Only the rules');
  if (conflict) {
    expect(document.querySelector('[role=alert]')?.textContent).toContain('blocked');
    return;
  }
  api.post.mockResolvedValue({ data: {} });
  await click('Restore backup');
  expect(api.post).not.toHaveBeenCalled();
  await click('Restore');
  expect(api.post).toHaveBeenCalledWith('/docs/redirects/imports/backup/restore?workspace_id=ws', {});
});

it('quotes paths containing CSV delimiters', () => {
  expect(redirectCsv([{ source_path: '/a,b"c', target_path: '/other' }])).toBe('source_path,target_path\r\n"/a,b""c","/other"\r\n');
});
