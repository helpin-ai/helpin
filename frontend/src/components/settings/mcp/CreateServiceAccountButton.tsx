import { Button } from '@/components/ui/button';
import { QuickTooltip } from '@/components/ui/quick-tooltip';
import { Loading01Icon, PlusSignIcon } from '@/lib/icons';

type Props = {
  onClick: () => void;
  disabledReason?: string;
  pending?: boolean;
  size?: 'sm' | 'default';
};

export function CreateServiceAccountButton({ onClick, disabledReason, pending, size }: Props) {
  const button = (
    <Button size={size} onClick={onClick} disabled={Boolean(disabledReason)}>
      {pending ? <Loading01Icon className="animate-spin" /> : <PlusSignIcon />}Create service account
    </Button>
  );

  if (!disabledReason) return button;
  return (
    <QuickTooltip label={disabledReason}>
      <span className="inline-flex rounded-full focus-visible:outline-ring" tabIndex={0} role="group" aria-label="Create service account">
        {button}
      </span>
    </QuickTooltip>
  );
}
