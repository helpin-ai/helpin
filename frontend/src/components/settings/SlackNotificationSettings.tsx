import { Link } from '@tanstack/react-router'
import { Button } from '@/components/ui/button'
import type { useSlackNotificationSettings } from '@/hooks/queries/useSlackNotificationSettings'
import { QuietTextAction } from '@/components/design-system/quiet'
import { Card, CardContent } from '@/components/ui/card'

export type SlackNotificationControls = ReturnType<typeof useSlackNotificationSettings>

export function SlackConnectionNotice({ controls, slug, canManage }: {
  controls: SlackNotificationControls
  slug: string
  canManage: boolean
}) {
  const { settings } = controls
  const pref = settings.data
  if (settings.isError) return <p role="alert" className="text-sm">Couldn’t load Slack settings. <Button variant="ghost" onClick={() => settings.refetch()}>Try again</Button></p>
  if (pref?.team_id && pref.can_authorize_task_replies) {
    const personal = Boolean(pref.task_replies_as_user)
    return (
      <Card className="gap-0 rounded-lg border-border/70 py-0">
        <CardContent className="flex flex-wrap items-center justify-between gap-3 px-4 py-3.5">
          <div className="min-w-0 flex-1 basis-60">
            <h2 className="text-sm font-semibold text-quiet-text-primary">Slack task replies</h2>
            <p className="mt-1 text-xs text-quiet-text-secondary">
              {personal
                ? 'Your replies in two-way synced discussions appear under your Slack name with a “via Helpin” link.'
                : 'Allow Slack to post your replies in two-way synced discussions as you. Until then, the Helpin bot posts with your name.'}
              {' '}Task updates always come from Helpin.
            </p>
          </div>
          <QuietTextAction type="button" disabled={controls.posting.isPending}
            onClick={() => controls.posting.mutate({ slug, disable: personal })}>
            {personal ? 'Use Helpin bot' : pref.linked ? 'Post as myself' : 'Link my Slack account'}
          </QuietTextAction>
        </CardContent>
      </Card>
    )
  }
  if (!pref || pref.linked) return null
  return <p className="px-1 text-sm text-muted-foreground">{!pref.team_id ? (canManage
    ? <Link to="/w/$slug/settings/external-tools" params={{ slug }} search={{ tab: 'apps' }} className="underline">Connect Slack to enable direct messages</Link>
    : 'Ask a workspace admin to connect Slack to enable direct messages.') : <>
    Send <strong>link account</strong> to {pref.bot_user_id ? (
      <a className="underline" href={`slack://user?team=${encodeURIComponent(pref.team_id)}&id=${encodeURIComponent(pref.bot_user_id)}`}>@Helpin in Slack</a>
    ) : '@Helpin in Slack'} to enable direct messages.
  </>}</p>
}
