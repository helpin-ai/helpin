import { useEffect, useRef } from 'react';

interface ShrinkOnEscapeOptions {
  /** The expanded editor. Esc only counts while focus is inside it. */
  getRoot: () => HTMLElement | null | undefined;
  onShrink: () => void;
  /** True while the editor's own suggestion list should take Esc first. */
  isBusy?: () => boolean;
}

/**
 * Esc shrinks an expanded editor before anything else hears it. Dialogs and
 * sheets listen for Esc on the document during capture, so this listens on
 * the window during capture, which runs first. It only acts while focus is
 * in the editor, so menus and popovers still close on Esc as usual.
 */
export function useShrinkOnEscape(active: boolean, options: ShrinkOnEscapeOptions) {
  const latest = useRef(options);
  useEffect(() => {
    latest.current = options;
  });

  useEffect(() => {
    if (!active) return;
    const handle = (event: KeyboardEvent) => {
      if (event.key !== 'Escape' || event.defaultPrevented || event.isComposing) return;
      const { getRoot, onShrink, isBusy } = latest.current;
      const root = getRoot();
      if (!root || !(event.target instanceof Node) || !root.contains(event.target) || isBusy?.()) return;
      event.preventDefault();
      event.stopPropagation();
      onShrink();
    };
    window.addEventListener('keydown', handle, true);
    return () => window.removeEventListener('keydown', handle, true);
  }, [active]);
}
