import { ComponentChildren, Fragment, FunctionComponent } from 'preact';
import { useRef, useLayoutEffect, useState } from 'preact/hooks';
import type { Message, WidgetConfig } from '../types';
import { MessageBubble } from './MessageBubble';
import { compareMessageOrder } from '@helpin-ai/shared';

interface MessageListProps {
  messages: Message[];
  followUp?: ComponentChildren;
  followUpMessageId?: string;
  followUpStartedAt?: string;
  showDateSeparators?: boolean;
  config?: WidgetConfig;
  onImageClick?: (src: string, alt: string) => void;
  onAnswerFeedback?: (messageId: string, helpful: boolean) => Promise<boolean>;
}

type MessageListSnapshot = {
  count: number;
  lastKey: string | null;
  lastContent: string;
  lastWasStreaming: boolean;
  hasFollowUp: boolean;
};

export const MessageList: FunctionComponent<MessageListProps> = ({
  messages: allMessages,
  followUp,
  followUpMessageId,
  followUpStartedAt,
  showDateSeparators = true,
  config,
  onImageClick,
  onAnswerFeedback,
}) => {
  const messages = allMessages.filter(message => !message.isInternal
    && (!message.systemEventType || ['teammate_joined', 'delayed_team_reply'].includes(message.systemEventType)))
    .sort((a, b) => compareMessageOrder(a.createdAt, a.id, b.createdAt, b.id));
  // Delayed notices have a message ID. For ordinary handoffs, use the public
  // reply or the visitor's last message at handoff if no reply was posted.
  const handoffTime = Date.parse(followUpStartedAt || '');
  const anchorKey = useRef<string>();
  const followUpAnchor = followUp && (
    messages.find(message => message.id === followUpMessageId)
    || messages.find(message => (message.clientId || message.id) === anchorKey.current)
    || [...messages].reverse().find(message => {
      if (message.id === '__intro__' || message.systemEventType === 'teammate_joined') return false;
      return message.role === 'ai' || message.role === 'system' || Date.parse(message.createdAt) <= handoffTime;
    }) || messages.find(message => message.id !== '__intro__') || messages[0]
  );
  useLayoutEffect(() => {
    anchorKey.current = followUpAnchor ? followUpAnchor.clientId || followUpAnchor.id : undefined;
  }, [followUpAnchor]);
  const listRef = useRef<HTMLDivElement>(null);
  const isInitialMount = useRef(true);
  const isNearBottomRef = useRef(true);
  const previousMessagesRef = useRef<MessageListSnapshot | null>(null);
  const [showJumpToLatest, setShowJumpToLatest] = useState(false);
  let hasCustomerQuestion = false;
  let latestFeedbackMessageId: string | null = null;
  for (const message of messages) {
    if (message.role === 'customer' && message.content.trim().length > 0) {
      hasCustomerQuestion = true;
      latestFeedbackMessageId = null;
      continue;
    }
    if (
      hasCustomerQuestion
      && message.role === 'ai'
      && message.content.trim().length > 0
      && !message.isStreaming
      && !message.systemEventType
      && message.aiReplyKind === 'answer'
    ) {
      latestFeedbackMessageId = message.id;
    }
  }

  const scrollToLatest = () => {
    const el = listRef.current;
    if (!el) return;
    el.scrollTop = el.scrollHeight;
    isNearBottomRef.current = true;
    setShowJumpToLatest(false);
  };

  const handleScroll = () => {
    const el = listRef.current;
    if (!el) return;
    const isNearBottom = el.scrollHeight - el.scrollTop - el.clientHeight < 100;
    isNearBottomRef.current = isNearBottom;
    if (isNearBottom) setShowJumpToLatest(false);
  };

  useLayoutEffect(() => {
    const lastMessage = messages.length > 0 ? messages[messages.length - 1] : undefined;
    const lastKey = lastMessage ? lastMessage.clientId || lastMessage.id : null;
    const currentSnapshot: MessageListSnapshot = {
      count: messages.length,
      hasFollowUp: Boolean(followUp),
      lastKey,
      lastContent: lastMessage?.content || '',
      lastWasStreaming: Boolean(lastMessage?.isStreaming),
    };
    const previousSnapshot = previousMessagesRef.current;
    previousMessagesRef.current = currentSnapshot;

    if (!listRef.current) return;
    if (isInitialMount.current) {
      scrollToLatest();
      isInitialMount.current = false;
      return;
    }

    const messageWasAppended = Boolean(
      previousSnapshot
      && (currentSnapshot.count > previousSnapshot.count || currentSnapshot.lastKey !== previousSnapshot.lastKey),
    );
    const streamingReplyAdvanced = Boolean(
      previousSnapshot
      && currentSnapshot.lastKey === previousSnapshot.lastKey
      && (currentSnapshot.lastWasStreaming || previousSnapshot.lastWasStreaming)
      && currentSnapshot.lastContent !== previousSnapshot.lastContent,
    );
    const visitorJustSent = messageWasAppended
      && lastMessage?.role === 'customer'
      && lastMessage.deliveryStatus === 'sending';

    // Reconciliation only changes the server id and delivery state of the same
    // keyed bubble. It should not move the thread a second time.
    const followUpAppeared = currentSnapshot.hasFollowUp && !previousSnapshot?.hasFollowUp;
    if (!messageWasAppended && !streamingReplyAdvanced && !followUpAppeared) return;
    if (visitorJustSent || isNearBottomRef.current) {
      scrollToLatest();
    } else if (messageWasAppended) {
      setShowJumpToLatest(true);
    }
  }, [messages, followUp]);

  const formatDate = (dateStr: string) => {
    const date = new Date(dateStr);
    const today = new Date();
    const yesterday = new Date(today);
    yesterday.setDate(yesterday.getDate() - 1);

    if (date.toDateString() === today.toDateString()) {
      return 'Today';
    } else if (date.toDateString() === yesterday.toDateString()) {
      return 'Yesterday';
    }
    return date.toLocaleDateString(undefined, {
      weekday: 'long',
      day: 'numeric',
      month: 'long',
    });
  };

  const getDateSeparator = (dateStr: string, idx: number): string | null => {
    if (!showDateSeparators) return null;
    if (idx === 0) return formatDate(dateStr);
    const prevDate = new Date(messages[idx - 1].createdAt);
    const currDate = new Date(dateStr);
    if (prevDate.toDateString() !== currDate.toDateString()) {
      return formatDate(dateStr);
    }
    return null;
  };

  const getSenderGroupKey = (message: Message): string => {
    if (message.role === 'customer') {
      return 'customer';
    }
    // teammate_joined renders as the flat pill — a distinct
    // layout with no bubble header. Force it into its own group so the
    // following reply shows its full sender header instead of collapsing
    // into the pill's "group".
    if (message.role === 'system' && message.systemEventType === 'teammate_joined') {
      return `pill:${message.id}`;
    }
    if (message.role === 'system' && !message.senderName && !message.senderAvatar) {
      return 'system';
    }
    if (message.role === 'ai' || (message.role === 'system' && message.senderName === 'Helpin AI')) {
      return `incoming:ai:${config?.aiDisplayName?.trim() || 'Helpin AI'}`;
    }
    return `incoming:${message.senderName || config?.workspaceName || 'Support Agent'}`;
  };

  const rows = messages.map((message, idx) => {
    const dateSeparator = getDateSeparator(message.createdAt, idx);
    // Consecutive = same sender identity for incoming messages.
    const prev = idx > 0 ? messages[idx - 1] : null;
    const isFirstInGroup = !prev
      || getSenderGroupKey(prev) !== getSenderGroupKey(message)
      || !!dateSeparator;
    return (
      <div key={`message-${message.clientId || message.id}`}>
        {dateSeparator && (
          <div className="helpin-date-separator">
            <span>{dateSeparator}</span>
          </div>
        )}
        <MessageBubble
          message={message}
          config={config}
          isFirstInGroup={isFirstInGroup}
          onImageClick={onImageClick}
          onAnswerFeedback={message.id === latestFeedbackMessageId ? onAnswerFeedback : undefined}
        />
      </div>
    );
  });
  // Keep the form mounted when a delayed notice becomes its new anchor.
  if (followUp) {
    const index = followUpAnchor ? messages.indexOf(followUpAnchor) + 1 : rows.length;
    rows.splice(index, 0, <Fragment key="follow-up">{followUp}</Fragment>);
  }

  return (
    <div className="helpin-message-list-shell">
      <div
        className="helpin-message-list helpin-message-list--smooth-enter"
        ref={listRef}
        role="list"
        aria-label="Messages"
        onScroll={handleScroll}
      >
        {rows}
      </div>
      {showJumpToLatest && (
        <button type="button" className="helpin-jump-to-latest" onClick={scrollToLatest}>
          <span aria-hidden="true">↓</span>
          Jump to latest
        </button>
      )}
    </div>
  );
};
