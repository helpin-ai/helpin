import { RowRemoveAction } from '@/components/design-system/row-remove-action'
import { useState } from 'react'
import { FormDialogBody, FormDialogContent, FormFieldGroup } from '@/components/design-system/overlay-layout'
import { FormActions } from '@/components/design-system/form-actions'
import { QuietTextAction, QuietUnderlineInput } from '@/components/design-system/quiet'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/design-system/quiet-dropdown-select'
import { Dialog, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Label } from '@/components/ui/label'
import {
  CUSTOM_FIELD_KEY_PATTERN,
  CUSTOM_FIELD_TYPES,
  customFieldKeyFromLabel,
  isChoiceField,
  type CustomFieldDefinition,
  type CustomFieldDefinitionInput,
  type CustomFieldOption,
  type CustomFieldType,
} from '@/lib/customFields'
import { PlusSignIcon } from '@/lib/icons'

/** What the dialog edits: an existing field, or a new one with optional presets. */
export type CustomFieldDraft =
  | { mode: 'edit'; field: CustomFieldDefinition }
  | { mode: 'create'; preset?: Partial<CustomFieldDefinitionInput>; keyLocked?: boolean }

const MAX_OPTIONS = 100

export function CustomFieldDialog({
  draft,
  saving,
  onOpenChange,
  onSave,
}: {
  draft: CustomFieldDraft | null
  saving: boolean
  onOpenChange: (open: boolean) => void
  onSave: (input: CustomFieldDefinitionInput) => Promise<boolean>
}) {
  const editing = draft?.mode === 'edit'
  return (
    <Dialog open={Boolean(draft)} onOpenChange={onOpenChange}>
      <FormDialogContent size="wide">
        <DialogHeader>
          <DialogTitle creation={!editing}>{editing ? 'Edit field' : 'New field'}</DialogTitle>
          <DialogDescription>
            {editing ? 'The key stays the same. Stored values are never changed.' : 'The key is how integrations and the API refer to this field. It cannot change later.'}
          </DialogDescription>
        </DialogHeader>
        {draft ? (
          <CustomFieldForm
            key={draft.mode === 'edit' ? draft.field.id : `new:${draft.preset?.key ?? ''}`}
            draft={draft}
            saving={saving}
            onCancel={() => onOpenChange(false)}
            onSave={onSave}
          />
        ) : null}
      </FormDialogContent>
    </Dialog>
  )
}

function CustomFieldForm({
  draft,
  saving,
  onCancel,
  onSave,
}: {
  draft: CustomFieldDraft
  saving: boolean
  onCancel: () => void
  onSave: (input: CustomFieldDefinitionInput) => Promise<boolean>
}) {
  const initial: CustomFieldDefinitionInput = draft.mode === 'edit'
    ? { key: draft.field.key, label: draft.field.label, description: draft.field.description, field_type: draft.field.field_type, options: draft.field.options }
    : { key: '', label: '', description: '', field_type: 'text', options: [], ...draft.preset }
  const keyLocked = draft.mode === 'edit' || Boolean(draft.keyLocked)
  const originalType = draft.mode === 'edit' ? draft.field.field_type : null
  const savedOptions = new Set(draft.mode === 'edit' ? draft.field.options.map((option) => option.value) : [])

  const [label, setLabel] = useState(initial.label)
  const [key, setKey] = useState(initial.key)
  const [keyEdited, setKeyEdited] = useState(keyLocked || Boolean(initial.key))
  const [description, setDescription] = useState(initial.description)
  const [fieldType, setFieldType] = useState<CustomFieldType>(initial.field_type)
  const [options, setOptions] = useState<CustomFieldOption[]>(initial.options.length ? initial.options : [])

  const choice = isChoiceField(fieldType)
  const cleanOptions = options.map((option) => ({ value: option.value.trim(), label: option.label.trim() })).filter((option) => option.value)
  const duplicate = new Set(cleanOptions.map((option) => option.value.toLowerCase())).size !== cleanOptions.length
  const keyValid = CUSTOM_FIELD_KEY_PATTERN.test(key)
  const error = !keyValid && key
    ? 'Use lowercase letters, digits and underscores, starting with a letter.'
    : choice && cleanOptions.length === 0
      ? 'Add at least one option.'
      : duplicate
        ? 'Each option needs a different value.'
        : null
  const canSave = keyValid && !error && !saving

  const changeLabel = (next: string) => {
    setLabel(next)
    if (!keyEdited) setKey(customFieldKeyFromLabel(next))
  }

  const submit = () => {
    if (!canSave) return
    void onSave({ key, label: label.trim(), description: description.trim(), field_type: fieldType, options: choice ? cleanOptions : [] }).then((saved) => {
      if (saved) onCancel()
    })
  }

  return (
    <form onSubmit={(event) => { event.preventDefault(); submit() }}>
      <FormDialogBody>
        <FormFieldGroup>
          <Label htmlFor="custom-field-label">Label</Label>
          <QuietUnderlineInput id="custom-field-label" value={label} maxLength={80} placeholder="For example: Billing plan" onChange={(event) => changeLabel(event.target.value)} autoFocus />
        </FormFieldGroup>
        <FormFieldGroup>
          <Label htmlFor="custom-field-key">Key</Label>
          <QuietUnderlineInput
            id="custom-field-key"
            value={key}
            maxLength={64}
            disabled={keyLocked}
            className="font-mono text-xs"
            placeholder="billing_plan"
            aria-invalid={Boolean(key) && !keyValid}
            aria-describedby={!keyValid && key ? 'custom-field-validation' : undefined}
            onChange={(event) => { setKeyEdited(true); setKey(event.target.value.trim()) }}
          />
        </FormFieldGroup>
        <FormFieldGroup>
          <Label htmlFor="custom-field-type">Type</Label>
          <Select value={fieldType} onValueChange={(value) => setFieldType(value as CustomFieldType)}>
            <SelectTrigger id="custom-field-type" aria-label="Type" variant="underline" className="w-full px-0.5"><SelectValue /></SelectTrigger>
            <SelectContent>
              {CUSTOM_FIELD_TYPES.map((type) => <SelectItem key={type.value} value={type.value}>{type.label}</SelectItem>)}
            </SelectContent>
          </Select>
          {originalType && originalType !== fieldType ? (
            <p className="text-xs text-muted-foreground">Stored values stay as they are. Values that don&apos;t fit the new type show as empty until someone edits them.</p>
          ) : null}
        </FormFieldGroup>
        {choice ? (
          <fieldset className="min-w-0 space-y-2" aria-describedby={keyValid && error ? 'custom-field-validation' : undefined}>
            <legend>Options</legend>
            {options.length === 0 ? <p className="text-xs text-muted-foreground">No options yet.</p> : null}
            {options.length > 0 && (
              <div aria-hidden="true" className="grid grid-cols-[1fr_1fr_28px] gap-3.5 text-xs text-quiet-text-secondary pointer-coarse:grid-cols-[1fr_1fr_32px]">
                <span>Value</span>
                <span>Label</span>
              </div>
            )}
            <ol className="space-y-1.5">
              {options.map((option, index) => {
                const locked = savedOptions.has(option.value)
                const optionName = option.label.trim() || option.value.trim()
                return (
                  <li key={index} data-removable-row="" className="grid grid-cols-[minmax(0,1fr)_minmax(0,1fr)_auto] items-center gap-3.5">
                    <QuietUnderlineInput
                      aria-label={`Option ${index + 1} value`}
                      value={option.value}
                      maxLength={100}
                      disabled={locked}
                      title={locked ? 'Saved values keep their option value; change the label instead.' : undefined}
                      placeholder="Value"
                      onChange={(event) => setOptions(options.map((entry, i) => i === index ? { ...entry, value: event.target.value } : entry))}
                    />
                    <QuietUnderlineInput
                      aria-label={`Option ${index + 1} label`}
                      value={option.label}
                      maxLength={80}
                      placeholder="Label (optional)"
                      onChange={(event) => setOptions(options.map((entry, i) => i === index ? { ...entry, label: event.target.value } : entry))}
                    />
                    <RowRemoveAction
                      label={`Remove option ${index + 1}`}
                      disabled={saving}
                      question={optionName ? `Remove “${optionName}” from this field?` : null}
                      onRemove={() => setOptions(options.filter((_, i) => i !== index))}
                    />
                  </li>
                )
              })}
            </ol>
            <QuietTextAction type="button" data-add-row="" disabled={saving || options.length >= MAX_OPTIONS} onClick={() => setOptions([...options, { value: '', label: '' }])}>
              <PlusSignIcon className="h-4 w-4" />
              Add option
            </QuietTextAction>
          </fieldset>
        ) : null}
        <FormFieldGroup>
          <Label htmlFor="custom-field-description">Description</Label>
          <QuietUnderlineInput id="custom-field-description" value={description} maxLength={300} placeholder="Optional, shown to teammates" onChange={(event) => setDescription(event.target.value)} />
        </FormFieldGroup>
      </FormDialogBody>
      <FormActions
        type="submit"
        disabled={!canSave}
        onCancel={onCancel}
        pending={saving}
        pendingLabel="Saving…"
        feedback={error && <p id="custom-field-validation" role="alert" className="text-xs leading-[18px] text-quiet-danger-action">{error}</p>}
      >
        {draft.mode === 'edit' ? 'Save field' : 'Create field'}
      </FormActions>
    </form>
  )
}
