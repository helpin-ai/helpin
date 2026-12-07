import { describe, it, expect, vi, afterEach } from 'vitest';
import { fireEvent, render } from '@testing-library/preact';
import { ConversationView } from '../components/ConversationView';
import { quickOptionColors } from '../components/QuickReplies';
import { logoBrightness, logoFillFor } from '../hooks/useLogoFill';
import { mountWidget, unmountWidget } from '../index';
import type { Message, WidgetConfig } from '../types';

const options = [{ id: 'sales', label: 'Talk to sales' }, { id: 'partners', label: 'Partnerships' }];
const config: WidgetConfig = {
  workspaceId: 'quick-options',
  workspaceName: 'Acme',
  branding: { primaryColor: '#6366f1', welcomeMessage: 'Hi, how can we help?', widgetPosition: 'bottom-right', showBranding: false },
  features: { aiEnabled: true, aiFirst: true, showTalkToHuman: false, fileUploads: false, preChatForm: false, requirePhone: false, csatRating: false, forceIdentify: false },
  quickOptions: options,
};
const customerMessage: Message = { id: 'm1', conversationId: '', role: 'customer', content: 'Talk to sales', isInternal: false, createdAt: '2026-12-06T12:00:00Z', deliveryStatus: 'sending' };

describe('quick options in the open widget', () => {
  const view = (onQuickReply: (option: { id: string; label: string }) => void, messages: Message[] = []) => (
    <ConversationView config={config} messages={messages} onSendMessage={vi.fn()} onBack={vi.fn()} onQuickReply={onQuickReply} />
  );

  it('sends the clicked option', () => {
    const onQuickReply = vi.fn();
    const { getByRole } = render(view(onQuickReply));
    fireEvent.click(getByRole('button', { name: 'Talk to sales' }));
    expect(onQuickReply).toHaveBeenCalledWith(options[0]);
  });

  it('hides the options once the visitor has sent a message', () => {
    const { queryByRole } = render(view(vi.fn(), [customerMessage]));
    expect(queryByRole('group', { name: 'Quick options' })).toBeNull();
  });

  it('hides the options while the visitor types', () => {
    const { getByRole, queryByRole } = render(view(vi.fn()));
    const composer = getByRole('textbox');
    fireEvent.input(composer, { target: { value: 'Something else' } });
    expect(queryByRole('group', { name: 'Quick options' })).toBeNull();
    fireEvent.input(composer, { target: { value: '' } });
    expect(queryByRole('group', { name: 'Quick options' })).toBeTruthy();
  });
});

describe('quick options above the closed launcher', () => {
  let container: HTMLElement;
  afterEach(() => {
    unmountWidget(container);
    container.remove();
  });
  const mount = (overrides: Partial<Parameters<typeof mountWidget>[1]> = {}) => {
    container = document.createElement('div');
    document.body.appendChild(container);
    const handlers = { onQuickReply: vi.fn(), onLauncherClick: vi.fn(), onDismissLauncherBubble: vi.fn() };
    mountWidget(container, { config, isOpen: false, showLauncherBubble: true, ...handlers, ...overrides });
    return handlers;
  };
  const bubble = () => container.querySelector('.helpin-launcher-bubble');
  const button = (name: string) => Array.from(bubble()!.querySelectorAll('button')).find((el) => el.textContent === name || el.getAttribute('aria-label') === name)!;

  it('shows the greeting and options and routes clicks', () => {
    const handlers = mount();
    expect(bubble()?.textContent).toContain('Hi, how can we help?');
    fireEvent.click(button('Partnerships'));
    expect(handlers.onQuickReply).toHaveBeenCalledWith(options[1]);
    fireEvent.click(button('Hi, how can we help?'));
    expect(handlers.onLauncherClick).toHaveBeenCalled();
    fireEvent.click(button('Dismiss message'));
    expect(handlers.onDismissLauncherBubble).toHaveBeenCalled();
  });

  it('can hide the greeting and keep the options', () => {
    mount({ config: { ...config, quickOptionsShowGreeting: false } });
    expect(bubble()?.textContent).not.toContain('Hi, how can we help?');
    expect(bubble()?.querySelectorAll('.helpin-quick-reply')).toHaveLength(2);
  });

  it('follows the widget color scheme', () => {
    mount({ config: { ...config, branding: { ...config.branding!, colorScheme: 'dark' } } });
    expect(bubble()?.classList.contains('helpin-theme-dark')).toBe(true);
    unmountWidget(container);
    mount();
    expect(bubble()?.classList.contains('helpin-theme-light')).toBe(true);
  });

  it('tints the options with the launcher color', () => {
    mount({ config: { ...config, branding: { ...config.branding!, buttonColor: '#000000' } } });
    const pill = button('Talk to sales');
    expect(pill.style.color).toBe('rgb(0, 0, 0)');
    expect(pill.style.background).toContain('rgb(242, 242, 242)');
  });

  it('stays hidden while the widget is open or the SDK hides it', () => {
    mount({ isOpen: true });
    expect(bubble()).toBeNull();
    unmountWidget(container);
    mount({ showLauncherBubble: false });
    expect(bubble()).toBeNull();
  });
});

describe('quick option colors', () => {
  it('derives a readable tint from the launcher color', () => {
    // Dark: pale tint, text in the color itself.
    expect(quickOptionColors('#000000')).toEqual({ background: 'hsl(0, 0%, 95%)', color: '#000000' });
    // Medium: pale tint, text darkened so it stays readable.
    expect(quickOptionColors('#6366f1')).toEqual({ background: 'hsl(239, 84%, 95%)', color: 'hsl(239, 84%, 30%)' });
    // Very light: a deeper tint so the pill still shows.
    expect(quickOptionColors('#fafafa')).toEqual({ background: 'hsl(0, 0%, 85%)', color: 'hsl(0, 0%, 30%)' });
    // Dark theme: the launcher color itself, light text; light colors get dark text.
    expect(quickOptionColors('#6366f1', true)).toEqual({ background: '#6366f1', color: 'hsl(239, 84%, 90%)' });
    expect(quickOptionColors('#fafafa', true)).toEqual({ background: '#fafafa', color: 'hsl(0, 0%, 15%)' });
    expect(quickOptionColors('#ffd400', true)).toEqual({ background: '#ffd400', color: 'hsl(50, 100%, 15%)' });
    // Open widget, dark theme, near-black launcher: fall back to the welcome message grey.
    expect(quickOptionColors('#000000', true, true)).toBeUndefined();
    expect(quickOptionColors('#000000', true)).toEqual({ background: '#000000', color: 'hsl(0, 0%, 90%)' });
    expect(quickOptionColors('not-a-color')).toBeUndefined();
  });
});

describe('logo fill', () => {
  const pixels = (rgba: number[], visibleShare: number) => {
    const count = 100;
    const data = new Uint8ClampedArray(count * 4);
    for (let i = 0; i < count; i += 1) data.set(i < count * visibleShare ? rgba : [0, 0, 0, 0], i * 4);
    return data;
  };

  it('adds a neutral circle only when the logo would blend in', () => {
    const black = logoBrightness(pixels([0, 0, 0, 255], 0.5));
    const white = logoBrightness(pixels([255, 255, 255, 255], 0.5));
    expect(logoFillFor(black, 'dark')).toBe('light');
    expect(logoFillFor(black, 'light')).toBeNull();
    expect(logoFillFor(white, 'light')).toBe('dark');
    expect(logoFillFor(white, 'dark')).toBeNull();
    // An opaque logo brings its own background.
    expect(logoBrightness(pixels([0, 0, 0, 255], 1))).toBeNull();
  });
});
