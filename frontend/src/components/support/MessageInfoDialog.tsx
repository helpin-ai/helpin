import { DeliveryActivity, EmailRecovery } from './emailDeliveryHistory';
import { deliveryReason, lookupAddress, useThreadDelivery, type MessageActivity } from './emailDeliveryState';
import { Copy01Icon } from '@/lib/icons';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { useMessageInfo } from '@/hooks/queries/useSupport';
import { buildMessageInfoRows } from './messageInfoRows';
import { formatTimestamp } from './helpers';

interface MessageInfoDialogProps {
  activity?: MessageActivity;
  chat?: string;
  workspaceId: string;
  conversationId: string;
  messageId: string;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onViewEmail?: () => void;
}

function formatValue(value: string | boolean | null | undefined) {
  if (typeof value === 'boolean') return value ? 'Yes' : 'No';
  return value?.trim() || 'No';
}

export function MessageInfoDialog({
  workspaceId,
  conversationId,
  messageId,
  open,
  onOpenChange,
  onViewEmail,
  activity,
  chat,
}: MessageInfoDialogProps) {
  const { data: info, isLoading } = useMessageInfo(workspaceId, conversationId, messageId, open);
  const rows = info ? buildMessageInfoRows(info) : [];
  const view = useThreadDelivery();
  const unsent = view?.unsent?.[messageId];
  const scope = { workspaceId, id: conversationId };
  const isActivity = !!activity || !!unsent;

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[85vh] overflow-y-auto sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>{isActivity ? 'Message activity' : 'Message info'}</DialogTitle>
          <DialogDescription className="sr-only">
            Delivery and author details for this support message.
          </DialogDescription>
        </DialogHeader>
        {unsent && (
          <div className="space-y-2 text-sm">
            {unsent.blocked?.map((address) => {
              const state = lookupAddress(view, address);
              return (
                <div key={address} className="flex flex-wrap items-center gap-2">
                  <span className="break-all">{address} is blocked.</span>
                  <EmailRecovery
                    scope={scope}
                    origin="unsent"
                    state={state}
                    messageId={messageId}
                    onContactSupport={() => onOpenChange(false)}
                  />
                  <p className="w-full text-xs text-muted-foreground">
                    {deliveryReason(state?.reason)}
                    {state?.at && ' · ' + formatTimestamp(state.at)}
                  </p>
                </div>
              );
            })}
            <div className="flex flex-wrap gap-2">
              {unsent.checking ? 'Checking delivery' : 'Email not sent'}
              {unsent.can_send && <EmailRecovery scope={scope} origin="unsent" messageId={messageId} />}
            </div>
            {unsent.recipients?.map((address) => {
              const event = lookupAddress(view, address)?.history?.at(-1);
              return (
                <div key={address} className="break-all text-xs text-muted-foreground">
                  {address}
                  {event?.kind === 'unblocked' && (
                    <>
                      {' '}
                      · Unblocked by {event.actor} · {formatTimestamp(event.at)}
                    </>
                  )}
                </div>
              );
            })}
            {chat && <p className="text-xs">{chat}</p>}
          </div>
        )}
        {activity && (
          <DeliveryActivity
            onContactSupport={() => onOpenChange(false)}
            scope={{ workspaceId, id: conversationId }}
            activity={activity}
            messageId={messageId}
            chat={chat}
          />
        )}
        <details open={!isActivity} className="min-w-0">
          <summary className={isActivity ? 'mb-2 cursor-pointer text-xs text-muted-foreground' : 'hidden'}>
            Message info
          </summary>
          {isLoading ? (
            <div className="py-6 text-sm text-muted-foreground">Loading...</div>
          ) : info ? (
            <div className="divide-y divide-border rounded-lg border">
              {rows
                .filter(([label]) => !isActivity || !['Email status', 'Read'].includes(label))
                .map(([label, value]) => (
                  <div
                    key={label}
                    className="grid grid-cols-[6.5rem_minmax(0,1fr)] items-start gap-3 sm:grid-cols-[8rem_minmax(0,1fr)] px-3 py-2 text-sm"
                  >
                    <div className="text-muted-foreground">{label}</div>
                    <div className="flex min-w-0 items-start justify-between gap-2">
                      <span className="min-w-0 whitespace-pre-wrap [overflow-wrap:anywhere]">
                        {formatValue(value)}
                      </span>
                      {label === 'Identifier' && (
                        <Button
                          type="button"
                          variant="ghost"
                          size="icon-sm"
                          className="shrink-0"
                          onClick={() => void navigator.clipboard?.writeText(info.id)}
                          aria-label="Copy message identifier"
                        >
                          <Copy01Icon className="h-4 w-4" />
                        </Button>
                      )}
                    </div>
                  </div>
                ))}
            </div>
          ) : (
            <div className="py-6 text-sm text-muted-foreground">Message details are unavailable.</div>
          )}
          {info?.email_direction && onViewEmail && (
            <Button variant="link" className="h-auto justify-self-start p-0" onClick={onViewEmail}>
              View original email
            </Button>
          )}
          {info?.original_text && (
            <div className="space-y-2 text-sm">
              <p className="text-muted-foreground">Original reply</p>
              <p dir="auto" className="max-h-48 overflow-auto whitespace-pre-wrap break-words">
                {info.original_text}
              </p>
            </div>
          )}
        </details>
      </DialogContent>
    </Dialog>
  );
}
