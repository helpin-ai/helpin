import { useState, type ReactNode } from 'react';
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@/components/ui/tooltip';
import { InformationCircleIcon } from '@/lib/icons';
import { cn } from '@/lib/utils';

interface Props {
  icon: typeof InformationCircleIcon;
  title: string;
  detail: string;
  helpLabel: string;
  children: ReactNode;
  action?: ReactNode;
  followUp?: string;
}

export function SupportThreadStatus({ icon: Icon, title, detail, helpLabel, children, action, followUp }: Props) {
  const [helpOpen, setHelpOpen] = useState(false);
  return (
    <div
      data-support-follow-up={followUp}
      role="status"
      className={cn(
        'mx-0 my-5 grid grid-cols-[1rem_minmax(0,1fr)_auto] items-start gap-x-2.5 border-y border-quiet-divider py-3 sm:mx-8',
        followUp === 'stopped' && 'border-b-0',
        !followUp && 'grid-cols-[1rem_minmax(0,1fr)] gap-y-2 border-quiet-divider-strong',
      )}
    >
      <Icon
        className={cn(
          'mt-0.5 h-4 w-4 text-quiet-text-tertiary',
          followUp === 'failed' && 'text-amber-700 dark:text-amber-300',
        )}
      />
      <div className="min-w-0">
        <div
          className={cn(
            'flex items-center gap-1.5 text-xs font-medium text-quiet-text-primary',
            !followUp && 'text-sm font-semibold',
            followUp === 'stopped' && 'font-normal text-quiet-text-secondary',
          )}
        >
          <span>{title}</span>
          <TooltipProvider>
            <Tooltip open={helpOpen} onOpenChange={setHelpOpen}>
              <TooltipTrigger asChild>
                <button
                  type="button"
                  aria-label={helpLabel}
                  className="inline-flex h-5 w-5 shrink-0 items-center justify-center rounded text-quiet-text-tertiary hover:text-quiet-text-primary focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/50"
                  onClick={(event) => {
                    event.preventDefault();
                    setHelpOpen(true);
                  }}
                >
                  <InformationCircleIcon className="h-3 w-3" />
                </button>
              </TooltipTrigger>
              <TooltipContent side="top">
                <p>{detail}</p>
              </TooltipContent>
            </Tooltip>
          </TooltipProvider>
        </div>
        <p className={cn("mt-0.5 text-quiet-text-secondary", followUp ? "text-[11px] leading-relaxed" : "text-xs leading-5")}>
          {children}
        </p>
      </div>
      {action}
    </div>
  );
}
