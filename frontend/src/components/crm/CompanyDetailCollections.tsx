import { useDeferredValue, useMemo, useState } from 'react';
import { format } from 'date-fns';
import { Link, useLocation, useNavigate } from '@tanstack/react-router';
import { toast } from 'sonner';

import {
  ArrowUpRight01Icon,
  Calendar03Icon,
  DollarCircleIcon,
  Link01Icon,
  Loading01Icon,
  Message01Icon,
  PlusSignIcon,
  UserGroupIcon,
} from '@/lib/icons';
import { QuietRelationshipDialogContent, QuietRelationshipResults, QuietSearchInput, quietRelationshipResultRowClassName } from '@/components/design-system/quiet';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Dialog, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { UserAvatar } from '@/components/pm/UserAvatar';
import { TableMonogram, TablePill } from '@/components/ui/data-table-primitives';
import { TABLE_NAME_TEXT } from '@/lib/tableStyles';
import { getOptionalSectionActionClass } from '@/components/pm/optionalSectionActionPill';
import { CreateContactDialog } from '@/components/crm/CreateContactDialog';
import { CreateDealDialog } from '@/components/crm/CreateDealDialog';
import { CreateMeetingDialog } from '@/components/crm/CreateMeetingDialog';
import { ConfirmDialog } from '@/components/pm/ConfirmDialog';
import { MeetingPlatformLabel } from '@/components/crm/MeetingPlatform';
import { MeetingStatusText } from '@/components/crm/MeetingStatusText';
import { useCompanyContacts, useCompanyDeals, useCompanySupportConversations, useContactSupportConversations, useDeals } from '@/hooks/queries';
import { useCRMMeetings } from '@/hooks/queries/useCRMMeetings';
import { useAssignableWorkspaceMembers } from '@/hooks/useAssignableWorkspaceMembers';
import { associationsService } from '@/lib/services/associationsService';
import { crmDealService, crmSearchService } from '@/lib/services/crmService';
import { formatMeetingDate } from '@/lib/meetingPresentation';
import { supportService } from '@/lib/services/supportService';
import { cn } from '@/lib/utils';
import type { CRMContact, CRMDeal, CRMObjectType, CRMSearchResult } from '@/lib/crmTypes';
import type { SupportConversation } from '@/lib/pmTypes';
import { openDealRoute } from '@/components/crm/deal-detail/dealRouteNavigation';

function CollectionHeader({
  title,
  search,
  onSearchChange,
  actions,
  children,
}: {
  title: string;
  search: string;
  onSearchChange: (value: string) => void;
  actions?: React.ReactNode;
  children?: React.ReactNode;
}) {
  return (
    <div className="flex min-h-12 flex-wrap items-center gap-2 border-b border-border/60 px-4 py-2 sm:px-6 lg:px-8">
      <h2 className="mr-2 text-sm font-semibold">{title}</h2>
      <QuietSearchInput
        containerClassName="min-w-44 flex-1 sm:max-w-64"
        value={search}
        onChange={(event) => onSearchChange(event.target.value)}
        placeholder={`Search ${title.toLowerCase()}`}
      />
      {children}
      <div className="ml-auto flex items-center gap-[18px]">{actions}</div>
    </div>
  );
}

function CollectionState({
  icon: Icon,
  title,
  detail,
  loading,
}: {
  icon: React.ElementType;
  title: string;
  detail: string;
  loading?: boolean;
}) {
  return (
    <div className="flex min-h-64 flex-col items-center justify-center px-6 text-center">
      {loading ? (
        <Loading01Icon className="h-5 w-5 animate-spin text-muted-foreground" />
      ) : (
        <Icon className="h-5 w-5 text-muted-foreground/50" />
      )}
      <p className="mt-3 text-sm font-medium">{loading ? 'Loading…' : title}</p>
      {!loading && <p className="mt-1 max-w-sm text-xs leading-5 text-muted-foreground">{detail}</p>}
    </div>
  );
}

function EntityLinkDialog({
  open,
  onOpenChange,
  workspaceId,
  targetType,
  targetId,
  type,
  onLinked,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  workspaceId: string;
  targetType: Extract<CRMObjectType, 'company' | 'contact'>;
  targetId: string;
  type: Extract<CRMObjectType, 'contact' | 'deal' | 'support_conversation'>;
  onLinked: () => void;
}) {
  const [query, setQuery] = useState('');
  const [loading, setLoading] = useState(false);
  const [crmResults, setCRMResults] = useState<CRMSearchResult[]>([]);
  const [supportResults, setSupportResults] = useState<SupportConversation[]>([]);
	const [pendingDealCustomerId, setPendingDealCustomerId] = useState<string | null>(null);

  const runSearch = async (value: string) => {
    setQuery(value);
    if (value.trim().length < 2 && type !== 'support_conversation') {
      setCRMResults([]);
      return;
    }
    setLoading(true);
    try {
      if (type === 'support_conversation') {
        const response = await supportService.listConversations(workspaceId, {
          search: value.trim() || undefined,
          per_page: 25,
        });
        setSupportResults(response.data?.data ?? []);
      } else {
        const response = await crmSearchService.search(workspaceId, value.trim());
        setCRMResults((response.data ?? []).filter((item) => item.type === type));
      }
    } finally {
      setLoading(false);
    }
  };

  const link = async (id: string) => {
	try {
		if (type === 'deal' && targetType === 'company') {
			const response = await crmDealService.setCustomer(workspaceId, id, { workspace_id: workspaceId, company_id: targetId });
			if (response.error) throw new Error(response.error);
		} else if (type === 'support_conversation' && targetType === 'contact') {
        const response = await supportService.updateConversationCRMContact(workspaceId, id, {
          crm_contact_id: targetId,
        });
        if (response.error) throw new Error(response.error);
      } else {
      const response = await associationsService.createAssociation({
        workspace_id: workspaceId,
        from_object_type: type,
        from_object_id: id,
          to_object_type: targetType,
          to_object_id: targetId,
      });
      if (response.error) throw new Error(response.error);
      }
		toast.success(type === 'deal' && targetType === 'company' ? 'Deal customer updated' : `Linked to ${targetType}`);
      onOpenChange(false);
      setQuery('');
      onLinked();
    } catch (error) {
      toast.error(error instanceof Error ? error.message : 'Could not link record');
    }
  };

  const results =
    type === 'support_conversation'
      ? supportResults.map((item) => ({
          id: item.id,
          name: item.subject,
          detail: `C-${item.display_id} · ${item.status.replaceAll('_', ' ')}`,
        }))
      : crmResults.map((item) => ({
          id: item.id,
          name: item.name,
          detail: item.detail,
        }));

	const requestLink = (id: string) => {
		if (type === 'deal' && targetType === 'company') {
			setPendingDealCustomerId(id);
			return;
		}
		void link(id);
	};

  return (<>
    <Dialog open={open} onOpenChange={onOpenChange}>
      <QuietRelationshipDialogContent>
        <DialogHeader>
			<DialogTitle>{type === 'deal' && targetType === 'company' ? 'Choose an existing deal' : `Link existing ${type === 'support_conversation' ? 'conversation' : type}`}</DialogTitle>
        </DialogHeader>
        <QuietSearchInput
          autoFocus
          value={query}
          onChange={(event) => void runSearch(event.target.value)}
          placeholder="Search existing records"
        />
        <QuietRelationshipResults className="max-h-72 overflow-y-auto border-t border-border/60">
          {loading ? (
            <CollectionState icon={Loading01Icon} title="" detail="" loading />
          ) : results.length ? (
            results.map((item) => (
              <button
                key={item.id}
                type="button"
				onClick={() => requestLink(item.id)}
				className={cn(quietRelationshipResultRowClassName, 'flex w-full items-center justify-between gap-3 border-b border-border/50 px-2 py-3 text-left hover:bg-muted/30')}
              >
                <span className="min-w-0 flex-1">
                  <span className="block truncate text-sm font-medium">{item.name}</span>
                  <span className="block truncate text-xs text-muted-foreground">{item.detail}</span>
                </span>
                <Link01Icon className="h-3.5 w-3.5 shrink-0 text-muted-foreground" />
              </button>
            ))
          ) : (
            <p className="px-2 py-8 text-center text-xs text-muted-foreground">Enter a search to find records.</p>
          )}
        </QuietRelationshipResults>
      </QuietRelationshipDialogContent>
    </Dialog>
		<ConfirmDialog
			open={!!pendingDealCustomerId}
			onOpenChange={(nextOpen) => { if (!nextOpen) setPendingDealCustomerId(null); }}
			title="Change deal customer"
			description="This company will become the deal customer. The existing customer relationship will be replaced, while linked people remain participants."
			confirmLabel="Change customer"
			onConfirm={async () => {
				if (!pendingDealCustomerId) return;
				const dealId = pendingDealCustomerId;
				setPendingDealCustomerId(null);
				await link(dealId);
			}}
		/>
	</>);
}

export function CompanyContactsView({
  workspaceId,
  workspaceSlug,
  companyId,
}: {
  workspaceId: string;
  workspaceSlug: string;
  companyId: string;
}) {
  const navigate = useNavigate();
  const [search, setSearch] = useState('');
  const deferredSearch = useDeferredValue(search.trim());
  const [createOpen, setCreateOpen] = useState(false);
  const [linkOpen, setLinkOpen] = useState(false);
  const query = useCompanyContacts(workspaceId, companyId, {
    search: deferredSearch || undefined,
    per_page: 50,
  });
  const contacts = query.data?.data ?? [];
  const linkCreatedContact = async (contact: CRMContact) => {
    const response = await associationsService.createAssociation({
      workspace_id: workspaceId,
      from_object_type: 'contact',
      from_object_id: contact.id,
      to_object_type: 'company',
      to_object_id: companyId,
    });
    if (response.error) throw new Error(response.error);
    await query.refetch();
  };
  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <CollectionHeader
        title="Contacts"
        search={search}
        onSearchChange={setSearch}
        actions={
          <>
            <button
              type="button"
              className={getOptionalSectionActionClass(linkOpen ? 'open' : 'available', 'borderless')}
              onClick={() => setLinkOpen(true)}
            >
              <Link01Icon className="h-[15px] w-[15px]" />
			  Link existing
            </button>
            <button
              type="button"
              className={getOptionalSectionActionClass(createOpen ? 'open' : 'available', 'borderless')}
              onClick={() => setCreateOpen(true)}
            >
              <PlusSignIcon className="h-[15px] w-[15px]" />
              Contact
            </button>
          </>
        }
      />
      <div className="min-h-0 flex-1 overflow-y-auto">
        {query.isLoading ? (
          <CollectionState icon={UserGroupIcon} title="" detail="" loading />
        ) : contacts.length ? (
          <div className="min-w-[640px]">
            <div className="sticky top-0 z-10 grid h-9 grid-cols-[minmax(0,1fr)_210px_165px_120px_96px] items-stretch border-b border-[var(--table-border-header)] bg-[var(--table-header-bg)] text-table font-medium text-muted-foreground">
              <span className="flex items-center border-r border-[var(--table-border-subtle)] px-4 sm:px-6 lg:px-8">Person</span>
              <span className="flex items-center border-r border-[var(--table-border-subtle)] px-2.5">Email</span>
              <span className="flex items-center border-r border-[var(--table-border-subtle)] px-2.5">Job title</span>
              <span className="flex items-center border-r border-[var(--table-border-subtle)] px-2.5">Stage</span>
              <span className="flex items-center px-2.5">ID</span>
            </div>
            {contacts.map((contact) => {
              const name = `${contact.first_name} ${contact.last_name ?? ''}`.trim();
              return (
                <button
                  key={contact.id}
                  type="button"
                  onClick={() =>
                    navigate({
                      to: '/w/$slug/crm/contacts/$contactId',
                      params: { slug: workspaceSlug, contactId: contact.id },
                    })
                  }
                  className="grid h-9 w-full cursor-pointer grid-cols-[minmax(0,1fr)_210px_165px_120px_96px] items-stretch border-b border-[var(--table-border-subtle)] text-left text-table transition-colors hover:bg-[var(--table-row-hover)]"
                >
                  <span className="flex min-w-0 items-center gap-2 border-r border-[var(--table-border-subtle)] px-4 sm:px-6 lg:px-8">
                    <UserAvatar name={name || contact.email || '?'} email={contact.email} avatarUrl={contact.avatar_url} className="size-5 shrink-0" fallbackClassName="text-[10px]" />
                    <span className={`min-w-0 truncate ${TABLE_NAME_TEXT}`}>{name || contact.email}</span>
                  </span>
                  <span className="flex min-w-0 items-center border-r border-[var(--table-border-subtle)] px-2.5">
                    {contact.email ? <TablePill>{contact.email}</TablePill> : null}
                  </span>
                  <span className="flex min-w-0 items-center border-r border-[var(--table-border-subtle)] px-2.5 text-foreground/80">
                    <span className="truncate">{contact.job_title ?? ''}</span>
                  </span>
                  <span className="flex min-w-0 items-center border-r border-[var(--table-border-subtle)] px-2.5 capitalize text-muted-foreground">
                    <span className="truncate">{contact.lifecycle_stage.replaceAll('_', ' ')}</span>
                  </span>
                  <span className="flex min-w-0 items-center px-2.5 font-mono text-xs text-muted-foreground">
                    <span className="truncate">{contact.display_id}</span>
                  </span>
                </button>
              );
            })}
          </div>
        ) : (
          <CollectionState
            icon={UserGroupIcon}
            title="No company contacts"
            detail="Create a contact or link an existing CRM contact to this company."
          />
        )}
      </div>
      <CreateContactDialog open={createOpen} onOpenChange={setCreateOpen} onCreated={linkCreatedContact} />
      <EntityLinkDialog
        open={linkOpen}
        onOpenChange={setLinkOpen}
        workspaceId={workspaceId}
        targetType="company"
        targetId={companyId}
        type="contact"
        onLinked={() => void query.refetch()}
      />
    </div>
  );
}

export function CompanyDealsView({
  workspaceId,
  workspaceSlug,
  companyId,
  companyName,
}: {
  workspaceId: string;
  workspaceSlug: string;
  companyId: string;
  companyName: string;
}) {
  const navigate = useNavigate();
  const location = useLocation();
  const [search, setSearch] = useState('');
  const deferredSearch = useDeferredValue(search.trim());
  const [createOpen, setCreateOpen] = useState(false);
  const [linkOpen, setLinkOpen] = useState(false);
  const query = useCompanyDeals(workspaceId, companyId, {
    search: deferredSearch || undefined,
    per_page: 50,
  });
  const { members } = useAssignableWorkspaceMembers(workspaceId);
  const owners = useMemo(
    () => new Map(members.map((member) => [member.id, member.display_name || member.email])),
    [members],
  );
  const deals = query.data?.data ?? [];
  const openDeal = (deal: CRMDeal) => openDealRoute(navigate as never, location, workspaceSlug, deal.id);
  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <CollectionHeader
        title="Deals"
        search={search}
        onSearchChange={setSearch}
        actions={
          <>
            <button
              type="button"
              className={getOptionalSectionActionClass(linkOpen ? 'open' : 'available', 'borderless')}
              onClick={() => setLinkOpen(true)}
            >
			  <Link01Icon className="h-[15px] w-[15px]" />
			  Assign existing
            </button>
            <button
              type="button"
              className={getOptionalSectionActionClass(createOpen ? 'open' : 'available', 'borderless')}
              onClick={() => setCreateOpen(true)}
            >
              <PlusSignIcon className="h-[15px] w-[15px]" />
              Deal
            </button>
          </>
        }
      />
      <div className="min-h-0 flex-1 overflow-auto">
        {query.isLoading ? (
          <CollectionState icon={DollarCircleIcon} title="" detail="" loading />
        ) : deals.length ? (
          <div className="min-w-[760px]">
            <div className="sticky top-0 z-10 grid h-9 grid-cols-[minmax(220px,1fr)_180px_130px_160px_140px] items-stretch border-b border-[var(--table-border-header)] bg-[var(--table-header-bg)] text-table font-medium text-muted-foreground">
              <span className="flex items-center border-r border-[var(--table-border-subtle)] px-4 sm:px-6 lg:px-8">Deal</span>
              <span className="flex items-center border-r border-[var(--table-border-subtle)] px-2.5">Stage</span>
              <span className="flex items-center border-r border-[var(--table-border-subtle)] px-2.5">Amount</span>
              <span className="flex items-center border-r border-[var(--table-border-subtle)] px-2.5">Owner</span>
              <span className="flex items-center px-2.5">Close date</span>
            </div>
            {deals.map((deal) => (
              <button
                key={deal.id}
                type="button"
                onClick={() => openDeal(deal)}
                className="grid h-9 w-full cursor-pointer grid-cols-[minmax(220px,1fr)_180px_130px_160px_140px] items-stretch border-b border-[var(--table-border-subtle)] text-left text-table tabular-nums transition-colors hover:bg-[var(--table-row-hover)]"
              >
                <span className="flex min-w-0 items-center gap-2 border-r border-[var(--table-border-subtle)] px-4 sm:px-6 lg:px-8">
                  <TableMonogram name={deal.name} shape="square" />
                  <span className={`min-w-0 truncate ${TABLE_NAME_TEXT}`}>{deal.name}</span>
                </span>
                <span className="flex min-w-0 items-center border-r border-[var(--table-border-subtle)] px-2.5 text-foreground/85">
                  {deal.stage?.name ? <TablePill>{deal.stage.name}</TablePill> : null}
                </span>
                <span className="flex min-w-0 items-center border-r border-[var(--table-border-subtle)] px-2.5 text-foreground/85">
                  {deal.amount != null
                    ? new Intl.NumberFormat(undefined, {
                        style: 'currency',
                        currency: deal.currency || 'USD',
                        maximumFractionDigits: 0,
                      }).format(deal.amount)
                    : ''}
                </span>
                <span className="flex min-w-0 items-center border-r border-[var(--table-border-subtle)] px-2.5 text-muted-foreground">
                  <span className="truncate">{deal.owner_member_id ? (owners.get(deal.owner_member_id) ?? 'Unknown') : ''}</span>
                </span>
                <span className="flex min-w-0 items-center px-2.5 text-muted-foreground">
                  {deal.close_date ? format(new Date(deal.close_date), 'MMM d, yyyy') : ''}
                </span>
              </button>
            ))}
          </div>
        ) : (
          <CollectionState
            icon={DollarCircleIcon}
            title="No company deals"
            detail="Create a deal or link an existing opportunity to this company."
          />
        )}
      </div>
      <CreateDealDialog
        open={createOpen}
        onOpenChange={setCreateOpen}
        companyContext={{ id: companyId, name: companyName }}
        onDealCreated={() => void query.refetch()}
      />
      <EntityLinkDialog
        open={linkOpen}
        onOpenChange={setLinkOpen}
        workspaceId={workspaceId}
        targetType="company"
        targetId={companyId}
        type="deal"
        onLinked={() => void query.refetch()}
      />
    </div>
  );
}

export function CompanyMeetingsView({
  workspaceId,
  workspaceSlug,
  companyId,
}: {
  workspaceId: string;
  workspaceSlug: string;
  companyId: string;
}) {
  const navigate = useNavigate();
  const [search, setSearch] = useState('');
  const [createOpen, setCreateOpen] = useState(false);
  const deferredSearch = useDeferredValue(search.trim());
  const query = useCRMMeetings(workspaceId, {
    company_rollup_id: companyId,
    search: deferredSearch || undefined,
    per_page: 50,
  });
  const meetings = query.data?.data ?? [];
  return (
    <div className="flex min-h-0 flex-1 flex-col bg-transparent">
      <CollectionHeader
        title="Meetings"
        search={search}
        onSearchChange={setSearch}
        actions={
          <button
            type="button"
            className={getOptionalSectionActionClass(createOpen ? 'open' : 'available', 'borderless')}
            onClick={() => setCreateOpen(true)}
          >
            <PlusSignIcon className="h-[15px] w-[15px]" />
            Meeting
          </button>
        }
      />
      <div className="min-h-0 flex-1 overflow-y-auto">
        {query.isLoading ? (
          <CollectionState icon={Calendar03Icon} title="" detail="" loading />
        ) : meetings.length ? (
          meetings.map((meeting) => {
            const date = meeting.scheduled_start_at ?? meeting.actual_start_at ?? meeting.created_at;
            return (
              <button
                key={meeting.id}
                type="button"
                onClick={() =>
                  navigate({
                    to: '/w/$slug/crm/meetings/$meetingId',
                    params: { slug: workspaceSlug, meetingId: meeting.id },
                  })
                }
                className="grid w-full grid-cols-[minmax(0,1fr)_150px_180px_120px] items-center gap-4 border-b border-border/50 px-4 py-3 text-left hover:bg-muted/25 sm:px-6 lg:px-8"
              >
                <span className="min-w-0">
                  <span className="block truncate text-sm font-medium">{meeting.title}</span>
                  <span className="block truncate text-xs text-muted-foreground">
                    {meeting.participants?.length
                      ? `${meeting.participants.length} participants`
                      : 'Participants pending'}
                  </span>
                </span>
                <MeetingPlatformLabel platform={meeting.platform} compact presentation="quiet" />
                <span className="text-xs text-muted-foreground">{formatMeetingDate(date, 'MMM d, yyyy · p')}</span>
                <MeetingStatusText status={meeting.status} className="justify-self-end" />
              </button>
            );
          })
        ) : (
          <CollectionState
            icon={Calendar03Icon}
            title="No company meetings"
            detail="Add a meeting and keep its notes, transcript, and follow-up connected to this company."
          />
        )}
      </div>
      <CreateMeetingDialog
        open={createOpen}
        onOpenChange={setCreateOpen}
        workspaceId={workspaceId}
        workspaceSlug={workspaceSlug}
        associationContext={{ type: 'company', id: companyId }}
      />
    </div>
  );
}

export function CompanySupportView({
  workspaceId,
  workspaceSlug,
  companyId,
}: {
  workspaceId: string;
  workspaceSlug: string;
  companyId: string;
}) {
  const navigate = useNavigate();
  const [search, setSearch] = useState('');
  const [status, setStatus] = useState('all');
  const [linkOpen, setLinkOpen] = useState(false);
  const deferredSearch = useDeferredValue(search.trim());
  const query = useCompanySupportConversations(workspaceId, companyId, {
    search: deferredSearch || undefined,
    status: status === 'all' ? undefined : status,
    per_page: 50,
  });
  const conversations = query.data?.data ?? [];
  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <CollectionHeader
        title="Support"
        search={search}
        onSearchChange={setSearch}
        actions={
          <button
            type="button"
            className={getOptionalSectionActionClass(linkOpen ? 'open' : 'available', 'borderless')}
            onClick={() => setLinkOpen(true)}
          >
            <Link01Icon className="h-[15px] w-[15px]" />
            Link conversation
          </button>
        }
      >
        <Select value={status} onValueChange={setStatus}>
          <SelectTrigger className="h-7 w-36 text-xs">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">All statuses</SelectItem>
            <SelectItem value="open">Open</SelectItem>
            <SelectItem value="waiting_on_customer">Waiting on customer</SelectItem>
            <SelectItem value="waiting_on_team">Waiting on team</SelectItem>
            <SelectItem value="resolved">Resolved</SelectItem>
            <SelectItem value="spam">Spam</SelectItem>
          </SelectContent>
        </Select>
      </CollectionHeader>
      <div className="min-h-0 flex-1 overflow-y-auto">
        {query.isLoading ? (
          <CollectionState icon={Message01Icon} title="" detail="" loading />
        ) : conversations.length ? (
          conversations.map((conversation) => (
            <button
              key={conversation.id}
              type="button"
              onClick={() =>
                navigate({
                  to: '/w/$slug/support/$conversationId',
                  params: {
                    slug: workspaceSlug,
                    conversationId: conversation.id,
                  },
                })
              }
              className="grid w-full grid-cols-[minmax(0,1fr)_150px_160px_130px] items-center gap-4 border-b border-border/50 px-4 py-3 text-left hover:bg-muted/25 sm:px-6 lg:px-8"
            >
              <span className="min-w-0">
                <span className="block truncate text-sm font-medium">{conversation.subject}</span>
                <span className="block truncate text-xs text-muted-foreground">
                  C-{conversation.display_id} ·{' '}
                  {conversation.customer_name || conversation.customer_email || 'Unknown contact'}
                </span>
              </span>
              <span className="text-xs capitalize text-muted-foreground">
                {conversation.status.replaceAll('_', ' ')}
              </span>
              <span className="truncate text-xs text-muted-foreground">{conversation.mailbox_name || 'No inbox'}</span>
              <span className="text-xs text-muted-foreground">
                {format(new Date(conversation.updated_at), 'MMM d, yyyy')}
              </span>
            </button>
          ))
        ) : (
          <CollectionState
            icon={Message01Icon}
            title="No support conversations"
            detail="Link an existing support conversation to see the company’s service history here."
          />
        )}
      </div>
      <EntityLinkDialog
        open={linkOpen}
        onOpenChange={setLinkOpen}
        workspaceId={workspaceId}
        targetType="company"
        targetId={companyId}
        type="support_conversation"
        onLinked={() => void query.refetch()}
      />
    </div>
  );
}

export function ContactDealsView({
  workspaceId,
  workspaceSlug,
  contactId,
  contactName,
  onChanged,
}: {
  workspaceId: string;
  workspaceSlug: string;
  contactId: string;
  contactName: string;
  onChanged?: () => void;
}) {
  const navigate = useNavigate();
  const location = useLocation();
  const [search, setSearch] = useState('');
  const deferredSearch = useDeferredValue(search.trim());
  const [createOpen, setCreateOpen] = useState(false);
  const [linkOpen, setLinkOpen] = useState(false);
  const query = useDeals(workspaceId, {
    contact_id: contactId,
    search: deferredSearch || undefined,
    per_page: 50,
  });
  const { members } = useAssignableWorkspaceMembers(workspaceId);
  const owners = useMemo(
    () => new Map(members.map((member) => [member.id, member.display_name || member.email])),
    [members],
  );
  const deals = query.data?.data ?? [];
  const refresh = () => {
    void query.refetch();
    onChanged?.();
  };

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <CollectionHeader
        title="Deals"
        search={search}
        onSearchChange={setSearch}
        actions={
          <>
            <button
              type="button"
              className={getOptionalSectionActionClass(linkOpen ? 'open' : 'available', 'borderless')}
              onClick={() => setLinkOpen(true)}
            >
              <Link01Icon className="h-[15px] w-[15px]" />
              Link existing
            </button>
            <button
              type="button"
              className={getOptionalSectionActionClass(createOpen ? 'open' : 'available', 'borderless')}
              onClick={() => setCreateOpen(true)}
            >
              <PlusSignIcon className="h-[15px] w-[15px]" />
              Deal
            </button>
          </>
        }
      />
      <div className="min-h-0 flex-1 overflow-auto">
        {query.isLoading ? (
          <CollectionState icon={DollarCircleIcon} title="" detail="" loading />
        ) : deals.length ? (
          <div className="min-w-[760px]">
            <div className="sticky top-0 z-10 grid h-9 grid-cols-[minmax(220px,1fr)_180px_130px_160px_140px] items-stretch border-b border-[var(--table-border-header)] bg-[var(--table-header-bg)] text-table font-medium text-muted-foreground">
              <span className="flex items-center border-r border-[var(--table-border-subtle)] px-4 sm:px-6 lg:px-8">Deal</span>
              <span className="flex items-center border-r border-[var(--table-border-subtle)] px-2.5">Stage</span>
              <span className="flex items-center border-r border-[var(--table-border-subtle)] px-2.5">Amount</span>
              <span className="flex items-center border-r border-[var(--table-border-subtle)] px-2.5">Owner</span>
              <span className="flex items-center px-2.5">Close date</span>
            </div>
            {deals.map((deal) => (
              <button
                key={deal.id}
                type="button"
                onClick={() => openDealRoute(navigate as never, location, workspaceSlug, deal.id)}
                className="grid h-9 w-full cursor-pointer grid-cols-[minmax(220px,1fr)_180px_130px_160px_140px] items-stretch border-b border-[var(--table-border-subtle)] text-left text-table tabular-nums transition-colors hover:bg-[var(--table-row-hover)]"
              >
                <span className="flex min-w-0 items-center gap-2 border-r border-[var(--table-border-subtle)] px-4 sm:px-6 lg:px-8">
                  <TableMonogram name={deal.name} shape="square" />
                  <span className={`min-w-0 truncate ${TABLE_NAME_TEXT}`}>{deal.name}</span>
                </span>
                <span className="flex min-w-0 items-center border-r border-[var(--table-border-subtle)] px-2.5 text-foreground/85">
                  {deal.stage?.name ? <TablePill>{deal.stage.name}</TablePill> : null}
                </span>
                <span className="flex min-w-0 items-center border-r border-[var(--table-border-subtle)] px-2.5 text-foreground/85">
                  {deal.amount != null
                    ? new Intl.NumberFormat(undefined, {
                        style: 'currency',
                        currency: deal.currency || 'USD',
                        maximumFractionDigits: 0,
                      }).format(deal.amount)
                    : ''}
                </span>
                <span className="flex min-w-0 items-center border-r border-[var(--table-border-subtle)] px-2.5 text-muted-foreground">
                  <span className="truncate">{deal.owner_member_id ? (owners.get(deal.owner_member_id) ?? 'Unknown') : ''}</span>
                </span>
                <span className="flex min-w-0 items-center px-2.5 text-muted-foreground">
                  {deal.close_date ? format(new Date(deal.close_date), 'MMM d, yyyy') : ''}
                </span>
              </button>
            ))}
          </div>
        ) : (
          <CollectionState
            icon={DollarCircleIcon}
            title="No contact deals"
            detail="Create a deal or link an existing opportunity to this contact."
          />
        )}
      </div>
      <CreateDealDialog
        open={createOpen}
        onOpenChange={setCreateOpen}
        contactContext={{ id: contactId, name: contactName }}
        onDealCreated={refresh}
      />
      <EntityLinkDialog
        open={linkOpen}
        onOpenChange={setLinkOpen}
        workspaceId={workspaceId}
        targetType="contact"
        targetId={contactId}
        type="deal"
        onLinked={refresh}
      />
    </div>
  );
}

export function ContactMeetingsView({
  workspaceId,
  workspaceSlug,
  contactId,
}: {
  workspaceId: string;
  workspaceSlug: string;
  contactId: string;
}) {
  const navigate = useNavigate();
  const [search, setSearch] = useState('');
  const [createOpen, setCreateOpen] = useState(false);
  const deferredSearch = useDeferredValue(search.trim());
  const query = useCRMMeetings(workspaceId, {
    contact_id: contactId,
    search: deferredSearch || undefined,
    per_page: 50,
  });
  const meetings = query.data?.data ?? [];

  return (
    <div className="flex min-h-0 flex-1 flex-col bg-transparent">
      <CollectionHeader
        title="Meetings"
        search={search}
        onSearchChange={setSearch}
        actions={
          <button
            type="button"
            className={getOptionalSectionActionClass(createOpen ? 'open' : 'available', 'borderless')}
            onClick={() => setCreateOpen(true)}
          >
            <PlusSignIcon className="h-[15px] w-[15px]" />
            Meeting
          </button>
        }
      />
      <div className="min-h-0 flex-1 overflow-y-auto">
        {query.isLoading ? (
          <CollectionState icon={Calendar03Icon} title="" detail="" loading />
        ) : meetings.length ? (
          meetings.map((meeting) => {
            const date = meeting.scheduled_start_at ?? meeting.actual_start_at ?? meeting.created_at;
            return (
              <button
                key={meeting.id}
                type="button"
                onClick={() =>
                  navigate({
                    to: '/w/$slug/crm/meetings/$meetingId',
                    params: { slug: workspaceSlug, meetingId: meeting.id },
                  })
                }
                className="grid w-full grid-cols-[minmax(0,1fr)_150px_180px_120px] items-center gap-4 border-b border-border/50 px-4 py-3 text-left hover:bg-muted/25 sm:px-6 lg:px-8"
              >
                <span className="min-w-0">
                  <span className="block truncate text-sm font-medium">{meeting.title}</span>
                  <span className="block truncate text-xs text-muted-foreground">
                    {meeting.participants?.length
                      ? `${meeting.participants.length} participants`
                      : 'Participants pending'}
                  </span>
                </span>
                <MeetingPlatformLabel platform={meeting.platform} compact presentation="quiet" />
                <span className="text-xs text-muted-foreground">{formatMeetingDate(date, 'MMM d, yyyy · p')}</span>
                <MeetingStatusText status={meeting.status} className="justify-self-end" />
              </button>
            );
          })
        ) : (
          <CollectionState
            icon={Calendar03Icon}
            title="No contact meetings"
            detail="Add a meeting and keep its notes, transcript, and follow-up connected to this contact."
          />
        )}
      </div>
      <CreateMeetingDialog
        open={createOpen}
        onOpenChange={setCreateOpen}
        workspaceId={workspaceId}
        workspaceSlug={workspaceSlug}
        associationContext={{ type: 'contact', id: contactId }}
      />
    </div>
  );
}

export function ContactSupportView({
  workspaceId,
  workspaceSlug,
  contactId,
  onChanged,
}: {
  workspaceId: string;
  workspaceSlug: string;
  contactId: string;
  onChanged?: () => void;
}) {
  const [search, setSearch] = useState('');
  const [status, setStatus] = useState('all');
  const [linkOpen, setLinkOpen] = useState(false);
  const deferredSearch = useDeferredValue(search.trim());
  const query = useContactSupportConversations(workspaceId, contactId, {
    search: deferredSearch || undefined,
    status: status === 'all' ? undefined : status,
    per_page: 50,
  });
  const conversations = query.data?.data ?? [];
  const refresh = () => {
    void query.refetch();
    onChanged?.();
  };

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <CollectionHeader
        title="Support"
        search={search}
        onSearchChange={setSearch}
        actions={
          <button
            type="button"
            className={getOptionalSectionActionClass(linkOpen ? 'open' : 'available', 'borderless')}
            onClick={() => setLinkOpen(true)}
          >
            <Link01Icon className="h-[15px] w-[15px]" />
            Link conversation
          </button>
        }
      >
        <Select value={status} onValueChange={setStatus}>
          <SelectTrigger className="h-7 w-36 text-xs">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">All statuses</SelectItem>
            <SelectItem value="open">Open</SelectItem>
            <SelectItem value="waiting_on_customer">Waiting on customer</SelectItem>
            <SelectItem value="waiting_on_team">Waiting on team</SelectItem>
            <SelectItem value="resolved">Resolved</SelectItem>
            <SelectItem value="spam">Spam</SelectItem>
          </SelectContent>
        </Select>
      </CollectionHeader>
      <div className="min-h-0 flex-1 overflow-y-auto">
        {query.isLoading ? (
          <CollectionState icon={Message01Icon} title="" detail="" loading />
        ) : conversations.length ? (
          conversations.map((conversation) => (
            <Link
              key={conversation.id}
              to="/w/$slug/support/$conversationId"
              params={{ slug: workspaceSlug, conversationId: conversation.id }}
              title="Open in Support"
              aria-label={`Open in Support · ${conversation.subject} · C-${conversation.display_id}`}
              className="group grid w-full grid-cols-[minmax(0,1fr)_auto] focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring lg:grid-cols-[minmax(0,1fr)_150px_160px_130px] items-center gap-4 border-b border-border/50 px-4 py-3 text-left hover:bg-muted/25 sm:px-6 lg:px-8"
            >
              <span className="min-w-0">
                <span className="flex items-center gap-1">
                  <span className="truncate text-sm font-medium underline-offset-2 group-hover:underline group-focus-visible:underline">{conversation.subject}</span>
                  <ArrowUpRight01Icon aria-hidden className="size-3.5 shrink-0 text-muted-foreground opacity-0 group-hover:opacity-100 group-focus-visible:opacity-100 [@media(hover:none)]:opacity-100" />
                </span>
                <span className="block truncate text-xs text-muted-foreground">
                  C-{conversation.display_id} · {conversation.customer_name || conversation.customer_email || 'Unknown contact'}
                </span>
              </span>
              <span className="text-xs capitalize text-muted-foreground">
                {conversation.status.replaceAll('_', ' ')}
              </span>
              <span className="truncate text-xs text-muted-foreground">{conversation.mailbox_name || 'No inbox'}</span>
              <span className="text-xs text-muted-foreground">
                {format(new Date(conversation.updated_at), 'MMM d, yyyy')}
              </span>
            </Link>
          ))
        ) : (
          <CollectionState
            icon={Message01Icon}
            title="No support conversations"
            detail="Link an existing support conversation to see this contact’s service history here."
          />
        )}
      </div>
      <EntityLinkDialog
        open={linkOpen}
        onOpenChange={setLinkOpen}
        workspaceId={workspaceId}
        targetType="contact"
        targetId={contactId}
        type="support_conversation"
        onLinked={refresh}
      />
    </div>
  );
}
