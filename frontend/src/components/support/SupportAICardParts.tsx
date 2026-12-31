import type { ReactNode } from 'react';
import Markdown from 'react-markdown';
import remarkGfm from 'remark-gfm';
import { AskAgentAvatar } from '@/components/agents/AskAgentAvatar';
import { formatMessageTime, formatTimestamp } from './helpers';
import type { SupportNoteOverview } from './supportAIActivityModel';
import { NoteHeadline } from './SupportNoteOverview';

const cardRow = 'grid grid-cols-[5.5rem_minmax(0,1fr)] items-baseline gap-x-2.5 border-t border-amber-200/60 py-2 first:border-t-0 first:pt-0 dark:border-amber-900/40';
const cardFrame = 'w-full min-w-0 max-w-xl rounded-lg border p-3';

export function CardRow({ label, children }: { label: string; children: ReactNode }) {
  return <div className={cardRow}>
    <dt className="text-xs text-muted-foreground">{label}</dt>
    <dd className="min-w-0">{children}</dd>
  </div>;
}

export function CardList({ items, renderMarkdown }: { items: string[]; renderMarkdown: (text: string) => ReactNode }) {
  return items.length === 1 ? <>{renderMarkdown(items[0])}</> : <ul className="space-y-1">{items.map((item, index) => <li key={index}>{renderMarkdown(item)}</li>)}</ul>;
}

/**
 * Shared frame for AI cards in the thread. Older cards fold to one line that
 * opens to the full card.
 */
export function SupportAICard({ kind, title, timestamp, folded = false, summary, overview, children }: {
  kind: 'handoff' | 'code-check';
  title: string;
  timestamp: string;
  folded?: boolean;
  summary?: string;
  overview?: SupportNoteOverview;
  children: ReactNode;
}) {
  const label = kind === 'handoff' ? 'AI handoff summary' : 'Code check';
  const dataAttributes = kind === 'handoff' ? { 'data-support-ai-handoff': '' } : { 'data-support-code-check': '' };
  const header = <>
    <AskAgentAvatar plateStyle="solid" radius={50} className="h-5 w-5 shrink-0" />
    {overview ? <NoteHeadline overview={overview} /> : <>
      <span className="shrink-0 text-xs font-semibold">{title}</span>
      {folded && summary
        ? <span className="min-w-0 truncate text-xs text-muted-foreground"><Markdown remarkPlugins={[remarkGfm]} allowedElements={[]} unwrapDisallowed skipHtml>{summary}</Markdown></span>
        : <span className="text-[11px] text-muted-foreground">Team only</span>}
    </>}
    <time dateTime={timestamp} title={formatTimestamp(timestamp)} className="ml-auto shrink-0 text-[11px] text-muted-foreground">{formatMessageTime(timestamp)}</time>
  </>;
  // Centered like other system events: the system posts these cards, nobody sends them.
  const tone = overview?.warning
    ? 'border-red-200 bg-red-50 dark:border-red-400/30 dark:bg-red-950/30'
    : 'border-amber-200/70 bg-amber-50/60 dark:border-[oklch(0.38_0.07_75)] dark:bg-[oklch(0.24_0.025_75)]';
  const frame = `${cardFrame} ${tone}`;
  return <div className="my-4 flex justify-center" {...dataAttributes}>
    {folded ? (
      <details aria-label={label} className={`${frame} group py-2`}>
        <summary className="flex cursor-pointer list-none items-center gap-2 rounded-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring [&::-webkit-details-marker]:hidden">{header}</summary>
        <div className="mt-2">{children}</div>
      </details>
    ) : (
      <section aria-label={label} className={frame}>
        <div className="mb-2 flex items-center gap-2">{header}</div>
        {children}
      </section>
    )}
  </div>;
}
