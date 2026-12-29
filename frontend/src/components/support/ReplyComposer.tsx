import { QuickTooltip } from '@/components/ui/quick-tooltip';
import { richTextShortcutLabel } from '@/lib/keyboardShortcuts';
import { useEmailPaused } from './emailHealth';
import { EmailRecovery } from './emailDeliveryHistory';
import { lookupAddress, useThreadDelivery } from './emailDeliveryState';
import { useDraftMergeRevision } from './useDraftMergeRevision';
import { useAppRefreshGuard } from '@/hooks/useAppRefreshGuard';
import { flushSupportDrafts } from '@/stores/supportInboxStore';
import { clearSupportRecoveryDraft, loadSupportRecoveryDraft, saveSupportRecoveryDraft } from './supportDraftRecovery';
import { createSupportComposerExtensions, normalizeSupportLinkInput } from './supportComposerExtensions';
import { SupportTranslationSendError } from '@/lib/supportTranslationError';
import { SupportShortcutTooltip } from './SupportShortcutTooltip';
import { onSupportShortcut } from '@/lib/supportShortcuts';
import { usePendingMacroStore } from '@/stores/supportPendingMacroStore';
import { useOutgoingSupportTranslation } from '@/hooks/queries/useOutgoingSupportTranslation';
import { useRef, useEffect, useLayoutEffect, useState, useCallback, useMemo, type KeyboardEvent, type ReactNode } from 'react';
import { useEditor, EditorContent } from '@tiptap/react';
import Placeholder from '@tiptap/extension-placeholder';
import {
  SentIcon, Cancel01Icon, Loading01Icon,
  Mail01Icon, SparklesIcon, ArrowUp01Icon, ArrowUpDownIcon, ArrowReloadHorizontalIcon,
  TickDouble01Icon, SmileIcon, Briefcase01Icon, PlusSignIcon,
  TextBoldIcon, TextItalicIcon, TextUnderlineIcon, TextStrikethroughIcon,
  CodeIcon, QuoteDownIcon, LeftToRightListBulletIcon, LeftToRightListNumberIcon, Link01Icon,
  InformationCircleIcon, StickyNote01Icon, PencilEdit01Icon, Delete01Icon, ArrowLeft02Icon,
  ZapIcon, ViewIcon,
} from '@/lib/icons';
import { Button } from '@/components/ui/button';
import {
  Command,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
  CommandSeparator,
} from '@/components/ui/command';
import { Input } from '@/components/ui/input';
import { QuietSearchInput } from '@/components/design-system/quiet';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { Label } from '@/components/ui/label';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Textarea } from '@/components/ui/textarea';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { MentionHighlight } from '@/components/pm/mention-highlight';
import { MentionSuggestionsList } from '@/components/pm/MentionSuggestionsList';
import { getMemberMentionHandle, getMentionSuggestions, type MentionSuggestionItem } from '@/components/pm/mentionSuggestions';
import { useSupportTags, useCannedResponses, useConversation, useCreateCannedResponse, useDeleteCannedResponse, useRewriteSupportDraft, useSendMessage, useUpdateCannedResponse, useUpdateConversationEmailRecipients, useUpdateSupportNote } from '@/hooks/queries/useSupport';
import { useSupportComposerAttachments } from './useSupportComposerAttachments';
import { SupportAttachmentPicker, SupportAttachmentPreviews } from './SupportComposerAttachments';
import { useComposerRewrite } from '@/hooks/useComposerRewrite';
import { useSupportInboxStore } from '@/stores/supportInboxStore';
import { useDockStore } from '@/stores/dockStore';
import { useSupportPresenceStore } from '@/stores/supportPresenceStore';
import { useAuthStore } from '@/stores/authStore';
import { useWorkspaceStore } from '@/stores/workspaceStore';
import { cn } from '@/lib/utils';
import { getUpgradeRequiredReason, type UpgradeRequiredReason } from '@edition/errors';
import { toast } from 'sonner';
import type { AssignableMember } from '@/lib/types';
import type { SupportMessage, SupportAIRewriteOperation, SupportAttachmentPayload, SupportCannedResponse, SupportConversationActions, SupportReplyDeliveryMode } from '@/lib/pmTypes';
import { useApplyMacro } from '@/hooks/queries/useSupportOperations';
import { useAssignableMembers, useWorkspaceMembers } from '@/hooks/queries/useWorkspaces';
import { compactMacroActions, describeMacroActions, hasMacroActions, macroTextMarker, macroTextPresent } from '@/lib/supportMacros';
import { MacroActionsEditor } from './MacroActionsEditor';
import { EmojiPicker } from './EmojiPicker';
import { LinkInsertModal } from './LinkInsertModal';
import { useShortcutComposerStore } from './shortcutDialogStore';
import { SHORTCUT_VARIABLES, resolveShortcutVariables } from './shortcutVariables';
import { DEFAULT_SHORTCUT_CATEGORY, normalizeShortcutCategory, shortcutCategoryOptions } from './shortcutCategories';
import { filterShortcuts, stripShortcutContent } from './shortcutFiltering';
import { getClipboardImageFiles } from '@/lib/clipboardAttachments';
import { restoreAttachmentsFromMessage } from './draftAttachments';
import { SupportAskAgentsButton } from './SupportAskAgentsButton';
import { ReplyComposerLoading } from './ReplyComposerLoading';
import { QuietComposerSubmitShortcut } from '@/components/design-system/conversation-composer';
import { QuietSelect } from '@/components/design-system/quiet-select';
import { ReplyDeliverySelector } from './ReplyDeliverySelector';
import { ReplyClearFormattingButton, ReplyDividerButton, ReplyExpandButton, ReplyMoreFormatMenu, ReplyTableMenu } from './ReplyFormatTools';
import { ReplyPreviewDialog } from './ReplyPreviewDialog';
import { useElementWidth } from './useElementWidth';
import { useShrinkOnEscape } from './useShrinkOnEscape';
import { clearReplyDeliveryDraft, isReplyDeliveryMode, replyDeliveryChannels, restoreReplyDelivery, saveReplyDelivery, useComposerDelivery, saveReplyDestination, useReplyDestination, type ReplyDestination } from './replyDelivery';
import { hasChatTransport, slackChannelLabel, supportChannel, supportChannelLabel } from '@/lib/supportChannels';

const RESTORE_SUPPORT_DRAFT_EVENT = 'support:restore-draft';

function replyThreadLabel(thread: { provider: string; name: string }) {
  return thread.provider === 'slack' ? slackChannelLabel(thread.name) : thread.name.trim();
}

interface ReplyComposerProps {
  workspaceId: string;
  conversationId: string;
  emailDeliveryEnabled?: boolean;
  editingNote?: SupportMessage | null;
  onFinishEdit?: (messageId: string) => void;
  onUpgradeRequired?: (reason: UpgradeRequiredReason) => void;
}

function getEditorMarkdown(editorInstance: ReturnType<typeof useEditor> | null | undefined): string {
  if (!editorInstance) return '';
  const storage = (editorInstance.storage as { markdown?: { getMarkdown(): string } }).markdown;
  if (storage?.getMarkdown) return storage.getMarkdown();
  return editorInstance.getText();
}

function normalizeRecipientEmails(values: string[], excluded: string[] = []): string[] {
  const excludedSet = new Set(excluded.map((value) => value.trim().toLowerCase()).filter(Boolean));
  const seen = new Set<string>();
  const normalized: string[] = [];
  for (const value of values) {
    const email = value.trim().toLowerCase();
    if (!email || excludedSet.has(email) || seen.has(email)) continue;
    seen.add(email);
    normalized.push(email);
  }
  return normalized;
}

/** The first address, then "+N" with every address in a tooltip, so the delivery notice stays on one line. */
function EmailRecipientList({ emails, label, className }: { emails: string[]; label: string; className?: string }) {
  const [first, ...rest] = emails;
  return (
    <>
      <span className={cn('min-w-0 truncate font-medium text-foreground', className)} title={first}>{first}</span>
      {rest.length > 0 && (
        <>
          {' '}
          <Tooltip>
            <TooltipTrigger asChild>
              <button
                type="button"
                aria-label={`More ${label}: ${rest.join(', ')}`}
                className="shrink-0 rounded-full bg-muted px-1.5 font-medium text-foreground transition-colors hover:bg-accent"
              >
                +{rest.length}
              </button>
            </TooltipTrigger>
            <TooltipContent side="top" className="flex-col items-start gap-0.5 text-xs">
              {emails.map((email) => <span key={email}>{email}</span>)}
            </TooltipContent>
          </Tooltip>
        </>
      )}
    </>
  );
}

const URL_TOKEN_REGEX =
  /^((?:https?|ftp):\/\/\S+|www\.\S+\.[a-z]{2,}\S*|[a-z0-9](?:[a-z0-9-]*[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]*[a-z0-9])?)+\.[a-z]{2,}(?:[/?#]\S*)?)$/i;
const TRAILING_PUNCT_REGEX = /[.,;:!?)\]}>'"]+$/;

function findBareUrlBeforeCaret(
  editorInstance: ReturnType<typeof useEditor> | null | undefined,
): { from: number; to: number; href: string } | null {
  if (!editorInstance) return null;
  const { state } = editorInstance;
  const { selection } = state;
  if (!selection.empty) return null;

  const $from = selection.$from;
  const paragraphStart = $from.start();
  const caret = $from.pos;
  if (caret <= paragraphStart) return null;

  const textBefore = state.doc.textBetween(paragraphStart, caret, '\n', '\ufffc');
  const match = textBefore.match(/(\S+)$/);
  if (!match) return null;

  const rawToken = match[1];
  const trail = rawToken.match(TRAILING_PUNCT_REGEX);
  const trimmed = trail ? rawToken.slice(0, -trail[0].length) : rawToken;
  if (!trimmed || !URL_TOKEN_REGEX.test(trimmed)) return null;

  const tokenStart = caret - rawToken.length;
  const tokenEnd = tokenStart + trimmed.length;

  const linkMark = state.schema.marks.link;
  if (linkMark && state.doc.rangeHasMark(tokenStart, tokenEnd, linkMark)) return null;

  return { from: tokenStart, to: tokenEnd, href: normalizeSupportLinkInput(trimmed) };
}

function FormatButton({
  active = false,
  title,
  onClick,
  children,
}: {
  active?: boolean;
  title: string;
  onClick: () => void;
  children: ReactNode;
}) {
  return (
    <QuickTooltip label={title} shortcut={richTextShortcutLabel(title)}>
      <button
        type="button"
        aria-label={title}
        aria-pressed={active}
        onClick={(e) => { e.preventDefault(); onClick(); }}
        onMouseDown={(e) => e.preventDefault()}
        className={cn(
          'inline-flex h-6 w-6 items-center justify-center rounded-md transition-colors',
          active
            ? 'bg-accent text-foreground'
            : 'text-muted-foreground hover:bg-muted hover:text-foreground',
        )}
      >
        {children}
      </button>
    </QuickTooltip>
  );
}

function detectMentions(
  editorInstance: ReturnType<typeof useEditor>,
  members: AssignableMember[],
): { from: number; to: number; items: MentionSuggestionItem[]; selectedIndex: number } | null {
  if (!editorInstance) return null;
  if (members.length === 0) return null;

  const { selection } = editorInstance.state;
  if (!selection.empty) return null;

  const textBefore = selection.$from.parent.textBetween(
    0,
    selection.$from.parentOffset,
    undefined,
    '\ufffc',
  );
  const match = textBefore.match(/(?:^|\s)@([a-z0-9._-]*)$/i);
  if (!match) return null;

  const query = match[1].toLowerCase();
  const items = getMentionSuggestions(query, members, [], 8);
  if (items.length === 0) return null;

  return {
    from: selection.from - (query.length + 1),
    to: selection.from,
    items: items.slice(0, 8),
    selectedIndex: 0,
  };
}

function validateShortcutCode(shortCode: string) {
  const value = shortCode.trim();
  if (!value) return 'Shortcut is required';
  if (!value.startsWith('!')) return 'Shortcut must start with !';
  if (/\s/.test(value)) return 'Shortcut cannot contain spaces';
  if (value.length < 2) return 'Shortcut must have at least one character after !';
  return null;
}

function seedShortcutCode(seed?: string) {
  const trimmed = seed?.trim() ?? '';
  if (!trimmed) return '';
  return trimmed.startsWith('!') ? trimmed : `!${trimmed}`;
}

function emptyShortcutForm(seed?: { seedShortCode?: string; seedContent?: string }): ShortcutFormState {
  return {
    shortCode: seedShortcutCode(seed?.seedShortCode),
    category: DEFAULT_SHORTCUT_CATEGORY,
    content: seed?.seedContent ?? '',
    actions: {},
  };
}

function shortcutFormFromShortcut(shortcut: SupportCannedResponse): ShortcutFormState {
  return {
    shortCode: shortcut.short_code,
    category: normalizeShortcutCategory(shortcut.tag),
    content: shortcut.content,
    actions: shortcut.actions ?? {},
  };
}

function normalizeShortcutFormCategory(form: ShortcutFormState) {
  return normalizeShortcutCategory(form.category);
}

function isShortcutPanelPortalTarget(target: EventTarget | Node | null) {
  if (!(target instanceof Element)) return false;
  return !!target.closest(
    [
      '[data-slot="select-content"]',
      '[data-slot="select-item"]',
      '[data-slot="dropdown-menu-content"]',
      '[data-slot="dropdown-menu-item"]',
      '[data-slot="popover-content"]',
      '[data-slot="command"]',
      '[data-slot="command-item"]',
      '[data-radix-popper-content-wrapper]',
    ].join(','),
  );
}

function groupShortcuts(shortcuts: SupportCannedResponse[]) {
  const groups = new Map<string, SupportCannedResponse[]>();
  for (const shortcut of shortcuts) {
    const tag = normalizeShortcutCategory(shortcut.tag);
    groups.set(tag, [...(groups.get(tag) ?? []), shortcut]);
  }
  return Array.from(groups.entries()).map(([tag, items]) => ({ tag, items }));
}

function detectShortcuts(
  editorInstance: ReturnType<typeof useEditor>,
  shortcuts: SupportCannedResponse[],
): { from: number; to: number; query: string; items: SupportCannedResponse[]; selectedIndex: number } | null {
  if (!editorInstance) return null;
  const { selection } = editorInstance.state;
  if (!selection.empty) return null;

  const textBefore = selection.$from.parent.textBetween(
    0,
    selection.$from.parentOffset,
    undefined,
    '\ufffc',
  );
  // Trigger only when `!` is at the start of the line/block or directly
  // follows whitespace. This treats `!` as a command sigil only when it's
  // initiating a new token, so sentence punctuation like "That's great!"
  // and intra-word `!` ("foo!bar") don't open the panel.
  const match = textBefore.match(/(^|\s)!([^\s!]*)$/);
  if (!match) return null;

  const query = match[2].toLowerCase();
  // Anchor the replacement range at the `!` itself (not the leading
  // whitespace) so inserting a shortcut preserves any preceding space.
  return {
    from: selection.from - (query.length + 1),
    to: selection.from,
    query,
    items: filterShortcuts(shortcuts, query),
    selectedIndex: 0,
  };
}

function highlightMatch(text: string, query: string): ReactNode {
  if (!text) return text;
  const needle = query.replace(/^!/, '').trim();
  if (!needle) return text;
  const lower = text.toLowerCase();
  const idx = lower.indexOf(needle.toLowerCase());
  if (idx === -1) return text;
  const end = idx + needle.length;
  return (
    <>
      {text.slice(0, idx)}
      <mark className="bg-transparent font-semibold text-foreground">{text.slice(idx, end)}</mark>
      {text.slice(end)}
    </>
  );
}

function ShortcutsList({
  shortcuts,
  selectedIndex,
  onSelect,
  onEdit,
  onDelete,
  compact = false,
  query = '',
}: {
  shortcuts: SupportCannedResponse[];
  selectedIndex?: number;
  onSelect: (shortcut: SupportCannedResponse) => void;
  onEdit: (shortcut: SupportCannedResponse) => void;
  onDelete: (shortcut: SupportCannedResponse) => void;
  compact?: boolean;
  query?: string;
}) {
  const selectedRef = useRef<HTMLButtonElement | null>(null);
  useEffect(() => {
    selectedRef.current?.scrollIntoView({ block: 'nearest' });
  }, [selectedIndex]);

  let flatIndex = 0;
  return (
    <div role="listbox" aria-label="Message shortcuts" className="space-y-2">
      {groupShortcuts(shortcuts).map((group) => (
        <div key={group.tag}>
          <div className="px-2 pb-1">
            <span className="text-[10px] font-medium uppercase tracking-wider text-muted-foreground/60">
              {group.tag} ({group.items.length})
            </span>
          </div>
          <div className="space-y-0.5">
            {group.items.map((shortcut) => {
              const currentIndex = flatIndex++;
              const active = selectedIndex === currentIndex;
              return (
                <div
                  key={shortcut.id}
                  role="option"
                  aria-selected={active}
                  className={cn(
                    'group/shortcut flex w-full items-start gap-2 rounded-md pr-1 transition-colors',
                    active ? 'bg-accent text-accent-foreground' : 'hover:bg-muted',
                  )}
                >
                  <button
                    ref={active ? selectedRef : undefined}
                    type="button"
                    onMouseDown={(event) => event.preventDefault()}
                    onClick={() => onSelect(shortcut)}
                    className="flex min-w-0 flex-1 items-start gap-3 px-2 py-2 text-left"
                  >
                    <span className="mt-0.5 flex shrink-0 items-center gap-1 font-mono text-xs font-semibold text-primary">
                      {highlightMatch(shortcut.short_code, query)}
                      {hasMacroActions(shortcut.actions) ? (
                        <ZapIcon className="h-3 w-3 text-violet-600 dark:text-violet-300" aria-label="Runs actions" />
                      ) : null}
                    </span>
                    <span className="min-w-0 flex-1">
                      <span
                        className={cn(
                          'block truncate text-sm text-foreground',
                          compact && 'max-w-[640px]',
                        )}
                      >
                        {stripShortcutContent(shortcut.content) || (hasMacroActions(shortcut.actions) ? 'Runs actions only' : shortcut.short_code)}
                      </span>
                    </span>
                  </button>
                  <div className="flex shrink-0 items-center gap-0.5 py-1.5 opacity-0 transition-opacity group-hover/shortcut:opacity-100 group-focus-within/shortcut:opacity-100">
                    <button
                      type="button"
                      aria-label={`Edit ${shortcut.short_code}`}
                      onMouseDown={(event) => event.preventDefault()}
                      onClick={() => onEdit(shortcut)}
                      className="inline-flex h-7 w-7 items-center justify-center rounded-md text-muted-foreground hover:bg-background hover:text-foreground"
                    >
                      <PencilEdit01Icon className="h-3.5 w-3.5" />
                    </button>
                    <button
                      type="button"
                      aria-label={`Delete ${shortcut.short_code}`}
                      onMouseDown={(event) => event.preventDefault()}
                      onClick={() => onDelete(shortcut)}
                      className="inline-flex h-7 w-7 items-center justify-center rounded-md text-muted-foreground hover:bg-destructive/10 hover:text-destructive"
                    >
                      <Delete01Icon className="h-3.5 w-3.5" />
                    </button>
                  </div>
                </div>
              );
            })}
          </div>
        </div>
      ))}
    </div>
  );
}

type ShortcutPanelMode = 'list' | 'create' | 'edit';

type ShortcutFormState = {
  shortCode: string;
  category: string;
  content: string;
  actions: SupportConversationActions;
};

function ShortcutFormPanel({
  workspaceId,
  mode,
  form,
  shortcuts,
  editingId,
  pending,
  deleteConfirm,
  onBack,
  onClose,
  onChange,
  onSubmit,
  onDelete,
  onDeleteConfirmChange,
}: {
  workspaceId: string;
  mode: Exclude<ShortcutPanelMode, 'list'>;
  form: ShortcutFormState;
  shortcuts: SupportCannedResponse[];
  editingId?: string | null;
  pending: boolean;
  deleteConfirm: boolean;
  onBack: () => void;
  onClose: () => void;
  onChange: (form: ShortcutFormState) => void;
  onSubmit: () => void;
  onDelete: () => void;
  onDeleteConfirmChange: (confirm: boolean) => void;
}) {
  const textareaRef = useRef<HTMLTextAreaElement | null>(null);
  const [categoryOpen, setCategoryOpen] = useState(false);
  const [categorySearch, setCategorySearch] = useState('');
  const [touched, setTouched] = useState({ shortCode: false, content: false });
  const [submitAttempted, setSubmitAttempted] = useState(false);
  const normalizedCode = form.shortCode.trim();
  const shortcutError = validateShortcutCode(form.shortCode);
  const duplicate = shortcuts.some((item) => item.id !== editingId && item.short_code === normalizedCode);
  const isMacro = hasMacroActions(form.actions);
  // A macro may only run actions without inserting any text.
  const contentMissing = stripShortcutContent(form.content).length === 0 && !isMacro;
  const canSubmit = !shortcutError && !duplicate && !contentMissing && !pending;
  const showShortcutError = (touched.shortCode || submitAttempted) && !!shortcutError;
  const showDuplicateError = (touched.shortCode || submitAttempted) && !shortcutError && duplicate;
  const showContentError = (touched.content || submitAttempted) && contentMissing;
  const categories = shortcutCategoryOptions(shortcuts);
  const selectedCategory = normalizeShortcutCategory(form.category);
  const normalizedCategorySearch = categorySearch.trim();
  const filteredCategories = categories.filter((category) =>
    category.toLowerCase().includes(normalizedCategorySearch.toLowerCase()),
  );
  const canCreateCategory =
    normalizedCategorySearch.length > 0 &&
    !categories.some((category) => category.toLowerCase() === normalizedCategorySearch.toLowerCase());
  const exactCategoryMatch = categories.find((category) =>
    category.toLowerCase() === normalizedCategorySearch.toLowerCase(),
  );

  const selectCategory = (category: string) => {
    onChange({ ...form, category: normalizeShortcutCategory(category) });
    setCategorySearch('');
    setCategoryOpen(false);
  };

  const focusMessageField = () => {
    requestAnimationFrame(() => textareaRef.current?.focus());
  };

  const moveFromCategoryToMessage = (event: KeyboardEvent<HTMLElement>) => {
    if (event.key !== 'Tab' || event.shiftKey) return;
    event.preventDefault();
    if (normalizedCategorySearch) {
      selectCategory(exactCategoryMatch ?? filteredCategories[0] ?? normalizedCategorySearch);
    } else {
      setCategoryOpen(false);
    }
    focusMessageField();
  };

  const insertAtSelection = (value: string) => {
    const textarea = textareaRef.current;
    if (!textarea) {
      onChange({ ...form, content: `${form.content}${value}` });
      return;
    }
    const start = textarea.selectionStart;
    const end = textarea.selectionEnd;
    const next = `${form.content.slice(0, start)}${value}${form.content.slice(end)}`;
    onChange({ ...form, content: next });
    requestAnimationFrame(() => {
      textarea.focus();
      textarea.setSelectionRange(start + value.length, start + value.length);
    });
  };

  const wrapSelection = (before: string, after = before) => {
    const textarea = textareaRef.current;
    if (!textarea) {
      insertAtSelection(`${before}${after}`);
      return;
    }
    const start = textarea.selectionStart;
    const end = textarea.selectionEnd;
    const selected = form.content.slice(start, end);
    const next = `${form.content.slice(0, start)}${before}${selected}${after}${form.content.slice(end)}`;
    onChange({ ...form, content: next });
    requestAnimationFrame(() => {
      textarea.focus();
      textarea.setSelectionRange(start + before.length, start + before.length + selected.length);
    });
  };

  const prefixLines = (prefix: string) => {
    const textarea = textareaRef.current;
    if (!textarea) {
      insertAtSelection(prefix);
      return;
    }
    const start = textarea.selectionStart;
    const end = textarea.selectionEnd;
    const selected = form.content.slice(start, end) || '';
    const replacement = selected
      .split('\n')
      .map((line) => `${prefix}${line}`)
      .join('\n');
    const next = `${form.content.slice(0, start)}${replacement}${form.content.slice(end)}`;
    onChange({ ...form, content: next });
    requestAnimationFrame(() => {
      textarea.focus();
      textarea.setSelectionRange(start, start + replacement.length);
    });
  };

  return (
    <div className="flex max-h-[420px] flex-col">
      <div className="flex items-center gap-2 border-b border-border/40 px-3 py-2">
        <button
          type="button"
          onClick={onBack}
          className="inline-flex h-7 w-7 items-center justify-center rounded-md text-muted-foreground hover:bg-muted hover:text-foreground"
          aria-label="Back to shortcuts"
        >
          <ArrowLeft02Icon className="h-4 w-4" />
        </button>
        <div className="min-w-0 flex-1">
          <div className="truncate text-sm font-medium">{mode === 'create' ? 'New shortcut' : `Edit ${normalizedCode || 'shortcut'}`}</div>
        </div>
        <button
          type="button"
          onClick={onClose}
          className="inline-flex h-7 w-7 items-center justify-center rounded-md text-muted-foreground hover:bg-muted hover:text-foreground"
          aria-label="Close shortcuts"
        >
          <Cancel01Icon className="h-4 w-4" />
        </button>
      </div>

      <div className="space-y-3 overflow-y-auto p-3">
        <div className="grid gap-3 sm:grid-cols-[minmax(140px,0.65fr)_minmax(160px,0.8fr)]">
          <div className="space-y-1.5">
            <Label htmlFor="shortcut-code" className="text-xs">Shortcut <span className="text-destructive">*</span></Label>
            <Input
              id="shortcut-code"
              value={form.shortCode}
              onChange={(event) => {
                setTouched((current) => ({ ...current, shortCode: true }));
                onChange({ ...form, shortCode: event.target.value });
              }}
              onBlur={() => setTouched((current) => ({ ...current, shortCode: true }))}
              placeholder="!hello"
              className="h-8 font-mono text-sm"
            />
            {showShortcutError ? (
              <p className="text-xs text-destructive">{shortcutError}</p>
            ) : showDuplicateError ? (
              <p className="text-xs text-destructive">That shortcut already exists.</p>
            ) : null}
          </div>
          <div className="space-y-1.5">
            <Label className="text-xs">Category</Label>
            <Popover open={categoryOpen} onOpenChange={setCategoryOpen}>
              <PopoverTrigger asChild>
                <button
                  type="button"
                  onKeyDown={moveFromCategoryToMessage}
                  className="flex h-8 w-full items-center justify-between rounded-md border border-transparent bg-input/50 px-3 text-left text-sm outline-none transition-colors hover:bg-input focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/30"
                >
                  <span className="truncate">{selectedCategory}</span>
                  <ArrowUpDownIcon className="ml-2 h-3.5 w-3.5 shrink-0 text-muted-foreground" />
                </button>
              </PopoverTrigger>
              <PopoverContent align="start" className="w-[var(--radix-popover-trigger-width)] p-1">
                <Command shouldFilter={false}>
                  <CommandInput
                    value={categorySearch}
                    onValueChange={setCategorySearch}
                    placeholder="Choose or type a category"
                    onKeyDown={(event) => {
                      if (event.key === 'Tab' && !event.shiftKey) {
                        moveFromCategoryToMessage(event);
                        return;
                      }
                      if (event.key !== 'Enter' || !normalizedCategorySearch) return;
                      event.preventDefault();
                      selectCategory(exactCategoryMatch ?? filteredCategories[0] ?? normalizedCategorySearch);
                    }}
                  />
                  <CommandList>
                    {filteredCategories.length === 0 && !canCreateCategory ? (
                      <CommandEmpty>No categories found.</CommandEmpty>
                    ) : null}
                    <CommandGroup>
                      {filteredCategories.map((category) => (
                        <CommandItem
                          key={category}
                          value={category}
                          data-checked={selectedCategory === category}
                          onSelect={() => selectCategory(category)}
                        >
                          {category}
                        </CommandItem>
                      ))}
                      {canCreateCategory ? (
                        <>
                          <CommandSeparator />
                          <CommandItem
                            value={`create-${normalizedCategorySearch}`}
                            onSelect={() => selectCategory(normalizedCategorySearch)}
                            className="font-medium text-primary data-selected:text-primary"
                          >
                            <PlusSignIcon className="h-4 w-4" />
                            <span className="min-w-0 flex-1 truncate">Create new category</span>
                            <span className="max-w-28 truncate rounded bg-primary/10 px-1.5 py-0.5 font-mono text-[11px] text-primary">
                              {normalizedCategorySearch}
                            </span>
                          </CommandItem>
                        </>
                      ) : !normalizedCategorySearch ? (
                        <>
                          <CommandSeparator />
                          <div className="px-2 py-1.5 text-xs text-muted-foreground">
                            Type a new category name to create it.
                          </div>
                        </>
                      ) : null}
                    </CommandGroup>
                  </CommandList>
                </Command>
              </PopoverContent>
            </Popover>
          </div>
        </div>

        <div className="space-y-1.5">
          <div className="flex items-center justify-between gap-2">
            <Label htmlFor="shortcut-content" className="text-xs">Message {isMacro ? <span className="font-normal text-muted-foreground">(optional)</span> : <span className="text-destructive">*</span>}</Label>
            <div className="flex items-center gap-0.5">
              <button type="button" onClick={() => wrapSelection('**')} className="inline-flex h-7 w-7 items-center justify-center rounded-md text-muted-foreground hover:bg-muted hover:text-foreground" aria-label="Bold">
                <TextBoldIcon className="h-3.5 w-3.5" />
              </button>
              <button type="button" onClick={() => wrapSelection('_')} className="inline-flex h-7 w-7 items-center justify-center rounded-md text-muted-foreground hover:bg-muted hover:text-foreground" aria-label="Italic">
                <TextItalicIcon className="h-3.5 w-3.5" />
              </button>
              <button type="button" onClick={() => wrapSelection('<u>', '</u>')} className="inline-flex h-7 w-7 items-center justify-center rounded-md text-muted-foreground hover:bg-muted hover:text-foreground" aria-label="Underline">
                <TextUnderlineIcon className="h-3.5 w-3.5" />
              </button>
              <button type="button" onClick={() => wrapSelection('[', '](https://)')} className="inline-flex h-7 w-7 items-center justify-center rounded-md text-muted-foreground hover:bg-muted hover:text-foreground" aria-label="Link">
                <Link01Icon className="h-3.5 w-3.5" />
              </button>
              <button type="button" onClick={() => prefixLines('- ')} className="inline-flex h-7 w-7 items-center justify-center rounded-md text-muted-foreground hover:bg-muted hover:text-foreground" aria-label="Bullet list">
                <LeftToRightListBulletIcon className="h-3.5 w-3.5" />
              </button>
              <button type="button" onClick={() => prefixLines('1. ')} className="inline-flex h-7 w-7 items-center justify-center rounded-md text-muted-foreground hover:bg-muted hover:text-foreground" aria-label="Numbered list">
                <LeftToRightListNumberIcon className="h-3.5 w-3.5" />
              </button>
              <button type="button" onClick={() => prefixLines('> ')} className="inline-flex h-7 w-7 items-center justify-center rounded-md text-muted-foreground hover:bg-muted hover:text-foreground" aria-label="Quote">
                <QuoteDownIcon className="h-3.5 w-3.5" />
              </button>
              <button type="button" onClick={() => wrapSelection('`')} className="inline-flex h-7 w-7 items-center justify-center rounded-md text-muted-foreground hover:bg-muted hover:text-foreground" aria-label="Inline code">
                <CodeIcon className="h-3.5 w-3.5" />
              </button>
              <button type="button" onClick={() => wrapSelection('~~')} className="inline-flex h-7 w-7 items-center justify-center rounded-md text-muted-foreground hover:bg-muted hover:text-foreground" aria-label="Strikethrough">
                <TextStrikethroughIcon className="h-3.5 w-3.5" />
              </button>
              <EmojiPicker
                align="end"
                side="top"
                onEmojiSelect={(emoji) => insertAtSelection(emoji)}
              />
              <DropdownMenu>
                <DropdownMenuTrigger asChild>
                  <button type="button" className="inline-flex h-7 items-center rounded-md px-2 text-xs font-medium text-muted-foreground hover:bg-muted hover:text-foreground">
                    Variables
                  </button>
                </DropdownMenuTrigger>
                <DropdownMenuContent align="end" className="w-56">
                  {SHORTCUT_VARIABLES.map((variable) => (
                    <DropdownMenuItem key={variable.label} onSelect={() => insertAtSelection(variable.token)}>
                      <span className="font-mono text-xs">{variable.label}</span>
                    </DropdownMenuItem>
                  ))}
                </DropdownMenuContent>
              </DropdownMenu>
            </div>
          </div>
          <Textarea
            id="shortcut-content"
            ref={textareaRef}
            value={form.content}
            onChange={(event) => {
              setTouched((current) => ({ ...current, content: true }));
              onChange({ ...form, content: event.target.value });
            }}
            onBlur={() => setTouched((current) => ({ ...current, content: true }))}
            placeholder="Write the saved reply..."
            className="min-h-32 resize-y text-sm"
          />
          {showContentError ? <p className="text-xs text-destructive">Add a message or an action.</p> : null}
        </div>

        <div className="space-y-2 border-t border-border/40 pt-3">
          <div>
            <div className="text-xs font-medium">Actions <span className="font-normal text-muted-foreground">(optional)</span></div>
            <p className="text-[11px] text-muted-foreground">Run these when the shortcut is used: right away if it has no message, otherwise after the reply is sent.</p>
          </div>
          <MacroActionsEditor workspaceId={workspaceId} value={form.actions} onChange={(actions) => onChange({ ...form, actions })} />
        </div>
      </div>

      <div className="flex items-center justify-between gap-2 border-t border-border/40 bg-muted/30 px-3 py-2">
        {mode === 'edit' ? (
          <Button
            type="button"
            variant={deleteConfirm ? 'destructive' : 'ghost'}
            size="sm"
            onClick={() => {
              if (deleteConfirm) {
                onDelete();
              } else {
                onDeleteConfirmChange(true);
              }
            }}
            disabled={pending}
          >
            <Delete01Icon className="h-3.5 w-3.5" />
            {deleteConfirm ? 'Confirm delete' : 'Delete'}
          </Button>
        ) : <span />}
        <div className="flex items-center gap-2">
          {mode === 'edit' ? (
            <Button type="button" variant="ghost" size="sm" onClick={onBack}>Cancel</Button>
          ) : null}
          <Button
            type="button"
            size="sm"
            disabled={pending}
            onClick={() => {
              setSubmitAttempted(true);
              if (canSubmit) onSubmit();
            }}
          >
            {pending ? <Loading01Icon className="h-3.5 w-3.5 animate-spin" /> : null}
            {mode === 'create' ? 'Create' : 'Save'}
          </Button>
        </div>
      </div>
    </div>
  );
}

// Keep the normal composer mounted so draft text, files, and in-flight uploads
// survive an edit. The edit instance never writes to the ordinary draft store.
export function ReplyComposer(props: ReplyComposerProps) {
  return <>
    <div className={props.editingNote ? 'hidden' : 'contents'}>
      <MessageComposer {...props} editingNote={null} inactive={!!props.editingNote} />
    </div>
    {props.editingNote && <MessageComposer key={props.editingNote.id} {...props} />}
  </>;
}

function MessageComposer({ workspaceId, conversationId, emailDeliveryEnabled, onUpgradeRequired, editingNote, onFinishEdit, inactive = false }: ReplyComposerProps & { inactive?: boolean }) {
  const { replyMode, setReplyMode, setDraft, clearDraft, detailSidebarMode, setDetailSidebarMode } = useSupportInboxStore();
  const [recoveryDraft] = useState(() => editingNote ? null : loadSupportRecoveryDraft(workspaceId, conversationId));
  useLayoutEffect(() => {
    if (!recoveryDraft) return;
    setReplyMode(recoveryDraft.mode);
    clearSupportRecoveryDraft(workspaceId, conversationId);
  }, [recoveryDraft, workspaceId, conversationId, setReplyMode]);
  const askChat = useDockStore((state) => state.chats.find((chat) => chat.support_conversation_id === conversationId) ?? null);
  const [translationFailureConversation, setTranslationFailureConversation] = useState<string | null>(null);
  const sendMutation = useSendMessage(workspaceId, conversationId);
  const updateNoteMutation = useUpdateSupportNote(workspaceId, conversationId);
  const rewriteMutation = useRewriteSupportDraft(workspaceId, conversationId);
  const updateEmailRecipients = useUpdateConversationEmailRecipients(workspaceId);
  const user = useAuthStore((s) => s.user);
  const workspaceName = useWorkspaceStore((s) => s.currentWorkspace?.name ?? null);
  const { data: conversation, refetch: refreshConversation } = useConversation(workspaceId, conversationId);
  const selectDeliveryMode = useCallback((mode: SupportReplyDeliveryMode) => {
    saveReplyDelivery(workspaceId, conversationId, mode);
  }, [workspaceId, conversationId]);
  const primaryRecipientEmail = conversation?.customer_email?.trim() || conversation?.merge_email_recipients?.[0] || '';
  const deliveryRecipientEmails = normalizeRecipientEmails([primaryRecipientEmail, ...(conversation?.merge_email_recipients ?? [])]);
  const emailDelivery = useThreadDelivery();
  const requiredSample = deliveryRecipientEmails.find((email) => lookupAddress(emailDelivery, email)?.reason === 'reserved_domain');
  const emailUnavailableReason = !primaryRecipientEmail ? 'No email address'
    : emailDelivery?.sample_conversation ? 'Email is disabled for sample conversations.'
    : requiredSample ? `Helpin can’t email ${requiredSample} because it’s a sample address.`
    : !/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(primaryRecipientEmail) ? 'Invalid email address'
    : conversation?.primary_recipient_state === 'unconfirmed' ? 'Confirm the primary recipient first'
    : conversation?.email_unsubscribed ? 'Customer unsubscribed from email'
    : emailDeliveryEnabled === undefined ? 'Checking email delivery settings'
    : !emailDeliveryEnabled ? 'Email delivery is disabled for this inbox'
    : conversation?.status === 'spam' ? 'Move this conversation out of spam first'
    : undefined;
  const presence = useSupportPresenceStore((state) => !state.wsConnected || !state.hasOnlineVisitorsSnapshot || !conversation?.anonymous_id
    ? 'unknown' : state.onlineVisitors[conversation.anonymous_id] ? 'online' : 'offline');
	// Any request the customer sees in the portal can receive replies there,
	// including email threads claimed after the customer signed in.
	const portalReplySurface = Boolean(conversation?.portal_visible) && conversation?.status !== 'spam'
		&& conversation?.channel !== 'internal' && conversation?.source !== 'internal';
	const hasChatSession = Boolean(conversation?.anonymous_id) || hasChatTransport(conversation?.source) || Boolean(conversation?.merge_has_widget);
	const hiddenPortalIntake = conversation?.source === 'portal' && conversation?.channel === 'portal' && !conversation.portal_visible;
  const draftDestination = useReplyDestination(workspaceId, conversationId);
  const destinations = conversation?.provider_destinations ?? [];
  const transports: NonNullable<ReplyDestination['reply_transport']>[] = [...new Set(destinations.map(d => d.provider))];
  if (hasChatSession) transports.unshift('widget');
  else if (!transports.length && portalReplySurface) transports.push('portal');
  const selectedTransport = draftDestination.reply_transport ?? (transports.length === 1 ? transports[0] : undefined);
  const selectedProvider = selectedTransport === 'slack' || selectedTransport === 'telegram' ? selectedTransport : undefined;
  const threads = selectedProvider ? destinations.filter(d => d.provider === selectedProvider) : [];
  const origin = draftDestination.provider_origin_id
    ? threads.find(d => d.id === draftDestination.provider_origin_id)
    : threads.length === 1 ? threads[0] : undefined;
  const originNeeded = !!selectedProvider && threads.length > 0 && !origin;
  const destinationUnavailable = !!selectedTransport && !transports.includes(selectedTransport);
  const needsTransport = !selectedTransport && transports.length > 1;
  const providerChannel = selectedProvider && !destinationUnavailable ? supportChannelLabel(selectedProvider) : undefined;
  const providerConversation = supportChannel(conversation?.channel)?.transport === 'provider' || !!conversation?.merge_has_channel;
  const unavailableProvider = providerConversation && !destinations.length && !hasChatSession && !portalReplySurface;
  const selectedDeliveryMode = useComposerDelivery(workspaceId, conversationId, {
    source: conversation?.source,
    isProviderSource: supportChannel(conversation?.source)?.transport === 'provider',
    portal: portalReplySurface,
    presence: destinations.length ? 'unknown' : presence,
    emailEligible: !emailUnavailableReason,
    active: !editingNote && !inactive && replyMode !== 'note',
    hasDraft: !!useSupportInboxStore.getState().drafts[conversationId]?.trim(),
  });
  const deliveryMode = hiddenPortalIntake && !transports.length ? 'email_only' : selectedDeliveryMode;
  const primaryRecipientUnconfirmed = conversation?.primary_recipient_state === 'unconfirmed' && deliveryMode !== 'chat_only';
  const chatUnavailableReason = unavailableProvider ? 'The original messaging channel is unavailable' : conversation && !hasChatSession && !portalReplySurface && !destinations.length
    ? hiddenPortalIntake ? 'This request is hidden from the portal; reply by email' : 'No chat session available' : undefined;
  const destinationError = destinationUnavailable ? 'The selected channel is unavailable. Choose another channel.'
    : needsTransport ? 'Choose a delivery channel' : originNeeded ? 'Choose a thread for this reply' : chatUnavailableReason;
  const deliveryUnavailableReason = deliveryMode === 'email_only' ? emailUnavailableReason
    : destinationError || (deliveryMode === 'chat_and_email' ? emailUnavailableReason : undefined);
  const widgetTyping = hasChatSession && selectedTransport === 'widget' && deliveryMode !== 'email_only';
  const sendsEmail = deliveryMode !== 'chat_only';
  const recipientsKey = JSON.stringify([
    conversationId,
    emailDelivery?.audience,
    deliveryRecipientEmails,
    conversation?.email_cc,
  ]);
  const [omitted, setOmitted] = useState<{ key: string; values: string[] }>({ key: '', values: [] });
  const excluded = omitted.key === recipientsKey ? omitted.values : [];
  const allCC = normalizeRecipientEmails(conversation?.email_cc ?? [], deliveryRecipientEmails);
  const sampleCopies = allCC.filter((address) => lookupAddress(emailDelivery, address)?.skipped);
  const ccRecipients = allCC.filter((address) => !excluded.includes(address) && !sampleCopies.includes(address));
  const sampleEmailDisabled = !!(emailDelivery?.sample_conversation || requiredSample);
  const blockedAddresses = sendsEmail && !sampleEmailDisabled
    ? [...deliveryRecipientEmails, ...ccRecipients].filter(
        (email) => lookupAddress(emailDelivery, email)?.blocked,
      )
    : [];
  const emailPaused = useEmailPaused();
  const emailBlocked = blockedAddresses.length > 0 || (sendsEmail && (emailPaused || sampleEmailDisabled));


  const { data: members = [] } = useAssignableMembers(workspaceId);
  const { data: shortcuts = [] } = useCannedResponses(workspaceId);
  const createShortcutMutation = useCreateCannedResponse(workspaceId);
  const { mutateAsync: applyMacroAsync } = useApplyMacro(workspaceId);
  const { data: macroTags = [] } = useSupportTags(workspaceId);
  const { data: macroMembers = [] } = useWorkspaceMembers(workspaceId);
  // A macro inserted with text runs its actions once the reply is sent. It
  // stays attached to the conversation's draft and ends when its text is
  // deleted from the reply.
  const pendingEntry = usePendingMacroStore((state) => state.pending[conversationId]);
  const setPendingEntry = usePendingMacroStore((state) => state.setPending);
  const activePendingMacro = pendingEntry ? shortcuts.find((shortcut) => shortcut.id === pendingEntry.macroId) ?? null : null;
  const setPendingMacro = useCallback((shortcut: SupportCannedResponse | null, insertedText = '') => {
    setPendingEntry(conversationId, shortcut ? { macroId: shortcut.id, marker: macroTextMarker(insertedText) } : null);
  }, [conversationId, setPendingEntry]);
  const pendingMacroRef = useRef<{ shortcut: SupportCannedResponse; marker: string } | null>(null);
  useEffect(() => {
    pendingMacroRef.current = activePendingMacro && pendingEntry ? { shortcut: activePendingMacro, marker: pendingEntry.marker } : null;
  }, [activePendingMacro, pendingEntry]);
  const runMacro = useCallback(async (shortcut: SupportCannedResponse) => {
    try {
      const response = await applyMacroAsync({ conversationId, macroId: shortcut.id });
      if (response.result.error) {
        toast.error(`${shortcut.short_code} stopped early`, { description: response.result.error });
      } else {
        toast.success(`${shortcut.short_code} applied`);
      }
    } catch (error) {
      toast.error(`${shortcut.short_code} could not run`, { description: error instanceof Error ? error.message : undefined });
    }
  }, [applyMacroAsync, conversationId]);
  const pendingMacroSummary = activePendingMacro
    ? describeMacroActions(activePendingMacro.actions, {
      tags: new Map(macroTags.map((tag) => [tag.id, tag.name])),
      members: new Map(macroMembers.filter((member) => member.user_id).map((member) => [member.user_id!, member.full_name || member.email || 'a teammate'])),
    })
    : [];
  const updateShortcutMutation = useUpdateCannedResponse(workspaceId);
  const deleteShortcutMutation = useDeleteCannedResponse(workspaceId);

  const draftTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const typingTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const aiAssistedRef = useRef(false);
  const isTypingRef = useRef(false);
  const isNote = !!editingNote || replyMode === 'note';
  const isNoteRef = useRef(isNote);
  isNoteRef.current = isNote;

  const lastTypingSentRef = useRef(0);
  const wsSend = useSupportPresenceStore((s) => s.wsSend);
  const wsConnected = useSupportPresenceStore((s) => s.wsConnected);
  // Link insertion modal
  const [linkModalOpen, setLinkModalOpen] = useState(false);
  const [linkInitial, setLinkInitial] = useState<{ label: string; url: string }>({ label: '', url: '' });

  // Toolbar visibility — show when the editor is focused, or while interacting
  // with the toolbar itself, or when the link modal is open.
  const [editorFocused, setEditorFocused] = useState(false);
  // Expanded grows the same editor in place, so the draft and focus stay put.
  const [expanded, setExpandedState] = useState(false);
  const expandedRef = useRef(false);
  const setExpanded = useCallback((next: boolean) => {
    expandedRef.current = next;
    setExpandedState(next);
  }, []);
  const [previewOpen, setPreviewOpen] = useState(false);
  // Narrow reply boxes fold the divider and clear formatting into More, and
  // show Preview as an icon, so the formatting row does not scroll.
  const [toolbarRowRef, toolbarWidth] = useElementWidth<HTMLDivElement>();
  const compactToolbar = toolbarWidth !== null && toolbarWidth < 640;
  const tightToolbar = toolbarWidth !== null && toolbarWidth < 540;
  // Phone width: Link and the list buttons move into More as well, so the
  // table and More buttons stay in view next to Preview and Send.
  const narrowToolbar = toolbarWidth !== null && toolbarWidth < 440;
  const toolbarHasPointerRef = useRef(false);
  // toolbarHasPointerRef still used by the merged bottom bar to keep editor focus state

  // File attachments
  const { accept, uploadFiles, retryAttachment, removeAttachment, pendingAttachments, setPendingAttachments, attachmentsPending } =
    useSupportComposerAttachments(workspaceId, conversationId, () => editingNote ? restoreAttachmentsFromMessage(editingNote.attachments) : recoveryDraft?.attachments ?? []);
  useEffect(() => {
    if (editingNote) return;
    useSupportInboxStore.getState().setDraftAttachmentCount(conversationId, pendingAttachments.length);
    return () => useSupportInboxStore.getState().setDraftAttachmentCount(conversationId, 0);
  }, [conversationId, pendingAttachments.length, editingNote]);
  const [draftHasContent, setDraftHasContent] = useState(() => !!useSupportInboxStore.getState().drafts[conversationId]?.trim());
  const draftAudience = useDraftMergeRevision(workspaceId, conversationId, editingNote ? undefined : conversation?.merge_revision, draftHasContent || pendingAttachments.length > 0);

  const uploadFilesRef = useRef(uploadFiles);
  uploadFilesRef.current = uploadFiles;

  // Mention state
  const [mentionState, setMentionState] = useState<{
    from: number;
    to: number;
    items: MentionSuggestionItem[];
    selectedIndex: number;
  } | null>(null);
  const mentionStateRef = useRef(mentionState);
  mentionStateRef.current = mentionState;
  const membersRef = useRef(members);
  membersRef.current = members;
  const shortcutsPanelOpenRef = useRef(false);
  const shortcutsPanelRef = useRef<HTMLDivElement | null>(null);
  const shortcutSearchInputRef = useRef<HTMLInputElement | null>(null);
  const panelIndexRef = useRef(0);
  const shortcutOpenRequest = useShortcutComposerStore((s) => s.openRequest);
  const shortcutSeedShortCode = useShortcutComposerStore((s) => s.seedShortCode);
  const shortcutSeedContent = useShortcutComposerStore((s) => s.seedContent);
  const clearShortcutComposerRequest = useShortcutComposerStore((s) => s.clear);
  const handledShortcutOpenRequestRef = useRef(0);
  const [shortcutsPanelOpen, setShortcutsPanelOpen] = useState(false);
  shortcutsPanelOpenRef.current = shortcutsPanelOpen;
  const [manualShortcutQuery, setManualShortcutQuery] = useState('');
  const [shortcutPanelMode, setShortcutPanelMode] = useState<ShortcutPanelMode>('list');
  const shortcutPanelModeRef = useRef(shortcutPanelMode);
  shortcutPanelModeRef.current = shortcutPanelMode;
  const [shortcutForm, setShortcutForm] = useState<ShortcutFormState>(() => emptyShortcutForm());
  const [editingShortcutId, setEditingShortcutId] = useState<string | null>(null);
  const [shortcutDeleteConfirm, setShortcutDeleteConfirm] = useState(false);
  const [shortcutState, setShortcutState] = useState<{
    from: number;
    to: number;
    query: string;
    items: SupportCannedResponse[];
    selectedIndex: number;
  } | null>(null);
  const shortcutStateRef = useRef(shortcutState);
  shortcutStateRef.current = shortcutState;
  const shortcutsRef = useRef(shortcuts);
  shortcutsRef.current = shortcuts;
  const manualShortcuts = useMemo(
    () => manualShortcutQuery.trim() ? filterShortcuts(shortcuts, manualShortcutQuery) : shortcuts,
    [manualShortcutQuery, shortcuts],
  );
  const manualShortcutsRef = useRef(manualShortcuts);
  manualShortcutsRef.current = manualShortcuts;
  const [panelIndex, setPanelIndex] = useState(0);
  panelIndexRef.current = panelIndex;
  const shortcutFormPending = createShortcutMutation.isPending || updateShortcutMutation.isPending || deleteShortcutMutation.isPending;

  const shortcutVariableContext = useMemo(() => ({
    customer: {
      fullName: conversation?.customer_name,
      email: conversation?.customer_email,
    },
    agent: {
      fullName: user?.full_name,
      email: user?.email,
    },
    workspaceName,
    conversationSubject: conversation?.subject,
  }), [conversation?.customer_email, conversation?.customer_name, conversation?.subject, user?.email, user?.full_name, workspaceName]);

  const resolveShortcutContent = useCallback(
    (content: string) => resolveShortcutVariables(content, shortcutVariableContext),
    [shortcutVariableContext],
  );
  const resolveShortcutContentRef = useRef(resolveShortcutContent);
  resolveShortcutContentRef.current = resolveShortcutContent;

  const openShortcutCreate = useCallback((seed?: { seedShortCode?: string; seedContent?: string }) => {
    setShortcutForm(emptyShortcutForm(seed));
    setEditingShortcutId(null);
    setShortcutDeleteConfirm(false);
    setManualShortcutQuery('');
    setShortcutPanelMode('create');
    setShortcutState(null);
    setShortcutsPanelOpen(true);
  }, []);

  const openShortcutEdit = useCallback((shortcut: SupportCannedResponse) => {
    setShortcutForm(shortcutFormFromShortcut(shortcut));
    setEditingShortcutId(shortcut.id);
    setShortcutDeleteConfirm(false);
    setManualShortcutQuery('');
    setShortcutPanelMode('edit');
    setShortcutState(null);
    setShortcutsPanelOpen(true);
  }, []);

  const returnToShortcutList = useCallback(() => {
    setShortcutPanelMode('list');
    setShortcutDeleteConfirm(false);
    setEditingShortcutId(null);
    setShortcutForm(emptyShortcutForm());
    setShortcutsPanelOpen(true);
  }, []);

  const closeShortcutsPanel = useCallback(() => {
    setShortcutsPanelOpen(false);
    setShortcutState(null);
    setShortcutPanelMode('list');
    setManualShortcutQuery('');
    setShortcutDeleteConfirm(false);
  }, []);

  useEffect(() => {
    setPanelIndex(0);
  }, [manualShortcutQuery]);

  useEffect(() => {
    if (!shortcutsPanelOpen || shortcutState || shortcutPanelMode !== 'list') return;
    requestAnimationFrame(() => shortcutSearchInputRef.current?.focus());
  }, [shortcutPanelMode, shortcutState, shortcutsPanelOpen]);

  useEffect(() => {
    if (editingNote || inactive || shortcutOpenRequest === 0) return;
    if (shortcutOpenRequest <= handledShortcutOpenRequestRef.current) return;
    handledShortcutOpenRequestRef.current = shortcutOpenRequest;
    openShortcutCreate({
      seedShortCode: shortcutSeedShortCode,
      seedContent: shortcutSeedContent,
    });
    clearShortcutComposerRequest();
  }, [clearShortcutComposerRequest, openShortcutCreate, shortcutOpenRequest, shortcutSeedContent, shortcutSeedShortCode, editingNote, inactive]);

  const submitShortcutForm = useCallback(async () => {
    const payload = {
      short_code: shortcutForm.shortCode.trim(),
      content: shortcutForm.content.trim(),
      tag: normalizeShortcutFormCategory(shortcutForm),
      actions: compactMacroActions(shortcutForm.actions),
      // Deprecated compatibility for older API processes during rollout.
      // Current backend ignores this field; old backend required it.
      title: shortcutForm.shortCode.trim(),
    };
    if (shortcutPanelMode === 'edit' && editingShortcutId) {
      await updateShortcutMutation.mutateAsync({ responseId: editingShortcutId, payload });
      toast.success('Shortcut updated');
    } else {
      await createShortcutMutation.mutateAsync(payload);
      toast.success('Shortcut created');
    }
    returnToShortcutList();
  }, [createShortcutMutation, editingShortcutId, returnToShortcutList, shortcutForm, shortcutPanelMode, updateShortcutMutation]);

  const deleteEditingShortcut = useCallback(async () => {
    if (!editingShortcutId) return;
    await deleteShortcutMutation.mutateAsync(editingShortcutId);
    toast.success('Shortcut deleted');
    returnToShortcutList();
  }, [deleteShortcutMutation, editingShortcutId, returnToShortcutList]);

  // Typing indicator
  const sendTyping = useCallback((typing: boolean, typingContent?: string) => {
    if (!wsSend || !wsConnected || (typing && (isNoteRef.current || inactive || !widgetTyping))) return;
    if (!typing && typingTimerRef.current) {
      clearTimeout(typingTimerRef.current);
      typingTimerRef.current = null;
    }
    if (!typing) {
      isTypingRef.current = false;
      wsSend('support:typing:stop', { conversation_id: conversationId });
      return;
    }
    const now = Date.now();
    if (isTypingRef.current && now - lastTypingSentRef.current < 300) return;
    const eventType = isTypingRef.current ? 'support:typing:update' : 'support:typing:start';
    isTypingRef.current = true;
    lastTypingSentRef.current = now;
    wsSend(eventType, {
      conversation_id: conversationId,
      content: typingContent ?? '',
    });
  }, [conversationId, widgetTyping, wsSend, wsConnected, inactive]);

  useEffect(() => {
    if (inactive || isNote || !widgetTyping) sendTyping(false);
  }, [widgetTyping, inactive, isNote, sendTyping]);

  const handleTyping = useCallback((typingContent: string) => {
    if (!isNoteRef.current && !inactive && deliveryMode !== 'email_only' && selectedTransport &&
        !draftDestination.reply_transport && (!selectedProvider || origin)) {
      saveReplyDestination(workspaceId, conversationId, { reply_transport: selectedTransport, provider_origin_id: origin?.id });
    }
    if (!widgetTyping) return;
    sendTyping(true, typingContent);
    if (typingTimerRef.current) clearTimeout(typingTimerRef.current);
    typingTimerRef.current = setTimeout(() => sendTyping(false), 5000);
  }, [conversationId, deliveryMode, draftDestination.reply_transport, inactive, origin, selectedProvider, selectedTransport, sendTyping, widgetTyping, workspaceId]);

  // Clean up typing indicator on unmount or conversation change
  useEffect(() => {
    return () => {
      if (typingTimerRef.current) clearTimeout(typingTimerRef.current);
      if (isTypingRef.current && wsSend) {
        isTypingRef.current = false;
        wsSend('support:typing:stop', { conversation_id: conversationId });
      }
    };
  }, [conversationId, wsSend]);

  const handleSendRef = useRef<() => void>(() => {});

  const extensions = useMemo(() => [
    ...createSupportComposerExtensions(),
    Placeholder.configure({
      placeholder: () => isNoteRef.current ? 'Add an internal note... (@ to mention)' : 'Write a reply... (@ to mention)',
    }),
    MentionHighlight.configure({
      validHandles: () => {
        const handles = new Set<string>();
        for (const m of membersRef.current) {
          const handle = getMemberMentionHandle(m);
          if (handle) handles.add(handle.toLowerCase());
        }
        return handles;
      },
    }),
  ], []);

  const initialNoteMarkdown = useRef<string | null>(null);
  const [noteTextChanged, setNoteTextChanged] = useState(false);
  const editor = useEditor({
    content: editingNote?.content ?? useSupportInboxStore.getState().drafts[conversationId] ?? '',
    extensions,
    editorProps: {
      attributes: {
        class: 'rich-text-soft prose prose-sm dark:prose-invert max-w-none focus:outline-none min-h-[var(--reply-editor-min-h,40px)] max-h-[var(--reply-editor-max-h,160px)] overflow-y-auto text-body transition-[min-height,max-height] duration-[250ms] ease-out motion-reduce:transition-none',
      },
      handleKeyDown: (_view, event) => {
        const currentShortcut = shortcutStateRef.current;
        if (currentShortcut && shortcutPanelModeRef.current === 'list') {
          if (event.key === 'ArrowDown' && currentShortcut.items.length > 0) {
            event.preventDefault();
            setShortcutState({
              ...currentShortcut,
              selectedIndex: (currentShortcut.selectedIndex + 1) % currentShortcut.items.length,
            });
            return true;
          }
          if (event.key === 'ArrowUp' && currentShortcut.items.length > 0) {
            event.preventDefault();
            setShortcutState({
              ...currentShortcut,
              selectedIndex:
                (currentShortcut.selectedIndex - 1 + currentShortcut.items.length) %
                currentShortcut.items.length,
            });
            return true;
          }
          if ((event.key === 'Enter' || event.key === 'Tab') && currentShortcut.items.length > 0) {
            const selected = currentShortcut.items[currentShortcut.selectedIndex];
            if (!selected || !editorRef.current) return false;
            event.preventDefault();
            editorRef.current
              .chain()
              .focus()
              .insertContentAt(
                { from: currentShortcut.from, to: currentShortcut.to },
                resolveShortcutContentRef.current(selected.content),
              )
              .run();
            setShortcutState(null);
            setShortcutsPanelOpen(false);
            return true;
          }
          if (event.key === 'Escape') {
            event.preventDefault();
            closeShortcutsPanel();
            return true;
          }
        }

        // Browse-mode keyboard nav (panel opened via toolbar, no `!` query)
        if (!currentShortcut && shortcutPanelModeRef.current === 'list' && shortcutsPanelOpenRef.current && manualShortcutsRef.current.length > 0) {
          const items = manualShortcutsRef.current;
          if (event.key === 'ArrowDown') {
            event.preventDefault();
            setPanelIndex((idx) => (idx + 1) % items.length);
            return true;
          }
          if (event.key === 'ArrowUp') {
            event.preventDefault();
            setPanelIndex((idx) => (idx - 1 + items.length) % items.length);
            return true;
          }
          if (event.key === 'Enter') {
            const selected = items[panelIndexRef.current];
            if (!selected || !editorRef.current) return false;
            event.preventDefault();
            editorRef.current.chain().focus().insertContent(resolveShortcutContentRef.current(selected.content)).run();
            setShortcutsPanelOpen(false);
            return true;
          }
          if (event.key === 'Escape') {
            event.preventDefault();
            closeShortcutsPanel();
            return true;
          }
        }

        const currentMention = mentionStateRef.current;
        if (currentMention && currentMention.items.length > 0) {
          if (event.key === 'ArrowDown') {
            event.preventDefault();
            setMentionState({
              ...currentMention,
              selectedIndex: (currentMention.selectedIndex + 1) % currentMention.items.length,
            });
            return true;
          }
          if (event.key === 'ArrowUp') {
            event.preventDefault();
            setMentionState({
              ...currentMention,
              selectedIndex:
                (currentMention.selectedIndex - 1 + currentMention.items.length) %
                currentMention.items.length,
            });
            return true;
          }
          if (event.key === 'Enter' || event.key === 'Tab') {
            const selected = currentMention.items[currentMention.selectedIndex];
            if (!selected || !editorRef.current) return false;
            event.preventDefault();
            editorRef.current
              .chain()
              .focus()
              .insertContentAt(
                { from: currentMention.from, to: currentMention.to },
                `@${selected.handle} `,
              )
              .run();
            setMentionState(null);
            return true;
          }
          if (event.key === 'Escape') {
            event.preventDefault();
            setMentionState(null);
            return true;
          }
        }

        // Ctrl/Cmd+Enter to submit
        if (event.key === 'Enter' && (event.ctrlKey || event.metaKey)) {
          event.preventDefault();
          handleSendRef.current();
          return true;
        }

        // Shift+Enter — auto-link the trailing URL token, then insert a hard break
        if (event.key === 'Enter' && event.shiftKey && !event.ctrlKey && !event.metaKey) {
          const ed = editorRef.current;
          const found = findBareUrlBeforeCaret(ed);
          if (ed && found) {
            event.preventDefault();
            ed.chain()
              .focus()
              .setTextSelection({ from: found.from, to: found.to })
              .setLink({ href: found.href })
              .setTextSelection(found.to)
              .unsetMark('link')
              .setHardBreak()
              .run();
            return true;
          }
        }

        return false;
      },
      handlePaste: (_view, event) => {
        const imageFiles = getClipboardImageFiles(event.clipboardData);
        if (imageFiles.length === 0) return false;
        event.preventDefault();
        void uploadFilesRef.current(imageFiles);
        return true;
      },
    },
    onUpdate: ({ editor: ed }) => {
      const text = ed.getText();
      setDraftHasContent(!!text.trim());
      const markdown = getEditorMarkdown(ed);
      if (editingNote) setNoteTextChanged(markdown.trim() !== initialNoteMarkdown.current);

      // Debounce draft save (markdown so formatting persists across reloads)
      if (draftTimerRef.current) clearTimeout(draftTimerRef.current);
      if (!editingNote) draftTimerRef.current = setTimeout(() => {
        draftTimerRef.current = null;
        setDraft(conversationId, markdown);
      }, 500);

      // Typing indicator (plain text preview is enough)
      if (!editingNote) text.trim() ? handleTyping(text) : sendTyping(false);

      // Mention detection
      const mention = detectMentions(ed, membersRef.current);
      setMentionState(mention);
      const shortcut = detectShortcuts(ed, shortcutsRef.current);
      setShortcutState(shortcut);
      setShortcutsPanelOpen(!!shortcut);

      // Auto-switch to note mode when mention detected in reply mode
      if (!editingNote && mention && useSupportInboxStore.getState().replyMode === 'reply') {
        setReplyMode('note');
      }
    },
    onBlur: () => {
      window.setTimeout(() => {
        const active = document.activeElement;
        if (
          active &&
          (shortcutsPanelRef.current?.contains(active) || isShortcutPanelPortalTarget(active))
        ) return;
        setMentionState(null);
        closeShortcutsPanel();
      }, 0);
    },
  });

  if (editingNote && editor && initialNoteMarkdown.current === null) initialNoteMarkdown.current = getEditorMarkdown(editor).trim();
  const editAttachmentsRef = useRef(pendingAttachments);
  editAttachmentsRef.current = pendingAttachments;
  useEffect(() => () => {
    if (!editingNote) return;
    editAttachmentsRef.current.forEach(attachment => {
      if (attachment.previewObjectUrl && attachment.previewUrl) URL.revokeObjectURL(attachment.previewUrl);
    });
  }, [editingNote]);
  useEffect(() => {
    if (editingNote && editor) editor.setEditable(!updateNoteMutation.isPending);
  }, [editor, editingNote, updateNoteMutation.isPending]);

  const editorRef = useRef(editor);
  editorRef.current = editor;
  useShrinkOnEscape(expanded, {
    getRoot: () => (editorRef.current && !editorRef.current.isDestroyed ? editorRef.current.view.dom : null),
    onShrink: () => setExpanded(false),
    isBusy: () => !!shortcutStateRef.current || !!mentionStateRef.current || shortcutsPanelOpenRef.current,
  });
  const { isRewriting, runRewrite } = useComposerRewrite(editor, `${workspaceId}:${conversationId}`);

  useAppRefreshGuard(() => {
    if (!editor) return null;
    if (sendMutation.isPending || updateNoteMutation.isPending) return 'Wait for your message to finish saving before refreshing.';
    if (isRewriting) return 'Wait for the rewrite to finish before refreshing.';
    if (editingNote) return 'Save or cancel your note edit before refreshing.';
    if (draftTimerRef.current) clearTimeout(draftTimerRef.current);
    draftTimerRef.current = null;
    const markdown = getEditorMarkdown(editor);
    setDraft(conversationId, markdown);
    if (!flushSupportDrafts()) return 'Your reply draft could not be saved. Copy it before refreshing.';
    if (attachmentsPending) return 'Finish uploading or remove unfinished attachments before refreshing.';
    if (markdown.trim() || pendingAttachments.length) saveSupportRecoveryDraft(workspaceId, conversationId, { mode: replyMode, attachments: pendingAttachments });
    else clearSupportRecoveryDraft(workspaceId, conversationId);
    return null;
  });

  const insertShortcut = useCallback((shortcut: SupportCannedResponse, range?: { from: number; to: number }) => {
    const ed = editorRef.current;
    if (!ed) return;
    const macro = hasMacroActions(shortcut.actions);
    if (macro && !shortcut.content.trim()) {
      if (range) ed.chain().focus().deleteRange(range).run();
      closeShortcutsPanel();
      // Editing a note changes only its text.
      if (editingNote) {
        toast.info(`${shortcut.short_code} has only actions; use it from the reply box.`);
        return;
      }
      // Action-only macros run straight away.
      void runMacro(shortcut);
      return;
    }
    const content = resolveShortcutContent(shortcut.content);
    if (macro && !editingNote) setPendingMacro(shortcut, content);
    const chain = ed.chain().focus();
    if (range) {
      chain.insertContentAt(range, content).run();
    } else {
      chain.insertContent(content).run();
    }
    closeShortcutsPanel();
  }, [closeShortcutsPanel, editingNote, resolveShortcutContent, runMacro, setPendingMacro]);

  // Backup event handlers for TipTap v3 compatibility
  // Close the shortcuts panel when the user clicks anywhere outside both
  // the panel and the editor. Editor blur alone isn't reliable across all
  // focus-stealing surfaces, so we listen at the document level while open.
  useEffect(() => {
    if (!shortcutsPanelOpen && !shortcutState) return;
    const onPointerDown = (event: PointerEvent) => {
      const target = event.target as Node | null;
      if (!target) return;
      if (shortcutsPanelRef.current?.contains(target)) return;
      if (isShortcutPanelPortalTarget(target)) return;
      // When the panel is `!`-triggered (shortcutState active), keep it open
      // while the user is still typing in the editor. When it's manually
      // opened from the Shortcuts button (no shortcutState), clicking back
      // into the editor should dismiss it like any other outside click.
      if (shortcutState) {
        const editorEl = editor?.view?.dom;
        if (editorEl && editorEl.contains(target)) return;
      }
      closeShortcutsPanel();
    };
    document.addEventListener('pointerdown', onPointerDown, true);
    return () => document.removeEventListener('pointerdown', onPointerDown, true);
  }, [closeShortcutsPanel, shortcutsPanelOpen, shortcutState, editor]);

  useEffect(() => {
    if (!editor) return;

    const handleUpdate = () => {
      const text = editor.getText();
      const markdown = getEditorMarkdown(editor);
      if (draftTimerRef.current) clearTimeout(draftTimerRef.current);
      if (!editingNote) draftTimerRef.current = setTimeout(() => {
        draftTimerRef.current = null;
        setDraft(conversationId, markdown);
      }, 500);
      if (!editingNote) text.trim() ? handleTyping(text) : sendTyping(false);
      const mention = detectMentions(editor, membersRef.current);
      setMentionState(mention);
      const shortcut = detectShortcuts(editor, shortcutsRef.current);
      setShortcutState(shortcut);
      setShortcutsPanelOpen(!!shortcut);
      if (!editingNote && mention && useSupportInboxStore.getState().replyMode === 'reply') {
        setReplyMode('note');
      }
    };
    const handleBlur = () => {
      // Defer so that clicking a toolbar button (which steals focus briefly)
      // doesn't immediately collapse the toolbar.
      setTimeout(() => {
        const active = document.activeElement;
        if (
          !active ||
          (
            !shortcutsPanelRef.current?.contains(active) &&
            !isShortcutPanelPortalTarget(active)
          )
        ) {
          setMentionState(null);
          closeShortcutsPanel();
        }
        if (!toolbarHasPointerRef.current) {
          setEditorFocused(false);
        }
      }, 0);
    };
    const handleFocus = () => setEditorFocused(true);

    editor.on('update', handleUpdate);
    editor.on('blur', handleBlur);
    editor.on('focus', handleFocus);

    return () => {
      editor.off('update', handleUpdate);
      editor.off('blur', handleBlur);
      editor.off('focus', handleFocus);
    };
  }, [closeShortcutsPanel, editor, conversationId, handleTyping, sendTyping, setDraft, setReplyMode, editingNote]);

  // Load draft when switching conversations
  useEffect(() => {
    if (!editor) return;
    if (editingNote) { editor.commands.focus('end'); return; }
    const saved = useSupportInboxStore.getState().drafts[conversationId] ?? '';
    setDraftHasContent(!!saved.trim());
    if (saved) {
      // Markdown extension parses markdown when content is a string
      editor.commands.setContent(saved, { emitUpdate: false });
    } else {
      editor.commands.clearContent(false);
    }
    return () => {
      if (draftTimerRef.current) {
        clearTimeout(draftTimerRef.current);
        draftTimerRef.current = null;
        // A thread switch unmounts this editor immediately. Preserve typing
        // that has not reached the debounced store write yet.
        setDraft(conversationId, getEditorMarkdown(editor));
      }
    };
  }, [conversationId, editor, setDraft, editingNote]);

  useEffect(() => {
    if (!editor) return;
    if (editingNote || inactive) return;
    const handleRestoreDraft = (event: Event) => {
      const detail = (event as CustomEvent<{
        conversationId?: string;
        pendingSend?: boolean;
        restored?: boolean;
        markdown?: string;
        attachments?: SupportAttachmentPayload[];
        deliveryMode?: SupportReplyDeliveryMode;
        destination?: ReplyDestination;
      }>).detail;
      if (detail?.conversationId !== conversationId) return;
      if (detail.pendingSend && (getEditorMarkdown(editor).trim() || pendingAttachments.length>0)) return;
      detail.restored=true;
      const markdown = detail.markdown ?? '';
      if (draftTimerRef.current) {
        clearTimeout(draftTimerRef.current);
        draftTimerRef.current = null;
      }
      sendTyping(false);
      setReplyMode('reply');
      saveReplyDestination(workspaceId, conversationId, detail.destination);
      restoreReplyDelivery(workspaceId, conversationId, isReplyDeliveryMode(detail.deliveryMode) ? detail.deliveryMode : undefined);
      setDraft(conversationId, markdown);
      setDraftHasContent(!!markdown.trim());
      setPendingAttachments((current) => {
        current.forEach((attachment) => {
          if (attachment.previewUrl && attachment.previewObjectUrl) URL.revokeObjectURL(attachment.previewUrl);
        });
        return restoreAttachmentsFromMessage(detail.attachments);
      });
      // Restoring an email-only draft must not broadcast its body through the
      // previous chat-mode typing handler before React updates the callbacks.
      editor.commands.setContent(markdown, { emitUpdate: false });
      editor.commands.focus('end');
    };
    window.addEventListener(RESTORE_SUPPORT_DRAFT_EVENT, handleRestoreDraft);
    return () => window.removeEventListener(RESTORE_SUPPORT_DRAFT_EVENT, handleRestoreDraft);
  }, [workspaceId, conversationId, editor, sendTyping, setDraft, setReplyMode, pendingAttachments.length, editingNote, inactive]);

  // Deleting a macro's text from the reply drops its actions.
  useEffect(() => {
    if (!editor || inactive || editingNote) return;
    const handleUpdate = () => {
      const pending = pendingMacroRef.current;
      if (pending && !macroTextPresent(editor.getText(), pending.marker)) setPendingMacro(null);
    };
    editor.on('update', handleUpdate);
    return () => {
      editor.off('update', handleUpdate);
    };
  }, [editingNote, editor, inactive, setPendingMacro]);

  // R starts a reply and N an internal note.
  useEffect(() => {
    if (!editor || inactive || editingNote) return;
    return onSupportShortcut((detail) => {
      if ((detail.action !== 'reply' && detail.action !== 'note') || detail.conversationId !== conversationId || !editor.isEditable) return;
      detail.handled = true;
      setReplyMode(detail.action);
      requestAnimationFrame(() => editor.commands.focus('end'));
    });
  }, [conversationId, editingNote, editor, inactive, setReplyMode]);

  // Force placeholder redecoration when mode changes
  useEffect(() => {
    if (editor && editor.isEmpty) {
      editor.view.dispatch(editor.state.tr);
    }
  }, [editor, isNote]);

  const outgoingTranslation = useOutgoingSupportTranslation(workspaceId, conversationId);

  const translatedSendRef = useRef<{ fingerprint: string; id: string } | null>(null);

  const sendReply = useCallback(async (sendOriginal = false) => {
    if (editingNote || inactive || !editor || !editor.isEditable || attachmentsPending || draftAudience.changed) return;
    const markdown = getEditorMarkdown(editor).trim();
    const sentText = editor.getText();
    const doneAttachments = pendingAttachments.filter((a) => a.status === 'done' && a.attachmentId);
    if ((!markdown && doneAttachments.length === 0) || sendMutation.isPending) return;

    if (typingTimerRef.current) clearTimeout(typingTimerRef.current);
    if (draftTimerRef.current) clearTimeout(draftTimerRef.current);
    sendTyping(false);

    const attachmentIds = doneAttachments.map((a) => a.attachmentId!);
    const isInternal = useSupportInboxStore.getState().replyMode === 'note';

    if (!isInternal && emailBlocked) return;

    // Freeze the submitted intent in the shared draft so a presence update in
    // either mounted composer cannot change the destination of a failed retry.
    const destination: ReplyDestination = deliveryMode === 'email_only' ? {} : {
      reply_transport: selectedTransport,
      ...(origin ? { provider_origin_id: origin.id } : {}),
    };
    if (!isInternal) {
      saveReplyDestination(workspaceId, conversationId, destination);
      restoreReplyDelivery(workspaceId, conversationId, deliveryMode);
    }
    const fingerprint = JSON.stringify([
      conversationId,
      markdown,
      outgoingTranslation.language,
      attachmentIds,
      deliveryMode,
      selectedTransport,
      origin?.id,
      ccRecipients,
      excluded,
      emailDelivery?.audience,
    ]);
    if (translatedSendRef.current?.fingerprint !== fingerprint) translatedSendRef.current = { fingerprint, id: crypto.randomUUID() };
    const translating = !sendOriginal && !isInternal && outgoingTranslation.enabled && !!markdown;
    if (translating) editor.setEditable(false);
    try {
      await sendMutation.mutateAsync({
        content: markdown || ' ',
        expected_merge_revision: draftAudience.revision,
        ...(!sendOriginal && !isInternal && outgoingTranslation.enabled && markdown ? {
          auto_translate: true,
          translation_target_language: outgoingTranslation.language,
        } : {}),
        ...(!isInternal ? { client_message_id: translatedSendRef.current!.id, ...(sendOriginal ? { send_original: true } : {}) } : {}),
        is_internal: isInternal,
        ...(!isInternal && aiAssistedRef.current ? { ai_assisted: true } : {}),
        ...(!isInternal ? { delivery_mode: deliveryMode, ...destination, channels: replyDeliveryChannels(deliveryMode) } : {}),
        ...(!isInternal && sendsEmail ? {expected_audience:emailDelivery?.audience,...(excluded.length?{excluded_emails:excluded}:{})} : {}),
        ...(!isInternal && sendsEmail && ccRecipients.length > 0 ? { cc_emails: ccRecipients } : {}),
        ...(attachmentIds.length > 0 ? { attachment_ids: attachmentIds } : {}),
      });
    } catch (error) {
      if (error instanceof SupportTranslationSendError) setTranslationFailureConversation(conversationId);
      // Keep the draft and retry identity; no automatic original send.
      return;
    } finally {
      if (translating && !editor.isDestroyed) editor.setEditable(true);
    }

    setTranslationFailureConversation(null);
    // Clean up preview URLs
    pendingAttachments.forEach((a) => { if (a.previewUrl && a.previewObjectUrl) URL.revokeObjectURL(a.previewUrl); });
    setPendingAttachments([]);
		aiAssistedRef.current = false;
    editor.commands.clearContent();
    setExpanded(false);
    translatedSendRef.current = null;
    if (!isInternal) setOmitted({ key: '', values: [] });
    clearDraft(conversationId);
    clearSupportRecoveryDraft(workspaceId, conversationId);
    if (!isInternal) {
      clearReplyDeliveryDraft(workspaceId, conversationId);
    }
    editor.commands.focus();
    // The macro runs with the public reply that carries its text.
    const macro = pendingMacroRef.current;
    if (macro && !isInternal) {
      setPendingMacro(null);
      if (macroTextPresent(sentText, macro.marker)) void runMacro(macro.shortcut);
    }
  }, [excluded,emailBlocked,sendsEmail,emailDelivery?.audience,runMacro, setPendingMacro, editingNote, inactive, draftAudience.changed, draftAudience.revision, outgoingTranslation, attachmentsPending, clearDraft, ccRecipients, conversationId, editor, deliveryMode, selectedTransport, origin, pendingAttachments, workspaceId, sendMutation, sendTyping]);

  const handleSend = useCallback(async (sendOriginal = false) => {
    if (inactive || !editor || !editor.isEditable || attachmentsPending || updateNoteMutation.isPending) return;
    if (editingNote) {
      const markdown = getEditorMarkdown(editor).trim();
      const attachmentIDs = pendingAttachments.filter(a => a.status === 'done' && a.attachmentId).map(a => a.attachmentId!);
      if (!markdown && !attachmentIDs.length) return;
      if (markdown === initialNoteMarkdown.current && JSON.stringify([...attachmentIDs].sort()) === JSON.stringify((editingNote.attachments ?? []).map(a => a.id).sort())) return;
      try {
        await updateNoteMutation.mutateAsync({ messageId: editingNote.id, payload: {
          content: markdown, attachment_ids: attachmentIDs, expected_updated_at: editingNote.updated_at,
        } });
        onFinishEdit?.(editingNote.id);
      } catch { /* The mutation displays the error; keep the edit available. */ }
      return;
    }
    const markdown = getEditorMarkdown(editor).trim();
    const hasUploadedAttachments = pendingAttachments.some((a) => a.status === 'done' && a.attachmentId);
    if ((!markdown && !hasUploadedAttachments) || sendMutation.isPending) return;

    if (!isNote && deliveryUnavailableReason) {
      toast.error(deliveryUnavailableReason);
      return;
    }

    if (!isNote && primaryRecipientUnconfirmed) {
      toast.error('Confirm the primary recipient before sending');
      return;
    }

    await sendReply(sendOriginal);
  }, [attachmentsPending, deliveryUnavailableReason, editor, isNote, pendingAttachments, primaryRecipientUnconfirmed, sendMutation.isPending, sendReply, editingNote, inactive, updateNoteMutation, onFinishEdit]);

  const handleRewrite = useCallback(async (operation: SupportAIRewriteOperation) => {
    if (!editor || sendMutation.isPending) return;
    const content = getEditorMarkdown(editor).trim();
    if (!content) return;

    try {
      const applied = await runRewrite(async () => {
        closeShortcutsPanel();
        setMentionState(null);
        sendTyping(false);
        const rewritten = await rewriteMutation.mutateAsync({ content, operation });
        return rewritten.content;
      });
      if (applied) {
        editor.commands.focus('end');
        aiAssistedRef.current = true;
      }
    } catch (error) {
      const reason = getUpgradeRequiredReason(error);
      if (reason) onUpgradeRequired?.(reason);
    }
  }, [closeShortcutsPanel, editor, onUpgradeRequired, rewriteMutation, runRewrite, sendMutation.isPending, sendTyping]);

  const confirmCurrentPrimary = useCallback(async () => {
    if (!conversation) return;
    await updateEmailRecipients.mutateAsync({
      conversationId: conversation.id,
      payload: {
        confirm_primary: true,
        cc_emails: normalizeRecipientEmails(conversation.email_cc ?? [], [conversation.customer_email ?? '']),
      },
    });
    toast.success('Primary recipient confirmed');
  }, [conversation, updateEmailRecipients]);

  const makeSuggestedPrimary = useCallback(async () => {
    if (!conversation?.suggested_primary_recipient_email) return;
    await updateEmailRecipients.mutateAsync({
      conversationId: conversation.id,
      payload: {
        primary_recipient_email: conversation.suggested_primary_recipient_email,
        primary_recipient_name: conversation.suggested_primary_recipient_name ?? undefined,
        confirm_primary: true,
      },
    });
    toast.success('Primary recipient updated');
  }, [conversation, updateEmailRecipients]);

  handleSendRef.current = handleSend;

  const openLinkModal = useCallback(() => {
    if (!editor) return;
    const attrs = editor.getAttributes('link') as { href?: string };
    const { from, to, empty } = editor.state.selection;
    let initialLabel = '';
    if (editor.isActive('link')) {
      // Expand selection to entire link mark range
      editor.chain().focus().extendMarkRange('link').run();
      const expanded = editor.state.selection;
      initialLabel = editor.state.doc.textBetween(expanded.from, expanded.to, ' ');
    } else if (!empty) {
      initialLabel = editor.state.doc.textBetween(from, to, ' ');
    }
    setLinkInitial({ label: initialLabel, url: attrs.href ?? '' });
    setLinkModalOpen(true);
  }, [editor]);

  const handleLinkInsert = useCallback((label: string, url: string) => {
    if (!editor) return;
    const chain = editor.chain().focus();
    if (editor.isActive('link')) {
      chain.extendMarkRange('link').unsetLink().run();
    }
    const { from, to, empty } = editor.state.selection;
    if (empty) {
      editor.chain().focus()
        .insertContent({ type: 'text', text: label, marks: [{ type: 'link', attrs: { href: url } }] })
        .run();
    } else {
      editor.chain().focus()
        .insertContentAt({ from, to }, { type: 'text', text: label, marks: [{ type: 'link', attrs: { href: url } }] })
        .run();
    }
  }, [editor]);

  const handleLinkRemove = useCallback(() => {
    if (!editor) return;
    editor.chain().focus().extendMarkRange('link').unsetLink().run();
  }, [editor]);

  if (!editor) return <ReplyComposerLoading />;

  const noteChanged = !editingNote || noteTextChanged
    || JSON.stringify(pendingAttachments.map(a => a.attachmentId).sort()) !== JSON.stringify((editingNote.attachments ?? []).map(a => a.id).sort());
  const content = editor.getText();
  const hasContent = content.trim().length > 0;
  const showThreadPicker = deliveryMode !== 'email_only' && (threads.length > 1 || originNeeded);
  const showProviderNotice = deliveryMode !== 'email_only' && !!providerChannel;
  const recipient = origin && replyThreadLabel(origin);
  const replyNotice = providerChannel ? `Reply on ${providerChannel}` : 'Reply';
  const deliveryNoticeError = originNeeded && deliveryMode !== 'email_only' ? undefined : deliveryUnavailableReason;
  const sendLabel = editingNote ? (updateNoteMutation.isPending ? 'Saving…' : 'Save changes')
    : isNote ? 'Add Note' : primaryRecipientUnconfirmed ? 'Confirm recipient' : sendMutation.isPending ? 'Sending…' : 'Send';
  const showDeliveryNotice = showThreadPicker || hasContent || pendingAttachments.length > 0;
  const suggestedPrimaryEmail = conversation?.suggested_primary_recipient_email?.trim() || '';
  const canUseAITools = hasContent && !isRewriting && !sendMutation.isPending;
  const chatGoesToProvider = selectedTransport === 'slack' || selectedTransport === 'telegram';
  // Slack and Telegram have no tables; email and the chat widget do.
  const tableAllowed = isNote || deliveryMode === 'email_only' || !chatGoesToProvider;
  const doneAttachments = pendingAttachments.filter((attachment) => attachment.status === 'done' && attachment.attachmentId);
  const canPreview = !isNote && !editingNote && (deliveryMode !== 'chat_only' || !chatGoesToProvider);
  const hasPreviewContent = hasContent || doneAttachments.length > 0;
  const aiTools: Array<{ operation: SupportAIRewriteOperation; label: string; icon: typeof ArrowUpDownIcon }> = [
    { operation: 'expand', label: 'Expand', icon: ArrowUpDownIcon },
    { operation: 'rephrase', label: 'Rephrase', icon: ArrowReloadHorizontalIcon },
    { operation: 'fix_grammar', label: 'Fix grammar', icon: TickDouble01Icon },
    { operation: 'more_friendly', label: 'More friendly', icon: SmileIcon },
    { operation: 'more_formal', label: 'More formal', icon: Briefcase01Icon },
  ];

  return (
    <div
      data-support-reply-composer
      aria-busy={isRewriting || updateNoteMutation.isPending}
      className={cn(
        'relative mx-3 mb-4 min-h-[146px] shrink-0 rounded-xl border border-border bg-card transition-colors',
        editorFocused && (
          isNote
            ? 'border-amber-400 dark:border-amber-500'
            : 'border-blue-500 dark:border-blue-400'
        ),
        isNote && 'bg-amber-50/50 dark:bg-amber-950/10'
      )}
    >
      {isRewriting && (
        <div className="absolute inset-0 z-[60] flex items-center justify-center rounded-xl bg-background/75">
          <div role="status" className="flex items-center gap-2 rounded-full border bg-background px-4 py-2 text-sm shadow-sm">
            <Loading01Icon aria-hidden="true" className="h-4 w-4 animate-spin" />
            Rewriting draft…
          </div>
        </div>
      )}
      <div inert={isRewriting || updateNoteMutation.isPending}>
      {!editingNote && draftAudience.changed && <div role="alert" className="flex items-center justify-between gap-3 border-b px-3 py-2 text-xs"><span>The conversation changed. Review who will receive this draft.</span><Button variant="outline" size="sm" onClick={draftAudience.acknowledge}>Use current recipients</Button></div>}
      {primaryRecipientUnconfirmed && !isNote && (
        <div className="flex flex-col gap-2 rounded-t-xl border-b border-amber-200 bg-amber-50 px-4 py-3 text-xs text-amber-900 dark:border-[oklch(0.38_0.07_75)] dark:bg-[oklch(0.25_0.03_75)] dark:text-amber-100">
          <div className="flex items-start gap-2">
            <Mail01Icon className="mt-0.5 h-3.5 w-3.5 shrink-0" />
            <p className="min-w-0">Support was copied on this email. Confirm who replies should go to before sending.</p>
          </div>
          <div className="flex flex-wrap gap-2 pl-5">
            {suggestedPrimaryEmail ? (
              <Button
                type="button"
                size="sm"
                className="h-7 rounded-full px-3 text-xs"
                disabled={updateEmailRecipients.isPending}
                onClick={() => { void makeSuggestedPrimary(); }}
              >
                Make {suggestedPrimaryEmail} primary
              </Button>
            ) : null}
            {primaryRecipientEmail ? (
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="h-7 rounded-full bg-background/80 px-3 text-xs"
                disabled={updateEmailRecipients.isPending}
                onClick={() => { void confirmCurrentPrimary(); }}
              >
                Keep {primaryRecipientEmail} primary
              </Button>
            ) : null}
          </div>
        </div>
      )}

      {/* Rises into view once a reply is started. The grid-rows trick grows
          its height without measuring, so the composer's top edge lifts. */}
      {!isNote && (sendsEmail || showProviderNotice || showThreadPicker || unavailableProvider) && (
        <div
          className={cn(
            'grid transition-[grid-template-rows,opacity] duration-700 ease-in-out motion-reduce:transition-none',
            showDeliveryNotice ? 'grid-rows-[1fr] opacity-100' : 'grid-rows-[0fr] opacity-0',
          )}
          aria-hidden={!showDeliveryNotice}
          inert={!showDeliveryNotice}
          data-support-delivery-notice
        >
          <div className="min-h-0 overflow-hidden">
            <div
              className={cn(
                'space-y-2 border-b border-border/20 px-4 py-2.5 text-xs text-muted-foreground transition-transform duration-700 ease-in-out motion-reduce:transition-none',
                showDeliveryNotice ? 'translate-y-0' : 'translate-y-3',
              )}
            >
              {showThreadPicker ? (
                <div className="flex min-w-0 items-center gap-1">
                  <span className="shrink-0">{replyNotice} to</span>
                  <QuietSelect
                    label="Reply thread"
                    placeholder="Choose thread"
                    value={origin?.id ?? ''}
                    onChange={id => {
                      const thread = destinations.find(d => d.id === id);
                      if (thread) saveReplyDestination(workspaceId, conversationId, { reply_transport: thread.provider, provider_origin_id: id });
                    }}
                    options={threads.map(d => ({ value: d.id, label: `${!selectedProvider ? supportChannelLabel(d.provider) + ' · ' : ''}${replyThreadLabel(d) || 'Direct message'} · Conversation ${d.display_id}` }))}
                  />
                </div>
              ) : showProviderNotice && (
                <p className="flex min-w-0 items-baseline gap-1" aria-live="polite">
                  <span className="shrink-0">{replyNotice}{recipient && ' to'}</span>{' '}
                  {recipient && <span className="truncate font-medium text-foreground" title={recipient}>{recipient}</span>}
                </p>
              )}
              {sendsEmail && !sampleEmailDisabled && (
                <div className="@container flex min-w-0 flex-wrap items-baseline gap-x-2 gap-y-1">
                  <p className="flex min-w-0 items-center gap-1 whitespace-nowrap" aria-live="polite">
                    <span className="shrink-0">{deliveryMode === 'email_only' ? 'Only' : 'Also'} emailed to</span>{' '}
                    {deliveryRecipientEmails.length > 0
                      ? <EmailRecipientList emails={deliveryRecipientEmails} label="recipients" />
                      : <span className="font-medium text-foreground">the customer</span>}
                    {ccRecipients.length > 0 && <>{' '}<span className="shrink-0">· Cc</span>{' '}<EmailRecipientList emails={ccRecipients} label="Cc" className="shrink-[3]" /></>}
                  </p>
                  {sampleCopies.map((address) => (
                    <span key={address} role="status" className="min-w-0 wrap-anywhere text-quiet-text-secondary">
                      <span aria-hidden="true" className="mr-2 hidden text-quiet-text-tertiary @min-[500px]:inline">·</span>
                      Skipped {address} (sample address)
                    </span>
                  ))}
                </div>
              )}
              {sendsEmail && emailPaused && <p role="status" className="text-destructive">Email sending is paused.</p>}
              {blockedAddresses.map(address=><div key={address} className="flex flex-wrap items-center gap-x-3 gap-y-1" role="status">
                <span className="break-all text-amber-700 dark:text-amber-400">{address} is blocked.</span>
                <EmailRecovery state={lookupAddress(emailDelivery,address)} scope={{workspaceId,id:conversationId}} origin="draft" />
                {allCC.includes(address)&&<button type="button" className="text-foreground hover:underline" onClick={()=>setOmitted({key:recipientsKey,values:[...excluded,address]})}>Exclude for this reply</button>}
              </div>)}
              {sendsEmail && excluded.map(address=><div key={address} className="flex gap-2"><span className="break-all">{address} excluded</span>
                <button type="button" className="text-foreground hover:underline" onClick={()=>setOmitted({key:recipientsKey,values:excluded.filter(a=>a!==address)})}>Undo</button></div>)}
              {deliveryNoticeError && <p role="status" className="text-quiet-accent">{deliveryNoticeError}</p>}
            </div>
          </div>
        </div>
      )}

      {/* Mention suggestions popover — floats above the composer */}
      {mentionState && mentionState.items.length > 0 && (
        <div className="absolute bottom-full left-0 right-0 z-50 mb-2 px-1">
          <div className="max-h-[260px] overflow-y-auto rounded-xl border border-border/60 bg-popover p-1.5 shadow-lg">
            <p className="px-2 pb-1 pt-0.5 text-[10px] font-medium uppercase tracking-wider text-muted-foreground/50">
              Suggestions
            </p>
            <MentionSuggestionsList
              items={mentionState.items}
              selectedIndex={mentionState.selectedIndex}
              compact
              onSelect={(item) => {
                if (!editor) return;
                editor
                  .chain()
                  .focus()
                  .insertContentAt(
                    { from: mentionState.from, to: mentionState.to },
                    `@${item.handle} `,
                  )
                  .run();
                setMentionState(null);
              }}
            />
          </div>
        </div>
      )}

      {(shortcutState || shortcutsPanelOpen) && (() => {
        const items = shortcutState ? shortcutState.items : manualShortcuts;
        const isFiltering = !!shortcutState;
        const queryToken = shortcutState ? `!${shortcutState.query}` : '';
        const manualSearchActive = !isFiltering && manualShortcutQuery.trim().length > 0;
        const manualSearchToken = manualShortcutQuery.trim();
        const addShortcutSeed = isFiltering ? queryToken : manualSearchToken ? seedShortcutCode(manualSearchToken) : '';
        const isManaging = shortcutPanelMode !== 'list';
        return (
          <div ref={shortcutsPanelRef} className="absolute bottom-full left-0 right-0 z-50 mb-2 px-1">
            <div className={cn(
              'flex flex-col overflow-hidden rounded-xl border border-border/60 bg-popover shadow-lg',
              isManaging ? 'max-h-[520px]' : 'max-h-[340px]',
            )}>
              {isManaging ? (
                <ShortcutFormPanel
                  workspaceId={workspaceId}
                  mode={shortcutPanelMode}
                  form={shortcutForm}
                  shortcuts={shortcuts}
                  editingId={editingShortcutId}
                  pending={shortcutFormPending}
                  deleteConfirm={shortcutDeleteConfirm}
                  onBack={returnToShortcutList}
                  onChange={(next) => {
                    setShortcutForm(next);
                    setShortcutDeleteConfirm(false);
                  }}
                  onSubmit={() => { void submitShortcutForm(); }}
                  onDelete={() => { void deleteEditingShortcut(); }}
                  onDeleteConfirmChange={setShortcutDeleteConfirm}
                  onClose={closeShortcutsPanel}
                />
              ) : (
                <>
                  <div className="space-y-2 border-b border-border/40 px-3 py-2">
                    {(isFiltering || manualSearchActive) ? (
                      <div className="flex items-center justify-between gap-2">
                        <div className="min-w-0">
                          {isFiltering && shortcutState ? (
                            <span className="rounded bg-muted px-1.5 py-0.5 font-mono text-[11px] text-foreground">{queryToken}</span>
                          ) : null}
                        </div>
                        <div className="flex shrink-0 items-center gap-1.5">
                          <span className="text-[11px] tabular-nums text-muted-foreground/70">
                            {items.length} {items.length === 1 ? 'match' : 'matches'}
                          </span>
                          <button
                            type="button"
                            onMouseDown={(event) => event.preventDefault()}
                            onClick={closeShortcutsPanel}
                            className="inline-flex h-7 w-7 items-center justify-center rounded-md text-muted-foreground hover:bg-muted hover:text-foreground"
                            aria-label="Close shortcuts"
                          >
                            <Cancel01Icon className="h-4 w-4" />
                          </button>
                        </div>
                      </div>
                    ) : null}
                    {!isFiltering ? (
                      <div className="flex items-center gap-2">
                        <div className="min-w-0 flex-1">
                          <QuietSearchInput
                            ref={shortcutSearchInputRef}
                            value={manualShortcutQuery}
                            onChange={(event) => setManualShortcutQuery(event.target.value)}
                            onKeyDown={(event) => {
                              if (event.key === 'ArrowDown' && items.length > 0) {
                                event.preventDefault();
                                setPanelIndex((idx) => (idx + 1) % items.length);
                                return;
                              }
                              if (event.key === 'ArrowUp' && items.length > 0) {
                                event.preventDefault();
                                setPanelIndex((idx) => (idx - 1 + items.length) % items.length);
                                return;
                              }
                              if (event.key === 'Enter' && items.length > 0) {
                                event.preventDefault();
                                const selected = items[panelIndexRef.current];
                                if (selected) insertShortcut(selected);
                                return;
                              }
                              if (event.key === 'Escape') {
                                event.preventDefault();
                                closeShortcutsPanel();
                              }
                            }}
                            placeholder="Search shortcuts"
                          />
                        </div>
                        {!(isFiltering || manualSearchActive) ? (
                          <button
                            type="button"
                            onMouseDown={(event) => event.preventDefault()}
                            onClick={closeShortcutsPanel}
                            className="inline-flex h-8 w-8 shrink-0 items-center justify-center rounded-md text-muted-foreground hover:bg-muted hover:text-foreground"
                            aria-label="Close shortcuts"
                          >
                            <Cancel01Icon className="h-4 w-4" />
                          </button>
                        ) : null}
                      </div>
                    ) : null}
                  </div>

                  <div className="flex-1 overflow-y-auto p-1.5">
                    {items.length > 0 ? (
                      <ShortcutsList
                        shortcuts={items}
                        selectedIndex={shortcutState?.selectedIndex ?? (isFiltering ? undefined : panelIndex)}
                        query={shortcutState?.query ?? manualShortcutQuery}
                        compact
                        onSelect={(shortcut) => insertShortcut(shortcut, shortcutState ? { from: shortcutState.from, to: shortcutState.to } : undefined)}
                        onEdit={openShortcutEdit}
                        onDelete={(shortcut) => {
                          openShortcutEdit(shortcut);
                          setShortcutDeleteConfirm(true);
                        }}
                      />
                    ) : (
                      <div className="flex flex-col items-center gap-2 px-3 py-6 text-center">
                        <div className="rounded-full bg-muted/60 p-2">
                          <StickyNote01Icon className="h-4 w-4 text-muted-foreground" />
                        </div>
                        <p className="text-sm font-medium">
                          {isFiltering ? (
                            <>No shortcut matches <span className="font-mono">{queryToken}</span></>
                          ) : manualSearchActive ? (
                            <>No shortcut matches <span className="font-mono">{manualSearchToken}</span></>
                          ) : 'No shortcuts yet'}
                        </p>
                        <p className="max-w-xs text-xs text-muted-foreground">
                          Save common replies and insert them anytime with `!`.
                        </p>
                        <button
                          type="button"
                          onMouseDown={(event) => event.preventDefault()}
                          onClick={() => openShortcutCreate({ seedShortCode: addShortcutSeed })}
                          className="mt-1 inline-flex items-center gap-1.5 rounded-md bg-primary px-3 py-1.5 text-xs font-medium text-primary-foreground hover:bg-primary/90"
                        >
                          <PlusSignIcon className="h-3.5 w-3.5" />
                          {addShortcutSeed ? <>Add <span className="font-mono">{addShortcutSeed}</span></> : 'Add shortcut'}
                        </button>
                      </div>
                    )}
                  </div>

                  <div className="flex items-center justify-between gap-3 border-t border-border bg-muted/60 px-3 py-2 text-[11px] font-medium text-muted-foreground">
                    <div className="flex items-center gap-4">
                      <span className="flex items-center gap-1"><kbd className="font-mono text-[15px] leading-none text-foreground">↑↓</kbd> to navigate</span>
                      <span className="flex items-center gap-1"><kbd className="font-mono text-[15px] leading-none text-foreground">↵</kbd> to insert</span>
                      <span className="flex items-center gap-1"><kbd className="font-mono text-[9px] uppercase text-foreground">esc</kbd> to close</span>
                    </div>
                    <button
                      type="button"
                      onMouseDown={(event) => event.preventDefault()}
                      onClick={() => openShortcutCreate({ seedShortCode: addShortcutSeed })}
                      className="inline-flex items-center gap-1 rounded-md px-2 py-1 text-xs text-foreground hover:bg-background"
                    >
                      <PlusSignIcon className="h-3.5 w-3.5" />
                      Add
                    </button>
                  </div>
                </>
              )}
            </div>
          </div>
        );
      })()}

      {/* Mode toggle */}
      <div className="flex min-h-[40px] items-center justify-between gap-3 px-4 pt-3">
        {editingNote ? <div className="flex items-center gap-2 text-xs font-medium text-amber-700 dark:text-amber-400">
          <PencilEdit01Icon className="h-3.5 w-3.5" />Editing note
          <Tooltip><TooltipTrigger asChild><span tabIndex={0}><InformationCircleIcon className="h-3.5 w-3.5 text-muted-foreground" /></span></TooltipTrigger><TooltipContent className="max-w-64">Updates the original note. Your draft is kept while you edit.</TooltipContent></Tooltip>
        </div> : <div className="flex min-w-0 items-center gap-1">
        <SupportShortcutTooltip label="Reply" action={inactive ? undefined : 'reply'}>
          <button
            type="button"
            onClick={() => {
              setReplyMode('reply');
              setShortcutsPanelOpen(false);
              setShortcutPanelMode('list');
            }}
            className={cn(
              'rounded-full px-3 py-1 text-xs font-medium transition-colors',
              !isNote
                ? 'bg-blue-50 text-blue-700 dark:bg-blue-900/25 dark:text-blue-400'
                : 'text-muted-foreground hover:text-foreground hover:bg-muted'
            )}
          >
            Reply
          </button>
        </SupportShortcutTooltip>
        <SupportShortcutTooltip label="Internal note" action={inactive ? undefined : 'note'}>
          <button
            type="button"
            onClick={() => {
              setReplyMode('note');
              setShortcutsPanelOpen(false);
              setShortcutPanelMode('list');
            }}
            className={cn(
              'rounded-full px-3 py-1 text-xs font-medium transition-colors',
              isNote
                ? 'bg-amber-100 text-amber-700 dark:bg-amber-900/40 dark:text-amber-400'
                : 'text-muted-foreground hover:text-foreground hover:bg-muted'
            )}
          >
            Note
          </button>
        </SupportShortcutTooltip>
        <QuickTooltip label="Find a saved reply" shortcut="!" hideContent={shortcutsPanelOpen}>
          <button
            type="button"
            onClick={() => {
              const opening = !shortcutsPanelOpen;
              setShortcutsPanelOpen(opening);
              setShortcutState(null);
              setManualShortcutQuery('');
              setShortcutPanelMode('list');
              setShortcutDeleteConfirm(false);
              setPanelIndex(0);
            }}
            className={cn(
              'rounded-full px-3 py-1 text-xs font-medium transition-colors',
              shortcutsPanelOpen
                ? 'bg-primary/10 text-primary'
                : 'text-muted-foreground hover:bg-muted hover:text-foreground',
            )}
          >
            Shortcuts
          </button>
        </QuickTooltip>
        <DropdownMenu>
          <Tooltip>
            <TooltipTrigger asChild>
              <span className="inline-flex">
                <DropdownMenuTrigger asChild>
                  <Button
                    variant="ghost"
                    size="sm"
                    disabled={!canUseAITools}
                    className={cn(
                      'h-auto rounded-full px-3 py-1 text-xs font-medium transition-colors',
                      canUseAITools
                        ? 'text-muted-foreground hover:bg-muted hover:text-foreground'
                        : 'text-muted-foreground/50'
                    )}
                  >
                    {isRewriting ? (
                      <Loading01Icon className="h-3 w-3 animate-spin" />
                    ) : (
                      <SparklesIcon className="h-3 w-3" />
                    )}
                    AI Tools
                    <ArrowUp01Icon className="h-3 w-3 rotate-180" />
                  </Button>
                </DropdownMenuTrigger>
              </span>
            </TooltipTrigger>
            {!hasContent && (
              <TooltipContent side="top" className="text-xs">Write something first to use AI tools</TooltipContent>
            )}
          </Tooltip>
          <DropdownMenuContent align="start" className="w-48">
            {aiTools.slice(0, 3).map((tool) => {
              const Icon = tool.icon;
              return (
                <DropdownMenuItem key={tool.operation} onSelect={() => { void handleRewrite(tool.operation); }}>
                  <Icon className="h-4 w-4" />
                  <span>{tool.label}</span>
                </DropdownMenuItem>
              );
            })}
            <DropdownMenuSeparator />
            {aiTools.slice(3).map((tool) => {
              const Icon = tool.icon;
              return (
                <DropdownMenuItem key={tool.operation} onSelect={() => { void handleRewrite(tool.operation); }}>
                  <Icon className="h-4 w-4" />
                  <span>{tool.label}</span>
                </DropdownMenuItem>
              );
            })}
          </DropdownMenuContent>
        </DropdownMenu>
        </div>}
        <div className="flex shrink-0 items-center gap-1">
          {editingNote ? <span className="text-[11px] text-muted-foreground">Only your team</span> : <SupportAskAgentsButton
            open={detailSidebarMode === 'agents'}
            onOpen={() => setDetailSidebarMode('agents')}
            chatExists={!!askChat}
            runStatus={askChat?.active_run_status ?? null}
          />}
          <ReplyExpandButton
            expanded={expanded}
            onToggle={() => {
              setExpanded(!expandedRef.current);
              requestAnimationFrame(() => editor.commands.focus());
            }}
          />
        </div>
      </div>

      {/* TipTap Editor */}
      <div
        className="px-4 py-3"
        data-expanded={expanded || undefined}
        style={expanded ? {
          ['--reply-editor-min-h' as string]: 'min(42dvh, 22rem)',
          ['--reply-editor-max-h' as string]: 'min(62dvh, 36rem)',
        } : undefined}
        onClickCapture={(e) => {
          const target = e.target as HTMLElement | null;
          const anchor = target?.closest('a');
          if (anchor) {
            e.preventDefault();
            e.stopPropagation();
            openLinkModal();
          }
        }}
      >
        <EditorContent editor={editor} />
      </div>

      {activePendingMacro ? (
        <div className="mx-3 mb-1 flex items-start gap-2 rounded-md border border-violet-200 bg-violet-50 px-2.5 py-1.5 text-xs text-violet-900 dark:border-violet-900/60 dark:bg-violet-950/30 dark:text-violet-100" data-testid="pending-macro">
          <ZapIcon className="mt-0.5 h-3.5 w-3.5 shrink-0" aria-hidden="true" />
          <span className="min-w-0 flex-1">
            <span className="font-mono font-medium">{activePendingMacro.short_code}</span> will {pendingMacroSummary.join(', ')} after you send the reply.
          </span>
          <button
            type="button"
            className="shrink-0 rounded px-1 font-medium underline-offset-2 hover:underline"
            onClick={() => setPendingMacro(null)}
          >
            Skip actions
          </button>
        </div>
      ) : null}

      <LinkInsertModal
        open={linkModalOpen}
        onOpenChange={setLinkModalOpen}
        workspaceId={workspaceId}
        initialLabel={linkInitial.label}
        initialUrl={linkInitial.url}
        onInsert={handleLinkInsert}
        onRemove={editor.isActive('link') ? handleLinkRemove : undefined}
      />

      <SupportAttachmentPreviews attachments={pendingAttachments} onRemove={removeAttachment} onRetry={retryAttachment} />

      {/* Bottom toolbar — formatting + actions in one row */}
      <div
        ref={toolbarRowRef}
        className="flex min-w-0 items-center justify-between gap-2 px-4 pb-3"
        onMouseEnter={() => { toolbarHasPointerRef.current = true; }}
        onMouseLeave={() => {
          toolbarHasPointerRef.current = false;
          if (!editor.isFocused) setEditorFocused(false);
        }}
      >
        <div className="flex min-w-0 items-center gap-0.5 overflow-x-auto [scrollbar-width:none] [&::-webkit-scrollbar]:hidden">
          <EmojiPicker
            onEmojiSelect={(emoji) => {
              if (editorRef.current) {
                editorRef.current.chain().focus().insertContent(emoji).run();
              }
            }}
          />
          <SupportAttachmentPicker accept={accept} onFiles={uploadFiles} />
          <div className="mx-0.5 h-4 w-px bg-border/40" />
          <FormatButton
            title="Bold"
            active={editor.isActive('bold')}
            onClick={() => editor.chain().focus().toggleBold().run()}
          >
            <TextBoldIcon className="h-3.5 w-3.5" />
          </FormatButton>
          <FormatButton
            title="Italic"
            active={editor.isActive('italic')}
            onClick={() => editor.chain().focus().toggleItalic().run()}
          >
            <TextItalicIcon className="h-3.5 w-3.5" />
          </FormatButton>
          <FormatButton
            title="Underline"
            active={editor.isActive('underline')}
            onClick={() => editor.chain().focus().toggleUnderline().run()}
          >
            <TextUnderlineIcon className="h-3.5 w-3.5" />
          </FormatButton>
          {!narrowToolbar && (
            <>
              <FormatButton
                title="Insert link"
                active={editor.isActive('link')}
                onClick={openLinkModal}
              >
                <Link01Icon className="h-3.5 w-3.5" />
              </FormatButton>
              <div className="mx-0.5 h-4 w-px bg-border/40" />
              <FormatButton
                title="Bullet list"
                active={editor.isActive('bulletList')}
                onClick={() => editor.chain().focus().toggleBulletList().run()}
              >
                <LeftToRightListBulletIcon className="h-3.5 w-3.5" />
              </FormatButton>
              <FormatButton
                title="Numbered list"
                active={editor.isActive('orderedList')}
                onClick={() => editor.chain().focus().toggleOrderedList().run()}
              >
                <LeftToRightListNumberIcon className="h-3.5 w-3.5" />
              </FormatButton>
            </>
          )}
          {tableAllowed && <ReplyTableMenu editor={editor} />}
          {!compactToolbar && <ReplyDividerButton editor={editor} />}
          {!narrowToolbar && <div className="mx-0.5 h-4 w-px bg-border/40" />}
          {!compactToolbar && <ReplyClearFormattingButton editor={editor} />}
          <ReplyMoreFormatMenu editor={editor} includeLineTools={compactToolbar} onInsertLink={narrowToolbar ? openLinkModal : undefined} />
        </div>

        <div className="flex shrink-0 items-center gap-2">
          {editingNote && <Button size="sm" variant="ghost" className="h-7 px-3 text-xs" disabled={updateNoteMutation.isPending} onClick={() => onFinishEdit?.(editingNote.id)}>Cancel</Button>}
          {canPreview && (
            <Tooltip>
              <TooltipTrigger asChild>
                <Button
                  type="button"
                  size="sm"
                  variant="ghost"
                  aria-label="Preview reply"
                  disabled={!hasPreviewContent || isRewriting}
                  onClick={() => setPreviewOpen(true)}
                  className={cn('h-7 gap-1.5 rounded-full text-xs text-muted-foreground hover:text-foreground', compactToolbar ? 'w-7 px-0' : 'px-2.5')}
                >
                  <ViewIcon className="h-3.5 w-3.5" />
                  <span className={cn(compactToolbar && 'sr-only')}>Preview</span>
                </Button>
              </TooltipTrigger>
              <TooltipContent side="top" className="text-xs">See the reply as the customer will get it</TooltipContent>
            </Tooltip>
          )}
          <div className="inline-flex shrink-0 items-center">
            {!isNote && <ReplyDeliverySelector
              mode={deliveryMode}
              onChange={(mode, transport) => {
                const choices = destinations.filter(d => d.provider === transport);
                saveReplyDestination(workspaceId, conversationId, {
                  reply_transport: transport,
                  provider_origin_id: transport === selectedProvider && origin ? origin.id : choices.length === 1 ? choices[0].id : undefined,
                });
                selectDeliveryMode(mode);
              }}
              disabled={isRewriting || sendMutation.isPending}
              email={primaryRecipientEmail}
              emailUnavailableReason={emailUnavailableReason}
              chatUnavailableReason={chatUnavailableReason}
              portal={portalReplySurface && !hasChatSession}
              channel={selectedTransport}
              transports={transports}
              unavailableProvider={unavailableProvider}
              onOpen={providerConversation || destinations.length ? () => { void refreshConversation(); } : undefined}
            />}
            <Button
              size="sm"
              aria-label={sendLabel}
              aria-keyshortcuts="Meta+Enter Control+Enter"
              disabled={isRewriting || attachmentsPending || updateNoteMutation.isPending || !noteChanged || sendMutation.isPending || (!isNote && (emailBlocked || primaryRecipientUnconfirmed || !!deliveryUnavailableReason)) || (!content.trim() && !pendingAttachments.some((a) => a.status === 'done'))}
              onClick={() => void handleSend()}
              className={cn(
                'h-7 gap-1.5 rounded-full px-3 text-xs',
                isNote ? 'bg-amber-500 hover:bg-amber-600 text-white' : 'rounded-l-none'
              )}
            >
              {isNote && !editingNote && <SentIcon className="h-3 w-3" />}
              {sendLabel}
              {!tightToolbar && <QuietComposerSubmitShortcut />}
            </Button>
          </div>
        </div>
      </div>
      {canPreview && previewOpen && (
        <ReplyPreviewDialog
          open={previewOpen}
          onOpenChange={setPreviewOpen}
          workspaceId={workspaceId}
          conversationId={conversationId}
          markdown={getEditorMarkdown(editor).trim()}
          deliveryMode={deliveryMode}
          replyTransport={selectedTransport}
          attachments={doneAttachments.map((attachment) => ({
            fileName: attachment.fileName,
            fileType: attachment.fileType,
            fileSize: attachment.retryFile?.size ?? 0,
            previewUrl: attachment.previewUrl,
          }))}
          attachmentIds={doneAttachments.map((attachment) => attachment.attachmentId!)}
          senderName={user?.full_name}
          senderAvatar={user?.avatar_url}
          recipients={deliveryRecipientEmails}
          cc={ccRecipients}
          translateTo={outgoingTranslation.enabled ? outgoingTranslation.options.data?.languages[outgoingTranslation.language] || 'the customer’s language' : undefined}
        />
      )}
      {!isNote && (translationFailureConversation === conversationId || outgoingTranslation.options.isError) && (
        <div role="alert" className="flex flex-wrap items-center justify-between gap-2 border-t border-border/40 px-3 py-2 text-xs">
          <span className="text-muted-foreground">Translation is unavailable. Your reply hasn’t been sent.</span>
          <div className="flex items-center gap-2">
            <Button type="button" variant="ghost" size="xs" disabled={sendMutation.isPending} onClick={() => {
              if (outgoingTranslation.options.isError) void outgoingTranslation.options.refetch();
              else void handleSend();
            }}>Retry translation</Button>
            <Button type="button" variant="secondary" size="xs"
              disabled={isRewriting || attachmentsPending || sendMutation.isPending || emailBlocked || primaryRecipientUnconfirmed || !!deliveryUnavailableReason || (!content.trim() && !pendingAttachments.some((a) => a.status === 'done'))}
              onClick={() => void handleSend(true)}>Send original</Button>
          </div>
        </div>
      )}
      </div>
    </div>
  );
}
