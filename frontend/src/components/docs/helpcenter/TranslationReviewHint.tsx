import type { ReactElement } from 'react'
import { ActionHint } from '@/components/design-system/action-hint'

export function TranslationReviewHint({ children, className }: { children: ReactElement; className?: string }) {
  return (
    <ActionHint
      label="Mark reviewed"
      hint="Clears the review flag for this translation. Unpublished drafts stay unpublished."
      className={className}
    >
      {children}
    </ActionHint>
  )
}
