import { QuietIconAction } from '@/components/design-system/quiet';
import { ActionSelect, Field, NO_CHANGE } from '@/components/support/MacroActionsEditor';
import { SupportTagPicker } from '@/components/support/SupportTagPicker';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Switch } from '@/components/ui/switch';
import { useInboxScopes, useSupportTags } from '@/hooks/queries/useSupport';
import { Cancel01Icon, PlusSignIcon } from '@/lib/icons';
import type { SupportWidgetQuickOption } from '@/lib/pmTypes';

const QUICK_OPTIONS_MAX = 4;
const QUICK_OPTION_LABEL_MAX = 40;

/** Edits the widget buttons that start a routed, tagged conversation. */
export function QuickOptionsSettings({ workspaceId, options, showWhenClosed, onChange, onShowWhenClosedChange, showGreeting, onShowGreetingChange }: {
  workspaceId: string;
  options: SupportWidgetQuickOption[];
  showWhenClosed: boolean;
  onChange: (options: SupportWidgetQuickOption[]) => void;
  onShowWhenClosedChange: (show: boolean) => void;
  showGreeting: boolean;
  onShowGreetingChange: (show: boolean) => void;
}) {
  const { data: tags = [] } = useSupportTags(workspaceId);
  const { data: scopes } = useInboxScopes(workspaceId);
  const inboxes = (scopes?.mailboxes ?? []).map((mailbox) => ({ value: mailbox.id, label: mailbox.name }));
  const update = (index: number, next: Partial<SupportWidgetQuickOption>) =>
    onChange(options.map((option, i) => (i === index ? { ...option, ...next } : option)));

  return (
    <div className="space-y-3">
      <p className="text-xs text-muted-foreground">Shown under the greeting, up to {QUICK_OPTIONS_MAX}. Each one starts a conversation in its inbox, with its tags.</p>
      {options.map((option, index) => (
        <div key={option.id} className="space-y-2 rounded-lg border border-border p-3">
          <div className="flex items-center gap-2">
            <Input
              aria-label={`Option ${index + 1} label`}
              placeholder="Talk to sales"
              value={option.label}
              maxLength={QUICK_OPTION_LABEL_MAX}
              onChange={(event) => update(index, { label: event.target.value })}
            />
            <QuietIconAction aria-label={`Remove option ${index + 1}`} onClick={() => onChange(options.filter((_, i) => i !== index))}>
              <Cancel01Icon />
            </QuietIconAction>
          </div>
          {!option.label.trim() && <p className="text-xs text-destructive">Enter a label to save your changes.</p>}
          <Field id={`quick-option-inbox-${index}`} label="Inbox">
            <ActionSelect
              id={`quick-option-inbox-${index}`}
              noneLabel="Default routing"
              value={option.mailbox_id ?? NO_CHANGE}
              onChange={(selected) => update(index, { mailbox_id: selected === NO_CHANGE ? null : selected })}
              options={inboxes}
            />
          </Field>
          <div className="space-y-1">
            <div className="text-[11px] font-medium text-muted-foreground">Tags</div>
            <div className="min-h-8 rounded-md border px-2 py-1">
              <SupportTagPicker
                workspaceId={workspaceId}
                selectedTags={tags.filter((tag) => option.tag_ids?.includes(tag.id))}
                selectedTagIds={option.tag_ids ?? []}
                onSelectedTagIdsChange={(tagIds) => update(index, { tag_ids: tagIds })}
              />
            </div>
          </div>
        </div>
      ))}
      {options.length < QUICK_OPTIONS_MAX && (
        <Button type="button" variant="outline" size="sm" onClick={() => onChange([...options, { id: crypto.randomUUID(), label: '' }])}>
          <PlusSignIcon className="h-4 w-4" />
          Add option
        </Button>
      )}
      {options.length > 0 && (
        <div className="flex items-center justify-between gap-4">
          <Label htmlFor="quick-options-show-when-closed">Show options above the launcher when closed</Label>
          <Switch id="quick-options-show-when-closed" checked={showWhenClosed} onCheckedChange={onShowWhenClosedChange} />
        </div>
      )}
      {options.length > 0 && showWhenClosed && (
        <div className="flex items-center justify-between gap-4">
          <Label htmlFor="quick-options-show-greeting">Show the greeting above the options</Label>
          <Switch id="quick-options-show-greeting" checked={showGreeting} onCheckedChange={onShowGreetingChange} />
        </div>
      )}

    </div>
  );
}
