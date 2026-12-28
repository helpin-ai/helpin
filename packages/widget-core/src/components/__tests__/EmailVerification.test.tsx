import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, waitFor } from '@testing-library/preact';
import { EmailVerification } from '../EmailVerification';
import type { VerifyWidgetEmail } from '../../types';

const offer = { state: 'offered' as const, request_id: 'ticket', masked_email: 'a•••@mail.test' };
const sent = { ...offer, state: 'sent' as const, resend_at: new Date(Date.now() + 60000).toISOString() };

describe('Visitor email verification', () => {
  it('only sends on consent, retries in a dedicated field and clears the code on success', async () => {
    const request = vi.fn<VerifyWidgetEmail>()
      .mockResolvedValueOnce(offer).mockResolvedValueOnce(sent)
      .mockResolvedValueOnce({ ...sent, issue: 'invalid' })
      .mockResolvedValueOnce({ ...offer, state: 'verified' });
    const ui = render(<EmailVerification conversationId="c" request={request} />);
    const send = await ui.findByText('Send code');
    expect(request.mock.calls).toEqual([['c', 'status']]);
    fireEvent.click(send);
    const field = await ui.findByLabelText('6-digit verification code') as HTMLInputElement;
    expect((ui.getByText(/^Resend in/) as HTMLButtonElement).disabled).toBe(true);
    fireEvent.input(field, { target: { value: '01 2345' } });
    expect(field.value).toBe('012345');
    fireEvent.submit(ui.getByRole('form'));
    expect(request.mock.calls[2]).toEqual(['c', 'verify', 'ticket', '012345']);
    await ui.findByRole('alert');
    expect(field.value).toBe('');
    fireEvent.input(field, { target: { value: '768912' } });
    fireEvent.submit(ui.getByRole('form'));
    await ui.findByText('Email verified for this chat.');
    expect(request.mock.calls.slice(1)).toEqual([
      ['c', 'send', 'ticket', undefined], ['c', 'verify', 'ticket', '012345'], ['c', 'verify', 'ticket', '768912'],
    ]);
    expect(ui.queryByRole('textbox')).toBeNull();
    fireEvent.click(ui.getByLabelText('Dismiss'));
    expect(ui.queryByRole('status')).toBeNull();
  });

  it('refreshes for the agent event and keeps skip free of sends', async () => {
    const request = vi.fn<VerifyWidgetEmail>()
      .mockResolvedValueOnce({ state: 'none' }).mockResolvedValueOnce(offer)
      .mockResolvedValueOnce({ ...offer, state: 'skipped' });
    const ui = render(<EmailVerification conversationId="c" request={request} revision={1} />);
    await waitFor(() => expect(request).toHaveBeenCalledTimes(1));
    ui.rerender(<EmailVerification conversationId="c" request={request} revision={2} />);
    fireEvent.click(await ui.findByText('Continue in chat'));
    await waitFor(() => expect(ui.queryByRole('form')).toBeNull());
    expect(request.mock.calls.map(c => c[1])).toEqual(['status', 'status', 'skip']);
  });
  it('does not present an expired challenge or its address in another chat', async () => {
    const request = vi.fn<VerifyWidgetEmail>().mockResolvedValueOnce({ ...sent, expires_at: new Date(1).toISOString() })
      .mockResolvedValueOnce({ state: 'none' });
    const ui = render(<EmailVerification key="c" conversationId="c" request={request} />);
    await ui.findByText(/request expired/);
    expect(ui.queryByRole('textbox')).toBeNull();
    ui.rerender(<EmailVerification key="d" conversationId="d" request={request} />);
    expect(ui.queryByRole('status')).toBeNull();
  });
});
