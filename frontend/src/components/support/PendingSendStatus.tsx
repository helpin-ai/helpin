import { useEmailPaused } from './emailHealth';
import { useState } from 'react';
import { Dialog, DialogContent, DialogHeader, DialogTitle, DialogDescription } from '@/components/ui/dialog';
import { EmailRecovery } from './emailDeliveryHistory';
import { useThreadDelivery, deliveryReason } from './emailDeliveryState';
import { formatTimestamp } from './helpers';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { unwrap } from '@/lib/queryUtils';
import { useSupportInboxStore } from '@/stores/supportInboxStore';
import type { SupportMessage } from '@/lib/pmTypes';
import { Clock01Icon, Loading03Icon } from '@/lib/icons';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';

export function PendingSendStatus({ message }: { message: SupportMessage }) {
  const [open, setOpen] = useState(false);
  const view = useThreadDelivery();
  const scope = { workspaceId: message.workspace_id, id: message.conversation_id };
  const reason = message.pending_failure;
  const paused = useEmailPaused();
  const email =
    reason === 'recipient_blocked' ||
    ['email_only', 'chat_and_email'].includes(message.pending_request?.delivery_mode ?? '');
  const recipients = email
    ? Object.values(view?.addresses ?? {}).filter(
        (st) => !st.skipped && !message.pending_request?.excluded_emails?.includes(st.address),
      )
    : [];
  const blocked = recipients.filter((st) => st.blocked);
  const unblocked =
    reason === 'recipient_blocked'
      ? recipients
          .flatMap((st) => st.history ?? [])
          .filter((e) => e.kind === 'unblocked')
          .sort((a, b) => Date.parse(b.at) - Date.parse(a.at))[0]
      : undefined;
  const description =
    (
      {
        email_sending_paused: 'Email sending was paused when you tried to send.',
        email_throttled: 'Too many new email recipients. Try again in a minute.',
        recipient_blocked: 'A recipient was blocked when you tried to send.',
        audience_changed: 'Recipients changed. Edit this message to review them.',
        translation: 'Translation failed.',
        access: 'You no longer have permission to send.',
        configuration: 'Email delivery is unavailable.',
      } as Record<string, string>
    )[reason ?? ''] ?? 'This message could not be sent.';
  const retry =
    !(email && (paused || view?.sample_conversation)) &&
    !blocked.length &&
    !['audience_changed', 'access'].includes(reason ?? '') &&
    (!!view || reason !== 'recipient_blocked');
  const client = useQueryClient();
  const draft = useSupportInboxStore((s) => s.drafts[message.conversation_id]);
  const attachmentCount = useSupportInboxStore((s) => s.draftAttachmentCounts[message.conversation_id] ?? 0);
  const hasDraft = !!draft?.trim() || attachmentCount > 0;
  const update = useMutation({
    mutationFn: (action: string) =>
      api
        .post(
          `/support/inbox/conversations/${message.conversation_id}/translation/sends/${message.pending_send_id}?workspace_id=${encodeURIComponent(message.workspace_id)}`,
          { action },
        )
        .then(unwrap),
    onError: () => client.invalidateQueries({ queryKey: ['email-delivery', message.workspace_id] }),
    onSuccess: () =>
      client.invalidateQueries({
        queryKey: ['support', message.workspace_id, 'pending-sends', message.conversation_id],
      }),
  });
  const edit = () => {
    if (hasDraft) return;
    const detail = {
      conversationId: message.conversation_id,
      markdown: message.content,
      attachments: message.attachments || [],
      deliveryMode: message.pending_request?.delivery_mode,
      destination: {
        reply_transport: message.pending_request?.reply_transport,
        provider_origin_id: message.pending_request?.provider_origin_id,
      },
      pendingSend: true,
      restored: false,
    };
    window.dispatchEvent(new CustomEvent('support:restore-draft', { detail }));
    if (detail.restored) update.mutate('dismiss');
  };
  const actionClass = 'underline-offset-2 hover:underline disabled:opacity-50';
  const pendingLabel =
    message.pending_send === 'translating'
      ? 'Translating…'
      : message.pending_send === 'queued'
        ? 'Queued'
        : 'Sending…';
  return (
    <div
      className="mt-1 flex flex-wrap items-center justify-end gap-2 pr-9 text-xs text-muted-foreground"
      aria-live="polite"
    >
      {message.pending_send !== 'failed' ? (
        <Tooltip>
          <TooltipTrigger asChild>
            <span
              role="status"
              aria-label={pendingLabel}
              tabIndex={0}
              className="inline-flex min-h-6 items-center rounded focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
            >
              <span aria-hidden="true">
                {message.pending_send === 'queued' ? (
                  <Clock01Icon className="h-3.5 w-3.5" />
                ) : (
                  <Loading03Icon className="h-3.5 w-3.5 animate-spin motion-reduce:animate-none" />
                )}
              </span>
            </span>
          </TooltipTrigger>
          <TooltipContent>{pendingLabel}</TooltipContent>
        </Tooltip>
      ) : (
        <>
          <Dialog open={open} onOpenChange={setOpen}>
            <button
              type="button"
              onClick={() => setOpen(true)}
              className={actionClass + ' text-destructive focus-visible:underline'}
            >
              {email ? 'Email not sent' : 'Not sent'}
            </button>
            <DialogContent>
              <DialogHeader>
                <DialogTitle>Message activity</DialogTitle>
                <DialogDescription>{description}</DialogDescription>
              </DialogHeader>
              {blocked.map((st) => (
                <div key={st.address} className="flex flex-wrap items-center gap-2 text-sm">
                  <span className="break-all">{st.address} is blocked.</span>
                  <EmailRecovery scope={scope} state={st} origin="pending" onContactSupport={() => setOpen(false)} />
                  <p className="w-full text-xs text-muted-foreground">
                    {deliveryReason(st.reason)}
                    {st.at && ' · ' + formatTimestamp(st.at)}
                  </p>
                </div>
              ))}
              {unblocked && (
                <p className="text-xs">
                  Unblocked by {unblocked.actor} · {formatTimestamp(unblocked.at)}
                </p>
              )}
            </DialogContent>
          </Dialog>
          {blocked.length === 1 && <EmailRecovery scope={scope} state={blocked[0]} origin="pending" />}
          {retry && (
            <button
              type="button"
              className={actionClass}
              disabled={update.isPending}
              onClick={() => update.mutate('retry')}
            >
              {reason === 'recipient_blocked' ? 'Send' : 'Retry'}
            </button>
          )}
          {retry && message.pending_failure === 'translation' && (
            <button
              type="button"
              className={actionClass}
              disabled={update.isPending}
              onClick={() => update.mutate('original')}
            >
              Send original
            </button>
          )}
          <button
            type="button"
            className={actionClass}
            disabled={update.isPending || hasDraft}
            title={hasDraft ? 'Send or clear your current draft before editing this reply.' : undefined}
            onClick={edit}
          >
            Edit
          </button>
        </>
      )}
      {update.isError && <span role="alert">{update.error.message}</span>}
    </div>
  );
}
