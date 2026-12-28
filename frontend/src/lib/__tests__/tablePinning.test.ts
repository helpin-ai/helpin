import { describe, expect, it } from 'vitest';
import { getTablePinning } from '../tablePinning';

const select = { id: 'select', width: 36 };
const displayId = { id: 'displayId', width: 92 };
const name = { id: 'name', width: 340 };
const email = { id: 'email', width: 200 };
const actions = { id: 'actions', width: 36 };

describe('responsive table pinning', () => {
  it.each([265, 285, 320, 390, 564])('keeps company pinned with %i usable pixels', width => {
    expect(getTablePinning(width, [name, actions])).toMatchObject({
      identity: 'name', maxWidth: Math.floor(width * 0.4), offset: 0, threshold: 0, actions: 0,
    });
  });

  it('lets the checkbox and ID scroll away before the task name sticks', () => {
    const columns = [select, displayId, name, actions];
    expect(getTablePinning(390, columns, true)).toMatchObject({
      prefix: [], threshold: 128, offset: 0, maxWidth: 156, actions: 0,
    });
    expect(getTablePinning(1184, columns, true)).toMatchObject({
      prefix: [select, displayId], threshold: 0, offset: 128, maxWidth: 309, actions: 36,
    });
  });

  it('uses the rendered order and widths, including optional and resized columns', () => {
    const type = { id: 'typeIcon', width: 40 };
    expect(getTablePinning(1200, [displayId, name]).offset).toBe(92);
    expect(getTablePinning(1200, [displayId, type, name]).offset).toBe(132);
    expect(getTablePinning(1200, [{ ...displayId, width: 320 }, type, name], true)).toMatchObject({
      offset: 0, threshold: 360,
    });
    expect(getTablePinning(1200, [select, email, { id: 'phone', width: 90 }, name])).toMatchObject({
      offset: 0, threshold: 326,
    });
  });

  it('falls back to email only if the person field is hidden', () => {
    expect(getTablePinning(390, [select, email, name])).toMatchObject({ identity: 'name', threshold: 236 });
    expect(getTablePinning(390, [select, email])).toMatchObject({ identity: 'email', threshold: 36 });
  });
});
