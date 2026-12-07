import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, waitFor } from '@testing-library/preact';
import { ChatWindow } from '../components/ChatWindow';
import { mountWidget, unmountWidget } from '../index';
import type { UploadAttachment } from '../hooks/useAttachmentUploads';

const baseConfig = {
  workspaceId: 'ws_123',
  workspaceName: 'Acme',
  branding: {
    primaryColor: '#6366f1',
    welcomeMessage: 'How can we help?',
    widgetPosition: 'bottom-right' as const,
    showBranding: true,
    colorScheme: 'light' as const,
  },
  features: {
    aiEnabled: false,
    aiFirst: false,
    showTalkToHuman: false,
    escalationMessage: 'Let me connect you with a team member who can help further.',
    fileUploads: false,
    preChatForm: false,
    requirePhone: false,
    csatRating: false,
    forceIdentify: false,
  },
  availability: {
    isOnline: true,
    statusText: 'Online now',
    replyTimeText: 'We typically reply in a few minutes',
  },
};

describe('ChatWindow', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  const sampleMessage = {
    id: 'msg-1',
    conversationId: 'conv-1',
    role: 'customer' as const,
    content: 'Need help',
    isInternal: false,
    createdAt: new Date().toISOString(),
  };

  it('does not render when closed', () => {
    const { container } = render(
      <ChatWindow
        config={baseConfig}
        messages={[]}
        isOpen={false}
        onClose={() => {}}
        onSendMessage={() => {}}
        onQuickReply={() => {}}
        showPreChatForm={false}
        onPreChatSubmit={() => {}}
      />,
    );

    expect(container.querySelector('.helpin-chat-window')).toBeFalsy();
  });

  it('uses a right-position modifier class without inline offsets', () => {
    const { container } = render(
      <ChatWindow
        config={baseConfig}
        messages={[]}
        isOpen={true}
        onClose={() => {}}
        onSendMessage={() => {}}
        onQuickReply={() => {}}
        showPreChatForm={false}
        onPreChatSubmit={() => {}}
      />,
    );

    const windowEl = container.querySelector('.helpin-chat-window') as HTMLElement;
    expect(windowEl.className).toContain('helpin-chat-window--right');
    expect(windowEl.style.bottom).toBe('');
    expect(windowEl.style.right).toBe('');
  });

  it('uses the current light and dark themes when the color scheme follows the system', () => {
    let prefersDark = false;
    let notifyThemeChange: (() => void) | undefined;
    const removeEventListener = vi.fn();

    vi.stubGlobal('matchMedia', vi.fn(() => ({
      get matches() {
        return prefersDark;
      },
      media: '(prefers-color-scheme: dark)',
      onchange: null,
      addEventListener: vi.fn((_event: string, listener: () => void) => {
        notifyThemeChange = listener;
      }),
      removeEventListener,
      addListener: vi.fn(),
      removeListener: vi.fn(),
      dispatchEvent: vi.fn(),
    })));

    const { container, unmount } = render(
      <ChatWindow
        config={{
          ...baseConfig,
          branding: {
            ...baseConfig.branding,
            colorScheme: 'system',
          },
        }}
        messages={[]}
        isOpen={true}
        onClose={() => {}}
        onSendMessage={() => {}}
        onQuickReply={() => {}}
        showPreChatForm={false}
        onPreChatSubmit={() => {}}
      />,
    );

    const windowEl = container.querySelector('.helpin-chat-window') as HTMLElement;
    expect(windowEl.className).toContain('helpin-theme-light');
    expect(windowEl.className).not.toContain('helpin-theme-system');

    prefersDark = true;
    act(() => notifyThemeChange?.());
    expect(windowEl.className).toContain('helpin-theme-dark');

    unmount();
    expect(removeEventListener).toHaveBeenCalledWith('change', expect.any(Function));
  });

  it('uses the configured brand color and a contrasting icon color for the active rail item', () => {
    const { container } = render(
      <ChatWindow
        config={baseConfig}
        messages={[]}
        isOpen={true}
        onClose={() => {}}
        onSendMessage={() => {}}
        onQuickReply={() => {}}
        showPreChatForm={false}
        onPreChatSubmit={() => {}}
      />,
    );

    const navigation = container.querySelector('.helpin-bottom-nav') as HTMLElement;
    expect(navigation.style.getPropertyValue('--helpin-nav-active-color')).toBe('#6366f1');
    expect(navigation.style.getPropertyValue('--helpin-nav-active-foreground')).toBe('#ffffff');
    expect(container.querySelector('.helpin-bottom-nav-item--active')?.getAttribute('aria-current')).toBe('page');
  });

  it('hides the mounted window after its closing transition', () => {
    vi.useFakeTimers();

    const { container, rerender } = render(
      <ChatWindow
        config={baseConfig}
        messages={[]}
        isOpen={true}
        onClose={() => {}}
        onSendMessage={() => {}}
        onQuickReply={() => {}}
        showPreChatForm={false}
        onPreChatSubmit={() => {}}
      />,
    );

    rerender(
      <ChatWindow
        config={baseConfig}
        messages={[]}
        isOpen={false}
        onClose={() => {}}
        onSendMessage={() => {}}
        onQuickReply={() => {}}
        showPreChatForm={false}
        onPreChatSubmit={() => {}}
      />,
    );

    const windowEl = container.querySelector('.helpin-chat-window') as HTMLElement;
    expect(windowEl).toBeTruthy();
    expect(windowEl.className).toContain('helpin-chat-window--hidden');

    act(() => {
      vi.advanceTimersByTime(220);
    });
    expect(container.querySelector('.helpin-chat-window')).toBe(windowEl);
    expect(windowEl.style.display).toBe('none');
    expect(windowEl.getAttribute('aria-hidden')).toBe('true');
    expect(windowEl.hasAttribute('inert')).toBe(true);

    vi.useRealTimers();
  });

  it('uses a left-position modifier class', () => {
    const { container } = render(
      <ChatWindow
        config={{
          ...baseConfig,
          branding: {
            ...baseConfig.branding,
            widgetPosition: 'bottom-left',
          },
        }}
        messages={[]}
        isOpen={true}
        onClose={() => {}}
        onSendMessage={() => {}}
        onQuickReply={() => {}}
        showPreChatForm={false}
        onPreChatSubmit={() => {}}
      />,
    );

    const windowEl = container.querySelector('.helpin-chat-window') as HTMLElement;
    expect(windowEl.className).toContain('helpin-chat-window--left');
  });

  it('renders the dedicated conversation view without tab navigation', () => {
    const { container, getByText } = render(
      <ChatWindow
        config={baseConfig}
        messages={[]}
        isOpen={true}
        onClose={() => {}}
        onSendMessage={() => {}}
        onQuickReply={() => {}}
        showPreChatForm={false}
        onPreChatSubmit={() => {}}
        initialView="conversation"
      />,
    );

    expect(getByText('How can we help?')).toBeTruthy();
    expect(container.querySelector('.helpin-bottom-nav')).toBeFalsy();
    expect(container.querySelector('.helpin-conversation-back')).toBeTruthy();
  });

  it('calls onClose when the close button is clicked', () => {
    const handleClose = vi.fn();
    const { container } = render(
      <ChatWindow
        config={baseConfig}
        messages={[]}
        isOpen={true}
        onClose={handleClose}
        onSendMessage={() => {}}
        onQuickReply={() => {}}
        showPreChatForm={false}
        onPreChatSubmit={() => {}}
      />,
    );

    container
      .querySelector('.helpin-window-close')
      ?.dispatchEvent(new MouseEvent('click', { bubbles: true }));

    expect(handleClose).toHaveBeenCalled();
  });

  it('renders the Helpin logo mark with the powered-by text', () => {
    const { container, getByText } = render(
      <ChatWindow
        config={baseConfig}
        messages={[]}
        isOpen={true}
        onClose={() => {}}
        onSendMessage={() => {}}
        onQuickReply={() => {}}
        showPreChatForm={false}
        onPreChatSubmit={() => {}}
      />,
    );

    expect(getByText('Powered by')).toBeTruthy();
    expect(getByText('Helpin')).toBeTruthy();
    const attribution = container.querySelector('a.helpin-powered-by.helpin-brand-attribution');
    expect(attribution).not.toBeNull();
    const attributionUrl = new URL(attribution?.getAttribute('href') ?? '');
    expect(attributionUrl.searchParams.get('utm_source')).toBe('acme-ws-123');
    expect(attributionUrl.searchParams.get('utm_medium')).toBe('referral');
    expect(attributionUrl.searchParams.get('utm_campaign')).toBe('powered_by_helpin');
    expect(attributionUrl.searchParams.get('utm_content')).toBe('chat_widget_footer');
    expect(attribution?.getAttribute('href')).not.toContain('amp;');
    expect(attribution?.children).toHaveLength(2);
    expect(attribution?.querySelector('.helpin-brand-attribution-brand')).not.toBeNull();
    const mark = attribution?.querySelector('.helpin-brand-attribution-icon');
    expect(mark).not.toBeNull();
    expect(mark?.tagName.toLowerCase()).toBe('svg');
    expect(mark?.getAttribute('fill')).toBe('currentColor');
    expect(mark?.getAttribute('aria-hidden')).toBe('true');
  });

  it('uses the inline header close button instead of a floating close button in help docs subviews', () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => new Response(JSON.stringify([]), { status: 200 })),
    );

    const handleClose = vi.fn();
    const { container, getByText } = render(
      <ChatWindow
        config={{
          ...baseConfig,
          helpSpaces: [
            { id: 'space-1', name: 'Product Docs', slug: 'product-docs' },
            { id: 'space-2', name: 'Developer Docs', slug: 'developer-docs' },
          ],
        }}
        messages={[]}
        isOpen={true}
        initialView="help"
        host="https://client.helpin.ai"
        widgetKey="wk_123"
        onClose={handleClose}
        onSendMessage={() => {}}
        onQuickReply={() => {}}
        showPreChatForm={false}
        onPreChatSubmit={() => {}}
      />,
    );

    fireEvent.click(getByText('Product Docs'));

    expect(container.querySelector('.helpin-window-close')).toBeNull();
    const inlineClose = container.querySelector('.helpin-help-header .helpin-window-close-inline');
    expect(inlineClose).toBeTruthy();

    fireEvent.click(inlineClose as Element);

    expect(handleClose).toHaveBeenCalled();
  });

  it('uses AI-first copy on the home view without leading with human availability', () => {
    const { getByText } = render(
      <ChatWindow
        config={{
          ...baseConfig,
          features: {
            ...baseConfig.features,
            aiEnabled: true,
            aiFirst: true,
          },
        }}
        messages={[]}
        isOpen={true}
        onClose={() => {}}
        onSendMessage={() => {}}
        onQuickReply={() => {}}
        showPreChatForm={false}
        onPreChatSubmit={() => {}}
      />,
    );

    expect(getByText('Ask a question')).toBeTruthy();
    expect(getByText('Get an instant answer from our AI assistant')).toBeTruthy();
  });

  it('keeps showing the support roster on the home view when one teammate is assigned', () => {
    const { container } = render(
      <ChatWindow
        config={{
          ...baseConfig,
          availableTeammates: [
            { userId: 'user-1', name: 'CS Azhar', avatarUrl: 'https://example.com/avatar.png', status: 'online' as const },
            { userId: 'user-2', name: 'Nora Support', avatarUrl: 'https://example.com/nora.png', status: 'away' as const },
          ],
        }}
        messages={[]}
        activeTeammate={{ userId: 'user-1', name: 'CS Azhar', avatarUrl: 'https://example.com/avatar.png', status: 'online' }}
        isOpen={true}
        onClose={() => {}}
        onSendMessage={() => {}}
        onQuickReply={() => {}}
        showPreChatForm={false}
        onPreChatSubmit={() => {}}
      />,
    );

    const avatars = container.querySelectorAll<HTMLElement>('.helpin-home-header-presence');
    expect(avatars).toHaveLength(2);
    expect(Number(avatars[0].style.zIndex)).toBeGreaterThan(Number(avatars[1].style.zIndex));
    expect(container.querySelector('.helpin-presence-dot--online')).toBeTruthy();
    expect(container.querySelector('.helpin-presence-dot--away')).toBeTruthy();
  });

  it('starts a fresh conversation from the home CTA', () => {
    const handleStartNewConversation = vi.fn();
    const { getByText } = render(
      <ChatWindow
        config={baseConfig}
        messages={[]}
        isOpen={true}
        onClose={() => {}}
        onSendMessage={() => {}}
        onQuickReply={() => {}}
        showPreChatForm={false}
        onPreChatSubmit={() => {}}
        onStartNewConversation={handleStartNewConversation}
      />,
    );

    fireEvent.click(getByText('Send us a message'));

    expect(handleStartNewConversation).toHaveBeenCalledTimes(1);
  });

  it('does not show Contact us in the Help tab', () => {
    const { getByText, queryByText } = render(
      <ChatWindow
        config={baseConfig}
        messages={[]}
        isOpen={true}
        onClose={() => {}}
        onSendMessage={() => {}}
        onQuickReply={() => {}}
        showPreChatForm={false}
        onPreChatSubmit={() => {}}
      />,
    );

    fireEvent.click(getByText('Help center'));

    expect(queryByText('Contact us')).toBeNull();
  });

  it('does not reopen a programmatically opened article after navigating to Messages', () => {
    const openArticleRequest = { key: 1, articleSlug: 'getting-started' };
    const widgetProps = {
      config: baseConfig,
      messages: [],
      isOpen: true,
      onClose: () => {},
      onSendMessage: () => {},
      onQuickReply: () => {},
      showPreChatForm: false,
      onPreChatSubmit: () => {},
      host: 'https://example.com',
      widgetKey: 'widget-key',
      openArticleRequest,
    };
    const { container, getByText, rerender } = render(
      <ChatWindow {...widgetProps} onViewChange={vi.fn()} />,
    );

    expect(container.querySelector('.helpin-article-view')).toBeTruthy();
    fireEvent.click(getByText('Messages'));
    expect(container.querySelector('.helpin-messages-view')).toBeTruthy();

    rerender(<ChatWindow {...widgetProps} onViewChange={vi.fn()} />);

    expect(container.querySelector('.helpin-messages-view')).toBeTruthy();
    expect(container.querySelector('.helpin-article-view')).toBeNull();
  });

  it('does not reopen a programmatically opened article after navigating back', () => {
    const openArticleRequest = { key: 1, articleSlug: 'getting-started' };
    const widgetProps = {
      config: baseConfig,
      messages: [],
      isOpen: true,
      onClose: () => {},
      onSendMessage: () => {},
      onQuickReply: () => {},
      showPreChatForm: false,
      onPreChatSubmit: () => {},
      host: 'https://example.com',
      widgetKey: 'widget-key',
      openArticleRequest,
    };
    const { container, getByLabelText, rerender } = render(
      <ChatWindow {...widgetProps} onViewChange={vi.fn()} />,
    );

    fireEvent.click(getByLabelText('Back'));
    expect(container.querySelector('.helpin-help-view')).toBeTruthy();

    rerender(<ChatWindow {...widgetProps} onViewChange={vi.fn()} />);

    expect(container.querySelector('.helpin-help-view')).toBeTruthy();
    expect(container.querySelector('.helpin-article-view')).toBeNull();
  });

  it('starts a fresh conversation from empty Messages view', () => {
    const handleStartNewConversation = vi.fn();
    const { getByText } = render(
      <ChatWindow
        config={baseConfig}
        messages={[]}
        isOpen={true}
        onClose={() => {}}
        onSendMessage={() => {}}
        onQuickReply={() => {}}
        showPreChatForm={false}
        onPreChatSubmit={() => {}}
        onStartNewConversation={handleStartNewConversation}
        initialView="messages"
      />,
    );

    fireEvent.click(getByText('Ask a question'));

    expect(handleStartNewConversation).toHaveBeenCalledTimes(1);
  });

  it('does not show talk to human on the first customer message', () => {
    const { queryByText } = render(
      <ChatWindow
        config={{
          ...baseConfig,
          features: {
            ...baseConfig.features,
            showTalkToHuman: true,
          },
        }}
        messages={[sampleMessage]}
        isOpen={true}
        onClose={() => {}}
        onSendMessage={() => {}}
        onQuickReply={() => {}}
        showPreChatForm={false}
        onPreChatSubmit={() => {}}
        onEscalateToHuman={() => {}}
        initialView="conversation"
      />,
    );

    expect(queryByText('Talk to a person')).toBeNull();
  });

  it('shows talk to human when enabled after an AI reply and the conversation is idle', () => {
    const { getByText } = render(
      <ChatWindow
        config={{
          ...baseConfig,
          features: {
            ...baseConfig.features,
            showTalkToHuman: true,
          },
        }}
        messages={[
          sampleMessage,
          {
            id: 'msg-2',
            conversationId: 'conv-1',
            role: 'ai' as const,
            content: 'I found the setup steps.',
            senderName: 'Helpin AI',
            isInternal: false,
            createdAt: new Date().toISOString(),
          },
        ]}
        isOpen={true}
        onClose={() => {}}
        onSendMessage={() => {}}
        onQuickReply={() => {}}
        showPreChatForm={false}
        onPreChatSubmit={() => {}}
        onEscalateToHuman={() => {}}
        initialView="conversation"
      />,
    );

    expect(getByText('Talk to a person')).toBeTruthy();
  });

  it('reveals human handoff status only after the visitor asks for a person', () => {
    const { getByText, queryByText } = render(
      <ChatWindow
        config={{
          ...baseConfig,
          features: {
            ...baseConfig.features,
            aiEnabled: true,
            aiFirst: true,
            showTalkToHuman: true,
            escalationMessage: "I'm handing this over to a human teammate now.",
          },
        }}
        messages={[
          sampleMessage,
          {
            id: 'msg-2',
            conversationId: 'conv-1',
            role: 'ai' as const,
            content: 'I can help with that.',
            senderName: 'Helpin AI',
            isInternal: false,
            createdAt: new Date().toISOString(),
          },
        ]}
        isOpen={true}
        onClose={() => {}}
        onSendMessage={() => {}}
        onQuickReply={() => {}}
        showPreChatForm={false}
        onPreChatSubmit={() => {}}
        onEscalateToHuman={() => {}}
        initialView="conversation"
      />,
    );

    expect(queryByText('We typically reply in a few minutes')).toBeNull();

    fireEvent.click(getByText('Talk to a person'));

    expect(queryByText('Waiting for a teammate')).toBeNull();
    expect(getByText('We typically reply in a few minutes')).toBeTruthy();
    expect(queryByText('Talk to a person')).toBeNull();
  });

  it('collects required contact details before a requested handoff', async () => {
    const onPreChatSubmit = vi.fn();
    const onEscalateToHuman = vi.fn();
    const { getByText, queryByPlaceholderText, getByPlaceholderText } = render(
      <ChatWindow
        config={{
          ...baseConfig,
          features: {
            ...baseConfig.features,
            aiEnabled: true,
            aiFirst: true,
            showTalkToHuman: true,
            preChatForm: true,
            forceIdentify: true,
            requirePhone: false,
          },
        }}
        messages={[
          sampleMessage,
          {
            id: 'msg-2',
            conversationId: 'conv-1',
            role: 'ai' as const,
            content: 'I can help with that.',
            senderName: 'Helpin AI',
            isInternal: false,
            createdAt: new Date().toISOString(),
          },
        ]}
        isOpen={true}
        onClose={() => {}}
        onSendMessage={() => {}}
        onQuickReply={() => {}}
        showPreChatForm={true}
        onPreChatSubmit={onPreChatSubmit}
        onEscalateToHuman={onEscalateToHuman}
        initialView="conversation"
      />,
    );

    expect(queryByPlaceholderText('you@example.com')).toBeNull();
    expect(onEscalateToHuman).not.toHaveBeenCalled();

    fireEvent.click(getByText('Talk to a person'));

    const emailInput = getByPlaceholderText('you@example.com');
    expect(emailInput).toBeTruthy();
    expect(onEscalateToHuman).not.toHaveBeenCalled();

    fireEvent.input(emailInput, { target: { value: 'visitor@example.com' } });
    fireEvent.submit(emailInput.closest('form') as HTMLFormElement);

    expect(onPreChatSubmit).toHaveBeenCalledWith({
      phone: '',
      email: 'visitor@example.com',
    });
    await waitFor(() => expect(onEscalateToHuman).toHaveBeenCalledTimes(1));
  });

  it('shows waiting for teammate after an escalated system handoff message', () => {
    const { getByText, container } = render(
      <ChatWindow
        config={{
          ...baseConfig,
          availableTeammates: [
            { userId: 'user-1', name: 'CS Azhar', status: 'online' as const },
            { userId: 'user-2', name: 'Nora Support', status: 'away' as const },
          ],
        }}
        messages={[
          sampleMessage,
          {
            id: 'msg-2',
            conversationId: 'conv-1',
            role: 'system' as const,
            content: 'Let me connect you with a team member who can help further.',
            isInternal: false,
            createdAt: new Date().toISOString(),
          },
        ]}
        activeConversation={{
          id: 'conv-1',
          subject: 'Need help',
          status: 'open',
          aiState: 'escalated',
          flowState: 'waiting_for_human',
        }}
        isOpen={true}
        onClose={() => {}}
        onSendMessage={() => {}}
        onQuickReply={() => {}}
        showPreChatForm={false}
        onPreChatSubmit={() => {}}
        transcriptEmail="visitor@example.com"
        initialView="conversation"
      />,
    );

    expect(getByText('Let me connect you with a team member who can help further.')).toBeTruthy();
    expect(getByText('Waiting for a teammate')).toBeTruthy();
    expect(container.textContent).not.toContain('Replies will also go to');
    expect(container.querySelectorAll('.helpin-waiting-teammate-avatar').length).toBe(2);
  });

  it('does not infer a current queue from a historical escalation event', () => {
    const { getByText, queryByText } = render(
      <ChatWindow
        config={{
          ...baseConfig,
          features: {
            ...baseConfig.features,
            showTalkToHuman: true,
            escalationMessage: 'A teammate will join shortly.',
          },
        }}
        messages={[
          sampleMessage,
          {
            id: 'msg-2',
            conversationId: 'conv-1',
            role: 'system' as const,
            content: 'A teammate will join shortly.',
            systemEventType: 'ai_escalated' as const,
            isInternal: false,
            createdAt: new Date().toISOString(),
          },
        ]}
        activeConversation={{
          id: 'conv-1',
          subject: 'Need help',
          status: 'open',
        }}
        isOpen={true}
        onClose={() => {}}
        onSendMessage={() => {}}
        onQuickReply={() => {}}
        showPreChatForm={false}
        onPreChatSubmit={() => {}}
        onEscalateToHuman={() => {}}
        initialView="conversation"
      />,
    );

    expect(queryByText('A teammate will join shortly.')).toBeNull();
    expect(queryByText('Waiting for a teammate')).toBeNull();
    expect(queryByText('Talk to a person')).toBeNull();
  });

  it('groups consecutive Helpin AI handoff and reply messages under one sender label', () => {
    const { container } = render(
      <ChatWindow
        config={{
          ...baseConfig,
          features: {
            ...baseConfig.features,
            aiEnabled: true,
            aiFirst: true,
          },
        }}
        messages={[
          sampleMessage,
          {
            id: 'msg-2',
            conversationId: 'conv-1',
            role: 'system' as const,
            content: 'Let me connect you with a team member who can help further.',
            senderName: 'Helpin AI',
            isInternal: false,
            createdAt: new Date().toISOString(),
          },
          {
            id: 'msg-3',
            conversationId: 'conv-1',
            role: 'ai' as const,
            content: 'A teammate will respond shortly.',
            isInternal: false,
            createdAt: new Date().toISOString(),
          },
        ]}
        isOpen={true}
        onClose={() => {}}
        onSendMessage={() => {}}
        onQuickReply={() => {}}
        showPreChatForm={false}
        onPreChatSubmit={() => {}}
        initialView="conversation"
      />,
    );

    const senderLabels = Array.from(container.querySelectorAll('.helpin-message-agent-name'))
      .map((node) => node.textContent)
      .filter((text) => text === 'Helpin AI');
    expect(senderLabels).toHaveLength(1);
  });

  it('keeps the assigned teammate private before a human reply is sent', () => {
    const { container } = render(
      <ChatWindow
        config={baseConfig}
        messages={[]}
        activeTeammate={{ userId: 'user-1', name: 'CS Azhar', status: 'away' }}
        isOpen={true}
        onClose={() => {}}
        onSendMessage={() => {}}
        onQuickReply={() => {}}
        showPreChatForm={false}
        onPreChatSubmit={() => {}}
        initialView="conversation"
      />,
    );

    expect(container.textContent).not.toContain('CS Azhar');
    expect(container.querySelector('.helpin-conversation-title')?.textContent).toBe('Acme');
    expect(container.querySelector('.helpin-presence-dot--away')).toBeNull();
  });

  it('hides talk to human while AI is thinking', () => {
    const { container, getByRole, queryByText } = render(
      <ChatWindow
        config={{
          ...baseConfig,
          features: {
            ...baseConfig.features,
            showTalkToHuman: true,
          },
        }}
        messages={[sampleMessage]}
        isOpen={true}
        onClose={() => {}}
        onSendMessage={() => {}}
        onQuickReply={() => {}}
        showPreChatForm={false}
        onPreChatSubmit={() => {}}
        onEscalateToHuman={() => {}}
        isAIThinking={true}
        initialView="conversation"
      />,
    );

    expect(queryByText('Talk to a person')).toBeNull();
    expect(getByRole('status').textContent).toContain('Looking into this…');
    expect(container.querySelector('.helpin-ai-thinking-icon svg')).toBeTruthy();
    expect(container.querySelector('.helpin-ai-thinking-mark')).toBeTruthy();
    expect(container.querySelectorAll('.helpin-ai-thinking-mark-arm')).toHaveLength(4);
    expect(container.querySelector('.helpin-ai-thinking-status')).toBeTruthy();
    expect(container.querySelectorAll('.helpin-ai-thinking-line')).toHaveLength(2);
    expect(queryByText('Thinking')).toBeNull();
  });

  it('hides talk to human while an agent is typing', () => {
    const { queryByText } = render(
      <ChatWindow
        config={{
          ...baseConfig,
          features: {
            ...baseConfig.features,
            showTalkToHuman: true,
          },
        }}
        messages={[sampleMessage]}
        isOpen={true}
        onClose={() => {}}
        onSendMessage={() => {}}
        onQuickReply={() => {}}
        showPreChatForm={false}
        onPreChatSubmit={() => {}}
        onEscalateToHuman={() => {}}
        isTyping={true}
        initialView="conversation"
      />,
    );

    expect(queryByText('Talk to a person')).toBeNull();
  });

  it('shows a reconnecting banner while the widget is temporarily disconnected', () => {
    const { getByText, queryByText } = render(
      <ChatWindow
        config={baseConfig}
        messages={[sampleMessage]}
        isOpen={true}
        onClose={() => {}}
        onSendMessage={() => {}}
        onQuickReply={() => {}}
        showPreChatForm={false}
        onPreChatSubmit={() => {}}
        initialView="conversation"
        connectionStatus="disconnected"
      />,
    );

    expect(getByText('Connection lost. Reconnecting…')).toBeTruthy();
    expect(queryByText('Reconnect')).toBeNull();
  });

  it('shows a reconnect prompt while keeping the composer available for queued messages', () => {
    const handleRetry = vi.fn();
    const { getByText, container } = render(
      <ChatWindow
        config={baseConfig}
        messages={[sampleMessage]}
        isOpen={true}
        onClose={() => {}}
        onSendMessage={() => {}}
        onQuickReply={() => {}}
        showPreChatForm={false}
        onPreChatSubmit={() => {}}
        initialView="conversation"
        connectionStatus="failed"
        onRetryConnection={handleRetry}
      />,
    );

    expect(getByText("We've been offline for a while. We'll keep trying in the background, or reconnect now.")).toBeTruthy();

    fireEvent.click(getByText('Reconnect'));
    expect(handleRetry).toHaveBeenCalledTimes(1);

    const textarea = container.querySelector('.helpin-compose-input') as HTMLTextAreaElement;
    expect(textarea.disabled).toBe(false);
    expect(textarea.placeholder).toBe('Write a message — we’ll send it when reconnected');
  });

  it('hides talk to human after a human teammate has already replied', () => {
    const { queryByText } = render(
      <ChatWindow
        config={{
          ...baseConfig,
          features: {
            ...baseConfig.features,
            showTalkToHuman: true,
          },
        }}
        messages={[
          sampleMessage,
          {
            id: 'msg-2',
            conversationId: 'conv-1',
            role: 'agent' as const,
            content: 'I can help with that.',
            senderName: 'CS Azhar',
            isInternal: false,
            createdAt: new Date().toISOString(),
          },
        ]}
        isOpen={true}
        onClose={() => {}}
        onSendMessage={() => {}}
        onQuickReply={() => {}}
        showPreChatForm={false}
        onPreChatSubmit={() => {}}
        onEscalateToHuman={() => {}}
        initialView="conversation"
      />,
    );

    expect(queryByText('Talk to a person')).toBeNull();
  });
});


describe('widget draft lifecycle', () => {
  let container: HTMLDivElement;
  let options: Parameters<typeof mountWidget>[1];

  function createWidget(upload?: UploadAttachment) {
    vi.useFakeTimers();
    container = document.createElement('div');
    document.body.append(container);
    options = {
      config: { ...baseConfig, features: { ...baseConfig.features, fileUploads: true } },
      messages: [], isOpen: false, initialView: 'conversation', connectionStatus: 'connected',
      onSendMessage: vi.fn(), onUploadAttachment: upload,
      onLauncherClick: () => { options.isOpen = !options.isOpen; mountWidget(container, options); },
      onClose: () => { options.isOpen = false; mountWidget(container, options); },
    };
    act(() => mountWidget(container, options));
    toggle();
  }

  function toggle() {
    fireEvent.click(container.querySelector('.helpin-launcher')!);
    act(() => vi.advanceTimersByTime(300));
  }

  async function attach() {
    await act(async () => {
      fireEvent.change(container.querySelector('input[type="file"]')!, {
        target: { files: [new File(['A screenshot'], 'screenshot.txt', { type: 'text/plain' })] },
      });
    });
  }

  afterEach(() => {
    if (container) { act(() => unmountWidget(container)); container.remove(); }
    vi.useRealTimers();
  });

  it('preserves an unfinished message when the launcher closes and reopens the widget', () => {
    createWidget();
    const input = container.querySelector('textarea')!;
    fireEvent.input(input, { target: { value: 'Please help with my account' } });
    toggle();
    toggle();
    expect(container.querySelector('textarea')?.value).toBe('Please help with my account');
    const windowEl = container.querySelector<HTMLElement>('.helpin-chat-window')!;
    expect(windowEl.style.display).not.toBe('none');
    expect(windowEl.hasAttribute('inert')).toBe(false);
    expect(windowEl.getAttribute('aria-hidden')).toBe('false');
  });

  it('preserves uploaded attachments and clears the draft after sending', async () => {
    createWidget(vi.fn().mockResolvedValue({ attachmentId: 'upload', url: '/file' }));
    await attach();
    fireEvent.input(container.querySelector('textarea')!, { target: { value: 'Here is the file' } });
    toggle();
    toggle();
    expect(container.textContent).toContain('screenshot.txt');
    expect(container.textContent).toContain('Ready to send');
    fireEvent.submit(container.querySelector('form.helpin-compose-bar')!);
    expect(options.onSendMessage).toHaveBeenCalledWith('Here is the file', ['upload']);
    toggle();
    toggle();
    expect(container.querySelector('textarea')?.value).toBe('');
    expect(container.textContent).not.toContain('screenshot.txt');
  });

  it('lets an in-flight upload finish while the widget is closed', async () => {
    let finish!: (value: { attachmentId: string; url: string }) => void;
    let signal: AbortSignal | undefined;
    createWidget((_file, _id, uploadOptions) => {
      signal = uploadOptions?.signal;
      return new Promise(resolve => { finish = resolve; });
    });
    await attach();
    toggle();
    expect(signal?.aborted).toBe(false);
    await act(async () => finish({ attachmentId: 'upload', url: '/file' }));
    toggle();
    expect(container.textContent).toContain('screenshot.txt');
    expect(container.textContent).toContain('Ready to send');
  });

  it('preserves failed attachments so they can be retried after reopening', async () => {
    const upload = vi.fn().mockRejectedValueOnce(new Error('Connection lost'))
      .mockResolvedValueOnce({ attachmentId: 'upload', url: '/file' });
    createWidget(upload);
    await attach();
    toggle();
    toggle();
    expect(container.textContent).toContain('Connection lost');
    const retry = Array.from(container.querySelectorAll('button')).find(button => button.textContent === 'Retry');
    expect(retry).toBeTruthy();
    await act(async () => { fireEvent.click(retry!); });
    expect(container.textContent).toContain('Ready to send');
    expect(upload).toHaveBeenCalledTimes(2);
  });

  it('pauses media when minimizing the chat', () => {
    createWidget();
    options.messages = [{
      id: 'video', conversationId: 'conversation', role: 'customer', content: '',
      isInternal: false, createdAt: '2026-10-01T10:00:00Z',
      attachments: [{ id: 'file', fileName: 'recording.mp4', fileType: 'video/mp4', fileSize: 100, url: 'https://example.com/recording.mp4' }],
    }];
    act(() => mountWidget(container, options));
    const video = container.querySelector('video')!;
    Object.defineProperty(video, 'paused', { value: false });
    const pause = vi.spyOn(video, 'pause').mockImplementation(() => {});
    toggle();
    expect(pause).toHaveBeenCalledOnce();
  });

  it('does not carry the draft into a different conversation opened while minimized', () => {
    createWidget();
    options.activeConversation = { id: 'first', subject: 'First conversation', status: 'open' };
    act(() => mountWidget(container, options));
    fireEvent.input(container.querySelector('textarea')!, { target: { value: 'For the first conversation' } });
    toggle();
    options.activeConversation = { id: 'second', subject: 'Second conversation', status: 'open' };
    act(() => mountWidget(container, options));
    toggle();
    expect(container.querySelector('textarea')?.value).toBe('');
  });

  it('keeps the next draft when a new conversation receives its server ID while minimized', async () => {
    createWidget(vi.fn().mockResolvedValue({ attachmentId: 'upload', url: '/file' }));
    await attach();
    fireEvent.input(container.querySelector('textarea')!, { target: { value: 'One more detail' } });
    toggle();
    options.activeConversation = { id: 'created', subject: 'New conversation', status: 'open' };
    act(() => mountWidget(container, options));
    toggle();
    expect(container.querySelector('textarea')?.value).toBe('One more detail');
    expect(container.textContent).toContain('screenshot.txt');
  });

  it('still cancels uploads and clears drafts when the widget is destroyed', async () => {
    let signal: AbortSignal | undefined;
    createWidget((_file, _id, uploadOptions) => {
      signal = uploadOptions?.signal;
      return new Promise(() => {});
    });
    await attach();
    fireEvent.input(container.querySelector('textarea')!, { target: { value: 'Private draft' } });
    toggle();
    act(() => unmountWidget(container));
    expect(signal?.aborted).toBe(true);
    options.isOpen = true;
    act(() => mountWidget(container, options));
    expect(container.querySelector('textarea')?.value).toBe('');
    expect(container.textContent).not.toContain('screenshot.txt');
  });
});
