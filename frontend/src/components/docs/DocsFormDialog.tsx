import type { ReactNode } from 'react'
import { FormActions } from '@/components/design-system/form-actions'
import { FormDialogBody, FormDialogContent } from '@/components/design-system/overlay-layout'
import { Dialog, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'

interface DocsFormDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  title: string
  description?: string
  creation?: boolean
  size?: 'standard' | 'wide'
  action: string
  pending: boolean
  pendingLabel: string
  disabled: boolean
  error?: string
  onSubmit: () => void
  children: ReactNode
}

export function DocsFormDialog({
  open, onOpenChange, title, description, creation, size, action, pending,
  pendingLabel, disabled, error, onSubmit, children,
}: DocsFormDialogProps) {
  return (
    <Dialog open={open} onOpenChange={(next) => { if (!pending) onOpenChange(next) }}>
      <FormDialogContent size={size} {...(!description && { 'aria-describedby': undefined })}>
        <DialogHeader>
          <DialogTitle creation={creation}>{title}</DialogTitle>
          {description && <DialogDescription>{description}</DialogDescription>}
        </DialogHeader>
        <form onSubmit={(event) => {
          event.preventDefault()
          if (!pending && !disabled && !error) onSubmit()
        }}>
          <FormDialogBody>
            <fieldset disabled={pending} className="grid min-w-0 grid-cols-1 gap-[var(--overlay-gap)]">
              {children}
            </fieldset>
          </FormDialogBody>
          <FormActions
            type="submit"
            onCancel={() => onOpenChange(false)}
            disabled={disabled || !!error}
            pending={pending}
            pendingLabel={pendingLabel}
            feedback={error && <p id="docs-form-error" role="alert" className="text-xs leading-[18px] text-quiet-danger-action">{error}</p>}
          >
            {action}
          </FormActions>
        </form>
      </FormDialogContent>
    </Dialog>
  )
}
