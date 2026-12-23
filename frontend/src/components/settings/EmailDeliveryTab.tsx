import { useEffect, useRef, useState } from 'react';
import {
  QuietSearchInput,
  QuietTextAction,
  QuietIconAction,
  QuietEmptyState,
  QuietFilterDropdown,
} from '@/components/design-system/quiet';
import { Tabs, TabsList, TabsTrigger, TabsContent } from '@/components/ui/tabs';
import { Card, CardContent } from '@/components/ui/card';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { EmailPauseBanner } from '@/components/support/EmailPauseBanner';
import type { EmailHealthDetails } from '@/components/support/emailHealth';
import { formatTimestamp } from '@/components/support/helpers';
import {
  useWorkspaceEmailDelivery,
  type EmailDeliverySource,
  type EmailDeliveryFilter,
  type DeliveryRecord,
} from '@/hooks/queries/useWorkspaceEmailDelivery';
import {
  InformationCircleIcon,
  AlertCircleIcon,
  Cancel01Icon,
  Calendar01Icon,
  FilterHorizontalIcon,
} from '@/lib/icons';
import { EmailBlockReview } from './EmailBlockReview';
import { EmailDeliveryRows } from './EmailDeliveryRows';

function healthText(health: EmailHealthDetails) {
  const { sent, bounced, since } = health.metrics;
  const rate = sent ? ((100 * bounced) / sent).toLocaleString(undefined, { maximumFractionDigits: 2 }) : '0';
  const stats = sent
    ? `${rate}% hard bounce rate (${bounced.toLocaleString()} of ${sent.toLocaleString()} sent)`
    : 'No outgoing Support email';
  return `${stats}${health.organization ? ' across your organization' : ''} since ${formatTimestamp(since)}.`;
}

function DeliveryAlert({
  health,
  slug,
  review,
}: {
  health: EmailHealthDetails;
  slug: string;
  review?: () => void;
}) {
  if (health.paused)
    return (
      <div className="overflow-hidden rounded-lg border border-destructive/25">
        <EmailPauseBanner slug={slug} canReview inSettings />
        <div className="px-4 py-3 text-sm text-quiet-text-secondary">
          <p>
            Support email paused{health.paused_at ? ' on ' + formatTimestamp(health.paused_at) : ''} after{' '}
            {health.pause_reason === 'burst'
              ? '5 hard bounces in 10 minutes.'
              : 'the hard bounce rate reached 5% with at least 5 hard bounces.'}
          </p>
          <p>{healthText(health)}</p>
        </div>
      </div>
    );
  if (health.status !== 'warning') return null;
  return (
    <div
      role="alert"
      className="flex items-start gap-3 px-4 py-3 rounded-lg border border-quiet-divider-strong"
    >
      <AlertCircleIcon className="shrink-0 size-4 mt-0.5 text-quiet-accent" aria-hidden />
      <div className="text-sm space-y-1">
        <h2 className="font-semibold text-quiet-text-primary">High bounce rate for Support email</h2>
        <p className="text-quiet-text-secondary">
          {healthText(health)} Check recipient addresses before retrying.
        </p>
        <p className="text-quiet-text-secondary">
          Sending pauses at 5% with at least 5 hard bounces, or 5 hard bounces in 10 minutes.
        </p>
        {review && <QuietTextAction onClick={review}>Review bounces</QuietTextAction>}
      </div>
    </div>
  );
}

function PrivacyHint({ recent, health }: { recent: boolean; health?: EmailHealthDetails }) {
  const [open, setOpen] = useState(false);
  const text = recent
    ? 'Only Support bounces are shown. Temporary failures don’t block future email.'
    : 'Blocks stay here until resolved. They only affect the email type shown.';
  return (
    <Tooltip open={open} onOpenChange={setOpen}>
      <TooltipTrigger asChild>
        <button
          type="button"
          className="inline-flex items-center justify-center size-5 shrink-0 rounded text-quiet-text-tertiary hover:text-quiet-text-primary focus-visible:outline-ring"
          aria-label="Which addresses are shown?"
          onClick={(e) => {
            e.preventDefault();
            setOpen(!open);
          }}
        >
          <InformationCircleIcon className="size-[15px]" />
        </button>
      </TooltipTrigger>
      <TooltipContent className="max-w-72" side="top">
        {text} Private Bcc recipients and sample addresses are hidden.
        {recent && health && <p className="mt-2">{healthText(health)}</p>}
      </TooltipContent>
    </Tooltip>
  );
}

type Props = {
  workspaceId: string;
  slug: string;
  support: boolean;
  crm: boolean;
  initialSource?: EmailDeliverySource;
};
const pageSize = 50;

export function EmailDeliveryTab({ workspaceId, slug, support, crm, initialSource }: Props) {
  const [tab, setTab] = useState<EmailDeliveryFilter['tab']>('blocks');
  const [source, setSource] = useState<EmailDeliveryFilter['source']>(initialSource ?? 'all');
  const [period, setPeriod] = useState<EmailDeliveryFilter['period']>('week');
  const [queries, setQueries] = useState({ blocks: '', recent: '' });
  const [search, setSearch] = useState('');
  const [offset, setOffset] = useState(0);
  const [selected, setSelected] = useState<DeliveryRecord>();
  const [status, setStatus] = useState('');
  const returnTo = useRef<HTMLElement | null>(null);
  const activeTab = useRef<HTMLButtonElement>(null);
  const query = queries[tab];
  const isBlocks = tab === 'blocks';
  const busy = search !== query.trim();
  const setQuery = (text: string) => {
    setQueries((prev) => ({ ...prev, [tab]: text }));
  };
  useEffect(() => {
    if (!busy) return;
    const timeout = setTimeout(() => {
      setSearch(query.trim());
      setOffset(0);
    }, 250);
    return () => clearTimeout(timeout);
  }, [busy, query]);
  useEffect(() => {
    if (!status) return;
    const timeout = setTimeout(() => setStatus(''), 5000);
    return () => clearTimeout(timeout);
  }, [status]);
  const response = useWorkspaceEmailDelivery(workspaceId, { source, period, tab, search, offset });
  const data = response.isError ? undefined : response.data;
  const changeTab = (value: string) => {
    const next = value === 'recent' ? 'recent' : 'blocks';
    setTab(next);
    setSearch(queries[next].trim());
    setOffset(0);
  };
  function reviewBounces() {
    setQueries((prev) => ({ ...prev, recent: '' }));
    setPeriod('day');
    setTab('recent');
    setSearch('');
    setOffset(0);
  }
  function review(row: DeliveryRecord, focus: HTMLElement | null) {
    returnTo.current = focus;
    setSelected(row);
  }
  function close() {
    setSelected(undefined);
    requestAnimationFrame(() => {
      (returnTo.current?.isConnected ? returnTo.current : activeTab.current)?.focus({ preventScroll: true });
    });
  }
  function done() {
    if (!selected) return;
    setStatus('Support email unblocked for ' + selected.address + '. No messages were sent.');
    returnTo.current = null;
    close();
  }
  function content() {
    if (response.isError)
      return (
        <div className="flex items-center gap-3 p-5 text-sm">
          <p role="alert">Could not load email delivery.</p>
          <QuietTextAction onClick={() => void response.refetch()}>Try again</QuietTextAction>
        </div>
      );
    if (!data || busy)
      return (
        <p role="status" className="p-5 text-sm text-quiet-text-secondary">
          Loading email delivery…
        </p>
      );
    if (!data.total)
      return (
        <div className="border-t border-quiet-divider-strong" role="status">
          <QuietEmptyState
            title={search ? 'No matching addresses' : isBlocks ? 'No active blocks' : 'No recent bounces'}
            description={
              search
                ? 'Try a different email address or reason.'
                : isBlocks
                  ? 'There are no blocked addresses for the selected email types.'
                  : 'No Support emails bounced during this period.'
            }
            action={
              search ? (
                <QuietTextAction onClick={() => setQuery('')}>Clear search</QuietTextAction>
              ) : undefined
            }
            className="min-h-36 py-8 border-y-0 px-4 sm:px-5"
          />
        </div>
      );
    return (
      <>
        {search && (
          <p role="status" className="px-4 @min-[600px]:px-5 pb-3 text-xs text-quiet-text-secondary">
            Showing {data.total} of {isBlocks ? data.active : data.recent}{' '}
            {isBlocks ? 'active blocks' : 'recent bounces'}
          </p>
        )}
        <EmailDeliveryRows rows={data.rows} slug={slug} review={isBlocks ? review : undefined} />
        {data.total > pageSize && (
          <div className="flex flex-wrap gap-4 items-center justify-end px-5 py-3 border-t border-quiet-divider-strong">
            <span className="text-quiet-text-secondary">
              {data.offset + 1}–{data.offset + data.rows.length} of {data.total}
            </span>
            <QuietTextAction disabled={data.offset === 0} onClick={() => setOffset(data.offset - pageSize)}>
              Previous
            </QuietTextAction>
            <QuietTextAction
              disabled={data.offset + data.rows.length >= data.total}
              onClick={() => setOffset(data.offset + pageSize)}
            >
              Next
            </QuietTextAction>
          </div>
        )}
      </>
    );
  }
  return (
    <div className="space-y-4 pb-24 @container">
      {data?.health && (
        <DeliveryAlert
          slug={slug}
          health={data.health}
          review={isBlocks || period !== 'day' || query ? reviewBounces : undefined}
        />
      )}
      <Card className="rounded-lg border-border/70 shadow-none py-0 gap-0">
        <CardContent className="p-0">
          <Tabs value={tab} onValueChange={changeTab} className="gap-0 min-w-0">
            <TabsList
              aria-label="Email delivery records"
              variant="quiet"
              className="w-full px-4 @min-[600px]:px-5 gap-5 @min-[440px]:gap-7"
            >
              <TabsTrigger
                value="blocks"
                ref={activeTab}
                className="focus-visible:underline underline-offset-4"
              >
                Active blocks{' '}
                <span className="text-quiet-text-tertiary font-medium tabular-nums">{data?.active}</span>
              </TabsTrigger>
              {support && (
                <TabsTrigger value="recent" className="focus-visible:underline underline-offset-4">
                  Recent bounces{' '}
                  <span className="text-quiet-text-tertiary font-medium tabular-nums">{data?.recent}</span>
                </TabsTrigger>
              )}
            </TabsList>
            <div className="flex flex-col @min-[675px]:flex-row @min-[675px]:items-center gap-3 px-4 @min-[600px]:px-5 py-3.5 justify-between">
              <div className="flex items-center gap-1 text-sm text-quiet-text-secondary">
                {isBlocks ? (
                  support && crm ? (
                    <div className="-ml-2">
                      <QuietFilterDropdown
                        label="Email type"
                        icon={<FilterHorizontalIcon className="size-4" />}
                        value={source}
                        onChange={(value) => {
                          setSource(value === 'support' || value === 'crm' ? value : 'all');
                          setOffset(0);
                        }}
                        searchable={false}
                        options={[
                          { value: 'all', label: 'All email types' },
                          { value: 'support', label: 'Support' },
                          { value: 'crm', label: 'CRM sequences' },
                        ]}
                      />
                    </div>
                  ) : (
                    <span>{support ? 'Support email' : 'CRM sequences'}</span>
                  )
                ) : (
                  <div className="-ml-2">
                    <QuietFilterDropdown
                      label="Period"
                      icon={<Calendar01Icon className="size-4" />}
                      value={period}
                      onChange={(value) => {
                        setPeriod(value === 'day' ? 'day' : 'week');
                        setOffset(0);
                      }}
                      searchable={false}
                      options={[
                        { value: 'week', label: 'Last 7 days' },
                        { value: 'day', label: 'Last 24 hours' },
                      ]}
                    />
                  </div>
                )}
                <PrivacyHint recent={!isBlocks} health={data?.health} />
              </div>
              <QuietSearchInput
                aria-label={isBlocks ? 'Search active blocks' : 'Search recent bounces'}
                placeholder="Search email or reason"
                maxLength={254}
                className="[&::-webkit-search-cancel-button]:hidden"
                value={query}
                onChange={(e) => setQuery(e.currentTarget.value)}
                containerClassName="w-full shrink-0 @min-[675px]:w-[260px]"
                trailing={
                  query ? (
                    <QuietIconAction
                      aria-label="Clear search"
                      onClick={(e) => {
                        setQuery('');
                        e.currentTarget.parentElement?.parentElement?.querySelector('input')?.focus();
                      }}
                    >
                      <Cancel01Icon className="size-4" />
                    </QuietIconAction>
                  ) : undefined
                }
              />
            </div>
            {isBlocks && status && (
              <p role="status" className="text-sm text-quiet-positive px-5 pb-4 wrap-anywhere">
                {status}
              </p>
            )}
            <TabsContent value={tab} key={tab} className="min-w-0">
              {content()}
            </TabsContent>
          </Tabs>
        </CardContent>
      </Card>
      {selected && (
        <EmailBlockReview
          workspaceId={workspaceId}
          slug={slug}
          row={selected}
          onUnblock={done}
          close={close}
        />
      )}
    </div>
  );
}
