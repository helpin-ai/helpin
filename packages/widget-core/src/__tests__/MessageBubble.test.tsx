import { describe, it, expect, vi } from 'vitest';
import { fireEvent, render, waitFor } from '@testing-library/preact';
import { MessageBubble } from '../components/MessageBubble';
import type { Message } from '../types';

describe('MessageBubble', () => {
  const createMessage = (overrides: Partial<Message> = {}): Message => ({
    id: 'msg-1',
    conversationId: 'conv-1',
    role: 'customer',
    content: 'Hello world',
    isInternal: false,
    createdAt: '2024-01-15T10:00:00Z',
    ...overrides,
  });

  it('keeps the original download name and readable suffix on a compact file link', () => {
    const fileName = 'Customer billing reconciliation_v12.3.pdf';
    const { getByRole } = render(<MessageBubble message={createMessage({
      attachments: [{ fileKey: 'report', fileName, fileType: 'application/pdf', fileSize: 1024, url: '/report' }],
    })} />);
    const link = getByRole('link', { name: `Download ${fileName} 1.0 KB` });
    expect(link.getAttribute('download')).toBe(fileName);
    expect(link.querySelector('.helpin-compact-filename__ending')?.textContent).toBe('_v12.3.pdf');
  });

  it('shows a file without a URL as an icon and name, not a link', () => {
    const { container } = render(<MessageBubble message={createMessage({
      role: 'agent', content: '',
      attachments: [{ fileKey: '', fileName: 'Invoice.pdf', fileType: 'application/pdf', fileSize: 0 }],
    })} />);
    const row = container.querySelector('.helpin-attachment-file');
    expect(row?.textContent).toContain('Invoice');
    expect(row?.querySelector('svg')).toBeTruthy();
    expect(container.querySelector('a')).toBeNull();
  });

  it('renders customer message', () => {
    const { container } = render(<MessageBubble message={createMessage({ role: 'customer' })} />);
    expect(container.textContent).toContain('Hello world');
    expect(container.querySelector('.helpin-message--customer')).toBeTruthy();
  });

  it('renders an optimistic customer message with a muted sending state', () => {
    const { container } = render(<MessageBubble message={createMessage({
      clientId: 'temp-1',
      deliveryStatus: 'sending',
    })} />);

    expect(container.querySelector('.helpin-message--sending')).toBeTruthy();
    expect(container.querySelector('.helpin-message-row--optimistic')).toBeTruthy();
  });

  it('renders agent message', () => {
    const { container } = render(<MessageBubble message={createMessage({ role: 'agent' })} />);
    expect(container.querySelector('.helpin-message--agent')).toBeTruthy();
  });

  it('renders AI message', () => {
    const { container } = render(<MessageBubble message={createMessage({ role: 'ai' })} />);
    expect(container.querySelector('.helpin-message--ai')).toBeTruthy();
  });

  it('uses the widget logo for AI replies when no avatar is set', () => {
    const config = { workspaceId: 'w', branding: { primaryColor: '#6366f1', logoUrl: '/um.png', welcomeMessage: '', widgetPosition: 'bottom-right', showBranding: false } } as never;
    const { container } = render(<MessageBubble message={createMessage({ role: 'ai' })} config={config} />);
    expect(container.querySelector('img.helpin-message-brand-logo')?.getAttribute('src')).toBe('/um.png');
    expect(container.querySelector('svg.helpin-message-avatar')).toBeNull();
  });

  it('uses the Helpin mark for AI replies, preserving teammate photos and the welcome logo', () => {
    const ai = render(<MessageBubble message={createMessage({ role: 'ai', senderAvatar: '/old-ai.png' })} />);
    expect(ai.container.querySelector('svg.helpin-message-avatar')).toBeTruthy();
    expect(ai.container.querySelector('img')).toBeNull();

    const teammate = render(<MessageBubble message={createMessage({ role: 'agent', senderName: 'Arooj', senderAvatar: '/arooj.png' })} />);
    expect(teammate.container.querySelector('img')?.getAttribute('src')).toBe('/arooj.png');
    expect(teammate.container.querySelector('svg.helpin-message-avatar')).toBeNull();

    const welcome = render(<MessageBubble message={createMessage({ role: 'ai', id: '__intro__', senderAvatar: '/logo.png' })} />);
    expect(welcome.container.querySelector('.helpin-message-brand-logo')?.getAttribute('src')).toBe('/logo.png');
  });

  it('does not repeat the AI avatar for consecutive messages', () => {
    const { container } = render(<MessageBubble message={createMessage({ role: 'ai' })} isFirstInGroup={false} />);
    expect(container.querySelector('.helpin-message-agent-header')).toBeNull();
  });

  it('renders system message', () => {
    const { container } = render(<MessageBubble message={createMessage({ role: 'system' })} />);
    expect(container.querySelector('.helpin-message--system')).toBeTruthy();
  });

  it('never renders internal notes', () => {
    const { container } = render(<MessageBubble message={createMessage({ isInternal: true })} />);
    expect(container.textContent).toBe('');
    expect(container.querySelector('.helpin-message--internal')).toBeNull();
  });

  it('shows the AI source count and lists the titles inside the bubble on click', () => {
    const message = createMessage({
      role: 'ai',
      sources: [
        { docId: 'doc-1', title: 'Test Doc', snippet: 'Test snippet', confidence: 0.9, language: 'en' },
      ],
    });
    const { container, getByRole, queryByText } = render(<MessageBubble message={message} />);
    const trigger = getByRole('button', { name: '1 source' });
    expect(trigger.getAttribute('aria-expanded')).toBe('false');
    expect(queryByText('Test Doc')).toBeNull();

    fireEvent.click(trigger);
    const list = container.querySelector('.helpin-message-bubble .helpin-sources-list')!;
    expect(trigger.getAttribute('aria-expanded')).toBe('true');
    expect(list.id).toBe(trigger.getAttribute('aria-controls'));
    expect(list.tagName).toBe('UL');
    expect(list.textContent).toBe('Test Doc');

    fireEvent.click(trigger);
    expect(queryByText('Test Doc')).toBeNull();
  });

  it('numbers several sources and opens their links in a new window', () => {
    const { getByRole, queryByText } = render(<MessageBubble message={createMessage({
      role: 'ai',
      sources: [
        { docId: 'doc-link', title: 'Public guide', snippet: '', confidence: 0.9, language: 'en', url: 'https://help.example.com/articles/guide' },
        { docId: 'doc-other', title: 'Billing settings', snippet: '', confidence: 0.8, language: 'en', url: 'https://help.example.com/articles/billing' },
      ],
    })} />);
    fireEvent.click(getByRole('button', { name: '2 sources' }));
    expect(getByRole('list', { name: 'Sources' }).tagName).toBe('OL');
    const link = getByRole('link', { name: 'Public guide' });
    expect(link.getAttribute('href')).toBe('https://help.example.com/articles/guide');
    expect(link.getAttribute('target')).toBe('_blank');
    expect(link.getAttribute('rel')).toBe('noopener noreferrer');
    expect(queryByText('Sources')).toBeNull();
  });

  it('leaves sources without safe web URLs as plain text', () => {
    const { getByRole, queryAllByRole, getByText } = render(<MessageBubble message={createMessage({
      role: 'ai',
      sources: [
        { docId: 'missing', title: 'No URL', snippet: '', confidence: 0.9, language: 'en' },
        { docId: 'unsafe', title: 'Unsafe URL', snippet: '', confidence: 0.9, language: 'en', url: 'javascript:alert(1)' },
      ],
    })} />);
    fireEvent.click(getByRole('button', { name: '2 sources' }));
    expect(queryAllByRole('link')).toHaveLength(0);
    expect(getByText('No URL')).toBeTruthy();
    expect(getByText('Unsafe URL')).toBeTruthy();
  });

  it('uses source attribution instead of exposing an exact confidence score', () => {
    const message = createMessage({
      role: 'ai',
      sources: [
        { docId: 'doc-1', title: 'Test Doc', snippet: 'Test snippet', confidence: 0.85, language: 'en' },
      ],
      aiConfidence: 0.85,
    });
    const { container } = render(<MessageBubble message={message} />);
    expect(container.textContent).toContain('1 source');
    expect(container.textContent).not.toContain('85%');
  });

  it('does not display confidence without sources', () => {
    const message = createMessage({
      role: 'ai',
      aiConfidence: 0.85,
    });
    const { container } = render(<MessageBubble message={message} />);
    expect(container.textContent).not.toContain('85%');
    expect(container.querySelector('.helpin-message-confidence')).toBeNull();
  });

  it('acknowledges feedback only after it is saved', async () => {
    const onAnswerFeedback = vi.fn().mockResolvedValue(true);
    const message = createMessage({ role: 'ai', id: 'answer-1' });
    const { getByRole, getByText, queryByRole } = render(
      <MessageBubble message={message} onAnswerFeedback={onAnswerFeedback} />,
    );

    fireEvent.click(getByRole('button', { name: 'This answer was helpful' }));

    expect(onAnswerFeedback).toHaveBeenCalledWith('answer-1', true);
    await waitFor(() => expect(getByText('Thanks for the feedback')).toBeTruthy());
    expect(queryByRole('button', { name: 'This answer was not helpful' })).toBeNull();
  });

  it('keeps feedback retryable after a failed save', async () => {
    const save = vi.fn().mockRejectedValue(new Error('offline'));
    const { getByRole, queryByText, getByText } = render(
      <MessageBubble message={createMessage({ role: 'ai' })} onAnswerFeedback={save} />,
    );
    fireEvent.click(getByRole('button', { name: 'This answer was not helpful' }));
    await waitFor(() => expect(getByText('Couldn’t save. Try again?')).toBeTruthy());
    expect(queryByText('Thanks for the feedback')).toBeNull();
    expect((getByRole('button', { name: 'This answer was helpful' }) as HTMLButtonElement).disabled).toBe(false);
  });

  it('restores a saved thumbs-down without offering another vote', () => {
    const { getByText, queryByRole } = render(
      <MessageBubble message={createMessage({ role: 'ai', answerFeedback: false })} />,
    );
    expect(getByText('Thanks for the feedback')).toBeTruthy();
    expect(queryByRole('button', { name: 'This answer was helpful' })).toBeNull();
  });

  it('does not show answer feedback on the static AI welcome message', () => {
    const onAnswerFeedback = vi.fn();
    const message = createMessage({
      id: '__intro__',
      conversationId: '__intro__',
      role: 'ai',
      content: 'Hi there! How can we help you today?',
    });
    const { queryByText, queryByRole } = render(
      <MessageBubble message={message} onAnswerFeedback={onAnswerFeedback} />,
    );

    expect(queryByText('Helpful?')).toBeNull();
    expect(queryByRole('button', { name: 'This answer was helpful' })).toBeNull();
  });

  it('displays email channel badge', () => {
    const message = createMessage({
      role: 'agent',
      viaChannel: 'email',
    });
    const { container } = render(<MessageBubble message={message} />);
    expect(container.textContent).toContain('Via email');
  });

  it('hides quoted email history until the visitor expands it', () => {
    const message = createMessage({
      role: 'agent',
      viaChannel: 'email',
      content: 'Legacy full email with Old quoted body',
      emailVisibleText: 'Fresh email reply',
      emailQuotedText: 'On Tuesday someone wrote:\n\nOld quoted body',
      emailHasQuotedContent: true,
      emailProjectionConfidence: 'high',
      emailProjectionVersion: 1,
    });

    const { container, getByRole } = render(<MessageBubble message={message} />);
    expect(container.textContent).toContain('Fresh email reply');
    expect(container.textContent).not.toContain('Old quoted body');

    fireEvent.click(getByRole('button', { name: 'Show previous messages' }));
    expect(container.textContent).toContain('Old quoted body');
    expect(getByRole('button', { name: 'Hide previous messages' })).toBeTruthy();
  });

  it('does not show a previous-messages toggle for explicit false or missing quote text', () => {
    const explicitFalse = render(<MessageBubble message={createMessage({
      viaChannel: 'email',
      emailVisibleText: 'Only reply',
      emailHasQuotedContent: false,
      emailProjectionVersion: 1,
    })} />);
    expect(explicitFalse.queryByRole('button', { name: 'Show previous messages' })).toBeNull();

    const missingText = render(<MessageBubble message={createMessage({
      viaChannel: 'email',
      emailVisibleText: 'Only reply',
      emailHasQuotedContent: true,
      emailQuotedText: '',
      emailProjectionVersion: 1,
    })} />);
    expect(missingText.queryByRole('button', { name: 'Show previous messages' })).toBeNull();
  });

  it('keeps email attachments visible while quoted history is collapsed or expanded', () => {
    const message = createMessage({
      viaChannel: 'email',
      emailVisibleText: 'See the files below',
      emailQuotedText: 'Earlier email',
      emailHasQuotedContent: true,
      attachments: [
        { id: 'image-1', fileKey: 'image-1', fileName: 'one.png', fileType: 'image/png', fileSize: 123, url: 'https://cdn.example.com/one.png' },
        { id: 'image-2', fileKey: 'image-2', fileName: 'two.png', fileType: 'image/png', fileSize: 456, url: 'https://cdn.example.com/two.png' },
        { id: 'file-1', fileKey: 'file-1', fileName: 'report.pdf', fileType: 'application/pdf', fileSize: 789, url: 'https://cdn.example.com/report.pdf' },
      ],
    });

    const rendered = render(<MessageBubble message={message} />);
    expect(rendered.getAllByRole('img')).toHaveLength(2);
    expect(rendered.getByRole('link', { name: /report\.pdf/i })).toBeTruthy();

    fireEvent.click(rendered.getByRole('button', { name: 'Show previous messages' }));
    expect(rendered.getAllByRole('img')).toHaveLength(2);
    expect(rendered.getByRole('link', { name: /report\.pdf/i })).toBeTruthy();
  });

  it('renders link previews for support messages', () => {
    const message = createMessage({
      role: 'agent',
      linkPreviews: [
        {
          url: 'https://example.com/pricing',
          title: 'Pricing',
          description: 'Compare plans and limits.',
          host: 'example.com',
          image_url: 'https://example.com/pricing.png',
        },
      ],
    });
    const { container, getByRole } = render(<MessageBubble message={message} />);
    expect(container.textContent).toContain('Pricing');
    expect(container.textContent).not.toContain('Compare plans and limits.');
    expect(container.querySelector('img[src="https://example.com/pricing.png"]')).toBeNull();
    expect((getByRole('link', { name: /pricing/i }) as HTMLAnchorElement).href).toContain('https://example.com/pricing');
  });

  it('labels HTTP preview cards as not secure', () => {
    const message = createMessage({
      role: 'agent',
      linkPreviews: [{ url: 'http://example.com/pricing', title: 'Pricing', host: 'example.com' }],
    });
    const { container } = render(<MessageBubble message={message} />);
    expect(container.querySelector('.helpin-link-preview-security')?.textContent).toBe('Not secure');
  });

  it('uses outgoing preview styling for customer links and incoming styling for agent links', () => {
    const customerMessage = createMessage({
      role: 'customer',
      linkPreviews: [
        {
          url: 'https://example.com/customer',
          title: 'Customer Link',
          host: 'example.com',
        },
      ],
    });
    const agentMessage = createMessage({
      role: 'agent',
      linkPreviews: [
        {
          url: 'https://example.com/agent',
          title: 'Agent Link',
          host: 'example.com',
        },
      ],
    });

    const customerRender = render(<MessageBubble message={customerMessage} />);
    expect(customerRender.container.querySelector('.helpin-link-preview--outgoing')).toBeTruthy();

    const agentRender = render(<MessageBubble message={agentMessage} />);
    expect(agentRender.container.querySelector('.helpin-link-preview--outgoing')).toBeNull();
  });

  it('renders an empty streaming AI bubble with a live cursor', () => {
    const message = createMessage({ role: 'ai', content: '', isStreaming: true });
    const { container } = render(<MessageBubble message={message} />);

    expect(container.querySelector('.helpin-message--streaming')).toBeTruthy();
    expect(container.querySelector('.helpin-streaming-cursor')).toBeTruthy();
    expect(container.querySelector('.helpin-message-bubble')).toBeTruthy();
  });
});

it('keeps RTL prose directional without reversing the widget', () => {
 const {container} = render(<MessageBubble message={{id:'rtl',conversationId:'c',role:'customer',content:'مرحبا https://example.com/123',createdAt:'2026-09-22T10:00:00Z'}} />);
 expect(container.querySelector('[dir="auto"]')?.textContent).toContain('مرحبا');
 expect(container.querySelector('.helpin-message')?.getAttribute('dir')).not.toBe('rtl');
});
