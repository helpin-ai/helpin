/** Keep pinned section titles below the form's save bar or tabs, even when actions wrap. */
export function settingsToolbarRef(toolbar: HTMLDivElement | null) {
  const form = toolbar?.parentElement;
  if (!toolbar || !form) return;

  const update = () => form.style.setProperty('--settings-toolbar-height', `${toolbar.offsetHeight}px`);
  update();
  const observer = typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(update);
  observer?.observe(toolbar);
  return () => {
    observer?.disconnect();
    form.style.removeProperty('--settings-toolbar-height');
  };
}
