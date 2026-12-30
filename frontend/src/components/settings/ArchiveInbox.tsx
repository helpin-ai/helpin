import { useRef, useState } from 'react';
import { toast } from 'sonner';
import { QuietIconAction, QuietPrimaryAction, QuietTextAction } from '@/components/design-system/quiet';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from '@/components/ui/dialog';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { useSupportEmailRoutes } from '@/hooks/queries/useSupport';
import { Alert01Icon, ArrowRight01Icon, Copy01Icon, InformationCircleIcon, UndoIcon } from '@/lib/icons';
import type { SupportEmailRoute, SupportMailbox } from '@/lib/pmTypes';
import { ForwardingRelativeTime } from './ForwardingRelativeTime';

type ForwardingAddress = Pick<SupportEmailRoute, 'source_address' | 'inbound_address'>;
const guideTitle = 'How to stop forwarding';
const guideAction = 'inline-flex min-h-7 items-center gap-1 text-sm font-medium text-quiet-accent hover:underline underline-offset-4 focus-visible:underline';
const providers = [
  {
    label: 'Gmail',
    steps: [
      <>Open <strong>Settings → See all settings → Forwarding and POP/IMAP</strong>. Some accounts call this tab <strong>Forwarding</strong>.</>,
      <>If the destination matches the address above, select <strong>Disable forwarding</strong> and save changes.</>,
      <>Check <strong>Filters and Blocked Addresses</strong> for filters that forward to this address. Remove only the forwarding action.</>,
    ],
  },
  {
    label: 'Outlook',
    steps: [
      <>In Outlook on the web, open <strong>Settings → Mail → Forwarding</strong> or <strong>Forwarding and IMAP</strong>.</>,
      <>If the destination matches the address above, turn off forwarding and select <strong>Save</strong>.</>,
      <>Check <strong>Mail → Rules</strong> for rules that forward or redirect to this address. Remove only that action.</>,
    ],
  },
  {
    label: 'Other',
    steps: [
      <>Open your email provider’s settings for the original mailbox.</>,
      <>Look for <strong>Forwarding</strong>, <strong>Filters</strong> or <strong>Routing</strong>. Find the rule with the destination above.</>,
      <>Remove only this destination and save your changes. Leave delivery to the original mailbox enabled.</>,
    ],
  },
];

export function ForwardingGuide({ route, compact = false }: { route: ForwardingAddress; compact?: boolean }) {
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(route.inbound_address);
      toast.success('Forwarding address copied');
    } catch {
      toast.error('Select the address and copy it manually.');
    }
  };
  return (
    <Dialog>
      {compact ? (
        <DialogTrigger aria-label={`Paused in Helpin. ${guideTitle}`}
          className="inline-flex min-h-7 items-center gap-1 text-xs text-muted-foreground hover:underline focus-visible:underline">
          Paused in Helpin <InformationCircleIcon className="size-3" aria-hidden />
        </DialogTrigger>
      ) : (
        <DialogTrigger className={guideAction}>
          {guideTitle} <ArrowRight01Icon className="size-4" aria-hidden />
        </DialogTrigger>
      )}
      <DialogContent className="max-h-[90dvh] max-w-full gap-5 overflow-y-auto p-5 sm:max-w-lg sm:p-6">
        <DialogHeader>
          <DialogTitle className="pr-7 text-lg font-semibold leading-tight">{guideTitle}</DialogTitle>
          <DialogDescription className="leading-relaxed text-quiet-text-secondary [overflow-wrap:anywhere]">
            {route.source_address
              ? <>Sign in to the email account for <strong>{route.source_address}</strong>.</>
              : 'Sign in to the email account that forwards to Helpin.'}
            {' '}Remove forwarding only to this Helpin address.
          </DialogDescription>
        </DialogHeader>
        <div className="flex min-w-0 items-center justify-between gap-2 rounded-lg border px-3 py-2">
          <code className="select-all text-xs leading-5 [overflow-wrap:anywhere]">{route.inbound_address}</code>
          <QuietIconAction aria-label="Copy forwarding address" onClick={copy} className="size-8 shrink-0">
            <Copy01Icon className="size-4" />
          </QuietIconAction>
        </div>
        <Tabs defaultValue="Gmail">
          <TabsList variant="quiet" aria-label="Email provider">
            {providers.map(({ label }) => <TabsTrigger key={label} value={label}>{label}</TabsTrigger>)}
          </TabsList>
          {providers.map(({ label, steps }) => (
            <TabsContent key={label} value={label}>
              <ol className="ml-4 list-decimal space-y-3 pt-2 leading-relaxed text-quiet-text-secondary marker:text-quiet-text-tertiary [&_strong]:font-semibold [&_strong]:text-quiet-text-primary">
                {steps.map((step, index) => <li key={index} className="pl-1">{step}</li>)}
              </ol>
            </TabsContent>
          ))}
        </Tabs>
        <p className="border-t pt-4 text-xs leading-relaxed text-quiet-text-secondary">
          Can’t find the rule? Ask your email administrator to check organization-wide routing for this address.
        </p>
      </DialogContent>
    </Dialog>
  );
}

interface ArchiveDialogProps {
  workspaceId: string;
  mailbox: Pick<SupportMailbox, 'id' | 'name'>;
  pending: boolean;
  onClose: () => void;
  onArchive: () => void;
}

export function ArchiveInboxDialog({ workspaceId, mailbox, pending, onClose, onArchive }: ArchiveDialogProps) {
  const cancel = useRef<HTMLButtonElement>(null);
  const routes = useSupportEmailRoutes(workspaceId);
  const route = routes.data?.find(item => item.mailbox_id === mailbox.id && item.active);
  return (
    <Dialog open onOpenChange={open => { if (!open && !pending) onClose(); }}>
      <DialogContent className="max-h-[90dvh] max-w-full gap-5 overflow-y-auto p-5 sm:max-w-[460px] sm:p-6"
        showCloseButton={!pending} onOpenAutoFocus={event => {
          event.preventDefault();
          cancel.current?.focus();
        }}>
        <DialogHeader className="gap-2">
          <DialogTitle className="pr-7 text-lg font-semibold leading-tight [overflow-wrap:anywhere]">Archive {mailbox.name}?</DialogTitle>
          <DialogDescription className="leading-relaxed text-quiet-text-secondary">
            Existing conversations stay here. Helpin will stop opening new conversations in this inbox and pause its routing rules.
          </DialogDescription>
        </DialogHeader>
        {routes.isError ? (
          <p role="alert">Couldn’t check email forwarding. <button className={guideAction} onClick={() => void routes.refetch()}>Try again</button></p>
        ) : routes.isPending ? (
          <p role="status">Checking email forwarding…</p>
        ) : route && (
          <div className="flex gap-3 border-y py-4">
            <Alert01Icon className="mt-0.5 size-4 shrink-0 text-quiet-accent" aria-hidden />
            <div className="min-w-0 space-y-1">
              <h3 className="font-semibold">Turn off forwarding in your email provider</h3>
              <p className="leading-relaxed text-quiet-text-secondary [overflow-wrap:anywhere]">
                {route.source_address
                  ? <>Your provider may still send mail for <strong>{route.source_address}</strong> to Helpin. </>
                  : 'Your provider may still forward mail to Helpin. '}
                New forwarded emails will be discarded. Replies to existing conversations can still arrive.
              </p>
              <ForwardingGuide route={route} />
            </div>
          </div>
        )}
        <DialogFooter className="flex-row items-center justify-end gap-5 sm:gap-5">
          <QuietTextAction ref={cancel} onClick={onClose} disabled={pending} className="focus-visible:underline">Cancel</QuietTextAction>
          <QuietPrimaryAction disabled={pending || !routes.isSuccess} onClick={onArchive}>{pending ? 'Archiving…' : 'Archive inbox'}</QuietPrimaryAction>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

export function ArchivedForwardingNotices({ mailboxes, onRestore, restoring }: {
  mailboxes: SupportMailbox[];
  onRestore: (box: SupportMailbox) => void;
  restoring: boolean;
}) {
  const [cutoff] = useState(() => Date.now() - 7 * 86400000);
  const archived = mailboxes.filter(box => !box.active && box.archived_forwarding?.last_received_at &&
    Date.parse(box.archived_forwarding.last_received_at) > cutoff);
  if (!archived.length) return null;
  return (
    <section aria-label="Archived inbox forwarding" className="divide-y rounded-lg border border-border/70 bg-card">
      {archived.map(box => {
        const route = box.archived_forwarding!;
        const since = new Date(route.since).toLocaleDateString('en-US', { month: 'long', day: 'numeric', year: 'numeric' });
        return (
          <div key={box.id} className="flex gap-3 p-4 text-sm">
            <Alert01Icon className="mt-0.5 size-[17px] shrink-0 text-quiet-accent" aria-hidden />
            <div className="min-w-0 space-y-1 [overflow-wrap:anywhere]">
              <h3 className="font-semibold text-quiet-text-primary">
                Email forwarding is still active for an archived inbox
              </h3>
              <p className="leading-relaxed text-quiet-text-secondary">
                Helpin discards new emails forwarded to <strong>{box.name}</strong>
                {route.source_address && <> ({route.source_address})</>}. Replies to existing conversations can still arrive.
              </p>
              <p className="flex flex-wrap gap-x-3 gap-y-0.5 text-xs leading-5 text-quiet-text-tertiary">
                <span>{route.count.toLocaleString()} {route.count === 1 ? 'email' : 'emails'} since {since}</span>
                {route.last_received_at && <span>Last received <ForwardingRelativeTime value={route.last_received_at} /></span>}
              </p>
              <div className="flex flex-wrap items-center gap-x-5 gap-y-1 pt-1">
                <ForwardingGuide route={route} />
                <QuietTextAction disabled={restoring} onClick={() => onRestore(box)} className="min-h-7 gap-1 focus-visible:underline">
                  <UndoIcon className="size-3.5" /> Restore inbox
                </QuietTextAction>
              </div>
            </div>
          </div>
        );
      })}
    </section>
  );
}
