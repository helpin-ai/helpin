import { useState, type ReactNode } from 'react';

export interface FilterChoice {
  value: string;
  label: string;
  leading?: ReactNode;
  labelClassName?: string;
}

export function selectedChoices(options: readonly FilterChoice[], values: string[], missingLabel?: string): FilterChoice[] {
  if (!values.length) return [];
  const byValue = new Map(options.map(option => [option.value, option]));
  return values.map(value => byValue.get(value) ?? { value, label: missingLabel ?? value });
}

export function selectionDescription(items: FilterChoice[]) {
  const labels = items.map(item => item.label).join(', ');
  return items.length > 1 ? `${items.length} selected. ${labels}` : labels;
}

/** Preserve the opening order until dismissal, including while searching or toggling. */
export function useSelectedFirst<T extends { value: string }>(options: readonly T[], selected: string[]) {
  const [initial] = useState(() => new Map(selected.map((value, i) => [value, i])));
  if (!initial.size) return options;
  return [...options].sort((a, b) => (initial.get(a.value) ?? initial.size) - (initial.get(b.value) ?? initial.size));
}
