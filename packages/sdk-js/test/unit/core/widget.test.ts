import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { WidgetManager } from '../../../src/core/widget';
import { mountWidget } from '@helpin-ai/widget-core';

class MockWebSocket {
  static OPEN = 1;
  static CLOSED = 3;

  readyState = MockWebSocket.OPEN;
  sent: string[] = [];
  onopen: ((event: Event) => void) | null = null;
  onmessage: ((event: MessageEvent) => void) | null = null;
  onclose: ((event: CloseEvent) => void) | null = null;
  onerror: ((event: Event) => void) | null = null;

  constructor(public url: string) {
    MockWebSocket.instances.push(this);
    setTimeout(() => this.onopen?.(new Event('open')), 0);
  }

  send(payload: string): void {
    this.sent.push(payload);
  }

  close(): void {
    this.readyState = MockWebSocket.CLOSED;
    this.onclose?.(new CloseEvent('close'));
  }

  static instances: MockWebSocket[] = [];
  static reset(): void {
    MockWebSocket.instances = [];
  }
}

const flushAsync = async () => {
  await Promise.resolve();
  await Promise.resolve();
};
const OUTGOING_STATUS_DELAY_MS_FOR_TEST = 1500;

describe('WidgetManager', () => {
  let widget: WidgetManager;
  let fetchMock: ReturnType<typeof vi.fn>;
  let hasFocusSpy: ReturnType<typeof vi.spyOn>;

  const setDocumentVisibility = (state: 'visible' | 'hidden') => {
    Object.defineProperty(document, 'visibilityState', {
      configurable: true,
      value: state,
    });
    Object.defineProperty(document, 'hidden', {
      configurable: true,
      value: state === 'hidden',
    });
  };

  it('orders late joins before their reply without changing preview, unread count or sound', () => {
    const manager = widget as any;
    manager.render = vi.fn();
    manager.playReceivedMessageSound = vi.fn();
    manager.activeConversationId = 'conv-1';
    manager.conversations = [{ id: 'conv-1', subject: 'Question', status: 'open', unreadCount: 0 }];
    const reply = { id: 'reply', conversation_id: 'conv-1', sender_type: 'user', message_type: 'reply', content: 'Hello', created_at: '2026-10-13T12:00:00.123457Z' };
    manager.commitReceivedMessage(reply);
    const afterReply = { ...manager.conversations[0] };
    manager.commitReceivedMessage({ id: 'join', conversation_id: 'conv-1', sender_type: 'user', message_type: 'system', system_event_type: 'teammate_joined', content: 'Teammate joined the conversation.', created_at: '2026-10-13T12:00:00.123456Z' });
    manager.commitReceivedMessage(reply);
    expect(manager.messages.map((m: any) => m.id)).toEqual(['join', 'reply']);
    expect(manager.conversations[0]).toEqual(afterReply);
    expect(manager.playReceivedMessageSound).toHaveBeenCalledTimes(1);
  });

  it.each([
    [1000, true, true, 'closed'],
    [1000, false, true, 'error'],
    [1000, true, false, 'error'],
    [1001, true, true, 'error'],
    [1006, false, true, 'error'],
    [1008, true, true, 'error'],
    [1011, true, true, 'error'],
  ])('classifies close code %s clean=%s joined=%s as %s', (code, wasClean, joined, outcome) => {
    vi.useFakeTimers();
    vi.stubGlobal('WebSocket', MockWebSocket);
    const manager = widget as any;
    manager.widgetKey = 'test-key';
    manager.render = vi.fn();
    manager.reportTelemetry = vi.fn();
    manager.handleWSMessage = vi.fn();
    manager.connectWebSocket();
    const socket = MockWebSocket.instances.at(-1)!;
    if (joined) socket.onmessage?.(new MessageEvent('message', { data: JSON.stringify({ type: 'session:joined' }) }));
    socket.onclose?.(new CloseEvent('close', { code: code as number, wasClean: wasClean as boolean }));
    expect(manager.reportTelemetry).toHaveBeenCalledWith(expect.objectContaining({ stage: 'connection', outcome, close_code: code }));
    manager.disconnectWebSocket();
    vi.useRealTimers();
  });

  it('rejects private messages on initial history, conversation switching and live updates', () => {
    const manager = widget as any;
    manager.render = vi.fn();
    const messages = [
      { id: 'public', conversation_id: 'c', content: 'Public answer', sender_type: 'user' },
      { id: 'note', conversation_id: 'c', content: 'Private note', is_internal: true },
      { id: 'routing', conversation_id: 'c', content: 'Private assignment', system_event_type: 'assigned' },
      { id: 'email', conversation_id: 'c', content: 'Email only', metadata: '{"delivery_mode":"email_only"}' },
    ];
    manager.handleWSMessage({ type: 'session:joined', data: { messages, conversations: [] } });
    expect(manager.messages.map((message: any) => message.id)).toEqual(['public']);
    manager.handleWSMessage({ type: 'conversation:messages', data: { messages } });
    expect(manager.messages.map((message: any) => message.id)).toEqual(['public']);
    messages.slice(1).forEach(message => manager.handleWSMessage({ type: 'message:received', data: message }));
    expect(manager.messages.map((message: any) => message.id)).toEqual(['public']);
    manager.handleWSMessage({ type: 'session:joined', data: { messages: [], conversations: [] } });
    expect(manager.messages).toEqual([]);
  });

  beforeEach(() => {
    widget = new WidgetManager();
    document.body.innerHTML = '';
    document.title = 'Original title';
    setDocumentVisibility('visible');
    MockWebSocket.reset();
    localStorage.clear();
    sessionStorage.clear();
    hasFocusSpy = vi.spyOn(document, 'hasFocus').mockReturnValue(true);

    (localStorage.getItem as any).mockReset();
    (localStorage.setItem as any).mockReset();
    (localStorage.removeItem as any).mockReset();
    (localStorage.clear as any).mockReset();
    (mountWidget as ReturnType<typeof vi.fn>).mockClear();

    fetchMock = vi.fn(() =>
      Promise.resolve({
        ok: true,
        json: () => Promise.resolve({
          workspaceId: 'ws_test',
          branding: { primaryColor: '#6366f1' },
          features: {}
        }),
      })
    );
    vi.stubGlobal('fetch', fetchMock);
  });

  afterEach(() => {
    widget.shutdown();
    hasFocusSpy.mockRestore();
    vi.unstubAllGlobals();
  });

  it('only submits codes through the current conversation’s private verification request', async () => {
    const manager = widget as any;
    manager.sessionToken = 'test-session';
    manager.activeConversationId = 'conv-1';
    manager.render = vi.fn();
    const revision = manager.verificationRevision;
    manager.handleWSMessage({ type: 'email_verification:changed', data: {} });
    expect(manager.verificationRevision).toBe(revision + 1);
    expect(manager.render).toHaveBeenCalledOnce();
    expect(fetchMock).not.toHaveBeenCalled();

    await expect(manager.verifyEmail('conv-2', 'send', 'request')).rejects.toThrow();
    expect(fetchMock).not.toHaveBeenCalled();
    fetchMock.mockResolvedValueOnce({ ok: true, json: async () => ({ state: 'verified' }) });
    await expect(manager.verifyEmail('conv-1', 'verify', 'request', '012345')).resolves.toEqual({ state: 'verified' });
    const [url, options] = fetchMock.mock.calls[0];
    expect(url).toMatch(/\/widget\/conversations\/conv-1\/email-verification$/);
    expect(options).toMatchObject({ method: 'POST', redirect: 'error', cache: 'no-store' });
    expect(JSON.parse(options.body)).toEqual({
      session_token: 'test-session', action: 'verify', request_id: 'request', code: '012345',
    });
    expect(manager.pendingOutgoingMessages).toHaveLength(0);
    expect(manager.messages).toHaveLength(0);
    expect(localStorage.setItem).not.toHaveBeenCalled();

    const lateStatus = manager.verifyEmail('conv-1', 'status');
    manager.activeConversationId = 'conv-2';
    await expect(lateStatus).rejects.toThrow('Verification unavailable');
  });

  describe('boot', () => {
    it('should initialize with widget key', async () => {
      widget.boot({ key: 'test-key' });
      await new Promise((r) => setTimeout(r, 100));
      expect(widget.isWidgetReady()).toBe(true);
    });

    it('should initialize session when user is provided', async () => {
      const fetchMock = vi.fn(() =>
        Promise.resolve({
          ok: true,
          json: () => Promise.resolve({ session_token: 'test-token', conversation_id: 'conv-1' }),
        })
      );
      vi.stubGlobal('fetch', fetchMock);

      widget.boot({ key: 'test-key', user: { email: 'test@example.com' } });

      await new Promise((r) => setTimeout(r, 100));

      expect(fetchMock).toHaveBeenCalled();
    });

    it('should not throw without widget key', () => {
      expect(() => widget.boot({ } as any)).not.toThrow();
    });

    it('logs and skips boot when widget key is missing', () => {
      const errorSpy = vi.spyOn(console, 'error').mockImplementation(() => {});

      widget.boot({ host: 'https://test.helpin.ai' });

      expect(fetchMock).not.toHaveBeenCalled();
      expect(errorSpy).toHaveBeenCalledWith(
        '[Helpin] Widget boot skipped: widgetKey is required.',
      );
      errorSpy.mockRestore();
    });

    it('uses cached config and skips the network fetch', async () => {
      (localStorage.getItem as any).mockImplementation((key: string) => {
        if (key === 'helpin_wc_test-key') {
          return JSON.stringify({
            config: {
              workspaceId: 'ws_cached',
              branding: { primaryColor: '#112233' },
              features: { preChatForm: true },
            },
            cached_at: Date.now(),
          });
        }
        return null;
      });

      widget.boot({ key: 'test-key' });
      await flushAsync();

      expect(fetchMock).not.toHaveBeenCalled();
      expect(widget.isWidgetReady()).toBe(true);
      const latestOptions = (mountWidget as ReturnType<typeof vi.fn>).mock.calls.at(-1)?.[1];
      expect(latestOptions?.config?.workspaceId).toBe('ws_cached');
    });

    it('restores a persisted session token on websocket open', async () => {
      (localStorage.getItem as any).mockImplementation((key: string) => {
        if (key === 'helpin_ws_test-key') {
          return JSON.stringify({
            session_token: 'persisted-token',
            expires_at: new Date(Date.now() + 60_000).toISOString(),
          });
        }
        return null;
      });
      vi.stubGlobal('WebSocket', MockWebSocket as unknown as typeof WebSocket);

      widget.boot({ key: 'test-key' });
      await new Promise((r) => setTimeout(r, 50));

      expect(MockWebSocket.instances).toHaveLength(1);
      expect(MockWebSocket.instances[0].url).toBe('wss://client.helpin.ai/widget/ws?key=test-key');
      expect(MockWebSocket.instances[0].sent.map((frame) => JSON.parse(frame))).toContainEqual({
        type: 'session:restore',
        data: { session_token: 'persisted-token', locale: navigator.language },
      });
    });

    it('retries with session:create after session:error clears an invalid stored token', async () => {
      vi.stubGlobal('WebSocket', MockWebSocket as unknown as typeof WebSocket);
      (localStorage.getItem as any).mockImplementation((key: string) => {
        if (key === 'helpin_ws_test-key') {
          return JSON.stringify({
            session_token: 'expired-token',
            expires_at: new Date(Date.now() + 60_000).toISOString(),
          });
        }
        return null;
      });

      widget.boot({ key: 'test-key' });
      await new Promise((r) => setTimeout(r, 50));

      const socket = MockWebSocket.instances[0];
      (widget as any).handleWSMessage({ type: 'session:error' });

      const frames = socket.sent.map((frame) => JSON.parse(frame));
      expect(frames).toContainEqual({
        type: 'session:create',
        data: expect.objectContaining({
          anonymous_id: expect.any(String),
          page_url: expect.any(String),
        }),
      });
      expect(localStorage.removeItem).toHaveBeenCalledWith('helpin_ws_test-key');
    });

    it('refreshes visitor presence every 30 seconds', () => {
      vi.useFakeTimers();
      try {
        const socket = new MockWebSocket('wss://example.test/widget/ws');
        (widget as any).wsConnection = socket;

        (widget as any).handleWSMessage({
          type: 'session:joined',
          data: {
            session_token: 'session-token',
            expires_at: new Date(Date.now() + 60_000).toISOString(),
            conversations: [],
            messages: [],
            is_anonymous: true,
          },
        });

        vi.advanceTimersByTime(29_999);
        expect(socket.sent).toHaveLength(0);

        vi.advanceTimersByTime(1);
        expect(socket.sent.map((frame) => JSON.parse(frame))).toContainEqual({
          type: 'ping',
          data: {},
        });
      } finally {
        vi.useRealTimers();
      }
    });
  });

  describe('visibility and open state', () => {
    it('should create widget element when shown', async () => {
      widget.boot({ key: 'test-key' });
      await new Promise((r) => setTimeout(r, 100));
      
      widget.show();
      
      expect(document.getElementById('helpin-widget-container')).not.toBeNull();
    });

    it('should not call onOpen callback for programmatic open', async () => {
      widget.boot({ key: 'test-key' });
      await new Promise((r) => setTimeout(r, 100));
      
      const callback = vi.fn();
      widget.onOpen(callback);
      widget.open();
      expect(callback).not.toHaveBeenCalled();
    });

    it('should not call onClose callback for programmatic close', async () => {
      widget.boot({ key: 'test-key' });
      await new Promise((r) => setTimeout(r, 100));
      
      const callback = vi.fn();
      widget.onClose(callback);
      widget.open();
      widget.close();
      expect(callback).not.toHaveBeenCalled();
    });

    it('should call onOpen callback for user-initiated launcher open', async () => {
      widget.boot({ key: 'test-key' });
      await new Promise((r) => setTimeout(r, 100));

      const callback = vi.fn();
      widget.onOpen(callback);

      const mockMount = mountWidget as ReturnType<typeof vi.fn>;
      const latestOptions = mockMount.mock.calls.at(-1)?.[1];
      latestOptions?.onLauncherClick();

      expect(callback).toHaveBeenCalledTimes(1);
    });

    it('should call onClose callback for user-initiated close', async () => {
      widget.boot({ key: 'test-key' });
      await new Promise((r) => setTimeout(r, 100));

      const callback = vi.fn();
      widget.onClose(callback);
      widget.open();

      const mockMount = mountWidget as ReturnType<typeof vi.fn>;
      const latestOptions = mockMount.mock.calls.at(-1)?.[1];
      latestOptions?.onClose();

      expect(callback).toHaveBeenCalledTimes(1);
    });

    it('allows close() inside onClose without recursion', async () => {
      widget.boot({ key: 'test-key' });
      await new Promise((r) => setTimeout(r, 100));

      const callback = vi.fn(() => widget.close());
      widget.onClose(callback);
      widget.open();

      const mockMount = mountWidget as ReturnType<typeof vi.fn>;
      const latestOptions = mockMount.mock.calls.at(-1)?.[1];
      latestOptions?.onClose();

      expect(callback).toHaveBeenCalledTimes(1);
    });

    it('should separate visibility from open state via mountWidget', async () => {
      widget.boot({ key: 'test-key' });
      await new Promise((r) => setTimeout(r, 100));

      const mockMount = mountWidget as ReturnType<typeof vi.fn>;
      mockMount.mockClear();

      widget.show();
      expect(mockMount).toHaveBeenCalled();
      const showCall = mockMount.mock.calls[mockMount.mock.calls.length - 1];
      expect(showCall[1].showLauncher).toBe(true);
      expect(showCall[1].isOpen).toBe(false);

      mockMount.mockClear();
      widget.open();
      expect(mockMount).toHaveBeenCalled();
      const openCall = mockMount.mock.calls[mockMount.mock.calls.length - 1];
      expect(openCall[1].showLauncher).toBe(true);
      expect(openCall[1].isOpen).toBe(true);

      mockMount.mockClear();
      widget.close();
      expect(mockMount).toHaveBeenCalled();
      const closeCall = mockMount.mock.calls[mockMount.mock.calls.length - 1];
      expect(closeCall[1].showLauncher).toBe(true);
      expect(closeCall[1].isOpen).toBe(false);

      mockMount.mockClear();
      widget.hide();
      expect(mockMount).toHaveBeenCalled();
      const hideCall = mockMount.mock.calls[mockMount.mock.calls.length - 1];
      expect(hideCall[1].showLauncher).toBe(false);
      expect(hideCall[1].isOpen).toBe(false);
    });
  });

  describe('callbacks', () => {
    it('should handle onUnreadCountChange', () => {
      const callback = vi.fn();
      widget.onUnreadCountChange(callback);
      expect(callback).toHaveBeenCalledWith(0);
    });

    it('should handle onUserEmailSupplied', () => {
      const callback = vi.fn();
      widget.onUserEmailSupplied(callback);
      callback('test@example.com');
      expect(callback).toHaveBeenCalledWith('test@example.com');
    });

    it('should handle onConversationStarted', () => {
      const callback = vi.fn();
      widget.onConversationStarted(callback);
      callback('conv-123');
      expect(callback).toHaveBeenCalledWith('conv-123');
    });

    it('should handle onMessageReceived', () => {
      const callback = vi.fn();
      widget.onMessageReceived(callback);
      callback({ id: 'msg-1' });
      expect(callback).toHaveBeenCalledWith({ id: 'msg-1' });
    });
  });

  describe('visitor id', () => {
    it('should return empty string initially', () => {
      expect(widget.getVisitorId()).toBe('');
    });
  });

  describe('shutdown', () => {
    it('should clean up widget elements', async () => {
      widget.boot({ key: 'test-key' });
      await new Promise((r) => setTimeout(r, 100));
      
      widget.show();
      expect(document.getElementById('helpin-widget-container')).not.toBeNull();
      
      widget.shutdown();
      expect(document.getElementById('helpin-widget-container')).toBeNull();
    });

    it('revokes over websocket when the socket is open', () => {
      const close = vi.fn();
      (widget as any).widgetKey = 'test-key';
      (widget as any).wsConnection = {
        readyState: WebSocket.OPEN,
        send: vi.fn(),
        close,
        onclose: null,
      };

      widget.shutdown();

      expect((widget as any).wsConnection).toBeNull();
      expect(close).toHaveBeenCalled();
      expect(localStorage.removeItem).toHaveBeenCalledWith('helpin_ws_test-key');
      expect(localStorage.removeItem).toHaveBeenCalledWith('helpin_wc_test-key');
      expect(localStorage.removeItem).toHaveBeenCalledWith('helpin_prechat_test-key');
    });

    it('falls back to HTTP revoke when websocket is unavailable', async () => {
      (widget as any).widgetKey = 'test-key';
      (widget as any).host = 'client.helpin.ai';
      (widget as any).sessionToken = 'session-123';
      (widget as any).wsConnection = { readyState: 3, close: vi.fn(), onclose: null };

      widget.shutdown();
      await flushAsync();

      expect(fetchMock).toHaveBeenCalledWith(
        'https://client.helpin.ai/widget/session/revoke',
        expect.objectContaining({
          method: 'POST',
          body: JSON.stringify({ session_token: 'session-123' }),
        }),
      );
    });
  });

  describe('API methods', () => {
    it('should have openMessages method', async () => {
      widget.boot({ key: 'test-key' });
      await new Promise((r) => setTimeout(r, 100));
      
      expect(() => widget.openMessages()).not.toThrow();
    });

    it('should have openConversation method', async () => {
      widget.boot({ key: 'test-key' });
      await new Promise((r) => setTimeout(r, 100));
      
      expect(() => widget.openConversation('conv-123')).not.toThrow();
    });

    it('should have openArticle method', async () => {
      widget.boot({ key: 'test-key' });
      await new Promise((r) => setTimeout(r, 100));

      const mockMount = mountWidget as ReturnType<typeof vi.fn>;
      mockMount.mockClear();

      widget.openArticle('article-123');

      expect(mockMount).toHaveBeenCalled();
      const latestOptions = mockMount.mock.calls[mockMount.mock.calls.length - 1][1];
      expect(latestOptions.initialView).toBe('help-article');
      expect(latestOptions.openArticleRequest).toEqual({
        key: 1,
        articleSlug: 'article-123',
      });
    });

    it('clears a pending article request when opening Messages', async () => {
      widget.boot({ key: 'test-key' });
      await new Promise((r) => setTimeout(r, 100));

      const mockMount = mountWidget as ReturnType<typeof vi.fn>;
      widget.openArticle('article-123');
      widget.openMessages();

      const latestOptions = mockMount.mock.calls.at(-1)?.[1];
      expect(latestOptions.initialView).toBe('messages');
      expect(latestOptions.openArticleRequest).toBeUndefined();
    });
  });

  describe('websocket reconnect policy', () => {
    it('keeps retrying in the background after initial connection failures', async () => {
      vi.useFakeTimers();
      const randomSpy = vi.spyOn(Math, 'random').mockReturnValue(0);

      class NoOpenWebSocket {
        static OPEN = 1;
        static CLOSED = 3;
        static instances: NoOpenWebSocket[] = [];

        readyState = NoOpenWebSocket.OPEN;
        sent: string[] = [];
        onopen: ((event: Event) => void) | null = null;
        onmessage: ((event: MessageEvent) => void) | null = null;
        onclose: ((event: CloseEvent) => void) | null = null;
        onerror: ((event: Event) => void) | null = null;

        constructor(public url: string) {
          NoOpenWebSocket.instances.push(this);
        }

        send(payload: string): void {
          this.sent.push(payload);
        }

        close(): void {
          this.readyState = NoOpenWebSocket.CLOSED;
          this.onclose?.(new CloseEvent('close'));
        }
      }

      vi.stubGlobal('WebSocket', NoOpenWebSocket as unknown as typeof WebSocket);
      (widget as any).widgetKey = 'test-key';
      (widget as any).widgetConfig = {
        workspaceId: 'ws_test',
        branding: { primaryColor: '#6366f1' },
        features: {},
      };
      (widget as any).mountContainer = document.createElement('div');

      (widget as any).connectWebSocket();
      expect(NoOpenWebSocket.instances).toHaveLength(1);

      (widget as any).wsRetryCount = 3;
      NoOpenWebSocket.instances[0].close();

      expect((widget as any).connectionStatus).toBe('failed');
      expect((widget as any).wsRetryTimer).toBeTruthy();

      await vi.advanceTimersByTimeAsync(8000);
      expect(NoOpenWebSocket.instances).toHaveLength(2);

      randomSpy.mockRestore();
      vi.useRealTimers();
    });

    it('keeps retrying in the background after a long outage post-connect', async () => {
      vi.useFakeTimers();
      const randomSpy = vi.spyOn(Math, 'random').mockReturnValue(0);
      vi.stubGlobal('WebSocket', MockWebSocket as unknown as typeof WebSocket);

      (widget as any).widgetKey = 'test-key';
      (widget as any).widgetConfig = {
        workspaceId: 'ws_test',
        branding: { primaryColor: '#6366f1' },
        features: {},
      };
      (widget as any).mountContainer = document.createElement('div');

      (widget as any).connectWebSocket();
      await vi.advanceTimersByTimeAsync(0);
      expect(MockWebSocket.instances).toHaveLength(1);

      (widget as any).handleWSMessage({ type: 'session:joined', data: { messages: [], conversations: [] } });
      (widget as any).wsRetryCount = 10;
      (widget as any).connectionIssueStartedAt = Date.now() - 30_000;
      MockWebSocket.instances[0].close();

      expect((widget as any).connectionStatus).toBe('failed');
      expect((widget as any).wsRetryTimer).toBeTruthy();

      await vi.advanceTimersByTimeAsync(120_000);
      expect(MockWebSocket.instances).toHaveLength(2);

      randomSpy.mockRestore();
      vi.useRealTimers();
    });
  });

  describe('conversation routing', () => {
    it('should start a fresh conversation when home sends a new message', async () => {
      const sockets: MockWebSocket[] = [];

      class MockWebSocket {
        static OPEN = 1;
        static CLOSED = 3;

        readyState = MockWebSocket.OPEN;
        sent: string[] = [];
        onopen: ((event: Event) => void) | null = null;
        onmessage: ((event: MessageEvent) => void) | null = null;
        onclose: ((event: CloseEvent) => void) | null = null;
        onerror: ((event: Event) => void) | null = null;

        constructor(_url: string) {
          sockets.push(this);
          setTimeout(() => this.onopen?.(new Event('open')), 0);
        }

        send(payload: string): void {
          this.sent.push(payload);
        }

        close(): void {
          this.readyState = MockWebSocket.CLOSED;
          this.onclose?.(new CloseEvent('close'));
        }
      }

      vi.stubGlobal('WebSocket', MockWebSocket as unknown as typeof WebSocket);

      widget.boot({ key: 'test-key' });
      await new Promise((r) => setTimeout(r, 100));

      const ws = sockets[0];
      expect(ws).toBeTruthy();

      (widget as any).handleWSMessage({ type: 'session:joined', data: { messages: [], conversations: [] } });
      (widget as any).activeConversationId = 'conv-old';
      (widget as any).messages = [{
        id: 'msg-old',
        conversationId: 'conv-old',
        role: 'agent',
        content: 'Older thread',
        isInternal: false,
        createdAt: new Date().toISOString(),
      }];
      (widget as any).render();

      const mockMount = mountWidget as ReturnType<typeof vi.fn>;
      const latestOptions = mockMount.mock.calls[mockMount.mock.calls.length - 1][1];
      latestOptions.onSendMessageFromHome('Fresh question');

      const outgoingFrames = ws.sent.slice(-2).map((frame) => JSON.parse(frame));
      expect(outgoingFrames).toEqual([
        { type: 'conversation:new', data: {} },
        { type: 'message:send', data: { content: 'Fresh question' } },
      ]);

      const postSendOptions = mockMount.mock.calls[mockMount.mock.calls.length - 1][1];
      expect(postSendOptions.messages).toHaveLength(1);
      expect(postSendOptions.messages[0].content).toBe('Fresh question');
    });

    it('keeps the optimistic bubble pending and starts AI thinking after acknowledgment', () => {
      (widget as any).connectionStatus = 'connected';
      const sent: string[] = [];
      (widget as any).widgetConfig = {
        workspaceId: 'ws_test',
        branding: { primaryColor: '#6366f1' },
        features: { aiEnabled: true, aiFirst: true },
      };
      (widget as any).mountContainer = document.createElement('div');
      (widget as any).wsConnection = {
        readyState: WebSocket.OPEN,
        send: (payload: string) => sent.push(payload),
        close: vi.fn(),
        onclose: null,
      };

      (widget as any).render();
      const mockMount = mountWidget as ReturnType<typeof vi.fn>;
      const latestOptions = mockMount.mock.calls.at(-1)?.[1];
      const rendersBeforeSend = mockMount.mock.calls.length;

      latestOptions.onSendMessage('Need help');

      const postSendOptions = mockMount.mock.calls.at(-1)?.[1];
      expect(mockMount.mock.calls.length - rendersBeforeSend).toBe(1);
      expect(postSendOptions.messages.at(-1)?.content).toBe('Need help');
      expect(postSendOptions.messages.at(-1)?.deliveryStatus).toBe('sending');
      expect(postSendOptions.isAIThinking).toBe(false);
      expect(sent.map((frame) => JSON.parse(frame))).toContainEqual({
        type: 'message:send',
        data: { content: 'Need help' },
      });

      (widget as any).handleWSMessage({
        type: 'message:received',
        data: {
          id: 'msg-server-1',
          conversation_id: 'conv-1',
          sender_type: 'customer',
          message_type: 'reply',
          content: 'Need help',
          created_at: new Date().toISOString(),
        },
      });

      const acknowledgedOptions = mockMount.mock.calls.at(-1)?.[1];
      expect(acknowledgedOptions.messages.at(-1)?.id).toBe('msg-server-1');
      expect(acknowledgedOptions.messages.at(-1)?.clientId).toBe(postSendOptions.messages.at(-1)?.clientId);
      expect(acknowledgedOptions.messages.at(-1)?.deliveryStatus).toBeUndefined();
      expect(acknowledgedOptions.isAIThinking).toBe(true);
    });

    it('clears optimistic AI thinking when a non-customer reply arrives', () => {
      (widget as any).widgetConfig = {
        workspaceId: 'ws_test',
        branding: { primaryColor: '#6366f1' },
        features: { aiEnabled: true, aiFirst: true },
      };
      (widget as any).mountContainer = document.createElement('div');
      (widget as any).activeConversationId = 'conv-1';
      (widget as any).isAIThinking = true;

      (widget as any).handleWSMessage({
        type: 'message:received',
        data: {
          id: 'msg-ai',
          conversation_id: 'conv-1',
          sender_type: 'ai',
          message_type: 'reply',
          content: 'Here is what I found.',
          metadata: JSON.stringify({ ai_reply_kind: 'answer' }),
          created_at: new Date().toISOString(),
        },
      });

      const latestOptions = (mountWidget as ReturnType<typeof vi.fn>).mock.calls.at(-1)?.[1];
      expect(latestOptions?.isAIThinking).toBe(false);
      expect(latestOptions?.messages.at(-1)?.content).toBe('Here is what I found.');
      expect(latestOptions?.messages.at(-1)?.aiReplyKind).toBe('answer');
    });

    it('keeps progress after a streamed acknowledgment and stops for the final answer', async () => {
      vi.useFakeTimers();
      try {
        (widget as any).widgetConfig = { workspaceId: 'ws_test', branding: {}, features: { aiEnabled: true, aiFirst: true } };
        (widget as any).mountContainer = document.createElement('div');
        (widget as any).activeConversationId = 'conv-1';
        const receive = (type: string, data: any) => (widget as any).handleWSMessage({ type, data });
        const options = () => (mountWidget as ReturnType<typeof vi.fn>).mock.calls.at(-1)?.[1];
        receive('ai:response:start', { response_id: 'ack', conversation_id: 'conv-1', sender_type: 'ai' });
        receive('ai:response:delta', { response_id: 'ack', conversation_id: 'conv-1', sequence: 1, delta: 'Checking the pricing.' });
        receive('message:received', { id: 'ack', conversation_id: 'conv-1', sender_type: 'ai', message_type: 'reply', content: 'Checking the pricing.', metadata: JSON.stringify({ ai_reply_kind: 'conversational', ai_progress_state: 'checking' }) });
        receive('ai:response:complete', { response_id: 'ack', conversation_id: 'conv-1' });
        await vi.advanceTimersByTimeAsync(90);
        expect(options()?.isAIThinking).toBe(true);
        expect(options()?.aiProgressLabel).toBe('Checking the details…');
        expect(options()?.messages.at(-1)?.isStreaming).toBeUndefined();
        receive('ai:thinking:stop', { conversation_id: 'another-conversation' });
        expect(options()?.isAIThinking).toBe(true);
        receive('message:received', { id: 'answer', conversation_id: 'conv-1', sender_type: 'ai', message_type: 'reply', content: 'Here are the plan details.', metadata: { ai_reply_kind: 'answer' } });
        expect(options()?.isAIThinking).toBe(false);
        expect(options()?.aiProgressLabel).toBeUndefined();
      } finally { vi.useRealTimers(); }
    });

    it('restores pending progress from projected history and clears it on human handoff', () => {
      (widget as any).widgetConfig = { workspaceId: 'ws_test', branding: {}, features: {} };
      (widget as any).mountContainer = document.createElement('div');
      (widget as any).activeConversationId = 'conv-1';
      (widget as any).conversations = [{ id: 'conv-1', aiState: 'pending' }];
      const receive = (type: string, data: any) => (widget as any).handleWSMessage({ type, data });
      const options = () => (mountWidget as ReturnType<typeof vi.fn>).mock.calls.at(-1)?.[1];
      const ack = { id: 'ack', conversation_id: 'conv-1', sender_type: 'ai', message_type: 'reply', content: 'Checking the pricing.', metadata: { ai_progress_state: 'checking' } };
      receive('conversation:messages', { messages: [ack] });
      expect(options()?.isAIThinking).toBe(true);
      receive('conversation:escalated', { conversation_id: 'conv-1' });
      expect(options()?.isAIThinking).toBe(false);
      // A delayed stream/canonical replay must not restart loading after takeover.
      receive('message:received', ack);
      expect(options()?.isAIThinking).toBe(false);
      receive('conversation:messages', { messages: [{ ...ack, metadata: {} }] });
      expect(options()?.isAIThinking).toBe(false);
      expect(options()?.aiProgressLabel).toBeUndefined();
    });

    it('ignores an unsupported AI reply kind from message metadata', () => {
      (widget as any).widgetConfig = {
        workspaceId: 'ws_test',
        branding: { primaryColor: '#6366f1' },
        features: { aiEnabled: true, aiFirst: true },
      };
      (widget as any).mountContainer = document.createElement('div');
      (widget as any).activeConversationId = 'conv-1';

      (widget as any).handleWSMessage({
        type: 'message:received',
        data: {
          id: 'msg-ai',
          conversation_id: 'conv-1',
          sender_type: 'ai',
          message_type: 'reply',
          content: 'A response.',
          metadata: JSON.stringify({ ai_reply_kind: 'unexpected' }),
          created_at: new Date().toISOString(),
        },
      });

      const latestOptions = (mountWidget as ReturnType<typeof vi.fn>).mock.calls.at(-1)?.[1];
      expect(latestOptions?.messages.at(-1)?.aiReplyKind).toBeUndefined();
    });

    it('shows curated support progress copy without trusting arbitrary labels', () => {
      (widget as any).widgetConfig = {
        workspaceId: 'ws_test',
        branding: { primaryColor: '#6366f1' },
        features: { aiEnabled: true, aiFirst: true },
      };
      (widget as any).mountContainer = document.createElement('div');
      (widget as any).activeConversationId = 'conv-1';

      (widget as any).handleWSMessage({
        type: 'ai:progress',
        data: {
          conversation_id: 'conv-1',
          stage: 'checking',
          label: 'Leaked internal tool details',
        },
      });

      const latestOptions = (mountWidget as ReturnType<typeof vi.fn>).mock.calls.at(-1)?.[1];
      expect(latestOptions?.isAIThinking).toBe(true);
      expect(latestOptions?.aiProgressLabel).toBe('Checking the details…');
    });

    it('reveals sequenced reply chunks and replaces them with one canonical message', async () => {
      vi.useFakeTimers();
      try {
        (widget as any).widgetConfig = {
          workspaceId: 'ws_test',
          branding: { primaryColor: '#6366f1' },
          features: { aiEnabled: true, aiFirst: true },
        };
        (widget as any).mountContainer = document.createElement('div');
        (widget as any).activeConversationId = 'conv-1';

        (widget as any).handleWSMessage({
          type: 'ai:response:start',
          data: {
            response_id: 'msg-stream',
            conversation_id: 'conv-1',
            sender_type: 'ai',
            sender_name: 'Helpin AI',
            created_at: '2026-08-11T19:00:00Z',
          },
        });
        let latestOptions = (mountWidget as ReturnType<typeof vi.fn>).mock.calls.at(-1)?.[1];
        expect(latestOptions?.isAIThinking).toBe(false);
        expect(latestOptions?.messages).toEqual([
          expect.objectContaining({ id: 'msg-stream', content: '', isStreaming: true }),
        ]);

        (widget as any).handleWSMessage({
          type: 'ai:response:delta',
          data: { response_id: 'msg-stream', conversation_id: 'conv-1', sequence: 1, delta: 'Here is ' },
        });
        // A replayed sequence must not duplicate text.
        (widget as any).handleWSMessage({
          type: 'ai:response:delta',
          data: { response_id: 'msg-stream', conversation_id: 'conv-1', sequence: 1, delta: 'Here is ' },
        });
        (widget as any).handleWSMessage({
          type: 'ai:response:delta',
          data: { response_id: 'msg-stream', conversation_id: 'conv-1', sequence: 2, delta: 'your answer.' },
        });
        (widget as any).handleWSMessage({
          type: 'message:received',
          data: {
            id: 'msg-stream',
            conversation_id: 'conv-1',
            sender_type: 'ai',
            message_type: 'reply',
            content: 'Here is your answer.',
            created_at: '2026-08-11T19:00:00Z',
          },
        });
        (widget as any).handleWSMessage({
          type: 'ai:response:complete',
          data: { response_id: 'msg-stream', conversation_id: 'conv-1' },
        });

        await vi.advanceTimersByTimeAsync(45);
        latestOptions = (mountWidget as ReturnType<typeof vi.fn>).mock.calls.at(-1)?.[1];
        expect(latestOptions?.messages[0]).toMatchObject({
          id: 'msg-stream', content: 'Here is ', isStreaming: true,
        });

        await vi.advanceTimersByTimeAsync(45);
        latestOptions = (mountWidget as ReturnType<typeof vi.fn>).mock.calls.at(-1)?.[1];
        expect(latestOptions?.messages).toHaveLength(1);
        expect(latestOptions?.messages[0]).toMatchObject({
          id: 'msg-stream', content: 'Here is your answer.',
        });
        expect(latestOptions?.messages[0].isStreaming).toBeUndefined();
      } finally {
        vi.useRealTimers();
      }
    });

    it('maps email projection fields from live message payloads', () => {
      (widget as any).widgetConfig = {
        workspaceId: 'ws_test',
        branding: { primaryColor: '#6366f1' },
        features: {},
      };
      (widget as any).mountContainer = document.createElement('div');
      (widget as any).activeConversationId = 'conv-1';

      (widget as any).handleWSMessage({
        type: 'message:received',
        data: {
          id: 'msg-email',
          conversation_id: 'conv-1',
          sender_type: 'user',
          content: 'Legacy fallback',
          via_channel: 'email',
          email_visible_text: 'Visible reply',
          email_quoted_text: '',
          email_has_quoted_content: false,
          email_projection_confidence: 'none',
          email_projection_version: 1,
          created_at: new Date().toISOString(),
        },
      });

      const latestOptions = (mountWidget as ReturnType<typeof vi.fn>).mock.calls.at(-1)?.[1];
      expect(latestOptions?.messages.at(-1)).toMatchObject({
        emailVisibleText: 'Visible reply',
        emailQuotedText: '',
        emailHasQuotedContent: false,
        emailProjectionConfidence: 'none',
        emailProjectionVersion: 1,
      });
    });

    it('does not show optimistic AI thinking after a conversation is escalated to a human', () => {
      (widget as any).connectionStatus = 'connected';
      const sent: string[] = [];
      (widget as any).widgetConfig = {
        workspaceId: 'ws_test',
        branding: { primaryColor: '#6366f1' },
        features: { aiEnabled: true, aiFirst: true },
      };
      (widget as any).mountContainer = document.createElement('div');
      (widget as any).activeConversationId = 'conv-1';
      (widget as any).conversations = [{
        id: 'conv-1',
        subject: 'Support',
        status: 'open',
        aiState: 'escalated',
        flowState: 'waiting_for_human',
      }];
      (widget as any).wsConnection = {
        readyState: WebSocket.OPEN,
        send: (payload: string) => sent.push(payload),
        close: vi.fn(),
        onclose: null,
      };

      (widget as any).render();
      const latestOptions = (mountWidget as ReturnType<typeof vi.fn>).mock.calls.at(-1)?.[1];

      latestOptions.onSendMessage('Are you there?');

      const postSendOptions = (mountWidget as ReturnType<typeof vi.fn>).mock.calls.at(-1)?.[1];
      expect(postSendOptions.isAIThinking).toBe(false);
      expect(sent.map((frame) => JSON.parse(frame))).toContainEqual({
        type: 'message:send',
        data: { content: 'Are you there?' },
      });
    });
  });

  describe('offline message recovery', () => {
    it('delays queue status, flushes offline messages, and clears them on acknowledgment', () => {
      vi.useFakeTimers();
      try {
        const sent: string[] = [];
        (widget as any).widgetKey = 'test-key';
        (widget as any).widgetConfig = {
          workspaceId: 'ws_test',
          branding: { primaryColor: '#6366f1' },
          features: {},
        };
        (widget as any).mountContainer = document.createElement('div');
        (widget as any).activeConversationId = 'conv-1';
        (widget as any).wsConnection = {
          readyState: MockWebSocket.CLOSED,
          send: (payload: string) => sent.push(payload),
          close: vi.fn(),
        };

        (widget as any).render();
        const offlineOptions = (mountWidget as ReturnType<typeof vi.fn>).mock.calls.at(-1)?.[1];
        offlineOptions.onSendMessage('Please send this later');

        expect((widget as any).pendingOutgoingMessages).toHaveLength(1);
        expect(JSON.parse(sessionStorage.getItem('helpin_pending_messages_test-key') || '[]')).toHaveLength(1);
        expect((mountWidget as ReturnType<typeof vi.fn>).mock.calls.at(-1)?.[1].queuedMessageCount).toBe(0);
        vi.advanceTimersByTime(OUTGOING_STATUS_DELAY_MS_FOR_TEST);
        expect((mountWidget as ReturnType<typeof vi.fn>).mock.calls.at(-1)?.[1].queuedMessageCount).toBe(1);
        expect(sent).toHaveLength(0);

        (widget as any).wsConnection.readyState = MockWebSocket.OPEN;
        (widget as any).connectionStatus = 'connected';
        (widget as any).connectionGeneration = 1;
        (widget as any).flushPendingOutgoingMessages();

        expect(sent.map((frame) => JSON.parse(frame))).toEqual([
          { type: 'conversation:select', data: { conversation_id: 'conv-1' } },
          { type: 'message:send', data: { content: 'Please send this later' } },
        ]);

        (widget as any).handleWSMessage({
          type: 'message:received',
          data: {
            id: 'msg-server-1',
            conversation_id: 'conv-1',
            sender_type: 'customer',
            message_type: 'reply',
            content: 'Please send this later',
            created_at: new Date().toISOString(),
          },
        });

        expect((widget as any).pendingOutgoingMessages).toHaveLength(0);
        expect(sessionStorage.getItem('helpin_pending_messages_test-key')).toBeNull();
        expect((mountWidget as ReturnType<typeof vi.fn>).mock.calls.at(-1)?.[1].queuedMessageCount).toBe(0);
      } finally {
        vi.useRealTimers();
      }
    });

    it('keeps messages queued until the session handshake finishes', () => {
      const manager = widget as any;
      const sent: string[] = [];
      manager.render = vi.fn();
      manager.connectionStatus = 'connecting';
      manager.wsConnection = { readyState: MockWebSocket.OPEN, send: (value: string) => sent.push(value), close: vi.fn() };
      manager.handleSendMessage('Hello');
      expect(sent).toEqual([]);
      manager.handleWSMessage({ type: 'session:joined', data: { messages: [], conversations: [] } });
      expect(sent.map(value => JSON.parse(value).type)).toEqual(['conversation:new', 'message:send']);
    });

    it('clears delivered messages when history arrives after a lost acknowledgment', () => {
      const manager = widget as any;
      manager.render = vi.fn();
      manager.activeConversationId = 'conv-1';
      manager.pendingOutgoingMessages = [{ id: 'temp-1', content: 'Hi there', conversationId: 'conv-1', queuedAt: Date.now(), lastSentConnection: 1 }];
      manager.handleWSMessage({ type: 'conversation:messages', data: { messages: [
        { id: 'saved-1', conversation_id: 'conv-1', content: 'Hi there', sender_type: 'customer', created_at: new Date().toISOString() },
      ] } });
      expect(manager.pendingOutgoingMessages).toEqual([]);
      expect(manager.messages.map((message: any) => message.id)).toEqual(['saved-1']);
    });

    it('does not acknowledge a second identical send from a duplicate server event', () => {
      const manager = widget as any;
      manager.render = vi.fn();
      manager.activeConversationId = 'conv-1';
      manager.pendingOutgoingMessages = [1, 2].map(id => ({ id: `temp-${id}`, content: 'Hi', conversationId: 'conv-1', queuedAt: Date.now(), lastSentConnection: 1 }));
      const data = { id: 'saved-1', conversation_id: 'conv-1', content: 'Hi', sender_type: 'customer', created_at: new Date().toISOString() };
      manager.handleWSMessage({ type: 'message:received', data });
      manager.handleWSMessage({ type: 'message:received', data });
      manager.handleWSMessage({ type: 'conversation:messages', data: { messages: [data] } });
      expect(manager.pendingOutgoingMessages.map((message: any) => message.id)).toEqual(['temp-2']);
    });

    it('does not clear a queued message using matching text from another conversation', () => {
      const manager = widget as any;
      manager.render = vi.fn();
      manager.pendingOutgoingMessages = [{ id: 'temp-1', content: 'Hi', conversationId: 'conv-1', queuedAt: Date.now(), lastSentConnection: 1 }];
      manager.handleWSMessage({ type: 'message:received', data: { id: 'saved-2', conversation_id: 'conv-2', content: 'Hi', sender_type: 'customer' } });
      expect(manager.pendingOutgoingMessages).toHaveLength(1);
    });

    it('does not treat an earlier greeting as acknowledgment of a new identical greeting', () => {
      const manager = widget as any;
      manager.render = vi.fn();
      manager.activeConversationId = 'conv-1';
      const history = [{ id: 'old-1', conversation_id: 'conv-1', content: 'Hi', sender_type: 'customer', created_at: new Date().toISOString() }];
      manager.handleWSMessage({ type: 'conversation:messages', data: { messages: history } });
      manager.pendingOutgoingMessages = [{ id: 'temp-1', content: 'Hi', conversationId: 'conv-1', queuedAt: Date.now(), lastSentConnection: 1 }];
      manager.handleWSMessage({ type: 'conversation:messages', data: { messages: history } });
      expect(manager.pendingOutgoingMessages).toHaveLength(1);
      expect(manager.messages.map((message: any) => message.id)).toEqual(['old-1', 'temp-1']);
    });

    it('does not acknowledge an offline draft that has never been sent', () => {
      const manager = widget as any;
      manager.render = vi.fn();
      manager.pendingOutgoingMessages = [{ id: 'temp-1', content: 'Hi', conversationId: 'conv-1', queuedAt: Date.now(), lastSentConnection: -1 }];
      manager.handleWSMessage({ type: 'session:joined', data: { messages: [
        { id: 'old-1', conversation_id: 'conv-1', content: 'Hi', sender_type: 'customer', created_at: new Date().toISOString() },
      ] } });
      expect(manager.pendingOutgoingMessages).toHaveLength(1);
    });

    it('checks saved history after a missing acknowledgment without resending', () => {
      vi.useFakeTimers();
      try {
        const manager = widget as any;
        const sent: string[] = [];
        manager.render = vi.fn();
        manager.activeConversationId = 'conv-1';
        manager.connectionStatus = 'connected';
        manager.wsConnection = { readyState: MockWebSocket.OPEN, send: (value: string) => sent.push(value), close: vi.fn() };
        manager.handleSendMessage('Hello');
        sent.length = 0;
        vi.advanceTimersByTime(10_000);
        expect(sent.map(value => JSON.parse(value))).toEqual([{ type: 'conversation:select', data: { conversation_id: 'conv-1' } }]);
      } finally {
        widget.shutdown();
        vi.useRealTimers();
      }
    });

    it('keeps rapid sends in the same newly created conversation', () => {
      const manager = widget as any;
      const sent: string[] = [];
      manager.render = vi.fn();
      manager.connectionStatus = 'connected';
      manager.wsConnection = { readyState: MockWebSocket.OPEN, send: (value: string) => sent.push(value), close: vi.fn() };
      manager.handleSendMessage('Hello');
      manager.handleSendMessage('Pricing?');
      expect(sent.map(value => JSON.parse(value).type)).toEqual(['conversation:new', 'message:send']);
      manager.handleWSMessage({ type: 'conversation:created', data: { conversation_id: 'conv-new' } });
      expect(sent.map(value => JSON.parse(value).type)).toEqual(['conversation:new', 'message:send', 'conversation:select', 'message:send']);
      expect(manager.pendingOutgoingMessages.map((message: any) => message.conversationId)).toEqual(['conv-new', 'conv-new']);
    });

    it('restores a saved message into its conversation after a page reload', () => {
      const queuedAt = Date.now();
      sessionStorage.setItem('helpin_pending_messages_test-key', JSON.stringify([{
        id: 'temp-restored',
        content: 'Restored draft',
        conversationId: 'conv-1',
        queuedAt,
        lastSentConnection: 4,
      }]));
      (widget as any).widgetKey = 'test-key';
      (widget as any).activeConversationId = 'conv-1';
      (widget as any).pendingOutgoingMessages = (widget as any).restorePendingOutgoingMessages();

      (widget as any).restorePendingMessagesIntoThread();

      expect((widget as any).messages).toContainEqual(expect.objectContaining({
        id: 'temp-restored',
        content: 'Restored draft',
        conversationId: 'conv-1',
      }));
      expect((widget as any).pendingOutgoingMessages[0].lastSentConnection).toBe(-1);
    });

    it('keeps a quick option across a reload and sends it with the first message', () => {
      const manager = widget as any;
      const sent: string[] = [];
      manager.widgetKey = 'test-key';
      manager.widgetConfig = { workspaceId: 'ws_test', branding: { primaryColor: '#6366f1' }, features: {}, quickOptions: [{ id: 'opt-sales', label: 'Talk to sales' }] };
      manager.mountContainer = document.createElement('div');
      manager.wsConnection = { readyState: MockWebSocket.CLOSED, send: (payload: string) => sent.push(payload), close: vi.fn() };

      manager.render();
      (mountWidget as ReturnType<typeof vi.fn>).mock.calls.at(-1)?.[1].onQuickReply({ id: 'opt-sales', label: 'Talk to sales' });
      expect(manager.isOpen).toBe(true);
      expect(sent).toHaveLength(0);

      manager.pendingOutgoingMessages = manager.restorePendingOutgoingMessages();
      manager.wsConnection.readyState = MockWebSocket.OPEN;
      manager.connectionStatus = 'connected';
      manager.connectionGeneration = 2;
      manager.flushPendingOutgoingMessages();

      expect(sent.map((frame) => JSON.parse(frame))).toEqual([
        { type: 'conversation:new', data: {} },
        { type: 'message:send', data: { content: 'Talk to sales', quick_option_id: 'opt-sales' } },
      ]);
    });
  });

  describe('launcher bubble', () => {
    it('waits for the session, hides for returning visitors, and stays dismissed', () => {
      const manager = widget as any;
      manager.widgetKey = 'test-key';
      manager.widgetConfig = { workspaceId: 'ws_test', branding: { primaryColor: '#6366f1' }, features: {}, quickOptions: [{ id: 'opt-sales', label: 'Talk to sales' }] };
      expect(manager.shouldShowLauncherBubble()).toBe(false);
      manager.sessionToken = 'session';
      expect(manager.shouldShowLauncherBubble()).toBe(true);
      manager.conversations = [{ id: 'conv-1', subject: 'Earlier', status: 'open' }];
      expect(manager.shouldShowLauncherBubble()).toBe(false);
      manager.conversations = [];
      manager.widgetConfig.quickOptionsShowWhenClosed = false;
      expect(manager.shouldShowLauncherBubble()).toBe(false);
      manager.widgetConfig.quickOptionsShowWhenClosed = true;
      manager.open();
      expect(manager.shouldShowLauncherBubble()).toBe(false);
      manager.launcherBubbleDismissed = false;
      expect(manager.shouldShowLauncherBubble()).toBe(false); // remembered for the browser session
    });
  });

  describe('human handoff state', () => {
    it('restores the handoff timestamp used to distinguish an earlier human reply', () => {
      const startedAt = '2026-09-13T12:02:00Z';
      const conversation = (widget as any).mapConversation({ id: 'c', status: 'open', flow_state: 'waiting_for_human', handoff_started_at: startedAt });
      expect(conversation.handoffStartedAt).toBe(startedAt);
      (widget as any).conversations = [conversation];
      (widget as any).render = vi.fn();
      (widget as any).handleWSMessage({ type: 'conversation:escalated', data: { conversation_id: 'c', handoff_started_at: '2026-09-13T12:05:00Z' } });
      expect((widget as any).conversations[0].handoffStartedAt).toBe('2026-09-13T12:05:00Z');
    });
  });

  describe('AI answer feedback', () => {
    it('persists feedback through the widget session and restores the saved value', async () => {
      (widget as any).sessionToken = 'session-token';
      (widget as any).host = 'api.example.test';
      (widget as any).render = vi.fn();
      (widget as any).messages = [{ id: 'answer-1', content: 'Answer' }];
      fetchMock.mockResolvedValueOnce(new Response(JSON.stringify({ feedback: { helpful: false } }), { status: 200 }));
      await expect((widget as any).handleAnswerFeedback('answer-1', false)).resolves.toBe(false);
      expect(fetchMock).toHaveBeenCalledWith('https://api.example.test/widget/messages/answer-1/feedback', expect.objectContaining({
        method: 'POST', body: JSON.stringify({ session_token: 'session-token', helpful: false }),
      }));
      expect((widget as any).messages[0].answerFeedback).toBe(false);
      const restored = (widget as any).mapSupportMessage({ metadata: '{"visitor_feedback":{"helpful":false}}' });
      expect(restored.answerFeedback).toBe(false);
    });

    it('rejects a failed vote instead of marking it saved', async () => {
      (widget as any).sessionToken = 'session-token';
      fetchMock.mockResolvedValueOnce(new Response('{}', { status: 500 }));
      await expect((widget as any).handleAnswerFeedback('answer-1', true)).rejects.toThrow('Could not save');
    });

    it('syncs a vote from another tab without duplicating the reply or losing it to stale enrichment', () => {
      (widget as any).render = vi.fn();
      (widget as any).messages = [{ id: 'answer-1', content: 'Answer' }];
      const reply = { id: 'answer-1', sender_type: 'ai', message_type: 'reply', content: 'Answer' };
      (widget as any).handleWSMessage({ type: 'message:updated', data: { ...reply, metadata: '{"visitor_feedback":{"helpful":false}}' } });
      expect((widget as any).messages).toHaveLength(1);
      expect((widget as any).messages[0].answerFeedback).toBe(false);
      (widget as any).handleWSMessage({ type: 'message:updated', data: { ...reply, metadata: '{}' } });
      expect((widget as any).messages[0].answerFeedback).toBe(false);
    });

  });

  describe('conversation CSAT', () => {
    it('saves a rating on the server, then tracks and remembers it', async () => {
      const track = vi.fn();
      (globalThis as any).helpin = { track };
      (widget as any).host = 'api.example.test';
      (widget as any).widgetKey = 'test-key';
      (widget as any).sessionToken = 'session-token';
      (widget as any).activeConversationId = 'conv-1';
      (widget as any).conversations = [{ id: 'conv-1', subject: 'Help', status: 'resolved' }];
      (widget as any).messages = [{ role: 'agent' }];
      fetchMock.mockResolvedValueOnce(new Response(JSON.stringify({ csat: { rating: 4 } }), { status: 200 }));

      await (widget as any).handleCsatSubmit(4, ' Helpful and quick ');

      expect(fetchMock).toHaveBeenCalledWith('https://api.example.test/widget/conversations/conv-1/csat', expect.objectContaining({
        method: 'POST', body: JSON.stringify({ session_token: 'session-token', rating: 4, comment: 'Helpful and quick' }),
      }));
      expect(localStorage.setItem).toHaveBeenCalledWith('helpin_csat_test-key_conv-1', '1');
      expect((widget as any).conversations[0].csatRating).toBe(4);
      expect(track).toHaveBeenCalledWith('support_conversation_csat', {
        conversation_id: 'conv-1',
        rating: 4,
        feedback: 'Helpful and quick',
        handled_by: 'human',
      });
      delete (globalThis as any).helpin;
    });

    it('rejects a failed rating without marking it submitted', async () => {
      (widget as any).widgetKey = 'test-key';
      (widget as any).sessionToken = 'session-token';
      (widget as any).activeConversationId = 'conv-1';
      fetchMock.mockResolvedValueOnce(new Response('{}', { status: 409 }));

      await expect((widget as any).handleCsatSubmit(2)).rejects.toThrow('can no longer be rated');
      expect(localStorage.setItem).not.toHaveBeenCalledWith('helpin_csat_test-key_conv-1', '1');
    });

    it('keeps a known rating when a later conversation list omits it', () => {
      (widget as any).render = vi.fn();
      (widget as any).conversations = [(widget as any).mapConversation({ id: 'conv-2', status: 'resolved', csat_rating: 4 })];
      (widget as any).handleWSMessage({ type: 'conversations:listed', data: { conversations: [{ id: 'conv-2', status: 'resolved' }] } });
      expect((widget as any).conversations[0].csatRating).toBe(4);
    });

    it('reports a network failure in plain words', async () => {
      (widget as any).sessionToken = 'session-token';
      (widget as any).activeConversationId = 'conv-1';
      fetchMock.mockRejectedValueOnce(new TypeError('Failed to fetch'));
      await expect((widget as any).handleCsatSubmit(3)).rejects.toThrow('Check your connection');
    });

    it('treats a rating saved on another device as submitted', () => {
      (widget as any).widgetKey = 'test-key';
      (widget as any).conversations = [(widget as any).mapConversation({ id: 'conv-2', status: 'resolved', csat_rating: 5 })];
      expect((widget as any).hasSubmittedCsat('conv-2')).toBe(true);
      expect((widget as any).hasSubmittedCsat('conv-3')).toBe(false);
    });

    it('exposes persisted CSAT state to the mounted widget', () => {
      (localStorage.getItem as any).mockImplementation((key: string) => key === 'helpin_csat_test-key_conv-1' ? '1' : null);
      (widget as any).widgetKey = 'test-key';
      (widget as any).activeConversationId = 'conv-1';
      (widget as any).widgetConfig = {
        workspaceId: 'ws_test', branding: { primaryColor: '#6366f1' }, features: {},
      };
      (widget as any).mountContainer = document.createElement('div');

      (widget as any).render();

      expect((mountWidget as ReturnType<typeof vi.fn>).mock.calls.at(-1)?.[1].csatSubmitted).toBe(true);
    });
  });

  describe('typing fallback', () => {
    it('should send typing indicators over HTTP when websocket is unavailable', async () => {
      vi.useFakeTimers();

      const fetchMock = vi.fn(() =>
        Promise.resolve({
          ok: true,
          json: () => Promise.resolve({
            workspaceId: 'ws_test',
            branding: { primaryColor: '#6366f1' },
            features: {}
          }),
        })
      );
      vi.stubGlobal('fetch', fetchMock);

      (widget as any).host = 'client.helpin.ai';
      (widget as any).sessionToken = 'session-123';
      (widget as any).wsConnection = { readyState: 3, close: vi.fn(), onclose: null };

      (widget as any).handleTyping('hello');
      await Promise.resolve();

      expect(fetchMock).toHaveBeenCalledWith(
        'https://client.helpin.ai/widget/typing',
        expect.objectContaining({
          method: 'POST',
          body: JSON.stringify({ session_token: 'session-123', is_typing: true }),
        }),
      );

      await vi.advanceTimersByTimeAsync(5000);

      expect(fetchMock).toHaveBeenCalledWith(
        'https://client.helpin.ai/widget/typing',
        expect.objectContaining({
          method: 'POST',
          body: JSON.stringify({ session_token: 'session-123', is_typing: false }),
        }),
      );

      vi.useRealTimers();
    });

    it('throttles websocket typing:start payloads and sends typing:stop once idle', async () => {
      vi.useFakeTimers();

      const sent: string[] = [];
      (widget as any).sessionToken = 'session-123';
      (widget as any).wsConnection = {
        readyState: WebSocket.OPEN,
        send: (payload: string) => sent.push(payload),
        close: vi.fn(),
        onclose: null,
      };

      (widget as any).handleTyping('h');
      (widget as any).handleTyping('he');
      await vi.advanceTimersByTimeAsync(100);
      (widget as any).handleTyping('hel');
      await vi.advanceTimersByTimeAsync(220);
      (widget as any).handleTyping('hello');

      const startFrames = sent.map((frame) => JSON.parse(frame)).filter((frame) => frame.type === 'typing:start');
      expect(startFrames).toEqual([
        { type: 'typing:start', data: { content: 'h' } },
        { type: 'typing:start', data: { content: 'hello' } },
      ]);

      await vi.advanceTimersByTimeAsync(5000);
      expect(sent.map((frame) => JSON.parse(frame))).toContainEqual({
        type: 'typing:stop',
        data: {},
      });

      vi.useRealTimers();
    });
  });

  describe('widget unread counts', () => {
    it('keeps conversation badges and launcher unread totals in sync for support replies', async () => {
      widget.boot({ key: 'test-key' });
      await new Promise((r) => setTimeout(r, 100));

      (widget as any).conversations = [{
        id: 'conv-1',
        subject: 'Question',
        status: 'open',
        lastMessage: 'Customer message',
        lastMessageAt: new Date().toISOString(),
        unreadCount: 0,
      }];

      const unreadSpy = vi.fn();
      widget.onUnreadCountChange(unreadSpy);
      widget.show();

      (widget as any).activeConversationId = 'conv-2';
      (widget as any).handleWSMessage({
        type: 'message:received',
        data: {
          id: 'msg-1',
          conversation_id: 'conv-1',
          sender_type: 'user',
          content: 'Agent follow-up',
          created_at: new Date().toISOString(),
        },
      });

      const latestOptions = (mountWidget as ReturnType<typeof vi.fn>).mock.calls.at(-1)?.[1];
      expect(latestOptions?.conversations?.[0]?.unreadCount).toBe(1);
      expect(latestOptions?.unreadCount).toBe(1);
      expect(unreadSpy).toHaveBeenLastCalledWith(1);
    });

    it('updates the document title for hidden-tab inbound replies', async () => {
      widget.boot({ key: 'test-key' });
      await new Promise((r) => setTimeout(r, 100));

      (widget as any).conversations = [{
        id: 'conv-1',
        subject: 'Question',
        status: 'open',
        lastMessage: 'Customer message',
        lastMessageAt: new Date().toISOString(),
        unreadCount: 0,
      }];

      hasFocusSpy.mockReturnValue(false);
      setDocumentVisibility('hidden');
      document.dispatchEvent(new Event('visibilitychange'));

      (widget as any).activeConversationId = 'conv-2';
      (widget as any).handleWSMessage({
        type: 'message:received',
        data: {
          id: 'msg-1',
          conversation_id: 'conv-1',
          sender_type: 'user',
          content: 'Agent follow-up',
          created_at: new Date().toISOString(),
        },
      });

      expect(document.title).toBe('(1) New reply');
    });

    it('treats a hidden active conversation as unread until focus returns', async () => {
      widget.boot({ key: 'test-key' });
      await new Promise((r) => setTimeout(r, 100));

      const sentFrames: string[] = [];
      (widget as any).wsConnection = {
        readyState: WebSocket.OPEN,
        send: (payload: string) => sentFrames.push(payload),
        close: vi.fn(),
      };

      (widget as any).isOpen = true;
      (widget as any).currentView = 'conversation';
      (widget as any).activeConversationId = 'conv-1';
      (widget as any).conversations = [{
        id: 'conv-1',
        subject: 'Question',
        status: 'open',
        lastMessage: 'Customer message',
        lastMessageAt: new Date().toISOString(),
        unreadCount: 0,
      }];

      hasFocusSpy.mockReturnValue(false);
      setDocumentVisibility('hidden');
      document.dispatchEvent(new Event('visibilitychange'));

      (widget as any).handleWSMessage({
        type: 'message:received',
        data: {
          id: 'msg-hidden-active',
          conversation_id: 'conv-1',
          sender_type: 'user',
          content: 'Agent follow-up',
          created_at: new Date().toISOString(),
        },
      });

      expect(document.title).toBe('(1) New reply');
      expect((widget as any).conversations[0].unreadCount).toBe(1);
      expect(sentFrames).toEqual([]);

      hasFocusSpy.mockReturnValue(true);
      setDocumentVisibility('visible');
      window.dispatchEvent(new Event('focus'));

      expect(document.title).toBe('Original title');
      expect((widget as any).conversations[0].unreadCount).toBe(0);
      expect(sentFrames.map((frame) => JSON.parse(frame))).toContainEqual({
        type: 'conversation:read',
        data: { conversation_id: 'conv-1' },
      });
    });

    it('does not update the document title for system messages', async () => {
      widget.boot({ key: 'test-key' });
      await new Promise((r) => setTimeout(r, 100));

      (widget as any).conversations = [{
        id: 'conv-1',
        subject: 'Question',
        status: 'open',
        lastMessage: 'Customer message',
        lastMessageAt: new Date().toISOString(),
        unreadCount: 0,
      }];

      hasFocusSpy.mockReturnValue(false);
      setDocumentVisibility('hidden');
      document.dispatchEvent(new Event('visibilitychange'));

      (widget as any).activeConversationId = 'conv-2';
      (widget as any).handleWSMessage({
        type: 'message:received',
        data: {
          id: 'msg-2',
          conversation_id: 'conv-1',
          sender_type: 'user',
          message_type: 'system',
          system_event_type: 'teammate_joined',
          content: 'Jarek joined the conversation',
          created_at: new Date().toISOString(),
        },
      });

      expect(document.title).toBe('Original title');
    });

    it('restores the original document title when the page regains focus', async () => {
      widget.boot({ key: 'test-key' });
      await new Promise((r) => setTimeout(r, 100));

      (widget as any).conversations = [{
        id: 'conv-1',
        subject: 'Question',
        status: 'open',
        lastMessage: 'Customer message',
        lastMessageAt: new Date().toISOString(),
        unreadCount: 0,
      }];

      hasFocusSpy.mockReturnValue(false);
      setDocumentVisibility('hidden');
      document.dispatchEvent(new Event('visibilitychange'));

      (widget as any).activeConversationId = 'conv-2';
      (widget as any).handleWSMessage({
        type: 'message:received',
        data: {
          id: 'msg-3',
          conversation_id: 'conv-1',
          sender_type: 'user',
          content: 'Agent follow-up',
          created_at: new Date().toISOString(),
        },
      });

      expect(document.title).toBe('(1) New reply');

      hasFocusSpy.mockReturnValue(true);
      setDocumentVisibility('visible');
      window.dispatchEvent(new Event('focus'));

      expect(document.title).toBe('Original title');
    });

    it('clears title notifications when the unread conversation is opened', async () => {
      widget.boot({ key: 'test-key' });
      await new Promise((r) => setTimeout(r, 100));

      (widget as any).conversations = [{
        id: 'conv-1',
        subject: 'Question',
        status: 'open',
        lastMessage: 'Customer message',
        lastMessageAt: new Date().toISOString(),
        unreadCount: 0,
      }];

      hasFocusSpy.mockReturnValue(false);
      setDocumentVisibility('hidden');
      document.dispatchEvent(new Event('visibilitychange'));

      (widget as any).activeConversationId = 'conv-2';
      (widget as any).handleWSMessage({
        type: 'message:received',
        data: {
          id: 'msg-4',
          conversation_id: 'conv-1',
          sender_type: 'user',
          content: 'Agent follow-up',
          created_at: new Date().toISOString(),
        },
      });

      expect(document.title).toBe('(1) New reply');

      (widget as any).handleSelectConversation('conv-1');

      expect(document.title).toBe('Original title');
    });

    it('maps via_channel and respects #helpin-conv deep links on session join', async () => {
      window.location.hash = '#helpin-conv=conv-2';

      widget.boot({ key: 'test-key' });
      await new Promise((r) => setTimeout(r, 100));

      const sentFrames: string[] = [];
      (widget as any).wsConnection = {
        readyState: WebSocket.OPEN,
        send: (payload: string) => sentFrames.push(payload),
        close: vi.fn(),
      };

      (widget as any).handleWSMessage({
        type: 'session:joined',
        data: {
          session_token: 'session-1',
          expires_at: new Date(Date.now() + 60_000).toISOString(),
          is_anonymous: true,
          conversations: [
            {
              id: 'conv-1',
              subject: 'First',
              status: 'open',
              created_at: new Date().toISOString(),
              updated_at: new Date().toISOString(),
            },
            {
              id: 'conv-2',
              subject: 'Second',
              status: 'open',
              created_at: new Date().toISOString(),
              updated_at: new Date().toISOString(),
            },
          ],
          messages: [
            {
              id: 'msg-1',
              conversation_id: 'conv-2',
              sender_type: 'user',
              content: 'Email reply',
              via_channel: 'email',
              email_visible_text: 'Fresh email reply',
              email_quoted_text: 'Earlier email',
              email_has_quoted_content: true,
              email_projection_confidence: 'high',
              email_projection_version: 1,
              created_at: new Date().toISOString(),
            },
          ],
        },
      });

      const latestOptions = (mountWidget as ReturnType<typeof vi.fn>).mock.calls.at(-1)?.[1];
      expect(latestOptions?.messages?.[0]?.viaChannel).toBe('email');
      expect(latestOptions?.messages?.[0]).toMatchObject({
        emailVisibleText: 'Fresh email reply',
        emailQuotedText: 'Earlier email',
        emailHasQuotedContent: true,
        emailProjectionConfidence: 'high',
        emailProjectionVersion: 1,
      });
      expect((widget as any).activeConversationId).toBe('conv-2');
      expect((widget as any).currentView).toBe('conversation');
      expect((widget as any).isOpen).toBe(true);
      expect(sentFrames.map((frame) => JSON.parse(frame))).toContainEqual({
        type: 'conversation:select',
        data: { conversation_id: 'conv-2' },
      });

      window.location.hash = '';
    });
  });

  describe('uploads and transcripts', () => {
    let uploadXHR: any;
    beforeEach(() => {
      uploadXHR = {
        status: 200, upload: {}, open: vi.fn(), setRequestHeader: vi.fn(), abort: vi.fn(),
        send: vi.fn(() => queueMicrotask(() => uploadXHR.onload?.())),
      };
      vi.stubGlobal('XMLHttpRequest', vi.fn(() => uploadXHR));
    });

    it('passes upload cancellation and progress options through the mounted callback', async () => {
      (widget as any).widgetConfig = { workspaceId: 'ws_test', branding: {}, features: {} };
      (widget as any).mountContainer = document.createElement('div');
      const upload = vi.spyOn(widget as any, 'handleUploadAttachment').mockResolvedValue(null);
      (widget as any).render();
      const mounted = (mountWidget as ReturnType<typeof vi.fn>).mock.calls.at(-1)?.[1];
      const file = new File(['hello'], 'note.txt');
      const options = { signal: new AbortController().signal, onProgress: vi.fn() };
      await mounted.onUploadAttachment(file, 'local', options);
      expect(upload).toHaveBeenCalledWith(file, 'local', options);
    });
    it('uploads attachments through init, put, and confirm requests', async () => {
      fetchMock
        .mockResolvedValueOnce({
          ok: true,
          json: async () => ({
            attachment: { id: 'att-1' },
            upload_url: 'https://upload.example.com/att-1',
            public_url: 'https://cdn.example.com/att-1.png',
          }),
        })
        .mockResolvedValueOnce({ ok: true });

      (widget as any).host = 'client.helpin.ai';
      (widget as any).sessionToken = 'session-123';

      const file = new File(['hello'], 'note.txt', { type: 'text/plain' });
      const result = await (widget as any).handleUploadAttachment(file, 'local-1');

      expect(result).toEqual({
        attachmentId: 'att-1',
        url: 'https://cdn.example.com/att-1.png',
      });
      expect(fetchMock).toHaveBeenNthCalledWith(
        1,
        'https://client.helpin.ai/widget/support/attachments',
        expect.objectContaining({
          method: 'POST',
          headers: expect.objectContaining({ 'X-Session-Token': 'session-123' }),
        }),
      );
      expect(uploadXHR.open).toHaveBeenCalledWith('PUT', 'https://upload.example.com/att-1', true);
      expect(uploadXHR.send).toHaveBeenCalledWith(file);
      expect(fetchMock).toHaveBeenNthCalledWith(
        2,
        'https://client.helpin.ai/widget/support/attachments/att-1/confirm',
        expect.objectContaining({ method: 'PATCH' }),
      );
    });

    it('throws a helpful error when attachment confirmation fails', async () => {
      fetchMock
        .mockResolvedValueOnce({
          ok: true,
          json: async () => ({
            attachment: { id: 'att-2' },
            upload_url: 'https://upload.example.com/att-2',
            public_url: 'https://cdn.example.com/att-2.png',
          }),
        })
        .mockResolvedValueOnce({ ok: false, status: 500 });

      (widget as any).host = 'client.helpin.ai';
      (widget as any).sessionToken = 'session-123';

      const file = new File(['hello'], 'note.txt', { type: 'text/plain' });
      await expect((widget as any).handleUploadAttachment(file, 'local-2')).rejects.toThrow('Unable to confirm the file upload (HTTP 500)');
    });

    it('requests a transcript and stores the supplied email after success', async () => {
      fetchMock.mockResolvedValueOnce({
        ok: true,
        json: async () => ({
          success: true,
          message: 'Transcript sent to person@example.com',
        }),
      });

      (widget as any).host = 'client.helpin.ai';
      (widget as any).sessionToken = 'session-123';
      (widget as any).activeConversationId = 'conv-1';

      await expect(widget.requestConversationTranscript('person@example.com')).resolves.toEqual({
        success: true,
        message: 'Transcript sent to person@example.com',
      });
      expect((widget as any).currentEmail).toBe('person@example.com');
      expect(fetchMock).toHaveBeenCalledWith(
        'https://client.helpin.ai/widget/conversations/conv-1/transcript',
        expect.objectContaining({
          method: 'POST',
          body: JSON.stringify({
            session_token: 'session-123',
            email: 'person@example.com',
          }),
        }),
      );
    });

    it('surfaces transcript precondition and server errors', async () => {
      await expect(widget.requestConversationTranscript('person@example.com')).rejects.toThrow('Session not ready');

      (widget as any).sessionToken = 'session-123';
      await expect(widget.requestConversationTranscript('person@example.com')).rejects.toThrow('No active conversation');

      (widget as any).activeConversationId = 'conv-1';
      fetchMock.mockResolvedValueOnce({
        ok: false,
        json: async () => ({ error: 'bad transcript request' }),
      });

      await expect(widget.requestConversationTranscript('person@example.com')).rejects.toThrow('bad transcript request');
    });
  });

  describe('delayed reply email capture', () => {
    it('persists identity only after the server confirms it and preserves handoff', async () => {
      (widget as any).widgetKey = 'test-key';
      (widget as any).anonymousId = 'visitor-id';
      (widget as any).host = 'events.helpin.ai';
      const emailSpy = vi.fn();
      widget.onUserEmailSupplied(emailSpy);
      let complete!: (value: unknown) => void;
      fetchMock.mockReturnValueOnce(new Promise((resolve) => { complete = resolve; }));
      const saving = (widget as any).handleCaptureEmail('visitor@example.com');
      expect((widget as any).currentEmail).not.toBe('visitor@example.com');
      complete({ ok: true, json: async () => ({ success: true }) });
      await saving;
      expect(fetchMock).toHaveBeenCalledWith('https://events.helpin.ai/widget/identify', expect.objectContaining({
        body: JSON.stringify({ api_key: 'test-key', anonymous_id: 'visitor-id', email: 'visitor@example.com', source: 'widget_prechat' }),
      }));
      expect((widget as any).currentEmail).toBe('visitor@example.com');
      expect(emailSpy).toHaveBeenCalledWith('visitor@example.com');
      expect((widget as any).preChatDone).toBe(true);
    });
    it('does not request contact details after a refusal but still asks after a real answer', () => {
      const manager = widget as any;
      manager.widgetConfig = { features: { emailCaptureTiming: 'after_ai_reply', forceIdentify: true } };
      manager.activeConversationId = 'conv-1';
      manager.conversations = [{ id: 'conv-1', status: 'open' }];
      manager.messages = [manager.mapSupportMessage({
        id: 'decline', sender_type: 'ai', content: 'I can’t help with that request.',
        metadata: JSON.stringify({ ai_reply_kind: 'decline' }),
      })];
      expect(manager.messages[0].aiReplyKind).toBe('decline');
      expect(manager.requiresEmailForChat()).toBe(false);
      manager.messages.push(manager.mapSupportMessage({
        id: 'answer', sender_type: 'ai', content: 'Open settings.',
        metadata: JSON.stringify({ ai_reply_kind: 'answer' }),
      }));
      expect(manager.requiresEmailForChat()).toBe(true);
    });

    it.each(['after_ai_reply', 'before_handoff'])('holds queued messages for %s and sends after confirmed capture', async timing => {
      const manager = widget as any;
      manager.widgetKey = 'test-key';
      manager.anonymousId = 'visitor-id';
      manager.widgetConfig = { features: { emailCaptureTiming: timing, forceIdentify: true } };
      manager.messages = [{ id: 'answer', role: 'ai', content: 'Answer' }];
      manager.activeConversationId = 'conv-1';
      manager.conversations = [{ id: 'conv-1', status: 'open', aiState: 'escalated', flowState: 'after_hours_queue' }];
      manager.connectionStatus = 'connected';
      const sent: string[] = [];
      manager.wsConnection = { readyState: WebSocket.OPEN, send: (payload: string) => sent.push(payload), close: vi.fn() };
      manager.pendingOutgoingMessages = [{ id: 'queued', content: 'Next question', conversationId: 'conv-1', queuedAt: Date.now(), lastSentConnection: -1 }];
      manager.flushPendingOutgoingMessages();
      expect(sent).toEqual([]);
      manager.handleWSMessage({type:'connection:error', data:{code:'email_required'}});
      expect(manager.isAIThinking).toBe(false);
      expect(manager.waitingForEmail).toBe(true);
      fetchMock.mockResolvedValueOnce({ok:true,json:async()=>({success:true})});
      await manager.handleCaptureEmail('visitor@example.com');
      expect(sent.map(frame=>JSON.parse(frame))).toContainEqual({type:'message:send',data:{content:'Next question'}});
    });
    it.each(['return to AI', 'optional email', 'never ask'])('releases queued handoff messages after %s', change => {
      const manager = widget as any;
      manager.widgetConfig = { features: { emailCaptureTiming: 'before_handoff', forceIdentify: true } };
      manager.activeConversationId = 'conv-1';
      manager.conversations = [{ id: 'conv-1', status: 'open', flowState: 'ai_handling' }];
      manager.connectionStatus = 'connected';
      const sent: string[] = [];
      manager.wsConnection = { readyState: WebSocket.OPEN, send: (payload: string) => sent.push(payload), close: vi.fn() };
      manager.pendingOutgoingMessages = [{ id: 'queued', content: 'Next question', conversationId: 'conv-1', queuedAt: Date.now(), lastSentConnection: -1 }];
      manager.handleWSMessage({ type: 'conversation:escalated', data: { conversation_id: 'conv-1', flow_state: 'waiting_for_human', handoff_state: 'live' } });
      manager.flushPendingOutgoingMessages();
      expect(sent).toEqual([]);
      manager.handleWSMessage({ type: 'connection:error', data: { code: 'email_required' } });
      expect(sent.map(frame => JSON.parse(frame).type)).toEqual(['conversations:list']);
      if (change === 'return to AI') {
        manager.handleWSMessage({ type: 'conversations:listed', data: { conversations: [{ id: 'conv-1', status: 'open', flow_state: 'ai_handling', ai_state: 'escalated' }] } });
      } else {
        manager.handleWSMessage({ type: 'config:updated', data: { features: { emailCaptureTiming: change === 'never ask' ? 'never' : 'before_handoff', forceIdentify: change === 'never ask' } } });
      }
      manager.flushPendingOutgoingMessages();
      expect(sent.map(frame => JSON.parse(frame))).toContainEqual({ type: 'message:send', data: { content: 'Next question' } });
    });
    it('does not save a rejected identity locally', async () => {
      (widget as any).widgetKey = 'test-key';
      (widget as any).anonymousId = 'visitor-id';
      fetchMock.mockResolvedValueOnce({ ok: false, json: async () => ({ error: 'rejected' }) });
      await expect((widget as any).handleCaptureEmail('visitor@example.com')).rejects.toThrow();
      expect((widget as any).currentEmail).not.toBe('visitor@example.com');
    });
    it('preserves delayed capture metadata in restored messages', () => {
      const mapped = (widget as any).mapSupportMessage({ sender_type: 'ai', message_type: 'system', system_event_type: 'delayed_team_reply', metadata: JSON.stringify({ delayed_team_reply: true, capture_email: true }) });
      expect(mapped).toMatchObject({ delayedTeamReply: true, captureEmail: true, role: 'ai' });
    });
  });

  describe('pre-chat and websocket event handling', () => {
    it('persists pre-chat completion only after confirmed identity save and tracks leads', async () => {
      const sent: string[] = [];
      const track = vi.fn();
      (globalThis as any).helpin = { track };

      const emailSpy = vi.fn();
      widget.onUserEmailSupplied(emailSpy);
      (widget as any).widgetKey = 'test-key';
      (widget as any).wsConnection = {
        readyState: WebSocket.OPEN,
        send: (payload: string) => sent.push(payload),
        close: vi.fn(),
        onclose: null,
      };

      (widget as any).anonymousId = 'visitor-id';
      fetchMock.mockResolvedValueOnce({ ok: true, json: async () => ({ success: true }) });
      await (widget as any).handlePreChatSubmit({ email: 'lead@example.com', phone: '' });

      fetchMock.mockResolvedValueOnce({ ok: true, json: async () => ({ success: true }) });
      await (widget as any).handleCaptureEmail('lead@example.com', '+1234567890');
      expect(emailSpy).toHaveBeenCalledOnce();
      expect(track).toHaveBeenCalledOnce();
      expect(emailSpy).toHaveBeenCalledWith('lead@example.com');
      expect(localStorage.setItem).toHaveBeenCalledWith('helpin_prechat_test-key', '1');
      expect(track).toHaveBeenCalledWith('lead', { email: 'lead@example.com' });
      expect(fetchMock).toHaveBeenCalledWith(expect.stringContaining('/widget/identify'), expect.objectContaining({
        body: JSON.stringify({ api_key: 'test-key', anonymous_id: 'visitor-id', email: 'lead@example.com', phone: '+1234567890', source: 'widget_prechat' }),
      }));
      expect((widget as any).currentEmail).toBe('lead@example.com');
      expect((widget as any).preChatDone).toBe(true);
      expect((widget as any).messages).not.toEqual(
        expect.arrayContaining([
          expect.objectContaining({ id: expect.stringContaining('prechat-confirm-') }),
        ]),
      );
    });

    it('upgrades an anonymous restored session when boot user email is provided', async () => {
      const sent: string[] = [];
      (widget as any).wsConnection = {
        readyState: WebSocket.OPEN,
        send: (payload: string) => sent.push(payload),
        close: vi.fn(),
        onclose: null,
      };
      (widget as any).config = {
        key: 'test-key',
        user: {
          email: 'boot@example.com',
          name: 'Boot User',
          company: { id: 'account-boot', name: 'Boot Account', created_at: '2025-01-01' },
        },
      };
      (widget as any).widgetKey = 'test-key';

      (widget as any).handleWSMessage({
        type: 'session:joined',
        data: {
          session_token: 'session-1',
          expires_at: new Date(Date.now() + 60_000).toISOString(),
          is_anonymous: true,
          conversations: [],
          messages: [],
        },
      });

      expect(sent.map((frame) => JSON.parse(frame))).toContainEqual({
        type: 'session:upgrade',
        data: {
          email: 'boot@example.com',
          first_name: '',
          last_name: '',
          name: 'Boot User',
          source: 'sdk_identify',
          company: { id: 'account-boot', name: 'Boot Account', created_at: '2025-01-01' },
        },
      });
      expect((widget as any).currentEmail).toBe('boot@example.com');
    });

    it('maps escalation system messages to the system role for restored sessions', () => {
      (widget as any).widgetConfig = {
        workspaceId: 'ws_test',
        branding: { primaryColor: '#6366f1' },
        features: {},
      };
      (widget as any).mountContainer = document.createElement('div');

      (widget as any).handleWSMessage({
        type: 'session:joined',
        data: {
          session_token: 'session-1',
          expires_at: new Date(Date.now() + 60_000).toISOString(),
          is_anonymous: true,
          conversations: [
            {
              id: 'conv-1',
              subject: 'Support',
              status: 'open',
              ai_state: 'escalated',
              flow_state: 'waiting_for_human',
              created_at: new Date().toISOString(),
              updated_at: new Date().toISOString(),
            },
          ],
          messages: [
            {
              id: 'msg-1',
              conversation_id: 'conv-1',
              sender_type: 'agent',
              message_type: 'system',
              content: 'Let me connect you with a team member who can help further.',
              created_at: new Date().toISOString(),
            },
          ],
        },
      });

      const latestOptions = (mountWidget as ReturnType<typeof vi.fn>).mock.calls.at(-1)?.[1];
      expect(latestOptions?.messages?.[0]?.role).toBe('system');
      expect(latestOptions?.activeConversation?.aiState).toBe('escalated');
      expect(latestOptions?.activeConversation?.flowState).toBe('waiting_for_human');
    });

    it('marks the active conversation escalated when an escalation event arrives', () => {
      (widget as any).widgetConfig = {
        workspaceId: 'ws_test',
        branding: { primaryColor: '#6366f1' },
        features: {},
      };
      (widget as any).mountContainer = document.createElement('div');
      (widget as any).activeConversationId = 'conv-1';
      (widget as any).conversations = [
        {
          id: 'conv-1',
          subject: 'Support',
          status: 'open',
          aiState: 'pending',
          flowState: 'ai_handling',
          unreadCount: 0,
        },
      ];

      (widget as any).handleWSMessage({
        type: 'conversation:escalated',
        data: {
          conversation_id: 'conv-1',
          flow_state: 'waiting_for_human',
          active_teammate: {
            user_id: 'user-1',
            name: 'Agent One',
            status: 'online',
          },
        },
      });

      const latestOptions = (mountWidget as ReturnType<typeof vi.fn>).mock.calls.at(-1)?.[1];
      expect(latestOptions?.activeConversation?.aiState).toBe('escalated');
      expect(latestOptions?.activeConversation?.flowState).toBe('waiting_for_human');
      expect(latestOptions?.activeConversation?.activeTeammate).toMatchObject({
        userId: 'user-1',
        name: 'Agent One',
        status: 'online',
      });
    });

    it('does not request human escalation when the active conversation is already escalated', () => {
      const sent: string[] = [];
      (widget as any).activeConversationId = 'conv-1';
      (widget as any).conversations = [
        {
          id: 'conv-1',
          subject: 'Support',
          status: 'open',
          aiState: 'escalated',
        },
      ];
      (widget as any).wsConnection = {
        readyState: WebSocket.OPEN,
        send: (payload: string) => sent.push(payload),
        close: vi.fn(),
        onclose: null,
      };

      (widget as any).handleEscalateToHuman();

      expect(sent).toEqual([]);
    });

    it('only sends one human escalation request while one is in flight', () => {
      const sent: string[] = [];
      (widget as any).activeConversationId = 'conv-1';
      (widget as any).conversations = [
        {
          id: 'conv-1',
          subject: 'Support',
          status: 'open',
          aiState: 'pending',
        },
      ];
      (widget as any).wsConnection = {
        readyState: WebSocket.OPEN,
        send: (payload: string) => sent.push(payload),
        close: vi.fn(),
        onclose: null,
      };

      (widget as any).handleEscalateToHuman();
      (widget as any).handleEscalateToHuman();

      expect(sent.map((frame) => JSON.parse(frame))).toEqual([
        { type: 'conversation:escalate', data: {} },
      ]);
    });

    it('refreshes conversation list when the rendered widget switches to messages view', async () => {
      const sent: string[] = [];
      (widget as any).widgetConfig = {
        workspaceId: 'ws_test',
        branding: { primaryColor: '#6366f1' },
        features: {},
      };
      (widget as any).mountContainer = document.createElement('div');
      (widget as any).wsConnection = {
        readyState: WebSocket.OPEN,
        send: (payload: string) => sent.push(payload),
        close: vi.fn(),
        onclose: null,
      };

      (widget as any).render();

      const latestOptions = (mountWidget as ReturnType<typeof vi.fn>).mock.calls.at(-1)?.[1];
      latestOptions.onViewChange('messages');

      expect(sent.map((frame) => JSON.parse(frame))).toContainEqual({
        type: 'conversations:list',
        data: {},
      });
    });

    it('consumes a pending article request when widget navigation leaves the article', () => {
      (widget as any).widgetConfig = {
        workspaceId: 'ws_test',
        branding: { primaryColor: '#6366f1' },
        features: {},
      };
      (widget as any).mountContainer = document.createElement('div');
      (widget as any).openArticleRequest = { key: 1, articleSlug: 'article-123' };

      (widget as any).render();
      const articleOptions = (mountWidget as ReturnType<typeof vi.fn>).mock.calls.at(-1)?.[1];
      expect(articleOptions.openArticleRequest).toEqual({ key: 1, articleSlug: 'article-123' });

      articleOptions.onViewChange('help');
      (widget as any).render();

      const helpOptions = (mountWidget as ReturnType<typeof vi.fn>).mock.calls.at(-1)?.[1];
      expect(helpOptions.initialView).toBe('help');
      expect(helpOptions.openArticleRequest).toBeUndefined();
    });

    it('updates cache and normalizes teammate payloads on config:updated', () => {
      (widget as any).widgetKey = 'test-key';
      (widget as any).widgetConfig = {
        workspaceId: 'ws_test',
        branding: { primaryColor: '#6366f1' },
        features: {},
      };
      (widget as any).mountContainer = document.createElement('div');

      (widget as any).handleWSMessage({
        type: 'config:updated',
        data: {
          workspaceId: 'ws_test',
          branding: { primaryColor: '#123456' },
          features: {},
          availableTeammates: [
            { user_id: 'user-1', name: 'Agent One', avatar_url: 'https://example.com/1.png', status: 'online' },
            { user_id: '', name: 'Ignored' },
          ],
        },
      });

      const latestOptions = (mountWidget as ReturnType<typeof vi.fn>).mock.calls.at(-1)?.[1];
      expect(latestOptions?.config?.availableTeammates).toEqual([
        {
          userId: 'user-1',
          name: 'Agent One',
          avatarUrl: 'https://example.com/1.png',
          status: 'online',
        },
      ]);
      expect(localStorage.setItem).toHaveBeenCalledWith(
        'helpin_wc_test-key',
        expect.stringContaining('"primaryColor":"#123456"'),
      );
    });

    it('updates home teammate presence from teammate:presence events', () => {
      (widget as any).widgetConfig = {
        workspaceId: 'ws_test',
        branding: { primaryColor: '#6366f1' },
        features: {},
        availableTeammates: [
          { userId: 'user-1', name: 'Agent One', status: 'offline' },
          { userId: 'user-2', name: 'Agent Two', status: 'away' },
        ],
      };
      (widget as any).mountContainer = document.createElement('div');

      (widget as any).handleWSMessage({
        type: 'teammate:presence',
        data: {
          user_id: 'user-1',
          status: 'online',
        },
      });

      const latestOptions = (mountWidget as ReturnType<typeof vi.fn>).mock.calls.at(-1)?.[1];
      expect(latestOptions?.config?.availableTeammates).toEqual([
        { userId: 'user-1', name: 'Agent One', status: 'online' },
        { userId: 'user-2', name: 'Agent Two', status: 'away' },
      ]);
    });

    it('marks selected conversations read locally and requests their message history', () => {
      const sent: string[] = [];
      (widget as any).widgetConfig = {
        workspaceId: 'ws_test',
        branding: { primaryColor: '#6366f1' },
        features: {},
      };
      (widget as any).mountContainer = document.createElement('div');
      (widget as any).conversations = [
        {
          id: 'conv-1',
          subject: 'Question',
          status: 'open',
          unreadCount: 2,
          activeTeammate: { userId: 'user-1', name: 'Agent One', status: 'online' },
        },
      ];
      (widget as any).wsConnection = {
        readyState: WebSocket.OPEN,
        send: (payload: string) => sent.push(payload),
        close: vi.fn(),
        onclose: null,
      };

      (widget as any).handleSelectConversation('conv-1');

      const latestOptions = (mountWidget as ReturnType<typeof vi.fn>).mock.calls.at(-1)?.[1];
      expect(latestOptions?.activeConversation?.id).toBe('conv-1');
      expect(latestOptions?.conversations?.[0]?.unreadCount).toBe(0);
      expect(sent.map((frame) => JSON.parse(frame))).toContainEqual({
        type: 'conversation:select',
        data: { conversation_id: 'conv-1' },
      });
    });
  });
});
