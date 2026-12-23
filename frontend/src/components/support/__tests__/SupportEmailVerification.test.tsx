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
    expect(container.textContent).not.toContain('Ask Avery')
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

  it('keeps chat available after a skip without immediately asking again', async () => {
    await render({ state: 'skipped', guidance: 'verify_email', can_request: false })
    expect(container.textContent).toContain('Ask Avery to sign in')
    expect(container.textContent).not.toContain('Ask Avery to verify')
    expect(container.querySelector('[role=status]')?.lastElementChild?.tagName).not.toBe('BUTTON')
  })

  it('does not request verification state on an email thread', async () => {
    const read = await render(needsCheck, { ...conversation, channel: 'email' })
    expect(read).not.toHaveBeenCalled()
    expect(container.textContent).toBe('')
  })
})
