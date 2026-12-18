import type { SupportMessageInfo } from '@/lib/pmTypes';
import { formatTimestamp } from './helpers';

function formatEmailStatus(info: SupportMessageInfo) {
  if (!info.email_delivery_status_label) return '';
  const parts = [info.email_delivery_status_label];
  if (info.delivered?.delivered_at) {
    parts.push(formatTimestamp(info.delivered.delivered_at));
  }
  if (info.not_delivered_reason) {
    parts.push(info.not_delivered_reason);
  }
  return parts.join(' · ');
}

function formatEmailList(values: string[] | null | undefined) {
  return (
    values
      ?.map((value) => value.trim())
      .filter(Boolean)
      .join(', ') ?? ''
  );
}

export function buildMessageInfoRows(info: SupportMessageInfo) {
  const rows: Array<readonly [string, string | boolean | null | undefined]> = [
    ['Identifier', info.id],
    [
      info.email_delivery_status === 'received' ? 'Received at' : info.external_email ? 'Sent at' : 'Created',
      formatTimestamp(info.sent_at),
    ],
    [info.external_email ? 'Sent by' : 'Sender', info.sender.name],
    ['Origin', info.origin],
  ];

  if (info.from?.includes('@')) {
    rows.push(['From', info.from]);
  }
  const address = (value: string) => (value.match(/<([^>]+)>/)?.[1] ?? value).trim().toLowerCase();
  if (info.reply_to?.includes('@') && address(info.reply_to) !== address(info.from)) {
    rows.push(['Reply-To', info.reply_to]);
  }
  if (info.to_email?.includes('@')) {
    rows.push(['To', info.to_email]);
  }
  const cc = formatEmailList(info.cc_emails);
  if (cc) {
    rows.push(['Cc', cc]);
  }
  const bcc = formatEmailList(info.bcc_emails);
  if (bcc) {
    rows.push(['Bcc', bcc]);
  }
  if (info.external_email && info.captured_via) {
    rows.push(['Added to Helpin', `Via the ${info.captured_via.toLowerCase()}`]);
  }
  if (info.type && info.type !== 'text') {
    rows.push(['Type', info.type]);
  }

  const emailStatus = formatEmailStatus(info);
  if (emailStatus) {
    rows.push(['Email status', emailStatus]);
  }
  if (info.read_status_label || info.read || info.read_at) {
    rows.push(['Read', info.read_status_label || (info.read_at ? formatTimestamp(info.read_at) : info.read)]);
  }
  if (info.edited) {
    rows.push(['Edited', info.edited_at ? formatTimestamp(info.edited_at) : info.edited]);
  }
  if (info.translated) {
    rows.push(['Translated', info.translation_language || info.translated]);
  }
  if (info.automated) {
    rows.push(['Automated', info.automated]);
  }

  return rows;
}
