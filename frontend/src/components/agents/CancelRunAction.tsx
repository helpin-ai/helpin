import { QuietTextAction } from '@/components/design-system/quiet';

export interface RunCancellation {
  onCancel: () => void;
  pending: boolean;
}

export function CancelRunAction({ cancellation, disabled }: { cancellation?: RunCancellation; disabled?: boolean }) {
  if (!cancellation) return null;
  return (
    <QuietTextAction type="button" className="me-auto" disabled={disabled || cancellation.pending} onClick={cancellation.onCancel}>
      {cancellation.pending ? 'Cancelling…' : 'Cancel run'}
    </QuietTextAction>
  );
}
