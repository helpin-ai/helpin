// @vitest-environment jsdom

import React, { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { AutomationActivityPage } from '../AutomationActivity';
import { AutomationActivityTable, defaultActivityColumns } from '../AutomationActivityTable';
import { TooltipProvider } from '@/components/ui/tooltip';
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
vi.mock('@tanstack/react-query', async (importOriginal) => ({
  ...await importOriginal<typeof import('@tanstack/react-query')>(),
  useQuery: () => ({ data: { data: [] } }),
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

function renderActivity(items: AutomationTriggerExecutionListItem[], options: Partial<React.ComponentProps<typeof AutomationActivityTable>> = {}) {
  const handlers = { onOpenRun: vi.fn(), onOpenFlow: vi.fn(), onApprove: vi.fn() };
  render(<AutomationActivityTable columns={defaultActivityColumns} agents={new Map()} needsYou={false}
    workspaceSlug="example" canAct approvingRunId={null} items={items} {...handlers} {...options} />);
  return handlers;
}

function button(label: string) {
  return Array.from(container!.querySelectorAll('button')).find(el => el.textContent === label);
}

describe('Activity table', () => {
  it('groups activities by local day and shows trigger and starter separately by default', () => {
    renderActivity([execution, { ...execution, execution_id: 'older', fired_at: '2026-08-08T09:00:00Z' }]);
    expect(Array.from(container!.querySelectorAll('thead th'), th => th.textContent)).toEqual([
      'Activity', 'Status', 'Agent or flow', 'Trigger', 'Started by', 'Started', 'Duration',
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
    act(() => button('Approve')!.click());
    expect(handlers.onOpenRun.mock.calls).toEqual([['run-1']]);
    expect(handlers.onOpenFlow).toHaveBeenCalledOnce();
    expect(handlers.onApprove).toHaveBeenCalledWith('run-1');
    expect(button('View run')).toBeUndefined();
    expect(container!.querySelector('button button')).toBeNull();
  });

  it.each([['human_input', 'Respond'], ['authentication', 'Sign in']] as const)('opens the run for %s', (pause_reason, action) => {
    const { onOpenRun } = renderActivity([{ ...execution, run_status: 'paused', pause_reason }]);
    act(() => button(action)!.click());
    expect(onOpenRun).toHaveBeenCalledWith('run-1');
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
