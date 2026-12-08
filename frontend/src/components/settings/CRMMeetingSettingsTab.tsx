import { SettingsSaveBar } from './SettingsSaveBar';
import { useMemo, useState } from 'react';
import { toast } from 'sonner';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Separator } from '@/components/ui/separator';
import { Skeleton } from '@/components/ui/skeleton';
import { Switch } from '@/components/ui/switch';
import { useCRMMeetingSettings, useUpdateCRMMeetingSettings } from '@/hooks/queries/useCRMMeetings';
import type { CRMMeetingSettingsResponse } from '@/lib/crmMeetingTypes';
import { LINEAR_CARD_CLASS } from './settingsConstants';

export function CRMMeetingSettingsTab({ workspaceId, canManage }: { workspaceId: string; canManage: boolean }) {
  const { data, error, isFetching, isLoading, refetch } = useCRMMeetingSettings(workspaceId);

  if (isLoading) return <Skeleton className="h-80 w-full" />;
  if (error || !data) {
    return (
      <Card className={LINEAR_CARD_CLASS}>
        <CardHeader>
          <CardTitle className="text-base">Unable to load meeting notes settings</CardTitle>
          <CardDescription>Helpin could not load these settings. Check the API connection and try again.</CardDescription>
        </CardHeader>
        <CardContent>
          <Button variant="outline" onClick={() => void refetch()} disabled={isFetching}>
            {isFetching ? 'Retrying…' : 'Retry'}
          </Button>
        </CardContent>
      </Card>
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

      <Card className={LINEAR_CARD_CLASS}>
        <CardHeader>
          <CardTitle className="text-base">Meeting notes</CardTitle>
          <CardDescription>Configure how Helpin joins and records meetings.</CardDescription>
        </CardHeader>
        <CardContent className="space-y-5">
          <div className="flex items-center justify-between gap-6">
            <Label htmlFor="meeting-notes-enabled" className="text-sm font-medium">Enable meeting notes</Label>
            <Switch id="meeting-notes-enabled" checked={enabled} onCheckedChange={setEnabled} disabled={!canManage} />
          </div>

          <Separator />

          <div className="grid gap-3 sm:grid-cols-[minmax(0,1fr)_280px] sm:items-center">
            <div>
              <Label htmlFor="meeting-bot-name" className="text-sm font-medium">Notetaker name</Label>
              {data.settings.bot_name_locked && (
                <p id="meeting-bot-name-policy" className="mt-1 text-xs text-muted-foreground">
                  Your workspace plan uses the default notetaker name.
                </p>
              )}
            </div>
            <Input
              id="meeting-bot-name"
              value={botName}
              onChange={(event) => setBotName(event.target.value)}
              disabled={!canManage || !enabled || data.settings.bot_name_locked}
              aria-describedby={data.settings.bot_name_locked ? 'meeting-bot-name-policy' : undefined}
              maxLength={100}
              placeholder="Helpin.ai Notetaker"
            />
          </div>

          <Separator />

          <div className="grid gap-3 sm:grid-cols-[minmax(0,1fr)_280px] sm:items-center">
            <div>
              <Label htmlFor="meeting-auto-join" className="text-sm font-medium">Automatically join</Label>
              <p className="mt-1 text-xs text-muted-foreground">Recurring-series and individual choices override this default.</p>
            </div>
            <Select
              value={autoJoinMode}
              onValueChange={(value) => setAutoJoinMode(value as typeof autoJoinMode)}
              disabled={!canManage || !enabled}
            >
              <SelectTrigger id="meeting-auto-join">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="manual">Only meetings I choose</SelectItem>
                <SelectItem value="external">Meetings with external attendees</SelectItem>
                <SelectItem value="all">All eligible meetings</SelectItem>
              </SelectContent>
            </Select>
          </div>

          <Separator />

          <div className="flex items-center justify-between gap-6">
            <div>
              <Label htmlFor="save-meeting-recording" className="text-sm font-medium">Save meeting recordings</Label>
              <p className="mt-1 text-xs text-muted-foreground">Keep video and audio for playback after the meeting.</p>
            </div>
            <Switch id="save-meeting-recording" checked={recordAudio} onCheckedChange={setRecordAudio} disabled={!canManage || !enabled} />
          </div>
        </CardContent>
      </Card>


    </div>
  );
}
