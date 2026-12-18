import {
  AlertCircleIcon,
  BubbleChatIcon,
  Clock01Icon,
  Loading03Icon,
  Mail01Icon,
  SlackIcon,
  TelegramIcon,
  Tick01Icon,
  TickDouble01Icon,
} from '@/lib/icons';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import type { MessageDelivery } from './messageDelivery';

export function MessageDeliveryStatus({
  delivery,
  onClick,
}: {
  delivery: MessageDelivery;
  onClick: () => void;
}) {
  const { channels, state } = delivery;
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <button
          type="button"
          data-slot="message-delivery-status"
          data-delivery-state={state}
          aria-label={`${channels.map((channel) => channel.description).join('; ')}. View message info`}
          onClick={onClick}
          className="group inline-flex min-h-6 shrink-0 items-center gap-1.5 rounded px-0.5 text-muted-foreground transition-colors hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
        >
          {channels.map((deliveryChannel) => {
            const { channel, state: channelState } = deliveryChannel;
            const ChannelIcon =
              channel === 'email'
                ? Mail01Icon
                : channel === 'slack'
                  ? SlackIcon
                  : channel === 'telegram'
                    ? TelegramIcon
                    : BubbleChatIcon;
            const ReceiptIcon =
              channelState === 'read' || channelState === 'delivered'
                ? TickDouble01Icon
                : channelState === 'sent'
                  ? Tick01Icon
                  : channelState === 'queued'
                    ? Clock01Icon
                    : channelState === 'sending'
                      ? Loading03Icon
                      : null;
            return (
              <span
                key={channel}
                data-channel={channel}
                data-failed={channelState === 'failed'}
                aria-hidden="true"
                className={`inline-flex items-center gap-1 ${channelState === 'failed' ? (deliveryChannel.partial ? 'text-amber-700 dark:text-amber-400' : 'text-destructive') : ''}`}
              >
                <ChannelIcon className="size-3" />
                {channelState === 'failed' && !deliveryChannel.label && (
                  <AlertCircleIcon className="size-3" />
                )}
                {deliveryChannel.label && (
                  <span className="text-xs underline-offset-2 group-hover:underline group-focus-visible:underline">
                    {deliveryChannel.label}
                  </span>
                )}
                {ReceiptIcon && (
                  <span
                    data-slot="delivery-receipt"
                    className={channelState === 'read' ? 'text-blue-600 dark:text-blue-400' : ''}
                  >
                    <ReceiptIcon
                      className={`size-3.5 ${channelState === 'sending' ? 'animate-spin motion-reduce:animate-none' : ''}`}
                    />
                  </span>
                )}
              </span>
            );
          })}
        </button>
      </TooltipTrigger>
      <TooltipContent side="top" className="flex-col items-start gap-0.5">
        {channels.map((channel) => (
          <span key={channel.channel} className="break-words">
            {channel.description}
          </span>
        ))}
      </TooltipContent>
    </Tooltip>
  );
}
