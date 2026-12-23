import { useState } from 'react'
import { FormField } from '@/components/design-system/overlay-layout'
import { QuietUnderlineInput } from '@/components/design-system/quiet'
import { useCreateDocsDocument } from '@/hooks/queries'
import { toast } from 'sonner'
import { useDocsFormLocation } from './useDocsFormLocation'
import { DocsFormDialog } from './DocsFormDialog'
import { CollectionField, SpaceField } from './DocsLocationFields'
import { UpgradeRequiredDialog } from '@edition'
import { getUpgradeRequiredReason, type UpgradeRequiredReason } from '@edition/errors';

interface CreateDocumentDialogProps {
  wsId: string
  open: boolean
  onOpenChange: (open: boolean) => void
  defaultSpaceId?: string
  defaultCollectionId?: string
  onCreated?: (docId: string) => void
}

export function CreateDocumentDialog(props: CreateDocumentDialogProps) {
  return props.open ? <DocumentForm key={props.defaultCollectionId ?? props.defaultSpaceId ?? 'new'} {...props} /> : null
}

function DocumentForm({
  wsId,
  open,
  onOpenChange,
  defaultSpaceId,
  defaultCollectionId,
  onCreated,
}: CreateDocumentDialogProps) {
  const [title, setTitle] = useState('')
  // Undefined requests the original first-collection default. Null is an explicit choice.
  const [selectedCollectionId, setSelectedCollectionId] = useState<string | null | undefined>(defaultCollectionId)
  const [upgradeDialogReason, setUpgradeDialogReason] = useState<UpgradeRequiredReason | null>(null)
  const createDocument = useCreateDocsDocument(wsId)
  const { spaceId, setSpaceId, currentSpace, spaceField, collectionField } = useDocsFormLocation(wsId, defaultSpaceId)
  const external = currentSpace?.type === 'external_capable'
  const firstCollectionId = collectionField.collections[0]?.id
  if (selectedCollectionId === undefined && firstCollectionId) setSelectedCollectionId(firstCollectionId)
  const collectionId = selectedCollectionId ?? null

  const handleSubmit = async () => {
    try {
      const doc = await createDocument.mutateAsync({
        title: title.trim(),
        space_id: spaceId,
        collection_id: collectionId || undefined,
      })
      toast.success('Document created')
      onOpenChange(false)
      onCreated?.(doc.id)
    } catch (err) {
      const reason = getUpgradeRequiredReason(err)
      if (reason) {
        setUpgradeDialogReason(reason)
        return
      }
      toast.error(err instanceof Error ? err.message : 'Failed to create document')
    }
  }

  return (
    <>
      <DocsFormDialog
        open={open}
        onOpenChange={onOpenChange}
        creation
        title="Create document"
        action="Create document"
        pending={createDocument.isPending}
        pendingLabel="Creating…"
        disabled={!title.trim() || !currentSpace}
        onSubmit={handleSubmit}
      >
        <FormField id="doc-title" label="Title">
          <QuietUnderlineInput
            id="doc-title"
            value={title}
            onChange={(event) => setTitle(event.target.value)}
            placeholder="e.g. Getting started"
            autoFocus
          />
        </FormField>
        <SpaceField
          {...spaceField}
          onChange={(next) => {
            setSpaceId(next)
            setSelectedCollectionId(defaultCollectionId ? null : undefined)
          }}
        />
        {spaceId && (
          <CollectionField
            {...collectionField}
            value={collectionId}
            onChange={setSelectedCollectionId}
            allowNone={!external}
          />
        )}
        {external && !collectionId && !collectionField.loading && (
          <p className="-mt-2.5 text-xs leading-[18px] text-pretty text-quiet-text-secondary">
            Choose a collection before publishing to the help center.
          </p>
        )}
      </DocsFormDialog>
      <UpgradeRequiredDialog
        open={upgradeDialogReason !== null}
        onOpenChange={(nextOpen) => {
          if (!nextOpen) setUpgradeDialogReason(null)
        }}
        onUpgrade={() => onOpenChange(false)}
        reason={upgradeDialogReason}
      />
    </>
  )
}
