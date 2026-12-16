import { describe, expect, it } from 'vitest';
import type { SupportMessage } from '@/lib/pmTypes';
import { getMessageDelivery } from '../messageDelivery';
import type { EmailRecipient } from '../emailDeliveryState';

const message = {
  id: 'message-1',
  message_type: 'reply',
  sender_type: 'user',
  metadata: JSON.stringify({ delivery_mode: 'chat_and_email' }),
} as SupportMessage;

function channels(...recipients: EmailRecipient[]) {
  return getMessageDelivery(message, { receiptStatus: 'read', activity: { recipients, history: [] } })!
    .channels;
}

const to = { address: 'primary@example.com', role: 'To', status: 'opened', attempt: 'a', can_resend: false };
const cc = { address: 'copy@example.com', role: 'Cc', status: 'bounced', attempt: 'a', can_resend: false };

describe('email activity receipts', () => {
  it('puts a partial bounce first and preserves the chat read receipt', () => {
    expect(channels(to, cc)).toMatchObject([
      { channel: 'email', state: 'failed', partial: true, label: '1 of 2 bounced' },
      { channel: 'chat', state: 'read' },
    ]);
  });

  it('keeps the original bounce until a new attempt is accepted', () => {
    expect(channels(to, { ...cc, can_resend: true })[0].label).toBe('1 to resend');
    const resent = channels(to, { ...cc, status: 'sent', attempt: 'b' })[0];
    expect(resent.state).toBe('sent');
    expect(resent.label).toBeUndefined();
    expect(channels(to, { ...cc, status: 'delivered' })[0].state).toBe('delivered');
    expect(channels(to, { ...cc, status: 'opened' })[0].state).toBe('read');
  });

  it('does not present an uncertain send or complaint as a successful email', () => {
    expect(channels({ ...to, status: 'checking' })[0].label).toBe('Checking delivery');
    expect(channels({ ...to, status: 'spam_complaint' })[0].label).toBe('Email blocked');
  });
});
