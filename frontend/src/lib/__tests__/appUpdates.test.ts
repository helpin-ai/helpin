// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { toast } from 'sonner';
import { monitorAppUpdates, reloadToUpdate, useAppUpdate } from '../appUpdates';
import { checkAppVersion, getAppBuildKey, prepareAppRefresh } from '../appLoadRecovery';

vi.mock('sonner', () => ({ toast: { info: vi.fn(), warning: vi.fn(), error: vi.fn(), dismiss: vi.fn() } }));
vi.mock('../appLoadRecovery', () => ({
  checkAppVersion: vi.fn(), getAppBuildKey: vi.fn(), prepareAppRefresh: vi.fn(),
}));

beforeEach(() => {
  const values = new Map<string, string>();
  vi.stubGlobal('localStorage', {
    getItem: (key: string) => values.get(key) ?? null,
    setItem: (key: string, value: string) => values.set(key, value),
  });
});

afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
  vi.clearAllMocks();
  vi.unstubAllGlobals();
  useAppUpdate.setState({ available: false });
});

it('coalesces focus and polling, announces once, and clears availability after rollback', async () => {
  vi.useFakeTimers();
  vi.spyOn(document, 'hasFocus').mockReturnValue(true);
  vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('visible');
  vi.mocked(getAppBuildKey).mockReturnValue('active-build');
  vi.mocked(checkAppVersion).mockResolvedValue('updated');
  const stop = monitorAppUpdates();
  try {
    await vi.advanceTimersByTimeAsync(0);
    window.dispatchEvent(new Event('focus'));
    expect(checkAppVersion).toHaveBeenCalledTimes(1);
    await vi.advanceTimersByTimeAsync(300_000);
    expect(toast.info).toHaveBeenCalledTimes(1);
    expect(toast.info).toHaveBeenCalledWith('A new update is available', expect.objectContaining({ duration: Infinity }));
    expect(useAppUpdate.getState().available).toBe(true);
    vi.mocked(checkAppVersion).mockResolvedValue('current');
    await vi.advanceTimersByTimeAsync(300_000);
    expect(useAppUpdate.getState().available).toBe(false);
  } finally { stop(); }
});

it('explains why the shared reload action is blocked, including when connectivity is lost', async () => {
  vi.mocked(checkAppVersion).mockResolvedValueOnce('updated').mockResolvedValueOnce('unavailable');
  vi.mocked(prepareAppRefresh).mockReturnValue('Finish uploading before refreshing.');
  await reloadToUpdate();
  expect(toast.warning).toHaveBeenCalledWith('Finish uploading before refreshing.');
  await reloadToUpdate();
  expect(toast.error).toHaveBeenCalledOnce();
  expect(prepareAppRefresh).toHaveBeenCalledTimes(1);
});
