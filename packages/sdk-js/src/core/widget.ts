import { createWidgetTelemetry } from '../transport/widget-telemetry';
import { compareMessageOrder, widgetEmailCollectionState } from '@helpin-ai/shared';
import { widgetOrigin, widgetURL, widgetSocketURL } from './urls';
import { mountWidget, unmountWidget, SYSTEM_EVENT_TYPES } from '@helpin-ai/widget-core';
import type { VerifyWidgetEmail, WidgetConfig, WidgetQuickOption, Message, Conversation, WidgetView } from '@helpin-ai/widget-core';
// @ts-ignore — Vite ?inline import returns CSS as a string
import widgetStyles from '@helpin-ai/widget-core/styles?inline';
import type { IdentityVerification } from './types';
import { isBot } from '../utils/bot-detect';
import { uploadAttachment, type AttachmentUploadOptions } from '../transport/attachment-upload';
import {
  getOrCreateAnonymousId,
  clearAnonymousId,
  getStoredSession,
  persistSession,
  clearSession,
  getStoredIdentity,
  persistIdentity,
  clearIdentity,
  clearConfigCache,
  getCachedConfig,
  cacheConfig,
} from './identity';

export { type WidgetConfig };

export interface WidgetUser {
  email?: string;
  name?: string;
  firstName?: string;
  lastName?: string;
  first_name?: string;
  last_name?: string;
  userId?: string;
  company?: Record<string, any>;
  createdAt?: string;
  metadata?: Record<string, unknown>;
}

export interface WidgetSettings {
  supportOnly?: boolean;
  widgetKey?: string;
  key?: string;
  host?: string;
  user?: WidgetUser;
}

export interface ShowArticleOptions {
  collectionId?: string;
  spaceId?: string;
}

type WidgetCallback = (...args: any[]) => void;
type ConnectionStatus = 'idle' | 'connecting' | 'connected' | 'disconnected' | 'failed';

type WidgetActiveTeammate = {
  userId: string;
  name: string;
  avatarUrl?: string;
  status?: 'online' | 'away' | 'offline';
};

type WidgetConversation = Conversation & {
  activeTeammate?: WidgetActiveTeammate;
  flowState?: string;
  aiState?: string;
  /** The visitor's saved rating, so another device does not ask again. */
  csatRating?: number;
};

type AIResponseStreamState = {
  responseId: string;
  conversationId: string;
  lastSequence: number;
  pendingChunks: string[];
  displayedContent: string;
  canonicalPayload?: any;
  revealTimer: ReturnType<typeof setTimeout> | null;
};

type PendingOutgoingMessage = {
  id: string;
  content: string;
  attachmentIds?: string[];
  conversationId?: string;
  queuedAt: number;
  lastSentConnection: number;
  expectsAIReply?: boolean;
  hasBeenSent?: boolean;
  /** Routes and tags the conversation this message creates. */
  quickOptionId?: string;
};

const MAX_WS_RETRIES = 10;
const MAX_WS_INITIAL_RETRIES = 3; // retries before first successful connection (invalid key, server down)
const WS_BASE_DELAY_MS = 1000;
const WS_MAX_DELAY_MS = 30000;
const MAX_AUTO_RECONNECT_WINDOW_MS = 25_000;
const MAX_BACKGROUND_RETRY_DELAY_MS = 120_000;
const RECEIVED_MESSAGE_SOUND_URL = 'https://cdn.helpin.ai/sounds/ping.mp3';
const SENT_MESSAGE_SOUND_URL = 'https://cdn.helpin.ai/sounds/submit.mp3';
const AI_STREAM_REVEAL_INTERVAL_MS = 45;
const OUTGOING_STATUS_DELAY_MS = 1500;
const OUTGOING_HISTORY_SYNC_DELAY_MS = 10_000;
const AI_PROGRESS_COPY: Record<string, string> = {
  looking: 'Looking into this…',
  checking: 'Checking the details…',
  composing: 'Preparing your answer…',
  finalizing: 'Finishing your answer…',
};

function normalizeWidgetConfig(raw: any): WidgetConfig {
  const teammates = Array.isArray(raw?.availableTeammates)
    ? raw.availableTeammates
        .map((teammate: any) => ({
          userId: teammate.userId || teammate.user_id || '',
          name: teammate.name || '',
          avatarUrl: teammate.avatarUrl || teammate.avatar_url || undefined,
          status: teammate.status || undefined,
        }))
        .filter((teammate: WidgetActiveTeammate) => Boolean(teammate.userId && teammate.name))
    : [];

  return {
    ...raw,
    availableTeammates: teammates,
  } as WidgetConfig;
}

function buildWidgetUserDisplayName(firstName?: string, lastName?: string, fallbackName?: string): string {
  const joined = [firstName?.trim(), lastName?.trim()].filter(Boolean).join(' ');
  return joined || fallbackName?.trim() || '';
}

export class WidgetManager {
  private config: WidgetSettings | null = null;
  private widgetConfig: WidgetConfig | null = null;
  private isVisible = false;
  private isOpen = false;
  private unreadCount = 0;
  private titleUnreadByConversation = new Map<string, number>();
  private sessionToken: string | null = null;
  private verificationRevision = 0;

  private verifyEmail: VerifyWidgetEmail = async (id, action, requestId, code) => {
    const token = this.sessionToken;
    if (!token || id !== this.activeConversationId) throw new Error('Chat session changed');
    const response = await fetch(widgetURL(this.host, `/widget/conversations/${encodeURIComponent(id)}/email-verification`), {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ session_token: token, action, request_id: requestId, code }),
      cache: 'no-store',
      redirect: 'error',
    });
    if (!response.ok || token !== this.sessionToken || this.activeConversationId !== id) {
      throw new Error('Verification unavailable');
    }
    return response.json();
  };
  private reportTelemetry = createWidgetTelemetry(() => this.host, () => this.widgetKey);
  private wsConnection: WebSocket | null = null;
  private wsRetryCount = 0;
  private wsHasConnected = false;
  private wsRetryTimer: ReturnType<typeof setTimeout> | null = null;
  private connectionIssueStartedAt: number | null = null;
  private isShutdown = false;
  private hasBeenOpened = false;
  private launcherBubbleDismissed = false;
  private quickOptionDraft?: WidgetQuickOption;
  private host = 'client.helpin.ai';
  private widgetKey: string | null = null;
  private anonymousId: string | null = null;
  private connectionStatus: ConnectionStatus = 'idle';
  private connectionGeneration = 0;
  private pendingOutgoingMessages: PendingOutgoingMessage[] = [];
  private pendingHistoryTimer: ReturnType<typeof setTimeout> | null = null;
  private seenCustomerMessageIds = new Set<string>();
  private creatingConversation = false;
  private pendingStatusTimer: ReturnType<typeof setTimeout> | null = null;

  // Preact mount state
  private mountContainer: HTMLElement | null = null;
  private shadowRoot: ShadowRoot | null = null;
  private messages: Message[] = [];
  private conversations: WidgetConversation[] = [];
  private activeConversationId: string | null = null;
  private currentView: WidgetView = 'home';
  private openArticleRequest: { key: number; articleSlug: string } | null = null;
  private articleRequestKey = 0;
  private isTyping = false;
  private isAIThinking = false;
  private aiProgressLabel: string | undefined;
  private aiResponseStreams = new Map<string, AIResponseStreamState>();
  private typingAgentName: string | undefined;
  private typingAgentAvatar: string | undefined;
  private activeTeammate: WidgetActiveTeammate | undefined;
  private escalationRequestsInFlight = new Set<string>();
  private currentEmail: string | null = null;
  private isConversationExpanded = false;
  private originalDocumentTitle: string | null = null;
  private pageIsFocused = true;
  private preChatDone = false;
  private waitingForEmail = false;
  private receivedMessageAudio: HTMLAudioElement | null = null;
  private receivedMessageAudioUnlocked = false;
  private sentMessageAudio: HTMLAudioElement | null = null;
  private sentMessageAudioUnlocked = false;
  private audioUnlockListener: (() => void) | null = null;
  private visibilityChangeListener: (() => void) | null = null;
  private focusListener: (() => void) | null = null;
  private blurListener: (() => void) | null = null;

  private callbacks: Record<string, WidgetCallback[]> = {
    onOpen: [],
    onClose: [],
    onUnreadCountChange: [],
    onUserEmailSupplied: [],
    onConversationStarted: [],
    onMessageReceived: [],
  };

  boot(settings: WidgetSettings): void {
    // Bot/crawler filtering
    if (isBot()) return;

    if (typeof window === 'undefined' || typeof document === 'undefined') {
      console.error('[Helpin] Widget boot skipped: browser APIs are unavailable.');
      return;
    }

    const widgetKey = settings.widgetKey || settings.key || '';
    if (!widgetKey) {
      console.error('[Helpin] Widget boot skipped: widgetKey is required.');
      return;
    }

    // Clean up previous boot if any
    if (this.config) {
      this.cleanup();
    }

    this.isShutdown = false;
    this.isVisible = true;
    this.originalDocumentTitle = document.title;
    this.pageIsFocused = this.computePageIsFocused();
    this.registerTitleNotificationListeners();
    this.config = {
      ...settings,
      widgetKey,
    };
    this.widgetKey = widgetKey;
    this.pendingOutgoingMessages = this.restorePendingOutgoingMessages();
    this.schedulePendingStatusRender();

    // Restore pre-chat done state from localStorage.
    if (this.widgetKey) {
      try { this.preChatDone = localStorage.getItem(`helpin_prechat_${this.widgetKey}`) === '1'; } catch { /* ignore */ }
    }

    if (settings.host) {
      this.host = widgetOrigin(settings.host);
    }

    // Get or create anonymous ID from cookie
    this.anonymousId = this.widgetKey ? getOrCreateAnonymousId(this.widgetKey) : null;

    // Unlock notification audio on first user interaction with the page
    if (!this.audioUnlockListener) {
      this.audioUnlockListener = () => {
        this.unlockReceivedMessageSound();
        this.unlockSentMessageSound();
        document.removeEventListener('click', this.audioUnlockListener!);
        document.removeEventListener('touchstart', this.audioUnlockListener!);
        this.audioUnlockListener = null;
      };
      document.addEventListener('click', this.audioUnlockListener, { once: true });
      document.addEventListener('touchstart', this.audioUnlockListener, { once: true });
    }

    // Fetch widget config (with localStorage caching), then connect WS
    this.fetchWidgetConfig().then(() => {
      this.connectWebSocket();
    }).catch((error) => {
      console.error('Failed to fetch widget config during boot:', error);
    });
  }

  shutdown(): void {
    this.isShutdown = true;

    // 1. Revoke session over WS and with a keepalive HTTP request. The HTTP
    // request is intentional even when WS is open: closing the socket directly
    // after session:revoke is not guaranteed to flush the final frame.
    if (this.wsConnection?.readyState === WebSocket.OPEN) {
      this.wsSend('session:revoke', {});
    }
    if (this.sessionToken && this.host) {
      const url = this.host.startsWith('http') ? this.host : `https://${this.host}`;
      fetch(`${url}/widget/session/revoke`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ session_token: this.sessionToken }),
        keepalive: true,
      }).catch(() => {}); // best-effort
    }
    this.disconnectWebSocket();

    // 2. Clear persisted session + identity and rotate the browser visitor on
    // the next boot to prevent history leaking on shared-device logout.
    if (this.widgetKey) {
      clearSession(this.widgetKey);
      clearIdentity(this.widgetKey);
      clearAnonymousId(this.widgetKey);
      clearConfigCache(this.widgetKey);
      try { localStorage.removeItem(`helpin_prechat_${this.widgetKey}`); } catch { /* ignore */ }
      try { sessionStorage.removeItem(`helpin_pending_messages_${this.widgetKey}`); } catch { /* ignore */ }
    }
    this.preChatDone = false;
    this.waitingForEmail = false;

    // 3. Reset in-memory state + unmount widget
    this.cleanup();
  }

  isActive(): boolean {
    return this.sessionToken !== null && !this.isShutdown;
  }

  getCurrentEmail(): string | null {
    return this.currentEmail;
  }

  private cleanup(): void {
    this.stopTyping();
    this.restoreDocumentTitle();
    this.unregisterTitleNotificationListeners();
    this.quickOptionDraft = undefined;
    this.launcherBubbleDismissed = false;
    this.config = null;
    this.widgetConfig = null;
    this.isVisible = false;
    this.anonymousId = null;
    this.sessionToken = null;
    this.isOpen = false;
    this.unreadCount = 0;
    this.titleUnreadByConversation.clear();
    this.hasBeenOpened = false;
    this.wsRetryCount = 0;
    this.connectionIssueStartedAt = null;
    this.clearAIResponseStreams(false);
    this.messages = [];
    this.conversations = [];
    this.activeConversationId = null;
    this.currentView = 'home';
    this.openArticleRequest = null;
    this.articleRequestKey = 0;
    this.isTyping = false;
    this.isAIThinking = false;
    this.connectionStatus = 'idle';
    this.connectionGeneration = 0;
    this.pendingOutgoingMessages = [];
    this.seenCustomerMessageIds.clear();
    if (this.pendingStatusTimer) {
      clearTimeout(this.pendingStatusTimer);
      this.pendingStatusTimer = null;
    }
    this.activeTeammate = undefined;
    this.currentEmail = null;
    this.isConversationExpanded = false;
    this.originalDocumentTitle = null;
    this.pageIsFocused = true;

    if (this.keepaliveTimer) {
      clearInterval(this.keepaliveTimer);
      this.keepaliveTimer = null;
    }

    if (this.wsRetryTimer) {
      clearTimeout(this.wsRetryTimer);
      this.wsRetryTimer = null;
    }

    this.disconnectWebSocket();
    this.removeWidget();
  }

  show(): void {
    this.isVisible = true;
    this.ensureWidget();
    this.render();
  }

  hide(): void {
    this.isVisible = false;
    this.isOpen = false;
    this.updateDocumentTitle();
    this.render();
  }

  open(): void {
    this.isVisible = true;
    this.isOpen = true;
    this.dismissLauncherBubble();
    this.unlockReceivedMessageSound();
    this.unlockSentMessageSound();
    if (!this.hasBeenOpened && this.currentView === 'home') {
      this.hasBeenOpened = true;
      // If there's an active conversation (restored session), resume it;
      // otherwise start fresh in conversation view.
      this.currentView = 'conversation';
    } else {
      this.hasBeenOpened = true;
    }
    this.clearTitleUnread(this.currentView === 'conversation' ? this.activeConversationId : null);
    this.ensureWidget();
    this.updateDocumentTitle();
    this.render();
  }

  close(): void {
    this.isOpen = false;
    this.updateDocumentTitle();
    this.render();
  }

  private openFromUser(): void {
    this.open();
    this.triggerCallback('onOpen');
  }

  private closeFromUser(): void {
    this.isOpen = false;
    this.render();
    this.triggerCallback('onClose');
  }

  toggle(): void {
    this.isVisible = true;
    if (this.isOpen) {
      this.close();
    } else {
      this.open();
    }
  }

  private toggleFromUser(): void {
    this.isVisible = true;
    if (this.isOpen) {
      this.closeFromUser();
    } else {
      this.openFromUser();
    }
  }

  openMessages(): void {
    this.openArticleRequest = null;
    this.currentView = 'messages';
    this.open();
  }

  openNewMessage(content?: string): void {
    this.openArticleRequest = null;
    this.resetActiveConversation();
    this.currentView = 'conversation';

    // Tell server to clear active conversation so next message creates a new one
    if (this.wsConnection?.readyState === WebSocket.OPEN) {
      this.wsSend('conversation:new', {});
    }

    this.open();

    // If content provided, send it as the first message
    if (content?.trim()) {
      this.handleSendMessage(content);
    }
  }

  openConversation(conversationId: string): void {
    this.openArticleRequest = null;
    this.currentView = 'home';
    this.open();
  }

  toggleConversationExpanded(): void {
    this.isConversationExpanded = !this.isConversationExpanded;
    this.render();
  }

  async requestConversationTranscript(email?: string): Promise<{ success: boolean; message: string }> {
    if (!this.sessionToken) {
      throw new Error('Session not ready');
    }
    if (!this.activeConversationId) {
      throw new Error('No active conversation');
    }

    const response = await fetch(
      widgetURL(this.host, `/widget/conversations/${encodeURIComponent(this.activeConversationId)}/transcript`),
      {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
        },
        body: JSON.stringify({
          session_token: this.sessionToken,
          email,
        }),
      },
    );

    const payload = await response.json().catch(() => ({}));
    if (!response.ok) {
      throw new Error(payload?.error || 'Unable to send transcript right now.');
    }

    if (email && !this.currentEmail) {
      this.currentEmail = email;
    }

    return {
      success: Boolean(payload?.success),
      message: payload?.message || 'Transcript sent.',
    };
  }

  private getConversationIdFromHash(): string | null {
    if (typeof window === 'undefined') return null;
    const hash = window.location.hash || '';
    if (!hash.startsWith('#helpin-conv=')) return null;
    const conversationId = hash.slice('#helpin-conv='.length).trim();
    return conversationId || null;
  }

  openArticle(articleKey: string, _options?: ShowArticleOptions): void {
    this.articleRequestKey += 1;
    this.openArticleRequest = {
      key: this.articleRequestKey,
      articleSlug: articleKey,
    };
    this.currentView = 'help-article';
    this.open();
  }

  onOpen(callback: WidgetCallback): void {
    this.callbacks.onOpen.push(callback);
  }

  onClose(callback: WidgetCallback): void {
    this.callbacks.onClose.push(callback);
  }

  onUnreadCountChange(callback: WidgetCallback): void {
    this.callbacks.onUnreadCountChange.push(callback);
    callback(this.unreadCount);
  }

  onUserEmailSupplied(callback: WidgetCallback): void {
    this.callbacks.onUserEmailSupplied.push(callback);
  }

  onConversationStarted(callback: WidgetCallback): void {
    this.callbacks.onConversationStarted.push(callback);
  }

  onMessageReceived(callback: WidgetCallback): void {
    this.callbacks.onMessageReceived.push(callback);
  }

  getVisitorId(): string {
    return this.anonymousId || '';
  }

  isWidgetReady(): boolean {
    return this.widgetConfig !== null;
  }

  // ─── Preact Rendering ─────────────────────────────────────

  private ensureWidget(): void {
    if (this.mountContainer) return;

    // Create host element
    const host = document.createElement('div');
    host.id = 'helpin-widget-container';
    host.style.cssText = 'position:fixed;z-index:2147483647;all:initial;';
    document.body.appendChild(host);

    // Shadow DOM for CSS isolation
    this.shadowRoot = host.attachShadow({ mode: 'open' });

    // Inject styles into shadow root
    const style = document.createElement('style');
    style.textContent = `:host { all: initial; font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, sans-serif; }\n*, *::before, *::after { box-sizing: border-box; margin: 0; padding: 0; }\n${widgetStyles}`;
    this.shadowRoot.appendChild(style);

    // Create mount container inside shadow root
    const container = document.createElement('div');
    container.id = 'helpin-widget-mount';
    this.shadowRoot.appendChild(container);
    this.mountContainer = container;
  }

  private render(): void {
    if (!this.mountContainer || !this.widgetConfig) return;

    // Inject brand color overrides as a <style> targeting .helpin-widget directly.
    // This beats the default --helpin-primary in widget.css because it has equal specificity
    // but appears later in the shadow DOM stylesheet order.
    const primaryColor = this.widgetConfig.branding?.primaryColor;
    if (primaryColor && this.shadowRoot) {
      const overrideId = 'helpin-brand-override';
      let overrideStyle = this.shadowRoot.getElementById(overrideId) as HTMLStyleElement | null;
      if (!overrideStyle) {
        overrideStyle = document.createElement('style');
        overrideStyle.id = overrideId;
        this.shadowRoot.appendChild(overrideStyle);
      }
      overrideStyle.textContent = `.helpin-widget, .helpin-launcher {
  --helpin-primary: ${primaryColor};
  --helpin-primary-hover: ${this.darkenColor(primaryColor, 15)};
  --helpin-primary-foreground: ${this.getContrastColor(primaryColor)};
}`;
    }

    // Show pre-chat form only when: feature is enabled AND session is anonymous (no email yet) AND not already completed/skipped.
    // When forceIdentify is on, ignore the skip flag — email is mandatory.
    const alreadyIdentified = !!this.currentEmail || !!this.config?.user?.email;
    const forceIdentify = !!this.widgetConfig.features?.forceIdentify;
    const showPreChat = !!this.widgetConfig.features?.preChatForm && !alreadyIdentified && (forceIdentify || !this.preChatDone);

    const mountOptions: Parameters<typeof mountWidget>[1] & {
      activeTeammate?: WidgetActiveTeammate;
      activeConversation?: WidgetConversation;
      openArticleRequest?: {
        key: number;
        articleSlug: string;
      };
      isConversationExpanded?: boolean;
      onToggleConversationExpanded?: () => void;
      transcriptEmail?: string;
      onRequestTranscript?: (email?: string) => Promise<{ success: boolean; message: string }>;
    } = {
      config: this.widgetConfig,
      messages: this.messages,
      isOpen: this.isOpen,
      onClose: () => this.closeFromUser(),
      initialMessage: this.activeConversationId ? undefined : this.quickOptionDraft?.label,
      onSendMessage: (content: string, attachmentIds?: string[]) => {
        const draft = this.quickOptionDraft;
        const quickOptionId = !this.activeConversationId && draft?.label === content ? draft.id : undefined;
        this.handleSendMessage(content, { attachmentIds, quickOptionId });
      },
      onSendMessageFromHome: (content: string) => this.handleSendMessage(content, { startNewConversation: true }),
      onQuickReply: (option: WidgetQuickOption) => this.sendQuickOption(option),
      showLauncherBubble: this.shouldShowLauncherBubble(),
      onDismissLauncherBubble: () => {
        this.dismissLauncherBubble();
        this.render();
      },
      onUploadAttachment: (file: File, localId: string, options?: AttachmentUploadOptions) => this.handleUploadAttachment(file, localId, options),
      onTyping: (content: string) => {
        if (content !== this.quickOptionDraft?.label) this.quickOptionDraft = undefined;
        this.handleTyping(content);
      },
      showPreChatForm: showPreChat,
      contactCaptureCompleted: this.preChatDone,
      onCaptureEmail: (email, phone) => this.handleCaptureEmail(email, phone),
      onPreChatSubmit: (data: { phone: string; email: string }) => this.handlePreChatSubmit(data),
      isTyping: this.isTyping,
      isAIThinking: this.isAIThinking,
      aiProgressLabel: this.aiProgressLabel,
      onEscalateToHuman: () => this.handleEscalateToHuman(),
      typingAgentName: this.typingAgentName,
      typingAgentAvatar: this.typingAgentAvatar,
      activeTeammate: this.activeTeammate,
      initialView: this.currentView,
      showLauncher: this.isVisible,
      onLauncherClick: () => this.toggleFromUser(),
      unreadCount: this.unreadCount,
      connectionStatus: this.connectionStatus,
      onRetryConnection: () => this.reconnectWebSocket(),
      conversations: this.conversations,
      activeConversation: this.activeConversationId
        ? this.conversations.find((conversation) => conversation.id === this.activeConversationId)
        : undefined,
      onSelectConversation: (id: string) => this.handleSelectConversation(id),
      onStartNewConversation: () => this.handleStartNewConversation(),
      isConversationExpanded: this.isConversationExpanded,
      onToggleConversationExpanded: () => this.toggleConversationExpanded(),
      transcriptEmail: this.currentEmail || this.config?.user?.email || undefined,
      onVerifyEmail: this.sessionToken && this.activeConversationId ? this.verifyEmail : undefined,
      verificationRevision: this.verificationRevision,
      onRequestTranscript: (email?: string) => this.requestConversationTranscript(email),
      widgetKey: this.widgetKey || undefined,
      anonymousId: this.anonymousId || undefined,
      host: this.host,
      openArticleRequest: this.openArticleRequest || undefined,
      onImageClick: (src: string, alt: string) => this.showImageLightbox(src, alt),
      onAnswerFeedback: (messageId: string, helpful: boolean) => this.handleAnswerFeedback(messageId, helpful),
      queuedMessageCount: this.waitingForEmail || this.requiresEmailForChat() ? 0 : this.getVisiblePendingMessageCount(),
      csatSubmitted: this.activeConversationId ? this.hasSubmittedCsat(this.activeConversationId) : false,
      onCsatSubmit: (rating: number, feedback?: string) => this.handleCsatSubmit(rating, feedback),
      onViewChange: (view: WidgetView) => {
        if (view !== 'conversation') this.quickOptionDraft = undefined;
        this.currentView = view;
        if (view !== 'help-article') {
          this.openArticleRequest = null;
        }
        // Refresh conversations list from server when navigating to Messages tab
        if (view === 'messages' && this.wsConnection?.readyState === WebSocket.OPEN) {
          this.wsSend('conversations:list', {});
        }
      },
    };

    mountWidget(this.mountContainer, mountOptions);
  }

  private removeWidget(): void {
    if (this.mountContainer) {
      unmountWidget(this.mountContainer);
      // Remove the host element (parent of shadow root)
      const host = this.mountContainer.getRootNode();
      if (host instanceof ShadowRoot && host.host) {
        host.host.remove();
      } else if (this.mountContainer.parentElement) {
        this.mountContainer.parentElement.remove();
      }
      this.mountContainer = null;
      this.shadowRoot = null;
    }
  }

  // ─── Unread Count ──────────────────────────────────────────

  /** Preload and unlock audio playback (call from a user-gesture handler like show/toggle). */
  private unlockReceivedMessageSound(): void {
    if (this.receivedMessageAudioUnlocked) return;
    try {
      if (!this.receivedMessageAudio) {
        this.receivedMessageAudio = new Audio(this.config?.supportOnly ? widgetURL(this.host, '/sdk/sounds/ping.mp3') : RECEIVED_MESSAGE_SOUND_URL);
      }
      // Silent play to unlock autoplay policy, then pause
      this.receivedMessageAudio.volume = 0;
      this.receivedMessageAudio.play().then(() => {
        this.receivedMessageAudio!.pause();
        this.receivedMessageAudio!.currentTime = 0;
        this.receivedMessageAudioUnlocked = true;
      }).catch(() => {/* ignore */});
    } catch { /* audio not supported */ }
  }

  private playReceivedMessageSound(): void {
    try {
      if (!this.receivedMessageAudio) {
        this.receivedMessageAudio = new Audio(this.config?.supportOnly ? widgetURL(this.host, '/sdk/sounds/ping.mp3') : RECEIVED_MESSAGE_SOUND_URL);
      }
      this.receivedMessageAudio.volume = 0.5;
      this.receivedMessageAudio.currentTime = 0;
      this.receivedMessageAudio.play().catch(() => {/* autoplay blocked — ignore */});
    } catch { /* audio not supported — ignore */ }
  }

  /** Preload + unlock the customer "send" pop. Same gesture-unlock dance
   *  as the received-message sound so the first send doesn't get blocked
   *  by the browser's autoplay policy. */
  private unlockSentMessageSound(): void {
    if (this.sentMessageAudioUnlocked) return;
    try {
      if (!this.sentMessageAudio) {
        this.sentMessageAudio = new Audio(this.config?.supportOnly ? widgetURL(this.host, '/sdk/sounds/submit.mp3') : SENT_MESSAGE_SOUND_URL);
      }
      this.sentMessageAudio.volume = 0;
      this.sentMessageAudio.play().then(() => {
        this.sentMessageAudio!.pause();
        this.sentMessageAudio!.currentTime = 0;
        this.sentMessageAudioUnlocked = true;
      }).catch(() => {/* ignore */});
    } catch { /* audio not supported */ }
  }

  private playSentMessageSound(): void {
    try {
      if (!this.sentMessageAudio) {
        this.sentMessageAudio = new Audio(this.config?.supportOnly ? widgetURL(this.host, '/sdk/sounds/submit.mp3') : SENT_MESSAGE_SOUND_URL);
      }
      this.sentMessageAudio.volume = 0.4;
      this.sentMessageAudio.currentTime = 0;
      this.sentMessageAudio.play().catch(() => {/* autoplay blocked — ignore */});
    } catch { /* audio not supported — ignore */ }
  }

  private syncUnreadCount(): void {
    const total = this.conversations.reduce((sum, c) => {
      const unread = Number(c.unreadCount ?? 0);
      return sum + (Number.isFinite(unread) ? unread : 0);
    }, 0);
    if (total !== this.unreadCount) {
      this.unreadCount = total;
      this.triggerCallback('onUnreadCountChange', total);
    }
    this.syncTitleUnreadWithConversations();
    this.updateDocumentTitle();
  }

  private clearActiveConversationUnread(): void {
    if (!this.activeConversationId) return;
    const convIdx = this.conversations.findIndex(c => c.id === this.activeConversationId);
    if (convIdx >= 0 && this.conversations[convIdx].unreadCount) {
      const updated = { ...this.conversations[convIdx], unreadCount: 0 };
      this.conversations = this.conversations.map((c, i) => i === convIdx ? updated : c);
      this.syncUnreadCount();
    }
    this.clearTitleUnread(this.activeConversationId);
  }

  private isConversationVisibleToUser(conversationId?: string | null): boolean {
    return Boolean(
      conversationId &&
      this.pageIsFocused &&
      this.isOpen &&
      this.currentView === 'conversation' &&
      this.activeConversationId === conversationId,
    );
  }

  private markConversationRead(conversationId?: string | null): void {
    if (!conversationId) return;

    const convIdx = this.conversations.findIndex((conversation) => conversation.id === conversationId);
    if (convIdx >= 0 && this.conversations[convIdx].unreadCount) {
      const updated = { ...this.conversations[convIdx], unreadCount: 0 };
      this.conversations = this.conversations.map((conversation, index) => (
        index === convIdx ? updated : conversation
      ));
      this.syncUnreadCount();
    } else {
      this.clearTitleUnread(conversationId);
    }

    if (this.wsConnection?.readyState === WebSocket.OPEN) {
      this.wsSend('conversation:read', { conversation_id: conversationId });
    }
  }

  private computePageIsFocused(): boolean {
    if (typeof document === 'undefined') return true;
    return document.visibilityState === 'visible' && document.hasFocus();
  }

  private registerTitleNotificationListeners(): void {
    if (typeof window === 'undefined' || typeof document === 'undefined') return;

    this.visibilityChangeListener = () => {
      this.pageIsFocused = this.computePageIsFocused();
      if (this.pageIsFocused && this.isConversationVisibleToUser(this.activeConversationId)) {
        this.markConversationRead(this.activeConversationId);
      }
      this.updateDocumentTitle();
    };
    this.focusListener = () => {
      this.pageIsFocused = true;
      if (this.isConversationVisibleToUser(this.activeConversationId)) {
        this.markConversationRead(this.activeConversationId);
      }
      this.updateDocumentTitle();
    };
    this.blurListener = () => {
      this.pageIsFocused = this.computePageIsFocused();
      this.updateDocumentTitle();
    };

    document.addEventListener('visibilitychange', this.visibilityChangeListener);
    window.addEventListener('focus', this.focusListener);
    window.addEventListener('blur', this.blurListener);
  }

  private unregisterTitleNotificationListeners(): void {
    if (typeof window === 'undefined' || typeof document === 'undefined') return;
    if (this.visibilityChangeListener) {
      document.removeEventListener('visibilitychange', this.visibilityChangeListener);
      this.visibilityChangeListener = null;
    }
    if (this.focusListener) {
      window.removeEventListener('focus', this.focusListener);
      this.focusListener = null;
    }
    if (this.blurListener) {
      window.removeEventListener('blur', this.blurListener);
      this.blurListener = null;
    }
  }

  private restoreDocumentTitle(): void {
    if (typeof document === 'undefined' || this.originalDocumentTitle === null) return;
    document.title = this.originalDocumentTitle;
  }

  private getTitleUnreadCount(): number {
    return Array.from(this.titleUnreadByConversation.values()).reduce((sum, count) => sum + count, 0);
  }

  private syncTitleUnreadWithConversations(): void {
    if (!this.titleUnreadByConversation.size) return;

    const conversationIds = new Set(this.conversations.map((conversation) => conversation.id));
    for (const [conversationId] of this.titleUnreadByConversation.entries()) {
      const conversation = this.conversations.find((entry) => entry.id === conversationId);
      if (!conversationIds.has(conversationId) || Number(conversation?.unreadCount ?? 0) <= 0) {
        this.titleUnreadByConversation.delete(conversationId);
      }
    }
  }

  private clearTitleUnread(conversationId?: string | null): void {
    if (!conversationId) {
      this.updateDocumentTitle();
      return;
    }
    if (this.titleUnreadByConversation.delete(conversationId)) {
      this.updateDocumentTitle();
      return;
    }
    this.updateDocumentTitle();
  }

  private incrementTitleUnread(conversationId?: string): void {
    if (!conversationId) return;
    this.titleUnreadByConversation.set(
      conversationId,
      (this.titleUnreadByConversation.get(conversationId) ?? 0) + 1,
    );
  }

  private updateDocumentTitle(): void {
    if (typeof document === 'undefined') return;
    if (this.originalDocumentTitle === null) {
      this.originalDocumentTitle = document.title;
    }

    const unread = this.getTitleUnreadCount();
    if (unread <= 0 || this.pageIsFocused) {
      this.restoreDocumentTitle();
      return;
    }

    document.title = unread === 1 ? '(1) New reply' : `(${unread}) New replies`;
  }

  // ─── Message Handling ──────────────────────────────────────

  private resetActiveConversation(): void {
    this.quickOptionDraft = undefined;
    this.waitingForEmail = false;
    this.clearAIResponseStreams();
    this.activeConversationId = null;
    this.activeTeammate = undefined;
    this.messages = [];
    this.isTyping = false;
    this.isAIThinking = false;
  }

  private mapActiveTeammate(raw: any): WidgetActiveTeammate | undefined {
    if (!raw || typeof raw !== 'object') return undefined;
    const userId = typeof raw.user_id === 'string' ? raw.user_id.trim() : '';
    const name = typeof raw.name === 'string' ? raw.name.trim() : '';
    if (!userId || !name) return undefined;
    return {
      userId,
      name,
      avatarUrl: typeof raw.avatar_url === 'string' && raw.avatar_url.trim() ? raw.avatar_url : undefined,
      status: raw.status === 'online' || raw.status === 'away' || raw.status === 'offline' ? raw.status : undefined,
    };
  }

  private updateAvailableTeammateStatus(userId: string, status: 'online' | 'away' | 'offline'): boolean {
    if (!this.widgetConfig?.availableTeammates?.length) {
      return false;
    }

    let changed = false;
    const current = this.widgetConfig.availableTeammates;
    const next = status === 'offline'
      ? current.filter((teammate) => {
          const keep = teammate.userId !== userId;
          if (!keep) {
            changed = true;
          }
          return keep;
        })
      : current.map((teammate) => {
          if (teammate.userId !== userId || teammate.status === status) {
            return teammate;
          }
          changed = true;
          return {
            ...teammate,
            status,
          };
        });

    if (!changed) {
      return false;
    }

    this.widgetConfig = {
      ...this.widgetConfig,
      availableTeammates: next,
    };

    return true;
  }

  private mapConversation(raw: any): WidgetConversation {
    return {
      id: raw.id,
      merged: raw.merged === true,
      subject: raw.subject || 'Untitled',
      status: raw.status || 'open',
      flowState: raw.flow_state || undefined,
      aiState: raw.ai_state || undefined,
      handoffState: raw.handoff_state || undefined,
      handoffStartedAt: raw.handoff_started_at || undefined,
      lastMessage: raw.last_message,
      lastMessageAt: raw.updated_at || raw.created_at,
      unreadCount: raw.unread_count ?? 0,
      csatRating: typeof raw.csat_rating === 'number' ? raw.csat_rating : undefined,
      activeTeammate: this.mapActiveTeammate({
        user_id: raw.opened_by_user_id,
        name: raw.opened_by_display_name,
        avatar_url: raw.opened_by_avatar_url,
        status: raw.opened_by_status,
      }),
    };
  }

  private mapSupportMessage(raw: any): Message {
    let parsedMeta: any = null;
    if (raw?.metadata) {
      try { parsedMeta = typeof raw.metadata === 'string' ? JSON.parse(raw.metadata) : raw.metadata; } catch { /* ignore */ }
    }

    const isSystem = raw?.message_type === 'system' && parsedMeta?.delayed_team_reply !== true;
    const isAI = raw?.sender_type === 'ai' || !!(parsedMeta?.ai_agent_id);
    const role: Message['role'] = isSystem
      ? 'system'
      : raw?.sender_type === 'customer'
        ? 'customer'
        : isAI
          ? 'ai'
          : 'agent';

    // Validate system_event_type against the shared union before surfacing it
    // so renderers can trust the value.
    let systemEventType: Message['systemEventType'];
    const rawEventType = typeof raw?.system_event_type === 'string' ? raw.system_event_type : undefined;
    if (rawEventType && Array.isArray(SYSTEM_EVENT_TYPES) && (SYSTEM_EVENT_TYPES as readonly string[]).includes(rawEventType)) {
      systemEventType = rawEventType as Message['systemEventType'];
    }

    const message: Message = {
      id: raw?.id || `ws-${Date.now()}`,
      conversationId: raw?.conversation_id || '',
      role,
      content: raw?.content || '',
      senderName: raw?.sender_display_name || raw?.sender_name || undefined,
      senderAvatar: raw?.sender_avatar_url || raw?.sender_avatar || undefined,
      systemEventType,
      viaChannel: raw?.via_channel || undefined,
      emailVisibleText: typeof raw?.email_visible_text === 'string' ? raw.email_visible_text : undefined,
      emailQuotedText: typeof raw?.email_quoted_text === 'string' ? raw.email_quoted_text : undefined,
      emailHasQuotedContent: typeof raw?.email_has_quoted_content === 'boolean'
        ? raw.email_has_quoted_content
        : undefined,
      emailProjectionConfidence: raw?.email_projection_confidence === 'high'
        || raw?.email_projection_confidence === 'medium'
        || raw?.email_projection_confidence === 'none'
        ? raw.email_projection_confidence
        : undefined,
      emailProjectionVersion: typeof raw?.email_projection_version === 'number'
        ? raw.email_projection_version
        : undefined,
      isInternal: raw?.is_internal || false,
      attachments: WidgetManager.mapAttachments(raw?.attachments),
      createdAt: raw?.created_at || new Date().toISOString(),
    };

    if (parsedMeta) {
      if (role === 'ai' && parsedMeta.ai_progress_state === 'checking') {
        message.aiProgressState = 'checking';
      }
      message.delayedTeamReply = parsedMeta.delayed_team_reply === true;
      message.captureEmail = parsedMeta.capture_email === true;
      if (typeof parsedMeta.waiting_message === 'string') message.waitingMessage = parsedMeta.waiting_message;
      if (typeof parsedMeta.visitor_feedback?.helpful === 'boolean') message.answerFeedback = parsedMeta.visitor_feedback.helpful;
      if (parsedMeta.ai_sources) message.sources = parsedMeta.ai_sources;
      if (parsedMeta.ai_confidence !== undefined) message.aiConfidence = parsedMeta.ai_confidence;
      if (['answer', 'clarify', 'conversational', 'confirmation', 'greeting', 'decline'].includes(parsedMeta.ai_reply_kind)) {
        message.aiReplyKind = parsedMeta.ai_reply_kind;
      }
      if (Array.isArray(parsedMeta.link_previews)) message.linkPreviews = parsedMeta.link_previews;
    }

    return message;
  }

  private canShowAIProgress(): boolean {
    const conversation = this.conversations.find((item) => item.id === this.activeConversationId);
    return conversation?.aiState !== 'escalated'
      && !['waiting_for_human', 'queued_for_human', 'after_hours_queue', 'assigned_to_human', 'resolved_by_human'].includes(conversation?.flowState || '');
  }

  private restoreAIProgress(): void {
    // History is projected by the server against the current turn/ownership,
    // so an old acknowledgment cannot restart a completed or handed-off loader.
    const latestReply = [...this.messages].reverse().find((message) => message.role !== 'customer');
    this.isAIThinking = latestReply?.aiProgressState === 'checking' && this.canShowAIProgress();
    this.aiProgressLabel = this.isAIThinking ? AI_PROGRESS_COPY.checking : undefined;
  }

  private isPublicMessage(msg: any): boolean {
    if (!msg || msg.is_internal) return false;
    if (msg.system_event_type && !['teammate_joined', 'delayed_team_reply'].includes(msg.system_event_type)) return false;
    try {
      const metadata = typeof msg.metadata === 'string' ? JSON.parse(msg.metadata) : msg.metadata;
      return metadata?.delivery_mode !== 'email_only';
    } catch { return true; }
  }

  private handleReceivedMessage(msg: any): void {
    if (!this.isPublicMessage(msg)) return;

    const responseId = typeof msg.id === 'string' ? msg.id : '';
    const stream = responseId ? this.aiResponseStreams.get(responseId) : undefined;
    if (stream) {
      stream.canonicalPayload = msg;
      this.maybeFinalizeAIResponseStream(stream);
      return;
    }

    this.commitReceivedMessage(msg);
  }

  private commitReceivedMessage(msg: any): void {
    if (!this.isPublicMessage(msg)) return;
    const newMsg = this.mapSupportMessage(msg);
    const existingIdx = this.messages.findIndex((message) => message.id === newMsg.id);
    const isNewReply = newMsg.systemEventType !== 'teammate_joined'
      && (existingIdx < 0 || this.messages[existingIdx].isStreaming);

    // Replace optimistic customer messages and transient AI stream placeholders.
    if (msg.sender_type === 'customer') {
      const pending = this.reconcilePendingOutgoingMessage(msg);
      const tempIdx = pending ? this.messages.findIndex(message => message.id === pending.id) : -1;
      if (tempIdx >= 0) {
        newMsg.clientId = this.messages[tempIdx].clientId || this.messages[tempIdx].id;
        this.messages[tempIdx] = newMsg;
        this.messages = [...this.messages];
      } else if (existingIdx >= 0) {
        this.messages[existingIdx] = newMsg;
        this.messages = [...this.messages];
      } else {
        this.messages = [...this.messages, newMsg];
      }
      if (pending?.expectsAIReply && this.wsConnection?.readyState === WebSocket.OPEN) {
        this.isAIThinking = true;
        this.aiProgressLabel = AI_PROGRESS_COPY.looking;
      }
    } else if (existingIdx >= 0) {
      this.messages[existingIdx] = newMsg;
      this.messages = [...this.messages];
    } else {
      this.messages = [...this.messages, newMsg];
    }

    this.messages.sort((a, b) => compareMessageOrder(a.createdAt, a.id, b.createdAt, b.id));

    if (msg.sender_type !== 'customer' && isNewReply) {
      this.isTyping = false;
      this.isAIThinking = newMsg.aiProgressState === 'checking' && this.canShowAIProgress();
      this.aiProgressLabel = this.isAIThinking ? AI_PROGRESS_COPY.checking : undefined;
      this.playReceivedMessageSound();
    }

    // Update conversation in the list (lastMessage preview + unread count + move to top).
    if (newMsg.conversationId && isNewReply) {
      const convIdx = this.conversations.findIndex((conversation) => conversation.id === newMsg.conversationId);
      const isActiveAndOpen = this.isConversationVisibleToUser(newMsg.conversationId);
      const nextUnreadCount = msg.sender_type !== 'customer' && !isActiveAndOpen ? 1 : 0;
      if (msg.sender_type !== 'customer' && newMsg.role !== 'system' && !isActiveAndOpen) {
        this.incrementTitleUnread(newMsg.conversationId);
      }
      if (convIdx >= 0) {
        const prev = this.conversations[convIdx];
        const isLatest = !prev.lastMessageAt || compareMessageOrder(newMsg.createdAt, '', prev.lastMessageAt, '') >= 0;
        const updated = {
          ...prev,
          lastMessage: isLatest ? newMsg.content : prev.lastMessage,
          lastMessageAt: isLatest ? newMsg.createdAt : prev.lastMessageAt,
          unreadCount: (msg.sender_type !== 'customer' && !isActiveAndOpen)
            ? (prev.unreadCount ?? 0) + 1
            : (prev.unreadCount ?? 0),
        };
        this.conversations = isLatest
          ? [updated, ...this.conversations.filter((_, index) => index !== convIdx)]
          : this.conversations.map((item, index) => index === convIdx ? updated : item);
      } else {
        this.conversations = [{
          id: newMsg.conversationId,
          subject: newMsg.content || 'Conversation',
          status: 'open',
          lastMessage: newMsg.content,
          lastMessageAt: newMsg.createdAt,
          unreadCount: nextUnreadCount,
        }, ...this.conversations];
      }

      if (this.activeConversationId === newMsg.conversationId && this.conversations.length > 0) {
        this.activeTeammate = this.conversations.find(
          (conversation) => conversation.id === newMsg.conversationId,
        )?.activeTeammate;
      }

      if (msg.sender_type !== 'customer' && isActiveAndOpen) {
        this.markConversationRead(newMsg.conversationId);
      }
    }

    this.syncUnreadCount();
    this.triggerCallback('onMessageReceived', msg);
    this.render();
  }

  private startAIResponseStream(payload: any): void {
    const responseId = typeof payload?.response_id === 'string' ? payload.response_id : '';
    const conversationId = typeof payload?.conversation_id === 'string' ? payload.conversation_id : '';
    if (!responseId || !conversationId) return;
    if (this.activeConversationId && this.activeConversationId !== conversationId) return;
    if (this.messages.some((message) => message.id === responseId && !message.isStreaming)) return;

    const prior = this.aiResponseStreams.get(responseId);
    if (prior?.revealTimer) clearTimeout(prior.revealTimer);

    const stream: AIResponseStreamState = {
      responseId,
      conversationId,
      lastSequence: 0,
      pendingChunks: [],
      displayedContent: '',
      revealTimer: null,
    };
    this.aiResponseStreams.set(responseId, stream);

    const role: Message['role'] = payload.sender_type === 'agent' || payload.sender_type === 'user'
      ? 'agent'
      : 'ai';
    const placeholder: Message = {
      id: responseId,
      conversationId,
      role,
      content: '',
      senderName: payload.sender_name || undefined,
      senderAvatar: payload.sender_avatar || undefined,
      isStreaming: true,
      isInternal: false,
      createdAt: payload.created_at || new Date().toISOString(),
    };
    this.messages = [...this.messages.filter((message) => message.id !== responseId), placeholder];
    this.isTyping = false;
    this.isAIThinking = false;
    this.aiProgressLabel = undefined;
    this.render();
  }

  private queueAIResponseDelta(payload: any): void {
    const responseId = typeof payload?.response_id === 'string' ? payload.response_id : '';
    const sequence = Number(payload?.sequence);
    const delta = typeof payload?.delta === 'string' ? payload.delta : '';
    const stream = this.aiResponseStreams.get(responseId);
    if (!stream || !Number.isInteger(sequence) || sequence <= stream.lastSequence || !delta) return;

    stream.lastSequence = sequence;
    stream.pendingChunks.push(delta);
    this.scheduleAIResponseReveal(stream);
  }

  private scheduleAIResponseReveal(stream: AIResponseStreamState): void {
    if (stream.revealTimer) return;
    if (stream.pendingChunks.length === 0) {
      this.maybeFinalizeAIResponseStream(stream);
      return;
    }

    stream.revealTimer = setTimeout(() => {
      stream.revealTimer = null;
      if (this.aiResponseStreams.get(stream.responseId) !== stream) return;
      const nextChunk = stream.pendingChunks.shift();
      if (nextChunk) {
        stream.displayedContent += nextChunk;
        this.messages = this.messages.map((message) => message.id === stream.responseId && message.isStreaming
          ? { ...message, content: stream.displayedContent }
          : message);
        this.render();
      }
      this.scheduleAIResponseReveal(stream);
    }, AI_STREAM_REVEAL_INTERVAL_MS);
  }

  private maybeFinalizeAIResponseStream(stream: AIResponseStreamState): void {
    if (!stream.canonicalPayload || stream.pendingChunks.length > 0 || stream.revealTimer) return;
    this.aiResponseStreams.delete(stream.responseId);
    this.commitReceivedMessage(stream.canonicalPayload);
  }

  private clearAIResponseStreams(removePlaceholders = true): void {
    for (const stream of this.aiResponseStreams.values()) {
      if (stream.revealTimer) clearTimeout(stream.revealTimer);
    }
    this.aiResponseStreams.clear();
    this.isAIThinking = false;
    if (removePlaceholders) {
      this.messages = this.messages.filter((message) => !message.isStreaming);
    }
    this.aiProgressLabel = undefined;
  }

  private launcherBubbleStorageKey(): string | null {
    return this.widgetKey ? `helpin_launcher_bubble_dismissed_${this.widgetKey}` : null;
  }

  private dismissLauncherBubble(): void {
    this.launcherBubbleDismissed = true;
    const key = this.launcherBubbleStorageKey();
    try {
      if (key) sessionStorage.setItem(key, '1');
    } catch { /* storage may be unavailable */ }
  }

  /** The bubble waits for the session's conversations so a returning visitor never sees it flash. */
  private shouldShowLauncherBubble(): boolean {
    if (this.launcherBubbleDismissed || !this.sessionToken || this.conversations.length > 0) return false;
    if (!this.widgetConfig?.quickOptions?.length || this.widgetConfig.quickOptionsShowWhenClosed === false) return false;
    const key = this.launcherBubbleStorageKey();
    try {
      if (key && sessionStorage.getItem(key) === '1') return false;
    } catch { /* storage may be unavailable */ }
    return true;
  }

  private sendQuickOption(option: WidgetQuickOption): void {
    this.currentView = 'conversation';
    if (!this.isOpen) {
      if (this.widgetConfig?.privacyNotice?.enabled) {
        this.resetActiveConversation();
        this.quickOptionDraft = option;
        this.openFromUser();
        return;
      }
      this.openFromUser();
    }
    this.handleSendMessage(option.label, { startNewConversation: true, quickOptionId: option.id });
  }

  private handleSendMessage(content: string, options: { startNewConversation?: boolean; attachmentIds?: string[]; quickOptionId?: string } = {}): void {
    if (!content.trim() && (!options.attachmentIds || options.attachmentIds.length === 0)) return;

    this.quickOptionDraft = undefined;
    if (options.startNewConversation) {
      this.resetActiveConversation();
    }

    // Optimistic update
    const pendingId = `temp-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`;
    const optimisticMsg: Message = {
      id: pendingId,
      clientId: pendingId,
      conversationId: this.activeConversationId || '',
      role: 'customer',
      content,
      deliveryStatus: 'sending',
      isInternal: false,
      createdAt: new Date().toISOString(),
    };
    this.messages = [...this.messages, optimisticMsg];
    const activeConversation = this.activeConversationId
      ? this.conversations.find((conversation) => conversation.id === this.activeConversationId)
      : undefined;
    const humanHandledFlowStates = new Set([
      'waiting_for_human',
      'queued_for_human',
      'after_hours_queue',
      'assigned_to_human',
      'resolved_by_human',
    ]);
    const expectsAIReply = Boolean(
      // Routed inboxes can disable AI. Let server progress events start their indicator.
      !options.quickOptionId &&
        this.widgetConfig?.features?.aiEnabled &&
        this.widgetConfig?.features?.aiFirst &&
        !this.messages.some((message) => message.role === 'agent') &&
        activeConversation?.aiState !== 'escalated' &&
        !humanHandledFlowStates.has(activeConversation?.flowState || ''),
    );
    this.playSentMessageSound();

    // Stop typing indicator before sending
    this.stopTyping();

    this.pendingOutgoingMessages.push({
      id: pendingId,
      content,
      attachmentIds: options.attachmentIds,
      conversationId: this.activeConversationId || undefined,
      queuedAt: Date.now(),
      lastSentConnection: -1,
      expectsAIReply,
      quickOptionId: options.quickOptionId,
    });
    this.persistPendingOutgoingMessages();
    this.flushPendingOutgoingMessages();
    this.schedulePendingStatusRender();
    this.render();
  }

  private pendingMessagesStorageKey(): string | null {
    return this.widgetKey ? `helpin_pending_messages_${this.widgetKey}` : null;
  }

  private restorePendingOutgoingMessages(): PendingOutgoingMessage[] {
    const key = this.pendingMessagesStorageKey();
    if (!key) return [];
    try {
      const parsed = JSON.parse(sessionStorage.getItem(key) || '[]');
      if (!Array.isArray(parsed)) return [];
      return parsed.filter((item): item is PendingOutgoingMessage =>
        Boolean(item && typeof item.id === 'string' && typeof item.content === 'string' && typeof item.queuedAt === 'number'),
      ).map((item) => ({ ...item, hasBeenSent: item.hasBeenSent || item.lastSentConnection >= 0, lastSentConnection: -1 }));
    } catch {
      return [];
    }
  }

  private persistPendingOutgoingMessages(): void {
    const key = this.pendingMessagesStorageKey();
    if (!key) return;
    try {
      if (this.pendingOutgoingMessages.length === 0) {
        sessionStorage.removeItem(key);
      } else {
        sessionStorage.setItem(key, JSON.stringify(this.pendingOutgoingMessages));
      }
    } catch { /* storage may be unavailable */ }
  }

  private requiresEmailForChat(): boolean {
    const features = this.widgetConfig?.features;
    if (!features?.forceIdentify || this.currentEmail || this.config?.user?.email) return false;
    const conversation = this.conversations.find(item => item.id === this.activeConversationId);
    return widgetEmailCollectionState(features, conversation, this.messages).due;
  }

  private flushPendingOutgoingMessages(): void {
    if (this.waitingForEmail || this.requiresEmailForChat()) return;
    if (this.wsConnection?.readyState !== WebSocket.OPEN || this.connectionStatus !== 'connected') return;

    let selectedConversationId: string | undefined;
    let newConversationStarted = false;
    for (const pending of this.pendingOutgoingMessages) {
      if (pending.lastSentConnection === this.connectionGeneration) continue;

      if (pending.conversationId && pending.conversationId !== selectedConversationId) {
        this.wsSend('conversation:select', { conversation_id: pending.conversationId });
        selectedConversationId = pending.conversationId;
      } else if (!pending.conversationId && !newConversationStarted) {
        // A second compose action must share the conversation being created.
        if (this.creatingConversation) continue;
        this.creatingConversation = true;
        this.wsSend('conversation:new', {});
        newConversationStarted = true;
        selectedConversationId = undefined;
      }

      const payload: Record<string, unknown> = { content: pending.content };
      if (pending.attachmentIds && pending.attachmentIds.length > 0) {
        payload.attachment_ids = pending.attachmentIds;
      }
      if (pending.quickOptionId) {
        payload.quick_option_id = pending.quickOptionId;
      }
      this.wsSend('message:send', payload);
      pending.lastSentConnection = this.connectionGeneration;
      pending.hasBeenSent = true;
    }
    this.persistPendingOutgoingMessages();
    this.schedulePendingHistorySync();
  }

  private getVisiblePendingMessageCount(): number {
    const visibleBefore = Date.now() - OUTGOING_STATUS_DELAY_MS;
    return this.pendingOutgoingMessages.filter((message) => message.queuedAt <= visibleBefore).length;
  }

  private schedulePendingStatusRender(): void {
    if (this.pendingStatusTimer) {
      clearTimeout(this.pendingStatusTimer);
      this.pendingStatusTimer = null;
    }
    const now = Date.now();
    const nextVisibleAt = this.pendingOutgoingMessages
      .map((message) => message.queuedAt + OUTGOING_STATUS_DELAY_MS)
      .filter((visibleAt) => visibleAt > now)
      .sort((a, b) => a - b)[0];
    if (nextVisibleAt === undefined) return;
    this.pendingStatusTimer = setTimeout(() => {
      this.pendingStatusTimer = null;
      this.render();
      this.schedulePendingStatusRender();
    }, Math.max(0, nextVisibleAt - now));
  }

  private reconcilePendingOutgoingMessage(raw: any): PendingOutgoingMessage | null {
    if (!raw?.id || this.seenCustomerMessageIds.has(raw.id)) return null;
    this.seenCustomerMessageIds.add(raw.id);
    const createdAt = new Date(raw.created_at || 0).getTime();
    const pendingIndex = this.pendingOutgoingMessages.findIndex((pending) =>
      (pending.hasBeenSent || pending.lastSentConnection >= 0)
      && pending.content.trim() === (raw.content || '').trim()
      && (!pending.conversationId || pending.conversationId === raw.conversation_id)
      && (!createdAt || createdAt >= pending.queuedAt - 5 * 60_000),
    );
    if (pendingIndex < 0) return null;
    const [pending] = this.pendingOutgoingMessages.splice(pendingIndex, 1);
    this.persistPendingOutgoingMessages();
    this.schedulePendingStatusRender();
    if (this.pendingOutgoingMessages.length === 0 && this.pendingHistoryTimer) {
      clearTimeout(this.pendingHistoryTimer);
      this.pendingHistoryTimer = null;
    }
    return pending;
  }

  private reconcilePendingMessagesWithHistory(rawMessages: any[]): void {
    for (const raw of rawMessages) {
      if (raw?.sender_type === 'customer') this.reconcilePendingOutgoingMessage(raw);
    }
  }

  private schedulePendingHistorySync(): void {
    if (this.pendingHistoryTimer || !this.activeConversationId) return;
    const conversationId = this.activeConversationId;
    if (!this.pendingOutgoingMessages.some(pending => pending.conversationId === conversationId
      && pending.lastSentConnection === this.connectionGeneration)) return;
    // Recover a lost acknowledgment from saved history without sending the
    // customer's message again and creating a duplicate support request.
    this.pendingHistoryTimer = setTimeout(() => {
      this.pendingHistoryTimer = null;
      if (this.connectionStatus === 'connected' && this.activeConversationId === conversationId
        && this.pendingOutgoingMessages.some(pending => pending.conversationId === conversationId)) {
        this.wsSend('conversation:select', { conversation_id: conversationId });
      }
    }, OUTGOING_HISTORY_SYNC_DELAY_MS);
  }

  private restorePendingMessagesIntoThread(): void {
    for (const pending of this.pendingOutgoingMessages) {
      if (pending.conversationId !== this.activeConversationId) continue;
      if (this.messages.some((message) => message.id === pending.id)) continue;
      this.messages.push({
        id: pending.id,
        clientId: pending.id,
        conversationId: pending.conversationId || '',
        role: 'customer',
        content: pending.content,
        deliveryStatus: 'sending',
        isInternal: false,
        createdAt: new Date(pending.queuedAt).toISOString(),
      });
    }
  }

  private async handleUploadAttachment(file: File, _localId: string, options?: AttachmentUploadOptions): Promise<{ attachmentId: string; url: string }> {
    return uploadAttachment(this.host, this.sessionToken || '', file, { ...options, onTelemetry: this.reportTelemetry });
  }

  private keepaliveTimer: ReturnType<typeof setInterval> | null = null;
  private typingTimer: ReturnType<typeof setTimeout> | null = null;
  private isSendingTyping = false;
  private lastTypingSentAt = 0;

  private handleTyping(content: string): void {
    if (!this.sessionToken) {
      if (import.meta.env.DEV) console.debug('[helpin] typing skipped — no session token');
      return;
    }

    const now = Date.now();
    const wasTyping = this.isSendingTyping;
    const shouldSendContent = now - this.lastTypingSentAt >= 300;

    if (!wasTyping || shouldSendContent) {
      this.isSendingTyping = true;
      this.lastTypingSentAt = now;
      if (this.wsConnection?.readyState === WebSocket.OPEN) {
        if (import.meta.env.DEV) console.debug('[helpin] sending typing:start via WS, conversationId:', this.activeConversationId);
        this.wsSend('typing:start', { content });
      } else if (!wasTyping) {
        // Only send HTTP fallback on the initial typing:start (no content preview over HTTP)
        if (import.meta.env.DEV) console.debug('[helpin] sending typing:start via HTTP fallback');
        void this.sendTypingHTTP(true);
      }
    }

    if (this.typingTimer) clearTimeout(this.typingTimer);
    this.typingTimer = setTimeout(() => {
      this.isSendingTyping = false;
      this.lastTypingSentAt = 0;
      if (this.wsConnection?.readyState === WebSocket.OPEN) {
        this.wsSend('typing:stop', {});
      } else {
        void this.sendTypingHTTP(false);
      }
    }, 5000);
  }

  private stopTyping(): void {
    if (this.isSendingTyping) {
      if (this.wsConnection?.readyState === WebSocket.OPEN) {
        this.wsSend('typing:stop', {});
      } else {
        void this.sendTypingHTTP(false);
      }
    }
    this.isSendingTyping = false;
    if (this.typingTimer) {
      clearTimeout(this.typingTimer);
      this.typingTimer = null;
    }
  }

  private async sendTypingHTTP(isTyping: boolean): Promise<void> {
    if (!this.sessionToken) return;
    try {
      await fetch(widgetURL(this.host, '/widget/typing'), {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ session_token: this.sessionToken, is_typing: isTyping }),
      });
    } catch (error) {
      console.error('Failed to send typing indicator:', error);
    }
  }

  private async handleAnswerFeedback(messageId: string, helpful: boolean): Promise<boolean> {
    if (!this.sessionToken) throw new Error('Please reconnect to save feedback.');
    const response = await fetch(widgetURL(this.host, `/widget/messages/${encodeURIComponent(messageId)}/feedback`), {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ session_token: this.sessionToken, helpful }),
    });
    if (!response.ok) throw new Error('Could not save feedback.');
    const payload = await response.json();
    if (typeof payload.feedback?.helpful !== 'boolean') throw new Error('Invalid feedback response.');
    const saved = payload.feedback.helpful as boolean;
    this.messages = this.messages.map(message => message.id === messageId ? { ...message, answerFeedback: saved } : message);
    this.render();
    return saved;
  }

  private csatStorageKey(conversationId: string): string | null {
    return this.widgetKey ? `helpin_csat_${this.widgetKey}_${conversationId}` : null;
  }

  private hasSubmittedCsat(conversationId: string): boolean {
    if (this.conversations.some((conversation) => conversation.id === conversationId && conversation.csatRating !== undefined)) {
      return true;
    }
    const key = this.csatStorageKey(conversationId);
    if (!key) return false;
    try {
      return localStorage.getItem(key) === '1';
    } catch {
      return false;
    }
  }

  private async handleCsatSubmit(rating: number, feedback?: string): Promise<void> {
    const conversationId = this.activeConversationId;
    if (!conversationId || rating < 1 || rating > 5) return;
    if (!this.sessionToken) throw new Error('Please reconnect to send feedback.');

    const comment = feedback?.trim() || '';
    let response: Response;
    try {
      response = await fetch(widgetURL(this.host, `/widget/conversations/${encodeURIComponent(conversationId)}/csat`), {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ session_token: this.sessionToken, rating, comment }),
      });
    } catch {
      throw new Error('Could not send your feedback. Check your connection and try again.');
    }
    if (!response.ok) {
      throw new Error(response.status === 409 ? 'This conversation can no longer be rated.' : 'Could not send your feedback. Please try again.');
    }

    const key = this.csatStorageKey(conversationId);
    if (key) {
      try { localStorage.setItem(key, '1'); } catch { /* storage may be unavailable */ }
    }
    this.conversations = this.conversations.map((conversation) =>
      conversation.id === conversationId ? { ...conversation, csatRating: rating } : conversation);

    const track = (globalThis as any).helpin?.track;
    if (typeof track === 'function') {
      track('support_conversation_csat', {
        conversation_id: conversationId,
        rating,
        feedback: comment || undefined,
        handled_by: this.messages.some((message) => message.role === 'agent') ? 'human' : 'ai',
      });
    }
  }

  private async handleCaptureEmail(email: string, phone = ''): Promise<void> {
    if (!this.widgetKey || !this.anonymousId || !email) {
      throw new Error('Unable to save email without an active visitor.');
    }
    const widgetKey = this.widgetKey;
    const anonymousId = this.anonymousId;
    const response = await fetch(widgetURL(this.host, '/widget/identify'), {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        api_key: this.widgetKey,
        anonymous_id: this.anonymousId,
        email,
        ...(phone ? { phone } : {}),
        source: 'widget_prechat',
      }),
    });
    const result = await response.json();
    if (!response.ok || result.success !== true) throw new Error('Unable to save email.');
    if (this.widgetKey !== widgetKey || this.anonymousId !== anonymousId || this.isShutdown) {
      throw new Error('Visitor session changed while saving email.');
    }
    // A follow-up phone save updates the same contact after email capture has completed.
    if (phone && this.currentEmail === email && this.preChatDone) return;
    this.currentEmail = email;
    this.waitingForEmail = false;
    this.flushPendingOutgoingMessages();
    persistIdentity(widgetKey, email, '');
    this.preChatDone = true;
    try { localStorage.setItem(`helpin_prechat_${this.widgetKey}`, '1'); } catch { /* storage may be unavailable */ }
    this.triggerCallback('onUserEmailSupplied', email);
    this.render();
  }

  private async handlePreChatSubmit(data: { phone: string; email: string }): Promise<void> {
    if (data.email) {
      await this.handleCaptureEmail(data.email, data.phone);
      const track = (globalThis as any).helpin?.track;
      if (typeof track === 'function') track('lead', { email: data.email });
      return;
    }
    // Optional capture may be skipped. Phone-only capture retains the existing WS path.
    if (data.phone && this.wsConnection?.readyState === WebSocket.OPEN) {
      this.wsSend('session:upgrade', { email: '', phone: data.phone, source: 'widget_prechat' });
    }
    this.preChatDone = true;
    if (this.widgetKey) {
      try { localStorage.setItem(`helpin_prechat_${this.widgetKey}`, '1'); } catch { /* storage may be unavailable */ }
    }
    this.render();
  }

  // ─── Image Lightbox (rendered in parent document, outside shadow DOM) ───

  private showImageLightbox(src: string, _alt: string): void {
    // Remove any existing lightbox
    this.dismissImageLightbox();

    const overlay = document.createElement('div');
    overlay.id = 'helpin-image-lightbox';
    overlay.style.cssText = `
      position: fixed; inset: 0; z-index: 2147483647;
      display: flex; align-items: center; justify-content: center;
      background: rgba(0, 0, 0, 0.85); backdrop-filter: blur(4px);
      cursor: zoom-out; animation: helpin-lb-fade-in 0.15s ease;
    `;

    const img = document.createElement('img');
    img.src = src;
    img.style.cssText = `
      max-width: 90vw; max-height: 90vh; object-fit: contain;
      border-radius: 8px; box-shadow: 0 8px 32px rgba(0,0,0,0.4);
      cursor: default;
    `;
    img.onclick = (e) => e.stopPropagation();

    const closeBtn = document.createElement('button');
    closeBtn.innerHTML = `<svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="white" stroke-width="2" stroke-linecap="round"><line x1="18" y1="6" x2="6" y2="18"/><line x1="6" y1="6" x2="18" y2="18"/></svg>`;
    closeBtn.style.cssText = `
      position: absolute; top: 16px; right: 16px;
      width: 36px; height: 36px; border-radius: 50%;
      background: rgba(255,255,255,0.15); border: none;
      display: flex; align-items: center; justify-content: center;
      cursor: pointer; transition: background 0.15s;
    `;
    closeBtn.onmouseenter = () => { closeBtn.style.background = 'rgba(255,255,255,0.25)'; };
    closeBtn.onmouseleave = () => { closeBtn.style.background = 'rgba(255,255,255,0.15)'; };
    closeBtn.onclick = () => this.dismissImageLightbox();

    overlay.onclick = () => this.dismissImageLightbox();
    overlay.appendChild(img);
    overlay.appendChild(closeBtn);

    // Add fade-in animation
    const style = document.createElement('style');
    style.id = 'helpin-lb-style';
    style.textContent = `@keyframes helpin-lb-fade-in { from { opacity: 0; } to { opacity: 1; } }`;
    document.head.appendChild(style);

    document.body.appendChild(overlay);

    // Close on Escape key
    const handleEscape = (e: KeyboardEvent) => {
      if (e.key === 'Escape') this.dismissImageLightbox();
    };
    document.addEventListener('keydown', handleEscape);
    (overlay as any)._escHandler = handleEscape;
  }

  private dismissImageLightbox(): void {
    const existing = document.getElementById('helpin-image-lightbox');
    if (existing) {
      if ((existing as any)._escHandler) {
        document.removeEventListener('keydown', (existing as any)._escHandler);
      }
      existing.remove();
    }
    document.getElementById('helpin-lb-style')?.remove();
  }

  // ─── Escalation ────────────────────────────────────────────

  private handleEscalateToHuman(): void {
    if (!this.activeConversationId) return;

    const conversation = this.conversations.find((c) => c.id === this.activeConversationId);
    if (conversation?.aiState === 'escalated' || this.escalationRequestsInFlight.has(this.activeConversationId)) {
      return;
    }

    if (this.wsConnection?.readyState === WebSocket.OPEN) {
      this.escalationRequestsInFlight.add(this.activeConversationId);
      try {
        this.wsSend('conversation:escalate', {});
      } catch (error) {
        this.escalationRequestsInFlight.delete(this.activeConversationId);
        throw error;
      }
    } else {
      console.error('Failed to escalate to human: WebSocket not connected');
    }
  }

  // ─── Conversation Switching ─────────────────────────────────

  private handleSelectConversation(conversationId: string): void {
    this.waitingForEmail = false;
    this.clearAIResponseStreams();
    this.activeConversationId = conversationId;
    this.activeTeammate = this.conversations.find((conversation) => conversation.id === conversationId)?.activeTeammate;

    // Request messages for this conversation via WS (also marks it read server-side)
    if (this.wsConnection?.readyState === WebSocket.OPEN) {
      this.wsSend('conversation:select', { conversation_id: conversationId });
    }

    // Clear local unread count for this conversation immediately (optimistic)
    const convIdx = this.conversations.findIndex(c => c.id === conversationId);
    if (convIdx >= 0 && this.conversations[convIdx].unreadCount) {
      const updated = { ...this.conversations[convIdx], unreadCount: 0 };
      this.conversations = this.conversations.map((c, i) => i === convIdx ? updated : c);
      this.syncUnreadCount();
    }
    this.clearTitleUnread(conversationId);

    // Clear current messages while loading
    this.messages = [];
    this.currentView = 'conversation';
    this.render();
  }

  private handleStartNewConversation(): void {
    this.resetActiveConversation();
    this.currentView = 'conversation';

    // Tell server to clear the session's conversation_id so next message creates a new one
    if (this.wsConnection?.readyState === WebSocket.OPEN) {
      this.wsSend('conversation:new', {});
    }

    this.render();
  }

  // ─── API / Session ─────────────────────────────────────────

  private async fetchWidgetConfig(): Promise<void> {
    if (!this.config?.widgetKey) return;

    // Try localStorage cache first
    const cached = getCachedConfig(this.config.widgetKey);
    if (cached) {
      this.widgetConfig = normalizeWidgetConfig(cached);
      this.ensureWidget();
      this.render();
      return;
    }

    try {
      const response = await fetch(
        widgetURL(this.host, `/widget/config?widget_key=${encodeURIComponent(this.config.widgetKey)}`)
      );

      if (!response.ok) {
        throw new Error(`Config fetch failed: ${response.status}`);
      }

      this.widgetConfig = normalizeWidgetConfig(await response.json());

      // Cache in localStorage
      if (this.widgetConfig && this.config.widgetKey) {
        cacheConfig(this.config.widgetKey, this.widgetConfig);
      }

      this.ensureWidget();
      this.render();
    } catch (error) {
      console.error('Failed to fetch widget config:', error);
    }
  }

  // ─── WebSocket (WS-first) ─────────────────────────────────

  private connectWebSocket(): void {
    if (this.isShutdown || !this.widgetKey) return;

    this.connectionStatus = 'connecting';
    this.creatingConversation = false;
    this.render();
    let sessionJoined = false;
    const connectionStartedAt = Date.now();

    try {
      // Connect with just widget_key (unauthenticated)
      this.wsConnection = new WebSocket(
        widgetSocketURL(this.host, this.widgetKey)
      );

      this.wsConnection.onopen = () => {
        this.connectionGeneration++;
        this.render();

        // Send session:create or session:restore
        const storedSession = this.widgetKey ? getStoredSession(this.widgetKey) : null;
        if (storedSession) {
          this.wsSend('session:restore', { session_token: storedSession.session_token, locale: typeof navigator !== 'undefined' ? navigator.language : '' });
        } else {
          this.wsSend('session:create', {
            anonymous_id: this.anonymousId || '',
            page_url: typeof window !== 'undefined' ? window.location.href : '',
            page_title: typeof document !== 'undefined' ? document.title : '',
            user_agent: typeof navigator !== 'undefined' ? navigator.userAgent : '',
            timezone: Intl?.DateTimeFormat?.()?.resolvedOptions?.()?.timeZone || '',
            locale: typeof navigator !== 'undefined' ? navigator.language : '',
          });
        }
      };

      this.wsConnection.onmessage = (event) => {
        try {
          const data = JSON.parse(event.data);
          if (data.type === 'session:joined') sessionJoined = true;
          this.handleWSMessage(data);
        } catch {
          console.error('Failed to parse WebSocket message');
        }
      };

      this.wsConnection.onclose = (event) => {
        if (this.isShutdown) return;
        // Only a clean normal close of an established session is expected.
        // Going-away, policy errors and abnormal closes remain visible as failures.
        this.reportTelemetry({
          stage: 'connection',
          outcome: sessionJoined && event.wasClean && event.code === 1000 ? 'closed' : 'error',
          duration_ms: Date.now() - connectionStartedAt,
          close_code: event.code,
        });

        const now = Date.now();
        if (this.connectionIssueStartedAt === null) {
          this.connectionIssueStartedAt = now;
        }

        this.creatingConversation = false;
        if (this.pendingHistoryTimer) clearTimeout(this.pendingHistoryTimer);
        this.pendingHistoryTimer = null;
        this.connectionStatus = 'disconnected';
        this.clearAIResponseStreams();
        this.isAIThinking = false;
        this.render();

        // Server rejected before WS upgrade (e.g. invalid widget key → HTTP 400).
        // Code 1006 = abnormal closure (no close frame received — typical for HTTP rejection).
        const maxRetries = this.wsHasConnected ? MAX_WS_RETRIES : MAX_WS_INITIAL_RETRIES;
        const reconnectWindowElapsed = this.wsHasConnected
          && this.connectionIssueStartedAt !== null
          && now - this.connectionIssueStartedAt >= MAX_AUTO_RECONNECT_WINDOW_MS;
        const shouldSurfaceFailure = this.wsRetryCount >= maxRetries || reconnectWindowElapsed;

        if (shouldSurfaceFailure) {
          if (!this.wsHasConnected) {
            console.error(
              `Helpin widget: failed to connect after ${MAX_WS_INITIAL_RETRIES} attempts. ` +
              'Continuing to retry in the background.'
            );
          } else if (reconnectWindowElapsed) {
            console.error('Helpin widget: reconnect window exceeded, continuing background retries');
          } else {
            console.error(`Helpin widget: lost connection after ${MAX_WS_RETRIES} retries, continuing background retries`);
          }
          this.connectionStatus = 'failed';
          this.render();
        }

        const delayCap = shouldSurfaceFailure ? MAX_BACKGROUND_RETRY_DELAY_MS : WS_MAX_DELAY_MS;
        const delay = Math.min(
          WS_BASE_DELAY_MS * Math.pow(2, this.wsRetryCount) + Math.random() * 1000,
          delayCap
        );
        this.wsRetryCount++;

        if (this.wsRetryTimer) {
          clearTimeout(this.wsRetryTimer);
        }
        this.wsRetryTimer = setTimeout(() => {
          this.wsRetryTimer = null;
          this.connectWebSocket();
        }, delay);
      };

      this.wsConnection.onerror = (event) => {
        console.error('WebSocket error:', event);
      };
    } catch (error) {
      console.error('WebSocket connection failed:', error);
      this.connectionStatus = 'failed';
      this.render();
    }
  }

  /** Map snake_case attachment payloads from the API to camelCase Attachment objects. */
  private static mapAttachments(raw: any[] | undefined): any[] | undefined {
    if (!raw || !Array.isArray(raw) || raw.length === 0) return undefined;
    return raw.map((a: any) => ({
      id: a.id,
      fileKey: a.file_key,
      fileName: a.file_name,
      fileType: a.file_type,
      fileSize: a.file_size,
      url: a.url,
    }));
  }

  private handleWSMessage(data: { type: string; data?: any }): void {
    switch (data.type) {
      case 'email_verification:changed':
        this.verificationRevision++;
        this.render();
        break;
      case 'session:joined': {
        this.verificationRevision++;
        this.clearAIResponseStreams();
        const payload = data.data;
        this.sessionToken = payload.session_token;
        this.reportTelemetry({ stage: 'connection', outcome: 'success', duration_ms: 0 });

        // Persist session to a shared root-domain cookie.
        if (this.widgetKey && payload.session_token && payload.expires_at) {
          persistSession(this.widgetKey, payload.session_token, payload.expires_at);
        }

        // Load conversations list from server
        if (payload.conversations && payload.conversations.length > 0) {
          this.conversations = payload.conversations.map((c: any) => this.mapConversation(c));
        }

        // Set active conversation from messages (if session has one)
        if (payload.messages && payload.messages.length > 0 && payload.messages[0].conversation_id) {
          this.activeConversationId = payload.messages[0].conversation_id;
          this.activeTeammate = this.mapActiveTeammate(payload.active_teammate)
            || this.conversations.find((c) => c.id === this.activeConversationId)?.activeTeammate;
          // Auto-navigate to the active conversation so the user resumes where they left off
          this.currentView = 'conversation';
        }

        // Reconnect history is authoritative, including an empty public history.
        const history = Array.isArray(payload.messages)
          ? payload.messages.filter((message: any) => this.isPublicMessage(message))
          : [];
        this.messages = history.map((message: any) => this.mapSupportMessage(message));
        this.restoreAIProgress();
        this.reconcilePendingMessagesWithHistory(history);
        this.restorePendingMessagesIntoThread();

        const hashConversationId = this.getConversationIdFromHash();
        if (hashConversationId && this.conversations.some((c) => c.id === hashConversationId)) {
          this.activeConversationId = hashConversationId;
          this.currentView = 'conversation';
          this.isVisible = true;
          this.isOpen = true;
          if (this.wsConnection?.readyState === WebSocket.OPEN) {
            this.wsSend('conversation:select', { conversation_id: hashConversationId });
          }
        }

        this.wsRetryCount = 0;
        this.wsHasConnected = true;
        this.connectionIssueStartedAt = null;
        this.connectionStatus = 'connected';
        this.syncUnreadCount();

        // Keep three heartbeat opportunities inside the server's 90-second
        // visitor-presence TTL so one delayed browser timer does not make an
        // active visitor appear offline.
        if (this.keepaliveTimer) {
          clearInterval(this.keepaliveTimer);
        }
        this.keepaliveTimer = setInterval(() => {
          if (this.wsConnection?.readyState === WebSocket.OPEN) {
            this.wsSend('ping', {});
          }
        }, 30_000);

        // If session was restored as identified, store email to skip pre-chat
        if (!payload.is_anonymous && payload.customer_email) {
          this.currentEmail = payload.customer_email;
        }

        // If session is anonymous, try to auto-upgrade from boot config or stored identity
        if (payload.is_anonymous) {
          const bootEmail = this.config?.user?.email;
          const storedIdentity = this.widgetKey ? getStoredIdentity(this.widgetKey) : null;
          const email = bootEmail || storedIdentity?.email;
          const bootUser = this.config?.user;
          const firstName = (bootEmail ? (bootUser?.firstName || bootUser?.first_name) : storedIdentity?.firstName) || '';
          const lastName = (bootEmail ? (bootUser?.lastName || bootUser?.last_name) : storedIdentity?.lastName) || '';
          const name = buildWidgetUserDisplayName(
            firstName,
            lastName,
            bootEmail ? bootUser?.name : storedIdentity?.name,
          );

          if (email) {
            this.wsSend('session:upgrade', {
              email,
              name,
              first_name: firstName,
              last_name: lastName,
              source: bootEmail ? 'sdk_identify' : 'stored_identity',
              company: bootUser?.company,
            });
            this.currentEmail = email;
          }
        }

        this.flushPendingOutgoingMessages();

        this.render();
        break;
      }

      case 'session:error': {
        // Token invalid — clear and retry with session:create
        if (this.widgetKey) {
          clearSession(this.widgetKey);
        }
        this.sessionToken = null;

        // Send session:create as retry on same connection
        this.wsSend('session:create', {
          anonymous_id: this.anonymousId || '',
          page_url: typeof window !== 'undefined' ? window.location.href : '',
          page_title: typeof document !== 'undefined' ? document.title : '',
          user_agent: typeof navigator !== 'undefined' ? navigator.userAgent : '',
          timezone: Intl?.DateTimeFormat?.()?.resolvedOptions?.()?.timeZone || '',
          locale: typeof navigator !== 'undefined' ? navigator.language : '',
        });
        break;
      }

      case 'session:upgraded':
        if (this.currentEmail || this.config?.user?.email) {
          this.waitingForEmail = false;
          this.flushPendingOutgoingMessages();
        }
        this.render();
        break;

      case 'session:revoked':
        // Server confirmed revoke — cleanup handled by shutdown()
        break;

      case 'message:updated': {
        const raw = data.data;
        if (!this.isPublicMessage(raw)) break;
        const updated = this.mapSupportMessage(raw);
        this.messages = this.messages.map(message => message.id === updated.id
          ? { ...message, ...updated, attachments: updated.attachments ?? message.attachments, answerFeedback: updated.answerFeedback ?? message.answerFeedback }
          : message);
        this.render();
        break;
      }

      case 'message:received': {
        this.reportTelemetry({ stage: 'message', outcome: 'success', duration_ms: 0 });
        this.handleReceivedMessage(data.data);
        break;
      }

      case 'conversation:created': {
        const convId = data.data?.conversation_id;
        if (convId) {
          if (this.creatingConversation) {
            for (const pending of this.pendingOutgoingMessages) {
              if (!pending.conversationId) pending.conversationId = convId;
            }
            this.creatingConversation = false;
            this.persistPendingOutgoingMessages();
          }
          this.activeConversationId = convId;
          this.activeTeammate = undefined;
          // Add new conversation to the list with real server ID
          if (!this.conversations.some(c => c.id === convId)) {
            const lastCustomerMsg = [...this.messages].reverse().find(m => m.role === 'customer');
            const preview = lastCustomerMsg?.content;
            this.conversations = [{
              id: convId,
              subject: preview ? (preview.length > 100 ? preview.slice(0, 100) + '...' : preview) : 'New conversation',
              status: 'open',
              lastMessage: preview,
              lastMessageAt: new Date().toISOString(),
            }, ...this.conversations];
          }
          this.flushPendingOutgoingMessages();
          this.triggerCallback('onConversationStarted', convId);
          this.render();
        }
        break;
      }

      case 'ai:progress': {
        const stage = typeof data.data?.stage === 'string' ? data.data.stage : '';
        const conversationId = typeof data.data?.conversation_id === 'string'
          ? data.data.conversation_id
          : '';
        if (conversationId && (!this.activeConversationId || this.activeConversationId === conversationId) && this.canShowAIProgress()) {
          this.aiProgressLabel = AI_PROGRESS_COPY[stage] || AI_PROGRESS_COPY.looking;
          this.isAIThinking = true;
          this.render();
        }
        break;
      }

      case 'ai:response:start':
        this.startAIResponseStream(data.data);
        break;

      case 'ai:response:delta':
        this.queueAIResponseDelta(data.data);
        break;

      case 'ai:response:complete': {
        const responseId = typeof data.data?.response_id === 'string' ? data.data.response_id : '';
        const stream = this.aiResponseStreams.get(responseId);
        if (stream) {
          this.maybeFinalizeAIResponseStream(stream);
        }
        break;
      }

      case 'typing:start': {
        // Hub already filters out widget's own typing — this is always agent-origin
        this.isTyping = true;
        const typingData = data.data;
        if (typingData) {
          this.typingAgentName = typingData.agent_name || undefined;
          this.typingAgentAvatar = typingData.agent_avatar || undefined;
        }
        this.render();
        break;
      }

      case 'typing:stop':
        this.isTyping = false;
        this.typingAgentName = undefined;
        this.typingAgentAvatar = undefined;
        this.render();
        break;

      case 'ai:thinking:start':
        if (data.data?.conversation_id && data.data.conversation_id !== this.activeConversationId) break;
        this.isAIThinking = true;
        this.aiProgressLabel ||= AI_PROGRESS_COPY.looking;
        this.render();
        break;

      case 'ai:thinking:stop':
        if (data.data?.conversation_id && data.data.conversation_id !== this.activeConversationId) break;
        this.isAIThinking = false;
        this.aiProgressLabel = undefined;
        this.render();
        break;

      case 'conversations:listed': {
        const convs = data.data?.conversations;
        if (Array.isArray(convs)) {
          // Some server pushes omit ratings; keep one already known here.
          const knownRatings = new Map(this.conversations
            .filter((conversation) => conversation.csatRating !== undefined)
            .map((conversation) => [conversation.id, conversation.csatRating]));
          this.conversations = convs.map((c: any) => {
            const mapped = this.mapConversation(c);
            const conversation = mapped.csatRating === undefined && knownRatings.has(mapped.id)
              ? { ...mapped, csatRating: knownRatings.get(mapped.id) }
              : mapped;
            if (conversation.aiState === 'escalated') {
              this.escalationRequestsInFlight.delete(conversation.id);
            }
            return {
              ...conversation,
              unreadCount: (this.isOpen && this.currentView === 'conversation' && this.activeConversationId === c.id)
                ? 0
                : conversation.unreadCount,
            };
          });
          if (this.activeConversationId) {
            this.activeTeammate = this.conversations.find((c) => c.id === this.activeConversationId)?.activeTeammate;
          }
          if (this.widgetConfig?.features.emailCaptureTiming === 'before_handoff') {
            this.waitingForEmail = this.requiresEmailForChat();
          }
          this.syncUnreadCount();
          this.render();
        }
        break;
      }

      case 'conversation:messages': {
        const msgs = data.data?.messages;
        if (Array.isArray(msgs)) {
          this.clearAIResponseStreams();
          this.activeTeammate = this.mapActiveTeammate(data.data?.active_teammate)
            || (this.activeConversationId ? this.conversations.find((c) => c.id === this.activeConversationId)?.activeTeammate : undefined);
          const history = msgs.filter((m: any) => this.isPublicMessage(m));
          this.reconcilePendingMessagesWithHistory(history);
          this.messages = history.map((m: any) => this.mapSupportMessage(m));
          this.restorePendingMessagesIntoThread();
          this.isTyping = false;
          this.restoreAIProgress();
          this.render();
        }
        break;
      }

      case 'conversation:escalated': {
        if (!data.data?.conversation_id || data.data.conversation_id === this.activeConversationId) {
          this.isAIThinking = false;
          this.aiProgressLabel = undefined;
        }
        this.activeTeammate = this.mapActiveTeammate(data.data?.active_teammate) || this.activeTeammate;
        const conversationId = typeof data.data?.conversation_id === 'string'
          ? data.data.conversation_id
          : this.activeConversationId;
        if (conversationId) {
          this.escalationRequestsInFlight.delete(conversationId);
          this.conversations = this.conversations.map((conversation) => {
            if (conversation.id !== conversationId) return conversation;
            return {
              ...conversation,
              aiState: 'escalated',
              flowState: data.data?.flow_state || conversation.flowState,
              handoffState: data.data?.handoff_state || conversation.handoffState,
              handoffStartedAt: data.data?.handoff_started_at || conversation.handoffStartedAt,
              activeTeammate: this.activeTeammate || conversation.activeTeammate,
            };
          });
        }
        this.render();
        break;
      }

      case 'teammate:presence': {
        const userId = typeof data.data?.user_id === 'string' ? data.data.user_id : '';
        const status = data.data?.status;
        if (!userId || (status !== 'online' && status !== 'away' && status !== 'offline')) {
          break;
        }

        const configChanged = this.updateAvailableTeammateStatus(userId, status);

        this.conversations = this.conversations.map((conversation) => {
          const teammate = conversation.activeTeammate;
          if (!teammate || teammate.userId !== userId) {
            return conversation;
          }
          return {
            ...conversation,
            activeTeammate: {
              userId: teammate.userId,
              name: teammate.name,
              avatarUrl: teammate.avatarUrl,
              status,
            },
          };
        });

        let shouldRender = configChanged;
        const activeTeammate = this.activeTeammate;
        if (activeTeammate && activeTeammate.userId === userId) {
          this.activeTeammate = {
            userId: activeTeammate.userId,
            name: activeTeammate.name,
            avatarUrl: activeTeammate.avatarUrl,
            status,
          };
          shouldRender = true;
        }

        if (shouldRender) {
          this.render();
        }
        break;
      }

      case 'pong':
        // Refresh the cookie expiry when the server extends an active session.
        if (this.widgetKey && this.sessionToken && data.data?.expires_at) {
          persistSession(this.widgetKey, this.sessionToken, data.data.expires_at);
        }
        break;

      case 'config:updated': {
        // Admin changed widget settings — apply new config in real time
        const newConfig = data.data;
        if (newConfig && typeof newConfig === 'object') {
          this.widgetConfig = normalizeWidgetConfig(newConfig);
          this.waitingForEmail = this.requiresEmailForChat();
          this.flushPendingOutgoingMessages();
          // Update localStorage cache with fresh config
          if (this.widgetKey) {
            cacheConfig(this.widgetKey, this.widgetConfig);
          }
          this.render();
        }
        break;
      }

      case 'connection:error':
        if (data.data?.code === 'email_required') {
          this.waitingForEmail = true;
          // Refresh handoff state if the server enforced email before its state update reached us.
          this.wsSend('conversations:list', {});
          this.isAIThinking = false;
          for (const pending of this.pendingOutgoingMessages) {
            if (pending.conversationId === this.activeConversationId) pending.lastSentConnection = -1;
          }
          this.persistPendingOutgoingMessages();
          this.render();
          break;
        }
        console.error('Widget server error:', data.data);
        break;
    }
  }

  reconnectWebSocket(): void {
    if (this.wsRetryTimer) {
      clearTimeout(this.wsRetryTimer);
      this.wsRetryTimer = null;
    }
    this.wsRetryCount = 0;
    this.connectionIssueStartedAt = null;
    this.connectionStatus = 'idle';
    this.disconnectWebSocket();
    this.connectWebSocket();
  }

  /**
   * Sends a session:upgrade message over WebSocket if connected.
   * Used by the analytics client to upgrade anonymous sessions via the
   * identify() / lead() SDK methods without going through the HTTP fallback.
   * Returns true if the message was sent, false if WS is not open.
   */
  public sendSessionUpgrade(
    email: string,
    name: string,
    source: string,
    firstName: string = '',
    lastName: string = '',
    company?: Record<string, any>,
    externalUserId: string = '',
    identityVerification?: IdentityVerification,
    phone: string = '',
    jobTitle: string = '',
  ): boolean {
    if (this.wsConnection?.readyState === WebSocket.OPEN) {
      this.wsSend('session:upgrade', {
        email,
        name,
        first_name: firstName,
        last_name: lastName,
        phone,
        job_title: jobTitle,
        source,
        company,
		external_user_id: externalUserId,
		identity_verification: identityVerification,
      });
      // Persist identity so it survives page refresh
      if (this.widgetKey && email) {
        persistIdentity(this.widgetKey, email, name, firstName, lastName);
      }
      return true;
    }
    return false;
  }

  private wsSend(type: string, data: Record<string, any>): void {
    if (this.wsConnection?.readyState === WebSocket.OPEN) {
      this.wsConnection.send(JSON.stringify({ type, data }));
    }
  }

  private disconnectWebSocket(): void {
    this.creatingConversation = false;
    if (this.pendingHistoryTimer) clearTimeout(this.pendingHistoryTimer);
    this.pendingHistoryTimer = null;
    this.clearAIResponseStreams();
    if (this.keepaliveTimer) {
      clearInterval(this.keepaliveTimer);
      this.keepaliveTimer = null;
    }
    if (this.wsConnection) {
      this.wsConnection.onclose = null;
      this.wsConnection.close();
      this.wsConnection = null;
    }
  }

  // Returns '#ffffff' or '#000000' based on which has better contrast against the given hex color.
  private getContrastColor(hex: string): string {
    const rgb = this.hexToRgb(hex);
    if (!rgb) return '#ffffff';
    // Relative luminance (WCAG formula)
    const luminance = (0.299 * rgb.r + 0.587 * rgb.g + 0.114 * rgb.b) / 255;
    return luminance > 0.5 ? '#000000' : '#ffffff';
  }

  // Darkens a hex color by a percentage (0-100).
  private darkenColor(hex: string, percent: number): string {
    const rgb = this.hexToRgb(hex);
    if (!rgb) return hex;
    const factor = 1 - percent / 100;
    const r = Math.round(rgb.r * factor);
    const g = Math.round(rgb.g * factor);
    const b = Math.round(rgb.b * factor);
    return `#${r.toString(16).padStart(2, '0')}${g.toString(16).padStart(2, '0')}${b.toString(16).padStart(2, '0')}`;
  }

  private hexToRgb(hex: string): { r: number; g: number; b: number } | null {
    const match = hex.replace('#', '').match(/^([0-9a-f]{2})([0-9a-f]{2})([0-9a-f]{2})$/i);
    if (!match) return null;
    return { r: parseInt(match[1], 16), g: parseInt(match[2], 16), b: parseInt(match[3], 16) };
  }

  private triggerCallback(name: string, ...args: any[]): void {
    this.callbacks[name]?.forEach((cb) => cb(...args));
  }
}
