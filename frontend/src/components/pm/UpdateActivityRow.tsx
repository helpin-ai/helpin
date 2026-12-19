import type { ReactNode } from 'react';

import { ArrowRight01Icon } from '@/lib/icons';
import { ClientSourceLabel } from '@/components/ClientSourceLabel';
import { AgentAvatar } from '@/components/agents/AgentAvatar';
import { UserAvatar } from '@/components/pm/UserAvatar';
import { compactUpdateTime } from '@/components/pm/updateActivityTime';
import type { AgentPresetKey } from '@/lib/pmTypes';

export interface UpdateActivityActor {
  email?: string;
  full_name: string;
  avatar_url?: string | null;
  avatar_style?: string | null;
  avatar_seed?: string | null;
  avatar_background_mode?: string | null;
  avatar_background_color?: string | null;
}

interface UpdateActivityAgent {
  name: string;
  presetKey?: AgentPresetKey;
}

interface UpdateActivityRowProps {
  label: string;
  occurredAt: string;
  emphasizedValues?: string[];
  detail?: string;
  clientName?: unknown;
  source?: ReactNode;
  humanActor?: UpdateActivityActor;
  agent?: UpdateActivityAgent;
  fallbackIcon?: ReactNode;
  actionLabel?: string;
  onClick?: () => void;
}

function escapeRegExp(value: string) {
  return value.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
}

export function EmphasizedActivityLabel({ label, values = [] }: { label: string; values?: string[] }) {
  const emphasizedValues = [...new Set(values.map((value) => value.trim()).filter((value) => value && value !== 'Agent'))]
    .sort((left, right) => right.length - left.length);
  const separator = ' → ';
  if (emphasizedValues.length === 0 && !label.includes(separator)) return label;

  const valueSet = new Set(emphasizedValues);
  const parts = label.split(new RegExp(`(${[...emphasizedValues.map(value => `(?<![\\p{L}\\p{N}])${escapeRegExp(value)}(?![\\p{L}\\p{N}])`), escapeRegExp(separator)].join('|')})`, 'gu'));
  return parts.map((part, index) => {
    if (part === separator) {
      return <span key={index}> <span className="inline-flex h-[1lh] items-center align-top">
        <span aria-hidden="true"><ArrowRight01Icon className="size-3" /></span>
        <span className="sr-only">→</span>
      </span> </span>;
    }
    return valueSet.has(part) ? <strong key={index} className="font-semibold text-foreground">{part}</strong> : part;
  });
}

export function UpdateActivityRow({
  label,
  occurredAt,
  emphasizedValues = [],
  detail,
  clientName,
  source,
  humanActor,
  agent,
  fallbackIcon,
  actionLabel,
  onClick,
}: UpdateActivityRowProps) {
  const humanActorName = humanActor?.full_name?.trim() || humanActor?.email?.trim() || '';
  const rowClassName = 'flex w-full items-center gap-3 px-2 py-3 text-left text-sm transition-colors';
  const content = (
    <>
      <span aria-hidden="true" className="flex h-6 w-6 shrink-0 items-center justify-center">
        {humanActor ? (
          <UserAvatar
            name={humanActorName}
            avatarUrl={humanActor.avatar_url}
            avatarStyle={humanActor.avatar_style}
            avatarSeed={humanActor.avatar_seed}
            avatarBackgroundMode={humanActor.avatar_background_mode}
            avatarBackgroundColor={humanActor.avatar_background_color}
            className="h-4 w-4"
            fallbackClassName="text-[7px]"
          />
        ) : agent ? (
          <AgentAvatar
            name={agent.name}
            presetKey={agent.presetKey}
            className="h-5 w-5 rounded-none border-0 bg-transparent shadow-none"
            genericBare
          />
        ) : (
          <span className="flex h-6 w-6 items-center justify-center rounded-full bg-muted text-muted-foreground">
            {fallbackIcon ?? <span className="h-1.5 w-1.5 rounded-full bg-current" />}
          </span>
        )}
      </span>
      <span className="min-w-0 flex-1 break-words text-foreground/70">
        <EmphasizedActivityLabel label={label} values={emphasizedValues} />
        {detail ? <span className="text-muted-foreground"> — {detail}</span> : null}
        {typeof clientName === 'string' && clientName && <> <ClientSourceLabel name={clientName} /></>}
        {source && <span className="relative ml-1.5 inline-flex items-center align-middle whitespace-nowrap">{source}</span>}
      </span>
      {actionLabel ? <span className="shrink-0 text-xs text-muted-foreground">{actionLabel}</span> : null}
      <time dateTime={occurredAt} title={new Date(occurredAt).toLocaleString()} className="w-16 shrink-0 whitespace-nowrap text-right text-xs text-muted-foreground">
        {compactUpdateTime(occurredAt)}
      </time>
    </>
  );

  // Keep the source link and the row's action as separate keyboard targets.
  if (onClick && source) {
    return (
      <div className={`${rowClassName} relative hover:bg-muted/30`}>
        <button type="button" className="absolute inset-0 focus-visible:outline-2 focus-visible:outline-ring"
          aria-label={actionLabel ? `${label} ${actionLabel}` : label} onClick={onClick} />
        {content}
      </div>
    );
  }
  return onClick ? (
    <button type="button" className={`${rowClassName} hover:bg-muted/30 focus-visible:outline-2 focus-visible:outline-ring`} onClick={onClick}>
      {content}
    </button>
  ) : <div className={rowClassName}>{content}</div>;
}
