import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, waitFor } from '@testing-library/preact';
import { ConversationView } from '../ConversationView';
import type { Conversation, Message, WidgetConfig } from '../../types';

const baseConfig: WidgetConfig = {
  workspaceId: 'ws_123',
  workspaceName: 'Acme',
  branding: {
    primaryColor: '#6366f1',
    welcomeMessage: 'How can we help?',
    widgetPosition: 'bottom-right',
    showBranding: true,
    colorScheme: 'light',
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

interface RenderOverrides {
  config?: WidgetConfig;
  conversation?: Partial<Conversation>;
  messages?: Message[];
  transcriptEmail?: string;
}

function renderConversationView(overrides: RenderOverrides = {}) {
  const { config = baseConfig, conversation: conversationOverrides, messages, transcriptEmail } = overrides;
  const conversation: Conversation | undefined = conversationOverrides
    ? ({ subject: 'Help request', ...conversationOverrides } as Conversation)
    : undefined;

  return render(
    <ConversationView
      config={config}
      conversation={conversation}
      messages={messages ?? []}
      onSendMessage={() => {}}
      onBack={() => {}}
      showHumanAvailability={true}
      transcriptEmail={transcriptEmail}
      onCaptureEmail={async () => {}}
      onRequestTranscript={async () => ({ success: true, message: 'Transcript sent' })}
    />,
  );
}

describe('ConversationView attribution', () => {
  it('identifies the workspace and composer placement with consistent UTMs', () => {
    const { container } = renderConversationView();
    const attribution = container.querySelector('a.helpin-compose-footer');
    const attributionUrl = new URL(attribution?.getAttribute('href') ?? '');

    expect(attributionUrl.searchParams.get('utm_source')).toBe('acme-ws-123');
    expect(attributionUrl.searchParams.get('utm_medium')).toBe('referral');
    expect(attributionUrl.searchParams.get('utm_campaign')).toBe('powered_by_helpin');
    expect(attributionUrl.searchParams.get('utm_content')).toBe('chat_widget_composer');
    expect(attribution?.getAttribute('href')).not.toContain('amp;');
  });
});

describe('ConversationView branding', () => {
  it('shows the workspace logo without a brand color fill', () => {
    const config: WidgetConfig = {
      ...baseConfig,
      branding: {
        ...baseConfig.branding,
        logoUrl: 'https://cdn.example.com/logo.svg',
        primaryColor: '#0068e5',
      },
    };

    const { container } = renderConversationView({ config });
    const surface = container.querySelector('.helpin-conversation-logo--brand');
    const logo = surface?.querySelector('.helpin-conversation-brand-logo');
    const messageAvatar = container.querySelector('.helpin-message-avatar--brand');
    const messageLogo = messageAvatar?.querySelector('.helpin-message-brand-logo');

    expect(surface).toBeTruthy();
    expect((surface as HTMLElement | null)?.style.backgroundColor).toBe('');
    expect(logo?.getAttribute('alt')).toBe('Acme');
    expect((messageAvatar as HTMLElement | null)?.style.backgroundColor).toBe('');
    expect(messageLogo?.getAttribute('alt')).toBe('Acme');
  });
});

describe('ConversationView welcome message', () => {
  const teamGreeting = 'Hi there! How can we help you today?';
  const aiGreeting = 'Hi! I’m your AI assistant. I can help with most questions, and you can ask to speak with our team anytime.';

  function greetingConfig(welcomeMessage: string, aiFirst = true): WidgetConfig {
    return {
      ...baseConfig,
      branding: { ...baseConfig.branding, welcomeMessage },
      features: { ...baseConfig.features, aiEnabled: true, aiFirst },
    };
  }

  it.each([teamGreeting, '', '   '])('uses the AI default for an original or empty greeting (%j)', (savedGreeting) => {
    const { getByText } = renderConversationView({ config: greetingConfig(savedGreeting) });
    expect(getByText(aiGreeting)).toBeTruthy();
  });

  it('keeps the team greeting when AI only writes internal notes', () => {
    const { getByText, queryByText } = renderConversationView({ config: greetingConfig('', false) });
    expect(getByText(teamGreeting)).toBeTruthy();
    expect(queryByText(aiGreeting)).toBeNull();
  });

  it('keeps custom wording when switching between AI and team replies', () => {
    const custom = 'Welcome to Acme. What would you like to know?';
    const { getByText, rerender } = renderConversationView({ config: greetingConfig(custom) });
    expect(getByText(custom)).toBeTruthy();
    rerender(<ConversationView config={greetingConfig(custom, false)} messages={[]} onSendMessage={() => {}} onBack={() => {}} />);
    expect(getByText(custom)).toBeTruthy();
  });

  it('keeps AI available outside team hours even when the handoff button is hidden', () => {
    const config = greetingConfig(teamGreeting);
    config.availability = { isOnline: false, statusText: 'Offline now', replyTimeText: 'Back tomorrow' };
    const { getByText } = renderConversationView({ config });
    expect(getByText(aiGreeting)).toBeTruthy();
  });

  it('does not insert the new default into an existing reply history', () => {
    const { queryByText, getByText } = renderConversationView({
      config: greetingConfig(teamGreeting),
      messages: [{ id: 'reply', conversationId: 'conversation', role: 'ai', content: 'Here are the instructions.', isInternal: false, createdAt: new Date().toISOString() }],
    });
    expect(queryByText(aiGreeting)).toBeNull();
    expect(getByText('Here are the instructions.')).toBeTruthy();
  });
});

const handoffConfig: WidgetConfig = {
  ...baseConfig, features: { ...baseConfig.features, emailCaptureTiming: 'before_handoff' },
};

describe('ConversationView escalation email capture', () => {
  it('shows email-capture card for anonymous visitor when busy', () => {
    const { getByText, getByPlaceholderText } = renderConversationView({
      config: handoffConfig,
      conversation: { id: 'c1', status: 'open', aiState: 'escalated', handoffState: 'busy' },
      transcriptEmail: undefined,
    });
    expect(getByText('We’ll reply by email if you leave.')).toBeTruthy();
    expect(getByPlaceholderText(/you@/i)).toBeTruthy();
  });

  it('keeps the email form under the handoff reply when the visitor adds a message', () => {
    const reply: Message = { id: 'handoff', conversationId: 'c1', role: 'ai', content: 'I’ve passed this to the team.', isInternal: false, createdAt: '2026-07-02T10:00:00Z' };
    const followUp: Message = { ...reply, id: 'question', role: 'customer', content: 'Can I add a detail?', createdAt: '2026-07-02T10:01:00Z' };
    const { getByRole, getByText } = renderConversationView({
      config: handoffConfig,
      conversation: { id: 'c1', status: 'open', handoffState: 'busy' },
      messages: [reply, followUp],
    });
    const list = getByRole('list', { name: 'Messages' });
    const field = getByRole('textbox', { name: 'We’ll reply by email if you leave.' });
    expect(list.contains(field)).toBe(true);
    expect(getByText(reply.content).compareDocumentPosition(field) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(field.compareDocumentPosition(getByText(followUp.content)) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });

  it('hides email-capture card when visitor email is known', () => {
    const { queryByText } = renderConversationView({
      config: handoffConfig,
      conversation: { id: 'c1', status: 'open', aiState: 'escalated', handoffState: 'after_hours' },
      transcriptEmail: 'known@example.com',
    });
    expect(queryByText('We’ll reply by email if you leave.')).toBeNull();
  });

  it('asks at a live handoff too', () => {
    const { queryByText } = renderConversationView({
      config: handoffConfig,
      conversation: { id: 'c1', status: 'open', aiState: 'escalated', handoffState: 'live' },
      transcriptEmail: undefined,
    });
    expect(queryByText('We’ll reply by email if you leave.')).toBeTruthy();
  });

  it('respects a completed contact choice during a busy handoff', () => {
    const conversation: Conversation = {
      id: 'c1',
      subject: 'Help request',
      status: 'open',
      aiState: 'escalated',
      handoffState: 'busy',
    };
    const { queryByText } = render(
      <ConversationView
        config={handoffConfig}
        conversation={conversation}
        messages={[]}
        onSendMessage={() => {}}
        onBack={() => {}}
        showHumanAvailability={true}
        contactCaptureCompleted={true}
        onRequestTranscript={async () => ({ success: true, message: 'Transcript sent' })}
      />,
    );

    expect(queryByText('We’ll reply by email if you leave.')).toBeNull();
  });
});

describe('ConversationView teammate_joined system line', () => {
  it('renders teammate_joined as a system line', () => {
    const { getByText } = renderConversationView({
      conversation: { id: 'c1', status: 'open' },
      messages: [
        {
          id: 'm1',
          conversationId: 'c1',
          role: 'system',
          systemEventType: 'teammate_joined',
          content: 'Sara joined the conversation',
          isInternal: false,
          createdAt: new Date().toISOString(),
        },
      ],
    });
    expect(getByText(/joined the conversation/i)).toBeTruthy();
  });
});

describe('ConversationView AI progress', () => {
  it('keeps the shimmer while announcing the current safe progress stage', () => {
    const { container, getByRole } = render(
      <ConversationView
        config={baseConfig}
        messages={[]}
        onSendMessage={() => {}}
        onBack={() => {}}
        isAIThinking={true}
        aiProgressLabel="Checking the details…"
      />,
    );

    expect(getByRole('status').textContent).toContain('Checking the details…');
    expect(container.querySelector('.helpin-ai-thinking-shimmer')).toBeTruthy();
    expect(container.querySelectorAll('.helpin-ai-thinking-line')).toHaveLength(2);
  });
});

describe('ConversationView CSAT', () => {
  const exchange: Message[] = [
    {
      id: 'customer-1', conversationId: 'c1', role: 'customer', content: 'Can you help?',
      isInternal: false, createdAt: new Date().toISOString(),
    },
    {
      id: 'ai-1', conversationId: 'c1', role: 'ai', content: 'Yes, this is now resolved.',
      isInternal: false, createdAt: new Date().toISOString(),
    },
  ];
  const csatConfig: WidgetConfig = {
    ...baseConfig,
    features: { ...baseConfig.features, csatRating: true },
  };

  it('shows CSAT after a qualifying conversation is resolved', () => {
    const onCsatSubmit = vi.fn();
    const rendered = render(
      <ConversationView
        config={csatConfig}
        conversation={{ id: 'c1', subject: 'Help', status: 'resolved' }}
        messages={exchange}
        onSendMessage={() => {}}
        onBack={() => {}}
        onCsatSubmit={onCsatSubmit}
      />,
    );

    expect(rendered.getByText('How was your support experience?')).toBeTruthy();
    fireEvent.click(rendered.getByRole('radio', { name: 'Very satisfied' }));
    fireEvent.click(rendered.getByRole('button', { name: 'Send feedback' }));
    expect(onCsatSubmit).toHaveBeenCalledWith(5, '');
  });

  it('does not show CSAT for open, one-sided, disabled, or previously rated conversations', () => {
    const common = {
      onSendMessage: () => {},
      onBack: () => {},
      onCsatSubmit: () => {},
    };
    const open = render(<ConversationView {...common} config={csatConfig} conversation={{ id: 'c1', subject: 'Help', status: 'open' }} messages={exchange} />);
    const oneSided = render(<ConversationView {...common} config={csatConfig} conversation={{ id: 'c1', subject: 'Help', status: 'resolved' }} messages={[exchange[0]]} />);
    const disabled = render(<ConversationView {...common} config={baseConfig} conversation={{ id: 'c1', subject: 'Help', status: 'resolved' }} messages={exchange} />);
    const submitted = render(<ConversationView {...common} config={csatConfig} conversation={{ id: 'c1', subject: 'Help', status: 'resolved' }} messages={exchange} csatSubmitted />);

    expect(open.queryByText('How was your support experience?')).toBeNull();
    expect(oneSided.queryByText('How was your support experience?')).toBeNull();
    expect(disabled.queryByText('How was your support experience?')).toBeNull();
    expect(submitted.queryByText('How was your support experience?')).toBeNull();
  });
});


describe('current human handoff status', () => {
  const customer: Message = { id: 'customer', conversationId: 'c', isInternal: false, role: 'customer', content: 'Help', createdAt: '2026-09-13T12:00:00Z' };
  const human: Message = { id: 'human', conversationId: 'c', isInternal: false, role: 'agent', content: 'Hello', createdAt: '2026-09-13T12:01:00Z' };
  const props = { config: baseConfig, onSendMessage: () => {}, onBack: () => {} };
  it.each(['waiting_for_human', 'queued_for_human', 'assigned_to_human'])('uses neutral wording for %s', flowState => {
    const view = render(<ConversationView {...props} conversation={{ id: 'c', subject: '', status: 'open', flowState }} messages={[customer]} activeTeammate={{ userId: 'u', name: 'Sarah' }} />);
    expect(view.getByText('Waiting for a teammate')).toBeTruthy();
    expect(view.queryByText(/is joining|support queue|shortly/)).toBeNull();
  });
  it.each(['resolved', 'closed', 'spam'])('hides stale handoff state when %s', status => {
    const view = render(<ConversationView {...props} conversation={{ id: 'c', subject: '', status, aiState: 'escalated', flowState: 'after_hours_queue' }} messages={[customer]} showHumanAvailability />);
    expect(view.queryByText(/Waiting for a teammate|currently offline|support queue/)).toBeNull();
  });
  it('shows offline only for a current human handoff and gives it priority over old delay notices', () => {
    const messages: Message[] = [customer, { ...customer, id: 'delay', role: 'ai', delayedTeamReply: true }];
    const view = render(<ConversationView {...props} conversation={{ id: 'c', subject: '', status: 'open', flowState: 'after_hours_queue' }} messages={messages} />);
    expect(view.getByText('Our team is currently offline')).toBeTruthy();
    view.rerender(<ConversationView {...props} conversation={{ id: 'c', subject: '', status: 'open', flowState: 'ai_responding', handoffState: 'after_hours', aiState: 'escalated' }} messages={messages} />);
    expect(view.queryByText('Our team is currently offline')).toBeNull();
  });
  it('clears on a human reply and shows again for a later handoff', () => {
    const conversation = { id: 'c', subject: '', status: 'open', flowState: 'assigned_to_human', handoffStartedAt: '2026-09-13T12:02:00Z' };
    const view = render(<ConversationView {...props} conversation={conversation} messages={[customer, human]} />);
    expect(view.getByText('Waiting for a teammate')).toBeTruthy();
    view.rerender(<ConversationView {...props} conversation={conversation} messages={[customer, human, { ...human, id: 'new-human', createdAt: '2026-09-13T12:03:00Z' }]} />);
    expect(view.queryByText('Waiting for a teammate')).toBeNull();
  });
});

describe('delayed team reply contact capture', () => {
  const delayed: Message = { id: 'delay', conversationId: 'c1', role: 'ai', content: 'Leave your email for a reply.', delayedTeamReply: true, captureEmail: true, isInternal: false, createdAt: new Date().toISOString() };
  it('respects a completed choice even when a delayed notice requests email', () => {
    const { container } = render(<ConversationView config={handoffConfig} conversation={{ id: 'c1', subject: '', status: 'open', handoffState: 'busy' }} messages={[delayed]} contactCaptureCompleted onCaptureEmail={async () => {}} onSendMessage={() => {}} onBack={() => {}} />);
    expect(container.querySelectorAll('input[type="email"]')).toHaveLength(0);
    expect(container.textContent).not.toContain(delayed.content);
  });
  it('preserves the email during a delay and saves the configured optional phone', async () => {
    const save = vi.fn().mockResolvedValue(undefined);
    const props = {
      config: { ...handoffConfig, features: { ...handoffConfig.features, requirePhone: true } },
      conversation: { id: 'c1', subject: '', status: 'open', handoffState: 'busy' as const },
      onCaptureEmail: save,
      onSendMessage() {},
      onBack() {},
    };
    const handoff: Message = { ...delayed, id: 'handoff', content: 'I’ve passed this to the team.', delayedTeamReply: false, createdAt: '2026-01-01T10:00:00Z' };
    const view = render(<ConversationView {...props} messages={[handoff]} />);
    const textbox = () => view.getByRole('textbox', { name: 'We’ll reply by email if you leave.' }) as HTMLInputElement;
    expect(document.activeElement).not.toBe(textbox());
    fireEvent.input(textbox(), { target: { value: 'visitor@example.com' } });
    view.rerender(<ConversationView {...props} messages={[handoff, delayed]} />);
    expect(textbox().value).toBe('visitor@example.com');
    fireEvent.click(view.getByRole('button', { name: 'Continue' }));
    const phone = await view.findByRole('textbox', { name: 'Your phone number' });
    expect(save).toHaveBeenCalledWith('visitor@example.com');
    view.rerender(<ConversationView {...props} transcriptEmail="visitor@example.com" contactCaptureCompleted messages={[handoff, delayed]} />);
    fireEvent.input(phone, { target: { value: '+1 202 555 0142' } });
    save.mockRejectedValueOnce(new Error('offline'));
    const submitPhone = view.getByRole('button', { name: 'Save phone number' });
    fireEvent.click(submitPhone);
    expect(await view.findByRole('alert')).toBe(submitPhone.nextElementSibling);
    expect((phone as HTMLInputElement).value).toBe('+1 202 555 0142');
    fireEvent.click(submitPhone);
    await waitFor(() => expect(save).toHaveBeenCalledWith('visitor@example.com', '+1 202 555 0142'));
    await waitFor(() => expect(view.container.querySelector('input[type="tel"]')).toBeNull());
  });
  it('replaces joining and reply-time promises with a neutral waiting status after the delay', () => {
    const { getByText, queryByText, rerender } = render(<ConversationView config={handoffConfig} conversation={{ id: 'c1', subject: '', status: 'open', flowState: 'assigned_to_human' }} messages={[{ ...delayed, captureEmail: false }]} transcriptEmail="known@example.com" onSendMessage={() => {}} onBack={() => {}} />);
    expect(getByText('Waiting for a teammate')).toBeTruthy();
    expect(queryByText(/is joining|shortly|typically reply/)).toBeNull();
    const human: Message = { ...delayed, id: 'human', role: 'agent', delayedTeamReply: false, captureEmail: false };
    rerender(<ConversationView config={handoffConfig} conversation={{ id: 'c1', subject: '', status: 'open', flowState: 'assigned_to_human' }} messages={[delayed, human]} onSendMessage={() => {}} onBack={() => {}} />);
    expect(queryByText('Waiting for a teammate')).toBeNull();
  });
  it('keeps the original card and draft when the teammate replies', () => {
    const human: Message = { ...delayed, id: 'human', role: 'agent', delayedTeamReply: false, captureEmail: false };
    const props = { config: handoffConfig, conversation: { id: 'c1', subject: '', status: 'open', handoffState: 'live' as const }, onCaptureEmail: async () => {}, onSendMessage: () => {}, onBack: () => {} };
    const { getByRole, queryByRole, rerender } = render(<ConversationView {...props} messages={[delayed]} />);
    const field = getByRole('textbox', { name: 'We’ll reply by email if you leave.' });
    fireEvent.input(field, {target:{value:'draft@example.com'}});
    expect(getByRole('textbox', { name: 'We’ll reply by email if you leave.' })).toBeTruthy();
    rerender(<ConversationView {...props} messages={[delayed, human]} />);
    expect(getByRole('textbox', { name: 'We’ll reply by email if you leave.' })).toBe(field);
    expect((field as HTMLInputElement).value).toBe('draft@example.com');
    rerender(<ConversationView {...props} messages={[delayed]} transcriptEmail="known@example.com" />);
    expect(queryByRole('textbox', { name: 'We’ll reply by email if you leave.' })).toBeNull();
  });
  it('waits for saved identity and never sends a transcript or escalates again', async () => {
    let confirm!: () => void;
    const save = vi.fn(() => new Promise<void>((resolve) => { confirm = resolve; }));
    const transcript = vi.fn();
    const escalate = vi.fn();
    const { getByRole, queryByText } = render(<ConversationView config={handoffConfig} conversation={{ id: 'c1', subject: '', status: 'open', handoffState: 'live' }} messages={[delayed]} onCaptureEmail={save} onRequestTranscript={transcript} onEscalateToHuman={escalate} onSendMessage={() => {}} onBack={() => {}} />);
    fireEvent.input(getByRole('textbox', { name: 'We’ll reply by email if you leave.' }), { target: { value: 'visitor@example.com' } });
    fireEvent.submit(getByRole('button', { name: 'Notify me' }).closest('form')!);
    expect(save).toHaveBeenCalledWith('visitor@example.com');
    expect(queryByText(/You’ll get replies by email/)).toBeNull();
    confirm();
    await waitFor(() => expect(queryByText(/You’ll get replies by email/)).not.toBeNull());
    expect(transcript).not.toHaveBeenCalled();
    expect(escalate).not.toHaveBeenCalled();
  });
  it('retains the form and shows an error if identity save fails', async () => {
    const { getByRole } = render(<ConversationView config={handoffConfig} conversation={{ id: 'c1', subject: '', status: 'open', handoffState: 'live' }} messages={[delayed]} onCaptureEmail={async () => { throw new Error('failed'); }} onSendMessage={() => {}} onBack={() => {}} />);
    fireEvent.input(getByRole('textbox', { name: 'We’ll reply by email if you leave.' }), { target: { value: 'visitor@example.com' } });
    fireEvent.submit(getByRole('button', { name: 'Notify me' }).closest('form')!);
    await waitFor(() => expect(getByRole('alert').textContent).toContain('Try again'));
    expect(getByRole('textbox', { name: 'We’ll reply by email if you leave.' })).toBeTruthy();
  });
});

describe('email collection after AI reply', () => {
  const reply: Message = { id: 'answer', conversationId: 'conv', role: 'ai', content: 'Here is your answer.', isInternal: false, createdAt: new Date().toISOString() };
  function emailConfig(required = false): WidgetConfig {
    return { ...baseConfig, features: { ...baseConfig.features, emailCaptureTiming: 'after_ai_reply', preChatForm: true, forceIdentify: required } };
  }
  it('keeps optional capture inline and respects dismissal through handoff and reload', () => {
    const config = emailConfig();
    const conversation = {id: 'dismissal', subject: '', status: 'open'};
    const view = renderConversationView({ config, conversation, messages: [reply] });
    expect(view.getByPlaceholderText('Ask a question...')).toBeTruthy();
    fireEvent.click(view.getByRole('button', { name: 'Dismiss email request' }));
    view.unmount();
    const reopened = renderConversationView({config, conversation: {...conversation, handoffState:'busy'}, messages:[reply]});
    expect(reopened.queryByPlaceholderText('you@example.com')).toBeNull();
    expect(reopened.getByPlaceholderText('Ask a question...')).toBeTruthy();
  });

  it('keeps chat open without asking for email after a fixed decline', () => {
    for (const required of [true, false]) {
      const view = renderConversationView({
        config: emailConfig(required),
        conversation: { id: 'declined', status: 'open' },
        messages: [{ ...reply, content: 'I can’t help with that request.', aiReplyKind: 'decline' }],
      });
      expect(view.getByText('I can’t help with that request.')).toBeTruthy();
      expect(view.queryByPlaceholderText('you@example.com')).toBeNull();
      expect(view.getByPlaceholderText('Ask a question...')).toBeTruthy();
      view.unmount();
    }
  });

  it('waits for a completed AI reply and ignores a delayed system notice', () => {
    const config = emailConfig();
    for (const message of [{ ...reply, isStreaming: true }, { ...reply, delayedTeamReply: true, captureEmail: true }]) {
      const view = renderConversationView({config, conversation:{id:'timing', status:'open', handoffState:'busy'}, messages:[message]});
      expect(view.queryByPlaceholderText('you@example.com')).toBeNull();
      view.unmount();
    }
  });
  it('does not allow required capture to be dismissed', () => {
    const view = renderConversationView({ config: emailConfig(true), messages: [reply] });
    expect(view.getByPlaceholderText('you@example.com')).toBeTruthy();
    expect(view.queryByRole('button', { name: 'Dismiss email request' })).toBeNull();
    expect(view.queryByPlaceholderText('Ask a question...')).toBeNull();
  });
  it('does not prompt before a real AI reply or when email is known', () => {
    const view = renderConversationView({ config: emailConfig(true), messages: [] });
    expect(view.queryByPlaceholderText('you@example.com')).toBeNull();
    view.unmount();
    const known = renderConversationView({ config: emailConfig(true), messages: [reply], transcriptEmail: 'visitor@example.com' });
    expect(known.queryByPlaceholderText('you@example.com')).toBeNull();
  });
});


describe('required email after automatic handoff', () => {
  const config: WidgetConfig = { ...baseConfig, features: { ...baseConfig.features, emailCaptureTiming: 'before_handoff', preChatForm: true, forceIdentify: true } };
  const conversation: Conversation = { id: 'handoff', subject: 'Question', status: 'open', flowState: 'after_hours_queue', aiState: 'escalated', handoffState: 'after_hours' };

  it.each(['live', 'busy', 'after_hours'] as const)('replaces the composer with one required email form during %s handoff', handoffState => {
    const view = renderConversationView({ config, conversation: { ...conversation, handoffState } });
    expect(view.queryByPlaceholderText('Ask a question...')).toBeNull();
    expect(view.getByRole('region', { name: 'Enter your email' })).toBeTruthy();
    expect(view.container.querySelectorAll('input[type="email"]')).toHaveLength(1);
    expect(view.queryByRole('button', { name: 'Dismiss email request' })).toBeNull();
    expect(view.queryByRole('button', { name: 'Continue without email' })).toBeNull();
  });

  it('keeps the form after a failed save and restores chat only after saving, without another handoff', async () => {
    const save = vi.fn().mockRejectedValueOnce(new Error('Save failed'));
    const escalate = vi.fn();
    const view = render(<ConversationView config={config} conversation={conversation} messages={[]} onSendMessage={() => {}} onBack={() => {}} onPreChatSubmit={save} onEscalateToHuman={escalate} contactCaptureCompleted />);
    fireEvent.input(view.getByRole('textbox', { name: 'Email address' }), { target: { value: 'visitor@example.com' } });
    fireEvent.submit(view.getByRole('textbox', { name: 'Email address' }).closest('form')!);
    await waitFor(() => expect(view.getByRole('alert').textContent).toContain('Couldn’t save'));
    expect(view.queryByPlaceholderText('Ask a question...')).toBeNull();
    let complete!: () => void;
    save.mockImplementationOnce(() => new Promise<void>(resolve => { complete = resolve; }));
    fireEvent.submit(view.getByRole('textbox', { name: 'Email address' }).closest('form')!);
    expect(view.queryByPlaceholderText('Ask a question...')).toBeNull();
    complete();
    await waitFor(() => expect(view.getByPlaceholderText('Ask a question...')).toBeTruthy());
    expect(save).toHaveBeenLastCalledWith({ email: 'visitor@example.com', phone: '' });
    expect(escalate).not.toHaveBeenCalled();
  });

  it('keeps optional capture optional and skips capture for a known email', () => {
    const optional = { ...config, features: { ...config.features, forceIdentify: false } };
    const view = renderConversationView({ config: optional, conversation });
    expect(view.getByPlaceholderText('Ask a question...')).toBeTruthy();
    expect(view.queryByRole('region', { name: 'Enter your email' })).toBeNull();
    view.unmount();
    const known = renderConversationView({ config, conversation, transcriptEmail: 'visitor@example.com' });
    expect(known.getByPlaceholderText('Ask a question...')).toBeTruthy();
    expect(known.queryByRole('region', { name: 'Enter your email' })).toBeNull();
  });

  it.each([
    { flowState: 'ai_handling' },
    { status: 'resolved' },
    { status: 'closed' },
    { status: 'spam' },
    { flowState: 'resolved_by_human' },
  ])('does not enforce an old handoff after %j', state => {
    const view = renderConversationView({ config, conversation: { ...conversation, ...state } });
    expect(view.queryByRole('region', { name: 'Enter your email' })).toBeNull();
  });
});

it('starts an optional handoff immediately with the composer available', async () => {
  const handoff = vi.fn();
  const save = vi.fn();
  const config = {...baseConfig, features:{...baseConfig.features, preChatForm:true, emailCaptureTiming:'before_handoff' as const, showTalkToHuman:true}};
  const view = render(<ConversationView config={config} messages={[{id:'ai',conversationId:'handoff',role:'ai',content:'Answer',isInternal:false,createdAt:new Date().toISOString()}]} onSendMessage={()=>{}} onBack={()=>{}} showPreChatForm onPreChatSubmit={save} onEscalateToHuman={handoff} />);
  fireEvent.click(view.getByRole('button',{name:'Talk to a person'}));
  expect(handoff).toHaveBeenCalledOnce();
  expect(save).not.toHaveBeenCalled();
  expect(view.getByPlaceholderText('Ask a question...')).toBeTruthy();
});

it('does not hand off a different conversation when a required contact save finishes', async () => {
  let finish!: () => void;
  const handoff = vi.fn();
  const config = { ...handoffConfig, features: { ...handoffConfig.features, forceIdentify: true, showTalkToHuman: true } };
  const aiReply: Message = { id: 'ai', conversationId: 'original', role: 'ai', content: 'Here are the options.', isInternal: false, createdAt: new Date().toISOString() };
  const props = { config, onPreChatSubmit: () => new Promise<void>(resolve => { finish = resolve; }),
    onEscalateToHuman: handoff, onSendMessage() {}, onBack() {} };
  const view = render(<ConversationView {...props} conversation={{ id: 'original', status: 'open', subject: '' }} messages={[aiReply]} />);
  fireEvent.click(view.getByRole('button', { name: 'Talk to a person' }));
  const email = view.getByRole('textbox', { name: 'Email address' });
  fireEvent.input(email, { target: { value: 'visitor@example.com' } });
  fireEvent.submit(email.closest('form')!);
  view.rerender(<ConversationView {...props} conversation={{ id: 'different', status: 'open', subject: '' }} messages={[]} />);
  finish();
  await Promise.resolve();
  expect(handoff).not.toHaveBeenCalled();
});

it('suppresses legacy delayed invitations for disabled collection and closed threads', () => {
  const delayed: Message = { id: 'notice', conversationId: 'old', role: 'ai', content: 'Please leave an email.',
    delayedTeamReply: true, captureEmail: true, waitingMessage: 'The team returns tomorrow.', isInternal: false, createdAt: new Date().toISOString() };
  for (const [emailCaptureTiming, status] of [['never', 'open'], ['before_handoff', 'closed']] as const) {
    const view = renderConversationView({
      config: {...baseConfig, features:{...baseConfig.features, emailCaptureTiming}},
      messages:[delayed], conversation:{id:'old', status, handoffState:'busy'},
    });
    expect(view.getByText('The team returns tomorrow.')).toBeTruthy();
    expect(view.queryByText(delayed.content)).toBeNull();
    expect(view.queryByPlaceholderText('you@example.com')).toBeNull();
    view.unmount();
  }
});

it('starts the requested handoff and restores chat as soon as required email is saved', async () => {
  const config = { ...handoffConfig, features: { ...handoffConfig.features, forceIdentify: true, requirePhone: true, showTalkToHuman: true } };
  const handoff = vi.fn();
  const save = vi.fn();
  const reply: Message = { id: 'ai', conversationId: 'original', role: 'ai', content: 'Here are the options.', isInternal: false, createdAt: new Date().toISOString() };
  const view = render(<ConversationView config={config} messages={[reply]} onBack={() => {}} onSendMessage={() => {}} onPreChatSubmit={save} onEscalateToHuman={handoff} />);
  fireEvent.click(view.getByRole('button', { name: 'Talk to a person' }));
  fireEvent.input(view.getByPlaceholderText('you@example.com'), { target: { value: 'visitor@example.com' } });
  fireEvent.click(view.getByRole('button', { name: 'Continue' }));
  const skip = await view.findByRole('button', { name: 'Skip' });
  expect(save).toHaveBeenCalledWith({ email: 'visitor@example.com', phone: '' });
  expect(handoff).toHaveBeenCalledOnce();
  expect(view.getByPlaceholderText('Ask a question...')).toBeTruthy();
  fireEvent.click(skip);
  await waitFor(() => expect(view.queryByRole('button', { name: 'Skip' })).toBeNull());
  expect(handoff).toHaveBeenCalledOnce();
  expect(save).toHaveBeenCalledOnce();
});
