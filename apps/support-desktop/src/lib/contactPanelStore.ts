import { create } from 'zustand'

interface ContactPanelState {
  contactId: string | null
  open: (contactId: string) => void
  close: () => void
}

/** The CRM contact shown over the inbox. The web app opens contacts as a page instead. */
export const useContactPanelStore = create<ContactPanelState>((set) => ({
  contactId: null,
  open: (contactId) => set({ contactId }),
  close: () => set({ contactId: null }),
}))
