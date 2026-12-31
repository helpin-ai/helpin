import { Alert01Icon } from '@/lib/icons';
import type { SupportNoteOverview } from './supportAIActivityModel';

// Keep generated text inert, especially when it describes suspicious mail.
export function NoteHeadline({ overview, folded }: { overview: SupportNoteOverview; folded?: boolean }) {
  return <strong className={`flex min-w-0 items-start gap-1.5 text-body font-semibold [overflow-wrap:anywhere] ${overview.warning ? 'text-red-800 dark:text-red-300' : 'text-foreground'}`}>
    {overview.warning && <>
      <Alert01Icon className="mt-0.5 size-4 shrink-0" aria-hidden="true" />
      <span className="sr-only">Warning</span>
    </>}
    <bdi className={folded ? 'truncate group-open/card:whitespace-normal' : undefined}>{overview.headline}</bdi>
  </strong>;
}

export function NoteContext({ overview, summary }: { overview: SupportNoteOverview; summary?: string }) {
  const context = summary?.trim();
  return <>
    {context && context !== overview.headline && <p className="mt-1 text-body" dir="auto">{context}</p>}
    {overview.next_step && <p className="mt-1.5 text-body">
      <span className="mr-1.5 font-semibold">Next step</span>
      <bdi>{overview.next_step}</bdi>
    </p>}
  </>;
}
