// @vitest-environment jsdom
import { act, type ReactNode } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { SupportTranslationSendError } from '@/lib/supportTranslationError';
import { EmailPauseContext } from '../emailHealth';
import { Context as DeliveryContext, type DeliveryView } from '../emailDeliveryState';
import { ReplyComposer } from '../ReplyComposer';
import { useSupportInboxStore } from '@/stores/supportInboxStore';
import { TooltipProvider } from '@/components/ui/tooltip';
import type { Editor } from '@tiptap/core';
import { clearReplyDeliveryDraft, loadReplyDelivery, saveReplyDelivery, saveReplySubject } from '../replyDelivery';
import { prepareAppRefresh } from '@/lib/appLoadRecovery';

const mocks = vi.hoisted(() => ({
  translation: false,
  rewrite: vi.fn(), send: vi.fn(), empty: [], mutation: { isPending: false, mutateAsync: vi.fn() },
  conversation: null as Record<string, unknown> | null,
}));
vi.mock('@/hooks/queries/useSupport', () => ({
  useRewriteSupportDraft: () => ({ isPending: false, mutateAsync: mocks.rewrite }),
  useSendMessage: () => ({ isPending: false, mutateAsync: mocks.send }),
  useUpdateSupportNote: () => mocks.mutation,
  useConversation: () => ({ data: mocks.conversation }),
  useCannedResponses: () => ({ data: mocks.empty }),
  useSupportTags: () => ({ data: mocks.empty }),
  useCreateCannedResponse: () => mocks.mutation,
  useUpdateCannedResponse: () => mocks.mutation,
  useDeleteCannedResponse: () => mocks.mutation,
  useUpdateConversationEmailRecipients: () => mocks.mutation,
  useUploadSupportAttachment: () => mocks.mutation,
  useSupportAttachmentPolicy: () => ({ data: { max_bytes: 100 * 1024 * 1024, content_types: ['image/png', 'image/jpeg', 'application/pdf', 'text/plain', 'video/mp4'] } }),
}));
vi.mock('@/hooks/queries/useSupportOperations', () => ({
  useApplyMacro: () => mocks.mutation,
}));
vi.mock('@/hooks/queries/useWorkspaces', () => ({
  useAssignableMembers: () => ({ data: mocks.empty }),
  useWorkspaceMembers: () => ({ data: mocks.empty }),
}));
vi.mock('@/hooks/queries/useSupportTranslation', () => ({
 useSupportTranslationOptions: () => ({ data: { available: mocks.translation, languages: { en: 'English', de: 'German' }, conversation: { customer_language: 'de' }, preference: { reading_language: 'en', auto_translate_incoming: true, auto_translate_outgoing: true } } }),
}));
vi.mock('@tanstack/react-query', () => ({
  useQuery: () => ({ data: mocks.empty }),
  useQueryClient: () => ({}),
  useMutation: () => mocks.mutation,
}));
vi.mock('@/stores/dockStore', () => ({ useDockStore: () => null }));
vi.mock('@/stores/authStore', () => ({ useAuthStore: () => null }));
vi.mock('@/stores/workspaceStore', () => ({ useWorkspaceStore: () => null }));
vi.mock('@/stores/supportPresenceStore', () => ({ useSupportPresenceStore: () => null }));
vi.mock('../EmojiPicker', () => ({ EmojiPicker: () => <button>Emoji</button> }));
vi.mock('../LinkInsertModal', () => ({ LinkInsertModal: () => null }));
vi.mock('../SupportAskAgentsButton', () => ({ SupportAskAgentsButton: () => null }));
vi.mock('@/components/ui/dropdown-menu', () => {
  const Wrapper = ({ children }: { children: ReactNode }) => <>{children}</>;
  return {
    DropdownMenu: Wrapper, DropdownMenuContent: Wrapper, DropdownMenuTrigger: Wrapper,
    DropdownMenuSeparator: () => null,
    DropdownMenuItem: ({ children, onSelect }: { children: ReactNode; onSelect: () => void }) => <button onClick={onSelect}>{children}</button>,
  };
});

(globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

describe('ReplyComposer AI loading state', () => {
  let container: HTMLDivElement;
  let root: Root;
  function setup(emailConversation = false, widgetConversation = false, portalVisible?: boolean, emailDeliveryEnabled = true, paused = false) {
    mocks.send.mockReset();
    mocks.conversation = portalVisible !== undefined ? { source: 'portal', channel: 'portal', portal_visible: portalVisible, customer_email: 'customer@example.com' }
      : emailConversation ? { source: 'email', customer_email: 'customer@example.com', subject: 'Invoice question' }
      : widgetConversation ? { source: 'widget', anonymous_id: 'visitor-1', customer_email: 'customer@example.com' } : null;
    useSupportInboxStore.setState({ replyMode: 'reply', drafts: { 'conv-1': '**Original** draft' } });
    container = document.createElement('div');
    document.body.appendChild(container);
    root = createRoot(container);
    act(() => { root.render(<EmailPauseContext.Provider value={paused}><TooltipProvider><ReplyComposer workspaceId="ws-1" conversationId="conv-1" emailDeliveryEnabled={emailDeliveryEnabled} /></TooltipProvider></EmailPauseContext.Provider>); });
  }
  function button(label: string) {
    const found = [...container.querySelectorAll('button')].find((element) => element.getAttribute('aria-label') === label || element.textContent === label);
    if (!found) throw new Error(`Missing ${label} button`);
    return found;
  }
  afterEach(() => {
    act(() => { root?.unmount(); });
    container?.remove();
    vi.useRealTimers();
    mocks.translation = false;
    saveReplySubject('ws-1', 'conv-1');
    clearReplyDeliveryDraft('ws-1', 'conv-1');
    sessionStorage.clear();
  });

  it('enables save when a populated note changes and disables it again on revert', () => {
    setup();
    const note = {
      id: 'note-1', workspace_id: 'ws-1', conversation_id: 'conv-1',
      sender_type: 'user' as const, is_internal: true, content: 'Original note',
      created_at: '2026-03-27T20:00:00Z', updated_at: '2026-03-27T20:00:00Z',
    };
    act(() => {
      root.render(<TooltipProvider><ReplyComposer workspaceId="ws-1" conversationId="conv-1" editingNote={note} /></TooltipProvider>);
    });
    const save = button('Save changes');
    const editor = (save.closest('[data-support-reply-composer]')!.querySelector('.tiptap') as HTMLElement & { editor: Editor }).editor;
    expect(save.disabled).toBe(true);
    act(() => { editor.commands.setContent('Updated note'); });
    expect(save.disabled).toBe(false);
    act(() => { editor.commands.setContent(note.content); });
    expect(save.disabled).toBe(true);
    expect(useSupportInboxStore.getState().drafts['conv-1']).toBe('**Original** draft');
  });

  it('flushes freshly typed formatted content before a user refreshes', () => {
    setup();
    const editor = (container.querySelector('.tiptap') as HTMLElement & { editor: Editor }).editor;
    act(() => { editor.commands.setContent({ type: 'doc', content: [{ type: 'paragraph', content: [
      { type: 'text', text: 'Just typed', marks: [{ type: 'bold' }] },
      { type: 'text', text: ' reply' },
    ] }] }); });
    act(() => { expect(prepareAppRefresh()).toBeNull(); });
    expect(JSON.parse(localStorage.getItem('support_inbox_drafts')!)['conv-1']).toBe('**Just typed** reply');
  });

  it('sends a visible portal reply without a widget session or email delivery', async () => {
    setup(false, false, true, false);
    const send = button('Send');
    expect(send.disabled).toBe(false);
    await act(async () => { send.click(); });
    expect(mocks.send).toHaveBeenCalledWith(expect.objectContaining({ delivery_mode: 'chat_only', channels: ['chat'] }));
  });

  it('blocks email during a pause and keeps the draft', () => {
    setup(true, false, undefined, true, true);
    expect(container.textContent).toContain('Email sending is paused.');
    expect(button('Send').disabled).toBe(true);
    expect(mocks.send).not.toHaveBeenCalled();
    expect(container.querySelector('.tiptap')?.textContent).toContain('Original');
  });

  it('keeps chat available during a pause', async () => {
    setup(false, false, true, false, true);
    expect(container.textContent).not.toContain('Email sending is paused.');
    await act(async () => { button('Send').click(); });
    expect(mocks.send).toHaveBeenCalledWith(expect.objectContaining({ delivery_mode: 'chat_only' }));
  });

  it('routes hidden portal intake replies through email', async () => {
    setup(false, false, false, true);
    const send = button('Send');
    expect(send.disabled).toBe(false);
    await act(async () => { send.click(); });
    expect(mocks.send).toHaveBeenCalledWith(expect.objectContaining({ delivery_mode: 'email_only', channels: ['email'] }));
  });

  it('offers an explicit original send after translation fails and preserves delivery and retry identity', async () => {
    mocks.translation = true;
    setup(true);
    mocks.send.mockRejectedValueOnce(new SupportTranslationSendError());
    await act(async () => { button('Send').click(); });
    const first = mocks.send.mock.calls[0][0];
    expect(container.textContent).toContain('Your reply hasn’t been sent.');
    expect(mocks.send).toHaveBeenCalledTimes(1);
    await act(async () => { button('Send original').click(); });
    expect(mocks.send.mock.calls[1][0]).toMatchObject({ content: first.content, client_message_id: first.client_message_id, send_original: true, delivery_mode: 'email_only' });
    expect(mocks.send.mock.calls[1][0].auto_translate).toBeUndefined();
    expect(container.textContent).not.toContain('Send original');
  });

  it('does not offer translation bypass for network or delivery failures', async () => {
    mocks.translation = true;
    setup(true);
    mocks.send.mockRejectedValueOnce(new Error('Network unavailable'));
    await act(async () => { button('Send').click(); });
    expect(container.textContent).not.toContain('Send original');
    expect(container.querySelector('.tiptap')?.textContent).toContain('Original');
  });

  it('does not carry a translation failure into another conversation', async () => {
    mocks.translation = true;
    setup(true);
    mocks.send.mockRejectedValueOnce(new SupportTranslationSendError());
    await act(async () => { button('Send').click(); });
    expect(container.textContent).toContain('Send original');
    await act(async () => { root.render(<TooltipProvider><ReplyComposer workspaceId="ws-1" conversationId="conv-2" emailDeliveryEnabled /></TooltipProvider>); });
    expect(container.textContent).not.toContain('Send original');
  });

  it('translates on normal Send without a preview step', async () => {
    mocks.translation = true;
    setup(false, true);
    expect(container.textContent).not.toContain('Preview translation');
    await act(async () => { button('Send').click(); });
    expect(mocks.send).toHaveBeenCalledOnce();
    expect(mocks.send.mock.calls[0][0]).toMatchObject({ auto_translate: true, translation_target_language: 'de', content: '**Original** draft' });
    expect(mocks.send.mock.calls[0][0].client_message_id).toBeTruthy();
  });
  it('keeps the draft and same send identity after translation failure', async () => {
    mocks.translation = true;
    setup(false, true);
    mocks.send.mockRejectedValueOnce(new Error('Translation failed'));
    await act(async () => { button('Send').click(); });
    expect(container.querySelector('[contenteditable="true"]')?.textContent).toContain('Original');
    const firstID = mocks.send.mock.calls[0][0].client_message_id;
    await act(async () => { button('Send').click(); });
    expect(mocks.send.mock.calls[1][0].client_message_id).toBe(firstID);
  });
  it('never translates internal notes', async () => {
    mocks.translation = true;
    setup(false, true);
    act(() => useSupportInboxStore.setState({ replyMode: 'note' }));
    await act(async () => { button('Add Note').click(); });
    expect(mocks.send.mock.calls[0][0].auto_translate).toBeUndefined();
  });

  function showDelivery(view: DeliveryView) {
    act(() => {
      root.render(
        <DeliveryContext.Provider value={view}>
          <TooltipProvider><ReplyComposer workspaceId="ws-1" conversationId="conv-1" emailDeliveryEnabled /></TooltipProvider>
        </DeliveryContext.Provider>,
      );
    });
  }

  const sample = {
    address: 'billing@example.com', reason: 'reserved_domain', blocked: true, skipped: true,
    version: '', bounce_count: 0, admin_only: false, can_unblock: false,
  };

  it('shows a skipped sample Cc once and sends only the remaining copies', async () => {
    setup(true);
    mocks.conversation = {
      source: 'email', customer_email: 'ben@recipient.test',
      email_cc: [' Billing@Example.com ', sample.address, 'copy@recipient.test'],
    };
    showDelivery({ addresses: { [sample.address]: sample }, audience: 'revision' });
    const notice = container.querySelector('[data-support-delivery-notice]')!;
    expect(notice.querySelector('p')?.textContent).toBe('Only emailed to ben@recipient.test · Cc copy@recipient.test');
    expect(notice.textContent?.match(/Skipped billing@example.com \(sample address\)/g)).toHaveLength(1);
    expect(notice.textContent).not.toMatch(/Exclude|Undo|Unblock/);
    expect(button('Send').disabled).toBe(false);
    await act(async () => button('Send').click());
    expect(mocks.send).toHaveBeenCalledWith(expect.objectContaining({ cc_emails: ['copy@recipient.test'], expected_audience: 'revision' }));
  });

  it('keeps real Cc blocks actionable alongside a skipped sample', async () => {
    setup(true);
    const blocked = { ...sample, address: 'failed@recipient.test', reason: 'hard_bounce', skipped: false };
    mocks.conversation = { source: 'email', customer_email: 'ben@recipient.test', email_cc: [blocked.address, sample.address] };
    showDelivery({ addresses: { [blocked.address]: blocked, [sample.address]: sample } });
    expect(button('Send').disabled).toBe(true);
    expect(container.textContent).toContain('failed@recipient.test is blocked.');
    act(() => button('Exclude for this reply').click());
    expect(button('Send').disabled).toBe(false);
    await act(async () => button('Send').click());
    expect(mocks.send.mock.calls[0][0].excluded_emails).toEqual([blocked.address]);
    expect(mocks.send.mock.calls[0][0].cc_emails).toBeUndefined();
  });

  it.each(['primary', 'merged', 'demo'])('blocks %s sample email but leaves notes available', (kind) => {
    setup(true);
    mocks.conversation = {
      source: 'email', customer_email: kind === 'primary' ? sample.address : 'ben@recipient.test',
      merge_email_recipients: kind === 'merged' ? [sample.address] : [],
    };
    showDelivery({ sample_conversation: kind === 'demo', addresses: { [sample.address]: { ...sample, skipped: false } } });
    expect(button('Send').disabled).toBe(true);
    expect(container.textContent).toContain(kind === 'demo' ? 'sample conversations' : 'sample address');
    expect(container.textContent).not.toMatch(/Skipped|Unblock|Exclude for this reply/);
    act(() => useSupportInboxStore.setState({ replyMode: 'note' }));
    expect(button('Add Note').disabled).toBe(false);
  });

  it('shows merged email recipients once in the original delivery notice', () => {
    setup(true);
    mocks.conversation = { ...mocks.conversation, merge_email_recipients: [' CUSTOMER@example.com ', 'other@example.com', 'OTHER@example.com'], email_cc: ['other@example.com', 'copy@example.com'] };
    act(() => { root.render(<TooltipProvider><ReplyComposer workspaceId="ws-1" conversationId="conv-1" emailDeliveryEnabled /></TooltipProvider>); });
    const notices = [...container.querySelectorAll('p')].filter(p => p.textContent?.startsWith('Only emailed to '));
    expect(notices).toHaveLength(1);
    expect(notices[0].textContent).toBe('Only emailed to customer@example.com +1 · Cc copy@example.com');
    expect(notices[0].querySelector('button')?.getAttribute('aria-label')).toBe('More recipients: other@example.com');
  });

  it.each([
    ['slack', 'Slack', '#acme-support'],
    ['telegram', 'Telegram', 'Lena Park'],
  ])('names %s in the recipient line and sends using the shared picker', async (provider, label, name) => {
    setup();
    const origin = { id: 'origin', provider, name, display_id: 42 };
    mocks.conversation = { source: provider, channel: provider, provider_destinations: [origin], customer_email: 'lena@example.com' };
    act(() => { root.render(<TooltipProvider><ReplyComposer workspaceId="ws-1" conversationId="conv-1" emailDeliveryEnabled /></TooltipProvider>); });
    expect(container.querySelector('[data-support-delivery-notice]')?.textContent).toBe(`Reply on ${label} to ${name}`);
    expect(container.querySelector(`button[aria-label="Sending options: ${label} only"]`)?.textContent).toBe('');
    await act(async () => button('Send').click());
    expect(mocks.send).toHaveBeenCalledWith(expect.objectContaining({ delivery_mode: 'chat_only', channels: ['chat'], provider_origin_id: 'origin' }));
    act(() => { useSupportInboxStore.setState({ replyMode: 'note' }); });
    expect(container.querySelector('[data-support-delivery-notice]')).toBeNull();
    expect(container.querySelector('[aria-label^="Sending options:"]')).toBeNull();
  });

  it.each(['slack', 'telegram'])('does not offer %s delivery based on conversation history alone', (provider) => {
    setup();
    mocks.conversation = { source: provider, channel: provider, channel_handle: 'old_bot', provider_channel_name: 'old-channel', merge_has_channel: true };
    act(() => { root.render(<TooltipProvider><ReplyComposer workspaceId="ws-1" conversationId="conv-1" /></TooltipProvider>); });
    expect(container.querySelector('[aria-label^="Sending options:"]')?.getAttribute('aria-label')).toBe('Sending options: Choose channel');
    expect(button('Send').disabled).toBe(true);
  });

  it('requires a thread in the recipient area when a merged Slack conversation has multiple destinations', () => {
    setup();
    mocks.conversation = {
      source: 'slack', channel: 'slack', provider_channel_name: 'acme-support',
      provider_destinations: [
        { id: 'one', provider: 'slack', name: '#acme-support', display_id: 12 },
        { id: 'two', provider: 'slack', name: '#partner-support', display_id: 13 },
      ],
    };
    act(() => { root.render(<TooltipProvider><ReplyComposer workspaceId="ws-1" conversationId="conv-1" /></TooltipProvider>); });
    expect(container.querySelector('[data-support-delivery-notice] [aria-label="Reply thread"]')).not.toBeNull();
    expect(button('Send').disabled).toBe(true);
  });

  it('lists a shared address only once after merging conversations from the same customer', () => {
    setup(true);
    mocks.conversation = { ...mocks.conversation, merge_email_recipients: ['customer@example.com', ' CUSTOMER@example.com '] };
    act(() => { root.render(<TooltipProvider><ReplyComposer workspaceId="ws-1" conversationId="conv-1" emailDeliveryEnabled /></TooltipProvider>); });
    const notice = [...container.querySelectorAll('p')].find(p => p.textContent?.startsWith('Only emailed to '));
    expect(notice?.textContent).toBe('Only emailed to customer@example.com');
  });

  it('raises the email notice only once a reply is started', () => {
    setup(true);
    const editor = (container.querySelector('.tiptap') as HTMLElement & { editor: Editor }).editor;
    const notice = () => container.querySelector('[data-support-delivery-notice]')!;
    act(() => { editor.commands.setContent(''); });
    expect(notice().getAttribute('aria-hidden')).toBe('true');
    expect(notice().hasAttribute('inert')).toBe(true);
    act(() => { editor.commands.setContent('Thanks for the details'); });
    expect(notice().getAttribute('aria-hidden')).toBe('false');
    expect(notice().hasAttribute('inert')).toBe(false);
  });

  it('sends email without a subject editor or a stale draft subject override', async () => {
    saveReplySubject('ws-1', 'conv-1', 'Old edited subject');
    setup(true);
    expect([...container.querySelectorAll('label')].some((label) => label.textContent?.includes('Subject'))).toBe(false);
    await act(async () => { button('Send').click(); });
    expect(mocks.send).toHaveBeenCalledOnce();
    expect(mocks.send.mock.calls[0][0]).toMatchObject({ delivery_mode: 'email_only', channels: ['email'] });
    expect(mocks.send.mock.calls[0][0]).not.toHaveProperty('email_subject');
  });

  it('uses the chosen email destination for this chat reply and resets after sending', async () => {
    saveReplyDelivery('ws-1', 'conv-1', 'email_only');
    setup(false, true);
    await act(async () => { button('Send').click(); });
    expect(mocks.send.mock.calls[0][0]).toMatchObject({ delivery_mode: 'email_only', channels: ['email'] });
    expect(loadReplyDelivery('ws-1', 'conv-1')).toBeUndefined();
    expect(container.querySelector('[aria-label="Sending options: Chat only"]')).not.toBeNull();
  });

  it('blocks button and keyboard sending for the full upload batch and failed attachments', async () => {
    let completeFirst!: (value: { id: string }) => void;
    let failSecond!: (error: Error) => void;
    mocks.mutation.mutateAsync.mockReset();
    mocks.mutation.mutateAsync
      .mockImplementationOnce(() => new Promise((resolve) => { completeFirst = resolve; }))
      .mockImplementationOnce(() => new Promise((_, reject) => { failSecond = reject; }));
    setup();
    const input = container.querySelector('input[type="file"]') as HTMLInputElement;
    Object.defineProperty(input, 'files', { value: [new File(['video'], 'first.mp4', { type: 'video/mp4' }), new File(['video'], 'second.mp4', { type: 'video/mp4' })] });
    await act(async () => { input.dispatchEvent(new Event('change', { bubbles: true })); });
    expect(container.querySelector('[aria-label="Remove first.mp4"]')).not.toBeNull();
    expect(container.querySelector('[aria-label="Remove second.mp4"]')).not.toBeNull();
    expect(mocks.mutation.mutateAsync).toHaveBeenCalledTimes(1);
    expect(button('Send').disabled).toBe(true);
    act(() => { container.querySelector('.tiptap')?.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', ctrlKey: true, bubbles: true })); });
    expect(mocks.send).not.toHaveBeenCalled();
    await act(async () => { completeFirst({ id: 'uploaded-first' }); });
    expect(mocks.mutation.mutateAsync).toHaveBeenCalledTimes(2);
    expect(button('Send').disabled).toBe(true);
    await act(async () => { failSecond(new Error('upload failed')); });
    expect(button('Send').disabled).toBe(true);
    act(() => { container.querySelector('.tiptap')?.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', ctrlKey: true, bubbles: true })); });
    expect(mocks.send).not.toHaveBeenCalled();
    expect(container.querySelector('.tiptap')?.textContent).toContain('Original');
    mocks.mutation.mutateAsync.mockResolvedValueOnce({ id: 'retried-second' });
    await act(async () => { container.querySelector<HTMLButtonElement>('[aria-label="Retry upload of second.mp4"]')!.click(); });
    expect(mocks.mutation.mutateAsync.mock.calls[2][0].file).toBe(input.files![1]);
    expect(button('Send').disabled).toBe(false);
  });

  it('enables draft actions immediately for restored text without focusing the editor', () => {
    setup();
    expect(button('Send').disabled).toBe(false);
    expect(button('AI Tools').disabled).toBe(false);
  });

  it('keeps the latest draft when changing conversations before the save debounce', () => {
    vi.useFakeTimers();
    setup();
    const editor = (container.querySelector('.tiptap') as HTMLElement & { editor: Editor }).editor;
    act(() => { editor.commands.setContent('Just typed'); });
    act(() => { root.render(<TooltipProvider><ReplyComposer key="conv-2" workspaceId="ws-1" conversationId="conv-2" /></TooltipProvider>); });
    expect(container.querySelector('.tiptap')?.textContent).not.toContain('Just typed');
    expect(useSupportInboxStore.getState().drafts['conv-1']).toBe('Just typed');
    expect(mocks.send).not.toHaveBeenCalled();
  });

  it.each([0, 501])('does not overwrite a newer draft from another composer on unmount after %i ms', (elapsed) => {
    vi.useFakeTimers();
    setup();
    if (elapsed) {
      const editor = (container.querySelector('.tiptap') as HTMLElement & { editor: Editor }).editor;
      act(() => { editor.commands.setContent('Previously saved typing'); vi.advanceTimersByTime(elapsed); });
    }
    act(() => { useSupportInboxStore.getState().setDraft('conv-1', 'Typing in the visible mobile composer'); });
    act(() => { root.render(<TooltipProvider><ReplyComposer key="conv-2" workspaceId="ws-1" conversationId="conv-2" /></TooltipProvider>); });
    expect(useSupportInboxStore.getState().drafts['conv-1']).toBe('Typing in the visible mobile composer');
  });

  it('preserves mobile typing when the hidden desktop composer unmounts last', () => {
    vi.useFakeTimers();
    setup();
    const desktop = <ReplyComposer key="desktop" workspaceId="ws-1" conversationId="conv-1" />;
    act(() => root.render(<TooltipProvider>{desktop}<ReplyComposer key="mobile" workspaceId="ws-1" conversationId="conv-1" /></TooltipProvider>));
    const mobile = (container.querySelectorAll('.tiptap')[1] as HTMLElement & { editor: Editor }).editor;
    act(() => { mobile.commands.setContent('Latest mobile reply'); });
    act(() => root.render(<TooltipProvider>{desktop}</TooltipProvider>));
    expect(useSupportInboxStore.getState().drafts['conv-1']).toBe('Latest mobile reply');
    act(() => root.render(null));
    expect(useSupportInboxStore.getState().drafts['conv-1']).toBe('Latest mobile reply');
  });

  it('shows a loader and blocks editing and sending until the rewritten draft is ready', async () => {
    let resolve!: (value: { content: string }) => void;
    mocks.rewrite.mockImplementation(() => new Promise((res) => { resolve = res; }));
    setup();
    act(() => { button('Fix grammar').click(); });
    expect(container.querySelector('[role="status"]')?.textContent).toContain('Rewriting draft…');
    expect(container.querySelector('.tiptap')?.getAttribute('contenteditable')).toBe('false');
    expect(container.querySelector('[inert]')).not.toBeNull();
    expect(button('Send').disabled).toBe(true);
    expect(mocks.rewrite).toHaveBeenCalledWith({ content: '**Original** draft', operation: 'fix_grammar' });
    act(() => {
      container.querySelector('.tiptap')?.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', ctrlKey: true, bubbles: true }));
      button('Send').click();
    });
    expect(mocks.send).not.toHaveBeenCalled();
    await act(async () => { resolve({ content: '**Rewritten** draft' }); });
    expect(container.querySelector('[role="status"]')).toBeNull();
    expect(container.querySelector('.tiptap')?.getAttribute('contenteditable')).toBe('true');
    expect(container.querySelector('.tiptap strong')?.textContent).toBe('Rewritten');
    expect(button('Send').disabled).toBe(false);
  });

  it('restores the composer and original formatted draft after a failed rewrite', async () => {
    let reject!: (reason: Error) => void;
    mocks.rewrite.mockImplementation(() => new Promise((_, rej) => { reject = rej; }));
    setup();
    act(() => { button('Rephrase').click(); });
    await act(async () => { reject(new Error('Provider failed')); });
    expect(container.querySelector('[role="status"]')).toBeNull();
    expect(container.querySelector('.tiptap')?.getAttribute('contenteditable')).toBe('true');
    expect(container.querySelector('.tiptap strong')?.textContent).toBe('Original');
    expect(button('Send').disabled).toBe(false);
  });
});
