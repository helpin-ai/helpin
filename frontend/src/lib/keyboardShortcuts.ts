export function isEditableShortcutTarget(target: EventTarget | null): boolean {
  if (typeof HTMLElement === 'undefined' || !(target instanceof HTMLElement)) return false;

  const tagName = target.tagName.toLowerCase();
  if (tagName === 'input' || tagName === 'textarea' || tagName === 'select') {
    return true;
  }

  if (target.isContentEditable) {
    return true;
  }

  if (typeof target.closest !== 'function') {
    return false;
  }

  return Boolean(
    target.closest(
      '[contenteditable]:not([contenteditable="false"]), [role="textbox"]',
    ),
  );
}

/** Leave single keys to editors, menus and modal controls while they have focus. */
export function isShortcutBlockedTarget(target: EventTarget | null): boolean {
  if (isEditableShortcutTarget(target)) return true;
  return target instanceof Element && !!target.closest(
    '[role="dialog"], [role="alertdialog"], [role="menu"], [role="listbox"], [role="combobox"], [data-slot="popover-content"]',
  );
}

export const KEYBOARD_SHORTCUTS_KEY = '?';

export function opensKeyboardShortcuts(event: KeyboardEvent): boolean {
  return event.key === KEYBOARD_SHORTCUTS_KEY && !event.defaultPrevented && !event.repeat &&
    !event.isComposing && !event.metaKey && !event.ctrlKey && !event.altKey && !isShortcutBlockedTarget(event.target);
}

/** Whether shortcuts use the Command key (Apple devices) rather than Ctrl. */
export function isMacPlatform(): boolean {
  if (typeof navigator === 'undefined') return false;

  return /Mac|iPhone|iPad|iPod/.test(navigator.platform) || /Mac|iPhone|iPad|iPod/.test(navigator.userAgent);
}

/** Tiptap commands shared by document, email and conversation editors. */
export function richTextShortcuts(mac = isMacPlatform()): [string, string][] {
  const mod = mac ? '⌘' : 'Ctrl+';
  const shift = mac ? '⇧' : 'Shift+';
  return [
    ['Bold', mod + 'B'],
    ['Italic', mod + 'I'],
    ['Underline', mod + 'U'],
    ['Strikethrough', mod + shift + 'S'],
    ['Inline code', mod + 'E'],
    ['Quote', mod + shift + 'B'],
    ['Numbered list', mod + shift + '7'],
    ['Bullet list', mod + shift + '8'],
  ];
}

const formatKeys = new Map(richTextShortcuts());
export function richTextShortcutLabel(title: string): string | undefined {
  return formatKeys.get(title);
}

export function shortcutAriaLabel(shortcut: string): string {
  return shortcut.replace('⌘', 'Meta+').replace('Ctrl+', 'Control+').replace('⇧', 'Shift+').replace('⌥', 'Alt+');
}
