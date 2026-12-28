import { useEffect, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { toast } from 'sonner';
import { QuietTextAction } from '@/components/design-system/quiet';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { ArrowRight01Icon, CheckmarkCircle02Icon, Clock01Icon, Mail01Icon, Shield01Icon } from '@/lib/icons';
import type { SupportConversation, SupportEmailVerification } from '@/lib/pmTypes';
import { queryKeys } from '@/lib/queryKeys';
import { unwrapRequired } from '@/lib/queryUtils';
import { supportService } from '@/lib/services/supportService';
import { formatMessageTime } from './helpers';
import { firstDisplayNamePart } from './supportSystemEvent';
import { SupportThreadStatus } from './SupportThreadStatus';

type Props = { conversation: SupportConversation };
const explanation = 'Only the visitor can request a code in the chat widget. This checks access to their email. Check account permissions separately.';
const isWaiting = (s: SupportEmailVerification) => s.state === 'offered' || s.state === 'sent';

function verificationInstructions(status: SupportEmailVerification, visitor: string) {
  if (status.state === 'offered') {
    return <>No code has been sent yet. Ask {visitor} to select <strong className="font-medium">Send code</strong> in the chat widget.</>;
  }
  if (status.state === 'sent') {
    return !status.visitor_resend_limit_reached
      ? <>We emailed a code. If it hasn’t arrived after a minute, ask {visitor} to select <strong className="font-medium">Resend code</strong> in the chat widget.</>
      : <>No more codes can be sent for this request. Ask {visitor} to enter the most recent code in the chat widget.</>;
  }
  if (status.state === 'skipped') {
    return <>Ask {visitor} to sign in to view private details. Don’t share those details in chat or by email.</>;
  }
  return null;
}

function requestLabel(status: SupportEmailVerification, name: string) {
  if (status.state === 'expired' || status.state === 'skipped') return 'Request email verification again';
  return name ? `Ask ${name} to verify their email` : 'Ask the visitor to verify their email';
}

function useVerification(c: SupportConversation) {
  const client = useQueryClient();
  const key = queryKeys.support.emailVerification(c.workspace_id, c.id);
  const email = c.customer_email;
  const enabled = c.channel === 'widget' && !c.merged_into_id && !c.anonymized_at && c.status !== 'spam';
  const query = useQuery({
    queryKey: key,
    enabled,
    queryFn: async () => ({
      email, status: unwrapRequired(await supportService.emailVerification(c.workspace_id, c.id), 'Check email verification'),
    }),
    staleTime: 0,
    retry: false,
    refetchInterval: query => {
      const current = query.state.data?.status;
      if (!current) return false;
      if (isWaiting(current)) return 20_000;
      const refreshAt = current.request_again_at ?? current.expires_at;
      if (!refreshAt) return false;
      // Session expiry can exceed the browser's maximum timer duration.
      return Math.min(86_400_000, Math.max(1000, Date.parse(refreshAt) - Date.now() + 500));
    },
  });
  const { data, refetch } = query;
  useEffect(() => {
    if (enabled && data && data.email !== email) void refetch({ cancelRefetch: false });
  }, [enabled, data, email, refetch]);
  const request = useMutation({
    mutationFn: async () => {
      if (!email) throw new Error('No email address');
      return unwrapRequired(await supportService.requestEmailVerification(c.workspace_id, c.id, email), 'Request verification');
    },
    onSuccess: status => {
      client.setQueryData(key, { email, status });
      void client.invalidateQueries({ queryKey: queryKeys.support.messages(c.workspace_id, c.id) });
    },
    onError: () => {
      toast.error('Couldn’t request verification. Check the email address and active chat session.');
      void client.invalidateQueries({ queryKey: key });
    },
  });
  const status = enabled && !query.isError && query.data?.email === email ? query.data?.status : undefined;
  const name = firstDisplayNamePart(c.customer_name);
  const action = status?.state === 'skipped' && status.request_again_at && status.guidance !== 'authenticate' ? (
    <span className="col-start-2 text-xs leading-5 text-quiet-text-tertiary">
      You can request verification again at <time dateTime={status.request_again_at}>{formatMessageTime(status.request_again_at)}</time>.
    </span>
  ) : status?.can_request && status.guidance !== 'authenticate' && email && (
    <QuietTextAction
      className="col-start-2 min-h-7 justify-self-start gap-1 whitespace-normal text-left text-xs font-semibold text-quiet-text-primary hover:underline focus-visible:underline focus-visible:underline-offset-4"
      disabled={request.isPending}
      onClick={() => request.mutate()}
    >
      {request.isPending ? 'Requesting…' : requestLabel(status, name)}
      <ArrowRight01Icon className="size-3.5 shrink-0" />
    </QuietTextAction>
  );
  const instructions = status && status.guidance !== 'authenticate' && verificationInstructions(status, name || 'the visitor');
  return { status, name, action, instructions };
}

export function VerificationNotice({ conversation: c }: Props) {
  const { status, name, action, instructions } = useVerification(c);
  if (!status || c.status === 'resolved') return null;
  const visitor = name || 'the visitor';
  const waiting = isWaiting(status);
  const access = status.guidance === 'authenticate';
  const verified = status.state === 'verified' || status.state === 'signed';
  if (!access && (verified || (!waiting && !status.guidance))) return null;

  let title = 'Avoid sending information to the wrong person';
  let text = <>Anyone can enter an email address in chat. Before sharing sensitive details, make sure {visitor} can access <strong className="font-medium [overflow-wrap:anywhere]">{c.customer_email}</strong>.</>;
  if (access) {
    title = 'Check account access';
    text = status.state === 'signed'
      ? <>The app verified {visitor}’s identity. Check their account permissions before making changes.</>
      : <>Ask {visitor} to sign in or use account recovery before making changes. An email code alone can’t authorize account changes.</>;
  } else if (waiting) {
    title = name ? `Waiting for ${name} to verify their email` : 'Waiting for email verification';
  } else if (status.state === 'skipped') {
    title = name ? `${name} hasn’t verified their email` : 'Email not verified';
  } else if (status.state === 'locked' || status.state === 'unavailable' || !c.customer_email) {
    title = 'Check the recipient before sharing private details';
    text = <>Email verification is unavailable for this chat. Direct {visitor} to their signed-in account.</>;
  } else if (status.state === 'expired') {
    title = 'Email verification expired';
    text = <>Ask {visitor} to verify again if you still need to share private details.</>;
  } else if (status.guidance === 'review') {
    title = 'Check what the visitor needs';
    text = <>You can share instructions here. Check the recipient before sending private details.</>;
  }
  return (
    <SupportThreadStatus
      title={title}
      icon={waiting ? Clock01Icon : access ? Shield01Icon : Mail01Icon}
      helpLabel="About email verification"
      detail={explanation}
      action={action}
    >
      {instructions || text}
    </SupportThreadStatus>
  );
}

export function VerificationIndicator({ conversation }: Props) {
  const { status, action, instructions } = useVerification(conversation);
  const [open, setOpen] = useState(false);
  if (!status) return null;
  if (status.state === 'verified' || status.state === 'signed') {
    const label = status.state === 'signed' ? 'Identity verified by the signed-in app' : 'Email verified for this chat';
    return (
      <Tooltip open={open} onOpenChange={setOpen}>
        <TooltipTrigger asChild>
          <button type="button" aria-label={label} onClick={() => setOpen(true)}
            className="shrink-0 rounded-sm text-quiet-positive focus-visible:ring-2 focus-visible:ring-ring/50">
            <CheckmarkCircle02Icon className="size-3.5" />
          </button>
        </TooltipTrigger>
        <TooltipContent side="bottom" className="max-w-60 text-xs leading-5">{label}. Check account permissions separately.</TooltipContent>
      </Tooltip>
    );
  }
  const label = isWaiting(status) ? 'Waiting for email verification' : 'Email not verified';
  return (
    <Popover>
      <PopoverTrigger asChild>
        <button type="button" aria-label={label} title={label}
          className="shrink-0 rounded-sm text-quiet-text-tertiary hover:text-quiet-text-primary focus-visible:ring-2 focus-visible:ring-ring/50">
          {isWaiting(status) ? <Clock01Icon className="size-3.5" /> : <Shield01Icon className="size-3.5" />}
        </button>
      </PopoverTrigger>
      <PopoverContent side="bottom" collisionPadding={12} sideOffset={7} className="w-72 max-w-[90vw] items-start gap-1.5 text-xs leading-5">
        <p className="font-semibold">{label}</p>
        <p className="text-quiet-text-secondary">{instructions || explanation}</p>
        {action}
      </PopoverContent>
    </Popover>
  );
}
