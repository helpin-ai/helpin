import { useState } from 'react'
import { FormDropdown, FormField } from '@/components/design-system/overlay-layout'
import { QuietUnderlineInput } from '@/components/design-system/quiet'
import { QuietSegmentedToggle } from '@/components/design-system/quiet-segmented-toggle'
import { TeamColorMark, TeamLabel } from '@/components/workspace/TeamLabel'
import { AlertCircleIcon, Globe02Icon, LockKeyIcon, UserGroupIcon } from '@/lib/icons'
import { DocsFormDialog } from './DocsFormDialog'
import { useCreateDocsSpace, useDocsHelpcenterLocales, useUpdateDocsSpace } from '@/hooks/queries'
import { useWorkspaceTeams } from '@/hooks/useWorkspaceTeams'
import type { CreateDocsSpaceRequest, DocsSpace, HelpcenterAudience, SpaceType } from '@/lib/docsTypes'
import { showAutoTranslateToast } from '@/lib/autoTranslateEntity'
import { toast } from 'sonner'

type TeamAccessMode = 'all_teams' | 'specific_teams'

interface SpaceDialogProps {
  wsId: string
  open: boolean
  onOpenChange: (open: boolean) => void
  /** When provided, dialog operates in edit mode */
  space?: DocsSpace | null
  /** Default type for create mode */
  defaultType?: 'internal' | 'external_capable'
}

export function SpaceDialog(props: SpaceDialogProps) {
  return props.open ? <SpaceForm key={props.space?.id ?? props.defaultType ?? 'new'} {...props} /> : null
}

function SpaceForm({ wsId, open, onOpenChange, space, defaultType }: SpaceDialogProps) {
  const isEdit = !!space

  const [name, setName] = useState(space?.name ?? '')
  const [teamAccessMode, setTeamAccessMode] = useState<TeamAccessMode>(
    space?.visibility === 'team_only' ? 'specific_teams' : 'all_teams',
  )
  const [type, setType] = useState<SpaceType>(space?.type ?? defaultType ?? 'internal')
  const [audience, setAudience] = useState<HelpcenterAudience>(space?.helpcenter_audience ?? 'public')
  const [selectedTeamIds, setSelectedTeamIds] = useState<string[]>(space?.team_ids ?? [])

  const { teams, loading: loadingTeams } = useWorkspaceTeams(wsId)
  const createSpace = useCreateDocsSpace(wsId)
  const updateSpace = useUpdateDocsSpace(wsId)
  const { data: localesConfig } = useDocsHelpcenterLocales(wsId)
  const nonDefaultLocales = (localesConfig?.enabled_locales ?? []).filter(
    (l) => l !== (localesConfig?.default_locale ?? 'en'),
  )

  const allTeams = teamAccessMode === 'all_teams'
  const needsTeam = !allTeams && !selectedTeamIds.length
  const selectedTeams = teams.filter((team) => selectedTeamIds.includes(team.id))
  const visibleTeams = selectedTeams.slice(0, 2)
  const remainingTeams = selectedTeamIds.length - visibleTeams.length
  const selectTeam = (id: string) => {
    if (id === 'all') {
      setTeamAccessMode('all_teams')
    } else if (allTeams) {
      setTeamAccessMode('specific_teams')
      setSelectedTeamIds([id])
    } else {
      setSelectedTeamIds((prev) => prev.includes(id) ? prev.filter((value) => value !== id) : [...prev, id])
    }
  }

  const handleSubmit = async () => {
    const values: CreateDocsSpaceRequest = {
      name: name.trim(),
      type,
      helpcenter_audience: audience,
      visibility: allTeams ? 'workspace_wide' : 'team_only',
      team_ids: allTeams ? [] : selectedTeamIds,
    }
    try {
      if (isEdit) {
        await updateSpace.mutateAsync({ ...values, id: space.id, set_team_ids: true })
        toast.success('Space updated')
      } else {
        const created = await createSpace.mutateAsync(values)
        if (type === 'external_capable' && nonDefaultLocales.length > 0 && created?.id) {
          showAutoTranslateToast('Space created', wsId, 'space', created.id, nonDefaultLocales)
        } else {
          toast.success('Space created')
        }
      }
      onOpenChange(false)
    } catch (err) {
      toast.error(err instanceof Error ? err.message : `Failed to ${isEdit ? 'update' : 'create'} space`)
    }
  }

  const isPending = isEdit ? updateSpace.isPending : createSpace.isPending

  const external = type === 'external_capable'
  const restricted = audience === 'customers'
  const readerOptions = [
    { value: 'public', label: 'Everyone', leading: <Globe02Icon className="size-4" /> },
    { value: 'customers', label: 'Signed-in customers', leading: <LockKeyIcon className="size-4" /> },
  ]
  const reader = restricted ? readerOptions[1] : readerOptions[0]
  let warning: string | undefined
  if (space?.type === 'external_capable') {
    if (!external) {
      warning = 'Saving will unpublish every published article in this space.'
    } else if (audience !== (space.helpcenter_audience ?? 'public')) {
      warning = restricted
        ? 'Published articles will leave the public help center and move to the customer portal when you save.'
        : 'Saving will make published articles in this space public.'
    }
  }

  return (
    <DocsFormDialog
      open={open}
      onOpenChange={onOpenChange}
      creation={!isEdit}
      title={isEdit ? 'Edit space' : 'Create space'}
      action={isEdit ? 'Save changes' : 'Create space'}
      pending={isPending}
      pendingLabel={isEdit ? 'Saving…' : 'Creating…'}
      disabled={!name.trim()}
      error={needsTeam ? 'Choose a team or select All teams.' : undefined}
      onSubmit={handleSubmit}
    >
      <FormField id="space-name" label="Name">
        <QuietUnderlineInput
          id="space-name"
          value={name}
          onChange={(event) => setName(event.target.value)}
          placeholder="e.g. Engineering"
          autoFocus
        />
      </FormField>

      <div>
        <div className="flex min-h-8 flex-wrap items-center justify-between gap-2">
          <span data-slot="label">Space type</span>
          <QuietSegmentedToggle<SpaceType>
            ariaLabel="Space type"
            options={[{ value: 'internal', label: 'Internal' }, { value: 'external_capable', label: 'Help center' }]}
            value={type}
            onChange={setType}
            className="h-[30px] max-[350px]:w-full [&>button]:h-[26px] [&>button]:justify-center [&>button]:px-3 max-[470px]:[&>button]:px-2.5 max-[350px]:[&>button]:flex-1"
          />
        </div>
        {!external && !warning && (
          <p className="mt-1.5 text-xs leading-[18px] text-pretty text-quiet-text-secondary">
            Only workspace members with access can read these documents.
          </p>
        )}
      </div>

      {external && (
        <div className="-mt-1">
          <FormDropdown
            id="space-readers"
            label="Readers"
            options={readerOptions}
            selected={[audience]}
            onSelect={(value) => {
              if (value === 'public' || value === 'customers') setAudience(value)
            }}
            placeholder="Choose readers"
            describedBy="space-readers-hint"
          >
            <span className="shrink-0 text-quiet-text-secondary">{reader.leading}</span>
            {reader.label}
          </FormDropdown>
          {!warning && (
            <p id="space-readers-hint" className="mt-1.5 text-xs leading-[18px] text-pretty text-quiet-text-secondary">
              {restricted
                ? 'Readers must sign in to the customer portal.'
                : 'Published articles appear in the public help center, chat widget and AI answers.'}
            </p>
          )}
        </div>
      )}
      {warning && (
        <div id="space-readers-hint" role="status" className="flex items-start gap-2 text-[12.5px] leading-[19px] text-pretty">
          <AlertCircleIcon className="mt-0.5 size-4 shrink-0 text-amber-700 dark:text-amber-400" />
          {warning}
        </div>
      )}

      <FormDropdown
        id="space-teams"
        label="Team access"
        multiple
        searchMode="always"
        searchPlaceholder="Search teams…"
        placeholder="Choose teams"
        disabled={loadingTeams}
        selected={allTeams ? ['all'] : selectedTeamIds}
        onSelect={selectTeam}
        invalid={needsTeam}
        describedBy={needsTeam ? 'docs-form-error' : undefined}
        valueTitle={allTeams ? undefined : selectedTeams.map((team) => team.name).join(', ')}
        options={[
          { value: 'all', label: 'All teams', leading: <UserGroupIcon className="size-4" />, className: 'mb-1' },
          ...teams.map((team) => ({ value: team.id, label: team.name, leading: <TeamColorMark team={team} /> })),
        ]}
        footer={!teams.length && <span className="px-3 py-2 text-xs text-quiet-text-secondary">No teams available.</span>}
      >
        {allTeams ? (
          <><UserGroupIcon className="size-4 shrink-0 text-quiet-text-secondary" />All teams</>
        ) : loadingTeams ? 'Loading teams…' : needsTeam ? null : (
          <>
            {visibleTeams.map((team) => <TeamLabel key={team.id} team={team} />)}
            {visibleTeams.length === 0 ? 'Selected teams unavailable' : remainingTeams > 0 && (
              <span className="shrink-0 text-quiet-text-secondary">+{remainingTeams}</span>
            )}
          </>
        )}
      </FormDropdown>
    </DocsFormDialog>
  )
}
