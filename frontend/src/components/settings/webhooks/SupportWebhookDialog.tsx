import { useState } from 'react'
import { FormActions } from '@/components/design-system/form-actions'
import { ActionHint } from '@/components/design-system/action-hint'
import { FormDialogBody, FormDialogContent, FormField } from '@/components/design-system/overlay-layout'
import { QuietSegmentedToggle } from '@/components/design-system/quiet-segmented-toggle'
import { QuietUnderlineInput } from '@/components/design-system/quiet'
import { Checkbox } from '@/components/ui/checkbox'
import { Dialog, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import type { WebhookEndpoint, WebhookEndpointInput, WebhookEventType } from '@/lib/pmTypes'
import { toggleListValue } from '@/lib/toggleListValue'
import { WEBHOOK_EVENTS, webhookURLProblem } from '@/lib/supportWebhooks'

type Scope = 'all' | 'choose'

function DeliveryScope<T extends string>({
  title,
  summary,
  options,
  scope,
  onScopeChange,
  selected,
  onChange,
}: {
  title: string
  summary: string
  options: { value: T; label: string; description?: string }[]
  scope: Scope
  onScopeChange: (scope: Scope) => void
  selected: T[]
  onChange: (next: T[]) => void
}) {
  return (
    <section className="min-w-0 [&+section]:border-t [&+section]:border-quiet-divider-strong [&+section]:pt-3.5">
      <div className="flex flex-wrap items-center gap-x-2.5 gap-y-1">
        <h3 className="text-[13px] font-semibold">{title}</h3>
        {scope === 'choose' && selected.length > 0 && (
          <span aria-live="polite" className="text-xs text-quiet-text-secondary max-[370px]:sr-only">
            {selected.length} of {options.length} selected
          </span>
        )}
        <QuietSegmentedToggle<Scope>
          className="ml-auto"
          ariaLabel={title + ' filter'}
          value={scope}
          options={[
            { value: 'all', label: 'All' },
            { value: 'choose', label: 'Choose' },
          ]}
          onChange={onScopeChange}
        />
      </div>
      {scope === 'all' ? (
        <p className="mt-1 text-xs text-quiet-text-secondary">{summary}</p>
      ) : (
        <div className="mt-[7px] grid grid-cols-1 gap-x-3 gap-y-0.5 min-[481px]:grid-cols-2">
          {options.map(({ value, label, description }) => {
            const checked = selected.includes(value)
            const item = (
              <label className="flex min-h-8 min-w-0 flex-1 cursor-pointer items-center gap-2 rounded-md py-1.5 pr-1 text-[13px] leading-[17px] hover:bg-quiet-hover">
                <Checkbox checked={checked} onCheckedChange={() => onChange(toggleListValue(selected, value))} />
                <span className={checked ? 'font-medium wrap-anywhere' : 'wrap-anywhere'}>{label}</span>
              </label>
            )
            return description ? (
              <ActionHint key={value} label={label} hint={description}>
                {item}
              </ActionHint>
            ) : (
              <div key={value} className="flex min-w-0">
                {item}
              </div>
            )
          })}
        </div>
      )}
    </section>
  )
}

interface SupportWebhookDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  webhook: WebhookEndpoint | null
  inboxes: { id: string; name: string }[]
  saving: boolean
  onSave: (input: WebhookEndpointInput) => Promise<boolean>
}

/** Add or edit one webhook endpoint. */
export function SupportWebhookDialog({ open, onOpenChange, webhook, inboxes, saving, onSave }: SupportWebhookDialogProps) {
  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (!saving) onOpenChange(next)
      }}
    >
      <FormDialogContent size="wide">
        <DialogHeader>
          <DialogTitle creation={!webhook}>{webhook ? 'Edit webhook' : 'Add webhook'}</DialogTitle>
          <DialogDescription>Helpin sends signed POST requests and retries failures for about a day.</DialogDescription>
        </DialogHeader>
        {open ? (
          <SupportWebhookForm
            // A fresh form for each opening starts from the webhook being edited.
            key={webhook?.id ?? 'new'}
            webhook={webhook}
            inboxes={inboxes}
            saving={saving}
            onCancel={() => onOpenChange(false)}
            onSave={async (input) => {
              if (await onSave(input)) onOpenChange(false)
            }}
          />
        ) : null}
      </FormDialogContent>
    </Dialog>
  )
}

function SupportWebhookForm({
  webhook,
  inboxes,
  saving,
  onCancel,
  onSave,
}: {
  webhook: WebhookEndpoint | null
  inboxes: { id: string; name: string }[]
  saving: boolean
  onCancel: () => void
  onSave: (input: WebhookEndpointInput) => Promise<void>
}) {
  const [url, setURL] = useState(webhook?.url ?? '')
  const [description, setDescription] = useState(webhook?.description ?? '')
  const [events, setEvents] = useState<WebhookEventType[]>(webhook?.events ?? [])
  const [mailboxIds, setMailboxIds] = useState<string[]>(webhook?.mailbox_ids ?? [])
  // Empty arrays subscribe to everything. Keep an unfinished custom list distinct from All.
  const [eventScope, setEventScope] = useState<Scope>(events.length ? 'choose' : 'all')
  const [inboxScope, setInboxScope] = useState<Scope>(mailboxIds.length ? 'choose' : 'all')
  const [validateURL, setValidateURL] = useState(false)
  const problem = webhookURLProblem(url)
  const urlError = validateURL && problem
  const missing =
    eventScope === 'choose' && !events.length
      ? 'Choose an event or select All.'
      : inboxScope === 'choose' && !mailboxIds.length
        ? 'Choose an inbox or select All.'
        : null
  const inboxOptions = [
    { value: 'shared', label: 'Main inbox' },
    ...inboxes.map(({ id, name }) => ({ value: id, label: name })),
    // Keep previously selected archived inboxes visible and removable.
    ...(webhook?.mailbox_ids ?? [])
      .filter((id) => id !== 'shared' && !inboxes.some((inbox) => inbox.id === id))
      .map((value) => ({ value, label: 'Archived inbox' })),
  ]

  const submit = () => {
    if (saving || missing) return
    setValidateURL(true)
    if (problem) {
      document.getElementById('webhook-url')?.focus()
      return
    }
    void onSave({
      url: url.trim(),
      description: description.trim(),
      events: eventScope === 'all' ? [] : events,
      mailbox_ids: inboxScope === 'all' ? [] : mailboxIds,
      ...(webhook ? { enabled: webhook.enabled } : {}),
    })
  }

  return (
    <form
      noValidate
      onSubmit={(event) => {
        event.preventDefault()
        submit()
      }}
    >
      <FormDialogBody>
        <FormField id="webhook-url" label="Endpoint URL">
          <QuietUnderlineInput
            id="webhook-url"
            type="url"
            inputMode="url"
            autoComplete="off"
            autoFocus
            value={url}
            placeholder="https://example.com/helpin/webhooks"
            onChange={(event) => setURL(event.target.value)}
            aria-invalid={Boolean(urlError)}
            aria-describedby={urlError ? 'webhook-error' : undefined}
          />
        </FormField>
        <FormField id="webhook-description" label="Description" optional>
          <QuietUnderlineInput
            id="webhook-description"
            value={description}
            maxLength={200}
            placeholder="e.g. Support alerts"
            onChange={(event) => setDescription(event.target.value)}
          />
        </FormField>
        <DeliveryScope<WebhookEventType>
          title="Events"
          summary="Sends every event, including future event types."
          options={WEBHOOK_EVENTS}
          scope={eventScope}
          onScopeChange={setEventScope}
          selected={events}
          onChange={setEvents}
        />
        <DeliveryScope
          title="Inboxes"
          summary="Includes conversations from all inboxes."
          options={inboxOptions}
          scope={inboxScope}
          onScopeChange={setInboxScope}
          selected={mailboxIds}
          onChange={setMailboxIds}
        />
      </FormDialogBody>
      <FormActions
        type="submit"
        onCancel={onCancel}
        pending={saving}
        disabled={Boolean(missing)}
        pendingLabel={webhook ? 'Saving…' : 'Adding…'}
        feedback={
          (urlError || missing) && (
            <p id="webhook-error" role="alert" className="text-xs leading-[18px] text-quiet-danger-action">
              {urlError || missing}
            </p>
          )
        }
      >
        {webhook ? 'Save webhook' : 'Add webhook'}
      </FormActions>
    </form>
  )
}
