// @vitest-environment jsdom
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { SlackTaskReplySender } from '../SlackTaskReplySender'

const state = vi.hoisted(() => ({ personal: false, mode: 'two_way', canSend: true }))
vi.mock('@/hooks/queries/useSlackNotificationSettings', () => ({
  useSlackMemberSettings: () => ({ settings: { data: { can_authorize_task_replies: true, task_replies_as_user: state.personal } } }),
}))
vi.mock('@/hooks/queries/useTaskSlackThreads', () => ({
  useTaskSlackThreads: () => ({ data: { threads: [{
    comment_id: 'parent', project: true, mode: state.mode, channel: 'team', can_send: state.canSend,
  }] } }),
}))
vi.mock('@/stores/workspaceStore', () => ({
  useWorkspaceStore: () => ({ id: 'ws', slug: 'test' }),
}))

Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true })
let root: ReturnType<typeof createRoot>
let container: HTMLDivElement
beforeEach(() => {
  container = document.createElement('div')
  root = createRoot(container)
  Object.assign(state, { personal: false, mode: 'two_way', canSend: true })
})
afterEach(() => act(() => root.unmount()))

function render() {
  act(() => root.render(<SlackTaskReplySender workspaceId="ws" taskId="task" commentId="parent" />))
}

it('shows who will send a synced reply and lets a teammate authorize without leaving their draft', () => {
  render()
  expect(container.textContent).toContain('Helpin bot')
  expect(container.textContent).toContain('#team')
  expect(container.querySelector('a')?.target).toBe('_blank')
  expect(container.querySelector('a')?.getAttribute('href')).toBe('/w/test/settings/notifications?slack=task-replies')
  state.personal = true
  render()
  expect(container.textContent).toContain('as you')
  expect(container.textContent).not.toContain('Helpin bot')
})

it('hides the sender for imported, paused and link-only threads', () => {
  for (const mode of ['linked', 'import', 'two_way']) {
    state.mode = mode
    state.canSend = mode !== 'two_way'
    render()
    expect(container.textContent).toBe('')
  }
})
