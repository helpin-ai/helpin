import { useState } from 'react';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { inboxAliasSettingsHref } from '@/lib/inboxAliasSettings';
import { useWorkspaceStore } from '@/stores/workspaceStore';
import { INBOX_SETUP_LINK_CLASS } from './InboxTableControls';

export function InboxAliasCell({
  emails,
  mailboxId,
  canManage,
}: {
  emails: string[];
  mailboxId?: string;
  canManage: boolean;
}) {
  const [open, setOpen] = useState(false);
  const slug = useWorkspaceStore((state) => state.currentWorkspace?.slug);
  const href = slug && canManage ? inboxAliasSettingsHref(slug, mailboxId, emails.length === 0) : undefined;
  if (!emails.length)
    return href ? (
      <a href={href} className={INBOX_SETUP_LINK_CLASS}>
        Add alias
      </a>
    ) : (
      <span aria-label="No aliases">—</span>
    );
  const more = emails.slice(2);
  return (
    <div className="min-w-0 text-xs">
      {emails.slice(0, 2).map((email, index) => (
        <div key={email} className="flex items-center gap-1">
          <a className="min-w-0 truncate hover:underline" href={href} title={email}>
            {email}
          </a>
          {index === 1 && more.length > 0 && (
            <Tooltip open={open} onOpenChange={setOpen}>
              <TooltipTrigger asChild>
                <button
                  type="button"
                  className="shrink-0 text-muted-foreground"
                  aria-label={`Show ${more.length} more aliases`}
                  onClick={(event) => {
                    event.preventDefault();
                    setOpen(true);
                  }}
                >
                  +{more.length}
                </button>
              </TooltipTrigger>
              <TooltipContent side="bottom" className="p-2">
                <ul className="space-y-1.5">
                  {more.map((address) => (
                    <li key={address} className="break-all">
                      {address}
                    </li>
                  ))}
                </ul>
              </TooltipContent>
            </Tooltip>
          )}
        </div>
      ))}
    </div>
  );
}
