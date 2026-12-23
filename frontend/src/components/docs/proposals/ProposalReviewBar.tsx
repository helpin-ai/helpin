import type { ComponentProps } from 'react'
import { cn } from '@/lib/utils'

/** The editor prompt and view switcher stay above the article's scroll area. */
export function ProposalReviewBar({ className, ...props }: ComponentProps<'div'>) {
  return (
    <div
      className={cn(
        'mx-auto mt-3.5 mb-1 flex w-fit max-w-[calc(100%-1.5rem)] shrink-0 items-center rounded-xl border bg-card text-quiet-text-primary shadow-sm sm:max-w-[calc(100%-2rem)]',
        className,
      )}
      {...props}
    />
  )
}
