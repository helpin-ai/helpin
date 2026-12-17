import { useHelpin } from '@helpin-ai/react';
import { defaultSupportWidgetKey } from '@edition/config';
import { helpinClient } from '@/lib/helpin';
import { QuietTextAction } from '@/components/design-system/quiet';

function ContactSupport() {
  const { show, open } = useHelpin();
  return (
    <QuietTextAction
      onClick={() => {
        show();
        open();
      }}
    >
      Contact support
    </QuietTextAction>
  );
}

export function EmailPauseBanner({
  slug,
  canReview,
  inSettings = false,
}: {
  slug: string;
  canReview: boolean;
  inSettings?: boolean;
}) {
  return (
    <div
      role="alert"
      className="flex shrink-0 flex-wrap items-center gap-x-4 gap-y-1 border-b border-destructive/25 bg-destructive/5 px-4 py-2 text-sm"
    >
      <span className="font-medium text-destructive">Outgoing email temporarily paused</span>
      <span className="text-quiet-text-secondary">Too many emails bounced. Chat is still available.</span>
      {canReview && !inSettings && (
        <a
          className="font-medium hover:underline"
          href={`/w/${encodeURIComponent(slug)}/settings/inboxes-routing?tab=delivery`}
        >
          Review details
        </a>
      )}
      {canReview ? (
        helpinClient ? (
          <ContactSupport />
        ) : (
          <span>
            {defaultSupportWidgetKey
              ? 'Contact Helpin Support to restore sending.'
              : 'Contact your server administrator to restore sending.'}
          </span>
        )
      ) : (
        <span>Contact your workspace admin.</span>
      )}
    </div>
  );
}
