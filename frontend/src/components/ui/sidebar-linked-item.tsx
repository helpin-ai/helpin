import type { ReactNode } from 'react';
import { toast } from 'sonner';
import { Delete01Icon, Link01Icon, ViewIcon } from '@/lib/icons';
import { useConfirm } from './confirm-dialog';
import { DropdownMenuItem, DropdownMenuSeparator } from './dropdown-menu';
import { RowActionArea, RowActionMenu } from './row-actions';

export function CopyLinkMenuItem({ href }: { href: string }) {
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(new URL(href, window.location.origin).href);
      toast.success('Link copied to clipboard');
    } catch {
      toast.error('Failed to copy link');
    }
  };
  return <DropdownMenuItem onSelect={copy}><Link01Icon />Copy link</DropdownMenuItem>;
}

export function RemoveLinkMenuItem({ label, description, onRemove }: {
  label: string;
  description: string;
  onRemove: () => void;
}) {
  const confirm = useConfirm();
  const remove = async () => {
    const confirmed = await confirm({
      title: `${label}?`,
      description,
      confirmText: label,
      variant: 'destructive',
    });
    if (confirmed) onRemove();
  };
  return (
    <>
      <DropdownMenuSeparator />
      <DropdownMenuItem variant="destructive" onSelect={remove}>
        <Delete01Icon />
        {label}
      </DropdownMenuItem>
    </>
  );
}

export function SidebarLinkedItem({
  name, kind, href, onOpen, onUnlink, children, parent,
}: {
  name: string;
  kind: string;
  href?: string;
  onOpen: () => void;
  onUnlink?: () => void;
  children: ReactNode;
  parent: 'task' | 'conversation';
}) {
  return (
    <RowActionArea
      className="group rounded-md text-xs transition-colors hover:bg-quiet-hover has-[:focus-visible]:bg-quiet-hover"
      actions={
        <RowActionMenu label={`Open actions for ${name}`}>
          <DropdownMenuItem onSelect={onOpen}><ViewIcon />Open {kind}</DropdownMenuItem>
          {href && <CopyLinkMenuItem href={href} />}
          {onUnlink && (
            <RemoveLinkMenuItem
              label={`Unlink ${kind}`}
              description={`Remove “${name}” from this ${parent}? The ${kind} will stay in Helpin.`}
              onRemove={onUnlink}
            />
          )}
        </RowActionMenu>
      }
    >
      <button
        type="button"
        className="flex min-w-0 flex-1 items-center gap-2 px-1 py-1.5 text-left"
        onClick={onOpen}
      >
        {children}
      </button>
    </RowActionArea>
  );
}
