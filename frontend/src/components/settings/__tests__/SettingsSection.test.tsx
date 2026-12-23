// @vitest-environment jsdom
import { act, useState } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { revealSettingOption } from '@/lib/settingsDiscovery';
import { SettingsDisclosure, SettingsGroup, SettingsSection } from '../SettingsSection';

(globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

let host: HTMLDivElement;
let root: Root;

beforeEach(() => {
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
});

afterEach(async () => {
  await act(async () => root.unmount());
  host.remove();
});

it('keeps unsaved controls mounted and focuses the requested native disclosure from settings search', async () => {
  await act(async () => root.render(
    <SettingsSection title="Sync preferences" optionId="email-sync" summary="90 days" description="Choose a period.">
      <input aria-label="Period" />
    </SettingsSection>,
  ));
  const input = host.querySelector('input')!;
  const section = host.querySelector('details')!;
  input.value = '60';
  expect(section.open).toBe(false);
  expect(host.querySelector('summary')?.textContent).toContain('90 days');
  await act(async () => {
    expect(revealSettingOption('email-sync')).toBe(true);
    await new Promise(resolve => setTimeout(resolve, 0));
  });
  expect(section.open).toBe(true);
  expect(document.activeElement).toBe(host.querySelector('summary'));
  expect(host.querySelector('summary')?.textContent).toContain('Choose a period.');
  expect(host.querySelector('input')?.value).toBe('60');
});

it('keeps header actions independent of controlled disclosure buttons and preserves drafts on collapse', async () => {
  const change = vi.fn();
  function Controls() {
    const [expanded, setExpanded] = useState(true);
    return (
      <SettingsDisclosure title="Routing" expanded={expanded} onToggle={() => setExpanded(!expanded)}
        action={<button onClick={change}>Enable routing</button>}>
        <input aria-label="Limit" />
      </SettingsDisclosure>
    );
  }
  await act(async () => root.render(<Controls />));
  const [toggle, action] = host.querySelectorAll('button');
  const panel = document.getElementById(toggle.getAttribute('aria-controls')!)!;
  const input = panel.querySelector('input')!;
  input.value = '120';
  await act(async () => toggle.click());
  expect(toggle.getAttribute('aria-expanded')).toBe('false');
  expect(panel.hidden).toBe(true);
  await act(async () => action.click());
  expect(change).toHaveBeenCalledOnce();
  expect(panel.hidden).toBe(true);
  await act(async () => toggle.click());
  expect(panel.hidden).toBe(false);
  expect(panel.querySelector('input')?.value).toBe('120');
});

it('keeps collection headings visible without adding a toggle', async () => {
  await act(async () => root.render(
    <SettingsGroup title="Tiers" action={<button>New tier</button>}>Standard</SettingsGroup>,
  ));
  expect(host.querySelector('h2')?.textContent).toBe('Tiers');
  expect(host.querySelector('button')?.textContent).toBe('New tier');
  expect(host.querySelector('summary,[aria-expanded]')).toBeNull();
});
