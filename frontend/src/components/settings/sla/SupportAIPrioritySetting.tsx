import { SettingsSwitch } from '../SettingsFields'
import { settingsPanel } from '../settingsStyles'
import { useChatSettings, useUpdateChatSettings } from '@/hooks/queries/useSupport'

/** Workspace switch for Helpin AI raising conversation priority; on unless turned off. */
export function SupportAIPrioritySetting({ workspaceId, editable }: { workspaceId: string; editable: boolean }) {
  const { data: installation, isLoading } = useChatSettings(workspaceId)
  const update = useUpdateChatSettings(workspaceId)
  const enabled = installation?.settings?.ai_priority_enabled ?? true

  return (
    <div className={settingsPanel}>
      <SettingsSwitch className="px-4" label="Let Helpin AI raise priority"
        description="Raises priority when a customer describes an outage, lost data, a security problem or a broken core feature. It never lowers priority or changes one a teammate set."
        id="ai-priority-enabled"
        checked={enabled}
        disabled={!editable || isLoading || update.isPending}
        onCheckedChange={(checked) => update.mutate({ ai_priority_enabled: checked })}
      />
    </div>
  )
}
