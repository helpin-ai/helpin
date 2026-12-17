import { useState } from 'react';
import { QuietTextAction } from '@/components/design-system/quiet';
import { Card, CardContent } from '@/components/ui/card';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { EmailPauseBanner } from '@/components/support/EmailPauseBanner';
import { deliveryReason } from '@/components/support/emailDeliveryState';
import { useEmailHealth } from '@/components/support/emailHealth';
import { formatTimestamp } from '@/components/support/helpers';

export function EmailDeliveryTab({ workspaceId, slug }: { workspaceId: string; slug: string }) {
  const [page, setPage] = useState(0);
  const { data, isPending, isError, refetch } = useEmailHealth(workspaceId, page);
  if (isPending)
    return (
      <p role="status" className="py-6 text-sm text-quiet-text-secondary">
        Loading email delivery…
      </p>
    );
  if (isError || !data || !('metrics' in data))
    return (
      <div className="flex items-center gap-3 py-6 text-sm">
        <p role="alert">Could not load email delivery.</p>
        <QuietTextAction onClick={() => void refetch()}>Try again</QuietTextAction>
      </div>
    );
  const { bounced, sent, since } = data.metrics;
  const rate = sent ? ((100 * bounced) / sent).toLocaleString(undefined, { maximumFractionDigits: 2 }) : '0';
  const recent = data.bounces ?? [];
  return (
    <Card className="mt-4 overflow-hidden">
      <CardContent className="p-0">
        {data.paused && <EmailPauseBanner canReview slug={slug} inSettings />}
        <div className="space-y-1 p-5">
          <h2 className="text-sm font-semibold text-quiet-text-primary">
            {data.status === 'warning' ? 'High email bounce rate' : 'Email delivery'}
          </h2>
          {data.paused_at && (
            <p className="text-sm">
              Sending paused on {formatTimestamp(data.paused_at)} after{' '}
              {data.pause_reason === 'burst'
                ? '5 hard bounces in 10 minutes.'
                : 'the hard bounce rate reached 5% with at least 5 hard bounces.'}
            </p>
          )}
          <p className="text-sm">
            {sent
              ? `${bounced} hard ${bounced === 1 ? 'bounce' : 'bounces'} out of ${sent} recipient ${sent === 1 ? 'delivery' : 'deliveries'} (${rate}%)`
              : 'No outgoing emails in this period.'}
          </p>
          <p className="text-xs text-quiet-text-secondary">
            {data.organization ? 'Across your organization' : 'In this workspace'} since{' '}
            {formatTimestamp(since)}.
          </p>
          {data.status === 'warning' && (
            <p className="text-sm text-quiet-text-secondary">
              Check recipient addresses before retrying. Sending pauses at 5% with at least 5 hard bounces, or
              5 hard bounces in 10 minutes.
            </p>
          )}
        </div>
        <div className="border-t px-5 pt-4 pb-3">
          <h3 className="text-sm font-semibold">Recent bounces</h3>
          <p className="mt-1 text-xs text-quiet-text-secondary">
            This workspace · Last 24 hours · Private recipients are hidden.
          </p>
        </div>
        {recent.length ? (
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead className="pl-5">Recipient</TableHead>
                <TableHead>Reason</TableHead>
                <TableHead>When</TableHead>
                <TableHead className="pr-5 text-right">Conversation</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {recent.map((row) => (
                <TableRow key={row.id}>
                  <TableCell className="max-w-72 pl-5 whitespace-normal break-all">{row.address}</TableCell>
                  <TableCell>{deliveryReason(row.reason)}</TableCell>
                  <TableCell>
                    <time dateTime={row.occurred_at}>{formatTimestamp(row.occurred_at)}</time>
                  </TableCell>
                  <TableCell className="pr-5 text-right">
                    <a
                      className="text-quiet-accent hover:underline"
                      href={`/w/${encodeURIComponent(slug)}/support/${encodeURIComponent(row.conversation_id)}`}
                      aria-label={`Open conversation for ${row.address}`}
                    >
                      Open conversation
                    </a>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        ) : (
          <p className="px-5 pb-5 text-sm text-quiet-text-secondary">No visible bounces in this period.</p>
        )}
        {(page > 0 || data.more) && (
          <div className="flex justify-end gap-3 border-t px-5 py-3">
            <QuietTextAction disabled={!page} onClick={() => setPage(page - 1)}>
              Previous
            </QuietTextAction>
            <QuietTextAction disabled={!data.more} onClick={() => setPage(page + 1)}>
              Next
            </QuietTextAction>
          </div>
        )}
      </CardContent>
    </Card>
  );
}
