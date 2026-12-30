import { useMemo, useState } from 'react';
import { useMutation, useQuery } from '@tanstack/react-query';
import { toast } from 'sonner';
import type { Message } from '@helpin-ai/widget-core';
import { BubbleChatIcon, ComputerIcon, Loading01Icon, Mail01Icon, SentIcon, SmartPhone01Icon } from '@/lib/icons';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogDescription, DialogTitle } from '@/components/ui/dialog';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { WidgetPreview } from '@/components/settings/WidgetPreview';
import { useChatSettings } from '@/hooks/queries/useSupport';
import { supportService } from '@/lib/services/supportService';
import { unwrap } from '@/lib/queryUtils';
import { useAuthStore } from '@/stores/authStore';
import { cn } from '@/lib/utils';
import type { SupportReplyDeliveryMode, SupportReplyEmailPreviewRequest, SupportReplyTransport } from '@/lib/pmTypes';
import { EmailBodyRenderer } from './EmailBodyRenderer';
import { stripComposerMarkup } from './replyPreviewContent';

export interface ReplyPreviewAttachment {
  fileName: string;
  fileType: string;
  fileSize: number;
  previewUrl?: string;
}

type PreviewTab = 'chat' | 'email';
type PreviewWidth = 'desktop' | 'phone';

/**
 * Shows a draft reply the way the customer will get it: the chat widget's
 * own renderer and the email the server would send. Nothing is saved.
 */
export function ReplyPreviewDialog({
  open,
  onOpenChange,
  workspaceId,
  conversationId,
  markdown,
  deliveryMode,
  replyTransport,
  attachments,
  attachmentIds,
  senderName,
  senderAvatar,
  recipients,
  cc,
  translateTo,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  workspaceId: string;
  conversationId: string;
  markdown: string;
  deliveryMode: SupportReplyDeliveryMode;
  replyTransport?: SupportReplyTransport;
  attachments: ReplyPreviewAttachment[];
  attachmentIds: string[];
  senderName?: string;
  senderAvatar?: string;
  /** Primary address followed by required recipients from merged conversations. */
  recipients: string[];
  cc: string[];
  /** Language name when the reply is translated on send. The preview shows the original text. */
  translateTo?: string;
}) {
  const [to, ...mergedCopies] = recipients;
  const tabs = useMemo<PreviewTab[]>(() => {
    const list: PreviewTab[] = [];
    if (deliveryMode !== 'email_only' && replyTransport !== 'slack' && replyTransport !== 'telegram') list.push('chat');
    if (deliveryMode !== 'chat_only') list.push('email');
    return list;
  }, [deliveryMode, replyTransport]);
  const [tab, setTab] = useState<PreviewTab>(tabs[0] ?? 'email');
  const [width, setWidth] = useState<PreviewWidth>('desktop');
  const activeTab = tabs.includes(tab) ? tab : tabs[0];
  const user = useAuthStore((state) => state.user);
  const verified = !!user?.email_verified_at;
  const request: SupportReplyEmailPreviewRequest = {
    content: markdown,
    delivery_mode: deliveryMode,
    reply_transport: deliveryMode === 'email_only' ? undefined : replyTransport,
    attachment_ids: attachmentIds.length ? attachmentIds : undefined,
  };

  const sendTest = useMutation({
    mutationFn: async () => unwrap(await supportService.sendReplyTestEmail(workspaceId, conversationId, request)),
    onSuccess: (result) => {
      toast.success(`Test email sent to ${result.sent_to}`, {
        description: `You can send ${result.remaining_today} more ${result.remaining_today === 1 ? 'test' : 'tests'} today.`,
      });
    },
    onError: (error: Error) => toast.error(error.message || 'Could not send the test email'),
  });

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        data-testid="reply-preview-dialog"
        className={cn(
          // A fixed height keeps the window still when tabs or widths change.
          'flex h-[min(54rem,calc(100dvh-2rem))] flex-col gap-0 overflow-hidden p-0 sm:max-w-3xl',
          'duration-200 ease-out data-open:slide-in-from-bottom-2 motion-reduce:animate-none',
        )}
      >
        <div className="border-b border-border px-5 pb-0 pt-4 sm:px-6">
          <DialogTitle className="text-base font-semibold">Preview reply</DialogTitle>
          <DialogDescription className="mt-0.5 text-xs text-muted-foreground">
            Previewing your reply won’t send it to the customer.
          </DialogDescription>
          <Tabs value={activeTab} onValueChange={(value) => setTab(value as PreviewTab)} className="mt-2">
            <div className="flex items-end justify-between gap-3">
              <TabsList variant="quiet" className="gap-5 border-b-0">
                {tabs.includes('chat') && (
                  <TabsTrigger value="chat" className="gap-1.5"><BubbleChatIcon className="h-3.5 w-3.5" />Chat</TabsTrigger>
                )}
                {tabs.includes('email') && (
                  <TabsTrigger value="email" className="gap-1.5"><Mail01Icon className="h-3.5 w-3.5" />Email</TabsTrigger>
                )}
              </TabsList>
              <WidthToggle value={width} onChange={setWidth} />
            </div>
          </Tabs>
        </div>

        {translateTo && markdown.trim() && (
          <p role="note" className="border-b border-border px-5 py-2 text-xs text-muted-foreground sm:px-6">
            Your reply will be translated to {translateTo} before sending.
          </p>
        )}

        <div className="min-h-0 flex-1 overflow-y-auto bg-muted/40">
          {activeTab === 'chat' && (
            <div key="chat" className="flex justify-center p-4 duration-200 animate-in fade-in-0 motion-reduce:animate-none sm:p-6">
              <ChatPreview
                workspaceId={workspaceId}
                markdown={markdown}
                attachments={attachments}
                senderName={senderName}
                senderAvatar={senderAvatar}
                width={width}
              />
            </div>
          )}
          {activeTab === 'email' && (
            <div key="email" className="p-4 duration-200 animate-in fade-in-0 motion-reduce:animate-none sm:p-6">
              <EmailPreview
                open={open}
                workspaceId={workspaceId}
                conversationId={conversationId}
                request={request}
                to={to}
                cc={[...cc, ...mergedCopies]}
                width={width}
              />
            </div>
          )}
        </div>

        <div className="flex flex-col-reverse gap-2 border-t border-border px-5 py-3 sm:flex-row sm:items-center sm:justify-between sm:px-6">
          {tabs.includes('email') && user?.email ? (
            <Tooltip>
              <TooltipTrigger asChild>
                <span className="inline-flex min-w-0">
                  <Button
                    type="button"
                    variant="ghost"
                    size="sm"
                    disabled={!verified || sendTest.isPending || (!markdown.trim() && attachmentIds.length === 0)}
                    onClick={() => sendTest.mutate()}
                    className="min-w-0 max-w-full justify-start gap-1.5 px-2 text-xs"
                  >
                    {sendTest.isPending ? <Loading01Icon className="h-3.5 w-3.5 animate-spin" /> : <SentIcon className="h-3.5 w-3.5" />}
                    <span className="truncate">Send a test to {user.email}</span>
                  </Button>
                </span>
              </TooltipTrigger>
              <TooltipContent side="top" className="max-w-64 text-xs">
                {verified
                  ? 'Only you get this email. The subject starts with [Test]. Nothing is added to the conversation.'
                  : 'Verify your account email to send test emails.'}
              </TooltipContent>
            </Tooltip>
          ) : <span />}
          <Button type="button" size="sm" onClick={() => onOpenChange(false)} className="self-end sm:self-auto">Back to editing</Button>
        </div>
      </DialogContent>
    </Dialog>
  );
}

function WidthToggle({ value, onChange }: { value: PreviewWidth; onChange: (value: PreviewWidth) => void }) {
  const options: Array<{ value: PreviewWidth; label: string; icon: typeof ComputerIcon }> = [
    { value: 'desktop', label: 'Desktop', icon: ComputerIcon },
    { value: 'phone', label: 'Phone', icon: SmartPhone01Icon },
  ];
  return (
    <div role="radiogroup" aria-label="Preview width" className="mb-2 inline-flex items-center gap-0.5">
      {options.map(({ value: option, label, icon: Icon }) => (
        <button
          key={option}
          type="button"
          role="radio"
          aria-checked={value === option}
          onClick={() => onChange(option)}
          className={cn(
            'inline-flex items-center gap-1 rounded-md px-2 py-1 text-xs font-medium transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/40',
            value === option ? 'bg-accent text-foreground' : 'text-muted-foreground hover:bg-muted hover:text-foreground',
          )}
        >
          <Icon className="h-3.5 w-3.5" />
          <span className="max-sm:sr-only">{label}</span>
        </button>
      ))}
    </div>
  );
}

function ChatPreview({ workspaceId, markdown, attachments, senderName, senderAvatar, width }: {
  workspaceId: string;
  markdown: string;
  attachments: ReplyPreviewAttachment[];
  senderName?: string;
  senderAvatar?: string;
  width: PreviewWidth;
}) {
  const { data } = useChatSettings(workspaceId);
  const settings = data?.settings;
  const messages = useMemo<Message[]>(() => [{
    id: 'reply-preview',
    conversationId: 'reply-preview',
    role: 'agent',
    content: stripComposerMarkup(markdown),
    senderName,
    senderAvatar,
    isInternal: false,
    createdAt: new Date().toISOString(),
    attachments: attachments.map((attachment) => ({
      fileKey: '',
      fileName: attachment.fileName,
      fileType: attachment.fileType,
      fileSize: attachment.fileSize,
      url: attachment.previewUrl,
    })),
  }], [attachments, markdown, senderAvatar, senderName]);

  return (
    <div
      data-testid="reply-preview-chat"
      className={cn(
        'h-[min(36rem,calc(100dvh-16rem))] min-h-[24rem] transition-[width] duration-300 ease-out motion-reduce:transition-none',
        width === 'phone' ? 'w-[min(375px,100%)]' : 'w-[min(400px,100%)]',
      )}
    >
      <WidgetPreview
        bare
        initialView="conversation"
        brandColor={settings?.brand_color || '#6366F1'}
        showBranding={settings?.show_branding ?? true}
        launcherPosition={settings?.launcher_position || 'bottom_right'}
        launcherIcon={settings?.launcher_icon || 'chat_bubble'}
        welcomeMessage=""
        workspaceName={settings?.widget_name || undefined}
        avatarUrl={settings?.widget_avatar_url || undefined}
        logoUrl={settings?.logo_url || undefined}
        colorScheme={settings?.color_scheme === 'dark' ? 'dark' : 'light'}
        buttonColor={settings?.button_color || undefined}
        buttonIconColor={settings?.button_icon_color || undefined}
        messages={messages}
      />
    </div>
  );
}

function EmailPreview({ open, workspaceId, conversationId, request, to, cc, width }: {
  open: boolean;
  workspaceId: string;
  conversationId: string;
  request: SupportReplyEmailPreviewRequest;
  to?: string;
  cc: string[];
  width: PreviewWidth;
}) {
  const preview = useQuery({
    queryKey: ['support', 'reply-email-preview', workspaceId, conversationId, request],
    queryFn: async () => unwrap(await supportService.previewReplyEmail(workspaceId, conversationId, request)),
    enabled: open,
    staleTime: 30_000,
    retry: false,
  });

  return (
    <div
      data-testid="reply-preview-email"
      className={cn(
        'mx-auto overflow-hidden rounded-xl border border-border bg-background shadow-sm transition-[max-width] duration-300 ease-out motion-reduce:transition-none',
        width === 'phone' ? 'max-w-[375px]' : 'max-w-[680px]',
      )}
    >
      {preview.isPending ? (
        <div role="status" aria-label="Preparing the email" className="space-y-3 p-5">
          {[60, 90, 75, 40].map((value) => (
            <div key={value} className="h-3 animate-pulse rounded bg-muted motion-reduce:animate-none" style={{ width: `${value}%` }} />
          ))}
        </div>
      ) : preview.isError ? (
        <div role="alert" className="space-y-2 p-5 text-sm">
          <p>{preview.error.message || 'Could not prepare the email preview.'}</p>
          <Button type="button" variant="ghost" size="sm" className="px-2" onClick={() => void preview.refetch()}>Try again</Button>
        </div>
      ) : (
        <div className="duration-200 animate-in fade-in-0 motion-reduce:animate-none">
          <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-1 border-b border-border px-4 py-3 text-xs sm:px-5">
            <dt className="text-muted-foreground">From</dt>
            <dd className="truncate">{preview.data.from}</dd>
            <dt className="text-muted-foreground">To</dt>
            <dd className="[overflow-wrap:anywhere]">{to || 'No email address yet'}</dd>
            {cc.length > 0 && (
              <>
                <dt className="text-muted-foreground">CC</dt>
                <dd className="[overflow-wrap:anywhere]">{cc.join(', ')}</dd>
              </>
            )}
            <dt className="text-muted-foreground">Subject</dt>
            <dd className="font-medium">{preview.data.subject}</dd>
          </dl>
          <div className="bg-white px-1 py-2 sm:px-3">
            <EmailBodyRenderer html={preview.data.html} collapsedByDefault={false} constrainHeight={false} />
          </div>
          {preview.data.attachments.length > 0 && (
            <div className="border-t border-border px-4 py-2.5 text-xs sm:px-5">
              <span className="text-muted-foreground">Attached files: </span>
              {preview.data.attachments.join(', ')}
            </div>
          )}
        </div>
      )}
    </div>
  );
}
