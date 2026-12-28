export const INBOXES_ROUTING_TABS = [
  { value: 'inboxes', label: 'Inboxes' },
  { value: 'routing', label: 'Routing & Assignment' },
  { value: 'merging', label: 'Merging' },
  { value: 'email', label: 'Email Forwarding' },
  { value: 'senders', label: 'Sender Addresses' },
  { value: 'aliases', label: 'Inbox aliases' },
] as const;

export type InboxesRoutingTab = (typeof INBOXES_ROUTING_TABS)[number]['value'];

export function normalizeInboxesRoutingTab(value: unknown): InboxesRoutingTab {
  if (value === 'routing-assignment') return 'routing';
  return INBOXES_ROUTING_TABS.some((tab) => tab.value === value)
    ? value as InboxesRoutingTab
    : 'inboxes';
}
