import { RowRemoveAction } from '@/components/design-system/row-remove-action'
import { useRef, useState } from 'react'
import { FormActions } from '@/components/design-system/form-actions'
import { FormDialogBody, FormDialogContent, FormField } from '@/components/design-system/overlay-layout'
import { QuietDropdown } from '@/components/design-system/quiet-dropdown'
import { QuietIconAction, QuietTextAction, QuietUnderlineInput } from '@/components/design-system/quiet'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/design-system/quiet-dropdown-select'
import { Dialog, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { SettingsSwitch } from '../SettingsFields'
import { Switch } from '@/components/ui/switch'
import { useCreateCustomField } from '@/hooks/queries/useCustomFields'
import {
  customFieldTypeLabel,
  type CustomFieldDefinition,
  type CustomFieldDefinitionInput,
  type RequestTypeField,
  type SupportRequestType,
  type SupportRequestTypeInput,
} from '@/lib/customFields'
import { ArrowDown01Icon, ArrowUp01Icon, PlusSignIcon } from '@/lib/icons'
import { CONVERSATION_PRIORITY_OPTIONS } from '@/lib/supportInboxFilters'
import { cn } from '@/lib/utils'
import { CustomFieldDialog } from './CustomFieldDialog'

const NONE = '__none__'
const MAX_FIELDS = 30
const rowGrid =
  'grid min-w-0 grid-cols-[minmax(0,1fr)_78px_78px_94px] items-center gap-1 max-[526px]:grid-cols-[minmax(0,1fr)_auto]'

interface RequestTypeDialogProps {
  open: boolean
  requestType: SupportRequestType | null
  workspaceId: string
  fields: CustomFieldDefinition[]
  inboxes: { id: string; name: string }[]
  saving: boolean
  onOpenChange: (open: boolean) => void
  onSave: (input: SupportRequestTypeInput) => Promise<boolean>
}

export function RequestTypeDialog({ open, ...props }: RequestTypeDialogProps) {
  return open ? <RequestTypeForm key={props.requestType?.id ?? 'new'} {...props} /> : null
}

function RequestTypeForm({
  requestType,
  workspaceId,
  fields,
  inboxes,
  saving,
  onOpenChange,
  onSave,
}: Omit<RequestTypeDialogProps, 'open'>) {
  const onCancel = () => onOpenChange(false)
  const [name, setName] = useState(requestType?.name ?? '')
  const [description, setDescription] = useState(requestType?.description ?? '')
  const [enabled, setEnabled] = useState(requestType?.enabled ?? true)
  const [priority, setPriority] = useState(requestType?.default_priority ?? NONE)
  const [mailbox, setMailbox] = useState(requestType?.mailbox_id ?? NONE)
  const [selected, setSelected] = useState<RequestTypeField[]>(requestType?.fields ?? [])
  const [creatingField, setCreatingField] = useState(false)
  const returnFocus = useRef<string | null>(null)
  const createField = useCreateCustomField(workspaceId, 'conversation')
  const [expandedKey, setExpandedKey] = useState<string | null>(null)
  // Newly created fields can be saved on the request before the query refetch completes.
  const [created, setCreated] = useState<CustomFieldDefinition[]>([])
  const byKey = new Map([...created, ...fields].map((field) => [field.key, field]))
  const available = [...byKey.values()].filter((field) => !selected.some((entry) => entry.key === field.key))
  const atLimit = selected.length >= MAX_FIELDS
  const trimmed = name.trim()

  const patch = (index: number, change: Partial<RequestTypeField>) =>
    setSelected(selected.map((entry, i) => (i === index ? { ...entry, ...change } : entry)))
  const move = (index: number, direction: -1 | 1) => {
    const next = [...selected]
    ;[next[index], next[index + direction]] = [next[index + direction], next[index]]
    setSelected(next)
  }
  const add = (key: string) => {
    setSelected([...selected, { key, required: false, customer_visible: true, help_text: '' }])
    setExpandedKey(key)
    const helpId = 'request-help-' + key
    if (creatingField) returnFocus.current = helpId
    else requestAnimationFrame(() => document.getElementById(helpId)?.focus())
  }

  const submit = () => {
    if (!trimmed || saving) return
    void onSave({
      name: trimmed,
      description: description.trim(),
      enabled,
      default_priority: priority === NONE ? null : priority,
      mailbox_id: mailbox === NONE ? null : mailbox,
      // Archived fields drop out when the type is saved.
      fields: selected.filter((entry) => byKey.has(entry.key)),
    }).then((saved) => {
      if (saved) onCancel()
    })
  }

  const createAndAdd = async (input: CustomFieldDefinitionInput) => {
    try {
      const field = await createField.mutateAsync(input)
      setCreated((current) => [...current, field])
      add(field.key)
      return true
    } catch {
      return false
    }
  }

  // Replace the dialog while adding a field. This component retains the request draft.
  if (creatingField) {
    return (
      <CustomFieldDialog
        draft={{ mode: 'create' }}
        saving={createField.isPending}
        onOpenChange={(open) => {
          if (!open && !createField.isPending) setCreatingField(false)
        }}
        onSave={createAndAdd}
      />
    )
  }

  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !saving) onCancel()
      }}
    >
      <FormDialogContent
        size="wide"
        onOpenAutoFocus={(event) => {
          if (!returnFocus.current) return
          const target = document.getElementById(returnFocus.current)
          returnFocus.current = null
          if (target) {
            event.preventDefault()
            target.focus()
          }
        }}
      >
        <DialogHeader>
          <DialogTitle creation={!requestType}>{requestType ? 'Edit request type' : 'New request type'}</DialogTitle>
          <DialogDescription>Customers choose this form in the support portal.</DialogDescription>
        </DialogHeader>
        <form
          onSubmit={(event) => {
            event.preventDefault()
            submit()
          }}
        >
          <FormDialogBody>
            <FormField id="request-type-name" label="Name">
              <QuietUnderlineInput
                id="request-type-name"
                value={name}
                maxLength={60}
                placeholder="e.g. Publishing issue"
                onChange={(event) => setName(event.target.value)}
              />
            </FormField>
            <FormField id="request-type-description" label="Description" optional>
              <QuietUnderlineInput
                id="request-type-description"
                value={description}
                maxLength={300}
                placeholder="Shown to customers in the portal"
                onChange={(event) => setDescription(event.target.value)}
              />
            </FormField>
            <div className="form-pair">
              <FormField id="request-type-priority" label="Priority">
                <Select value={priority} onValueChange={setPriority}>
                  <SelectTrigger
                    id="request-type-priority"
                    aria-label="Priority"
                    variant="underline"
                    className="w-full px-0.5"
                  >
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value={NONE}>Default (medium)</SelectItem>
                    {CONVERSATION_PRIORITY_OPTIONS.map((option) => (
                      <SelectItem key={option.value} value={option.value}>
                        {option.label}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </FormField>
              <FormField id="request-type-inbox" label="Inbox">
                <Select value={mailbox} onValueChange={setMailbox}>
                  <SelectTrigger id="request-type-inbox" aria-label="Inbox" variant="underline" className="w-full px-0.5">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value={NONE}>Usual routing</SelectItem>
                    {inboxes.map((inbox) => (
                      <SelectItem key={inbox.id} value={inbox.id}>
                        {inbox.name}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </FormField>
            </div>
            <SettingsSwitch
              id="request-visible"
              className="py-0"
              label="Show in the portal"
              description={
                enabled
                  ? 'Customers can choose this request type.'
                  : 'Hidden from customers. Existing conversations keep this type.'
              }
              checked={enabled}
              onCheckedChange={setEnabled}
              aria-label="Customers can choose this request type"
            />
            <section className="min-w-0">
              <div className="flex items-center justify-between gap-2 border-t border-quiet-divider-strong pt-3.5 pb-2.5">
                <h3 className="text-[13px] font-semibold">
                  Fields{' '}
                  {selected.length > 0 && <span className="font-normal text-quiet-text-secondary">({selected.length})</span>}
                </h3>
                <QuietDropdown
                  label="Add field"
                  options={available.map((field) => ({
                    value: field.key,
                    label: field.display_label,
                    trailing: (
                      <span className="text-xs text-muted-foreground">{customFieldTypeLabel(field.field_type)}</span>
                    ),
                  }))}
                  empty="Every field is on this type."
                  onSelect={add}
                  disabled={atLimit}
                  trigger={
                    <QuietTextAction type="button" data-add-row="" disabled={atLimit}>
                      <PlusSignIcon className="h-4 w-4" />
                      Add field
                    </QuietTextAction>
                  }
                />
              </div>
              {selected.length === 0 ? (
                <p className="text-xs text-quiet-text-secondary">Customers only need to enter a subject and message.</p>
              ) : (
                <div
                  aria-hidden
                  className={cn(
                    rowGrid,
                    'border-b border-quiet-divider-strong pb-1.5 text-center text-xs text-quiet-text-secondary max-[526px]:hidden',
                  )}
                >
                  <span className="text-left">Field</span>
                  <span>On form</span>
                  <span>Required</span>
                </div>
              )}
              <ol aria-label="Fields on this request type">
                {selected.map((entry, index) => {
                  const field = byKey.get(entry.key)
                  const label = field?.display_label ?? entry.key
                  const expanded = entry.customer_visible && expandedKey === entry.key
                  const helpId = 'request-help-' + entry.key
                  return (
                    <li
                      key={entry.key}
                      data-removable-row=""
                      data-testid="request-type-field"
                      className={cn('border-b border-quiet-divider-light', expanded && 'bg-quiet-row-selected')}
                    >
                      <div
                        className={cn(
                          rowGrid,
                          'min-h-[54px] py-[5px] max-[526px]:gap-1.5 max-[526px]:pt-[7px] max-[526px]:pb-2.5',
                        )}
                      >
                        <button
                          type="button"
                          className="flex min-w-0 items-center gap-[7px] rounded-sm py-[3px] text-left text-[13px] leading-[18px] font-medium wrap-anywhere hover:enabled:underline focus-visible:outline-2 focus-visible:outline-ring"
                          aria-label={'Help text for ' + label}
                          aria-expanded={expanded}
                          disabled={!entry.customer_visible}
                          aria-controls={expanded ? helpId : undefined}
                          onClick={() => setExpandedKey(expanded ? null : entry.key)}
                        >
                          <ArrowDown01Icon
                            className={cn(
                              'size-3.5 shrink-0 text-quiet-text-secondary',
                              !expanded && '-rotate-90',
                              !entry.customer_visible && 'invisible',
                            )}
                          />
                          <span>
                            {label}
                            <span className="block text-xs font-normal text-quiet-text-secondary">
                              {!field
                                ? 'Archived field'
                                : entry.customer_visible
                                  ? customFieldTypeLabel(field.field_type)
                                  : 'Internal only'}
                            </span>
                          </span>
                        </button>
                        <label className="flex items-center justify-center gap-1.5 text-xs max-[526px]:row-start-2 max-[526px]:justify-start max-[526px]:pl-5">
                          <Switch
                            checked={entry.customer_visible}
                            aria-label={'Customers see ' + label}
                            onCheckedChange={(visible) =>
                              patch(index, { customer_visible: visible, required: visible && entry.required })
                            }
                          />
                          <span className="min-[526px]:hidden">On form</span>
                        </label>
                        <label className="flex items-center justify-center gap-1.5 text-xs max-[526px]:row-start-2 max-[526px]:justify-end">
                          <Switch
                            checked={entry.required}
                            disabled={!entry.customer_visible}
                            aria-label={label + ' is required'}
                            onCheckedChange={(required) => patch(index, { required })}
                          />
                          <span className="min-[526px]:hidden">Required</span>
                        </label>
                        <div className="flex items-center justify-end max-[526px]:col-start-2 max-[526px]:row-start-1">
                          <QuietIconAction
                            type="button"
                            aria-label={'Move ' + label + ' up'}
                            disabled={index === 0}
                            onClick={() => move(index, -1)}
                          >
                            <ArrowUp01Icon className="size-4" />
                          </QuietIconAction>
                          <QuietIconAction
                            type="button"
                            aria-label={'Move ' + label + ' down'}
                            disabled={index === selected.length - 1}
                            onClick={() => move(index, 1)}
                          >
                            <ArrowDown01Icon className="size-4" />
                          </QuietIconAction>
                          <RowRemoveAction
                            label={'Remove ' + label}
                            disabled={saving}
                            question={'Remove “' + label + '” from this request type?'}
                            onRemove={() => setSelected(selected.filter((_, i) => i !== index))}
                          />
                        </div>
                      </div>
                      {expanded && (
                        <div className="pr-3.5 pb-3.5 pl-[27px]">
                          <FormField id={helpId} label="Customer help text" optional>
                            <QuietUnderlineInput
                              id={helpId}
                              aria-label={'Help text for ' + label}
                              value={entry.help_text}
                              maxLength={300}
                              placeholder={field?.description || 'Add a hint for customers'}
                              onChange={(event) => patch(index, { help_text: event.target.value })}
                            />
                          </FormField>
                        </div>
                      )}
                    </li>
                  )
                })}
              </ol>
              <div className="mt-[11px] flex flex-wrap items-center justify-between gap-2">
                <QuietTextAction
                  id="request-create-field"
                  type="button"
                  disabled={atLimit}
                  onClick={() => {
                    returnFocus.current = 'request-create-field'
                    setCreatingField(true)
                  }}
                >
                  <PlusSignIcon className="size-4" />
                  Create a field
                </QuietTextAction>
                <span className="text-xs text-quiet-text-secondary">
                  {atLimit
                    ? 'Field limit reached'
                    : selected.some((field) => field.customer_visible)
                      ? 'Expand a field to edit its help text.'
                      : ''}
                </span>
              </div>
            </section>
          </FormDialogBody>
          <FormActions
            type="submit"
            disabled={!trimmed}
            pending={saving}
            onCancel={onCancel}
            pendingLabel={requestType ? 'Saving…' : 'Creating…'}
          >
            {requestType ? 'Save request type' : 'Create request type'}
          </FormActions>
        </form>
      </FormDialogContent>
    </Dialog>
  )
}
