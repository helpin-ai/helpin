import { useEffect } from 'react';
import type { DockResult } from '@/lib/dockTypes';
import { isDockNetworkAvailable } from './useDockNetworkActivity';

export type MarkResultSeen = (kind: 'chat' | 'run', id: string, resultId: string) => void;

// Only acknowledge a result once its actual content is on screen. Changing
// selection, scrolling up or backgrounding the tab cancels the pending read.
export function useDockResultSeen(
  kind: 'chat' | 'run',
  id: string | undefined,
  result: DockResult | undefined,
  visible: boolean,
  markSeen?: MarkResultSeen,
) {
  const resultId = result?.unseen && !result.blocked ? result.id : undefined;
  useEffect(() => {
    if (!visible || !id || !resultId || !markSeen) return;
    const timeout = window.setTimeout(() => {
      if (isDockNetworkAvailable()) markSeen(kind, id, resultId);
    }, 350);
    return () => window.clearTimeout(timeout);
  }, [kind, id, resultId, visible, markSeen]);
}
