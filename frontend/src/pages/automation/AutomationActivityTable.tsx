import { useRef, useState } from 'react';
import {
  ActivityResultsDrawer,
  ActivityWorkLink,
  activitySource,
  activityWorkLinks,
} from './ActivityWorkLinks';
import { AgentAvatar } from '@/components/agents/AgentAvatar';
import { flowConditionOutcomeLabel } from '@/components/automation/FlowSemanticConditionField';
import { QuietTextAction } from '@/components/design-system/quiet';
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
import { BotIcon, ColumnsThreeCogIcon, Tick01Icon } from '@/lib/icons';
import type { Agent } from '@/lib/pmTypes';
import type { AutomationTriggerExecutionListItem as Activity } from '@/lib/types';
import { cn } from '@/lib/utils';
import {
  buildExecutionFlowHref,
  describeActivity,
  formatAttentionWaitDuration,
  formatDayGroupLabel,
  formatDuration,
  startOfDay,
} from './automationActivityRunPresentation';
import './automationActivityTable.css';

const optionalColumns = { actor: 'Started by', step: 'Last step', id: 'Run ID' };
type Column = keyof typeof optionalColumns;
export const defaultActivityColumns = { actor: true, step: false, id: false };
type Columns = typeof defaultActivityColumns;
const storageKey = 'helpin.automation.activity.columns.v1';

export function useActivityColumns() {
  const [columns, setColumns] = useState<Columns>(() => {
    try {
      const value = JSON.parse(localStorage.getItem(storageKey) || '{}');
      return { actor: value.actor !== false, step: value.step === true, id: value.id === true };
    } catch {
      return defaultActivityColumns;
    }
  });
  function toggle(column: Column) {
    const next = { ...columns, [column]: !columns[column] };
    setColumns(next);
    try {
      localStorage.setItem(storageKey, JSON.stringify(next));
    } catch {
      /* Storage is optional. */
    }
  }
  return { columns, toggle };
}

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
  completed: 'border-emerald-500/30 bg-emerald-500/10 text-emerald-700 dark:text-emerald-400',
  failed: 'border-rose-500/30 bg-rose-500/10 text-rose-700 dark:text-rose-400',
  running: 'border-sky-500/30 bg-sky-500/10 text-sky-700 dark:text-sky-400',
  paused: attentionStyle,
  awaiting_approval: attentionStyle,
  awaiting_input: attentionStyle,
  awaiting_auth: attentionStyle,
};
const statusLabels: Record<string, string> = {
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
  onApprove: (id: string) => void;
  approvingRunId: string | null;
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
  onApprove,
  approvingRunId,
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
    ? formatAttentionWaitDuration(item.run_created_at || item.fired_at)
    : formatDuration(item.started_at, item.completed_at);
  const id = item.run_id;
  const status = item.run_status
    ? getAgentRunDisplayStatus({
        status: item.run_status,
        pause_reason: item.pause_reason || 'none',
        approval_state: 'not_required',
      })
    : item.status;
  const action = { awaiting_approval: 'Approve', awaiting_auth: 'Sign in', awaiting_input: 'Respond' }[
    status
  ];
  const headline = item.condition_outcome ? flowConditionOutcomeLabel(item.condition_outcome) : title;
  const step = item.last_step && humanize(item.last_step);
  return (
    <tr className="activity-run">
      <td>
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
              action={primary.action}
              label={primary.title}
            />
          ) : source.href ? (
            <ActivityWorkLink href={source.href} kind={source.kind} label={source.label} />
          ) : (
            source.label && <span title={source.label}>{source.label}</span>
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
        <div className="activity-mobile-meta">
          {[
            subject,
            trigger,
            item.actor_name && `By ${item.actor_name}`,
            time,
            needsYou ? `Waiting ${duration}` : duration !== '—' && duration,
          ]
            .filter(Boolean)
            .join(' · ')}
        </div>
        {columns.step && step && <div className="activity-mobile-meta">Last step · {step}</div>}
        {columns.id && id && <div className="activity-mobile-meta break-all">Run ID · {id}</div>}
      </td>
      <td>
        <RunStatus status={status} error={item.error_message} />
        {item.local_execution && action && <div className="mt-1 text-xs">Continue in CLI</div>}
        {!item.local_execution && item.run_status && id && action && canAct && (
          <div className="mt-1">
            {action === 'Approve' ? (
              <QuietTextAction
                type="button"
                className="h-6 gap-1 px-1 text-xs font-medium underline decoration-quiet-divider-strong underline-offset-4 hover:decoration-current"
                disabled={approvingRunId !== null}
                aria-busy={approvingRunId === id}
                onClick={() => onApprove(id)}
              >
                {approvingRunId !== id && <Tick01Icon aria-hidden="true" className="size-3.5" />}
                {approvingRunId === id ? 'Approving…' : 'Approve'}
              </QuietTextAction>
            ) : (
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="h-6 px-2 text-xs"
                onClick={() => onOpenRun(id)}
              >
                {action}
              </Button>
            )}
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
      <td className="tabular-nums" title={needsYou ? 'Elapsed since the run was created' : undefined}>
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
    ['Status', 124],
    ['Agent or flow', 154],
    ['Trigger', 160],
    ...(columns.actor ? [['Started by', 134] as [string, number]] : []),
    ['Started', 85],
    [needsYou ? 'Waiting' : 'Duration', 76],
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
          className="activity-table"
          style={{ minWidth: headers.reduce((width, [, size]) => width + size, 264) }}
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
