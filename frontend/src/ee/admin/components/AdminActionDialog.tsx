import { useId, useState, type FormEvent, type ReactNode } from 'react'

import { QuietPrimaryAction, QuietUnderlineInput, QuietUnderlineTextarea } from '@/components/design-system/quiet'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Label } from '@/components/ui/label'

import { AdminApiError, adminApi } from '../lib/adminApi'
import { AdminAction } from './AdminParts'

interface AdminActionDialogProps<T> {
  open: boolean
  onOpenChange: (open: boolean) => void
  title: string
  /** What the action will change, shown before the operator confirms. */
  description: ReactNode
  confirmLabel: string
  /** Extra fields, such as the new email address. */
  children?: ReactNode
  /** False while the extra fields are incomplete. */
  canSubmit?: boolean
  /** Lets the operator confirm without a reason; the server fills one in. */
  reasonOptional?: boolean
  onSubmit: (reason: string) => Promise<T>
  onSuccess?: (result: T) => void
}

/**
 * The one confirm step for every admin write: it states the change, asks for
 * a reason, and when the API wants a fresh TOTP code it asks for one, steps
 * up and retries once.
 */
export function AdminActionDialog<T>({
  open,
  onOpenChange,
  title,
  description,
  confirmLabel,
  children,
  canSubmit = true,
  reasonOptional = false,
  onSubmit,
  onSuccess,
}: AdminActionDialogProps<T>) {
  const id = useId()
  const [reason, setReason] = useState('')
  const [code, setCode] = useState('')
  const [needsStepUp, setNeedsStepUp] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [pending, setPending] = useState(false)

  const close = (next: boolean) => {
    if (!next) {
      setReason('')
      setCode('')
      setNeedsStepUp(false)
      setError(null)
    }
    onOpenChange(next)
  }

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    setPending(true)
    setError(null)
    const steppingUp = needsStepUp
    try {
      if (steppingUp) {
        await adminApi.stepUp(code.trim())
        setNeedsStepUp(false)
        setCode('')
      }
      const result = await onSubmit(reason.trim())
      onSuccess?.(result)
      close(false)
    } catch (err) {
      if (!steppingUp && err instanceof AdminApiError && err.code === 'reauth_required') {
        setNeedsStepUp(true)
      } else {
        setError(err instanceof Error ? err.message : 'The request failed.')
      }
    } finally {
      setPending(false)
    }
  }

  const ready = canSubmit && (reasonOptional || reason.trim() !== '') && (!needsStepUp || code.trim() !== '') && !pending

  return (
    <Dialog open={open} onOpenChange={close}>
      <DialogContent className="sm:max-w-lg">
        <form onSubmit={submit} className="space-y-5">
          <DialogHeader>
            <DialogTitle>{title}</DialogTitle>
            <DialogDescription asChild>
              <div className="text-sm leading-[1.6] text-quiet-text-secondary">{description}</div>
            </DialogDescription>
          </DialogHeader>
          {children}
          <div className="space-y-1.5">
            <Label htmlFor={`${id}-reason`} className="text-sm text-quiet-text-secondary">
              {reasonOptional ? 'Reason (optional)' : 'Reason'}
            </Label>
            <QuietUnderlineTextarea
              id={`${id}-reason`}
              value={reason}
              maxLength={500}
              placeholder="Support ticket or why this is needed"
              onChange={(event) => setReason(event.target.value)}
            />
          </div>
          {needsStepUp ? (
            <div className="space-y-1.5">
              <Label htmlFor={`${id}-code`} className="text-sm text-quiet-text-secondary">
                Authentication code
              </Label>
              <p className="text-[12.5px] text-quiet-text-tertiary">This change needs a fresh code from your authenticator app.</p>
              <QuietUnderlineInput
                id={`${id}-code`}
                value={code}
                inputMode="numeric"
                autoComplete="one-time-code"
                autoFocus
                onChange={(event) => setCode(event.target.value)}
              />
            </div>
          ) : null}
          {error ? (
            <p role="alert" className="text-[12.5px] text-quiet-accent">
              {error}
            </p>
          ) : null}
          <DialogFooter className="items-center gap-4">
            <AdminAction type="button" onClick={() => close(false)}>
              Cancel
            </AdminAction>
            <QuietPrimaryAction type="submit" disabled={!ready}>
              {pending ? 'Working…' : needsStepUp ? 'Verify and continue' : confirmLabel}
            </QuietPrimaryAction>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
