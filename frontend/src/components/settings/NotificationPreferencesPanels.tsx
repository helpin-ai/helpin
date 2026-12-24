import type { ModuleNotificationRow } from '@/lib/slackNotificationRows';
import type { SlackNotificationControls } from './SlackNotificationSettings';
import { useEffect, useRef } from 'react';
import { DesktopNotificationControl } from './DesktopNotificationControl';
import { desktopCategoryEnabled } from '@/lib/desktopNotifications';
import { SettingsSection } from './SettingsSection';
import { Card, CardContent } from '@/components/ui/card';
import { InformationCircleIcon, Notification02Icon, type IconComponent } from '@/lib/icons';
import { SettingsRow, SettingsSubheading, SettingsSwitch } from './SettingsFields';
import { toast } from 'sonner';

import {
  useNotificationPreferences,
  useUpdateNotificationPreferences,
  useUserNotificationSettings,
  useUpdateUserNotificationSettings,
} from '@/hooks/queries';
import {
  isChannelEnabled,
  type UpdateUserNotificationSettingsRequest,
} from '@/lib/notificationTypes';
import { cn } from '@/lib/utils';
import { QuickTooltip } from '@/components/ui/quick-tooltip';
import { QuietSelect, QuietUnderlineInput } from '@/components/design-system/quiet';
import { Button } from '@/components/ui/button';
import { Skeleton } from '@/components/ui/skeleton';
import { Switch } from '@/components/ui/switch';

type CardClassNameProps = {
  cardClassName?: string;
};

const WEEKDAY_OPTIONS = [
  { value: '0', label: 'Sunday' },
  { value: '1', label: 'Monday' },
  { value: '2', label: 'Tuesday' },
  { value: '3', label: 'Wednesday' },
  { value: '4', label: 'Thursday' },
  { value: '5', label: 'Friday' },
  { value: '6', label: 'Saturday' },
];

function PreferenceHelp({ title, children }: { title: string; children: string }) {
  return (
    <QuickTooltip label={children}>
      <button type="button" aria-label={`About ${title.toLowerCase()}`} className="inline-flex size-5 shrink-0 items-center justify-center rounded-sm text-quiet-text-tertiary hover:text-quiet-text-primary focus-visible:outline-2 focus-visible:outline-ring">
        <InformationCircleIcon className="size-3.5" />
      </button>
    </QuickTooltip>
  );
}

const FREQUENCIES = [
  { value: 'immediate', label: 'Immediately' },
  { value: 'daily', label: 'Daily digest' },
  { value: 'weekly', label: 'Weekly digest' },
  { value: 'never', label: 'Direct alerts only' },
];

function isActiveDnd(doNotDisturb?: boolean, dndUntil?: string | null) {
  if (dndUntil) {
    const date = new Date(dndUntil);
    if (!Number.isNaN(date.getTime())) {
      return date.getTime() > Date.now();
    }
  }
  return Boolean(doNotDisturb);
}

export function AccountNotificationPreferences({ cardClassName }: CardClassNameProps) {
  const { data: settings, isLoading, isError, refetch } = useUserNotificationSettings();
  const updateSettings = useUpdateUserNotificationSettings();

  const handleSettingsUpdate = (payload: UpdateUserNotificationSettingsRequest) => {
    updateSettings.mutate(payload, {
      onError: () => toast.error('Failed to update notification setting'),
    });
  };

  const handleToggle = (field: 'email_enabled', value: boolean) => {
    handleSettingsUpdate({ [field]: value });
  };

  const handleSelect = (field: 'email_digest_frequency' | 'badge_mode', value: string) => {
    handleSettingsUpdate({ [field]: value });
  };

  const handleDndToggle = (enabled: boolean) => {
    if (!enabled) {
      handleSettingsUpdate({ do_not_disturb: false, dnd_until: null });
      return;
    }

    handleSettingsUpdate({
      do_not_disturb: true,
      dnd_until: null,
    });
  };

  const handleDigestDayChange = (value: string) => {
    handleSettingsUpdate({ email_digest_day: Number(value) });
  };

  const handleDigestTimeChange = (value: string) => {
    handleSettingsUpdate({ email_digest_time: value });
  };

  const digestFrequency = settings?.email_digest_frequency ?? 'daily';
  const emailEnabled = settings?.email_enabled ?? true;
  const dndActive = isActiveDnd(settings?.do_not_disturb, settings?.dnd_until);
  const usesDigestSchedule = digestFrequency === 'daily' || digestFrequency === 'weekly';

  if (isLoading) {
    return <Skeleton className="h-[420px] w-full" />;
  }
  if (isError) {
    return <div role="alert" className="text-sm text-quiet-text-secondary">Couldn’t load notification settings. <Button variant="ghost" onClick={() => refetch()}>Try again</Button></div>;
  }

  const day = settings?.email_digest_day ?? 1;
  const time = settings?.email_digest_time ?? '09:00';
  const timezone = settings?.timezone || 'UTC';
  const summary = dndActive ? 'All notifications paused' : !emailEnabled ? 'Email notifications off' : [
    FREQUENCIES.find(({ value }) => value === digestFrequency)?.label,
    digestFrequency === 'weekly' && WEEKDAY_OPTIONS[day]?.label,
    usesDigestSchedule && time,
    usesDigestSchedule && timezone,
  ].filter(Boolean).join(' · ');

  return (
    <SettingsSection title="Notification preferences" icon={Notification02Icon} className={cardClassName}
      description="Applies to all your workspaces" summary={summary} defaultOpen>
      <SettingsSwitch label="Pause all notifications" description={dndActive ? 'Resume to receive updates again.' : undefined}
        checked={dndActive} disabled={updateSettings.isPending} onCheckedChange={handleDndToggle} />
      <SettingsSubheading>In Helpin</SettingsSubheading>
      <SettingsRow label="Unread count" htmlFor="unread-badge" description="What the notification bell counts.">
        <QuietSelect id="unread-badge" label="Unread count" variant="underline"
          value={settings?.badge_mode ?? 'all'} disabled={updateSettings.isPending} onChange={(value) => handleSelect('badge_mode', value)}
          options={[
            { value: 'all', label: 'All notifications' },
            { value: 'mentions_only', label: 'Mentions only' },
            { value: 'none', label: 'No badge' },
          ]} />
      </SettingsRow>
      <DesktopNotificationControl />
      <SettingsSwitch label="Email notifications" className="mt-2 border-t border-quiet-divider-strong [&_label]:font-semibold"
        checked={emailEnabled} disabled={updateSettings.isPending} onCheckedChange={(value) => handleToggle('email_enabled', value)} />
      {emailEnabled && <>
        <SettingsRow label="Frequency" htmlFor="email-delivery"
          hint="We recommend the daily digest for routine updates. Individual emails are limited to five per hour and one per item every 15 minutes. Extra alerts join a daily digest, or weekly if selected.">
          <QuietSelect id="email-delivery" label="Frequency" variant="underline" value={digestFrequency}
            disabled={updateSettings.isPending} options={FREQUENCIES} onChange={(value) => handleSelect('email_digest_frequency', value)} />
        </SettingsRow>
        {digestFrequency === 'weekly' && (
          <SettingsRow label="Delivery day" htmlFor="digest-day">
            <QuietSelect id="digest-day" label="Delivery day" variant="underline" value={String(day)}
              disabled={updateSettings.isPending} options={WEEKDAY_OPTIONS} onChange={handleDigestDayChange} />
          </SettingsRow>
        )}
        {usesDigestSchedule && (
          <SettingsRow label="Delivery time" htmlFor="digest-time" description={`Your timezone · ${timezone}`}>
            <QuietUnderlineInput id="digest-time" type="time" aria-describedby="digest-time-description"
              className="w-auto min-w-24 dark:[color-scheme:dark]" value={time} disabled={updateSettings.isPending}
              onChange={(event) => handleDigestTimeChange(event.target.value)} />
          </SettingsRow>
        )}
        <p className="pt-2 text-xs leading-relaxed text-quiet-text-secondary">Direct mentions, agent requests and unread customer replies can arrive sooner.</p>
      </>}
    </SettingsSection>
  );
}

export function WorkspaceMuteNotificationsCard({
  workspaceId,
  workspaceName,
  cardClassName,
}: CardClassNameProps & { workspaceId: string; workspaceName: string }) {
  const { data: prefs, isLoading } = useNotificationPreferences(workspaceId);
  const { data: accountSettings } = useUserNotificationSettings();
  const updatePrefs = useUpdateNotificationPreferences(workspaceId);

  const handleMuteToggle = (value: boolean) => {
    updatePrefs.mutate({ mute_workspace: value }, {
      onError: () => toast.error('Failed to update notification preference'),
    });
  };

  if (!workspaceId) {
    return null;
  }

  if (isLoading) {
    return <Skeleton className="h-32 w-full" />;
  }

  const paused = isActiveDnd(accountSettings?.do_not_disturb, accountSettings?.dnd_until);
  const notice = paused
    ? 'All notifications are paused. Your choices below will apply when you resume.'
    : prefs?.mute_workspace
      ? 'This workspace is muted. Your choices below will apply when you unmute.'
      : accountSettings?.email_enabled === false
        ? 'Email notifications are off. Your email choices below are saved for when you turn them on.'
        : null;

  return (
    <Card className={cn("gap-0 rounded-lg border-border/70 py-0", cardClassName)}><CardContent className="px-4 py-1">
      <SettingsSwitch label={`Mute ${workspaceName}`} description="Only your notifications, including support alerts, will be muted."
        checked={prefs?.mute_workspace ?? false} disabled={updatePrefs.isPending} onCheckedChange={handleMuteToggle} />
      {notice ? <p role="status" className="pb-3 pt-1 text-xs text-quiet-accent">{notice}</p> : null}
    </CardContent></Card>
  );
}

const channelGrid = 'grid grid-cols-4 items-center gap-x-1 gap-y-2 @min-[28rem]:grid-cols-[minmax(10.5rem,1.65fr)_repeat(4,minmax(3.75rem,1fr))] @min-[28rem]:gap-x-2';
const channels = [
  { key: 'in_app', label: 'In-app' },
  { key: 'desktop', label: 'Desktop' },
  { key: 'email', label: 'Email' },
  { key: 'slack', label: 'Slack' },
] as const;

export function NotificationCategoriesCard({
  workspaceId,
  cardClassName,
  title,
  icon,
  categories,
  controls,
  target,
}: CardClassNameProps & {
  workspaceId: string;
  title: string;
  icon?: IconComponent;
  categories: ModuleNotificationRow[];
  controls: SlackNotificationControls;
  target?: string;
}) {
  const { data: prefs, isLoading } = useNotificationPreferences(workspaceId);
  const updatePrefs = useUpdateNotificationPreferences(workspaceId);

  const targetRef = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (target && !isLoading && targetRef.current) {
      targetRef.current.scrollIntoView?.({ block: 'center' });
      targetRef.current.focus({ preventScroll: true });
    }
  }, [target, isLoading]);

  const handleToggle = (categoryKey: string, channel: 'in_app' | 'email' | 'desktop', value: boolean) => {
    updatePrefs.mutate({ channel_changes: { [categoryKey]: { [channel]: value } } }, {
      onError: () => toast.error('Failed to update notification preference'),
    });
  };

  if (!workspaceId) {
    return null;
  }

  if (isLoading) {
    return <Skeleton aria-label={title} className="h-16 w-full" />;
  }

  const rows = categories.map(category => ({
    category,
    enabled: {
      in_app: isChannelEnabled(prefs, category.key, 'in_app'),
      desktop: prefs ? desktopCategoryEnabled(prefs, category.key) : false,
      email: isChannelEnabled(prefs, category.key, 'email'),
      slack: Boolean(controls.settings.data?.linked && controls.settings.data.categories?.[category.slackRow]),
    },
  }));
  const counts = channels.map(({ key, label }) => {
    const count = rows.filter(row => row.enabled[key]).length;
    return count ? `${label} ${count}` : null;
  }).filter(Boolean).join(' · ');

  return (
    <SettingsSection title={title} icon={icon} className={cardClassName} summary={prefs ? counts || 'All channels off' : undefined}
      defaultOpen={categories.some(row => row.slackRow === target)}>
      <div className={cn(channelGrid, 'hidden border-b border-quiet-divider-strong py-2 text-xs text-quiet-text-secondary @min-[28rem]:grid')}>
        <span>Activity</span>
        {channels.map(({ key, label }) => <span key={key} className="text-center">{label}</span>)}
      </div>
      <div className="divide-y divide-quiet-divider-strong">
        {rows.map(({ category, enabled }) => (
          <div key={category.key} ref={target === category.slackRow ? targetRef : undefined} tabIndex={target === category.slackRow ? -1 : undefined}
            className={cn(channelGrid, 'rounded-sm py-4 focus-visible:outline-ring focus-visible:outline-2 @min-[28rem]:py-3')}>
            <div className="col-span-4 flex min-w-0 items-center gap-1 @min-[28rem]:col-span-1">
              <span className="text-sm">{category.label}</span>
              <PreferenceHelp title={category.label}>
                {category.description + (category.key === 'support_replies' ? '. If you turn on email, Helpin alerts you only if the reply is still unread and unanswered after 3 minutes.' : '.')}
              </PreferenceHelp>
            </div>
            {channels.map(({ key, label }) => (
              <div key={key} className="flex flex-col items-center gap-1.5">
                <span aria-hidden className="text-xs text-quiet-text-secondary @min-[28rem]:hidden">{label}</span>
                <Switch className="after:-inset-x-1" checked={enabled[key]}
                  aria-label={key === 'slack' ? `${title}, ${category.label}: Slack` : `${category.label}: ${label.toLowerCase()}`}
                  disabled={key === 'slack'
                    ? !controls.settings.data?.linked || controls.save.isPending || controls.settings.isError
                    : !prefs || updatePrefs.isPending || (key === 'desktop' && !enabled.in_app)}
                  onCheckedChange={value => key === 'slack'
                    ? controls.save.mutate({ row: category.slackRow, enabled: value })
                    : handleToggle(category.key, key, value)} />
              </div>
            ))}
          </div>
        ))}
      </div>
    </SettingsSection>
  );
}
