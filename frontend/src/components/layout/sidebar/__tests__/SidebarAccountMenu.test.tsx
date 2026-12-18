// @vitest-environment jsdom
import React, { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ThemeProvider } from 'next-themes';
import { KeyboardShortcutsContext } from '../../workspaceShortcuts';
import { SidebarAccountMenu } from '../SidebarAccountMenu';

(globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

describe('SidebarAccountMenu', () => {
  let container: HTMLDivElement;
  let root: Root;
  const accountProps = {
    user: { full_name: 'Ada Lovelace', email: 'ada@example.com' },
    initials: 'AL',
    presence: null,
    selectedPresenceMode: 'auto' as const,
    onPresenceChange: () => {},
    onProfile: () => {},
    onSettings: () => {},
    onWorkspaces: () => {},
    onSignOut: () => {},
  };

  async function openMenu() {
    const trigger = container.querySelector<HTMLButtonElement>('[aria-label="Account menu"]');
    await act(async () => {
      trigger?.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, button: 0, ctrlKey: false }));
    });
  }

  beforeEach(() => {
    container = document.createElement('div');
    document.body.appendChild(container);
    root = createRoot(container);
  });

  afterEach(() => {
    act(() => root.unmount());
    container.remove();
    document.body.innerHTML = '';
    document.documentElement.classList.remove('light', 'dark');
    document.documentElement.style.removeProperty('color-scheme');
    vi.unstubAllGlobals();
  });

  it('shows Appearance below the account name and saves changes without closing the menu', async () => {
    const stored = new Map<string, string>();
    vi.stubGlobal('localStorage', {
      getItem: (key: string) => stored.get(key) ?? null,
      setItem: (key: string, value: string) => stored.set(key, value),
    });
    vi.stubGlobal('matchMedia', () => ({ matches: false, addListener: vi.fn(), removeListener: vi.fn() }));
    await act(async () => {
      root.render(
        <ThemeProvider attribute="class" defaultTheme="system">
          <SidebarAccountMenu {...accountProps} />
        </ThemeProvider>,
      );
    });
    await openMenu();

    const menu = document.body.querySelector('[role="menu"]');
    expect(menu?.textContent).toMatch(/^Ada LovelaceAppearanceLightDarkSystemProfile/);
    const options = Array.from(menu?.querySelectorAll<HTMLElement>('[aria-label="Appearance"] [role="menuitemradio"]') ?? []);
    const [light, dark, system] = options;
    expect(system?.getAttribute('aria-checked')).toBe('true');

    await act(async () => light?.focus());
    await act(async () => light?.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowRight', bubbles: true })));
    expect(document.activeElement).toBe(dark);
    await act(async () => dark?.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true, cancelable: true })));
    expect(dark?.getAttribute('aria-checked')).toBe('true');
    expect(document.documentElement.classList.contains('dark')).toBe(true);
    expect(stored.get('theme')).toBe('dark');

    await act(async () => system?.click());
    expect(system?.getAttribute('aria-checked')).toBe('true');
    expect(document.documentElement.classList.contains('light')).toBe(true);
    expect(stored.get('theme')).toBe('system');
  });

  it('keeps Get Help between Keyboard shortcuts and Sign out with independent actions', async () => {
    const onGetHelp = vi.fn();
    const showShortcuts = vi.fn();
    await act(async () => root.render(
      <KeyboardShortcutsContext.Provider value={{ open: false, show: showShortcuts }}>
        <SidebarAccountMenu {...accountProps} onGetHelp={onGetHelp} />
      </KeyboardShortcutsContext.Provider>,
    ));
    await openMenu();

    const items = Array.from(document.body.querySelectorAll<HTMLElement>('[role="menuitem"]'));
    const shortcutsIndex = items.findIndex((item) => item.textContent?.includes('Keyboard shortcuts'));
    const getHelpIndex = items.findIndex((item) => item.textContent?.includes('Get Help'));
    const signOutIndex = items.findIndex((item) => item.textContent?.includes('Sign out'));
    expect(shortcutsIndex).toBeGreaterThanOrEqual(0);
    expect(getHelpIndex).toBe(shortcutsIndex + 1);
    expect(signOutIndex).toBe(getHelpIndex + 1);

    await act(async () => items[getHelpIndex]?.click());
    expect(onGetHelp).toHaveBeenCalledOnce();
    expect(showShortcuts).not.toHaveBeenCalled();

    await openMenu();
    const shortcutsItem = document.querySelector<HTMLElement>('[role="menuitem"][aria-keyshortcuts="?"]');
    await act(async () => shortcutsItem?.click());
    expect(showShortcuts).toHaveBeenCalledOnce();
    expect(onGetHelp).toHaveBeenCalledOnce();
  });
});
