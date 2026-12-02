// @vitest-environment jsdom
import { act } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'

const apiMocks = vi.hoisted(() => ({ stepUp: vi.fn() }))

vi.mock('../lib/adminApi', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../lib/adminApi')>()
  return { ...actual, adminApi: { ...actual.adminApi, stepUp: apiMocks.stepUp } }
})

import { AdminActionDialog } from '../components/AdminActionDialog'
import { AdminApiError } from '../lib/adminApi'
import { button, flush, render, typeInto } from './testUtils'

function renderDialog(onSubmit: (reason: string) => Promise<string>, onSuccess = vi.fn()) {
  const view = render(
    <AdminActionDialog<string>
      open
      onOpenChange={() => undefined}
      title="Revoke sessions"
      description="Signs the user out of every device."
      confirmLabel="Revoke sessions"
      onSubmit={onSubmit}
      onSuccess={onSuccess}
    />,
  )
  return { ...view, onSuccess }
}

const reasonField = () => document.body.querySelector('textarea')
const submit = async (label: string) => {
  await act(async () => {
    button(label)?.click()
  })
  await flush()
}

describe('AdminActionDialog', () => {
  afterEach(() => {
    document.body.innerHTML = ''
    apiMocks.stepUp.mockReset()
  })

  it('states the change and requires a reason before submitting', async () => {
    const onSubmit = vi.fn().mockResolvedValue('done')
    const { onSuccess, unmount } = renderDialog(onSubmit)

    expect(document.body.textContent).toContain('Signs the user out of every device.')
    expect(button('Revoke sessions')?.disabled).toBe(true)

    typeInto(reasonField(), '   ')
    expect(button('Revoke sessions')?.disabled).toBe(true)

    typeInto(reasonField(), 'Ticket 42')
    expect(button('Revoke sessions')?.disabled).toBe(false)
    await submit('Revoke sessions')

    expect(onSubmit).toHaveBeenCalledWith('Ticket 42')
    expect(onSuccess).toHaveBeenCalledWith('done')
    unmount()
  })

  it('asks for a TOTP code on reauth_required, steps up and retries once', async () => {
    const onSubmit = vi
      .fn()
      .mockRejectedValueOnce(new AdminApiError(403, 'enter your authentication code again to continue', 'reauth_required'))
      .mockResolvedValueOnce('done')
    apiMocks.stepUp.mockResolvedValue({ user_id: 'op' })
    const { onSuccess, unmount } = renderDialog(onSubmit)

    typeInto(reasonField(), 'Ticket 42')
    await submit('Revoke sessions')

    const codeField = document.body.querySelector('input[autocomplete="one-time-code"]')
    expect(codeField).not.toBeNull()
    expect(onSuccess).not.toHaveBeenCalled()
    expect(button('Verify and continue')?.disabled).toBe(true)

    typeInto(codeField, ' 123456 ')
    await submit('Verify and continue')

    expect(apiMocks.stepUp).toHaveBeenCalledWith('123456')
    expect(onSubmit).toHaveBeenCalledTimes(2)
    expect(onSuccess).toHaveBeenCalledWith('done')
    unmount()
  })

  it('shows the error when the step-up code is wrong and does not retry', async () => {
    const onSubmit = vi.fn().mockRejectedValueOnce(new AdminApiError(403, 'again', 'reauth_required'))
    apiMocks.stepUp.mockRejectedValue(new AdminApiError(401, 'invalid email, password or authentication code', 'invalid_credentials'))
    const { onSuccess, unmount } = renderDialog(onSubmit)

    typeInto(reasonField(), 'Ticket 42')
    await submit('Revoke sessions')
    typeInto(document.body.querySelector('input[autocomplete="one-time-code"]'), '000000')
    await submit('Verify and continue')

    expect(document.body.querySelector('[role="alert"]')?.textContent).toBe('invalid email, password or authentication code')
    expect(onSubmit).toHaveBeenCalledTimes(1)
    expect(onSuccess).not.toHaveBeenCalled()
    unmount()
  })

  it('shows other API errors without asking for a code', async () => {
    const onSubmit = vi.fn().mockRejectedValue(new AdminApiError(403, "you can't make this change to your own account", 'self_action_forbidden'))
    const { unmount } = renderDialog(onSubmit)

    typeInto(reasonField(), 'Ticket 42')
    await submit('Revoke sessions')

    expect(document.body.querySelector('[role="alert"]')?.textContent).toContain('your own account')
    expect(document.body.querySelector('input[autocomplete="one-time-code"]')).toBeNull()
    unmount()
  })
})
