import { FunctionComponent } from 'preact';
import type { Conversation } from '../types';
import { timeAgo } from '../utils';

interface ConversationItemProps {
  conversation: Conversation;
  /** Shown when no teammate has joined: the workspace or AI name. */
  fallbackName: string;
  onSelect: (conversationId: string) => void;
}

/** One flat conversation row: who and when on top, the last message below. */
export const ConversationItem: FunctionComponent<ConversationItemProps> = ({ conversation, fallbackName, onSelect }) => {
  const name = conversation.activeTeammate?.name || fallbackName;
  const avatarUrl = conversation.activeTeammate?.avatarUrl;
  const unread = conversation.unreadCount ?? 0;
  return (
    <button
      type="button"
      className={`helpin-conversation-item${unread ? ' helpin-conversation-item--unread' : ''}`}
      onClick={() => onSelect(conversation.id)}
    >
      {avatarUrl ? (
        <img src={avatarUrl} alt="" className="helpin-conversation-item-avatar-img" />
      ) : (
        <span className="helpin-conversation-item-avatar" aria-hidden="true">{name.charAt(0).toUpperCase()}</span>
      )}
      <span className="helpin-conversation-item-content">
        <span className="helpin-conversation-item-top">
          <span className="helpin-conversation-item-name">{name}</span>
          {conversation.lastMessageAt && (
            <span className="helpin-conversation-item-time">{timeAgo(conversation.lastMessageAt)}</span>
          )}
        </span>
        <span className="helpin-conversation-item-bottom">
          <span className="helpin-conversation-item-preview">
            {conversation.lastMessage || conversation.subject || 'Untitled conversation'}
          </span>
          {unread > 0 && (
            <span className="helpin-conversation-item-unread" aria-label={`${unread} unread`} />
          )}
        </span>
      </span>
    </button>
  );
};
