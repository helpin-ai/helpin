// @vitest-environment jsdom

import React, { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { AutomationActivityPage } from '../AutomationActivity';
import { AutomationActivityTable } from '../AutomationActivityTable';
import { defaultActivityColumns } from '../useActivityColumns';
import { TooltipProvider } from '@/components/ui/tooltip';
import { automationService } from '@/lib/services/automationService';
import type { AutomationTriggerExecutionListItem } from '@/lib/types';

vi.mock('@/components/pm/CodingSession/CodingSessionDrawer', () => ({
  CodingSessionDrawer: () => null,
}));
vi.mock('@/hooks/queries', () => ({
  useAgents: () => ({ data: [] }),
  useActivityPages: () => ({ data: { pages: [{ data: [], total: 0 }] } }),
  useWorkspaceMembers: () => ({ data: [] }),
  useAutomationOverview: () => ({
    data: {
      items: ['Release notes', 'Ticket triage', 'Ticket triage', ''].map((name, index) => ({
        inventory_id: `automation_rule:rule:rule-${index + 1}`,
        kind: 'automation_rule',
        title: 'Flows',
        scope_label: name,
        health: { status: 'healthy' },
      })),
    },
  }),
  useAutomationTriggerCatalog: () => ({ data: [] }),
  usePermissions: () => ({ canManageSettings: true, hasAny: () => true }),
  useWorkspaceAccess: () => ({}),
}));
vi.mock('@/stores/workspaceStore', () => ({
  useWorkspaceStore: () => ({ id: 'workspace-1', slug: 'example' }),
}));
vi.mock('@tanstack/react-router', async (importOriginal) => ({
  ...await importOriginal<typeof import('@tanstack/react-router')>(),
  useLocation: () => ({ pathname: '/w/example/automation/activity' }),
  useNavigate: () => vi.fn(),
}));
const measuredWindow = { fired_after: '2026-10-24T11:23:45.123Z', fired_before: '2026-10-25T11:23:45.123Z' };
const dayQuery = vi.fn(({ queryFn }: { queryFn: () => Promise<unknown> }) => ({
  data: { total: 145, failed: 2, window: measuredWindow }, queryFn,
}));
vi.mock('@tanstack/react-query', async (importOriginal) => ({
  ...await importOriginal<typeof import('@tanstack/react-query')>(),
  useQuery: (opts: Parameters<typeof dayQuery>[0]) => dayQuery(opts),
  useQueryClient: () => ({ invalidateQueries: vi.fn() }),
}));

(globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
HTMLElement.prototype.scrollIntoView = vi.fn();

let container: HTMLDivElement | null = null;
let root: Root | null = null;

afterEach(() => {
  act(() => root?.unmount());
  root = null;
  container?.remove();
  container = null;
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

function render(node: React.ReactNode) {
  container = document.createElement('div');
  document.body.appendChild(container);
  root = createRoot(container);
  act(() => root?.render(<TooltipProvider>{node}</TooltipProvider>));
}

const execution: AutomationTriggerExecutionListItem = {
  execution_id: 'execution-1',
  agent_id: 'agent-1',
  agent_name: 'Atlas',
  binding_id: 'binding-1',
  binding_kind: 'manual',
  binding_title: 'Manual run',
  target_type: 'workspace',
  target_id: 'workspace-1',
  target_title: 'Usermaven',
  run_id: 'run-1',
  status: 'completed',
  fired_at: '2026-08-11T09:00:00Z',
  started_at: '2026-08-11T09:00:00Z',
  completed_at: '2026-08-11T09:01:00Z',
};

it('shows saved flow names in the filter and applies their rule IDs', () => {
  vi.stubGlobal('ResizeObserver', class {
    observe() {}
    unobserve() {}
    disconnect() {}
  });
  const onSearchChange = vi.fn();
  render(<AutomationActivityPage search={{ reference_id: 'rule-1' }} onSearchChange={onSearchChange} />);

  const selectedFlow = Array.from(container!.querySelectorAll('button'))
    .find((button) => button.textContent === 'Release notes');
  expect(selectedFlow).toBeDefined();
  act(() => selectedFlow!.click());

  const options = Array.from(document.querySelectorAll<HTMLElement>('[role="option"]'));
  expect(options.map((option) => option.textContent)).toEqual(['Release notes', 'Ticket triage', 'Ticket triage', 'rule-4']);
  const list = document.querySelector('[role="listbox"]')!;
  for (const key of ['ArrowDown', 'ArrowDown', 'Enter']) {
    act(() => {
      list.dispatchEvent(new KeyboardEvent('keydown', { key, bubbles: true }));
    });
  }
  expect(onSearchChange).toHaveBeenCalledWith(expect.objectContaining({
    source: 'automation_rule',
    reference_id: 'rule-1,rule-3',
  }));
});

it('opens the exact measured 24h window and clears unrelated filters', async () => {
  vi.spyOn(Date, 'now').mockReturnValue(Date.parse(measuredWindow.fired_before));
  const list = vi.spyOn(automationService, 'listActivity').mockImplementation(async (_, filters) => ({
    data: { data: [], total: filters?.status === 'failed' ? 2 : 145, page: 1, total_pages: 1, per_page: 1 },
    error: null,
  }));
  const onSearchChange = vi.fn();
  render(<AutomationActivityPage search={{ agent_id: 'different' }} onSearchChange={onSearchChange} />);
  const { queryFn } = dayQuery.mock.lastCall![0];
  expect(await queryFn()).toEqual({ total: 145, failed: 2, window: measuredWindow });
  expect(list.mock.calls).toEqual([
    ['workspace-1', { ...measuredWindow, status: undefined, per_page: 1 }],
    ['workspace-1', { ...measuredWindow, status: 'failed', per_page: 1 }],
  ]);
  const metrics = container!.querySelectorAll<HTMLButtonElement>('.activity-metrics > button');
  expect(metrics).toHaveLength(3);
  expect(metrics[1].textContent).toContain('145');
  act(() => metrics[1].click());
  expect(onSearchChange).toHaveBeenLastCalledWith(expect.objectContaining({ ...measuredWindow, agent_id: undefined, status: undefined }));
  act(() => metrics[2].click());
  expect(onSearchChange).toHaveBeenLastCalledWith(expect.objectContaining({ ...measuredWindow, agent_id: undefined, status: 'failed' }));
});

function renderActivity(items: AutomationTriggerExecutionListItem[], options: Partial<React.ComponentProps<typeof AutomationActivityTable>> = {}) {
  const handlers = { onOpenRun: vi.fn(), onOpenFlow: vi.fn(), onResume: vi.fn() };
  render(<AutomationActivityTable columns={defaultActivityColumns} agents={new Map()} needsYou={false}
    workspaceSlug="example" canAct resumingRunId={null} items={items} {...handlers} {...options} />);
  return handlers;
}

function button(label: string) {
  return Array.from(container!.querySelectorAll('button')).find(el => el.textContent === label);
}

describe('Activity table', () => {
  it('groups activities by local day and shows trigger and starter separately by default', () => {
    renderActivity([execution, { ...execution, execution_id: 'older', fired_at: '2026-08-08T09:00:00Z' }]);
    expect(Array.from(container!.querySelectorAll('thead th'), th => th.textContent)).toEqual([
      'Activity', 'Outcome', 'Agent or flow', 'Trigger', 'Started by', 'Started', 'Duration',
    ]);
    expect(container!.querySelectorAll('th[scope="rowgroup"]')).toHaveLength(2);
  });

  it.each([false, true])('keeps the title, target, flow and approval independent (needsYou=%s)', needsYou => {
    const row = { ...execution, target_type: 'task', target_title: 'Fix login', target_key: 'APP-42',
      activity_title: 'Review login fix', reference_type: 'automation_rule', reference_id: 'rule-2',
      reference_title: 'Review changes', binding_kind: 'automation_rule',
      run_status: 'paused', pause_reason: 'human_approval' } as const;
    const handlers = renderActivity([row], { needsYou });
    act(() => button('Review login fix')!.click());
    const target = container!.querySelector('a.activity-work-link')!;
    expect(target.textContent).toBe('APP-42 · Fix login');
    expect(target.getAttribute('href')).toBe('/w/example/pm/tasks/workspace-1');
    expect(target.getAttribute('target')).toBe('_blank');
    act(() => button('Review changes')!.click());
    act(() => button('Review')!.click());
    expect(handlers.onOpenRun.mock.calls).toEqual([['run-1'], ['run-1']]);
    expect(handlers.onOpenFlow).toHaveBeenCalledOnce();
    expect(button('Approve')).toBeUndefined();
    expect(button('View run')).toBeUndefined();
    expect(container!.querySelector('button button')).toBeNull();
  });

  it.each([['human_input', 'Respond'], ['authentication', 'Sign in']] as const)('opens the run for %s', (pause_reason, action) => {
    const { onOpenRun } = renderActivity([{ ...execution, run_status: 'paused', pause_reason, last_step: 'request_user_input' }]);
    act(() => button(action)!.click());
    expect(onOpenRun).toHaveBeenCalledWith('run-1');
  });

  it('separates the reason from the action and measures only this pause', () => {
    const now = Date.parse('2026-12-01T10:00:00Z');
    vi.spyOn(Date, 'now').mockReturnValue(now);
    const { onResume, onOpenRun } = renderActivity([{
      ...execution, run_status: 'paused', pause_reason: 'manual', chat_id: 'chat', manual_resume: 'available',
      run_created_at: execution.fired_at, waiting_since: new Date(now - 300_000).toISOString(),
    }], { needsYou: true });
    expect(Array.from(container!.querySelectorAll('thead th'), th => th.textContent)).toEqual([
      'Activity', 'Action', 'Agent or flow', 'Trigger', 'Started by', 'Started', 'Waiting',
    ]);
    const cells = container!.querySelectorAll('.activity-run td');
    expect(cells[0].querySelector('[data-slot=badge]')?.textContent).toBe('Paused');
    expect(cells[1].textContent).toBe('Resume');
    expect(cells[6].textContent).toBe('5m');
    act(() => button('Resume')!.click());
    expect(onResume).toHaveBeenCalledWith('run-1', 'chat');
    expect(onOpenRun).not.toHaveBeenCalled();
  });

  it('opens the details when a manual pause cannot be resumed by this viewer', () => {
    const handlers = renderActivity([{ ...execution, run_status: 'paused', pause_reason: 'manual' }], { needsYou: true });
    expect(button('Resume')).toBeUndefined();
    act(() => button('Review')!.click());
    expect(handlers.onOpenRun).toHaveBeenCalledWith('run-1');
    expect(handlers.onResume).not.toHaveBeenCalled();
  });

  it('keeps Resume disabled until the runtime acknowledges a request', () => {
    renderActivity([{ ...execution, run_status: 'paused', pause_reason: 'manual', manual_resume: 'pending' }], { needsYou: true });
    expect(button('Resuming…')?.disabled).toBe(true);
  });

  it('does not present a legacy creation time as time waiting or a finish step as a question', () => {
    renderActivity([{ ...execution, run_status: 'paused', pause_reason: 'human_input',
      run_created_at: execution.fired_at, last_step: 'finish_turn' }], { needsYou: true });
    const cells = container!.querySelectorAll('.activity-run td');
    expect(cells[0].textContent).toContain('Needs input');
    expect(cells[1].textContent).toBe('Review');
    expect(cells[6].textContent).toBe('—');
    expect(cells[0].textContent).not.toContain('Waiting');
  });

  it('uses the subject and confirmed reply while keeping a link to the exact message', () => {
    renderActivity([{ ...execution, target_type: 'support_conversation', target_id: 'c', trigger_type: 'support_chat',
      target_title: 'Billing question', run_status: 'cancelled', results: [
        { entity_type: 'support_conversation', entity_id: 'c', action: 'Replied in', title: 'Billing question',
          detail_type: 'message', detail_id: 'm' },
      ] }]);
    expect(button('Billing question')).toBeDefined();
    expect(container!.querySelector('.activity-run td:nth-child(2)')?.textContent).toBe('Reply sent');
    expect(container!.querySelector('a')?.getAttribute('href')).toBe('/w/example/support/c#message-m');
  });

  it('opens verified results directly and keeps the overflow list in Activity', () => {
    const row = { ...execution, target_type: 'repository', target_title: 'example/docs', pull_request_number: 4, results: [
      { entity_type: 'document', entity_id: 'doc-1', title: 'Release notes', action: 'Updated', detail_type: 'block', detail_id: 'section-1' },
      { entity_type: 'support_conversation', entity_id: 'conversation-2', title: 'Question', action: 'Replied in', detail_type: 'message', detail_id: 'reply-2' },
      { entity_type: 'task', entity_id: 'task-3', title: 'Fix login', action: 'Commented on', detail_type: 'comment', detail_id: 'comment-3' },
    ] };
    const handlers = renderActivity([row]);
    expect(container!.querySelector('a')?.getAttribute('href')).toBe('/w/example/docs/documents/doc-1#block-section-1');
    act(() => button('+2 more')!.click());
    const drawer = document.querySelector('[role="dialog"]')!;
    const links = Array.from(drawer.querySelectorAll('a'));
    expect(links.map(a => a.getAttribute('href'))).toEqual([
      '/w/example/docs/documents/doc-1#block-section-1', '/w/example/support/conversation-2#message-reply-2',
      '/w/example/pm/tasks/task-3#comment-comment-3', 'https://github.com/example/docs/pull/4',
    ]);
    expect(links.every(a => a.target === '_blank' && a.relList.contains('noopener') && a.getAttribute('aria-label')?.includes('new tab'))).toBe(true);
    expect(handlers.onOpenRun).not.toHaveBeenCalled();
    act(() => Array.from(drawer.querySelectorAll('button')).find(b => b.textContent === 'Open run')!.click());
    expect(handlers.onOpenRun).toHaveBeenCalledWith('run-1');
  });

  it('keeps failed detail in a keyboard-accessible status tooltip', () => {
    renderActivity([{ ...execution, status: 'failed', error_message: 'Connection refused' }]);
    const badge = container!.querySelector('[data-slot="tooltip-trigger"]');
    expect(badge?.textContent).toBe('Failed');
    expect(badge?.getAttribute('tabindex')).toBe('0');
    expect(container!.textContent).not.toContain('Connection refused');
  });

  it('keeps actions out of idle rows and read-only views', () => {
    renderActivity([{ ...execution, run_status: 'paused', pause_reason: 'human_approval' }], { canAct: false });
    expect(container!.textContent).toContain('Needs approval');
    expect(button('Review')).toBeUndefined();
    expect(button('Approve')).toBeUndefined();
  });

  it('shows why a condition skipped its action without inventing a run', () => {
    renderActivity([{ ...execution, run_id: undefined, condition_outcome: 'uncertain', status: 'skipped' }]);
    expect(container!.textContent).toContain('Condition was uncertain — action skipped');
    expect(container!.textContent).toContain('Flow condition');
    expect(container!.querySelector('button.activity-headline')).toBeNull();
  });

  it('folds Started by into Trigger and supports optional technical columns', () => {
    renderActivity([{ ...execution, actor_name: 'Alex', last_step: 'search_docs' }], { columns: { actor: false, step: true, id: true } });
    expect(container!.querySelector('thead')!.textContent).not.toContain('Started by');
    expect(container!.querySelector('tbody td:nth-child(4)')!.textContent).toContain('By Alex');
    expect(container!.querySelector('thead')!.textContent).toContain('Last step');
    expect(container!.querySelector('thead')!.textContent).toContain('Run ID');
  });
});
