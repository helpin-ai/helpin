import { FunctionComponent } from 'preact';
import type { Message, WidgetConfig } from '../types';
import { MessageList } from './MessageList';
import { ComposeBar } from './ComposeBar';
import { TypingIndicator } from './TypingIndicator';
import { SpecialNoticeBanner } from './SpecialNoticeBanner';
import { MessageSquareIcon, CircleHelpIcon, XIcon } from './icons';

/** Same header as the conversation list and Help: centred title, plain close on the right. */
const MessagesHeader: FunctionComponent<{ onClose?: () => void }> = ({ onClose }) => (
  <div className="helpin-conversations-header">
    <div className="helpin-conversations-header-spacer" />
    <span className="helpin-conversations-title">Messages</span>
    {onClose ? (
      <button className="helpin-window-close-inline" onClick={onClose} aria-label="Close">
        <XIcon size={18} />
      </button>
    ) : (
      <div className="helpin-conversations-header-spacer" />
    )}
  </div>
);

interface MessagesViewProps {
  config: WidgetConfig;
  messages: Message[];
  onSendMessage: (content: string) => void;
  onStartConversation: () => void;
  isTyping?: boolean;
  hasConversation: boolean;
  connectionStatus?: 'idle' | 'connecting' | 'connected' | 'disconnected' | 'failed';
  onClose?: () => void;
}

export const MessagesView: FunctionComponent<MessagesViewProps> = ({
  config,
  messages,
  onSendMessage,
  onStartConversation,
  isTyping = false,
  hasConversation,
  connectionStatus = 'connected',
  onClose,
}) => {
  const composeDisabled = connectionStatus === 'connecting' || connectionStatus === 'disconnected' || connectionStatus === 'failed';
  const composePlaceholder = connectionStatus === 'failed'
    ? 'Offline. Reconnecting in the background...'
    : connectionStatus === 'disconnected'
      ? 'Connection lost. Reconnecting...'
      : connectionStatus === 'connecting'
        ? 'Connecting to support...'
        : 'Ask a question...';

  if (!hasConversation || messages.length === 0) {
    return (
      <div className="helpin-messages-view helpin-view-enter">
        <MessagesHeader onClose={onClose} />
        <SpecialNoticeBanner text={config.availability?.specialNoticeText} workspaceId={config.workspaceId} />
        <div className="helpin-messages-empty">
          <MessageSquareIcon size={48} class="helpin-messages-empty-icon" />
          <h3 className="helpin-messages-empty-title">No messages</h3>
          <p className="helpin-messages-empty-desc">Messages from the team will be shown here</p>
        </div>
        <div className="helpin-messages-ask-container">
          <button className="helpin-messages-ask-btn" onClick={onStartConversation}>
            <span>Ask a question</span>
            <CircleHelpIcon size={18} />
          </button>
        </div>
      </div>
    );
  }

  return (
    <div className="helpin-messages-view helpin-view-enter">
      <MessagesHeader onClose={onClose} />
      <SpecialNoticeBanner text={config.availability?.specialNoticeText} workspaceId={config.workspaceId} />
      <div className="helpin-messages-thread">
        <MessageList messages={messages} />
        {isTyping && <TypingIndicator />}
      </div>
      <ComposeBar
        onSend={onSendMessage}
        showBranding={config.branding?.showBranding ?? true}
        disabled={composeDisabled}
        placeholder={composePlaceholder}
        workspaceId={config.workspaceId}
        workspaceName={config.workspaceName}
      />
    </div>
  );
};
