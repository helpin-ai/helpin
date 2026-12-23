import type { VerifyWidgetEmail } from './types';
import type { UploadAttachment } from './hooks/useAttachmentUploads';
import { h, render } from 'preact';
import type { ActiveTeammate, Message, Conversation, WidgetConfig, WidgetQuickOption } from './types';
import type { WidgetView } from './components/BottomNav';
import { ChatWindow } from './components/ChatWindow';
import { WidgetLauncher } from './components/WidgetLauncher';
import { LauncherBubble } from './components/LauncherBubble';

export type {
  WidgetAdapter,
  VerifyWidgetEmail,
  WidgetVerificationView,
  Message,
  Conversation,
  ActiveTeammate,
  CustomerInfo,
  WidgetConfig,
  AiSource,
  Attachment,
  PendingAttachment,
  SystemEventType,
  AIReplyKind,
  WidgetQuickOption,
} from './types';
export { SYSTEM_EVENT_TYPES } from './types';
export { isDefaultWelcomeMessage, resolveWelcomeMessage } from './welcomeMessage';

export type { WidgetView } from './components/BottomNav';

export { ChatWindow } from './components/ChatWindow';
export { MessageList } from './components/MessageList';
export { MessageBubble } from './components/MessageBubble';
export { ComposeBar } from './components/ComposeBar';
export { WidgetHeader } from './components/WidgetHeader';
export { WidgetLauncher } from './components/WidgetLauncher';
export { PreChatForm } from './components/PreChatForm';
export { QuickReplies } from './components/QuickReplies';
export { TypingIndicator } from './components/TypingIndicator';
export { CsatRating } from './components/CsatRating';
export { StreamingText } from './components/StreamingText';
export { BottomNav } from './components/BottomNav';
export { HomeView } from './components/HomeView';
export { MessagesView } from './components/MessagesView';
export { HelpView } from './components/HelpView';
export { HelpSpaceView } from './components/HelpSpaceView';
export { HelpCollectionView } from './components/HelpCollectionView';
export { HelpArticleView } from './components/HelpArticleView';
export { ConversationView } from './components/ConversationView';
export { ConversationListView } from './components/ConversationListView';
export { ImageLightbox } from './components/ImageLightbox';
export { SpecialNoticeBanner } from './components/SpecialNoticeBanner';
export { loadEmojiCatalog } from './components/emoji-loader';
export type { EmojiCatalog } from './components/emoji-catalog';

// ─── Mount API ───────────────────────────────────────────────
// Consumers call mountWidget() instead of importing preact directly.
// This guarantees a single preact instance — no __H dual-instance errors.

export interface MountWidgetOptions {
  config: WidgetConfig;
  messages?: Message[];
  isOpen?: boolean;
  onClose?: () => void;
  onSendMessage?: (content: string, attachmentIds?: string[]) => void;
  onSendMessageFromHome?: (content: string) => void;
  onUploadAttachment?: UploadAttachment;
  initialMessage?: string;
  onQuickReply?: (option: WidgetQuickOption) => void;
  onTyping?: (content: string) => void;
  showPreChatForm?: boolean;
  contactCaptureCompleted?: boolean;
  onCaptureEmail?: (email: string, phone?: string) => Promise<void>;
  onPreChatSubmit?: (data: { phone: string; email: string }) => void | Promise<void>;
  isTyping?: boolean;
  isAIThinking?: boolean;
  aiProgressLabel?: string;
  onEscalateToHuman?: () => void;
  typingAgentName?: string;
  typingAgentAvatar?: string;
  activeTeammate?: ActiveTeammate;
  /** Show the greeting and quick options above the closed launcher. */
  showLauncherBubble?: boolean;
  onDismissLauncherBubble?: () => void;
  initialView?: WidgetView;
  showLauncher?: boolean;
  onLauncherClick?: () => void;
  unreadCount?: number;
  connectionStatus?: 'idle' | 'connecting' | 'connected' | 'disconnected' | 'failed';
  onRetryConnection?: () => void;
  conversations?: Conversation[];
  activeConversation?: Conversation;
  onSelectConversation?: (conversationId: string) => void;
  onStartNewConversation?: () => void;
  onViewChange?: (view: WidgetView) => void;
  isConversationExpanded?: boolean;
  onToggleConversationExpanded?: () => void;
  transcriptEmail?: string;
  onVerifyEmail?: VerifyWidgetEmail;
  verificationRevision?: number;
  onRequestTranscript?: (email?: string) => Promise<{ success: boolean; message: string }>;
  widgetKey?: string;
  /** Visitor's durable browser id, forwarded for search attribution. */
  anonymousId?: string;
  host?: string;
  openArticleRequest?: {
    key: number;
    articleKey?: string;
    articleSlug?: string;
  };
  onImageClick?: (src: string, alt: string) => void;
  onAnswerFeedback?: (messageId: string, helpful: boolean) => Promise<boolean>;
  queuedMessageCount?: number;
  csatSubmitted?: boolean;
  onCsatSubmit?: (rating: number, feedback?: string) => void | Promise<void>;
}

export function mountWidget(container: HTMLElement, options: MountWidgetOptions): void {
  const {
    config,
    messages = [],
    isOpen = true,
    onClose = () => {},
    onSendMessage = () => {},
    onSendMessageFromHome = onSendMessage,
    onUploadAttachment,
    initialMessage,
    onQuickReply = () => {},
    onTyping,
    showPreChatForm = false,
    contactCaptureCompleted = false,
    onPreChatSubmit,
    onCaptureEmail,
    isTyping = false,
    isAIThinking = false,
    aiProgressLabel,
    onEscalateToHuman,
    typingAgentName,
    typingAgentAvatar,
    activeTeammate,
    showLauncherBubble = false,
    onDismissLauncherBubble = () => {},
    initialView = 'home',
    showLauncher = true,
    onLauncherClick,
    unreadCount = 0,
    connectionStatus = 'idle',
    onRetryConnection,
    conversations = [],
    activeConversation,
    onSelectConversation = () => {},
    onStartNewConversation = () => {},
    onViewChange,
    isConversationExpanded = false,
    onToggleConversationExpanded,
    transcriptEmail,
    onVerifyEmail,
    verificationRevision,
    onRequestTranscript,
    widgetKey,
    anonymousId,
    host,
    openArticleRequest,
    onImageClick,
    onAnswerFeedback,
    queuedMessageCount = 0,
    csatSubmitted = false,
    onCsatSubmit,
  } = options;

  const tree = h(
    'div',
    { className: 'helpin-widget', style: { width: '100%', height: '100%' } },
    h(ChatWindow, {
      config,
      messages,
      isOpen,
      onClose,
      onSendMessage,
      onSendMessageFromHome,
      onUploadAttachment,
      initialMessage,
      onQuickReply,
      onTyping,
      showPreChatForm,
      contactCaptureCompleted,
      onPreChatSubmit,
      onCaptureEmail,
      isTyping,
      isAIThinking,
      aiProgressLabel,
      onEscalateToHuman,
      typingAgentName,
      typingAgentAvatar,
      activeTeammate,
      initialView,
      connectionStatus,
      onRetryConnection,
      conversations,
      activeConversation,
      onSelectConversation,
      onStartNewConversation,
      onViewChange,
      isConversationExpanded,
      onToggleConversationExpanded,
      transcriptEmail,
      onVerifyEmail,
      verificationRevision,
      onRequestTranscript,
      widgetKey,
      anonymousId,
      host,
      openArticleRequest,
      onImageClick,
      onAnswerFeedback,
      queuedMessageCount,
      csatSubmitted,
      onCsatSubmit,
    }),
    showLauncher && showLauncherBubble && !isOpen
      ? h(LauncherBubble, {
          config,
          onOpen: onLauncherClick || onClose,
          onSelect: onQuickReply,
          onDismiss: onDismissLauncherBubble,
        })
      : null,
    showLauncher
      ? h(WidgetLauncher, {
          onClick: onLauncherClick || onClose,
          isOpen,
          unreadCount,
          brandColor: config.branding?.primaryColor || '#6366f1',
          buttonColor: config.branding?.buttonColor,
          buttonIconColor: config.branding?.buttonIconColor,
          icon: config.branding?.launcherIcon || 'chat_bubble',
          position: config.branding?.widgetPosition,
        })
      : null,
  );

  render(tree, container);
}

export function unmountWidget(container: HTMLElement): void {
  render(null, container);
}
