import { useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { toast } from 'sonner'
import {
  QuietPrimaryAction,
  QuietTextAction,
  QuietUnderlineInput,
} from '@/components/design-system/quiet'
import { Button } from '@/components/ui/button'
import { useConfirm } from '@/components/ui/confirm-dialog'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { supportImprovementsService as service } from '@/lib/services/supportImprovementsService'
import type { SupportCoverageGapDetail } from '@/lib/supportCoverageTypes'

export function ImprovementDecision({
  gap,
  wsId,
  onDecision,
  onChanged,
}: {
  gap: SupportCoverageGapDetail
  wsId: string
  onDecision: () => void
  onChanged: () => Promise<void>
}) {
  const [ignoring, setIgnoring] = useState(false)
  const [reason, setReason] = useState('')
  const confirm = useConfirm()
  const decision = useMutation({
    mutationFn: (action: 'resolve' | 'ignore' | 'done' | 'rejected') => {
      if (action === 'resolve') return service.resolve(wsId, gap.id)
      if (action === 'ignore')
        return service.ignore(wsId, gap.id, reason.trim())
      return service.restore(wsId, gap.id, action)
    },
    onSuccess: async (_, action) => {
      setIgnoring(false)
      onDecision()
      await onChanged()
      toast.success(
        action === 'resolve'
          ? 'Marked resolved'
          : action === 'ignore'
            ? 'Moved to Ignored'
            : 'Moved to Needs action',
      )
    },
    onError: async (error) => {
      toast.error(
        error.message || 'Couldn’t update the improvement. Try again.',
      )
      await onChanged()
    },
  })

  if (gap.status !== 'open') {
    const from = gap.status
    if (from !== 'done' && from !== 'rejected') return null
    return (
      <Button
        size="sm"
        variant="outline"
        disabled={decision.isPending}
        onClick={() => decision.mutate(from)}
      >
        {from === 'done' ? 'Reopen improvement' : 'Restore to Needs action'}
      </Button>
    )
  }
  async function resolve() {
    if (
      await confirm({
        title: 'Mark this improvement resolved?',
        description:
          'This moves the issue to Resolved for the whole team. You can reopen it later.',
        confirmText: 'Mark resolved',
      })
    )
      decision.mutate('resolve')
  }
  return (
    <>
      <Button
        variant="outline"
        size="sm"
        disabled={decision.isPending}
        onClick={() => void resolve()}
      >
        Mark resolved
      </Button>
      <QuietTextAction
        onClick={() => setIgnoring(true)}
        disabled={decision.isPending}
      >
        Ignore
      </QuietTextAction>
      <Dialog
        open={ignoring}
        onOpenChange={(open) => {
          if (!decision.isPending) {
            setIgnoring(open)
            if (!open) setReason('')
          }
        }}
      >
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Ignore this improvement?</DialogTitle>
            <DialogDescription>
              Confirmed repeats stay with this improvement in Ignored. Different
              problems and uncertain matches go to Needs action. Your team can
              restore this improvement at any time.
            </DialogDescription>
          </DialogHeader>
          <form
            onSubmit={(event) => {
              event.preventDefault()
              if (!decision.isPending) decision.mutate('ignore')
            }}
          >
            <label className="grid gap-1 text-sm">
              Reason (optional)
              <QuietUnderlineInput
                aria-describedby="ignore-reason-hint"
                maxLength={500}
                value={reason}
                disabled={decision.isPending}
                onChange={(event) => setReason(event.target.value)}
              />
            </label>
            <p
              id="ignore-reason-hint"
              className="mt-1 text-sm text-muted-foreground"
            >
              AI uses your reason to check whether future reports belong here.
            </p>
            <DialogFooter className="mt-5">
              <QuietTextAction
                type="button"
                disabled={decision.isPending}
                onClick={() => {
                  setIgnoring(false)
                  setReason('')
                }}
              >
                Cancel
              </QuietTextAction>
              <QuietPrimaryAction type="submit" disabled={decision.isPending}>
                Ignore improvement
              </QuietPrimaryAction>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
    </>
  )
}
