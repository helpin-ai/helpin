import { QuietTextAction } from '@/components/design-system/quiet';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import type { DeliveryRecord } from '@/hooks/queries/useWorkspaceEmailDelivery';
import {
  ArrowUpRight01Icon,
  ArrowRight01Icon,
  LockIcon,
  AlertCircleIcon,
  Clock01Icon,
  Mail01Icon,
  Shield01Icon,
  CancelCircleIcon,
} from '@/lib/icons';
import { cn } from '@/lib/utils';
const reasonLabels: Record<string, string> = {
  hard_bounce: 'Hard bounce',
  complaint: 'Spam complaint',
  inactive: 'Blocked by Postmark',
  unsubscribed: 'Unsubscribed',
  manual: 'Manually blocked',
  soft_bounce: 'Temporary failure',
};
const icons: Record<string, typeof Mail01Icon> = {
  hard_bounce: CancelCircleIcon,
  complaint: AlertCircleIcon,
  inactive: Shield01Icon,
  unsubscribed: Mail01Icon,
  manual: LockIcon,
  soft_bounce: Clock01Icon,
};
const day = (date: Date) => date.toDateString();
const shortDate = (iso: string) => {
  const d = new Date(iso),
    today = new Date(),
    yesterday = new Date();
  yesterday.setDate(yesterday.getDate() - 1);
  const date =
    day(d) === day(today)
      ? 'Today'
      : day(d) === day(yesterday)
        ? 'Yesterday'
        : d.toLocaleDateString('en-US', {
            month: 'short',
            day: 'numeric',
            ...(d.getFullYear() !== today.getFullYear() ? { year: 'numeric' } : {}),
          });
  return date + ', ' + d.toLocaleTimeString('en-US', { hour: 'numeric', minute: '2-digit' });
};
export function When({ row }: { row: DeliveryRecord }) {
  if (!row.at) return <>Unknown</>;
  return (
    <time
      dateTime={row.at}
      title={new Date(row.at).toLocaleString('en-US', { dateStyle: 'long', timeStyle: 'short' })}
    >
      {shortDate(row.at)}
    </time>
  );
}
export function Reason({ row }: { row: DeliveryRecord }) {
  const Icon = icons[row.reason] ?? AlertCircleIcon;
  return (
    <span className="inline-flex items-center gap-2 align-middle">
      <Icon
        className={cn(
          'size-[15px] shrink-0 text-quiet-text-tertiary',
          row.reason === 'complaint' && 'text-quiet-accent',
        )}
        aria-hidden
      />
      {reasonLabels[row.reason] ?? 'Reason unavailable'}
    </span>
  );
}
export function Thread({ row, slug }: { row: DeliveryRecord; slug: string }) {
  if (row.source === 'crm')
    return (
      <span aria-label="No Support conversation" className="text-quiet-text-tertiary">
        —
      </span>
    );
  return (
    <a
      className="inline-flex min-w-0 max-w-full items-center gap-1 align-middle text-quiet-text-secondary hover:text-quiet-accent focus-visible:text-quiet-accent hover:underline underline-offset-2 focus-visible:outline-ring"
      href={`/w/${encodeURIComponent(slug)}/support/${encodeURIComponent(row.conversation_id)}`}
      target="_blank"
      rel="noopener noreferrer"
      onClick={(e) => e.stopPropagation()}
      title={row.subject || 'Open conversation'}
    >
      <span className="truncate">{row.subject || 'Open conversation'}</span>
      <ArrowUpRight01Icon className="size-3.5 shrink-0 text-quiet-text-tertiary" aria-hidden />
    </a>
  );
}
export function EmailType({ row }: { row: DeliveryRecord }) {
  return row.source === 'crm' ? 'CRM sequences' : 'Support';
}
function recordKey(row: DeliveryRecord) {
  return row.source === 'crm' ? 'crm:' + row.address : 'support:' + row.version;
}
type ListProps = {
  rows: DeliveryRecord[];
  slug: string;
  review?: (r: DeliveryRecord, focus: HTMLElement | null) => void;
};
export function EmailDeliveryRows({ rows, slug, review }: ListProps) {
  function control(row: DeliveryRecord) {
    return review ? (
      <QuietTextAction
        aria-label={'Review block for ' + row.address}
        className="text-quiet-text-primary gap-1 font-medium min-h-8 hover:underline underline-offset-2"
        onClick={(e) => {
          e.stopPropagation();
          review(row, e.currentTarget);
        }}
      >
        Review
        <ArrowRight01Icon aria-hidden className="size-3.5 text-quiet-text-tertiary" />
      </QuietTextAction>
    ) : null;
  }
  const link = (row: DeliveryRecord) => <Thread slug={slug} row={row} />;
  return (
    <>
      <div className="hidden @min-[720px]:block">
        <Table className="table-fixed [&_th]:border-r-0 [&_td]:border-r-0">
          {review ? (
            <colgroup>
              <col className="@min-[950px]:w-[24%]" />
              <col className="w-[18%] @min-[950px]:w-[15%]" />
              <col className="w-[22%] @min-[950px]:w-[17%]" />
              <col className="w-[21%] @min-[950px]:w-[17%]" />
              <col className="hidden @min-[950px]:table-column" />
              <col className="w-[90px]" />
            </colgroup>
          ) : (
            <colgroup>
              <col className="w-[30%]" />
              <col className="w-[23%]" />
              <col className="w-[21%]" />
              <col />
            </colgroup>
          )}
          <TableHeader>
            <TableRow>
              <TableHead className="pl-5">Email address</TableHead>
              {review && <TableHead>Applies to</TableHead>}
              <TableHead>Reason</TableHead>
              <TableHead>{review ? 'Blocked since' : 'Bounced at'}</TableHead>
              <TableHead className={cn(review && 'hidden @min-[950px]:table-cell')}>
                {review ? 'Conversation' : 'Support conversation'}
              </TableHead>
              {review && (
                <TableHead>
                  <span className="sr-only">Actions</span>
                </TableHead>
              )}
            </TableRow>
          </TableHeader>
          <TableBody>
            {rows.map((row) => (
              <TableRow
                key={recordKey(row)}
                className={cn('h-12', review && 'cursor-pointer')}
                onClick={review ? (e) => review(row, e.currentTarget.querySelector('button')) : undefined}
              >
                <TableCell className="pl-5 text-quiet-text-primary">
                  <div className="truncate text-sm font-medium" title={row.address}>
                    {row.address}
                  </div>
                  {review && row.source === 'support' && (
                    <div className="mt-1 @min-[950px]:hidden">{link(row)}</div>
                  )}
                </TableCell>
                {review && (
                  <TableCell className="text-quiet-text-secondary">
                    <EmailType row={row} />
                  </TableCell>
                )}
                <TableCell>
                  <Reason row={row} />
                </TableCell>
                <TableCell className="text-quiet-text-secondary">
                  <When row={row} />
                </TableCell>
                <TableCell className={review ? 'hidden @min-[950px]:table-cell' : 'pr-5'}>
                  {link(row)}
                </TableCell>
                {review && <TableCell className="text-right pr-5">{control(row)}</TableCell>}
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </div>
      <ul className="@min-[720px]:hidden divide-y divide-quiet-divider-strong border-t border-quiet-divider-strong">
        {rows.map((row) => (
          <li key={recordKey(row)} className="px-4 py-3.5">
            <div className="flex items-center justify-between gap-3">
              <span className="min-w-0 text-sm font-medium wrap-anywhere">{row.address}</span>
              {control(row)}
            </div>
            <div className="mt-1 flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-quiet-text-secondary">
              <Reason row={row} />
              <span className="text-quiet-muted">·</span>
              <When row={row} />
            </div>
            <div className="mt-2 text-xs text-quiet-text-secondary flex items-center gap-2">
              <span className="shrink-0">
                <EmailType row={row} />
              </span>
              {row.source === 'support' && (
                <>
                  <span className="text-quiet-muted">·</span>
                  {link(row)}
                </>
              )}
            </div>
          </li>
        ))}
      </ul>
    </>
  );
}
