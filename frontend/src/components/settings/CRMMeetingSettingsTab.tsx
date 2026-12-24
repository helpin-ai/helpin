import { SettingsSaveBar } from './SettingsSaveBar';
import { useMemo, useState } from 'react';
import { toast } from 'sonner';
import { Button } from '@/components/ui/button';
import { SettingsGroup } from './SettingsSection';
import { SettingsRow, SettingsSwitch } from './SettingsFields';
import { QuietUnderlineInput } from '@/components/design-system/quiet';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Skeleton } from '@/components/ui/skeleton';
import { useCRMMeetingSettings, useUpdateCRMMeetingSettings } from '@/hooks/queries/useCRMMeetings';
import type { CRMMeetingSettingsResponse } from '@/lib/crmMeetingTypes';

export function CRMMeetingSettingsTab({ workspaceId, canManage }: { workspaceId: string; canManage: boolean }) {
  const { data, error, isFetching, isLoading, refetch } = useCRMMeetingSettings(workspaceId);

  if (isLoading) return <Skeleton className="h-80 w-full" />;
  if (error || !data) {
    return (
      <SettingsGroup title="Unable to load meeting notes settings"
        description="Helpin could not load these settings. Check the API connection and try again." bodyClassName="py-4">
        <Button variant="outline" onClick={() => void refetch()} disabled={isFetching}>
          {isFetching ? 'Retrying…' : 'Retry'}
        </Button>
      </SettingsGroup>
    );
  }

  const formKey = `${data.settings.updated_at ?? 'defaults'}:${data.settings.enabled}:${Boolean(data.settings.bot_name_locked)}`;
  return <CRMMeetingSettingsForm key={formKey} workspaceId={workspaceId} canManage={canManage} data={data} />;
}

function CRMMeetingSettingsForm({
  workspaceId,
  canManage,
  data,
}: {
  workspaceId: string;
  canManage: boolean;
  data: CRMMeetingSettingsResponse;
}) {
  const updateSettings = useUpdateCRMMeetingSettings(workspaceId);
  const [enabled, setEnabled] = useState(data.settings.enabled);
  const [botName, setBotName] = useState(data.settings.bot_name);
  const [autoJoinMode, setAutoJoinMode] = useState(data.settings.auto_join_mode);
  const [recordAudio, setRecordAudio] = useState(data.settings.record_audio_by_default);
  const nameChanged = !data.settings.bot_name_locked && botName.trim() !== data.settings.bot_name;
  const isDirty = useMemo(() => (
    enabled !== data.settings.enabled
    || nameChanged
    || autoJoinMode !== data.settings.auto_join_mode
    || recordAudio !== data.settings.record_audio_by_default
  ), [autoJoinMode, data.settings, enabled, nameChanged, recordAudio]);

  const save = async () => {
    try {
      await updateSettings.mutateAsync({
        enabled,
        ...(nameChanged && { bot_name: botName.trim() }),
        auto_join_mode: autoJoinMode,
        record_audio_by_default: recordAudio,
      });
      toast.success('Meeting notes settings saved');
    } catch (error) {
      toast.error(error instanceof Error ? error.message : 'Unable to save meeting notes settings');
    }
  };

  return (
    <div className="space-y-4">
      {canManage && (
        <SettingsSaveBar>
          <Button onClick={save} disabled={updateSettings.isPending || !botName.trim() || !isDirty}>
            {updateSettings.isPending ? 'Saving…' : isDirty ? 'Save changes' : 'Saved'}
          </Button>
        </SettingsSaveBar>
      )}
      {!canManage && (
        <div className="rounded-lg border bg-muted/20 p-3 text-sm text-muted-foreground">
          You can view these settings. A CRM admin is required to make changes.
        </div>
      )}

      <SettingsGroup title="Notetaker and recording"
        bodyClassName="divide-y divide-quiet-divider-light">
        <SettingsSwitch id="meeting-notes-enabled" label="Enable meeting notes"
          checked={enabled} onCheckedChange={setEnabled} disabled={!canManage} />
        <SettingsRow htmlFor="meeting-bot-name" label="Notetaker name"
          description={data.settings.bot_name_locked ? 'Your workspace plan uses the default notetaker name.' : undefined}>
          <QuietUnderlineInput
            id="meeting-bot-name"
            value={botName}
            onChange={(event) => setBotName(event.target.value)}
            disabled={!canManage || !enabled || data.settings.bot_name_locked}
            aria-describedby={data.settings.bot_name_locked ? 'meeting-bot-name-description' : undefined}
            maxLength={100}
            placeholder="Helpin.ai Notetaker"
          />
        </SettingsRow>
        <SettingsRow htmlFor="meeting-auto-join" label="Automatically join"
          description="Recurring-series and individual choices override this default.">
          <Select
            value={autoJoinMode}
            onValueChange={(value) => setAutoJoinMode(value as typeof autoJoinMode)}
            disabled={!canManage || !enabled}
          >
            <SelectTrigger id="meeting-auto-join" variant="underline">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="manual">Only meetings I choose</SelectItem>
              <SelectItem value="external">Meetings with external attendees</SelectItem>
              <SelectItem value="all">All eligible meetings</SelectItem>
            </SelectContent>
          </Select>
        </SettingsRow>
        <SettingsSwitch id="save-meeting-recording" label="Save meeting recordings"
          description="Keep video and audio for playback after the meeting."
          checked={recordAudio} onCheckedChange={setRecordAudio} disabled={!canManage || !enabled} />
      </SettingsGroup>
    </div>
  );
}
