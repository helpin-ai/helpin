import { useCallback, useEffect, useRef, useState } from 'react';

type SaveState = 'idle' | 'pending' | 'saving' | 'saved' | 'error';

/** One queue per keyed record editor. A failed patch stays dirty and includes newer edits on retry. */
export function useRecordAutosave<T extends object>(save: (patch: T) => Promise<unknown>, delay = 650) {
  const [state, setState] = useState<SaveState>('idle');
  const pending = useRef<T | null>(null);
  const request = useRef<Promise<void> | null>(null);
  const generation = useRef(0);
  const failures = useRef(0);
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined);

  useEffect(() => () => {
    generation.current++;
    clearTimeout(timer.current);
    pending.current = null;
  }, []);

  useEffect(() => {
    if (state !== 'saved') return;
    const timeout = setTimeout(() => setState('idle'), 2500);
    return () => clearTimeout(timeout);
  }, [state]);

  // A panel close must wait for the active write and any edits made during it.
  const flush = useCallback(async function drain() {
    clearTimeout(timer.current);
    while (request.current || pending.current) {
      if (!request.current && pending.current) {
        const version = generation.current;
        const patch = pending.current;
        pending.current = null;
        setState('saving');
        request.current = Promise.resolve().then(() => save(patch)).then(() => {
          if (version !== generation.current) return;
          failures.current = 0;
          if (!pending.current) setState('saved');
        }, (reason: unknown) => {
          if (version !== generation.current) return;
          pending.current = { ...patch, ...pending.current };
          // Keep the first retry at the original debounce interval. Back off
          // repeated failures, leaving manual Retry available between attempts.
          const wait = Math.min(delay * 2 ** failures.current++, 30_000);
          timer.current = setTimeout(() => { void drain().catch(() => undefined); }, wait);
          setState('error');
          throw reason;
        }).finally(() => { request.current = null; });
      }
      await request.current;
    }
  }, [save, delay]);

  // Automatic writes report failure in the header. Explicit flush callers also
  // receive the rejection so they can keep the editor open.
  const retry = useCallback(() => { void flush().catch(() => undefined); }, [flush]);
  const queuePatch = (patch: T) => {
    failures.current = 0;
    pending.current = { ...pending.current, ...patch };
    if (request.current) return;
    clearTimeout(timer.current);
    setState('pending');
    timer.current = setTimeout(retry, delay);
  };

  const discard = () => {
    generation.current++;
    failures.current = 0;
    clearTimeout(timer.current);
    pending.current = null;
    setState('idle');
  };

  const isDirty = useCallback(() => !!pending.current || !!request.current, []);
  return {
    queuePatch, flush, retry, discard,
    isDirty,
    saving: state === 'saving',
    saved: state === 'saved',
    saveError: state === 'error' ? 'Changes couldn’t be saved.' : null,
  };
}
