// @vitest-environment jsdom
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { TooltipProvider } from '@/components/ui/tooltip';
import { SupportAttachmentRefusedError } from '@/lib/services/supportAttachmentService';
import { NewConversationDialog } from '../NewConversationDialog';

const mocks = vi.hoisted(() => ({ send: vi.fn(), upload: vi.fn(), discard: vi.fn(), close: vi.fn(), navigate: vi.fn(), empty: [] }));
vi.mock('@tanstack/react-router', () => ({ useNavigate: () => mocks.navigate }));
vi.mock('@/lib/services/supportAttachmentService', async importOriginal => ({
  ...await importOriginal<typeof import('@/lib/services/supportAttachmentService')>(),
  supportAttachmentService: { discardDraft: mocks.discard },
}));
const lookup = vi.hoisted(() => vi.fn(() => ({})));
vi.mock('@/hooks/queries/useCRM', () => ({ useContacts: lookup }));
vi.mock('@/hooks/queries/useSupport', () => ({
  useInboxScopes: () => ({}),
  useSupportTags: () => ({ data: mocks.empty }),
  useCannedResponses: () => ({ data: mocks.empty }),
  useRewriteSupportDraft: () => ({}),
  useUploadSupportAttachment: () => ({ mutateAsync: mocks.upload }),
  useSupportAttachmentPolicy: () => ({ data: { max_bytes: 4096, content_types: ['application/pdf'] } }),
  useCreateConversationWithMessage: () => ({ mutateAsync: mocks.send, isPending: false }),
}));
vi.mock('../SupportTagPicker', () => ({ SupportTagPicker: () => null }));
vi.mock('../EmojiPicker', () => ({ EmojiPicker: () => null }));
vi.mock('../LinkInsertModal', () => ({ LinkInsertModal: () => null }));

let root: Root;
let container: HTMLDivElement;
function render(open: boolean) {
  act(() => root.render(<TooltipProvider><NewConversationDialog workspaceId="workspace" workspaceSlug="workspace" open={open} onOpenChange={mocks.close} /></TooltipProvider>));
}
function typeInto(selector: string, value: string) {
  const input = document.querySelector(selector) as HTMLInputElement;
  act(() => {
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(input, value);
    input.dispatchEvent(new Event('input', { bubbles: true }));
  });
}
async function selectFiles(...names: string[]) {
  const input = document.querySelector('input[type="file"]') as HTMLInputElement;
  Object.defineProperty(input, 'files', { configurable: true, value: names.map(name => new File(['pdf'], name, { type: 'application/pdf' })) });
  await act(async () => { input.dispatchEvent(new Event('change', { bubbles: true })); });
}
function sendButton() {
  return [...document.querySelectorAll('button')].find(button => button.textContent === 'Send')!;
}
describe('manual conversation attachments', () => {
  beforeEach(() => {
    vi.resetAllMocks();
    Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
    container = document.body.appendChild(document.createElement('div'));
    root = createRoot(container);
    render(true);
    typeInto('[placeholder="Search contacts or enter email"]', 'customer@example.com');
    typeInto('#new-conversation-subject', 'Receipt');
  });
  afterEach(() => {
    act(() => root.unmount());
    container.remove();
  });
  it('looks up contacts only while a nonempty recipient search is open', () => {
    expect(lookup).toHaveBeenNthCalledWith(1, '', expect.anything());
    expect(lookup).toHaveBeenLastCalledWith('workspace', expect.objectContaining({ search: 'customer@example.com' }));
    typeInto('[placeholder="Search contacts or enter email"]', '  ');
    expect(lookup).toHaveBeenLastCalledWith('', expect.anything());
  });
  it('sends an attachment-only first message after unfinished files are removed', async () => {
    let finish!: (value: { id: string }) => void;
    mocks.upload.mockImplementationOnce(() => new Promise(resolve => { finish = resolve; })).mockRejectedValueOnce(new Error('Upload failed'));
    mocks.send.mockResolvedValue({ conversation: { id: 'new-thread' } });
    await selectFiles('receipt.pdf', 'second.pdf');
    expect(sendButton().disabled).toBe(true);
    await act(async () => { finish({ id: 'receipt-id' }); });
    expect(document.body.textContent).toContain('Failed');
    expect(sendButton().disabled).toBe(true);
    act(() => (document.querySelector('[aria-label="Remove second.pdf"]') as HTMLButtonElement).click());
    expect(sendButton().disabled).toBe(false);
    await act(async () => { document.querySelector('.tiptap')!.dispatchEvent(new KeyboardEvent('keydown', { bubbles: true, ctrlKey: true, key: 'Enter' })); });
    expect(mocks.send).toHaveBeenCalledWith(expect.objectContaining({ content: '', attachment_ids: ['receipt-id'], channels: ['email'] }));
    expect(mocks.close).toHaveBeenCalledWith(false);
    expect(mocks.discard).not.toHaveBeenCalled();
  });
  it('retries only the failed file once and sends both confirmed attachments', async () => {
    let finish!: (value: { id: string }) => void;
    mocks.upload.mockResolvedValueOnce({ id: 'ready' }).mockRejectedValueOnce(new Error('Connection lost'))
      .mockImplementationOnce(() => new Promise(resolve => { finish = resolve; }));
    mocks.send.mockResolvedValue({ conversation: { id: 'new-thread' } });
    await selectFiles('one.pdf', 'two.pdf');
    const retry = document.querySelector<HTMLButtonElement>('[aria-label="Retry upload of two.pdf"]')!;
    act(() => { retry.click(); retry.click(); });
    expect(mocks.upload).toHaveBeenCalledTimes(3);
    expect(mocks.upload.mock.calls[2][0].file).toBe(mocks.upload.mock.calls[1][0].file);
    expect(sendButton().disabled).toBe(true);
    await act(async () => { finish({ id: 'retried' }); });
    expect(document.querySelector('[aria-label="Failed uploads"]')).toBeNull();
    await act(async () => { sendButton().click(); });
    expect(mocks.send).toHaveBeenCalledWith(expect.objectContaining({ attachment_ids: ['ready', 'retried'] }));
  });

  it('explains a permanent refusal and lets the agent remove the file', async () => {
    mocks.upload.mockRejectedValueOnce(new SupportAttachmentRefusedError('The file contents do not match its type.'));
    await selectFiles('invalid.pdf');
    expect(document.querySelector('[role="alert"]')?.textContent).toContain('The file contents do not match its type.');
    expect(document.querySelector('[aria-label="Retry upload of invalid.pdf"]')).toBeNull();
    expect(sendButton().disabled).toBe(true);
    act(() => document.querySelector<HTMLButtonElement>('[aria-label="Remove invalid.pdf"]')!.click());
    expect(document.querySelector('[aria-label="Failed uploads"]')).toBeNull();
  });

  it('keeps confirmed files after a send error and retries without uploading them again', async () => {
    mocks.upload.mockResolvedValueOnce({ id: 'one' }).mockResolvedValueOnce({ id: 'two' });
    mocks.send.mockRejectedValueOnce(new Error('Send failed')).mockResolvedValueOnce({ conversation: { id: 'thread' } });
    await selectFiles('one.pdf', 'two.pdf');
    await act(async () => { sendButton().click(); });
    expect(mocks.close).not.toHaveBeenCalled();
    expect(document.querySelector('[aria-label="Remove one.pdf"]')).not.toBeNull();
    await act(async () => { sendButton().click(); });
    expect(mocks.upload).toHaveBeenCalledTimes(2);
    expect(mocks.send).toHaveBeenLastCalledWith(expect.objectContaining({ attachment_ids: ['one', 'two'] }));
    expect(mocks.close).toHaveBeenCalledWith(false);
  });
  it('discards late uploads without adding them to a reopened draft', async () => {
    let finish!: (value: { id: string }) => void;
    mocks.upload.mockImplementationOnce(() => new Promise(resolve => { finish = resolve; }));
    await selectFiles('abandoned.pdf', 'queued.pdf');
    render(false);
    render(true);
    await act(async () => { finish({ id: 'late-file' }); });
    expect(mocks.discard).toHaveBeenCalledWith('workspace', 'late-file');
    expect(mocks.upload).toHaveBeenCalledTimes(1);
    expect(document.querySelector('[aria-label="Remove abandoned.pdf"]')).toBeNull();
    expect(sendButton().disabled).toBe(true);
  });
});
