import { useEffect, type ReactNode } from 'react';
import Markdown from 'react-markdown';
import remarkGfm from 'remark-gfm';
import { toast } from 'sonner';
import { AskAgentAvatar } from '@/components/agents/AskAgentAvatar';
import { QuietIconAction } from '@/components/design-system/quiet';
import { QuickTooltip } from '@/components/ui/quick-tooltip';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { useCopyToClipboard } from '@/hooks/useCopyToClipboard';
import { ArrowRight01Icon, ArrowTurnBackwardIcon, CheckmarkCircle02Icon, Copy01Icon } from '@/lib/icons';
import { formatThreadTime, formatTimestamp } from './helpers';
import { cardAction, restoreReplyDraft } from './supportAICardActions';
import type { SupportNoteOverview } from './supportAIActivityModel';
import { NoteHeadline } from './SupportNoteOverview';

const cardRow = 'grid grid-cols-[5.5rem_minmax(0,1fr)] items-baseline gap-x-2.5 border-t py-2 first:border-t-0 first:pt-0';
const cardFrame = 'w-full min-w-0 max-w-xl rounded-lg border px-3 [overflow-wrap:anywhere]';
const cardKinds = {
  note: { label: 'AI internal note', attributes: { 'data-support-internal-note': '', 'data-support-ai-note': '' } },
  handoff: { label: 'AI handoff summary', attributes: { 'data-support-ai-handoff': '' } },
  'code-check': { label: 'Code check', attributes: { 'data-support-code-check': '' } },
};

export function CardRow({ label, children }: { label: string; children: ReactNode }) {
  return <div className={cardRow}>
    <dt className="text-xs text-muted-foreground">{label}</dt>
    <dd className="min-w-0">{children}</dd>
  </div>;
}

export function CopyDraftReplyButton({ draft }: { draft: string }) {
  const { copy, copied, error } = useCopyToClipboard();
  useEffect(() => {
    if (error) toast.error('Could not copy the draft reply.');
  }, [error]);
  const label = copied ? 'Draft reply copied' : 'Copy draft reply';
  return <QuickTooltip label={label}>
    <QuietIconAction type="button" aria-label={label} onClick={() => copy(draft)} className="size-6 shrink-0 p-1">
      {copied ? <CheckmarkCircle02Icon className="size-3.5 text-quiet-positive" /> : <Copy01Icon className="size-3.5" />}
    </QuietIconAction>
  </QuickTooltip>;
}

export function DraftReplyRow({ draft, conversationId, readOnly, renderMarkdown }: {
  draft: string;
  conversationId: string;
  readOnly: boolean;
  renderMarkdown: (text: string) => ReactNode;
}) {
  return <CardRow label="Draft reply">
    <div className="flex items-start gap-2">
      <div className="line-clamp-2 min-w-0 flex-1">{renderMarkdown(draft)}</div>
      <CopyDraftReplyButton draft={draft} />
    </div>
    {!readOnly && <button type="button" onClick={() => restoreReplyDraft(conversationId, draft)} className={cardAction}>
      <ArrowTurnBackwardIcon className="size-3.5" />Use this reply
    </button>}
  </CardRow>;
}

export function CardList({ items, renderMarkdown }: { items: string[]; renderMarkdown: (text: string) => ReactNode }) {
  return items.length === 1 ? <>{renderMarkdown(items[0])}</> : <ul className="space-y-1">{items.map((item, index) => <li key={index}>{renderMarkdown(item)}</li>)}</ul>;
}

/**
 * Shared frame for AI cards in the thread. Older cards fold to one line that
 * opens to the full card.
 */
export function SupportAICard({ kind, title, timestamp, folded = false, summary, overview, actions, timeHint, children }: {
  kind: keyof typeof cardKinds;
  title: string;
  timestamp: string;
  folded?: boolean;
  summary?: string;
  overview?: SupportNoteOverview;
  actions?: ReactNode;
  timeHint?: ReactNode;
  children: ReactNode;
}) {
  const { label, attributes } = cardKinds[kind];
  const time = <time dateTime={timestamp} title={formatTimestamp(timestamp)} tabIndex={timeHint ? 0 : undefined}
    className="shrink-0 whitespace-nowrap rounded-sm text-[11px] leading-[1.375rem] tabular-nums text-muted-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring">
    {formatThreadTime(timestamp)}
  </time>;
  const header = <>
    {folded && <ArrowRight01Icon className="mt-1 size-3.5 shrink-0 text-muted-foreground group-open/card:rotate-90" aria-hidden="true" />}
    <AskAgentAvatar plateStyle="solid" radius={50} className="mt-px size-5 shrink-0" />
    <NoteHeadline overview={overview ?? { headline: title }} folded={folded} />
    {folded && !overview && summary && (
      <span className="min-w-0 flex-1 truncate text-xs leading-[1.375rem] text-muted-foreground group-open/card:hidden"><Markdown remarkPlugins={[remarkGfm]} allowedElements={[]} unwrapDisallowed skipHtml>{summary}</Markdown></span>
    )}
    <span className="ml-auto flex shrink-0 items-center gap-1">
      {actions}
      {timeHint ? <Tooltip>
        <TooltipTrigger asChild>{time}</TooltipTrigger>
        <TooltipContent side="top">{timeHint}</TooltipContent>
      </Tooltip> : time}
    </span>
  </>;
  // Centered like other system events: the system posts these cards, nobody sends them.
  const tone = overview?.warning
    ? 'border-red-200 bg-red-50 dark:border-red-400/30 dark:bg-red-950/30'
    : 'border-amber-200/70 bg-amber-50/60 dark:border-[oklch(0.38_0.07_75)] dark:bg-[oklch(0.24_0.025_75)]';
  const frame = `${cardFrame} ${tone}`;
  return <div className="my-4 flex justify-center" {...attributes}>
    {folded ? (
      <details aria-label={label} className={`${frame} group/card py-2`}>
        <summary className="flex cursor-pointer list-none items-start gap-2 rounded-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring [&::-webkit-details-marker]:hidden">{header}</summary>
        <div className="mt-2">{children}</div>
      </details>
    ) : (
      <section aria-label={label} className={`${frame} group/message py-3`}>
        <div className="mb-2 flex items-start gap-2">{header}</div>
        {children}
      </section>
    )}
  </div>;
}
