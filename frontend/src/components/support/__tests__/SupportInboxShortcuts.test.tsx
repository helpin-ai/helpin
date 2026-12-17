// @vitest-environment jsdom
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { SupportConversation } from '@/lib/pmTypes'
import { dispatchSupportShortcut, onSupportShortcut } from '@/lib/supportShortcuts'
import { useSupportInboxShortcuts } from '@/hooks/useSupportInboxShortcuts'
import { useSupportInboxStore } from '@/stores/supportInboxStore'
import { TooltipProvider } from '@/components/ui/tooltip'
import { ConversationSnoozeControl } from '../ConversationSnoozeControl'

const snoozeMutate = vi.fn()
const unsnoozeMutate = vi.fn()
vi.mock('@/hooks/queries/useSupportOperations', () => ({
  useSnoozeConversation: () => ({ mutate: snoozeMutate, isPending: false }),
  useUnsnoozeConversation: () => ({ mutate: unsnoozeMutate, isPending: false }),
}))

Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true })

function mount(node: React.ReactNode) {
  const container = document.createElement('div')
  document.body.appendChild(container)
  const root = createRoot(container)
  act(() => root.render(<TooltipProvider>{node}</TooltipProvider>))
  return () => act(() => { root.unmount(); container.remove() })
}

afterEach(() => {
  document.body.innerHTML = ''
  snoozeMutate.mockReset()
  unsnoozeMutate.mockReset()
})

describe('snooze shortcut', () => {
  const conversation = { id: 'c1', status: 'open', snoozed_until: null, merged_into_id: null } as unknown as SupportConversation

  it('opens the snooze menu for the open conversation only', () => {
    const unmount = mount(<ConversationSnoozeControl workspaceId="ws" conversation={conversation} />)
    expect(dispatchSupportShortcut('snooze', 'other')).toBe(false)
    expect(document.body.textContent).not.toContain('Snooze until')
    let handled = false
    act(() => { handled = dispatchSupportShortcut('snooze', 'c1') })
    expect(handled).toBe(true)
    expect(document.body.textContent).toContain('Snooze until')
    expect(document.body.textContent).toContain('Tomorrow')
    unmount()
  })

  it('opens the current snooze without ending it until Unsnooze is selected', () => {
    const active = { ...conversation, snoozed_until: '2030-01-07T09:00:00Z' }
    const unmount = mount(<ConversationSnoozeControl workspaceId="ws" conversation={active} />)
    act(() => { dispatchSupportShortcut('snooze', 'c1') })
    expect(document.querySelector('[role="menu"] time')?.getAttribute('datetime')).toBe(active.snoozed_until)
    expect(unsnoozeMutate).not.toHaveBeenCalled()
    const action = document.querySelector<HTMLElement>('[role="menuitem"]')
    expect(action?.textContent).toBe('Unsnooze')
    act(() => action?.click())
    expect(unsnoozeMutate).toHaveBeenCalledWith({ conversationId: 'c1' })
    unmount()
  })

  it('lets a viewer check the time without unsnoozing', () => {
    const active = { ...conversation, snoozed_until: '2030-01-07T09:00:00Z' }
    const unmount = mount(<ConversationSnoozeControl workspaceId="ws" conversation={active} disabled />)
    expect(dispatchSupportShortcut('snooze', 'c1')).toBe(false)
    const clock = document.querySelector('button[aria-label^="Snoozed until"]')
    act(() => { clock?.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true })) })
    expect(document.querySelector('[role="menu"] time')?.getAttribute('datetime')).toBe(active.snoozed_until)
    expect(document.querySelector('[role="menuitem"]')?.getAttribute('aria-disabled')).toBe('true')
    unmount()
  })

  it('does nothing for a conversation that cannot be snoozed', () => {
    const unmount = mount(<ConversationSnoozeControl workspaceId="ws" conversation={{ ...conversation, status: 'resolved' }} />)
    expect(dispatchSupportShortcut('snooze', 'c1')).toBe(false)
    unmount()
  })
})

function ShortcutHost({ onCheatsheet }: { onCheatsheet: () => void }) {
  useSupportInboxShortcuts({ enabled: true, onCheatsheet })
  return <input aria-label="Search" />
}

describe('useSupportInboxShortcuts', () => {
  it('sends key presses to the selected conversation and ignores typing', () => {
    useSupportInboxStore.getState().selectConversation('c9')
    const received: string[] = []
    const stop = onSupportShortcut((detail) => {
      received.push(`${detail.action}:${detail.conversationId}`)
      detail.handled = true
    })
    const onCheatsheet = vi.fn()
    const unmount = mount(<ShortcutHost onCheatsheet={onCheatsheet} />)

    // jsdom is not an Apple device, so resolve takes Ctrl.
    document.body.dispatchEvent(new KeyboardEvent('keydown', { key: 'e', bubbles: true }))
    expect(received).toEqual([])
    const resolve = new KeyboardEvent('keydown', { key: 'e', ctrlKey: true, bubbles: true, cancelable: true })
    document.body.dispatchEvent(resolve)
    expect(received).toEqual(['resolve:c9'])
    expect(resolve.defaultPrevented).toBe(true)

    document.querySelector('input')!.dispatchEvent(new KeyboardEvent('keydown', { key: 'e', ctrlKey: true, bubbles: true }))
    document.querySelector('input')!.dispatchEvent(new KeyboardEvent('keydown', { key: 'a', bubbles: true }))
    document.body.dispatchEvent(new KeyboardEvent('keydown', { key: 'e', metaKey: true, bubbles: true }))
    expect(received).toEqual(['resolve:c9'])

    document.body.dispatchEvent(new KeyboardEvent('keydown', { key: 'a', bubbles: true }))
    expect(received).toEqual(['resolve:c9', 'assign:c9'])

    document.body.dispatchEvent(new KeyboardEvent('keydown', { key: '?', bubbles: true }))
    expect(onCheatsheet).toHaveBeenCalledTimes(1)

    unmount()
    stop()
    useSupportInboxStore.getState().selectConversation(null)
  })
})
