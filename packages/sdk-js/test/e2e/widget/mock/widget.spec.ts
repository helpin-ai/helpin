import { expect, test, type Page } from '@playwright/test'
import {
  CONVERSATION_ID,
  LINK_PREVIEW_URL,
  WIDGET_HOST,
  WIDGET_KEY,
  installWidgetMocks,
  type InstallWidgetMockOptions,
} from './widgetE2E'

declare global {
  interface Window {
    helpin?: (...args: unknown[]) => unknown
    __widgetE2E?: {
      clearRequests: () => void
      clearSentMessages: () => void
      disconnect: () => void
      emit: (payload: unknown) => void
      getRequests: () => Array<{ method: string; url: string; body?: Record<string, unknown> }>
      getSentMessages: () => Array<{ type: string; data?: Record<string, unknown> }>
      getSocketCount: () => number
      isReady: boolean
      setSocketBehavior: (mode: 'open' | 'fail') => void
    }
    helpin?: ((...args: unknown[]) => unknown) & {
      _widgetManager?: {
        wsRetryCount?: number
        connectionIssueStartedAt?: number | null
      }
    }
  }
}

async function bootWidget(page: Page, options: InstallWidgetMockOptions = {}) {
  await installWidgetMocks(page, options)
  await page.goto('/test/e2e/widget/mock/test-page.html')
  await page.waitForFunction(() => typeof window.helpin === 'function')

  await page.evaluate(({ key, host }) => {
    window.helpin?.('boot', { key, host })
  }, { key: WIDGET_KEY, host: WIDGET_HOST })

  await expect.poll(async () => {
    return page.evaluate(() => window.helpin?.('isWidgetReady') === true)
  }).toBe(true)

  await expect(page.locator('.helpin-launcher')).toBeVisible()
}

async function openWidget(page: Page) {
  await page.evaluate(() => {
    window.helpin?.('open')
  })
  await expect(page.locator('.helpin-chat-window')).toBeVisible()
}

test('boots the widget and shows the workspace name before a teammate replies', async ({ page }) => {
  await bootWidget(page)
  await openWidget(page)

  await expect(page.locator('.helpin-conversation-title')).toHaveText('Support')
  await expect(page.locator('.helpin-message-list')).toContainText('Initial message')
})

const salesOption = { id: 'sales', label: 'Talk to sales' }

for (const edit of [false, true]) {
  test(`closed quick option waits for Send with a privacy notice (edit=${edit})`, async ({ page }) => {
    await bootWidget(page, {
      newVisitor: true,
      quickOptions: [salesOption],
      privacyNotice: { enabled: true, policyUrl: 'https://example.com/privacy', text: 'Read our policy.' },
    })
    await page.getByRole('button', { name: salesOption.label }).click()
    await expect(page.getByRole('complementary', { name: 'Chat privacy notice' })).toBeVisible()
    const input = page.locator('.helpin-compose-input')
    await expect(input).toHaveValue(salesOption.label)
    const outgoing = () => page.evaluate(() => window.__widgetE2E!.getSentMessages().filter(frame => frame.type === 'message:send'))
    expect(await outgoing()).toEqual([])

    const content = edit ? 'Help with my invoice' : salesOption.label
    if (edit) await input.fill(content)
    await page.getByRole('button', { name: 'Send message' }).click()
    await expect.poll(outgoing).toEqual([{ type: 'message:send', data: edit ? { content } : { content, quick_option_id: salesOption.id } }])
  })
}

test('quick options hide while a file is attached and return after removal', async ({ page }) => {
  await bootWidget(page, { newVisitor: true, quickOptions: [salesOption] })
  await openWidget(page)
  const pill = page.getByRole('button', { name: salesOption.label })
  await expect(pill).toBeVisible()
  await page.locator('input[type="file"]').setInputFiles({
    name: 'invoice.txt', mimeType: 'text/plain', buffer: Buffer.from('receipt'),
  })
  await expect(page.getByText('7 B · Ready to send')).toBeVisible()
  await expect(pill).toBeHidden()
  await page.getByRole('button', { name: 'Remove invoice.txt' }).click()
  await expect(pill).toBeVisible()
})

for (const width of [1280, 390]) {
  for (const widgetPosition of ['bottom-left', 'bottom-right'] as const) {
    test(`positions the launcher and chat window at ${widgetPosition} on a ${width}px viewport`, async ({ page }) => {
      await page.setViewportSize({ width, height: 844 })
      await bootWidget(page, { widgetPosition })
      const launcher = page.locator('.helpin-launcher')
      const side = widgetPosition === 'bottom-left' ? 'left' : 'right'
      const opposite = side === 'left' ? 'right' : 'left'
      const inset = width <= 640 ? '16px' : '20px'
      await expect(launcher).toHaveCSS(side, inset)
      await expect(launcher).toHaveCSS('bottom', inset)
      await expect(launcher).toHaveCSS('width', '60px')
      await openWidget(page)
      const chat = page.locator('.helpin-chat-window')
      await expect(chat).toHaveCSS(side, width <= 640 ? '0px' : '20px')
      if (width <= 640) {
        await expect(chat).toHaveCSS(opposite, '0px')
        await expect(chat).toHaveCSS('width', `${width}px`)
        await expect(launcher).toBeHidden()
      }
      await page.evaluate(() => window.helpin?.('close'))
      await expect(launcher).toBeVisible()
      await expect(launcher).toHaveCSS(side, inset)
    })
  }
}

test('shows unread state on the launcher and in the messages list', async ({ page }) => {
  await bootWidget(page, { unreadCount: 2 })

  await expect(page.locator('.helpin-unread-badge')).toHaveText('2')

  await page.evaluate(() => {
    window.helpin?.('openMessages')
  })

  await expect(page.locator('.helpin-conversation-item')).toContainText('Initial message')
  await expect(page.locator('.helpin-conversation-item-unread')).toHaveAttribute('aria-label', '2 unread')
})

test('renders a clickable bare URL and a link preview when the customer sends a link', async ({ page }) => {
  await bootWidget(page)
  await openWidget(page)

  await page.locator('.helpin-compose-input').fill(LINK_PREVIEW_URL)
  await page.locator('.helpin-compose-send').click()

  await expect(page.locator(`.helpin-message-content a[href="${LINK_PREVIEW_URL}"]`).last()).toBeVisible()
  await expect(page.locator('.helpin-link-preview-title').last()).toHaveText('Example Docs')

  await expect.poll(async () => {
    return page.evaluate(() => window.__widgetE2E?.getSentMessages() || [])
  }).toEqual(expect.arrayContaining([
    {
      type: 'message:send',
      data: { content: LINK_PREVIEW_URL },
    },
  ]))
})

test('shows agent typing identity and clears it on typing stop', async ({ page }) => {
  await bootWidget(page)
  await openWidget(page)

  await page.evaluate(() => {
    window.__widgetE2E?.emit({
      type: 'typing:start',
      data: {
        agent_name: 'Alice Agent',
        agent_avatar: 'https://example.com/alice.png',
      },
    })
  })

  const typingIndicator = page.locator('.helpin-typing-indicator')
  await expect(typingIndicator).toBeVisible()
  await expect(typingIndicator).toContainText('Alice Agent is typing...')
  await expect(typingIndicator.locator('img[alt="Alice Agent"]')).toBeVisible()

  await page.evaluate(() => {
    window.__widgetE2E?.emit({
      type: 'typing:stop',
      data: {},
    })
  })

  await expect(page.locator('.helpin-typing-indicator')).toHaveCount(0)
})

test('requests a transcript for the active conversation from the conversation menu', async ({ page }) => {
  await bootWidget(page)
  await openWidget(page)

  await page.evaluate(() => {
    window.__widgetE2E?.clearRequests()
  })

  await page.locator('.helpin-conversation-header-btn').click()
  await page.getByRole('button', { name: 'Transcript' }).click()
  await page.locator('.helpin-conversation-transcript-input').fill('visitor@example.com')
  await page.getByRole('button', { name: 'Send transcript' }).click()

  await expect.poll(async () => {
    return page.evaluate(() => window.__widgetE2E?.getRequests() || [])
  }).toEqual(expect.arrayContaining([
    {
      method: 'POST',
      url: `https://${WIDGET_HOST}/widget/conversations/${CONVERSATION_ID}/transcript`,
      body: {
        session_token: 'session-1',
        email: 'visitor@example.com',
      },
    },
  ]))

  await expect(page.locator('.helpin-conversation-transcript-status')).toContainText('Transcript sent to visitor@example.com')
})

test('renders inbound agent messages and updates the launcher unread badge while hidden', async ({ page }) => {
  await bootWidget(page)

  await page.evaluate(() => {
    window.__widgetE2E?.emit({
      type: 'message:received',
      data: {
        id: 'msg-agent-1',
        conversation_id: 'conv-1',
        sender_type: 'agent',
        sender_name: 'Alice Agent',
        sender_avatar: 'https://example.com/alice.png',
        content: 'We have an update for you.',
        created_at: '2026-03-27T20:05:00Z',
      },
    })
  })

  await expect(page.locator('.helpin-unread-badge')).toHaveText('1')

  await openWidget(page)
  await expect(page.locator('.helpin-message-list')).toContainText('We have an update for you.')
})

test('restores a stored widget session on boot and again after reconnect', async ({ page }) => {
  await bootWidget(page, { persistedSession: true })
  await openWidget(page)
  const locale = await page.evaluate(() => navigator.language)

  await expect.poll(async () => {
    return page.evaluate(() => window.__widgetE2E?.getSentMessages() || [])
  }).toEqual(expect.arrayContaining([
    {
      type: 'session:restore',
      data: { session_token: 'session-1', locale },
    },
  ]))

  await page.evaluate(() => {
    window.__widgetE2E?.clearSentMessages()
    window.__widgetE2E?.disconnect()
  })

  await page.waitForFunction(() => (window.__widgetE2E?.getSocketCount() || 0) > 1)

  await expect.poll(async () => {
    return page.evaluate(() => window.__widgetE2E?.getSentMessages() || [])
  }, { timeout: 5_000 }).toEqual(expect.arrayContaining([
    {
      type: 'session:restore',
      data: { session_token: 'session-1', locale },
    },
  ]))

  await expect(page.locator('.helpin-message-list')).toContainText('Initial message')
})

test('falls back to session:create when a stored session is rejected', async ({ page }) => {
  await bootWidget(page, { invalidStoredSession: true })
  await openWidget(page)
  const locale = await page.evaluate(() => navigator.language)

  await expect.poll(async () => {
    return page.evaluate(() => window.__widgetE2E?.getSentMessages() || [])
  }).toEqual(expect.arrayContaining([
    {
      type: 'session:restore',
      data: { session_token: 'session-1', locale },
    },
    {
      type: 'session:create',
      data: expect.objectContaining({
        anonymous_id: expect.any(String),
      }),
    },
  ]))

  await expect(page.locator('.helpin-message-list')).toContainText('Initial message')
})

test('shows the prolonged offline banner and manual reconnect recovers the widget', async ({ page }) => {
  await bootWidget(page)
  await openWidget(page)

  await page.evaluate(() => {
    window.__widgetE2E?.setSocketBehavior('fail')
    if (window.helpin?._widgetManager) {
      window.helpin._widgetManager.wsRetryCount = 10
      window.helpin._widgetManager.connectionIssueStartedAt = Date.now() - 30_000
    }
    window.__widgetE2E?.disconnect()
  })

  await expect(page.getByText("We've been offline for a while. We'll keep trying in the background, or reconnect now.")).toBeVisible()
  await expect(page.getByRole('button', { name: 'Reconnect' })).toBeVisible()
  await expect(page.locator('.helpin-compose-input')).toHaveAttribute('placeholder', 'Write a message — we’ll send it when reconnected')
  await expect(page.locator('.helpin-compose-input')).toBeEnabled()

  await page.evaluate(() => {
    window.__widgetE2E?.setSocketBehavior('open')
  })
  await page.getByRole('button', { name: 'Reconnect' }).click()

  await expect(page.getByText("We've been offline for a while. We'll keep trying in the background, or reconnect now.")).toHaveCount(0)
  await expect(page.locator('.helpin-compose-input')).not.toBeDisabled()
  await expect(page.locator('.helpin-message-list')).toContainText('Initial message')
})

test('recovers automatically in the background when the server comes back', async ({ page }) => {
  await bootWidget(page)
  await openWidget(page)

  const initialSocketCount = await page.evaluate(() => window.__widgetE2E?.getSocketCount() || 0)

  await page.evaluate(() => {
    window.__widgetE2E?.setSocketBehavior('fail')
    window.__widgetE2E?.disconnect()
  })

  await expect(page.getByText('Connection lost. Reconnecting…')).toBeVisible()
  await expect(page.locator('.helpin-compose-input')).toHaveAttribute('placeholder', 'Write a message — we’ll send it when reconnected')

  await page.waitForTimeout(300)
  await page.evaluate(() => {
    window.__widgetE2E?.setSocketBehavior('open')
  })

  await expect.poll(async () => {
    return page.evaluate(() => window.__widgetE2E?.getSocketCount() || 0)
  }, { timeout: 5_000 }).toBeGreaterThan(initialSocketCount)

  await expect(page.getByText('Connection lost. Reconnecting…')).toHaveCount(0)
  await expect(page.locator('.helpin-compose-input')).not.toBeDisabled()
  await expect(page.locator('.helpin-message-list')).toContainText('Initial message')
})

test('uploads an attachment and sends it with the customer message', async ({ page }) => {
  const filename = 'Customer statement with a detailed breakdown of the outstanding invoice balance v12.txt'
  await page.setViewportSize({ width: 375, height: 812 })
  await bootWidget(page)
  await openWidget(page)

  await page.evaluate(() => {
    window.__widgetE2E?.clearRequests()
    window.__widgetE2E?.clearSentMessages()
  })

  await page.locator('input[type="file"]').setInputFiles({
    name: filename,
    mimeType: 'text/plain',
    buffer: Buffer.from('hello from attachment'),
  })

  await expect(page.getByText('21 B · Ready to send')).toBeVisible()
  const nameToggle = page.getByTitle(filename)
  const prefix = nameToggle.locator('.helpin-compact-filename__prefix')
  await expect.poll(() => prefix.evaluate(el => el.scrollWidth > el.clientWidth)).toBe(true)
  await expect(nameToggle.locator('.helpin-compact-filename__ending')).toHaveText(' v12.txt')
  await nameToggle.click()
  await expect(nameToggle.locator('.helpin-compose-full-name')).toHaveText(filename)
  await expect(nameToggle.locator('.helpin-compose-full-name')).toHaveCSS('position', 'static')

  await page.locator('.helpin-compose-send').click()

  await expect.poll(async () => {
    return page.evaluate(() => window.__widgetE2E?.getRequests() || [])
  }).toEqual(expect.arrayContaining([
    {
      method: 'POST',
      url: `https://${WIDGET_HOST}/widget/support/attachments`,
      body: {
        file_name: filename,
        file_size: 21,
        content_type: 'text/plain',
      },
    },
    {
      method: 'PATCH',
      url: `https://${WIDGET_HOST}/widget/support/attachments/att-1/confirm`,
    },
  ]))

  await expect.poll(async () => {
    return page.evaluate(() => window.__widgetE2E?.getSentMessages() || [])
  }).toEqual(expect.arrayContaining([
    {
      type: 'message:send',
      data: {
        content: '',
        attachment_ids: ['att-1'],
      },
    },
  ]))

  const download = page.getByRole('link', { name: `Download ${filename} 21 B` })
  await expect(download).toHaveAttribute('download', filename)
  await expect(download.locator('.helpin-compact-filename__ending')).toHaveText(' v12.txt')
})

for (const outcome of ['answer', 'handoff'] as const) {
  test(`shows loading after a research acknowledgment until ${outcome}`, async ({ page }) => {
    await bootWidget(page)
    await openWidget(page)
    const ack = {
      id: 'research-ack', conversation_id: CONVERSATION_ID, sender_type: 'ai', message_type: 'reply',
      content: "I'm checking the current plan details and will be right back.",
      metadata: { ai_reply_kind: 'conversational', ai_progress_state: 'checking' },
      created_at: new Date().toISOString(),
    }
    await page.evaluate((ack) => {
      window.__widgetE2E?.emit({ type: 'ai:response:start', data: { response_id: ack.id, conversation_id: ack.conversation_id, sender_type: 'ai' } })
      window.__widgetE2E?.emit({ type: 'ai:response:delta', data: { response_id: ack.id, conversation_id: ack.conversation_id, sequence: 1, delta: ack.content } })
      window.__widgetE2E?.emit({ type: 'message:received', data: ack })
      window.__widgetE2E?.emit({ type: 'ai:response:complete', data: { response_id: ack.id, conversation_id: ack.conversation_id } })
    }, ack)
    await expect(page.locator('.helpin-message-list')).toContainText(ack.content)
    await expect(page.locator('.helpin-ai-thinking')).toBeVisible()
    await expect(page.locator('.helpin-ai-thinking')).toContainText('Checking the details…')
    // A selected/reconnected conversation receives projected pending history.
    await page.evaluate((ack) => window.__widgetE2E?.emit({ type: 'conversation:messages', data: { messages: [ack] } }), ack)
    await expect(page.locator('.helpin-ai-thinking')).toBeVisible()
    await page.screenshot({ path: `test-results/research-pending-${outcome}.png` })
    await page.evaluate(({ outcome, conversationId }) => {
      window.__widgetE2E?.emit(outcome === 'answer'
        ? { type: 'message:received', data: { id: 'research-answer', conversation_id: conversationId, sender_type: 'ai', message_type: 'reply', content: 'Here are the current plan details.', metadata: { ai_reply_kind: 'answer' } } }
        : { type: 'conversation:escalated', data: { conversation_id: conversationId } })
    }, { outcome, conversationId: CONVERSATION_ID })
    await expect(page.locator('.helpin-ai-thinking')).toHaveCount(0)
  })
}


test('recovers a lost send acknowledgment from history without sending a duplicate', async ({ page }) => {
  await bootWidget(page, { dropMessageAcknowledgments: true })
  await openWidget(page)
  await page.locator('.helpin-compose-input').fill('Hi there')
  await page.locator('.helpin-compose-send').click()
  await expect(page.getByText('Sending message…', { exact: true })).toBeVisible()
  await expect(page.getByText('Sending message…', { exact: true })).toBeHidden({ timeout: 15_000 })
  await expect(page.locator('.helpin-message-list').getByText('Hi there', { exact: true })).toHaveCount(1)
  const sends = await page.evaluate(() => window.__widgetE2E?.getSentMessages().filter(frame => frame.type === 'message:send'))
  expect(sends).toHaveLength(1)
  const pending = await page.evaluate(key => sessionStorage.getItem(`helpin_pending_messages_${key}`), WIDGET_KEY)
  expect(pending).toBeNull()
})


test('clears Sending 2 messages after two identical offline sends lose their acknowledgments', async ({ page }) => {
  await bootWidget(page, { dropMessageAcknowledgments: true })
  await openWidget(page)
  await page.evaluate(() => {
    window.__widgetE2E?.setSocketBehavior('fail')
    if (window.helpin?._widgetManager) {
      window.helpin._widgetManager.wsRetryCount = 10
      window.helpin._widgetManager.connectionIssueStartedAt = Date.now() - 30_000
    }
    window.__widgetE2E?.disconnect()
  })
  for (let i = 0; i < 2; i++) {
    await page.locator('.helpin-compose-input').fill('Hi there')
    await page.locator('.helpin-compose-send').click()
  }
  await page.evaluate(() => window.__widgetE2E?.setSocketBehavior('open'))
  await page.getByRole('button', { name: 'Reconnect' }).click()
  await expect(page.getByText('Sending 2 messages…', { exact: true })).toBeVisible()
  await expect(page.getByText('Sending 2 messages…', { exact: true })).toBeHidden({ timeout: 15_000 })
  await expect(page.locator('.helpin-message-list').getByText('Hi there', { exact: true })).toHaveCount(2)
  expect(await page.evaluate(() => window.__widgetE2E?.getSentMessages().filter(frame => frame.type === 'message:send'))).toHaveLength(2)
  expect(await page.evaluate(key => sessionStorage.getItem(`helpin_pending_messages_${key}`), WIDGET_KEY)).toBeNull()
})
