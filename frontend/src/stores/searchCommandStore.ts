import { create } from 'zustand'
import type { SearchAppId } from '@/lib/workspaceSearch'

type SearchCommandState = {
  open: boolean
  /** Scope to start with; null means "the app the user is in". */
  initialApps: SearchAppId[] | null
  setOpen: (open: boolean) => void
  openSearch: (apps?: SearchAppId[]) => void
}

export const useSearchCommandStore = create<SearchCommandState>((set) => ({
  open: false,
  initialApps: null,
  setOpen: (open) => set(open ? { open } : { open, initialApps: null }),
  openSearch: (apps) => set({ open: true, initialApps: apps ?? null }),
}))
