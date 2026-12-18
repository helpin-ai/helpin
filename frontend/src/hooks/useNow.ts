import { useSyncExternalStore } from 'react'

// One shared ticker serves every subscriber, so long lists of countdowns
// cost a single timer.
const TICK_MS = 5_000
const listeners = new Set<() => void>()
let now = Date.now()
let timer: ReturnType<typeof setInterval> | null = null

function subscribe(listener: () => void) {
  listeners.add(listener)
  if (!timer) {
    now = Date.now()
    timer = setInterval(() => {
      now = Date.now()
      listeners.forEach((notify) => notify())
    }, TICK_MS)
  }
  return () => {
    listeners.delete(listener)
    if (listeners.size === 0 && timer) {
      clearInterval(timer)
      timer = null
    }
  }
}

function getSnapshot() {
  return now
}

const idle = () => () => {}

/** Only visible clocks need to keep the shared timer alive. */
export function useNow(enabled = true): number {
  return useSyncExternalStore(enabled ? subscribe : idle, getSnapshot, getSnapshot)
}
