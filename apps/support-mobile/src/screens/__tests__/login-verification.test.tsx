import { act, fireEvent, render, screen } from '@testing-library/react'
import { authService } from '@mobile/lib/services/auth-service'
import { LoginScreen } from '../login-screen'

vi.mock('@tanstack/react-router', () => ({ useNavigate: () => vi.fn() }))
vi.mock('@mobile/stores/auth-store', () => ({ bootstrapAuth: vi.fn() }))

afterEach(() => {
  vi.useRealTimers()
  vi.restoreAllMocks()
})

test('pending sign-in offers a manual resend for that address only', async () => {
  vi.useFakeTimers()
  vi.spyOn(authService, 'signin').mockResolvedValue({
    status: 403, code: 'email_verification_pending', data: null, error: 'Verify your email',
  })
  const request = vi.spyOn(authService, 'requestVerification').mockResolvedValue({
    data: { message: 'accepted' }, error: null,
  })
  render(<LoginScreen />)
  const email = screen.getByLabelText('Email')
  fireEvent.change(email, { target: { value: 'alice@example.com' } })
  fireEvent.change(screen.getByLabelText('Password'), { target: { value: 'password' } })
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: 'Sign in' })) })
  expect(request).not.toHaveBeenCalled()
  const resend = screen.getByRole('button', { name: 'Resend email' }) as HTMLButtonElement
  await act(async () => { fireEvent.click(resend) })
  expect(request).toHaveBeenCalledWith('alice@example.com')
  expect(resend.disabled).toBe(true)
  act(() => vi.advanceTimersByTime(60_000))
  expect(resend.disabled).toBe(false)
  fireEvent.change(email, { target: { value: 'bob@example.com' } })
  expect(screen.queryByRole('button', { name: 'Resend email' })).toBeNull()
})
