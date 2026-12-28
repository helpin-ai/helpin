// @vitest-environment jsdom
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { TooltipProvider } from '@/components/ui/tooltip'
import { AccountNotificationPreferences, WorkspaceMuteNotificationsCard } from '../NotificationPreferencesPanels'

const account = vi.fn()
const workspace = vi.fn()
let settings: Record<string, unknown>
vi.mock('@/hooks/queries', () => ({
  useUserNotificationSettings: () => ({ data: settings }),
  useUpdateUserNotificationSettings: () => ({ mutate: account }),
  useNotificationPreferences: () => ({ data: { mute_workspace: false } }),
  useUpdateNotificationPreferences: () => ({ mutate: workspace }),
}))
vi.mock('../DesktopNotificationControl', () => ({ DesktopNotificationControl: () => null }))

Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true })
let root: Root
let container: HTMLDivElement
beforeEach(() => {
  vi.stubGlobal('ResizeObserver', class { observe() {} unobserve() {} disconnect() {} })
  container = document.createElement('div')
  document.body.appendChild(container)
  root = createRoot(container)
  settings = { email_enabled: true, email_digest_frequency: 'weekly', email_digest_day: 2, email_digest_time: '10:30', timezone: 'Europe/Madrid' }
})
afterEach(() => {
  act(() => root.unmount())
  container.remove()
  vi.clearAllMocks()
  vi.unstubAllGlobals()
})

function render() {
  act(() => root.render(<TooltipProvider>
    <AccountNotificationPreferences />
    <WorkspaceMuteNotificationsCard workspaceId="ws" workspaceName="Example" />
  </TooltipProvider>))
}

it('summarizes the weekly schedule and hides irrelevant controls without clearing preferences', () => {
  render()
  expect(container.querySelector('#digest-day')?.textContent).toContain('Tuesday')
  expect(container.querySelector('#digest-time-description')?.textContent).toContain('Europe/Madrid')
  const details = container.querySelector('details')!
  act(() => {
    details.open = false
    details.dispatchEvent(new Event('toggle'))
  })
  expect(details.querySelector('summary')?.textContent).toContain('Weekly digest · Tuesday · 10:30 · Europe/Madrid')
  settings.email_digest_frequency = 'daily'
  render()
  expect(container.querySelector('#digest-day')).toBeNull()
  expect(container.querySelector('#digest-time')).not.toBeNull()
  settings.email_enabled = false
  render()
  expect(container.querySelector('#digest-time')).toBeNull()
  expect(container.querySelector('summary')?.textContent).toContain('Email notifications off')
  expect(container.querySelector('[role="status"]')?.textContent).toContain('Your email choices below are saved')
  expect(account).not.toHaveBeenCalled()
  expect(workspace).not.toHaveBeenCalled()
})

it('keeps global pause and email preferences independent of a workspace mute', () => {
  render()
  const toggle = (label: string) => {
    const target = Array.from(container.querySelectorAll('label')).find(el => el.textContent === label)!
    act(() => target.click())
  }
  toggle('Mute Example')
  expect(workspace).toHaveBeenCalledWith({ mute_workspace: true }, expect.anything())
  expect(account).not.toHaveBeenCalled()
  toggle('Pause all notifications')
  expect(account).toHaveBeenCalledWith({ do_not_disturb: true, dnd_until: null }, expect.anything())
  toggle('Email notifications')
  expect(account).toHaveBeenCalledWith({ email_enabled: false }, expect.anything())
  expect(workspace).toHaveBeenCalledTimes(1)
})
