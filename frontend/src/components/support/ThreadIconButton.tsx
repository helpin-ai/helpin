import { forwardRef, type ComponentPropsWithoutRef } from 'react'
import { Button } from '@/components/ui/button'
import type { SupportShortcutAction } from '@/lib/supportShortcuts'
import { SupportShortcutTooltip } from './SupportShortcutTooltip'
import { cn } from '@/lib/utils'
import type { IconComponent } from '@/lib/icons'

type IconButtonProps = Omit<ComponentPropsWithoutRef<typeof Button>, 'children'> & {
  icon: IconComponent
  label: string
  hint?: string
  elapsedLabel?: string
  shortcut?: SupportShortcutAction
  tone?: 'neutral' | 'resolve' | 'waiting' | 'team'
}

// Forward the menu trigger's props and ref to the button itself.
export const ThreadIconButton = forwardRef<HTMLButtonElement, IconButtonProps>(
  function ThreadIconButton({ icon: Icon, label, hint, elapsedLabel, shortcut, tone='neutral', className, ...props }, ref) {
    return (
      <SupportShortcutTooltip label={hint ?? label} action={props.disabled ? undefined : shortcut}
        side="bottom" menuOpen={props['aria-expanded'] === true}>
        <Button
          ref={ref} type="button" variant="ghost" size="icon"
          aria-label={label}
          className={cn(
            'group/action size-8 shrink-0 rounded-full p-0 text-foreground/80 hover:bg-muted hover:text-foreground max-md:size-11',
            // Reserve room for the visible status even with all five actions and Back.
            'max-md:max-w-[clamp(34px,calc((100vw_-_116px)/6),44px)]',
            tone !== 'neutral' && 'hover:bg-transparent dark:hover:bg-transparent',
            elapsedLabel && 'w-auto px-0.5 aria-expanded:bg-transparent max-md:w-auto max-md:max-w-none',
            className
          )}
          {...props}
        >
          <span aria-hidden="true" className={cn(
            'inline-flex size-7 items-center justify-center rounded-full transition-colors max-md:size-8',
            elapsedLabel && 'w-auto gap-1 px-2.5 max-md:w-auto max-md:px-2',
            tone === 'resolve' && 'size-[22px] bg-emerald-600 text-white group-hover/action:bg-emerald-700 max-md:size-6',
            tone === 'waiting' && 'bg-amber-100 text-amber-800 group-hover/action:bg-amber-200 dark:bg-amber-400/20 dark:text-amber-300 dark:group-hover/action:bg-amber-400/30',
            tone === 'team' && 'bg-indigo-100 text-indigo-800 group-hover/action:bg-indigo-200 dark:bg-indigo-400/20 dark:text-indigo-300 dark:group-hover/action:bg-indigo-400/30',
          )}>
            <Icon className={tone === 'resolve' ? 'size-3.5 max-md:size-4' : 'size-[17px] max-md:size-[19px]'} />
            {elapsedLabel && <span data-wait-duration className="text-xs font-semibold leading-none tabular-nums">{elapsedLabel}</span>}
          </span>
        </Button>
      </SupportShortcutTooltip>
    )
  }
)
