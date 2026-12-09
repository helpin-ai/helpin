import { SupportEmailForwardingTab, SupportEmailSendersTab, ConversationRoutingTab } from '@/components/settings';
import { InboxAliasesTab } from '@/components/settings/InboxAliasesTab';
import { ConversationMergeSetting } from '@/components/settings/ConversationMergeSetting';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { SettingsPageFrame } from './SettingsPageFrame';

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

export function InboxesRoutingSettingsPage({
  tab,
  createInbox = false,
  createSender = false,
  aliasInbox, aliasEmail, addAlias,
  onTabChange,
}: {
  tab: InboxesRoutingTab;
  createInbox?: boolean;
  createSender?: boolean;
  aliasInbox?: string;
  aliasEmail?: string;
  addAlias?: boolean;
  onTabChange: (tab: string) => void;
}) {
  return (
    <SettingsPageFrame section="inboxes-routing">
      {({ workspaceId, currentWorkspaceName, currentWorkspaceWebsiteUrl, permissions }) => (
        <Tabs value={tab} onValueChange={onTabChange}>
          <div className="min-w-0 overflow-x-auto"><TabsList variant="line">
            {INBOXES_ROUTING_TABS.map(({ value, label }) => (
              <TabsTrigger key={value} value={value}>
                {label}
              </TabsTrigger>
            ))}
          </TabsList></div>
          <TabsContent value="inboxes" className="mt-4">
            <ConversationRoutingTab workspaceId={workspaceId} section="inboxes" createInbox={createInbox} />
          </TabsContent>
          <TabsContent value="routing" className="mt-4">
            <ConversationRoutingTab workspaceId={workspaceId} section="routing" />
          </TabsContent>
          <TabsContent value="merging" className="mt-4 space-y-4">
            <p className="text-sm text-muted-foreground">
              Conversations from the same customer can be merged by default.
            </p>
            <ConversationMergeSetting workspaceId={workspaceId} />
          </TabsContent>
          <TabsContent value="email" className="mt-4">
            <SupportEmailForwardingTab workspaceId={workspaceId} />
          </TabsContent>
          <TabsContent value="aliases" className="mt-4">
            <InboxAliasesTab key={JSON.stringify([workspaceId, aliasInbox, aliasEmail, addAlias])} workspaceId={workspaceId} initialInbox={aliasInbox} initialEmail={aliasEmail} add={addAlias} />
          </TabsContent>
          <TabsContent value="senders" className="mt-4">
            <SupportEmailSendersTab createSender={createSender} workspaceId={workspaceId} workspaceName={currentWorkspaceName} workspaceWebsiteUrl={currentWorkspaceWebsiteUrl} canManage={permissions.has('support.admin')} />
          </TabsContent>
        </Tabs>
      )}
    </SettingsPageFrame>
  );
}
