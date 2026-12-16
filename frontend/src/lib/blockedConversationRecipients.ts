export class BlockedConversationRecipients extends Error {
  readonly addresses: string[];
  constructor(addresses: string[]) {
    super('Remove blocked recipients or unblock their email in CRM.');
    this.addresses = addresses;
  }
}
