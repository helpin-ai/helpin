import { FunctionComponent } from 'preact';
import type { Conversation, WidgetConfig } from '../types';
import { MessageSquareIcon, XIcon, SendIcon } from './icons';
import { ConversationItem } from './ConversationItem';

interface ConversationListViewProps {
  config: WidgetConfig;
  conversations: Conversation[];
  onSelectConversation: (conversationId: string) => void;
  onStartConversation: () => void;
  onClose?: () => void;
}

export const ConversationListView: FunctionComponent<ConversationListViewProps> = ({
  config,
  conversations,
  onSelectConversation,
  onStartConversation,
  onClose,
}) => {
  const brandColor = config.branding?.primaryColor || '#6366f1';
  const companyName = config.workspaceName || 'Support';
  const ctaStyle = {
    backgroundColor: brandColor,
    borderColor: brandColor,
    color: '#ffffff',
  } as Record<string, string>;

  if (conversations.length === 0) {
    return (
      <div className="helpin-conversations-view helpin-view-enter">
        <div className="helpin-conversations-header">
          <div className="helpin-conversations-header-spacer" />
          <span className="helpin-conversations-title">Messages</span>
          {onClose && (
            <button className="helpin-window-close-inline" onClick={onClose} aria-label="Close">
              <XIcon size={18} />
            </button>
          )}
        </div>
        <div className="helpin-conversations-empty">
          <MessageSquareIcon size={48} class="helpin-conversations-empty-icon" />
          <h3 className="helpin-conversations-empty-title">No conversations yet</h3>
          <p className="helpin-conversations-empty-desc">Start a conversation and we'll get back to you</p>
        </div>
        <div className="helpin-conversations-new-container">
          <button
            className="helpin-conversations-new-btn"
            onClick={onStartConversation}
            style={ctaStyle}
          >
            <span>Send us a message</span>
            <SendIcon size={16} />
          </button>
        </div>
      </div>
    );
  }

  return (
    <div className="helpin-conversations-view helpin-view-enter">
      <div className="helpin-conversations-header">
        <div className="helpin-conversations-header-spacer" />
        <span className="helpin-conversations-title">Messages</span>
        {onClose && (
          <button className="helpin-window-close-inline" onClick={onClose} aria-label="Close">
            <XIcon size={18} />
          </button>
        )}
      </div>
      <div className="helpin-conversations-list helpin-stagger-list">
        {conversations.map((conv) => (
          <ConversationItem key={conv.id} conversation={conv} fallbackName={companyName} onSelect={onSelectConversation} />
        ))}
      </div>
      <div className="helpin-conversations-new-container">
        <button
          className="helpin-conversations-new-btn"
          onClick={onStartConversation}
          style={ctaStyle}
        >
          <span>Send us a message</span>
          <SendIcon size={16} />
        </button>
      </div>
    </div>
  );
};
