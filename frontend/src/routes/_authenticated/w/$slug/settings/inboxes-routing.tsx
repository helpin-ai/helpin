import { createFileRoute, redirect, useNavigate } from '@tanstack/react-router';
import { InboxesRoutingSettingsPage } from '@/pages/settings/InboxesRoutingSettingsPage';
import { normalizeInboxesRoutingTab, type InboxesRoutingTab } from '@/pages/settings/inboxesRoutingTabs';
import { SettingsRouteViewport } from '@/pages/settings/SettingsRouteViewport';

type InboxesRoutingSearch = {
  tab: InboxesRoutingTab;
  create_inbox: boolean;
  create_sender?: boolean;
  alias_inbox?: string;
  alias_email?: string;
  add_alias?: boolean;
};

export const Route = createFileRoute('/_authenticated/w/$slug/settings/inboxes-routing')({
  component: InboxesRoutingRoute,
  beforeLoad: ({ location, params }) => {
    if (new URLSearchParams(location.searchStr).get('tab') === 'delivery') {
      throw redirect({ to: '/w/$slug/settings/email-delivery', params, search: { type: 'support' }, replace: true });
    }
  },
  validateSearch: (search: Record<string, unknown>): InboxesRoutingSearch => ({
    tab: normalizeInboxesRoutingTab(search.tab),
    alias_inbox: typeof search.alias_inbox === 'string' ? search.alias_inbox : undefined,
    alias_email: typeof search.alias_email === 'string' ? search.alias_email : undefined,
    add_alias: search.add_alias === true || search.add_alias === 'true',
    create_sender: search.create_sender === true || search.create_sender === "true",
    create_inbox: search.create_inbox === true || search.create_inbox === 'true',
  }),
});

function InboxesRoutingRoute() {
  const { tab, create_inbox: createInbox, create_sender: createSender, alias_inbox, alias_email, add_alias } = Route.useSearch();
  const navigate = useNavigate({ from: Route.fullPath });

  const handleTabChange = (value: string) => {
    void navigate({
      to: Route.fullPath,
      search: { tab: normalizeInboxesRoutingTab(value), create_inbox: false },
      replace: true,
    });
  };

  return (
    <SettingsRouteViewport>
      <InboxesRoutingSettingsPage tab={tab} createInbox={createInbox} createSender={createSender} aliasInbox={alias_inbox} aliasEmail={alias_email} addAlias={add_alias} onTabChange={handleTabChange} />
    </SettingsRouteViewport>
  );
}
