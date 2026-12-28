// @vitest-environment jsdom
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { TooltipProvider } from '@/components/ui/tooltip'
import type { SupportConversation, SupportEmailVerification } from '@/lib/pmTypes'
import { queryKeys } from '@/lib/queryKeys'
import { supportService } from '@/lib/services/supportService'
import { VerificationIndicator, VerificationNotice } from '../SupportEmailVerification'

;(globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

const conversation = {
  id: 'conv', workspace_id: 'ws', customer_name: 'Avery Lane', customer_email: 'avery@recipient.test',
  channel: 'widget', status: 'open',
} as SupportConversation
const key = queryKeys.support.emailVerification('ws', 'conv')
const needsCheck: SupportEmailVerification = { state: 'none', guidance: 'verify_email', can_request: true }
let client: QueryClient
let container: HTMLDivElement
let root: ReturnType<typeof createRoot>

beforeEach(() => {
  client = new QueryClient()
  container = document.createElement('div')
  document.body.appendChild(container)
  root = createRoot(container)
})

afterEach(() => {
  act(() => root.unmount())
  container.remove()
  client.clear()
  vi.restoreAllMocks()
})

async function settle() {
  await act(async () => { await new Promise(resolve => setTimeout(resolve, 10)) })
}

async function render(status: SupportEmailVerification, c = conversation) {
  const read = vi.spyOn(supportService, 'emailVerification').mockResolvedValue({ data: status, error: null })
  await act(async () => {
    root.render(
      <QueryClientProvider client={client}>
        <TooltipProvider>
          <VerificationNotice conversation={c} />
          <VerificationIndicator conversation={c} />
        </TooltipProvider>
      </QueryClientProvider>,
    )
  })
  await settle()
  return read
}

describe('widget email verification', () => {
  it('only offers a request to the current address, then updates both surfaces', async () => {
    const offer = vi.spyOn(supportService, 'requestEmailVerification').mockResolvedValue({
      data: { state: 'offered', can_request: false }, error: null,
    })
    await render(needsCheck)
    expect(offer).not.toHaveBeenCalled()
    const notice = container.querySelector('[role=status]')!
    expect(notice.textContent).toContain('Anyone can enter an email address in chat')
    expect(notice.textContent).toContain(conversation.customer_email)
    expect(notice.lastElementChild?.textContent).toContain('Ask Avery to verify')
    await act(async () => (notice.lastElementChild as HTMLButtonElement).click())
    await settle()
    expect(offer).toHaveBeenCalledWith('ws', 'conv', 'avery@recipient.test')
    expect(container.textContent).toContain('Waiting for Avery')
    expect(container.querySelector('[aria-label="Waiting for email verification"]')).toBeTruthy()
    expect(container.textContent).toContain('No code has been sent yet')
    expect(container.textContent).not.toContain('Ask Avery to verify')
    act(() => {
      client.setQueryData(key, { email: conversation.customer_email, status: { state: 'verified', can_request: false } })
    })
    await settle()
    expect(container.querySelector('[role=status]')).toBeNull()
    expect(container.querySelector('[aria-label="Email verified for this chat"]')).toBeTruthy()
  })

  it('does not show an alert for routine help or revive a stale prompt', async () => {
    await render({ state: 'expired', can_request: true })
    expect(container.querySelector('[role=status]')).toBeNull()
    expect(container.querySelector('[aria-label="Email not verified"]')).toBeTruthy()
  })

  it('requires account access even with a verified email', async () => {
    await render({ state: 'verified', guidance: 'authenticate', can_request: false })
    expect(container.textContent).toContain('Check account access')
    expect(container.textContent).not.toContain('Ask Avery to verify')
  })

  it('never applies the previous email’s proof to a changed address', async () => {
    await render({ state: 'verified', can_request: false })
    await render(needsCheck, { ...conversation, customer_email: 'other@recipient.test' })
    expect(container.querySelector('[aria-label="Email verified for this chat"]')).toBeNull()
    expect(container.textContent).toContain('other@recipient.test')
  })

  it('distinguishes visitor resends from teammate requests and respects the send limit', async () => {
    const sent = { state: 'sent', can_request: false } as const
    await render(sent)
    expect(container.textContent).toContain('ask Avery to select Resend code in the chat widget')
    expect(container.querySelector('[role=status] button:not([aria-label])')).toBeNull()
    act(() => {
      client.setQueryData(key, { email: conversation.customer_email, status: { ...sent, visitor_resend_limit_reached: true } })
    })
    await settle()
    expect(container.textContent).toContain('most recent code')
    expect(container.textContent).not.toContain('Resend code')
  })

  it('shows when a teammate can ask again, then lets them reopen the widget prompt', async () => {
    const offer = vi.spyOn(supportService, 'requestEmailVerification').mockResolvedValue({
      data: { state: 'offered', can_request: false }, error: null,
    })
    await render({ state: 'skipped', guidance: 'verify_email', can_request: false,
      request_again_at: new Date(Date.now() + 600_000).toISOString() })
    expect(container.textContent).toContain('Ask Avery to sign in')
    expect(container.textContent).toContain('You can request verification again at')
    expect(container.textContent).not.toContain('Request email verification again')
    act(() => {
      client.setQueryData(key, { email: conversation.customer_email, status: { ...needsCheck, state: 'skipped' } })
    })
    await settle()
    const again = container.querySelector('[role=status]')?.lastElementChild as HTMLButtonElement
    expect(again.textContent).toContain('Request email verification again')
    expect(offer).not.toHaveBeenCalled()
    await act(async () => again.click())
    await settle()
    expect(offer).toHaveBeenCalledTimes(1)
    expect(container.textContent).toContain('No code has been sent yet')
  })

  it('does not request verification state on an email thread', async () => {
    const read = await render(needsCheck, { ...conversation, channel: 'email' })
    expect(read).not.toHaveBeenCalled()
    expect(container.textContent).toBe('')
  })
})
