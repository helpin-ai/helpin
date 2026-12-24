import { useEffect, useState } from 'react';
import { ConfirmDialog } from '@/components/pm/ConfirmDialog';
import { QuietTextAction } from '@/components/design-system/quiet';
import { useRotateWidgetSigningSecret } from '@/hooks/queries/useSupport';
import { WebhookSecretDialog } from '../webhooks/WebhookSecretDialog';

interface WidgetSigningSecretProps {
  workspaceId: string;
  configured: boolean;
  canManage: boolean;
  enforced: boolean;
  eventsConfigured?: boolean;
  shared?: boolean;
  signingUntil?: number;
  eventsUntil?: number;
}

type Credential = 'signing' | 'events';
type Rotation = { kind: Credential; overlap: boolean };
const labels = { signing: 'Signing secret', events: 'Server event key' };

/** Only the issuing administrator sees the new credential, once. */
export function WidgetSigningSecret(props: WidgetSigningSecretProps) {
  if (!props.canManage) {
    return <p className="text-sm text-quiet-text-secondary">Only workspace admins can issue server credentials.</p>;
  }
  return <CredentialControls key={props.workspaceId} {...props} />;
}

function CredentialControls({ workspaceId, configured, enforced, eventsConfigured, shared, signingUntil, eventsUntil }: WidgetSigningSecretProps) {
  const [pending, setPending] = useState<Rotation | null>(null);
  const [issued, setIssued] = useState<{ kind: Credential; value: string; until?: number } | null>(null);
  const [error, setError] = useState('');
  const rotate = useRotateWidgetSigningSecret(workspaceId);
  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    const next = Math.min(...[signingUntil, eventsUntil].map(value => (value ?? 0) * 1000).filter(value => value > now));
    if (!Number.isFinite(next)) return;
    const timer = window.setTimeout(() => setNow(Date.now()), Math.max(0, next - Date.now()));
    return () => window.clearTimeout(timer);
  }, [signingUntil, eventsUntil, now]);

  async function issue() {
    if (!pending || rotate.isPending) return;
    setError('');
    try {
      const result = await rotate.mutateAsync(pending);
      setIssued({ kind: pending.kind, value: result.secret_key, until: result.previous_valid_until });
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not issue the credential.');
    } finally {
      rotate.reset();
    }
  }

  const signing = pending?.kind === 'signing';
  const existing = signing ? configured : eventsConfigured;
  const title = signing ? 'signing secret' : 'server event key';
  const action = !existing ? 'Generate' : pending?.overlap ? 'Rotate' : 'Replace immediately';
  const warning = pending?.overlap
    ? 'The current credential will work for 24 hours. Any older credential stops working now. Update your server before the deadline.'
    : signing
      ? 'All previous signing secrets stop working now and signed visitors must reconnect. ' +
        (enforced ? 'Until your server is updated, visitors can only chat anonymously.' : 'Unsigned identities remain unverified.')
      : 'All previous event keys stop working now. Update your event sender to resume delivery.';

  function row(kind: Credential, active: boolean, until?: number) {
    const name = labels[kind];
    const overlapping = until !== undefined && until * 1000 > now;
    return (
      <div className="space-y-1.5 border-t border-quiet-divider-light pt-4" key={kind}>
        <h4 className="text-sm font-medium">{name}</h4>
        <p className="text-xs text-quiet-text-secondary">
          {kind === 'signing'
            ? 'Use on your server to sign visitor identities. Keep it out of the widget snippet.'
            : 'Use only on your server to send events with the X-Auth-Token header.'}
        </p>
        {overlapping && <p className="text-xs">Previous credential expires {new Date(until * 1000).toLocaleString()}.</p>}
        <div className="flex flex-wrap gap-4">
          <QuietTextAction type="button" disabled={rotate.isPending} onClick={() => setPending({ kind, overlap: active })}>
            {active ? 'Rotate' : 'Generate'} {name.toLowerCase()}
          </QuietTextAction>
          {(active || overlapping) && (
            <QuietTextAction type="button" disabled={rotate.isPending} onClick={() => setPending({ kind, overlap: false })}>
              Replace {name.toLowerCase()} immediately
            </QuietTextAction>
          )}
        </div>
      </div>
    );
  }

  return (
    <div className="space-y-4">
      {shared && <p className="text-xs text-quiet-text-secondary">A legacy signing secret can also send events. Issue a separate server event key and update your sender before rotating the signing secret. If you suspect exposure, replace both credentials immediately.</p>}
      {row('signing', configured, signingUntil)}
      {row('events', Boolean(eventsConfigured), eventsUntil)}
      {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
      <ConfirmDialog
        open={Boolean(pending)}
        onOpenChange={open => { if (!open) setPending(null); }}
        title={existing ? (pending?.overlap ? `Rotate the ${title}?` : `Replace the ${title} immediately?`) : `Generate a ${title}?`}
        description={<>
          {existing && warning}{' '}
          {shared && signing && 'This also affects the shared key used by event senders. '}
          Save the new credential now. It will only be shown once.
        </>}
        confirmLabel={action}
        variant={existing && !pending?.overlap ? 'destructive' : 'default'}
        onConfirm={() => void issue()}
      />
      {issued && <WebhookSecretDialog secret={issued.value} purpose={issued.kind} previousUntil={issued.until} onClose={() => setIssued(null)} />}
    </div>
  );
}
