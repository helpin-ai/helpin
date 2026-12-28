import type { Message } from './types/message';
import type { WidgetConfig } from './types/widget-config';

interface WidgetConversationState {
  status: string;
  flowState?: string;
  aiState?: string;
  handoffState?: string;
}

/** Used by both the contact form and the SDK's outgoing message queue. */
export function widgetEmailCollectionState(
  features: WidgetConfig['features'],
  conversation: WidgetConversationState | undefined,
  messages: Message[],
) {
  const timing = features.emailCaptureTiming ?? (features.preChatForm ? 'before_handoff' : 'never');
  const firstAIReply = messages.find(message => message.role === 'ai' && !message.isInternal
    && !message.systemEventType && !message.delayedTeamReply && message.aiReplyKind !== 'decline'
    && message.aiProgressState !== 'checking' && !message.isStreaming);
  const isFinished = ['resolved', 'closed', 'spam'].includes(conversation?.status || '')
    || ['resolved_by_human', 'resolved_by_ai'].includes(conversation?.flowState || '');
  const atHandoff = conversation?.flowState
    ? ['waiting_for_human', 'queued_for_human', 'after_hours_queue', 'assigned_to_human'].includes(conversation.flowState)
    : conversation?.aiState === 'escalated' || Boolean(conversation?.handoffState);
  const due = timing === 'after_ai_reply' ? Boolean(firstAIReply) : timing === 'before_handoff' && atHandoff && !isFinished;
  return { timing, due, firstAIReply, isFinished, atHandoff };
}
