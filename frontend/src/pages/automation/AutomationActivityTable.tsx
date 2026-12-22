import { useRef, useState } from 'react';
import { optionalColumns, type Column, type Columns, type useActivityColumns } from './useActivityColumns';
import {
  ActivityResultsDrawer,
  ActivityWorkLink,
  activitySource,
  activityWorkLinks,
} from './ActivityWorkLinks';
import { AgentAvatar } from '@/components/agents/AgentAvatar';
import { flowConditionOutcomeLabel } from '@/components/automation/FlowSemanticConditionField';
import { getAgentRunDisplayStatus } from '@/components/pm/agentRunConstants';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import {
  DropdownMenu,
  DropdownMenuCheckboxItem,
  DropdownMenuContent,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { BotIcon, ColumnsThreeCogIcon } from '@/lib/icons';
import type { Agent } from '@/lib/pmTypes';
import type { AutomationTriggerExecutionListItem as Activity } from '@/lib/types';
import { cn } from '@/lib/utils';
import {
  activityAction,
  activityOutcome,
  buildExecutionFlowHref,
  describeActivity,
  formatAttentionWaitDuration,
  formatDayGroupLabel,
  formatDuration,
  startOfDay,
} from './automationActivityRunPresentation';
import './automationActivityTable.css';

export function ActivityColumnsMenu({ columns, toggle }: ReturnType<typeof useActivityColumns>) {
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button
          type="button"
          variant="ghost"
          size="sm"
          className="h-7 gap-1 px-2 text-xs text-muted-foreground"
        >
          <ColumnsThreeCogIcon className="size-3.5" /> Columns
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        {(Object.keys(optionalColumns) as Column[]).map((key) => (
          <DropdownMenuCheckboxItem
            key={key}
            checked={columns[key]}
            onSelect={(event) => event.preventDefault()}
            onCheckedChange={() => toggle(key)}
          >
            {optionalColumns[key]}
          </DropdownMenuCheckboxItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

const attentionStyle = 'border-amber-500/35 bg-amber-500/10 text-amber-700 dark:text-amber-400';
const statusStyles: Record<string, string> = {
  reply_sent: 'border-emerald-500/30 bg-emerald-500/10 text-emerald-700 dark:text-emerald-400',
  handed_off: 'border-sky-500/30 bg-sky-500/10 text-sky-700 dark:text-sky-400',
  blocked: attentionStyle,
  completed: 'border-emerald-500/30 bg-emerald-500/10 text-emerald-700 dark:text-emerald-400',
  failed: 'border-rose-500/30 bg-rose-500/10 text-rose-700 dark:text-rose-400',
  running: 'border-sky-500/30 bg-sky-500/10 text-sky-700 dark:text-sky-400',
  paused: attentionStyle,
  awaiting_approval: attentionStyle,
  awaiting_input: attentionStyle,
  awaiting_auth: attentionStyle,
};
const statusLabels: Record<string, string> = {
  manual_pause: 'Paused',
  awaiting_approval: 'Needs approval',
  awaiting_input: 'Needs input',
  awaiting_auth: 'Needs sign-in',
  awaiting_reply: 'Awaiting reply',
};
function humanize(value: string) {
  return value.replace(/[._]/g, ' ').replace(/^./, (c) => c.toUpperCase());
}

function RunStatus({ status, error }: { status: string; error?: string }) {
  const detail = (status === 'failed' || status.startsWith('awaiting_')) && error?.trim();
  const badge = (
    <Badge
      variant="outline"
      tabIndex={detail ? 0 : undefined}
      className={cn(
        'rounded-full px-2 py-0 text-[11px] font-medium leading-[18px]',
        statusStyles[status] || 'border-border bg-muted/40 text-muted-foreground',
      )}
    >
      {statusLabels[status] || humanize(status)}
    </Badge>
  );
  if (!detail) return badge;
  return (
    <Tooltip>
      <TooltipTrigger asChild>{badge}</TooltipTrigger>
      <TooltipContent className="max-w-sm whitespace-pre-wrap">{detail}</TooltipContent>
    </Tooltip>
  );
}

interface TableProps {
  items: Activity[];
  columns: Columns;
  needsYou: boolean;
  agents: Map<string, Agent>;
  workspaceSlug?: string;
  onOpenRun: (id: string) => void;
  onOpenFlow: (href: string) => void;
  onResume: (id: string, chatId?: string) => void;
  resumingRunId: string | null;
  canAct: boolean;
}

function ActivityRow({
  item,
  columns,
  needsYou,
  agents,
  workspaceSlug,
  onOpenRun,
  onResults,
  onOpenFlow,
  onResume,
  resumingRunId,
  canAct,
}: Omit<TableProps, 'items'> & {
  item: Activity;
  onResults: (id: string, trigger: HTMLButtonElement) => void;
}) {
  const { title, trigger, flow } = describeActivity(item);
  const source = activitySource(item, workspaceSlug);
  const results = activityWorkLinks(item, workspaceSlug);
  const primary = results[0];
  const flowHref = flow && buildExecutionFlowHref(item, workspaceSlug);
  const agent = agents.get(item.agent_id);
  const subject = item.condition_outcome
    ? 'Flow condition'
    : agent?.name || (item.agent_name !== 'Unknown agent' && item.agent_name) || flow || 'Agent';
  const timestamp = item.started_at || item.fired_at;
  const date = new Date(timestamp);
  const time = Number.isFinite(date.getTime())
    ? date.toLocaleTimeString(undefined, { hour: 'numeric', minute: '2-digit' })
    : '—';
  const duration = needsYou
    ? formatAttentionWaitDuration(item.waiting_since)
    : formatDuration(item.started_at, item.completed_at);
  const id = item.run_id;
  const runtimeStatus = item.run_status
    ? getAgentRunDisplayStatus({
        status: item.run_status,
        pause_reason: item.pause_reason || 'none',
        approval_state: 'not_required',
      })
    : item.status;
  const status = activityOutcome(item, runtimeStatus);
  const badge = <RunStatus status={status} error={item.error_message} />;
  const action = activityAction(item, status);
  const manual = status === 'manual_pause' && !!item.manual_resume;
  const resuming = manual && (resumingRunId === id || item.manual_resume === 'pending');
  const supportSubject = item.trigger_type === 'support_chat' && !!item.target_title;
  const replyLink = supportSubject && primary?.entity_type === 'support_conversation' &&
    primary.entity_id === item.target_id && primary.action === 'Replied in';
  const sourceLabel = supportSubject ? 'Open conversation' : item.chat_id && item.chat_title === title ? 'Open chat' : source.label;
  const headline = item.condition_outcome ? flowConditionOutcomeLabel(item.condition_outcome) : title;
  const step = item.last_step && item.last_step !== 'finish_turn' ? humanize(item.last_step) : undefined;
  return (
    <tr className="activity-run">
      <td>
        <div className={needsYou ? 'activity-with-status' : undefined}>
          <div className="min-w-0">
            {id ? (
              <button className="activity-headline" type="button" title={headline} onClick={() => onOpenRun(id)}>
                {headline}
              </button>
            ) : (
              <span
                className="activity-headline"
                title={item.condition_assessment_id && `Assessment ${item.condition_assessment_id}`}
              >
                {headline}
              </span>
            )}
            <div className="activity-context">
              {primary ? (
                <ActivityWorkLink
                  href={primary.href}
                  kind={primary.entity_type}
                  action={replyLink ? undefined : primary.action}
                  label={replyLink ? 'View reply' : primary.title}
                />
              ) : source.href ? (
                <ActivityWorkLink href={source.href} kind={source.kind} label={sourceLabel} />
              ) : (
                !supportSubject && source.label && <span title={source.label}>{source.label}</span>
              )}
              {results.length > 1 && (
                <button
                  type="button"
                  className="activity-more"
                  aria-haspopup="dialog"
                  aria-label={`Show all ${results.length} results for ${headline}`}
                  onClick={(event) => onResults(item.execution_id, event.currentTarget)}
                >
                  +{results.length - 1} more
                </button>
              )}
              {flowHref && (
                <button type="button" title={`Open flow · ${flow}`} onClick={() => onOpenFlow(flowHref)}>
                  {flow === headline ? 'Open flow' : flow}
                </button>
              )}
            </div>
          </div>
          {needsYou && badge}
        </div>
        <div className="activity-mobile-meta">
          {[
            subject,
            trigger,
            item.actor_name && `By ${item.actor_name}`,
            time,
            duration !== '—' && (needsYou ? `Waiting ${duration}` : duration),
          ]
            .filter(Boolean)
            .join(' · ')}
        </div>
        {columns.step && step && <div className="activity-mobile-meta">Last step · {step}</div>}
        {columns.id && id && <div className="activity-mobile-meta break-all">Run ID · {id}</div>}
      </td>
      <td>
        {!needsYou && badge}
        {item.local_execution && action && <div className="text-xs">Continue in CLI</div>}
        {!item.local_execution && item.run_status && id && action && canAct && (
          <div className={needsYou ? 'activity-action' : 'mt-1'}>
            <Button
              type="button"
              size="sm"
              variant="outline"
              className={needsYou ? 'h-7 min-w-[78px] px-3 text-xs font-medium text-foreground' : 'h-6 px-2 text-xs'}
              disabled={resuming || (manual && resumingRunId !== null)}
              aria-busy={resuming}
              onClick={() => manual ? onResume(id, item.chat_id) : onOpenRun(id)}
            >
              {resuming ? 'Resuming…' : action}
            </Button>
          </div>
        )}
      </td>
      <td>
        <div className="flex min-w-0 items-center gap-1.5 text-foreground" title={subject}>
          {agent?.is_system ? (
            <AgentAvatar agent={agent} className="size-5 shrink-0 border-0 bg-transparent" genericBare />
          ) : (
            <BotIcon className="size-4 shrink-0 text-muted-foreground" />
          )}
          <span className="truncate">{subject}</span>
        </div>
      </td>
      <td>
        <span className="block leading-snug" title={trigger}>
          {trigger}
        </span>
        {!columns.actor && item.actor_name && (
          <span className="block truncate text-xs" title={item.actor_name}>
            By {item.actor_name}
          </span>
        )}
      </td>
      {columns.actor && (
        <td>
          <span className="block truncate" title={item.actor_name}>
            {item.actor_name || '—'}
          </span>
        </td>
      )}
      <td className="tabular-nums">
        <time
          dateTime={timestamp}
          title={`${item.started_at ? 'Started' : 'Triggered'} ${date.toLocaleString()}`}
        >
          {time}
        </time>
      </td>
      <td className="tabular-nums" title={needsYou
        ? item.waiting_since && duration !== '—'
          ? 'Waiting since ' + new Date(item.waiting_since).toLocaleString()
          : 'Pause time unavailable'
        : undefined}>
        {duration}
      </td>
      {columns.step && (
        <td>
          <span className="block truncate" title={step}>
            {step || '—'}
          </span>
        </td>
      )}
      {columns.id && (
        <td>
          <span className="block truncate font-mono text-xs" title={id}>
            {id || '—'}
          </span>
        </td>
      )}
    </tr>
  );
}

export function AutomationActivityTable({ items, ...props }: TableProps) {
  const { columns, needsYou } = props;
  const [resultsId, setResultsId] = useState<string>();
  const resultsTrigger = useRef<HTMLButtonElement | null>(null);
  function openResults(id: string, trigger: HTMLButtonElement) {
    resultsTrigger.current = trigger;
    setResultsId(id);
  }
  const headers: [string, number][] = [
    ['Activity', 0],
    [needsYou ? 'Action' : 'Outcome', needsYou ? 106 : 124],
    ['Agent or flow', 154],
    ['Trigger', 142],
    ...(columns.actor ? [['Started by', 111] as [string, number]] : []),
    ['Started', 85],
    [needsYou ? 'Waiting' : 'Duration', needsYou ? 90 : 82],
  ];
  if (columns.step) headers.push(['Last step', 178]);
  if (columns.id) headers.push(['Run ID', 270]);
  const groups = new Map<string, Activity[]>();
  for (const item of items) {
    const day = startOfDay(item.fired_at);
    if (!groups.has(day)) groups.set(day, []);
    groups.get(day)!.push(item);
  }
  return (
    <>
      <div className="activity-scroll" role="region" aria-label="Activity history" tabIndex={0}>
        <table
          className={cn('activity-table', needsYou && 'activity-queue')}
          style={{ minWidth: headers.reduce((width, [, size]) => width + size, needsYou ? 364 : 264) }}
        >
          <caption className="sr-only">{needsYou ? 'Runs needing your attention' : 'All activity'}</caption>
          <colgroup>
            {headers.map(([label, width]) => (
              <col key={label} style={width ? { width } : undefined} />
            ))}
          </colgroup>
          <thead>
            <tr>
              {headers.map(([label]) => (
                <th scope="col" key={label}>
                  {label}
                </th>
              ))}
            </tr>
          </thead>
          {Array.from(groups, ([day, rows]) => (
            <tbody key={day}>
              <tr className="activity-day">
                <th scope="rowgroup" colSpan={headers.length}>
                  <span>{formatDayGroupLabel(day)}</span>
                </th>
              </tr>
              {rows.map((item) => (
                <ActivityRow key={item.execution_id} item={item} onResults={openResults} {...props} />
              ))}
            </tbody>
          ))}
        </table>
      </div>
      <ActivityResultsDrawer
        item={items.find((item) => item.execution_id === resultsId)}
        slug={props.workspaceSlug}
        onClose={() => setResultsId(undefined)}
        onOpenRun={props.onOpenRun}
        returnFocus={() => resultsTrigger.current?.focus()}
      />
    </>
  );
}
