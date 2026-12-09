import { usePermissions, useWorkspaceAccess } from '@/hooks/queries/useSession';
import { useUpdateConversationEmailRecipients } from '@/hooks/queries/useSupport';
import { inboxAliasSettingsHref } from '@/lib/inboxAliasSettings';
import type { SupportConversation, SupportMessage, SupportReturnedEmail } from '@/lib/pmTypes';

function ReceiptHeaders({ receipt }: { receipt: SupportReturnedEmail }) {
  const headers = [
    ['Received', new Date(receipt.received_at).toLocaleString()],
    ['From', receipt.from],
    ['To', receipt.to],
    ['CC', receipt.cc?.join(', ')],
    ['BCC', receipt.bcc?.join(', ')],
    ['Delivered to', receipt.recipient],
    ['Message-ID', receipt.message_id],
    ['In-Reply-To', receipt.in_reply_to],
  ];
  return (
    <dl className="grid min-w-0 grid-cols-[auto_1fr] gap-x-3 gap-y-1">
      {headers
        .filter(([, value]) => value)
        .map(([label, value]) => (
          <div key={label} className="contents">
            <dt>{label}</dt>
            <dd className="min-w-0 break-all text-foreground">{value}</dd>
          </div>
        ))}
    </dl>
  );
}

export function ReturnedEmailDisclosure({
  workspaceId,
  slug,
  message,
  conversation,
  readOnly,
}: {
  workspaceId: string;
  slug: string;
  message: SupportMessage;
  conversation?: SupportConversation;
  readOnly: boolean;
}) {
  const update = useUpdateConversationEmailRecipients(workspaceId);
  const permissions = usePermissions(useWorkspaceAccess(workspaceId).data);
  const canRemove = !readOnly && permissions.has('support.edit');
  const canAdd = !readOnly && !!slug && permissions.has('support.admin');
  const sentCC = new Set((message.email_cc || []).map((address) => address.trim().toLowerCase()));
  const currentCC = (conversation?.email_cc || []).filter((address) =>
    sentCC.has(address.trim().toLowerCase()),
  );
  const deliveredTo = new Set(
    message.returned_emails?.map((receipt) => receipt.recipient?.trim().toLowerCase()),
  );
  const knownRoute = [...sentCC].some((address) => deliveredTo.has(address));
  // Once a candidate has been removed, avoid suggesting the remaining people
  // as the cause of the same historical receipt without delivery evidence.
  const candidates = knownRoute
    ? currentCC.filter((address) => deliveredTo.has(address.trim().toLowerCase()))
    : currentCC.length === sentCC.size
      ? currentCC
      : [];
  const choices =
    conversation &&
    candidates.map((address) => (
      <li key={address} className="flex flex-wrap items-baseline gap-x-3 gap-y-1">
        <span className="break-all text-foreground">{address}</span>
        {canRemove && (
          <button
            type="button"
            className="underline underline-offset-2"
            disabled={update.isPending}
            aria-label={`Remove ${address} from this conversation’s CC`}
            onClick={() =>
              update.mutate({ conversationId: conversation.id, payload: { remove_cc_email: address } })
            }
          >
            Remove from CC
          </button>
        )}
        {canAdd && (
          <a
            className="underline underline-offset-2"
            href={inboxAliasSettingsHref(slug, conversation.mailbox_id, true, address)}
            aria-label={`Add ${address} as an inbox alias`}
          >
            Add as inbox alias
          </a>
        )}
      </li>
    ));
  return (
    <details className="mt-1 ml-auto w-fit max-w-full rounded-md text-xs text-muted-foreground">
      <summary className="cursor-pointer rounded-sm py-1 focus-visible:outline-ring">
        This inbox received a copy of this reply.
      </summary>
      <div className="my-1 space-y-3 border-l pl-3">
        {message.returned_emails?.map((receipt, index) => (
          <ReceiptHeaders key={index} receipt={receipt} />
        ))}
        {choices &&
          candidates.length > 0 &&
          (canRemove || canAdd) &&
          (candidates.length === 1 ? (
            <div>
              <p className="mb-1">
                {knownRoute
                  ? 'The copy was delivered to this CC address.'
                  : 'This address was copied on the reply and is still in CC.'}
              </p>
              <ul>{choices}</ul>
            </div>
          ) : (
            <details>
              <summary className="cursor-pointer">Review CC recipients</summary>
              <p className="my-1">
                These addresses were copied on the reply. Remove an address for this conversation, or add it
                as an alias if it belongs to your inbox.
              </p>
              <ul className="space-y-2">{choices}</ul>
            </details>
          ))}
      </div>
    </details>
  );
}
