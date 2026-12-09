import { describe, expect, it } from 'vitest';
import { parseBoardLayout } from '../boardDisplayStore';

describe('parseBoardLayout', () => {
  it('moves the old members board to state columns with Members swimlanes', () => {
    const layout = parseBoardLayout(JSON.stringify({ groupBy: 'members', showEmptyColumns: false }));
    expect(layout).toEqual(expect.objectContaining({ columns: 'state', swimlanes: 'owner', showEmptyColumns: false }));
  });

  it('keeps saved columns and swimlanes', () => {
    expect(parseBoardLayout(JSON.stringify({ columns: 'state_type', swimlanes: 'priority' }))).toEqual(
      expect.objectContaining({ columns: 'state_type', swimlanes: 'priority' }),
    );
  });

  it('falls back to ungrouped state columns for missing or unknown values', () => {
    expect(parseBoardLayout(null)).toEqual(expect.objectContaining({ columns: 'state', swimlanes: 'none', showEmptyColumns: true }));
    expect(parseBoardLayout(JSON.stringify({ columns: 'x', swimlanes: 'labels' }))).toEqual(expect.objectContaining({ columns: 'state', swimlanes: 'none' }));
    expect(parseBoardLayout('{not json')).toEqual(expect.objectContaining({ columns: 'state', swimlanes: 'none' }));
  });
});
