// @vitest-environment jsdom
import { act } from 'react';
import { createRoot } from 'react-dom/client';
import { expect, it, vi } from 'vitest';
import { CRMMeetingSettingsTab } from '../CRMMeetingSettingsTab';

(globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const { mutateAsync } = vi.hoisted(() => ({ mutateAsync: vi.fn().mockResolvedValue(undefined) }));
vi.mock('@/hooks/queries/useCRMMeetings', () => ({
  useCRMMeetingSettings: () => ({
    data: { settings: {
      enabled: true, bot_name: 'Helpin.ai Notetaker', bot_name_locked: true,
      auto_join_mode: 'manual', record_audio_by_default: true,
    } },
  }),
  useUpdateCRMMeetingSettings: () => ({ mutateAsync }),
}));

it('locks the branded name while allowing other meeting settings to be saved', async () => {
  const container = document.createElement('div');
  const root = createRoot(container);
  try {
    await act(async () => root.render(<CRMMeetingSettingsTab workspaceId="workspace" canManage />));
    const name = container.querySelector<HTMLInputElement>('#meeting-bot-name')!;
    expect(name.disabled).toBe(true);
    expect(name.value).toBe('Helpin.ai Notetaker');

    await act(async () => container.querySelector<HTMLButtonElement>('#save-meeting-recording')!.click());
    const save = Array.from(container.querySelectorAll('button')).find(button => button.textContent === 'Save changes');
    expect(save?.disabled).toBe(false);
    await act(async () => save!.click());
    expect(mutateAsync).toHaveBeenCalledWith({
      enabled: true, auto_join_mode: 'manual', record_audio_by_default: false,
    });
  } finally {
    await act(async () => root.unmount());
  }
});
