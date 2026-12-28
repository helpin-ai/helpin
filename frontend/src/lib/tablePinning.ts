export interface TableColumnMeasure {
  id: string;
  width: number;
}

/**
 * Work from the actual visible header, including custom order and resized fields.
 * Sticky positioning lets any unpinned prefix scroll away in its original order.
 */
export function getTablePinning(width: number, columns: TableColumnMeasure[], isTaskList = false) {
  const name = columns.findIndex(column => column.id === 'name');
  const index = name < 0 ? columns.findIndex(column => column.id === 'email') : name;
  const identity = columns[index];
  const prefix = columns.slice(0, Math.max(0, index));
  const leading = prefix.reduce((sum, column) => sum + column.width, 0);
  const actions = width >= 815 ? columns.find(column => column.id === 'actions')?.width ?? 0 : 0;
  const budget = Math.floor(width * 0.4) - actions;
  const keepPrefix = width >= 815 && leading > 0 && budget - leading >= (isTaskList ? 240 : 155)
    && prefix.every(({ id }) => ['select', 'displayId', 'typeIcon', 'email'].includes(id));
  const offset = keepPrefix ? leading : 0;
  const maxWidth = Math.min(440, budget - offset);
  return {
    identity: identity?.id,
    maxWidth,
    offset,
    actions,
    threshold: leading - offset,
    // These are populated only for fields that actually precede the identity.
    prefix: keepPrefix ? prefix : [],
  };
}
