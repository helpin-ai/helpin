import { useRef, useState } from 'react';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { QuietPrimaryAction, QuietTextAction } from '@/components/design-system/quiet';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import { Checkbox } from '@/components/ui/checkbox';
import {
  deliveryKey,
  DeliveryCheckError,
  lookupAddress,
  unblockEmail,
  useEmailDeliveryQuery,
} from '@/components/support/emailDeliveryState';
import { UnblockHint } from '@/components/support/emailDeliveryHistory';
import type { DeliveryRecord } from '@/hooks/queries/useWorkspaceEmailDelivery';
import { Loading03Icon } from '@/lib/icons';
import { EmailType, Reason, Thread, When } from './EmailDeliveryRows';

const explanations: Record<string, string> = {
  hard_bounce: 'The recipient’s mail server permanently rejected an email to this address.',
  complaint: 'The recipient marked a Support email as spam. Use chat if they contact you again.',
  inactive: 'Postmark marked this address as inactive and stopped delivery.',
  manual: 'Delivery to this address was turned off in Postmark.',
  unsubscribed: 'This contact opted out of all CRM email sequences.',
};

type Props = {
  workspaceId: string;
  slug: string;
  row: DeliveryRecord;
  close: () => void;
  onUnblock: () => void;
};

export function EmailBlockReview({ workspaceId, slug, row, close, onUnblock }: Props) {
  const client = useQueryClient();
  const [confirmed, setConfirmed] = useState(false);
  const key = useRef<string | null>(null);
  // Reuse the conversation's current eligibility. Sequence opt-outs are immutable
  // here and must never request a Support record, even for a shared address.
  const scope = { workspaceId, id: row.source === 'support' ? row.conversation_id : '' };
  const details = useEmailDeliveryQuery(scope);
  const state = lookupAddress(details.data, row.address);
  const current =
    row.source === 'support' &&
    !details.isError &&
    !details.data?.sample_conversation &&
    state?.blocked &&
    state.version === row.version;
  const mutation = useMutation({
    mutationFn: async () => {
      if (!current || !state?.can_unblock || !confirmed)
        throw new Error('Review the current block before unblocking.');
      key.current ??= crypto.randomUUID();
      await unblockEmail(scope, state, key.current, confirmed);
    },
    onSuccess: onUnblock,
    onSettled: () => client.invalidateQueries({ queryKey: deliveryKey(workspaceId) }),
  });
  const pending = mutation.isPending;
  const rejected =
    mutation.error instanceof DeliveryCheckError && mutation.error.code !== 'email_provider_check_failed';
  const canUnblock = current && state?.can_unblock && !rejected;
  const explanation = explanations[row.reason] ?? 'This address is blocked for Support email.';
  function restriction() {
    if (row.source === 'crm') return 'This opt-out doesn’t block Support replies. You can’t remove it here.';
    if (details.isPending) return 'Checking the current block…';
    if (details.isError)
      return (
        <>
          Couldn’t load the current block.{' '}
          <QuietTextAction onClick={() => void details.refetch()}>Try again</QuietTextAction>
        </>
      );
    if (!current || !state)
      return 'This block has changed or the recipient is no longer on the conversation. Check the conversation before sending.';
    return <UnblockHint state={state} scope={scope} />;
  }
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !pending) close();
      }}
    >
      <DialogContent
        showCloseButton={!pending}
        className="w-full max-w-[100%] sm:max-w-[460px] gap-0 p-0 overflow-hidden"
        onOpenAutoFocus={(e) => {
          e.preventDefault();
          (e.currentTarget as HTMLElement).focus();
        }}
      >
        <div className="max-h-[calc(100dvh-2rem)] overflow-y-auto">
          <DialogHeader className="px-6 pt-6 pb-5 pr-12">
            <DialogTitle>Review email block</DialogTitle>
            <DialogDescription className="text-sm break-all text-quiet-text-secondary">
              {row.address}
            </DialogDescription>
          </DialogHeader>
          <div className="px-6 pb-6">
            <dl className="grid grid-cols-[auto_minmax(0,1fr)] items-center gap-x-6 gap-y-3 border-y border-quiet-divider-strong py-4 text-sm">
              <dt className="text-quiet-text-secondary">Applies to</dt>
              <dd>
                <EmailType row={row} />
              </dd>
              <dt className="text-quiet-text-secondary">Reason</dt>
              <dd className="font-medium">
                <Reason row={row} />
              </dd>
              <dt className="text-quiet-text-secondary">Blocked since</dt>
              <dd>
                <When row={row} />
              </dd>
              {row.source === 'support' && (
                <>
                  <dt className="text-quiet-text-secondary">Conversation</dt>
                  <dd className="min-w-0">
                    <Thread slug={slug} row={row} />
                  </dd>
                </>
              )}
            </dl>
            <p className="mt-5 text-sm leading-relaxed text-quiet-text-primary">{explanation}</p>
            {canUnblock ? (
              <>
                <p className="mt-2 text-sm leading-relaxed text-quiet-text-secondary">
                  Helpin will check with Postmark first. Only future Support emails are affected. Nothing will
                  be resent.
                </p>
                <label className="mt-5 flex items-start gap-2.5 text-sm text-quiet-text-primary cursor-pointer">
                  <Checkbox
                    className="mt-0.5"
                    checked={confirmed}
                    disabled={pending}
                    onCheckedChange={(v) => setConfirmed(v === true)}
                  />
                  <span>I’ve verified that this address can receive email.</span>
                </label>
              </>
            ) : (
              !rejected && (
                <p role="status" className="mt-2 text-sm leading-relaxed text-quiet-text-secondary">
                  {restriction()}
                </p>
              )
            )}
            {mutation.error && (
              <p role="alert" className="mt-3 text-sm text-destructive">
                {mutation.error instanceof DeliveryCheckError
                  ? mutation.error.message
                  : 'Couldn’t verify this block. Refresh the list and check the recipient again.'}
              </p>
            )}
          </div>
          <DialogFooter className="flex-row items-center justify-end gap-5 px-6 pb-6 pt-1">
            <QuietTextAction disabled={pending} onClick={close} className="min-h-8">
              {canUnblock ? 'Cancel' : 'Close'}
            </QuietTextAction>
            {canUnblock && (
              <QuietPrimaryAction disabled={!confirmed || pending} onClick={() => mutation.mutate()}>
                {pending ? (
                  <>
                    <Loading03Icon aria-hidden className="animate-spin size-4" />
                    Checking…
                  </>
                ) : (
                  'Unblock Support email'
                )}
              </QuietPrimaryAction>
            )}
          </DialogFooter>
        </div>
      </DialogContent>
    </Dialog>
  );
}
