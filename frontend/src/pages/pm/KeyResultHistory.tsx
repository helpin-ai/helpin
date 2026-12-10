import { useState } from 'react';
import { useInfiniteQuery } from '@tanstack/react-query';
import { formatDistanceToNow, parseISO } from 'date-fns';
import { QuietTextAction } from '@/components/design-system/quiet';
import { UpdateActivityRow } from '@/components/pm/UpdateActivityRow';
import { pmObjectiveService } from '@/lib/services/pmObjectiveService';
import { queryKeys } from '@/lib/queryKeys';
import { unwrap } from '@/lib/queryUtils';
import type { ActivityLogEntry, KeyResult } from '@/lib/pmTypes';

const numberFormat = new Intl.NumberFormat(undefined, { maximumFractionDigits: 20 });

function formatResultValue(raw: string, activity: ActivityLogEntry['activity']) {
  const value = Number(raw);
  if (activity.metadata?.result_type === 'boolean') return value >= Number(activity.metadata.target_value ?? 1) ? 'Complete' : 'Incomplete';
  return `${Number.isFinite(value) && raw !== '' ? numberFormat.format(value) : raw}${activity.metadata?.result_type === 'percent' ? '%' : ''}`;
}

function HistoryEntry({ entry, memberMap }: { entry: ActivityLogEntry; memberMap: Map<string, string> }) {
  const { activity, actor } = entry;
  const memberName = activity.actor_id ? memberMap.get(activity.actor_id) : undefined;
  const name = actor?.full_name || memberName || actor?.email || (activity.actor_id ? 'Unknown user' : 'System');
  const current = formatResultValue(activity.new_value ?? '', activity);
  const previous = activity.old_value ? formatResultValue(activity.old_value, activity) : '';
  return <UpdateActivityRow
    label={`${name} changed the current value ${previous ? `from ${previous} ` : ''}to ${current}`}
    emphasizedValues={[name, previous, current]}
    occurredAt={activity.created_at}
    humanActor={actor ?? (memberName ? { full_name: memberName } : undefined)}
  />;
}

export function KeyResultHistory({ kr, workspaceId, memberMap }: { kr: KeyResult; workspaceId: string; memberMap: Map<string, string> }) {
  const [expanded, setExpanded] = useState(false);
  const history = useInfiniteQuery({
    queryKey: [...queryKeys.pm.keyResultActivity(workspaceId, kr.id), kr.updated_at],
    initialPageParam: 1,
    queryFn: async ({ pageParam }) => unwrap(await pmObjectiveService.keyResultActivity(workspaceId, kr.id, pageParam)),
    getNextPageParam: page => page.page < page.total_pages ? page.page + 1 : undefined,
    staleTime: 30_000,
  });
  const entries = history.data?.pages.flatMap(page => page.data) ?? [];
  const total = history.data?.pages[0]?.total ?? 0;
  const updatedBy = kr.updated_by ? memberMap.get(kr.updated_by) : undefined;
  return <div className="mt-2">
    {entries[0] ? <HistoryEntry entry={entries[0]} memberMap={memberMap} /> : <p className="text-xs leading-5 text-quiet-text-tertiary">
      {history.isPending ? 'Loading updates…' : <>Updated {formatDistanceToNow(parseISO(kr.updated_at), { addSuffix: true })}{updatedBy ? ` by ${updatedBy}` : ''}</>}
    </p>}
    {history.isError && <p role="alert" className="mt-1 flex flex-wrap items-center gap-2 text-xs text-destructive">Couldn’t load result history.<QuietTextAction onClick={() => void history.refetch()}>Retry</QuietTextAction></p>}
    {total > 1 && <QuietTextAction className="mt-1 text-xs text-quiet-text-tertiary" aria-expanded={expanded} aria-controls={`history-${kr.id}`} onClick={() => setExpanded(value => !value)}>
      {expanded ? 'Hide earlier updates' : `Show ${total - 1} earlier update${total === 2 ? '' : 's'}`}
    </QuietTextAction>}
    {expanded && <div id={`history-${kr.id}`} className="ml-2 mt-2 border-l border-quiet-divider-light pl-4">
      <ol aria-label={`Earlier updates for ${kr.name}`} className="space-y-2">
        {entries.slice(1).map(entry => <li key={entry.activity.id}><HistoryEntry entry={entry} memberMap={memberMap} /></li>)}
      </ol>
      {history.hasNextPage && <QuietTextAction className="mt-2 text-xs" disabled={history.isFetchingNextPage} onClick={() => void history.fetchNextPage()}>{history.isFetchingNextPage ? 'Loading…' : 'Show more updates'}</QuietTextAction>}
    </div>}
  </div>;
}
