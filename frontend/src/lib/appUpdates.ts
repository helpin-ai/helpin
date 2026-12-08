import { create } from 'zustand';
import { toast } from 'sonner';
import { checkAppVersion, getAppBuildKey, prepareAppRefresh } from './appLoadRecovery';

export const useAppUpdate = create(() => ({ available: false }));
const toastId = 'helpin-app-update';
const noticeKey = 'helpin:last-announced-frontend';
let announcedBuild: string | undefined;
let reloading = false;

export async function reloadToUpdate() {
  if (reloading) return;
  reloading = true;
  try {
    const status = await checkAppVersion();
    if (status === 'unavailable') {
      toast.error('Couldn’t reach Helpin. Check your connection and try again.');
      return;
    }
    if (status === 'current') {
      useAppUpdate.setState({ available: false });
      toast.dismiss(toastId);
      return;
    }
    const reason = prepareAppRefresh();
    if (reason) toast.warning(reason);
    else window.location.reload();
  } finally {
    reloading = false;
  }
}

function announce(build: string) {
  if (announcedBuild === build) return;
  try {
    if (localStorage.getItem(noticeKey) === build) {
      announcedBuild = build;
      return;
    }
    localStorage.setItem(noticeKey, build);
  } catch { /* The in-memory marker still coalesces updates in this tab. */ }
  announcedBuild = build;
  toast.info('A new update is available', {
    id: toastId,
    description: 'Finish what you’re doing, then reload when you’re ready.',
    duration: Infinity,
    classNames: {
      toast: '!grid grid-cols-[auto_minmax(0,1fr)_auto]',
      closeButton: 'col-start-3 row-start-1',
      actionButton: 'col-start-2 row-start-2 justify-self-start !m-0',
    },
    action: { label: 'Reload', onClick: () => { void reloadToUpdate(); } },
  });
}

export function monitorAppUpdates() {
  const build = getAppBuildKey();
  let stopped = false;
  let checking = false;
  let lastCheck = -Infinity;
  function notifyIfActive() {
    if (document.visibilityState === 'visible' && document.hasFocus() && useAppUpdate.getState().available) announce(build);
  }
  async function check() {
    if (document.visibilityState !== 'visible') return;
    if (checking || Date.now() - lastCheck < 30_000) {
      notifyIfActive();
      return;
    }
    checking = true;
    lastCheck = Date.now();
    try {
      const status = await checkAppVersion();
      if (stopped || status === 'unavailable') return;
      useAppUpdate.setState({ available: status === 'updated' });
      if (status === 'current') toast.dismiss(toastId);
      else notifyIfActive();
    } finally { checking = false; }
  }
  const timer = window.setInterval(check, 5 * 60_000);
  document.addEventListener('visibilitychange', check);
  window.addEventListener('focus', check);
  void check();
  return () => {
    stopped = true;
    clearInterval(timer);
    document.removeEventListener('visibilitychange', check);
    window.removeEventListener('focus', check);
    toast.dismiss(toastId);
  };
}
