import { cn } from '@/lib/utils';

export const settingsHeaderLayout = 'flex min-h-13 items-center gap-2.5 px-4 py-3.5';
export const settingsPanel = 'min-w-0 overflow-clip rounded-lg border border-border/70 bg-card';
export const settingsHeading = 'text-sm font-semibold text-quiet-text-primary';
export const settingsToolbar = 'flex min-w-0 flex-wrap items-center gap-2 border-b border-quiet-divider-strong pb-3';
// Reserve room for readable names before the actions wrap to a second line.
export const settingsListText = 'min-w-0 flex-1 basis-52 wrap-anywhere';
export const settingsListActions = 'ml-auto flex shrink-0 items-center gap-1';
export const settingsHeader = cn(settingsHeaderLayout, 'border-b border-quiet-divider-strong');

export function settingsDisclosurePanel(open: boolean) {
  return cn(settingsPanel, open && 'border-quiet-text-tertiary/45 not-last:mb-5');
}

export function settingsDisclosureHeader(open: boolean) {
  return cn(settingsHeaderLayout, 'scroll-mt-[var(--settings-toolbar-height,0px)]', open
    ? 'sticky top-[var(--settings-toolbar-height,0px)] z-[5] border-b border-quiet-text-tertiary/25 bg-quiet-row-selected dark:bg-quiet-hover'
    : 'transition-colors hover:bg-quiet-row-hover');
}

/** Keep the title in view after closing a tall panel from its sticky header. */
export function restoreSettingsTitle(title: HTMLElement, section: HTMLElement) {
  if (title.getBoundingClientRect().top <= section.getBoundingClientRect().top) return;
  requestAnimationFrame(() => {
    if (title.isConnected) title.scrollIntoView({ block: 'nearest', inline: 'nearest', behavior: 'instant' });
  });
}
