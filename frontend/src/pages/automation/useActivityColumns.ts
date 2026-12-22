import { useState } from 'react';

export const optionalColumns = { actor: 'Started by', step: 'Last step', id: 'Run ID' };
export type Column = keyof typeof optionalColumns;
export const defaultActivityColumns = { actor: true, step: false, id: false };
export type Columns = typeof defaultActivityColumns;
const storageKey = 'helpin.automation.activity.columns.v1';

export function useActivityColumns() {
  const [columns, setColumns] = useState<Columns>(() => {
    try {
      const value = JSON.parse(localStorage.getItem(storageKey) || '{}');
      return { actor: value.actor !== false, step: value.step === true, id: value.id === true };
    } catch {
      return defaultActivityColumns;
    }
  });
  function toggle(column: Column) {
    const next = { ...columns, [column]: !columns[column] };
    setColumns(next);
    try {
      localStorage.setItem(storageKey, JSON.stringify(next));
    } catch {
      /* Storage is optional. */
    }
  }
  return { columns, toggle };
}
