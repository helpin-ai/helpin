import { useState } from 'react'
import { ActionHint } from '@/components/design-system/action-hint'
import { FormDialogBody, FormDialogContent, FormDropdown, FormField } from '@/components/design-system/overlay-layout'
import { QuietUnderlineInput } from '@/components/design-system/quiet'
import { FormActions } from '@/components/design-system/form-actions'
import { Dialog, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/design-system/quiet-dropdown-select'
import { Switch } from '@/components/ui/switch'
import { SUPPORT_SLA_NO_TIER, type SupportSLAPolicy, type SupportSLAPolicyInput, type SupportSLATier } from '@/lib/pmTypes'
import {
  MAX_SLA_POLICY_COMPANIES,
  draftToPolicyInput,
  emptySLAPolicyDraft,
  policyToDraft,
  type SLAPolicyDraft,
  type SLAPolicyErrorField,
  type SLATargetDraft,
  type SLATargetUnit,
} from '@/lib/supportSLAPolicyForm'
import { toggleListValue } from '@/lib/toggleListValue'
import { useRequestTypes } from '@/hooks/queries/useCustomFields'
import { Clock01Icon, FilterHorizontalIcon, InformationCircleIcon, Notification02Icon } from '@/lib/icons'
import { SettingsSwitch } from '../SettingsFields'
import { SettingsDisclosure } from '../SettingsSection'
import './sla-policy-dialog.css'
import { SLACompanyPicker } from './SLACompanyPicker'
import { SUPPORT_CHANNELS } from '@/lib/supportChannels'

const PRIORITIES = [
  { value: 'urgent', label: 'Urgent' },
  { value: 'high', label: 'High' },
  { value: 'medium', label: 'Medium' },
  { value: 'low', label: 'Low' },
]

const CHANNELS = SUPPORT_CHANNELS.filter((channel) => channel.slaChannel).map((channel) => ({
  value: channel.key,
  label: channel.label,
}))

const NOBODY = '__nobody__'
const UNITS: SLATargetUnit[] = ['minutes', 'hours', 'days']
const TARGETS = [
  {
    key: 'firstResponse',
    id: 'sla-first',
    label: 'First response',
    help: "From the customer's first message to the first teammate reply.",
  },
  {
    key: 'nextResponse',
    id: 'sla-next',
    label: 'Next response',
    help: 'From each later customer message to the next teammate reply.',
  },
  {
    key: 'resolution',
    id: 'sla-resolution',
    label: 'Resolution',
    help: 'From creation until the conversation is resolved.',
  },
] as const

const errorControls: Record<SLAPolicyErrorField, string> = {
  name: 'sla-policy-name',
  firstResponse: 'sla-first-amount',
  nextResponse: 'sla-next-amount',
  resolution: 'sla-resolution-amount',
  targets: 'sla-first-enabled',
  companies: 'sla-companies',
  notifyUserIds: 'sla-notify',
  warnBefore: 'sla-warn-amount',
}

function unitLabel(unit: SLATargetUnit, amount: string) {
  return Number(amount) === 1 ? unit.slice(0, -1) : unit
}

function TargetRow({
  id,
  label,
  help,
  value,
  onChange,
  invalid,
}: {
  id: string
  label: string
  help: string
  value: SLATargetDraft
  onChange: (value: SLATargetDraft) => void
  invalid: boolean
}) {
  return (
    <div className="sla-duration">
      <ActionHint label={label} hint={help}>
        <Label htmlFor={id + '-enabled'} className="cursor-pointer gap-1.5 font-normal!">
          {label}
          <InformationCircleIcon className="size-3.5 shrink-0 text-quiet-text-tertiary" aria-hidden />
        </Label>
      </ActionHint>
      <span className="sr-only" id={id + '-help'}>
        {help}
      </span>
      <QuietUnderlineInput
        id={id + '-amount'}
        aria-label={label + ' target'}
        aria-invalid={invalid}
        aria-describedby={invalid ? 'sla-validation' : id + '-help'}
        type="number"
        min={1}
        step={1}
        value={value.amount}
        disabled={!value.enabled}
        onChange={(event) => onChange({ ...value, amount: event.target.value })}
      />
      <Select
        value={value.unit}
        onValueChange={(unit) => onChange({ ...value, unit: unit as SLATargetUnit })}
        disabled={!value.enabled}
      >
        <SelectTrigger aria-label={label + ' unit'} variant="underline" className="w-full px-0.5">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          {UNITS.map((unit) => (
            <SelectItem key={unit} value={unit}>
              {unitLabel(unit, value.amount)}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      <Switch
        id={id + '-enabled'}
        checked={value.enabled}
        onCheckedChange={(enabled) => onChange({ ...value, enabled })}
        aria-label={'Use a ' + label.toLowerCase() + ' target'}
        aria-describedby={id + '-help'}
      />
    </div>
  )
}

interface SupportSLAPolicyDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  policy: SupportSLAPolicy | null
  workspaceId: string
  inboxes: { id: string; name: string }[]
  tiers: SupportSLATier[]
  /** Teammates who can be notified or assigned, by user ID. */
  teammates: { id: string; name: string }[]
  businessHoursConfigured: boolean
  saving: boolean
  onSave: (input: SupportSLAPolicyInput) => Promise<boolean>
}

/** Create or edit one SLA policy. */
export function SupportSLAPolicyDialog({
  open,
  onOpenChange,
  policy,
  workspaceId,
  inboxes,
  tiers,
  teammates,
  businessHoursConfigured,
  saving,
  onSave,
}: SupportSLAPolicyDialogProps) {
  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (!saving) onOpenChange(next)
      }}
    >
      <FormDialogContent size="wide">
        <DialogHeader>
          <DialogTitle creation={!policy}>{policy ? 'Edit SLA policy' : 'New SLA policy'}</DialogTitle>
          <DialogDescription>The first matching policy applies to each new conversation.</DialogDescription>
        </DialogHeader>
        {open ? (
          <SupportSLAPolicyForm
            // A fresh form for each opening starts from the policy being edited.
            key={policy?.id ?? 'new'}
            policy={policy}
            workspaceId={workspaceId}
            inboxes={inboxes}
            tiers={tiers}
            teammates={teammates}
            businessHoursConfigured={businessHoursConfigured}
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

function SupportSLAPolicyForm({
  policy,
  workspaceId,
  inboxes,
  tiers,
  teammates,
  businessHoursConfigured,
  saving,
  onCancel,
  onSave,
}: {
  policy: SupportSLAPolicy | null
  workspaceId: string
  inboxes: { id: string; name: string }[]
  tiers: SupportSLATier[]
  teammates: { id: string; name: string }[]
  businessHoursConfigured: boolean
  saving: boolean
  onCancel: () => void
  onSave: (input: SupportSLAPolicyInput) => Promise<void>
}) {
  const { requestTypes } = useRequestTypes(workspaceId)
  const [draft, setDraft] = useState<SLAPolicyDraft>(() => (policy ? policyToDraft(policy) : emptySLAPolicyDraft()))
  const [submitted, setSubmitted] = useState(false)
  const [scopeOpen, setScopeOpen] = useState(false)
  const [alertsOpen, setAlertsOpen] = useState(false)
  const [clockOpen, setClockOpen] = useState(false)
  const update = (patch: Partial<SLAPolicyDraft>) => setDraft((current) => ({ ...current, ...patch }))
  const { input, errors, firstInvalid } = draftToPolicyInput(draft)
  const message = submitted ? errors[0] : undefined
  const revealError = () => {
    if (!firstInvalid) return
    if (firstInvalid === 'companies') setScopeOpen(true)
    if (firstInvalid === 'warnBefore' || firstInvalid === 'notifyUserIds') setAlertsOpen(true)
    requestAnimationFrame(() => {
      const field = document.getElementById(errorControls[firstInvalid])
      field?.scrollIntoView({ block: 'center' })
      field?.focus({ preventScroll: true })
    })
  }
  const submit = () => {
    if (saving) return
    setSubmitted(true)
    if (input) void onSave(input)
    else revealError()
  }

  const groups = [
    { key: 'priorities', label: 'Priority', all: 'All priorities', options: PRIORITIES },
    {
      key: 'mailboxIds',
      label: 'Inbox',
      all: 'All inboxes',
      options: [{ value: 'shared', label: 'Main inbox' }, ...choices(inboxes)],
    },
    { key: 'channels', label: 'Channel', all: 'All channels', options: CHANNELS },
    { key: 'requestTypeIds', label: 'Request type', all: 'All request types', options: choices(requestTypes) },
    {
      key: 'companyTierIds',
      label: 'Company tier',
      all: 'All tiers',
      options:
        tiers.length || draft.companyTierIds.length
          ? [...choices(tiers), { value: SUPPORT_SLA_NO_TIER, label: 'No tier' }]
          : [],
    },
  ] as const
  const scope = groups.flatMap(({ key, options }) =>
    draft[key].map((id) => options.find((o) => o.value === id)?.label ?? 'Unavailable'),
  )
  scope.push(...draft.companies.map((company) => company.name))
  const hours = draft.businessHours && businessHoursConfigured ? 'Business hours' : 'Calendar hours'
  const pauses = draft.pauseWhileWaiting ? 'pauses while waiting on customers' : 'runs while waiting on customers'

  return (
    <form
      noValidate
      onSubmit={(event) => {
        event.preventDefault()
        submit()
      }}
    >
      <FormDialogBody>
        <FormField id="sla-policy-name" label="Policy name">
          <QuietUnderlineInput
            id="sla-policy-name"
            value={draft.name}
            autoFocus
            maxLength={120}
            placeholder="e.g. Priority support"
            aria-invalid={submitted && firstInvalid === 'name'}
            aria-describedby={submitted && firstInvalid === 'name' ? 'sla-validation' : undefined}
            onChange={(event) => update({ name: event.target.value })}
          />
        </FormField>
        <SettingsDisclosure
          title="Applies to"
          icon={FilterHorizontalIcon}
          expanded={scopeOpen}
          onToggle={() => setScopeOpen(!scopeOpen)}
          className="form-disclosure mb-0!"
          bodyClassName="space-y-4"
          summary={scope.join(', ') || 'All conversations'}
          description="An empty filter matches every option."
        >
          <div className="form-pair">
            {groups.map(({ key, label, all, options }) => {
              if (!options.length && !draft[key].length) return null
              const unavailable = draft[key].filter((id) => !options.some((o) => o.value === id))
              return (
                <FormDropdown
                  key={key}
                  id={'sla-' + key}
                  label={label}
                  multiple
                  options={[...options, ...unavailable.map((value) => ({ value, label: 'Unavailable' }))]}
                  selected={draft[key]}
                  placeholder={all}
                  onSelect={(id) => update({ [key]: toggleListValue(draft[key], id) })}
                />
              )
            })}
            <fieldset id="sla-companies" tabIndex={-1} className="min-w-0">
              <legend className="mb-2">Company</legend>
              <SLACompanyPicker
                workspaceId={workspaceId}
                value={draft.companies}
                limit={MAX_SLA_POLICY_COMPANIES}
                onChange={(companies) => update({ companies })}
              />
            </fieldset>
          </div>
          {draft.companyTierIds.includes(SUPPORT_SLA_NO_TIER) && (
            <p className="text-xs text-quiet-text-secondary">No tier includes conversations without a company.</p>
          )}
        </SettingsDisclosure>
        <fieldset className="min-w-0">
          <legend className="mb-[5px]">Response and resolution targets</legend>
          {TARGETS.map(({ key, id, label, help }) => (
            <TargetRow
              key={key}
              id={id}
              label={label}
              help={help}
              value={draft[key]}
              invalid={submitted && firstInvalid === key}
              onChange={(target) => update({ [key]: target })}
            />
          ))}
        </fieldset>
        <div className="grid min-w-0 grid-cols-1 gap-2.5">
          <SLAAlertFields
            draft={draft}
            teammates={teammates}
            update={update}
            open={alertsOpen}
            onToggle={() => setAlertsOpen(!alertsOpen)}
            invalid={submitted && firstInvalid === 'warnBefore'}
          />
          <SettingsDisclosure
            title="Time tracking"
            icon={Clock01Icon}
            expanded={clockOpen}
            onToggle={() => setClockOpen(!clockOpen)}
            className="form-disclosure"
            bodyClassName="space-y-4"
            summary={hours + ', ' + pauses}
          >
            <SettingsSwitch
              id="sla-business-hours"
              label="Count business hours only"
              className="py-0"
              description={
                businessHoursConfigured
                  ? 'Uses the schedule set in Chat widget settings.'
                  : 'Set up business hours in Chat widget settings. Until then, targets use calendar time.'
              }
              checked={draft.businessHours}
              onCheckedChange={(businessHours) => update({ businessHours })}
            />
            <SettingsSwitch
              id="sla-pause"
              label="Pause resolution while waiting on the customer"
              className="py-0"
              description="Applies after a teammate replies and marks Waiting on customer. Snoozing and team waits keep the clock running."
              checked={draft.pauseWhileWaiting}
              onCheckedChange={(pauseWhileWaiting) => update({ pauseWhileWaiting })}
            />
          </SettingsDisclosure>
        </div>
        <SettingsSwitch
          id="sla-enabled"
          label="Enable policy"
          className="py-0"
          description={
            !draft.enabled
              ? 'Save this policy without starting it.'
              : policy
                ? 'Changes only apply to new conversations. Past results stay the same.'
                : 'Starts tracking new conversations when you save.'
          }
          checked={draft.enabled}
          onCheckedChange={(enabled) => update({ enabled })}
        />
      </FormDialogBody>
      <FormActions
        type="submit"
        onCancel={onCancel}
        pending={saving}
        pendingLabel={policy ? 'Saving…' : 'Creating…'}
        feedback={
          message && (
            <div role="alert" id="sla-validation">
              <button
                type="button"
                className="text-left text-xs leading-[18px] text-quiet-danger-action hover:underline"
                onClick={revealError}
              >
                {message}
              </button>
            </div>
          )
        }
      >
        {policy ? 'Save policy' : 'Create policy'}
      </FormActions>
    </form>
  )
}

function choices(items: { id: string; name: string }[]) {
  return items.map(({ id, name }) => ({ value: id, label: name }))
}

function SLAAlertFields({
  draft,
  teammates,
  update,
  open,
  onToggle,
  invalid,
}: {
  draft: SLAPolicyDraft
  teammates: SupportSLAPolicyDialogProps['teammates']
  update: (patch: Partial<SLAPolicyDraft>) => void
  open: boolean
  onToggle: () => void
  invalid: boolean
}) {
  const names = new Map(teammates.map(({ id, name }) => [id, name]))
  const notified = draft.notifyUserIds.map((id) => names.get(id) ?? 'Former teammate')
  if (draft.notifyCSOwner) notified.push('the customer success owner')
  const former = draft.notifyUserIds.filter((id) => !names.has(id))
  const { amount, unit, enabled } = draft.warnBefore
  const warning = enabled ? amount + ' ' + unitLabel(unit, amount) + ' before a breach' : 'No advance warning'
  return (
    <SettingsDisclosure
      title="Warnings and notifications"
      icon={Notification02Icon}
      expanded={open}
      onToggle={onToggle}
      className="form-disclosure not-last:mb-2.5!"
      bodyClassName="space-y-4"
      summary={warning + (notified.length ? ', also notify ' + notified.join(', ') : '')}
    >
      <TargetRow
        id="sla-warn"
        label="Warn before"
        help="The assignee or inbox teammates get one warning per due time."
        value={draft.warnBefore}
        invalid={invalid}
        onChange={(warnBefore) => update({ warnBefore })}
      />
      <FormDropdown
        id="sla-notify"
        label="Also notify on warnings and breaches"
        ariaLabel="Teammates to notify"
        selected={draft.notifyUserIds}
        multiple
        placeholder="Nobody else"
        options={[...choices(teammates), ...former.map((value) => ({ value, label: 'Former teammate' }))]}
        onSelect={(id) => update({ notifyUserIds: toggleListValue(draft.notifyUserIds, id) })}
      />
      <SettingsSwitch
        id="sla-notify-cs-owner"
        label="Notify the customer success owner"
        className="py-0"
        description="When the company has one assigned."
        checked={draft.notifyCSOwner}
        onCheckedChange={(notifyCSOwner) => update({ notifyCSOwner })}
      />
      {enabled && (
        <FormField id="sla-assign" label="If unassigned at the warning, assign to">
          <Select
            value={draft.assignUserId ?? NOBODY}
            onValueChange={(value) => update({ assignUserId: value === NOBODY ? null : value })}
          >
            <SelectTrigger id="sla-assign" aria-label="Assign at the warning" variant="underline" className="w-full px-0.5">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={NOBODY}>Nobody, only notify</SelectItem>
              {draft.assignUserId && !names.has(draft.assignUserId) ? (
                <SelectItem value={draft.assignUserId}>Former teammate</SelectItem>
              ) : null}
              {teammates.map((teammate) => (
                <SelectItem key={teammate.id} value={teammate.id}>
                  {teammate.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </FormField>
      )}
    </SettingsDisclosure>
  )
}
