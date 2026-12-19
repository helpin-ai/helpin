// @vitest-environment jsdom
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { TooltipProvider } from '@/components/ui/tooltip'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { slackService, type SlackTaskThread } from '@/lib/services/slackService'
import { TaskDiscussionLabel, TaskSlackThreads } from '../TaskSlackThreads'

(globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

vi.mock('@/lib/services/slackService', () => ({
  slackService: { taskThreads: vi.fn(), saveTaskThread: vi.fn(), disconnectTaskThread: vi.fn() },
}))

const payments: SlackTaskThread = {
  id: 'one', channel: 'payments', comment_id: 'a', mode: 'two_way', can_send: true, project: true,
  replies: 1, permalink: 'https://acme.slack.com/archives/C1/p1730000000000001',
}
const qa: SlackTaskThread = {
  ...payments, id: 'two', channel: 'qa', comment_id: 'b', mode: 'import', can_send: null,
  replies: 4, permalink: 'https://slack.com.example.org/archives/C2/p1730000000000001',
}

let unmount: () => void

async function render(threads: SlackTaskThread[], canEdit = true, connected = true) {
  const client = new QueryClient()
  const ref = { workspaceId: 'ws', taskId: 'task' }
  const container = document.createElement('div')
  document.body.appendChild(container)
  const root = createRoot(container)
  unmount = () => {
    act(() => root.unmount())
    client.clear()
    container.remove()
  }
  client.setQueryData(['pm', 'ws', 'tasks', 'task', 'slack-threads'], { connected, threads })
  vi.mocked(slackService.taskThreads).mockResolvedValue({ connected, threads })
  const onChange = vi.fn()
  const onOpenDiscussion = vi.fn()
  await act(async () => root.render(
    <QueryClientProvider client={client}><TooltipProvider>
      <TaskSlackThreads {...ref} canEdit={canEdit} onChange={onChange} onOpenDiscussion={onOpenDiscussion} />
      {threads.map(thread => <TaskDiscussionLabel {...ref} key={thread.id} channel={thread.channel} commentId={thread.comment_id!} />)}
    </TooltipProvider></QueryClientProvider>,
  ))
  return { container, onChange, onOpenDiscussion }
}

afterEach(() => {
  unmount()
  vi.unstubAllGlobals()
  vi.clearAllMocks()
})

describe('Task Slack threads', () => {
  it('hides the section for a workspace without Slack', async () => {
    const { container } = await render([], true, false)
    expect(container.textContent).toBe('')
  })

  it('keeps sending status, discussion links and edit controls separate for each thread', async () => {
    const { container, onOpenDiscussion } = await render([payments, qa], false)
    expect(container.textContent).toContain('Replies sync to #payments')
    expect(container.textContent).toContain('#qa · Importing replies · Replies stay in Helpin')
    expect(container.querySelectorAll('button')).toHaveLength(0)
    expect(container.querySelectorAll('a[target="_blank"]')).toHaveLength(1)
    expect(container.querySelector('a[target="_blank"]')?.getAttribute('href')).toBe(payments.permalink)
    const link = container.querySelector<HTMLAnchorElement>('a[href="#comment-b"]')!
    expect(link.textContent).toBe('4 replies')
    link.click()
    expect(onOpenDiscussion).toHaveBeenCalledWith('b')
  })

  it('never promises delivery for an unverified, blocked, or stopped channel', async () => {
    const { container } = await render([{ ...payments, can_send: false }, { ...qa, mode: 'linked' }])
    expect(container.textContent).toContain('Sending paused')
    expect(container.textContent).toContain('Linked only')
    expect(container.textContent).not.toContain('Replies sync to')
  })

  it('defaults to link only and requires a separate opt-in for history', async () => {
    vi.stubGlobal('ResizeObserver', class { observe() {} unobserve() {} disconnect() {} })
    const { container } = await render([])
    await act(async () => container.querySelector<HTMLButtonElement>('[aria-label="Link a Slack thread"]')!.click())
    const dialog = document.querySelector('[role="dialog"]')!
    expect(dialog.querySelector<HTMLInputElement>('input:checked')?.value).toBe('linked')
    expect(dialog.querySelector('[role="checkbox"]')).toBeNull()
    await act(async () => dialog.querySelector<HTMLInputElement>('input[value="import"]')!.click())
    const history = dialog.querySelector<HTMLButtonElement>('[role="checkbox"]')!
    expect(history.getAttribute('aria-checked')).toBe('false')
    await act(async () => history.click())
    const field = dialog.querySelector<HTMLInputElement>('input[type="url"]')!
    await act(async () => {
      Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')?.set?.call(field, payments.permalink)
      field.dispatchEvent(new Event('input', { bubbles: true }))
    })
    await act(async () => dialog.querySelector<HTMLButtonElement>('button[type="submit"]')!.click())
    expect(slackService.saveTaskThread).toHaveBeenCalledWith('ws', 'task', {
      mode: 'import', import_history: true, permalink: payments.permalink,
    }, undefined)
  })
})
