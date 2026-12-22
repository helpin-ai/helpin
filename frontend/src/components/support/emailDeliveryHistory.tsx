import { useState, type ReactNode } from 'react';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { toast } from 'sonner';
import { api } from '@/lib/api';
import { helpinClient } from '@/lib/helpin';
import { defaultSupportWidgetKey } from '@edition/config';
import { unwrap } from '@/lib/queryUtils';
import { Button } from '@/components/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { AlertCircleIcon, CheckmarkCircle02Icon, Tick01Icon, TickDouble01Icon } from '@/lib/icons';
import { formatTimestamp } from './helpers';

import {
  Context,
  deliveryKey,
  deliveryReason,
  lookupAddress,
  path,
  query,
  useEmailDelivery,
  useThreadDelivery,
  type DeliveryScope,
  type EmailAddressState,
  type EmailRecipient,
  type MessageActivity,
} from './emailDeliveryState';
export function DeliveryProvider({ workspaceId, id, children }: DeliveryScope & { children: ReactNode }) {
  const delivery = useEmailDelivery({ workspaceId, id });
  return <Context.Provider value={delivery}>{children}</Context.Provider>;
}
const actionClass =
  'shrink-0 text-xs font-medium text-blue-700 underline-offset-2 hover:underline focus-visible:underline dark:text-blue-300';
function Hint({ label, name, children }: { label: string; name?: string; children: ReactNode }) {
  const [open, setOpen] = useState(false);
  return (
    <Tooltip open={open} onOpenChange={setOpen}>
      <TooltipTrigger asChild>
        <button
          type="button"
          className="inline-flex shrink-0 items-center text-xs underline-offset-2 focus-visible:underline"
          aria-label={name ?? label}
          onClick={(event) => {
            // Radix normally dismisses on click. Keep the explanation open on tap.
            event.preventDefault();
            setOpen(true);
          }}
        >
          {children}
        </button>
      </TooltipTrigger>
      <TooltipContent className="max-w-64 whitespace-pre-line">{label}</TooltipContent>
    </Tooltip>
  );
}

function deliveryContact() {
  return defaultSupportWidgetKey ? 'Contact Helpin Support.' : 'Contact your server administrator.';
}

function inactiveAddressHint() {
  return `${deliveryReason('inactive')}. ${deliveryContact()}`;
}

function blockExplanation(state: EmailAddressState) {
  switch (state.reason) {
    case 'hard_bounce':
      return state.admin_only
        ? `${repeatedBounceLabel(state)} · Admin only`
        : 'An earlier email couldn’t be delivered (hard bounce).';
    case 'inactive':
      if (state.admin_only)
        return `${deliveryReason('inactive')}. ${repeatedBounceLabel(state)} · Admin only`;
      if (state.can_unblock) return `${deliveryReason('inactive')}. Select Unblock email to check again.`;
      return state.unblock_disabled_reason ? deliveryReason('inactive') + '.' : inactiveAddressHint();
    case 'legacy':
      return `We can’t verify why delivery stopped. ${deliveryContact()}`;
    default:
      return state.reason ? deliveryReason(state.reason) + '.' : '';
  }
}

export function EmailWarning({ state }: { state?: EmailAddressState }) {
  if (!state?.blocked || state.skipped) return null;
  const status = state.at ? 'Email blocked · ' + formatTimestamp(state.at) : 'Email blocked';
  const label = [status, blockExplanation(state)].filter(Boolean).join('\n');
  return (
    <Hint label={label}>
      <AlertCircleIcon className="size-3.5 text-amber-600 dark:text-amber-400" />
    </Hint>
  );
}

function repeatedBounceLabel(state: EmailAddressState) {
  if (state.bounce_count > 1) return `${state.bounce_count} hard bounces`;
  return state.reason === 'inactive' ? 'Repeated delivery block' : 'Repeated hard bounce';
}

function unblockHint(state: EmailAddressState, scope: DeliveryScope) {
  const contact = deliveryContact();
  // Older servers only return the block type and the repeated-bounce flag.
  const reason = state.unblock_disabled_reason ?? (state.admin_only ? 'admin_required' : state.reason);
  switch (reason) {
    case 'repeat_limit':
      return 'Three hard bounces in 30 days. Unblocking is temporarily disabled.';
    case 'admin_required':
      return `Admin only · ${repeatedBounceLabel(state)}. Ask a workspace admin to check delivery.`;
    case 'edit_required':
      return `Ask a workspace admin for edit access in ${scope.crm ? 'CRM' : 'Support'}.`;
    case 'unsubscribed':
      return 'The customer opted out of email replies.';
    case 'spam':
      return 'You can’t unblock email while this conversation is marked as spam.';
    case 'unconfirmed_recipient':
      return 'Confirm the primary recipient before unblocking email.';
    case 'manual':
      return `This address was blocked manually in Postmark. ${contact}`;
    case 'complaint':
      return 'A spam complaint prevents unblocking this address.';
    case 'inactive':
      return inactiveAddressHint();
    case 'not_configured':
      return `Postmark isn’t configured for email replies. ${contact}`;
    case 'legacy':
    case 'unverified':
      return `We can’t verify this block. ${contact}`;
    default:
      return `This email can’t be unblocked here. ${contact}`;
  }
}

class DeliveryCheckError extends Error {
  readonly code: string;

  constructor(message: string, code: string) {
    super(message);
    this.code = code;
  }
}

function RecoveryHelp({ onClose }: { onClose: () => void }) {
  if (!defaultSupportWidgetKey) return <span>Contact your server administrator.</span>;
  const client = helpinClient;
  if (!client) return <span>Contact Helpin Support.</span>;
  return (
    <button
      type="button"
      className="font-medium text-foreground underline underline-offset-2"
      onClick={() => {
        onClose();
        client.show();
        client.open();
      }}
    >
      Contact Helpin Support
    </button>
  );
}

type RecoveryProps = {
  scope: DeliveryScope;
  state?: EmailAddressState;
  messageId?: string;
  recipient?: EmailRecipient;
  onContactSupport?: () => void;
  origin?: 'pending' | 'draft' | 'activity' | 'crm' | 'unsent';
};
export function EmailRecovery({
  scope,
  state,
  recipient,
  messageId,
  origin = 'activity',
  onContactSupport,
}: RecoveryProps) {
  const [open, setOpen] = useState(false);
  const [verified, setVerified] = useState(false);
  const [key, setKey] = useState('');
  const client = useQueryClient();
  const address = recipient?.address ?? state?.address;
  const unblock = !!state?.blocked;
  const unsent = origin === 'unsent';
  const view = useThreadDelivery();
  const original = unsent && messageId ? view?.unsent?.[messageId] : undefined;
  const action = unblock ? 'Unblock email' : unsent ? 'Send' : 'Resend';
  const token = [
    action,
    address,
    state?.version,
    recipient?.attempt,
    messageId,
    original?.recipients?.join(','),
  ].join('|');
  const [expected, setExpected] = useState('');
  const mutation = useMutation({
    mutationFn: async () => {
      if (expected !== token) throw new Error('Delivery changed. Check the recipients.');
      const url = unblock
        ? '/email-blocks/' + state?.version + '/unblock'
        : '/messages/' + messageId + '/email-attempts';
      const result = await api.post(path(scope) + url + query(scope.workspaceId), {
        idempotency_key: key,
        ...(unblock
          ? { address, verified }
          : { address: unsent ? '' : address, attempt: unsent ? messageId : recipient?.attempt }),
      });
      if (
        unblock &&
        result.error &&
        (result.code === 'email_provider_suppressed' ||
          result.code === 'email_provider_check_failed' ||
          result.code === 'postmark_manual_block' ||
          result.code === 'postmark_spam_complaint')
      ) {
        throw new DeliveryCheckError(result.error, result.code);
      }
      return unwrap(result);
    },
    onSuccess: () => {
      setOpen(false);
      if (!unblock) toast.success('Email queued');
    },
    onSettled: async () => {
      await client.invalidateQueries({ queryKey: deliveryKey(scope.workspaceId) });
      if (!unblock) await client.invalidateQueries({ queryKey: ['support', scope.workspaceId] });
    },
  });
  if (state?.reason === 'reserved_domain') return null;
  if (unblock && !state.can_unblock)
    return (
      <Hint name="Unblock email unavailable" label={unblockHint(state, scope)}>
        <span className="cursor-help text-muted-foreground">Unblock email</span>
      </Hint>
    );
  if (!unblock && (!messageId || (unsent ? !original?.can_send : !recipient?.can_resend))) return null;
  const deliveryError = unblock && mutation.error instanceof DeliveryCheckError ? mutation.error : null;
  const complaint = deliveryError?.code === 'postmark_spam_complaint';
  const review = complaint || deliveryError?.code === 'postmark_manual_block';
  const note = scope.crm
    ? 'Unblocking won’t send any emails.'
    : origin === 'draft'
      ? 'Unblocking won’t send your draft.'
      : origin === 'pending' || unsent
        ? 'After unblocking, select Send below the message.'
        : 'After unblocking, select Resend. Only this recipient will get a copy.';
  return (
    <>
      <button
        type="button"
        className={actionClass}
        onClick={() => {
          mutation.reset();
          setExpected(token);
          setKey(crypto.randomUUID());
          setVerified(false);
          setOpen(true);
        }}
      >
        {action}
      </button>
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle>{review ? 'Email still blocked' : `${action}?`}</DialogTitle>
            <DialogDescription className="break-words">
              {review
                ? address
                : unblock
                  ? `We’ll check with Postmark first. ${note}`
                  : unsent
                    ? 'Send this email to the original recipients.'
                    : 'Only this recipient will get a copy.'}
            </DialogDescription>
          </DialogHeader>
          {address && !review && <div className="break-all text-sm font-medium">{address}</div>}
          {!unblock &&
            original?.recipients?.map((a) => (
              <div key={a} className="break-all text-sm font-medium">
                {a}
              </div>
            ))}
          {unblock && state.admin_only && !review && (
            <p className="text-xs text-amber-700 dark:text-amber-400">
              {repeatedBounceLabel(state)} · Admin only
            </p>
          )}
          {unblock && !review && (
            <label className="flex items-start gap-2 text-sm">
              <input
                type="checkbox"
                className="mt-1"
                checked={verified}
                onChange={(e) => setVerified(e.target.checked)}
              />
              I’ve verified that this address can receive email.
            </label>
          )}
          {expected !== token && <p role="alert">Delivery changed. Close and review the recipients.</p>}
          {expected === token && mutation.isError && (
            <p role="alert" className="text-sm text-destructive">
              {mutation.error.message}{' '}
              {deliveryError && !complaint && deliveryError.code !== 'email_provider_check_failed' && (
                <RecoveryHelp
                  onClose={() => {
                    setOpen(false);
                    onContactSupport?.();
                  }}
                />
              )}
            </p>
          )}
          <DialogFooter>
            <Button variant="ghost" onClick={() => setOpen(false)}>
              {review ? 'Close' : 'Cancel'}
            </Button>
            {!review && (
              <Button
                disabled={mutation.isPending || (unblock && !verified) || expected !== token}
                onClick={() => mutation.mutate()}
              >
                {unblock && mutation.isPending
                  ? 'Unblocking…'
                  : unblock && mutation.isError
                    ? 'Try again'
                    : action}
              </Button>
            )}
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  );
}

const statuses: Record<string, string> = {
  sent: 'Sent',
  resent: 'Resent',
  delivered: 'Delivered',
  opened: 'Opened',
  bounced: 'Bounced',
  spam_complaint: 'Complaint',
  checking: 'Checking delivery',
  unknown: 'Unknown',
};
export function DeliveryActivity({
  activity,
  scope,
  messageId,
  chat,
  onContactSupport,
}: {
  onContactSupport?: () => void;
  activity: MessageActivity;
  scope: DeliveryScope;
  messageId: string;
  chat?: string;
}) {
  const view = useThreadDelivery();
  return (
    <div className="text-sm">
      {activity.recipients?.map((r) => {
        const state = lookupAddress(view, r.address);
        if (!['bounced', 'spam_complaint'].includes(r.status) || (!state?.blocked && !r.can_resend))
          return null;
        return (
          <div key={r.address} className="flex flex-wrap items-center gap-x-2 gap-y-1 border-b pb-3 text-xs">
            {state?.blocked ? (
              <AlertCircleIcon className="size-4 text-amber-600" />
            ) : (
              <CheckmarkCircle02Icon className="size-4 text-teal-600" />
            )}
            <span className="break-all">
              {r.address} is{' '}
              {state?.blocked
                ? 'blocked'
                : state?.history?.at(-1)?.kind === 'unblocked'
                  ? 'unblocked'
                  : 'eligible for resend'}
              .
            </span>
            <EmailRecovery
              scope={scope}
              state={state}
              recipient={r}
              messageId={messageId}
              onContactSupport={onContactSupport}
            />
          </div>
        );
      })}
      {activity.recipients?.map((r) => (
        <div key={r.address} className="flex items-center gap-2 border-b py-2.5 text-xs">
          <span className="w-6 shrink-0 text-muted-foreground">{r.role}</span>
          <span className="min-w-0 flex-1 break-all">{r.address}</span>
          <span
            className={
              ['bounced', 'spam_complaint'].includes(r.status) ? 'text-destructive' : 'text-muted-foreground'
            }
          >
            {statuses[r.status] ?? 'Unknown'}
          </span>
        </div>
      ))}
      {chat && <div className="border-b py-2.5 text-xs">{chat}</div>}
      <h4 className="my-3 text-xs font-medium text-muted-foreground">Activity</h4>
      <ol className="space-y-3">
        {activity.history?.map((e) => {
          const label =
            e.kind === 'unblocked'
              ? `${e.actor || 'A teammate'} unblocked email delivery`
              : e.kind === 'bounce' || e.kind === 'spam_complaint'
                ? deliveryReason(e.reason)
                : (
                    { open: 'Opened', delivery: 'Delivered', sent: 'Sent', resent: 'Resent' } as Record<
                      string,
                      string
                    >
                  )[e.kind];
          const Icon =
            e.kind === 'bounce' || e.kind === 'spam_complaint'
              ? AlertCircleIcon
              : e.kind === 'open' || e.kind === 'delivery'
                ? TickDouble01Icon
                : e.kind === 'unblocked'
                  ? CheckmarkCircle02Icon
                  : Tick01Icon;
          const state = lookupAddress(view, e.address);
          return (
            <li key={e.id} className="flex items-start gap-2 text-xs">
              <Icon className="size-3.5 shrink-0" />
              <div className="min-w-0 flex-1 break-words">
                {label}
                {e.address ? ' · ' + e.address : ''}
                {e.kind === 'bounce' &&
                  e.reason === 'hard_bounce' &&
                  state &&
                  (state.admin_only || state.bounce_count > 1) && (
                    <div className="mt-1 text-amber-700 dark:text-amber-400">
                      {repeatedBounceLabel(state)} · Admin only
                    </div>
                  )}
              </div>
              <time dateTime={e.at} className="text-muted-foreground">
                {formatTimestamp(e.at)}
              </time>
            </li>
          );
        })}
      </ol>
    </div>
  );
}
