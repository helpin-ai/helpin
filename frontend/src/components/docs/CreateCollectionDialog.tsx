import { useState } from 'react'
import { FormField, FormFieldGroup } from '@/components/design-system/overlay-layout'
import { QuietUnderlineInput, QuietUnderlineTextarea } from '@/components/design-system/quiet'
import { IconPicker } from '@/components/ui/icon-picker'
import { useAutomaticIcon } from '@/hooks/useAutomaticIcon'
import { useDocsFormLocation } from './useDocsFormLocation'
import { DocsFormDialog } from './DocsFormDialog'
import { CollectionField, SpaceField } from './DocsLocationFields'
import {
  useCreateDocsCollection,
  useDocsHelpcenterLocales,
  useUpdateDocsCollection,
} from '@/hooks/queries'
import { showAutoTranslateToast } from '@/lib/autoTranslateEntity'
import type { DocsCollection } from '@/lib/docsTypes'
import { toast } from 'sonner'

interface CreateCollectionDialogProps {
  wsId: string
  spaceId?: string
  open: boolean
  onOpenChange: (open: boolean) => void
  collection?: DocsCollection | null
  /**
   * When provided, the dialog opens with this collection preselected
   * as the parent so the new row lands as a sub-collection. Callers
   * like the Arrange tree's "Add sub-collection" button pass the
   * parent collection's id here.
   */
  defaultParentCollectionId?: string | null
}

export function CreateCollectionDialog(props: CreateCollectionDialogProps) {
  return props.open ? <CollectionForm key={props.collection?.id ?? props.defaultParentCollectionId ?? props.spaceId ?? 'new'} {...props} /> : null
}

function CollectionForm({
  wsId,
  spaceId: defaultSpaceId,
  open,
  onOpenChange,
  collection,
  defaultParentCollectionId,
}: CreateCollectionDialogProps) {
  const isEdit = !!collection
  const [name, setName] = useState(collection?.name ?? '')
  const [description, setDescription] = useState(collection?.description ?? '')
  const [icon, setIcon] = useState(isEdit ? collection.icon ?? '' : 'folder')
  const [parentCollectionId, setParentCollectionId] = useState<string | null>(
    (isEdit ? collection.parent_collection_id : defaultParentCollectionId) ?? null,
  )

  const { spaceId, setSpaceId, currentSpace, spaceField, collectionField } =
    useDocsFormLocation(wsId, collection?.space_id ?? defaultSpaceId)
  const createCollection = useCreateDocsCollection(wsId, spaceId)
  const updateCollection = useUpdateDocsCollection(wsId)
  const { data: localesConfig } = useDocsHelpcenterLocales(wsId)
  const nonDefaultLocales = (localesConfig?.enabled_locales ?? []).filter(
    (l) => l !== (localesConfig?.default_locale ?? 'en'),
  )

  const { chooseIcon, stop: stopIconSuggestion } = useAutomaticIcon({
    workspaceId: wsId, kind: 'collection', name, open, enabled: !isEdit,
    defaultIcon: 'folder', onChange: setIcon,
  })

  const handleSubmit = async () => {
    stopIconSuggestion()

    try {
      if (isEdit && collection) {
        // Only send parent_collection_id when it actually changed.
        // The empty-string sentinel means "move to top-level"; nil
        // means leave the parent alone. Matching values short-circuit.
        let parentUpdate: string | null | undefined = undefined
        if (parentCollectionId !== (collection.parent_collection_id ?? null)) {
          parentUpdate = parentCollectionId ?? ''
        }
        await updateCollection.mutateAsync({
          id: collection.id,
          spaceId: collection.space_id,
          name: name.trim(),
          description: description.trim(),
          icon: icon.trim(),
          ...(parentUpdate !== undefined ? { parent_collection_id: parentUpdate } : {}),
        })
        toast.success('Collection updated')
      } else {
        const created = await createCollection.mutateAsync({
          name: name.trim(),
          description: description.trim() || undefined,
          icon: icon.trim() || undefined,
          parent_collection_id: parentCollectionId ?? undefined,
        })
        if (currentSpace?.type === 'external_capable' && nonDefaultLocales.length > 0 && created?.id) {
          showAutoTranslateToast('Collection created', wsId, 'collection', created.id, nonDefaultLocales)
        } else {
          toast.success('Collection created')
        }
      }
      onOpenChange(false)
    } catch (err) {
      toast.error(err instanceof Error ? err.message : `Failed to ${isEdit ? 'update' : 'create'} collection`)
    }
  }

  const isPending = isEdit ? updateCollection.isPending : createCollection.isPending

  return (
    <DocsFormDialog
      open={open}
      onOpenChange={onOpenChange}
      creation={!isEdit}
      title={isEdit ? 'Edit collection' : 'Create collection'}
      action={isEdit ? 'Save changes' : 'Create collection'}
      pending={isPending}
      pendingLabel={isEdit ? 'Saving…' : 'Creating…'}
      disabled={!name.trim() || !spaceId || (!isEdit && !currentSpace)}
      onSubmit={handleSubmit}
    >
      <div className="grid grid-cols-[36px_minmax(0,1fr)] items-end gap-3">
        <FormFieldGroup>
          <span data-slot="label">Icon</span>
          <IconPicker
            value={icon}
            onChange={chooseIcon}
            clearable
            placeholder={<span className="text-lg">+</span>}
            triggerClassName="size-[34px] justify-center rounded-lg border-quiet-field bg-transparent p-0 font-normal shadow-none hover:border-quiet-text-tertiary dark:bg-transparent"
          />
        </FormFieldGroup>
        <FormField id="collection-name" label="Name">
          <QuietUnderlineInput
            id="collection-name"
            value={name}
            onChange={(event) => setName(event.target.value)}
            placeholder="e.g. Getting started"
            autoFocus
          />
        </FormField>
      </div>
      <FormField label="Description" optional id="collection-desc">
        <QuietUnderlineTextarea
          id="collection-desc"
          value={description}
          onChange={(event) => setDescription(event.target.value)}
          className="min-h-[34px] max-h-[126px] text-[13.5px] md:text-[13.5px]"
          placeholder="What belongs in this collection?"
        />
      </FormField>
      <SpaceField
        {...spaceField}
        readOnly={isEdit}
        onChange={(next) => {
          setSpaceId(next)
          setParentCollectionId(null)
        }}
      />
      {spaceId && (
        <CollectionField
          {...collectionField}
          parent
          editingId={collection?.id}
          value={parentCollectionId}
          onChange={setParentCollectionId}
        />
      )}
    </DocsFormDialog>
  )
}
