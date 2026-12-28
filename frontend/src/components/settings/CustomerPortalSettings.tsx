import { useState } from 'react';
import { Link } from '@tanstack/react-router';
import { ExternalLink } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { SettingsGroup, SettingsSection } from './SettingsSection';
import { SettingsRow, SettingsSwitch } from './SettingsFields';
import { Skeleton } from '@/components/ui/skeleton';
import { useChatSettings, useCustomerPortalAccessSummary, useSupportAgents, useUpdateCustomerPortalSettings } from '@/hooks/queries/useSupport';
import { useDocsSpaces } from '@/hooks/queries';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/design-system/quiet-dropdown-select';
import { useSettingsAutosave } from '@/hooks/useSettingsAutosave';
import type { CustomerPortalAccessMode, CustomerPortalAccessSummary, SupportInboxSettings } from '@/lib/pmTypes';
import { serializeQueryFilterGroup } from '@/lib/queryBuilder';
import { HelpAssistantSetting } from './HelpAssistantSetting';
import { HelpSpacesPicker } from './HelpSpacesPicker';
import { toggleHelpSpaceId } from './helpSpaces';
import { SettingsAutosaveGuard } from './SettingsAutosaveGuard';
import { SettingsSaveBar } from './SettingsSaveBar';
import { SettingsSaveStatus } from './SettingsSaveStatus';

type PortalSettingsDraft = Pick<
  SupportInboxSettings,
  'portal_enabled' | 'portal_intake_enabled' | 'portal_anonymous_intake_enabled' | 'portal_show_reply_by'
> & { portal_cc_mode: '' | 'colleagues' | 'any' } & { widget_help_space_ids: string[] } & { portal_access_mode: CustomerPortalAccessMode; portal_ai_mode: 'off' | 'internal_note'; portal_ai_agent_id: string };

const accessModes: { value: CustomerPortalAccessMode; label: string; description: string }[] = [
  {
    value: 'approved_contacts',
    label: 'Approved contacts',
    description: 'Only CRM contacts a support admin has allowed can sign in.',
  },
  {
    value: 'company_members',
    label: 'Company members only',
    description: 'Only allowed contacts who are members of a company with company access turned on can sign in.',
  },
  {
    value: 'any_verified_email',
    label: 'Any verified email',
    description: 'Anyone who confirms their email address can sign in, unless blocked.',
  },
];

const allowedContactsFilter = serializeQueryFilterGroup({
  logic: 'and',
  rules: [{ field: 'portal_access', operator: 'is', value: 'allowed' }],
});

export function CustomerPortalSettings({ workspaceId, workspaceSlug, editable }: {
  workspaceId: string;
  workspaceSlug: string;
  editable: boolean;
}) {
  const query = useChatSettings(workspaceId);
  if (!query.data) {
    if (query.isError) {
      return (
        <div role="alert" className="space-y-3 text-sm">
          <p>Could not load customer portal settings.</p>
          <Button variant="outline" onClick={() => void query.refetch()}>Retry</Button>
        </div>
      );
    }
    return <Skeleton className="h-64 w-full max-w-3xl" />;
  }

  const settings = query.data.settings;
  const initialDraft: PortalSettingsDraft = {
    portal_enabled: settings.portal_enabled ?? false,
    portal_intake_enabled: settings.portal_intake_enabled ?? false,
    portal_anonymous_intake_enabled: settings.portal_anonymous_intake_enabled ?? false,
    portal_show_reply_by: settings.portal_show_reply_by ?? false,
    portal_cc_mode: settings.portal_cc_mode ?? '',
    portal_access_mode: settings.portal_access_mode === 'any_verified_email' || settings.portal_access_mode === 'company_members' ? settings.portal_access_mode : 'approved_contacts',
    // The retired customer-reply mode became private suggestions on the server.
    portal_ai_mode: settings.portal_ai_mode === 'off' || !settings.portal_ai_mode ? 'off' : 'internal_note',
    portal_ai_agent_id: settings.portal_ai_agent_id ?? '',
    widget_help_space_ids: settings.widget_help_space_ids ?? [],
  };
  return <CustomerPortalSettingsEditor key={workspaceId} workspaceId={workspaceId} workspaceSlug={workspaceSlug} editable={editable} initialDraft={initialDraft} sharedAgentId={settings.ai_agent_id} />;
}

function CustomerPortalSettingsEditor({ workspaceId, workspaceSlug, editable, initialDraft, sharedAgentId }: {
  workspaceId: string;
  workspaceSlug: string;
  editable: boolean;
  initialDraft: PortalSettingsDraft;
  sharedAgentId: string | null;
}) {
  const update = useUpdateCustomerPortalSettings(workspaceId);
  const summary = useCustomerPortalAccessSummary(workspaceId, editable);
  const { data: supportAgents = [] } = useSupportAgents(workspaceId);
  const { data: docsSpaces = [], isLoading: docsSpacesLoading } = useDocsSpaces(workspaceId);
  const [draft, setDraft] = useState<PortalSettingsDraft>(initialDraft);
	const effectiveAgentId = draft.portal_ai_agent_id || sharedAgentId;

  const autosave = useSettingsAutosave({
    scopeKey: workspaceId,
    enabled: editable,
    value: draft,
    savedValue: initialDraft,
    save: (value) => update.mutateAsync(value),
  });

  // The server knows where the portal is served (the help center, or the app).
  const portalURL = summary.data?.public_url || `${window.location.origin}/portal/${encodeURIComponent(workspaceSlug)}`;
  // Intake without sign-in is only offered when agents can reply by email.
  const deliveryUnavailable = summary.data?.anonymous_intake_delivery_available === false;

  return (
    <div className="space-y-3">
      {editable ? (
        <SettingsSaveBar>
          <SettingsAutosaveGuard isDirty={autosave.isDirty} error={autosave.error} onRetry={autosave.retry} />
          <span className="text-xs text-muted-foreground">Changes save automatically</span>
          <SettingsSaveStatus status={autosave.status} error={autosave.error} onRetry={autosave.retry} />
        </SettingsSaveBar>
      ) : (
        <p className="text-sm text-muted-foreground">A workspace support administrator can change these settings.</p>
      )}

      <SettingsGroup title="Portal address" bodyClassName="py-4">
        <div className="flex flex-wrap items-center gap-x-5 gap-y-3">
          <span className="min-w-0 break-all text-sm text-foreground">{portalURL}</span>
          <a href={portalURL} target="_blank" rel="noopener noreferrer" className="inline-flex shrink-0 items-center gap-1.5 text-sm font-medium text-primary underline-offset-4 hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring">
            Open portal <ExternalLink className="size-3.5" aria-hidden="true" />
          </a>
        </div>
        <p className="mt-3 text-sm text-muted-foreground">Share this address with customers after enabling portal access.</p>
      </SettingsGroup>

      <SettingsSection title="Who can sign in" defaultOpen summary={accessModes.find(mode => mode.value === draft.portal_access_mode)?.label}>
        <fieldset className="divide-y divide-quiet-divider-light" disabled={!editable}>
          <legend className="sr-only">Portal access mode</legend>
          {accessModes.map((mode) => (
            <label key={mode.value} htmlFor={`portal-access-${mode.value}`} className="flex cursor-pointer items-start gap-3 py-4">
              <input
                id={`portal-access-${mode.value}`}
                type="radio"
                name="portal-access-mode"
                value={mode.value}
                checked={draft.portal_access_mode === mode.value}
                onChange={() => setDraft((current) => ({ ...current, portal_access_mode: mode.value }))}
                className="mt-1 size-4 accent-primary"
              />
              <span className="min-w-0">
                <span className="block text-sm font-medium">{mode.label}</span>
                <span className="mt-1 block text-xs text-quiet-text-secondary">{mode.description}</span>
              </span>
            </label>
          ))}
        </fieldset>
        <p className="mt-3 text-sm text-muted-foreground">Blocked contacts can never sign in. Submitting a request never grants portal access.</p>
        {editable && <PortalAccessOverview workspaceSlug={workspaceSlug} summary={summary.data} loading={summary.isLoading} failed={summary.isError} />}
      </SettingsSection>

      <SettingsSection title="Access and requests" defaultOpen
        summary={draft.portal_enabled ? draft.portal_intake_enabled ? 'Portal and new requests enabled' : 'Portal enabled · New requests off' : 'Portal off'}
        description="Choose whether the portal is on and how customers submit support requests."
        bodyClassName="py-1">
        <div className="divide-y divide-quiet-divider-light">
          <SettingsSwitch label="Enable customer portal"
            description="Let customers sign in and view their requests."
            id="portal-enabled" checked={draft.portal_enabled} disabled={!editable} onCheckedChange={(value) => setDraft((current) => ({ ...current, portal_enabled: value }))} />
          <SettingsSwitch label="Enable new requests"
            description="Let signed-in customers create support requests."
            id="portal-intake-enabled" checked={draft.portal_intake_enabled} disabled={!editable} onCheckedChange={(value) => setDraft((current) => ({ ...current, portal_intake_enabled: value }))} />
          <SettingsSwitch label="Allow requests without sign-in"
            description="Let visitors submit a request with their email address. Only customers who can sign in may view it in the portal. Others get replies by email."
            id="portal-anonymous-intake"
            checked={draft.portal_anonymous_intake_enabled}
            disabled={!editable || (deliveryUnavailable && !draft.portal_anonymous_intake_enabled)}
            onCheckedChange={(value) => setDraft((current) => ({ ...current, portal_anonymous_intake_enabled: value }))} />
          <SettingsSwitch label="Show when to expect a reply"
            description="While an SLA response target is running, show its due time on the request. Overdue targets and policy details stay internal."
            id="portal-show-reply-by" checked={draft.portal_show_reply_by} disabled={!editable} onCheckedChange={(value) => setDraft((current) => ({ ...current, portal_show_reply_by: value }))} />
          <SettingsRow label="Copying people" htmlFor="portal-cc-mode"
            description="Let requesters copy people on a request. Copied people get your replies by email, and those who can sign in see the request under Copied to me.">
            <Select value={draft.portal_cc_mode || 'off'} onValueChange={(value) => setDraft((current) => ({ ...current, portal_cc_mode: value === 'off' ? '' : value as PortalSettingsDraft['portal_cc_mode'] }))}>
              <SelectTrigger id="portal-cc-mode" aria-label="Who requesters can copy" variant="underline" disabled={!editable}><SelectValue /></SelectTrigger>
              <SelectContent>
                <SelectItem value="off">Off</SelectItem>
                <SelectItem value="colleagues">Company colleagues only</SelectItem>
                <SelectItem value="any">Any email address</SelectItem>
              </SelectContent>
            </Select>
          </SettingsRow>
        </div>
        {deliveryUnavailable && (
          <p role="note" className="mt-3 text-sm text-muted-foreground">
            Requests without sign-in need outbound email: an application email sender for confirmations, plus Redis and the Postmark reply server so agents can reply. Configure both to turn this on.
          </p>
        )}
        {draft.portal_anonymous_intake_enabled && !draft.portal_intake_enabled && (
          <p className="mt-3 text-sm text-muted-foreground">Requests without sign-in become available when new requests are enabled.</p>
        )}
      </SettingsSection>

      <SettingsSection title="Help articles"
        summary={draft.widget_help_space_ids.length ? `${draft.widget_help_space_ids.length} help ${draft.widget_help_space_ids.length === 1 ? 'space' : 'spaces'} selected` : 'Article suggestions off'}
        description="While a customer writes a new request, the portal suggests articles from these spaces." bodyClassName="pt-4">
        <HelpSpacesPicker
          spaces={docsSpaces}
          loading={docsSpacesLoading}
          selectedIds={draft.widget_help_space_ids}
          disabled={!editable}
          onToggle={(spaceId, enabled) => setDraft((current) => ({ ...current, widget_help_space_ids: toggleHelpSpaceId(current.widget_help_space_ids, spaceId, enabled) }))}
        />
        {!docsSpacesLoading && draft.widget_help_space_ids.length === 0 && (
          <p className="mt-3 text-sm text-muted-foreground">No help spaces selected — article suggestions are off.</p>
        )}
        <div className="mt-5">
          <HelpAssistantSetting workspaceId={workspaceId} editable={editable} />
        </div>
      </SettingsSection>

      <SettingsSection title="AI suggestions" summary={draft.portal_ai_mode === 'off' ? 'Off' : 'Private suggestions'}>
        <p className="mt-3 text-sm text-quiet-text-secondary">Your team answers portal requests. A support agent can draft a private suggestion for the teammate. Chat and email AI settings are separate.</p>
        <div className="mt-2 divide-y divide-quiet-divider-light">
          <SettingsRow htmlFor="portal-ai-mode" label="Response mode">
            <Select value={draft.portal_ai_mode} onValueChange={(value) => setDraft((current) => ({ ...current, portal_ai_mode: value as PortalSettingsDraft['portal_ai_mode'] }))}>
              <SelectTrigger variant="underline" id="portal-ai-mode" aria-label="Portal AI response mode" disabled={!editable}><SelectValue /></SelectTrigger>
              <SelectContent>
                <SelectItem value="off">Off</SelectItem>
                <SelectItem value="internal_note" disabled={!effectiveAgentId}>Private suggestions</SelectItem>
              </SelectContent>
            </Select>
            <p className="text-xs text-muted-foreground">Suggestions are drafted for unassigned requests and stay in the team inbox. Customers never see them.</p>
          </SettingsRow>
          <SettingsRow htmlFor="portal-ai-agent" label="Support agent">
            <Select value={draft.portal_ai_agent_id || 'shared'} onValueChange={(value) => setDraft((current) => ({ ...current, portal_ai_agent_id: value === 'shared' ? '' : value }))}>
              <SelectTrigger variant="underline" id="portal-ai-agent" aria-label="Portal support agent" disabled={!editable}><SelectValue placeholder="Select a support agent" /></SelectTrigger>
              <SelectContent>
                <SelectItem value="shared" disabled={!sharedAgentId}>Use chat support agent{sharedAgentId ? ` (${supportAgents.find((agent) => agent.id === sharedAgentId)?.name ?? 'selected agent'})` : ''}</SelectItem>
                {supportAgents.map((agent) => <SelectItem key={agent.id} value={agent.id}>{agent.name}</SelectItem>)}
              </SelectContent>
            </Select>
            {!effectiveAgentId && <p className="text-xs text-muted-foreground">Select a support agent before enabling AI suggestions.</p>}
          </SettingsRow>
        </div>
      </SettingsSection>
    </div>
  );
}

function PortalAccessOverview({ workspaceSlug, summary, loading, failed }: {
  workspaceSlug: string;
  summary?: CustomerPortalAccessSummary;
  loading: boolean;
  failed: boolean;
}) {
  if (loading) return <Skeleton className="mt-5 h-16 w-full" />;
  if (failed || !summary) {
    return <p role="alert" className="mt-5 text-sm text-muted-foreground">Portal access counts could not be loaded.</p>;
  }
  return (
    <div className="mt-5 space-y-4" aria-label="Portal access overview">
      <div className="flex flex-wrap items-baseline justify-between gap-3">
        <p className="text-sm">
          <span className="font-medium">{summary.allowed_contacts}</span>{' '}
          {summary.allowed_contacts === 1 ? 'contact is' : 'contacts are'} allowed to sign in.
        </p>
        <Link
          to="/w/$slug/crm/contacts"
          params={{ slug: workspaceSlug }}
          search={{ filters: allowedContactsFilter }}
          className="text-sm font-medium text-primary underline-offset-4 hover:underline"
        >
          View allowed contacts
        </Link>
      </div>
      {summary.conflicts > 0 && (
        <div role="status" className="border-l-2 border-destructive/60 pl-3">
          <p className="text-sm font-medium">
            {summary.conflicts} {summary.conflicts === 1 ? 'email needs' : 'emails need'} attention
          </p>
          <p className="mt-1 text-sm text-muted-foreground">
            These emails have more than one allowed contact, or an allowed and a blocked contact, so nobody can sign in with them. Leave exactly one contact allowed, or decide whether the address should be blocked.
          </p>
          <ul className="mt-2 space-y-1">
            {summary.conflict_emails.map((email) => (
              <li key={email}>
                <Link
                  to="/w/$slug/crm/contacts"
                  params={{ slug: workspaceSlug }}
                  search={{ search: email }}
                  className="break-all text-sm text-primary underline-offset-4 hover:underline"
                >
                  {email}
                </Link>
              </li>
            ))}
          </ul>
          {summary.conflicts > summary.conflict_emails.length && (
            <p className="mt-1 text-xs text-muted-foreground">Showing the first {summary.conflict_emails.length}.</p>
          )}
        </div>
      )}
    </div>
  );
}
