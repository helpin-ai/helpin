import { renderToStaticMarkup } from 'react-dom/server';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { TooltipProvider } from '@/components/ui/tooltip';
import { BoardCardDate } from '../board-card';

describe('BoardCardDate', () => {
  afterEach(() => {
    vi.useRealTimers();
  });

  it.each([
    ['due', '2026-03-09', true, 'Overdue'],
    ['due', '2026-03-10', true, 'Due soon'],
    ['due', '2026-03-13', true, 'Due soon'],
    ['due', '2026-03-14', true, 'Due date'],
    ['close', '2026-03-09', true, 'Overdue'],
    ['close', '2026-03-17', true, 'Closing soon'],
    ['close', '2026-03-18', true, 'Close date'],
    ['due', '2026-03-09', false, 'Due date'],
    ['close', '2026-03-11', false, 'Close date'],
  ] as const)('shows %s date %s (active %s) as %s', (kind, value, active, status) => {
    vi.useFakeTimers({ toFake: ['Date'] });
    vi.setSystemTime(new Date(2026, 2, 10, 12));
    const markup = renderToStaticMarkup(
      <TooltipProvider>
        <BoardCardDate kind={kind} value={value} active={active} />
      </TooltipProvider>,
    );
    expect(markup).toContain(`aria-label="${status}: Mar ${Number(value.slice(-2))}"`);
  });
});
