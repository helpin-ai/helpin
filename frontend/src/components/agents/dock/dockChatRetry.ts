import {
  DOCK_ATTACHMENTS_CLOSE, DOCK_ATTACHMENTS_OPEN,
  DOCK_ATTACHMENT_ANALYSIS_CLOSE, DOCK_ATTACHMENT_ANALYSIS_OPEN,
  DOCK_PAGE_CONTEXT_CLOSE, DOCK_PAGE_CONTEXT_OPEN,
  DOCK_REFERENCES_CLOSE, DOCK_REFERENCES_OPEN,
  parseDockMediaAttachments, stripDockLeadingContext, stripDockPageContext,
  type DockEntityReference,
} from '@/lib/dockTypes';
import type { AgentRun, AgentRunMessage } from '@/lib/pmTypes';
import { findLastMatchingIndex } from './findLastMatchingIndex';

export interface DockChatRetry {
  runId: string;
  content: string;
  references: DockEntityReference[];
  pageContext?: DockEntityReference;
  attachmentIDs: string[];
}

function isReference(value: unknown): value is DockEntityReference {
  return !!value && typeof value === 'object'
    && 'entity_type' in value && typeof value.entity_type === 'string'
    && 'entity_id' in value && typeof value.entity_id === 'string';
}

// The server composes user turns with hidden context. Resubmit only user input
// and source IDs, leaving history, current permissions and analysis to the server.
export function dockChatRetry(run: AgentRun, messages: AgentRunMessage[], userId?: string): DockChatRetry | null {
  if (run.status !== 'failed' || !userId || run.output_summary?.interrupted_external_effects) return null;
  const index = findLastMatchingIndex(messages, (message) => message.role === 'user' || message.message_type === 'approval'
    || message.message_type === 'approval_request_resolution' || message.message_type === 'review_checkpoint_resolution'
    || message.message_type === 'assistant_final');
  const message = messages[index];
  if (!message || message.role !== 'user' || message.actor_user_id !== userId
    || message.run_id !== run.id || message.delivery_status !== 'sent'
    || !['prompt', 'user_reply', 'message'].includes(message.message_type)) return null;

  // Generated analysis is free text and can itself contain example tags.
  const turn = stripDockLeadingContext(message.content);
  const analysis = turn.indexOf('\n\n' + DOCK_ATTACHMENT_ANALYSIS_OPEN);
  if (analysis >= 0 && !turn.endsWith(DOCK_ATTACHMENT_ANALYSIS_CLOSE)) return null;
  const original = analysis < 0 ? turn : turn.slice(0, analysis);
  const content = stripDockPageContext(original);
  if (!content || !original.startsWith(content) || /<\/?(?:previous_conversation|child_run_result|flow_builder_instructions|page_context|references|attachments|source_attachments|attachment_analysis)>/.test(content)) return null;

  function readBlock(open: string, close: string): unknown {
    const start = original.indexOf(open);
    if (start < 0) return undefined;
    if (start !== original.lastIndexOf(open) || original.slice(start - 2, start) !== '\n\n') throw new Error('Ambiguous context');
    return JSON.parse(original.slice(start + open.length, original.indexOf(close, start)));
  }

  try {
    const pageContext = readBlock(DOCK_PAGE_CONTEXT_OPEN, DOCK_PAGE_CONTEXT_CLOSE);
    const references = readBlock(DOCK_REFERENCES_OPEN, DOCK_REFERENCES_CLOSE) ?? [];
    const files = readBlock(DOCK_ATTACHMENTS_OPEN, DOCK_ATTACHMENTS_CLOSE) ?? [];
    const attachmentIDs = parseDockMediaAttachments(original).map((file) => file.id);
    if ((pageContext !== undefined && !isReference(pageContext))
      || !Array.isArray(references) || !references.every(isReference)
      || !Array.isArray(files) || files.length !== attachmentIDs.length) return null;
    return { runId: run.id, content, references, pageContext, attachmentIDs };
  } catch {
    return null;
  }
}
