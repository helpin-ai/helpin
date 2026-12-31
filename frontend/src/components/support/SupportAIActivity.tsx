import { AskAgentAvatar } from '@/components/agents/AskAgentAvatar';
import { useState, type ReactNode } from 'react';
import { getSupportHandoffCard, type AIActivity, type SupportHandoffCard } from './supportAIActivityModel';
import type { SupportMessage } from '@/lib/pmTypes';
import { ArrowTurnBackwardIcon } from '@/lib/icons';
import { useSupportInboxStore } from '@/stores/supportInboxStore';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { formatTimestamp, getAvatarColor, getInitial } from './helpers';
import { CardList, CardRow, SupportAICard } from './SupportAICardParts';
import { NoteContext } from './SupportNoteOverview';
import { cardAction, restoreReplyDraft } from './supportAICardActions';

function handoffSections(content: string) {
  const match = content.match(/^AI handoff\n\nIssue\n([\s\S]*?)\n\nAlready tried \/ suggested\n([\s\S]*?)\n\nStill unresolved\n([\s\S]*?)\n\nReason for handoff\n([\s\S]*)$/);
  return match ? { issue: match[1], checked: match[2], next: match[3], reason: match[4] } : null;
}

/** Structured AI handoff: each fact once, rows only when they have content. */
function SupportHandoffCardBody({ card, conversationId, readOnly, renderMarkdown }: { card: SupportHandoffCard; conversationId: string; readOnly: boolean; renderMarkdown: (text: string) => ReactNode }) {
  const askAgentWithDraft = useSupportInboxStore((state) => state.askAgentWithDraft);
  const checked = (card.checked ?? []).filter((check) => check.source || check.finding);
  const openQuestions = card.open_questions ?? [];
  const unavailable = card.unavailable_data ?? [];
  const heldReply = card.held_reply?.trim() ?? '';
  const docsGap = card.help_article_gap?.trim() ?? '';
  const applyReply = () => restoreReplyDraft(conversationId, heldReply);
  const askToUpdateDocs = () => askAgentWithDraft(conversationId, `Update our help articles so they cover this: ${docsGap}. Use this conversation, including our reply to the customer, as the source.`);
  const details = (
    <dl>
      <CardRow label="Reason">{renderMarkdown(card.reason)}</CardRow>
      {checked.length > 0 ? <CardRow label="AI checked">
        <ul className="space-y-1">{checked.map((check, index) => <li key={index}>
          {renderMarkdown([check.source, check.finding].filter(Boolean).join(': '))}
        </li>)}</ul>
      </CardRow> : card.nothing_checked && !card.overview ? <CardRow label="AI checked">Nothing.</CardRow> : null}
      {openQuestions.length > 0 && <CardRow label="Open question"><CardList items={openQuestions} renderMarkdown={renderMarkdown} /></CardRow>}
      {unavailable.length > 0 && <CardRow label="Couldn't check"><CardList items={unavailable} renderMarkdown={renderMarkdown} /></CardRow>}
    </dl>
  );
  return <div className="text-sm leading-normal [overflow-wrap:anywhere]">
    {card.overview ? <>
      <NoteContext overview={card.overview} summary={card.issue} />
      <details className="mt-2">
        <summary className="mb-1.5 w-fit cursor-pointer rounded-sm text-xs font-medium text-muted-foreground hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring">View details</summary>
        {details}
      </details>
    </> : <>
      {card.issue && <div className="mb-2 text-body">{renderMarkdown(card.issue)}</div>}
      {details}
    </>}
    {(heldReply || docsGap) && <div className="mt-3">
      {!card.overview?.next_step && <h3 className="mb-1 text-sm font-semibold">Next steps</h3>}
      <dl className={card.overview?.next_step ? 'border-t pt-2.5' : undefined}>
        {heldReply && <CardRow label="Draft reply">
          <div className="line-clamp-2">{renderMarkdown(heldReply)}</div>
          {!readOnly && <button type="button" onClick={applyReply} className={cardAction}><ArrowTurnBackwardIcon className="h-3.5 w-3.5" />Use this reply</button>}
        </CardRow>}
        {docsGap && <CardRow label="Docs">
          {renderMarkdown(docsGap)}
          {!readOnly && <button type="button" onClick={askToUpdateDocs} className={cardAction}><AskAgentAvatar plateStyle="solid" radius={50} className="h-3.5 w-3.5 shrink-0" />Ask Agent to update docs</button>}
        </CardRow>}
      </dl>
    </div>}
  </div>;
}

export function SupportAIActivity({ message, activity, teammateName, avatarUrl, renderMarkdown, readOnly = false, folded = false }: {
  message: SupportMessage;
  activity: AIActivity;
  teammateName?: string;
  avatarUrl?: string;
  renderMarkdown: (text: string) => ReactNode;
  readOnly?: boolean;
  /** Older handoffs fold to one line once a newer one exists. */
  folded?: boolean;
}) {
  const [expanded, setExpanded] = useState(false);
  const storedName = message.sender_display_name === 'AI control' ? undefined : message.sender_display_name;
  const name = (storedName || teammateName)?.trim();
  const actor = !name || name === 'A teammate' ? 'A teammate' : name.split(/\s+/)[0];
  const details = (label: string) => (
    <details className="mt-2 text-xs text-muted-foreground">
      <summary className="w-fit cursor-pointer rounded-sm font-medium hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring">{label}</summary>
      <div className="mt-2 text-sm leading-relaxed">{renderMarkdown(message.content)}</div>
    </details>
  );

  if (activity !== 'handoff') {
    return <div className="my-5 text-xs text-muted-foreground" data-support-ai-activity>
      <div className="flex items-center justify-center">
        <Tooltip>
          <TooltipTrigger asChild>
            <div data-support-system-callout tabIndex={0} className="flex min-w-0 max-w-full items-center gap-2 rounded-full px-3 py-1 [overflow-wrap:anywhere] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring">
              {avatarUrl ? (
                <img src={avatarUrl} alt={name || actor} className="h-5 w-5 shrink-0 rounded-full object-cover" />
              ) : (
                <div aria-label={name || actor} className={`flex h-5 w-5 shrink-0 items-center justify-center rounded-full text-[9px] font-semibold leading-none ${getAvatarColor(message.sender_user_id || name || actor)}`}>
                  {getInitial(name || actor)}
                </div>
              )}
              <span className="min-w-0">{actor} {activity === 'pause' ? <strong className="font-semibold">Paused AI</strong> : 'returned the conversation to AI'}.</span>
            </div>
          </TooltipTrigger>
          <TooltipContent side="top"><div className="text-xs">{formatTimestamp(message.created_at)}</div></TooltipContent>
        </Tooltip>
      </div>
      {activity === 'return' && <p className="mt-1 text-center">AI will respond to the next customer message.</p>}
      {message.message_type === 'note' && activity === 'pause' && <div className="mx-auto max-w-lg">{details('View original note')}</div>}
      {activity === 'return' && message.content.includes('customer requested a human') && <p className="mt-1 text-center">Confirmed despite the customer’s request for a human.</p>}
    </div>;
  }

  const card = getSupportHandoffCard(message);
  const sections = card ? null : handoffSections(message.content);
  return <SupportAICard kind="handoff" title="AI handoff" timestamp={message.created_at} folded={folded} overview={card?.overview} summary={card ? card.issue || card.reason : sections?.issue}>
    {card ? <SupportHandoffCardBody card={card} conversationId={message.conversation_id} readOnly={readOnly} renderMarkdown={renderMarkdown} /> : sections ? <div className="text-sm leading-normal [overflow-wrap:anywhere]">
      <div className={expanded ? 'text-body' : 'line-clamp-2 text-body'}>{renderMarkdown(sections.issue)}</div>
      <details className="mt-2 text-xs text-muted-foreground" onToggle={event => setExpanded(event.currentTarget.open)}>
        <summary className="w-fit cursor-pointer rounded-sm font-medium hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring">View details</summary>
        <dl className="mt-2 space-y-2 text-sm leading-normal text-foreground">
          {sections.checked !== 'No attempted steps recorded.' && <div><dt className="text-xs font-medium text-muted-foreground">What AI checked / suggested</dt><dd>{renderMarkdown(sections.checked)}</dd></div>}
          <div><dt className="text-xs font-medium text-muted-foreground">Still unresolved</dt><dd>{renderMarkdown(sections.next)}</dd></div>
          <div><dt className="text-xs font-medium text-muted-foreground">Reason for handoff</dt><dd>{renderMarkdown(sections.reason)}</dd></div>
        </dl>
      </details>
    </div> : <div className="text-body">{renderMarkdown(message.content)}</div>}
  </SupportAICard>;
}
