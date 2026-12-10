import { useRef } from 'react';
import {
  ArrowUpRight01Icon,
  BubbleChatIcon,
  File01Icon,
  GitPullRequestIcon,
  CheckmarkSquare02Icon,
} from '@/lib/icons';
import type { AutomationTriggerExecutionListItem } from '@/lib/types';
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from '@/components/ui/sheet';
import { Button } from '@/components/ui/button';
import {
  activityTargetTypeLabel,
  describeActivity,
  normalizeActivityTargetType,
} from './automationActivityRunPresentation';
import { buildTaskPath } from '@/lib/pmTaskLinks';

const entityPaths: Record<string, string> = {
  document: 'docs/documents',
  support_conversation: 'support',
  epic: 'pm/epics',
  crm_contact: 'crm/contacts',
  crm_company: 'crm/companies',
  crm_deal: 'crm/deals',
};

export function activityWorkHref(
  slug: string | undefined,
  type?: string,
  id?: string,
  detailType?: string,
  detailId?: string,
) {
  if (!slug || !id) return;
  const kind = normalizeActivityTargetType(type);
  const workspace = '/w/' + encodeURIComponent(slug);
  if (kind === 'chat') return workspace + '?ask_chat=' + encodeURIComponent(id);
  const base =
    kind === 'task'
      ? buildTaskPath(slug, id)
      : Object.hasOwn(entityPaths, kind)
        ? workspace + '/' + entityPaths[kind] + '/' + encodeURIComponent(id)
        : undefined;
  if (!base || !detailId) return base;
  const anchor = encodeURIComponent(detailId);
  if (kind === 'document' && detailType === 'proposal') return base + '?proposal=' + anchor;
  if (kind === 'document' && detailType === 'block') return base + '#block-' + anchor;
  if (kind === 'task' && detailType === 'comment') return base + '#comment-' + anchor;
  if (kind === 'support_conversation' && detailType === 'message') return base + '#message-' + anchor;
  return base;
}

export function activitySource(item: AutomationTriggerExecutionListItem, slug?: string) {
  if (item.chat_id)
    return {
      label: item.chat_title || 'Agent chat',
      kind: 'chat',
      href: activityWorkHref(slug, 'chat', item.chat_id),
    };
  const { context: label, target } = describeActivity(item);
  const repo = item.target_title;
  if (
    target.targetType === 'repository' &&
    item.pull_request_number &&
    repo &&
    /^[\w.-]+\/[\w.-]+$/.test(repo)
  ) {
    return {
      label: repo + '#' + item.pull_request_number,
      kind: 'repository',
      href: 'https://github.com/' + repo + '/pull/' + item.pull_request_number,
    };
  }
  return { label, kind: target.targetType, href: activityWorkHref(slug, target.targetType, item.target_id) };
}

export function activityWorkLinks(item: AutomationTriggerExecutionListItem, slug?: string) {
  return (item.results ?? []).flatMap((result) => {
    const href = activityWorkHref(
      slug,
      result.entity_type,
      result.entity_id,
      result.detail_type,
      result.detail_id,
    );
    return href ? [{ ...result, href }] : [];
  });
}

const workIcons = new Map([
  ['document', File01Icon],
  ['task', CheckmarkSquare02Icon],
  ['repository', GitPullRequestIcon],
  ['chat', BubbleChatIcon],
  ['support_conversation', BubbleChatIcon],
]);

export function ActivityWorkLink({
  href,
  label,
  action,
  kind,
}: {
  href: string;
  label: string;
  action?: string;
  kind: string;
}) {
  const name = [action, label].filter(Boolean).join(' ');
  const Icon = workIcons.get(kind);
  return (
    <a
      className="activity-work-link"
      href={href}
      target="_blank"
      rel="noopener noreferrer"
      aria-label={name + ' (opens in a new tab)'}
      title={name + ' (opens in a new tab)'}
    >
      {Icon && <Icon aria-hidden="true" className="size-3.5 shrink-0 text-muted-foreground" />}
      {action && <span className="activity-work-action">{action}</span>}
      <span className="activity-work-name">{label}</span>
      <ArrowUpRight01Icon aria-hidden="true" className="size-3 shrink-0" />
    </a>
  );
}

function RunWorkList({ item, slug }: { item: AutomationTriggerExecutionListItem; slug?: string }) {
  const links = activityWorkLinks(item, slug);
  const source = activitySource(item, slug);
  return (
    <>
      <ul aria-label="Run results" className="space-y-1">
        {links.map((result) => (
          <li key={result.href}>
            <ActivityWorkLink
              href={result.href}
              kind={result.entity_type}
              action={result.action}
              label={result.title || activityTargetTypeLabel(result.entity_type)}
            />
          </li>
        ))}
      </ul>
      {source.label && (
        <section>
          <h3 className="mb-1 text-xs font-medium text-muted-foreground">Started from</h3>
          {source.href ? (
            <ActivityWorkLink href={source.href} kind={source.kind} label={source.label} />
          ) : (
            <p>{source.label}</p>
          )}
        </section>
      )}
    </>
  );
}

export function ActivityRunResults({
  item,
  slug,
}: {
  item: AutomationTriggerExecutionListItem;
  slug?: string;
}) {
  const count = item.results?.length;
  if (!count) return null;
  return (
    <details className="min-h-0 shrink-0 px-1">
      <summary className="w-fit cursor-pointer text-sm font-medium">Results ({count})</summary>
      <div className="activity-result-list mt-2 max-h-[35vh] space-y-4 overflow-auto">
        <RunWorkList item={item} slug={slug} />
      </div>
    </details>
  );
}

export function ActivityResultsDrawer({
  item,
  slug,
  onClose,
  onOpenRun,
  returnFocus,
}: {
  item?: AutomationTriggerExecutionListItem;
  slug?: string;
  onClose: () => void;
  onOpenRun: (id: string) => void;
  returnFocus: () => void;
}) {
  const switchingToRun = useRef(false);
  const runId = item?.run_id;
  return (
    <Sheet
      open={!!item}
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
    >
      <SheetContent
        side="right"
        className="overflow-y-auto data-[side=right]:w-full data-[side=right]:sm:max-w-md"
        onCloseAutoFocus={(event) => {
          event.preventDefault();
          if (!switchingToRun.current) returnFocus();
          switchingToRun.current = false;
        }}
      >
        {item && (
          <>
            <SheetHeader className="gap-1 pb-0 pr-14">
              <SheetTitle>Results</SheetTitle>
              <SheetDescription>{describeActivity(item).title}</SheetDescription>
            </SheetHeader>
            <div className="activity-result-list mt-3 space-y-5 px-6 pb-6">
              <RunWorkList item={item} slug={slug} />
              {runId && (
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  className="bg-transparent"
                  onClick={() => {
                    switchingToRun.current = true;
                    onClose();
                    onOpenRun(runId);
                  }}
                >
                  Open run
                </Button>
              )}
            </div>
          </>
        )}
      </SheetContent>
    </Sheet>
  );
}
