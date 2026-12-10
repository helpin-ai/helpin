// @vitest-environment jsdom
import { act } from 'react';
import { createRoot } from 'react-dom/client';
import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  FieldsPopoverContent,
  TableCellCopyAction,
  TableMonogram,
  TablePill,
  TableSummaryFooter,
} from '../data-table-primitives';

(globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

afterEach(() => {
  document.body.innerHTML = '';
  vi.restoreAllMocks();
});

describe('data-table-primitives', () => {
  it('renders TableSummaryFooter with default Filled and Sum aggregations', async () => {
    const rows = [
      { id: '1', name: 'Acme', amount: 1000 },
      { id: '2', name: 'Globex', amount: 2500 },
      { id: '3', name: '', amount: null },
    ];
    const container = document.createElement('div');
    document.body.appendChild(container);
    const root = createRoot(container);

    await act(async () => {
      root.render(
        <TableSummaryFooter
          rows={rows}
          defaultAggregations={{ name: 'filled', amount: 'sum' }}
          columns={[
            { id: 'select', defSize: 36, runtimeSize: 36, isResized: false, isSelect: true, pinnedLeftOffset: 0 },
            { id: 'name', defSize: 200, runtimeSize: 200, isResized: false, pinnedLeftOffset: 36, isPinnedLeftEdge: true, getValue: (r) => r.name },
            { id: 'amount', defSize: 140, runtimeSize: 140, isResized: false, valueType: 'currency', getValue: (r) => r.amount },
            { id: 'actions', defSize: 36, runtimeSize: 36, isResized: false, isActions: true, isPinnedRight: true },
          ]}
        />,
      );
    });

    expect(container.textContent).toContain('Filled');
    expect(container.textContent).toContain('2');
    expect(container.textContent).toContain('Sum');
    expect(container.textContent).toContain('$3,500');

    act(() => root.unmount());
  });

  it('renders TablePill with overflow count and TableMonogram shapes', async () => {
    const container = document.createElement('div');
    document.body.appendChild(container);
    const root = createRoot(container);

    await act(async () => {
      root.render(
        <>
          <TablePill href="https://example.com" overflowCount={2}>example.com</TablePill>
          <TableMonogram name="Clarify" shape="square" />
          <TableMonogram name="Alice" shape="circle" />
        </>,
      );
    });

    expect(container.querySelector('a')?.getAttribute('href')).toBe('https://example.com');
    expect(container.textContent).toContain('example.com');
    expect(container.textContent).toContain('+2 more');
    expect(container.textContent).toContain('C');
    expect(container.textContent).toContain('A');

    act(() => root.unmount());
  });

  it('copies value to clipboard via TableCellCopyAction', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, 'clipboard', {
      value: { writeText },
      configurable: true,
    });

    const container = document.createElement('div');
    document.body.appendChild(container);
    const root = createRoot(container);

    await act(async () => {
      root.render(<TableCellCopyAction value="hello@example.com" label="Copy email" />);
    });

    const btn = container.querySelector<HTMLButtonElement>('button[aria-label="Copy email"]');
    expect(btn).not.toBeNull();
    await act(async () => btn!.click());
    expect(writeText).toHaveBeenCalledWith('hello@example.com');

    act(() => root.unmount());
  });

  it('filters and toggles fields in FieldsPopoverContent', async () => {
    const onToggle = vi.fn();
    const container = document.createElement('div');
    document.body.appendChild(container);
    const root = createRoot(container);

    await act(async () => {
      root.render(
        <FieldsPopoverContent
          options={[
            { id: 'name', label: 'Company', visible: true, locked: true },
            { id: 'domain', label: 'Domain', visible: true },
            { id: 'industry', label: 'Industry', visible: false },
          ]}
          onToggle={onToggle}
        />,
      );
    });

    expect(container.textContent).toContain('Shown in view');
    expect(container.textContent).toContain('More fields (1)');

    const domainSwitch = container.querySelector<HTMLButtonElement>('button[aria-label="Toggle Domain"]');
    expect(domainSwitch).not.toBeNull();
    await act(async () => domainSwitch!.click());
    expect(onToggle).toHaveBeenCalledWith('domain');

    act(() => root.unmount());
  });
});
