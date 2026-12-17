import type { SupportMessage, TicketSource } from '@/lib/pmTypes';
import { isExternalSupportEmailReply, type SupportReceiptStatus } from './helpers';
import { getReplyDestination, getReplyDeliveryMode } from './replyDelivery';
import { hasChatTransport } from '@/lib/supportChannels';

import type { MessageActivity } from './emailDeliveryState';

export type DeliveryState =
  | 'sent'
  | 'delivered'
  | 'read'
  | 'queued'
  | 'sending'
  | 'failed'
  | 'unknown'
  | 'external';
export interface ChannelDelivery {
  channel: 'chat' | 'email' | 'telegram' | 'slack';
  state: DeliveryState;
  description: string;
  label?: string;
  partial?: boolean;
}
export interface MessageDelivery {
  channels: ChannelDelivery[];
  state: DeliveryState;
}

function emailDelivery(message: SupportMessage, receipt?: SupportReceiptStatus): ChannelDelivery {
  let metadata: { email_delivery_status?: string; email_delivery_error?: string } = {};
  try {
    metadata = JSON.parse(message.metadata ?? '{}') ?? {};
  } catch {
    /* Legacy messages may not have valid metadata. */
  }
  const status = message.email_delivery_status || metadata.email_delivery_status;
  const rawError = message.email_delivery_error || metadata.email_delivery_error;
  const error =
    rawError === 'The provider blocked email delivery. Review the recipients.'
      ? 'Postmark blocked email delivery. Review the recipients.'
      : rawError;
  const email = (state: DeliveryState, label: string): ChannelDelivery => ({
    channel: 'email',
    state,
    description: `Email ${label}${state === 'failed' && error ? ` · ${error}` : ''}`,
  });
  if (status === 'checking') return { ...email('sending', 'checking delivery'), label: 'Checking delivery' };
  if (status === 'spam_complaint') return email('failed', 'marked as spam');
  if (status === 'blocked') return email('failed', 'not sent');
  if (status === 'failed' || status === 'bounced') return email('failed', 'failed');
  if (message.email_read_at || status === 'opened' || receipt === 'read_email')
    return email('read', 'opened');
  if (status === 'delivered' || receipt === 'delivered_email') return email('delivered', 'delivered');
  if (message.email_notified_at || status === 'sent' || receipt === 'sent_email')
    return email('sent', 'sent');
  if (status === 'sending' || receipt === 'sending_email') return email('sending', 'sending');
  if (
    status === 'queued' ||
    (message.cancellable_until && Date.parse(message.cancellable_until) > Date.now())
  )
    return email('queued', 'queued');
  return email('unknown', 'status unavailable');
}

const CHANNEL_DELIVERY_REASONS: Record<string, string> = {
  blocked: 'the customer blocked the bot',
  auth: 'Telegram rejected the bot token',
  disconnected: 'the bot was disconnected',
  retries_exhausted: 'Telegram kept refusing it',
  too_large: 'a file is too large for Telegram',
};

function providerDelivery(
  delivery: NonNullable<SupportMessage['channel_delivery']>,
  provider: 'telegram' | 'slack',
): ChannelDelivery {
  const name = provider === 'slack' ? 'Slack' : 'Telegram';
  const reason = delivery.error_code
    ? CHANNEL_DELIVERY_REASONS[delivery.error_code]?.replaceAll('Telegram', name)
    : undefined;
  const entry = (state: DeliveryState, description: string): ChannelDelivery => ({
    channel: provider,
    state,
    description,
  });
  switch (delivery.status) {
    case 'sent':
      return entry('sent', `Sent to ${name}`);
    case 'sending':
      return entry('sending', `Sending to ${name}`);
    case 'unconfirmed':
      return entry('failed', `${name} did not confirm delivery`);
    case 'cancelled':
      return entry('failed', `Not sent${reason ? `: ${reason}` : ''}`);
    default:
      return entry('failed', `Not delivered to ${name}${reason ? `: ${reason}` : ''}`);
  }
}

/** Keep each channel's outcome; a successful chat must not hide an email failure. */
export function getMessageDelivery(
  message: SupportMessage,
  {
    source,
    contactLastSeenAt,
    receiptStatus,
    activity,
    checking,
  }: {
    checking?: boolean;
    activity?: MessageActivity;
    source?: TicketSource;
    contactLastSeenAt?: string;
    receiptStatus?: SupportReceiptStatus;
  } = {},
): MessageDelivery | null {
  if (
    message.sender_type === 'customer' ||
    message.is_internal ||
    (message.message_type && message.message_type !== 'reply') ||
    message.pending_send
  )
    return null;
  if (isExternalSupportEmailReply(message.metadata) || receiptStatus === 'sent_outside_helpin') {
    return {
      channels: [
        {
          channel: 'email',
          state: 'external',
          description: 'Email sent outside Helpin · Delivery tracking unavailable',
        },
      ],
      state: 'external',
    };
  }
  const mode = getReplyDeliveryMode(message.metadata);
  let email = emailDelivery(message, receiptStatus);
  const copies = activity?.recipients ?? [];
  if (checking)
    email = {
      channel: 'email',
      state: 'sending',
      description: 'Checking delivery',
      label: 'Checking delivery',
    };
  else if (copies.length) {
    const bounced = copies.filter((r) => ['bounced', 'spam_complaint'].includes(r.status));
    const checking = copies.some((r) => r.status === 'checking');
    if (bounced.length) {
      const ready = bounced.filter((r) => r.can_resend).length;
      const label = ready
        ? `${ready} to resend`
        : copies.length > 1
          ? `${bounced.length} of ${copies.length} bounced`
          : bounced[0].status === 'spam_complaint'
            ? 'Email blocked'
            : 'Email bounced';
      email = {
        channel: 'email',
        state: 'failed',
        description: label,
        label,
        partial: bounced.length < copies.length,
      };
    } else if (checking)
      email = {
        channel: 'email',
        state: 'sending',
        description: 'Checking delivery',
        label: 'Checking delivery',
      };
    else {
      const confirmed = copies.every((r) => ['delivered', 'opened'].includes(r.status));
      const state = copies.every((r) => r.status === 'opened')
        ? 'read'
        : confirmed
          ? 'delivered'
          : copies.some((r) => r.status === 'unknown')
            ? 'unknown'
            : 'sent';
      email = {
        channel: 'email',
        state,
        description:
          state === 'read'
            ? 'Email opened'
            : state === 'unknown'
              ? 'Email receipt unavailable'
              : `Email ${state}`,
      };
    }
  } else if (email.state === 'failed') {
    email.label =
      message.email_delivery_status === 'bounced'
        ? 'Email bounced'
        : email.description.startsWith('Email not sent')
          ? 'Email not sent'
          : 'Email failed';
  }
  const hasEmail =
    copies.length > 0 ||
    (mode
      ? mode !== 'chat_only'
      : !message.channel_delivery &&
        (message.via_channel === 'email' ||
          source === 'email' ||
          !!message.cancellable_until ||
          email.state !== 'unknown'));
  const hasChat = mode
    ? mode !== 'email_only'
    : hasChatTransport(source) ||
      hasChatTransport(message.via_channel) ||
      receiptStatus === 'read' ||
      receiptStatus === 'sent' ||
      receiptStatus === 'delivered';
  const channels: ChannelDelivery[] = [];
  const transport = getReplyDestination(message.metadata).reply_transport;
  if (message.channel_delivery) {
    const provider = message.channel_delivery.provider ?? message.via_channel ?? source;
    channels.push(providerDelivery(message.channel_delivery, provider === 'slack' ? 'slack' : 'telegram'));
  } else if (transport === 'slack' || transport === 'telegram') {
    channels.push(providerDelivery({ status: 'sending', retryable: false }, transport));
  } else if (hasChat) {
    const seen =
      receiptStatus === 'read' ||
      (hasChatTransport(source) &&
        !!contactLastSeenAt &&
        Date.parse(contactLastSeenAt) >= Date.parse(message.created_at));
    // Persisted in the conversation means sent; only a visitor read cursor confirms seen.
    const state = message.id.startsWith('optimistic-') ? 'sending' : seen ? 'read' : 'sent';
    channels.push({ channel: 'chat', state, description: `Chat ${state === 'read' ? 'seen' : state}` });
  }
  if (hasEmail) {
    channels.unshift(
      message.id.startsWith('optimistic-') && email.state !== 'failed'
        ? { channel: 'email', state: 'sending', description: 'Email sending' }
        : email,
    );
  }
  if (!channels.length) return null;
  // Keep the aggregate for older callers. Render the individual channel receipts.
  const state =
    (['read', 'delivered', 'sent', 'sending', 'queued', 'failed', 'unknown'] as const).find((candidate) =>
      channels.some((channel) => channel.state === candidate),
    ) ?? 'unknown';
  return { channels, state };
}
