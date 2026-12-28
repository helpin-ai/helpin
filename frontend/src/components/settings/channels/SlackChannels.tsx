import { Fragment, useId, useState } from 'react'
import { useQuery, useQueryClient, useMutation, type UseQueryResult } from '@tanstack/react-query'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { Switch } from '@/components/ui/switch'
import { Card, CardContent } from '@/components/ui/card'
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogFooter,
} from '@/components/ui/dialog'
import { useConfirm } from '@/components/ui/confirm-dialog'
import { QuietFilterDropdown, QuietSelect } from '@/components/design-system/quiet-select'
import {
  QuietPropertyRow,
  QuietStatusText,
  QuietTextAction,
} from '@/components/design-system/quiet'
import { CRMRecordPicker } from '@/components/automation/CRMRecordPicker'
import { Alert01Icon, SlackIcon } from '@/lib/icons'
import { slackChannelLabel } from '@/lib/supportChannels'
import { useAccessibleTeams } from '@/hooks/useAccessibleTeams'
import { useEpics } from '@/hooks/queries/useEpics'
import { useCompany } from '@/hooks/queries/useCRM'
import { useInboxScopes } from '@/hooks/queries/useSupport'
import {
  slackService,
  type SlackChannel,
  type SlackPurpose,
  type SlackRoute,
} from '@/lib/services/slackService'

const purposes = {
  support: 'Receive customer requests from Slack',
  mixed: 'Receive customer requests from Slack',
  inbox: 'Handle Helpin inboxes in Slack',
  pm: 'Task defaults',
}
const purposeTooltips: Record<SlackPurpose, string> = {
  support: 'New Slack threads become Helpin support conversations.',
  mixed: 'Mention @Helpin or choose “Create support request” in Slack.',
  pm: 'Prefill the team or epic for tasks created in these channels.',
  inbox: 'Share new conversations from selected inboxes with your support team.',
}
const emptyRoute: SlackRoute = {
  channel_id: '',
  channel_name: '',
  purpose: 'support',
  mailbox_id: null,
  team_id: null,
  epic_id: null,
}
const errorText = (error: unknown) =>
  error instanceof Error ? error.message : 'Could not update Slack settings'

const inboxList = new Intl.ListFormat('en', { type: 'disjunction' })
const sharedInboxNames = new Intl.ListFormat('en', { type: 'conjunction' })
const ruleFieldClass = 'px-0 [&>span:first-child]:hidden max-sm:grid max-sm:grid-cols-1 max-sm:gap-0 max-sm:[&>span]:w-auto'
const ruleNameClass = 'font-semibold text-foreground'
const entityWords = { inbox: /\binbox(?:es)?\b/i, team: /\bteams?\b/i, epic: /\bepics?\b/i }

function ruleDestination(kind: keyof typeof entityWords, name?: string) {
  if (!name) return `the selected ${kind}`
  return <>the <strong className={ruleNameClass}>{name}</strong>{!entityWords[kind].test(name) && ` ${kind}`}</>
}

function describeRule(route: SlackRoute, inboxName: (id?: string | null) => string | undefined, team?: string, epic?: string) {
  switch (route.purpose) {
    case 'support':
      return <>Each new customer thread opens a conversation in {ruleDestination('inbox', inboxName(route.mailbox_id))}.</>
    case 'mixed':
      return <>Use “Create support request” on a Slack message to open a conversation in {ruleDestination('inbox', inboxName(route.mailbox_id))}.</>
    case 'inbox': {
      const inboxes = inboxList.formatToParts(route.mailbox_ids ?? []).map((part, index) => (
        <Fragment key={index}>{part.type === 'element' ? ruleDestination('inbox', inboxName(part.value)) : part.value}</Fragment>
      ))
      return <>Each new conversation in {inboxes.length ? inboxes : 'the selected inboxes'} gets its own thread here.</>
    }
    case 'pm':
      if (!route.team_id && !route.epic_id) return 'Choose the team and epic when creating a task.'
      return <>Tasks created here default to {route.team_id && ruleDestination('team', team)}{route.team_id && route.epic_id && ' and '}{route.epic_id && ruleDestination('epic', epic)}.</>
  }
}

function RuleCompany({ workspaceId, id }: { workspaceId: string; id: string }) {
  const { data } = useCompany(workspaceId, id)
  return data?.name ? <span className="text-xs font-normal text-muted-foreground">Default company · <strong className={ruleNameClass}>{data.name}</strong></span> : null
}

export function SlackChannels({
  workspaceId,
  slug,
  hasSupport,
  canManageFeed,
  initialInbox,
  hasCRM,
  hasPM,
}: {
  workspaceId: string
  slug: string
  hasSupport: boolean
  canManageFeed: boolean
  initialInbox?: string
  hasCRM?: boolean
  hasPM: boolean
}) {
  const key = ['slack', workspaceId]
  const client = useQueryClient()
  const settings = useQuery({
    queryKey: key,
    queryFn: () => slackService.settings(workspaceId),
  })
  const [draft, setDraft] = useState<SlackRoute | null>(null)
  const confirm = useConfirm()
  const refresh = () => client.invalidateQueries({ queryKey: key })
  const install = useMutation({
    mutationFn: () => slackService.start(workspaceId),
    onSuccess: ({ url }) => {
      sessionStorage.setItem(
        'slack-install',
        JSON.stringify({ workspaceId, slug, initialInbox }),
      )
      window.location.assign(url)
    },
    onError: (e) => toast.error(errorText(e)),
  })
  const disconnect = useMutation({
    mutationFn: () => slackService.disconnect(workspaceId),
    onSuccess: refresh,
    onError: (e) => toast.error(errorText(e)),
  })
  const ai = useMutation({
    mutationFn: (enabled: boolean) => slackService.setAI(workspaceId, enabled),
    onSuccess: refresh,
    onError: (e) => toast.error(errorText(e)),
  })
  const data = settings.data
  const scopes = useInboxScopes(workspaceId, hasSupport)
  const inboxName = (id?: string | null) => !id || id === 'shared' ? 'Main inbox' : scopes.data?.mailboxes.find(box => box.id === id)?.name
  const { teams } = useAccessibleTeams(hasPM && data?.routes?.some(rule => rule.team_id) ? workspaceId : '')
  const { data: epics } = useEpics(hasPM && data?.routes?.some(rule => rule.epic_id) ? workspaceId : '')
  const [dismissedInbox, setDismissedInbox] = useState<string>()
  const requestedRule = canManageFeed && initialInbox && initialInbox !== dismissedInbox && data?.connected
    ? data.routes?.find(rule => rule.purpose === 'inbox' && rule.mailbox_ids?.includes(initialInbox))
      ?? { ...emptyRoute, purpose: 'inbox' as const, mailbox_ids: [initialInbox] }
    : null
  const editor = draft ?? requestedRule
  const channels = useQuery({
    queryKey: ['slackChannels', workspaceId],
    queryFn: () => slackService.channels(workspaceId),
    enabled: !!editor || !!data?.routes?.some(rule => rule.purpose === 'support' || rule.purpose === 'mixed'),
    staleTime: 60_000,
  })
  const closeEditor = () => { setDraft(null); setDismissedInbox(initialInbox) }
  return (
    <Card className="gap-0 rounded-lg border-border/70 py-0">
      <CardContent className="px-4 py-3">
        <header className="grid grid-cols-[auto_minmax(0,1fr)] items-center gap-x-3 gap-y-2 sm:grid-cols-[auto_minmax(0,1fr)_auto]">
          <SlackIcon className="size-5 shrink-0" />
          <div className="min-w-0 flex-1">
            <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
              <h2 className="text-sm font-semibold text-quiet-text-primary">Slack</h2>
              {data?.connected && <QuietStatusText tone="positive">Connected</QuietStatusText>}
            </div>
            <p className="text-xs text-muted-foreground">
              {settings.isLoading
                ? 'Loading connection…'
                : settings.isError
                  ? 'Could not load connection'
                  : data?.connected
                    ? data.workspace_name
                    : data?.configured
                      ? 'Connect your workspace to use @Helpin in Slack.'
                      : 'Configure the Slack app on your Helpin instance to connect.'}
            </p>
          </div>
          {data?.connected ? (
            <div className="col-start-2 flex items-center gap-1 sm:col-start-3 sm:row-start-1">
              <Button
                size="sm"
                variant="ghost"
                disabled={
                  !data.configured || install.isPending || disconnect.isPending
                }
                onClick={() => install.mutate()}
              >
                Reauthorize
              </Button>
              <Button
                size="sm"
                variant="ghost"
                disabled={disconnect.isPending}
                onClick={async () => {
                  if (
                    await confirm({
                      title: 'Disconnect Slack?',
                      description:
                        'Message delivery will stop for all connected Slack channels.',
                      confirmText: 'Disconnect',
                      variant: 'destructive',
                    })
                  )
                    disconnect.mutate()
                }}
              >
                Disconnect
              </Button>
            </div>
          ) : (
            <Button
              size="sm"
              variant="outline"
              className="col-start-2 justify-self-start sm:col-start-3 sm:row-start-1"
              disabled={!data?.configured || install.isPending}
              onClick={() => install.mutate()}
            >
              Connect Slack
            </Button>
          )}
        </header>
        {data?.configured && (
          <p className="mt-2 text-xs text-quiet-text-secondary">
            {data.connected ? 'Reauthorizing' : 'Connecting'} also asks Slack to post your synced task replies as you. Each teammate approves their own account.
          </p>
        )}
        {data?.connected && (
          <div className="-mx-4 mt-3 border-t border-quiet-divider-strong px-4">
            <label className="flex items-center justify-between gap-3 border-b border-quiet-divider-light py-3.5 text-sm font-medium">
              AI questions, drafts, and summaries
              <Switch
                checked={!!data.ai_enabled}
                disabled={ai.isPending}
                onCheckedChange={(enabled) => ai.mutate(enabled)}
              />
            </label>
            <div className="flex items-center justify-between gap-3 py-3">
              <div className="min-w-0 space-y-1">
                <h3 className="text-sm font-medium">Channel rules</h3>
                {hasPM && <p className="text-xs text-muted-foreground">Invite @Helpin to an internal Slack channel to link and sync task threads. Rules are optional.</p>}
              </div>
              <Button
                size="sm"
                variant="outline"
                onClick={() =>
                  setDraft({
                    ...emptyRoute,
                    purpose: hasSupport ? 'support' : 'pm',
                  })
                }
              >
                Add rule
              </Button>
            </div>
            {data.routes?.map((route) => {
              const action = route.purpose === 'inbox' && !canManageFeed ? 'View rule' : 'Edit rule'
              const channelName = slackChannelLabel(route.channel_name)
              const descriptionId = `slack-rule-${route.channel_id}-description`
              return (
                <Button
                  key={route.channel_id}
                  variant="ghost"
                  aria-label={`${action} for ${channelName}`}
                  aria-describedby={descriptionId}
                  aria-haspopup="dialog"
                  onClick={() => setDraft(route)}
                  className="flex h-auto w-full items-center justify-between gap-4 whitespace-normal rounded-none border-b py-3 text-left last:border-b-0"
                >
                  <span className="flex min-w-0 flex-col items-start gap-1">
                    <span className="flex max-w-full items-baseline gap-2">
                      <span className="truncate font-semibold">{channelName}</span>
                      {channels.data?.some(channel => channel.id === route.channel_id && channel.is_ext_shared) &&
                        <span className="shrink-0 text-xs font-normal text-muted-foreground">Slack Connect</span>}
                    </span>
                    <span id={descriptionId} className="max-w-full text-xs font-normal leading-relaxed text-muted-foreground">
                      {describeRule(route, inboxName, teams.find(team => team.id === route.team_id)?.name, epics?.find(({ epic }) => epic.id === route.epic_id)?.epic.name)}
                    </span>
                    {hasCRM && route.crm_company_id && <RuleCompany workspaceId={workspaceId} id={route.crm_company_id} />}
                  </span>
                  <span className="shrink-0 text-xs font-medium text-foreground opacity-0 group-hover/button:opacity-100 group-focus-visible/button:opacity-100">{action}</span>
                </Button>
              )
            })}
          </div>
        )}
        {editor && (
          <RouteDialog
            channels={channels}
            initial={editor}
            canManageFeed={canManageFeed}
            rules={data?.routes ?? []}
            hasSupport={hasSupport}
            hasCRM={hasCRM}
            hasPM={hasPM}
            workspaceId={workspaceId}
            onClose={closeEditor}
            onSaved={() => {
              closeEditor()
              void refresh()
            }}
          />
        )}
      </CardContent>
    </Card>
  )
}

function RouteDialog({
  channels,
  initial,
  rules,
  canManageFeed,
  hasSupport,
  hasCRM,
  hasPM,
  workspaceId,
  onClose,
  onSaved,
}: {
  channels: UseQueryResult<SlackChannel[]>
  initial: SlackRoute
  rules: SlackRoute[]
  canManageFeed: boolean
  hasSupport: boolean
  hasCRM?: boolean
  hasPM: boolean
  workspaceId: string
  onClose: () => void
  onSaved: () => void
}) {
  const [route, setRoute] = useState(initial)
  const client = useQueryClient()
  const [channelIds, setChannelIds] = useState<string[]>([])
  const multiple = !initial.channel_id && route.purpose !== 'inbox'
  const targets = multiple ? channelIds : route.channel_id ? [route.channel_id] : []
  const channelLabel = multiple ? 'Slack channels' : 'Slack channel'
  const { teams } = useAccessibleTeams(workspaceId)
  const { data: scopes } = useInboxScopes(workspaceId, hasSupport)
  const { data: epics } = useEpics(route.purpose === 'pm' ? workspaceId : '', {
    team_id: route.team_id ?? undefined,
    archived: false,
  })
  const selected = targets.length === 1 ? channels.data?.find(c => c.id === targets[0]) : undefined
  const channelOptions = (channels.data ?? [])
    .filter(c => !(c.is_ext_shared || c.is_pending_ext_shared) || route.purpose === 'support' || route.purpose === 'mixed')
    .map(c => {
      const existing = !initial.channel_id && rules.find(rule => rule.channel_id === c.id)
      return {
        value: c.id, disabled: !!existing,
        label: slackChannelLabel(c.name) + (c.is_ext_shared ? ' · Slack Connect' : '') + (existing ? ' · Already configured' : ''),
      }
    })
  const inboxIds = route.mailbox_ids ?? []
  const publicFeed = route.purpose === 'inbox' && selected && !selected.is_private && !selected.is_ext_shared && !selected.is_pending_ext_shared
  const publicTeamInboxes = !!publicFeed && inboxIds.some(id => id !== 'shared')
  const warningId = useId()
  const save = useMutation({
    mutationFn: async () => {
      const failures = []
      for (const id of targets) {
        try {
          await slackService.save(workspaceId, {
            ...route, channel_id: id, public_team_inboxes: publicTeamInboxes,
            ...(!initial.channel_id ? { create_only: true } : {}),
            ...(multiple && !selected?.is_ext_shared ? { crm_company_id: null } : {}),
          })
        } catch (error) {
          failures.push({ id, error })
        }
      }
      if (!failures.length) return
      if (failures.length < targets.length) {
        setChannelIds(failures.map(f => f.id))
        void client.invalidateQueries({ queryKey: ['slack', workspaceId] })
      }
      if (targets.length === 1) throw failures[0].error
      throw new Error(`Saved ${targets.length - failures.length} of ${targets.length} rules. Check the remaining channels and try again. ${errorText(failures[0].error)}`)
    },
    onSuccess: onSaved,
  })
  const remove = useMutation({
    mutationFn: () => slackService.remove(workspaceId, initial.channel_id),
    onSuccess: onSaved,
  })
  const confirm = useConfirm()
  const options = (items: { id: string; name: string }[] = []) =>
    items.map((item) => ({ value: item.id, label: item.name }))
  const inboxOptions = [{ value: 'shared', label: 'Main inbox' }, ...options(scopes?.mailboxes)].map(option => {
    const other = rules.find(rule => rule.channel_id !== initial.channel_id && rule.purpose === 'inbox' && rule.mailbox_ids?.includes(option.value))
    return other ? { ...option, disabled: true, label: option.label + ' · ' + slackChannelLabel(other.channel_name) } : option
  })
  const names = inboxIds.map(id => id === 'shared' ? 'Main inbox' : scopes?.mailboxes.find(box => box.id === id)?.name)
  const namedInboxes = names.filter((name): name is string => !!name)
  const showWarning = publicFeed && inboxIds.length > 0
  const inboxSummary = namedInboxes.length === inboxIds.length && inboxIds.length <= 2
    ? sharedInboxNames.format(namedInboxes)
    : inboxIds.length === 1 ? 'the selected inbox' : `the ${inboxIds.length} selected inboxes`
  const readOnly = initial.purpose === 'inbox' && !!initial.channel_id && !canManageFeed
  const pending = save.isPending || remove.isPending
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !pending) onClose()
      }}
    >
      <DialogContent aria-describedby={undefined} className="max-h-[90dvh] grid-cols-1 overflow-y-auto sm:max-w-xl">
        <DialogHeader>
          <DialogTitle creation={!readOnly && !initial.channel_id}>
            {readOnly ? 'View channel rule' : initial.channel_id ? 'Edit channel rule' : 'Add channel rule'}
          </DialogTitle>
        </DialogHeader>
        <fieldset className="grid min-w-0 grid-cols-1 gap-1" disabled={pending}>
          <QuietPropertyRow className={ruleFieldClass} label="Purpose" value={
            <QuietSelect label="Channel purpose" value={route.purpose === 'mixed' ? 'support' : route.purpose} disabled={readOnly || pending}
              options={(['support', 'inbox', 'pm'] as const).filter(purpose => readOnly ? purpose === initial.purpose : purpose === 'pm' ? hasPM : hasSupport && (purpose !== 'inbox' || canManageFeed))
                .map(value => ({ value, label: purposes[value], tooltip: purposeTooltips[value] }))}
              onChange={value => {
                setChannelIds([])
                save.reset()
                setRoute({ ...route, purpose: value as SlackPurpose, channel_id: initial.channel_id, crm_company_id: null })
              }} />
          } />
          {route.purpose === 'inbox' && <QuietPropertyRow className={ruleFieldClass} label="Inboxes" value={
            <QuietFilterDropdown label="Inboxes" multiple showSelectedNames selected={route.mailbox_ids ?? []} disabled={readOnly}
              options={inboxOptions} emptyLabel="Choose inboxes"
              onChange={mailbox_ids => setRoute({ ...route, mailbox_ids })} />
          } />}
          <QuietPropertyRow className={ruleFieldClass} label={channelLabel} value={
            <QuietFilterDropdown label={channelLabel} emptyLabel={multiple ? 'Choose channels' : 'Choose channel'} popoverClassName="w-80"
              disabled={!!initial.channel_id || pending}
              options={channelOptions}
              {...(multiple ? {
                multiple: true as const, selected: channelIds, showSelectedNames: true,
                onChange: (ids: string[]) => {
                  setChannelIds(ids)
                  setRoute({ ...route, crm_company_id: null })
                  save.reset()
                },
              } : {
                value: route.channel_id, onChange: (channel_id: string) => setRoute({ ...route, channel_id }),
              })}
              footer={<div className="flex items-center justify-between gap-2 px-2 py-1.5 text-xs text-muted-foreground">
                <span>Missing a private channel? Run <code className="whitespace-nowrap">/invite @Helpin</code> there.</span>
                <button type="button" className="shrink-0 font-medium text-foreground hover:underline disabled:opacity-50" disabled={channels.isFetching}
                  onClick={() => void channels.refetch()}>{channels.isFetching ? 'Refreshing…' : 'Refresh'}</button>
              </div>} />
          } />
          {channels.isError && <p role="alert" className="text-xs text-destructive">{errorText(channels.error)}</p>}
          {showWarning && (
            <div id={warningId} role="status" className="flex items-start gap-2 rounded-md border border-amber-200 bg-amber-50 px-3 py-2 text-xs leading-relaxed text-amber-950 dark:border-amber-900 dark:bg-amber-950/30 dark:text-amber-100">
              <Alert01Icon aria-hidden="true" className="mt-0.5 size-4 shrink-0" />
              <div className="min-w-0 break-words">
                <p><strong>{slackChannelLabel(selected.name)} is public.</strong> People across your Slack workspace can read customer messages, files, and internal notes from {inboxSummary}, even without access in Helpin.</p>
                {inboxIds.length > 2 && namedInboxes.length === inboxIds.length && <p className="mt-1">{sharedInboxNames.format(namedInboxes)}</p>}
              </div>
            </div>
          )}
          {(route.purpose === 'support' || route.purpose === 'mixed') && <QuietPropertyRow className={ruleFieldClass} label="Create a conversation" value={
            <QuietSelect label="Create a conversation" value={route.purpose}
              options={[{value:'support', label:'Every new customer thread'}, {value:'mixed', label:'Only on request'}]}
              onChange={value => setRoute({ ...route, purpose: value as SlackPurpose })} />
          } />}
          {route.purpose === 'pm' ? (
            <>
              <QuietPropertyRow className={ruleFieldClass}
                label="Default team"
                value={
                  <QuietSelect
                    label="Default team"
                    value={route.team_id ?? 'none'}
                    options={[
                      { value: 'none', label: 'Choose on creation' },
                      ...options(teams),
                    ]}
                    onChange={(id) =>
                      setRoute({
                        ...route,
                        team_id: id === 'none' ? null : id,
                        epic_id: null,
                      })
                    }
                  />
                }
              />
              <QuietPropertyRow className={ruleFieldClass}
                label="Default epic"
                value={
                  <QuietSelect
                    label="Default epic"
                    value={route.epic_id ?? 'none'}
                    options={[
                      { value: 'none', label: 'None' },
                      ...options(epics?.map((e) => e.epic)),
                    ]}
                    onChange={(id) => {
                      const epic = epics?.find(item => item.epic.id === id)?.epic
                      setRoute({ ...route, epic_id: id === 'none' ? null : id, team_id: epic?.team_id ?? route.team_id })
                    }}
                  />
                }
              />
              <p className="mt-1 text-xs leading-relaxed text-muted-foreground">Choose a team or epic to prefill for new tasks. You can change either in Slack before saving.</p>
            </>
          ) : route.purpose !== 'inbox' && (
            <QuietPropertyRow className={ruleFieldClass}
              label="Support inbox"
              value={
                <QuietSelect
                  label="Support inbox"
                  value={route.mailbox_id ?? 'default'}
                  options={[
                    { value: 'default', label: 'Main inbox' },
                    ...options(scopes?.mailboxes),
                  ]}
                  onChange={(id) =>
                    setRoute({
                      ...route,
                      mailbox_id: id === 'default' ? null : id,
                    })
                  }
                />
              }
            />
          )}
          {hasCRM && (route.purpose === 'support' || route.purpose === 'mixed') && selected?.is_ext_shared && (
            <QuietPropertyRow className={ruleFieldClass}
              label={<span title="Default CRM company for new conversations">CRM company</span>}
              value={
                <div className="flex min-w-0 items-center gap-2 pl-1.5 [&>[role=combobox]]:min-w-0 [&>[role=combobox]]:flex-1">
                  <CRMRecordPicker
                    workspaceId={workspaceId}
                    targetType="crm_company"
                    value={route.crm_company_id ?? ''}
                    onChange={(id) => setRoute({ ...route, crm_company_id: id })}
                  />
                  {route.crm_company_id && (
                    <QuietTextAction onClick={() => setRoute({ ...route, crm_company_id: null })} aria-label="Clear default company">
                      Clear
                    </QuietTextAction>
                  )}
                </div>
              }
            />
          )}
        </fieldset>
        {(save.error || remove.error) && (
          <p role="alert" className="text-sm text-destructive">
            {errorText(save.error || remove.error)}
          </p>
        )}
        <DialogFooter>
          {initial.channel_id && !readOnly && (
            <Button
              variant="ghost"
              disabled={pending}
              onClick={async () => {
                if (
                  await confirm({
                    title: 'Remove this rule?',
                    description: initial.purpose === 'inbox' ? 'Helpin will stop sharing conversations and updates in this channel.'
                      : initial.purpose === 'pm' ? 'New tasks will no longer use these defaults. Linked threads will keep their sync settings.'
                        : 'New requests will use the workspace defaults.',
                    confirmText: 'Remove',
                    variant: 'destructive',
                  })
                )
                  remove.mutate()
              }}
            >
              Remove rule
            </Button>
          )}
          <Button variant="ghost" onClick={onClose} disabled={pending}>
            {readOnly ? 'Close' : 'Cancel'}
          </Button>
          {!readOnly && <Button
            aria-describedby={showWarning ? warningId : undefined}
            disabled={!targets.length || pending || (route.purpose === 'inbox' && (!selected || !inboxIds.length))
              || (route.purpose === 'pm' && !route.team_id && !route.epic_id)}
            onClick={() => save.mutate()}
          >
            {pending ? 'Saving…' : targets.length > 1 ? `Save ${targets.length} rules` : 'Save rule'}
          </Button>}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
