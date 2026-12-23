import { RowRemoveAction } from '@/components/design-system/row-remove-action';
import { QuietUnderlineInput, QuietSelect } from '@/components/design-system/quiet';
import { SettingsSubheading, SettingsSwitch } from '../SettingsFields';
import { SupportTagPicker } from '@/components/support/SupportTagPicker';
import { Button } from '@/components/ui/button';
import { Label } from '@/components/ui/label';
import { useInboxScopes, useSupportTags } from '@/hooks/queries/useSupport';
import { PlusSignIcon } from '@/lib/icons';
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
    <div className="mt-2 space-y-3 border-t border-quiet-divider-strong pt-1">
      <div>
        <SettingsSubheading>Quick options</SettingsSubheading>
        <p className="mt-1 text-xs text-quiet-text-secondary">Add up to {QUICK_OPTIONS_MAX} buttons. Each one can route a conversation to a different inbox and apply tags.</p>
      </div>
      {options.map((option, index) => (
        <div key={option.id} data-removable-row="" className="space-y-2 border-b border-quiet-divider-strong pb-3">
          <div className="flex items-center gap-2">
            <QuietUnderlineInput
              aria-label={`Option ${index + 1} label`}
              placeholder="Talk to sales"
              value={option.label}
              maxLength={QUICK_OPTION_LABEL_MAX}
              onChange={(event) => update(index, { label: event.target.value })}
            />
            <RowRemoveAction
              label={`Remove option ${index + 1}`}
              question={option.label.trim() || option.mailbox_id || option.tag_ids?.length ? `Remove quick option ${index + 1}?` : null}
              onRemove={() => onChange(options.filter((_, i) => i !== index))}
            />
          </div>
          {!option.label.trim() && <p className="text-xs text-destructive">Enter a label to save your changes.</p>}
          <div className="grid gap-3 @min-[26rem]:grid-cols-2 @min-[26rem]:pr-9">
            <div className="min-w-0 space-y-1">
              <Label htmlFor={`quick-option-inbox-${index}`} className="text-xs text-quiet-text-secondary">Inbox</Label>
              <QuietSelect id={`quick-option-inbox-${index}`} label={`Option ${index + 1} inbox`} variant="underline"
                value={option.mailbox_id ?? ''} options={[{ value: '', label: 'Default routing' }, ...inboxes]}
                onChange={selected => update(index, { mailbox_id: selected || null })} />
            </div>
            <div className="min-w-0 space-y-1">
              <div className="text-xs font-medium text-quiet-text-secondary">Tags</div>
              <div className="min-h-8 border-b border-quiet-field">
                <SupportTagPicker
                  workspaceId={workspaceId}
                  selectedTags={tags.filter((tag) => option.tag_ids?.includes(tag.id))}
                  selectedTagIds={option.tag_ids ?? []}
                  onSelectedTagIdsChange={(tagIds) => update(index, { tag_ids: tagIds })}
                />
              </div>
            </div>
          </div>
        </div>
      ))}
      {options.length < QUICK_OPTIONS_MAX && (
        <Button type="button" data-add-row="" variant="ghost" size="sm" className="-ml-2 text-quiet-positive" onClick={() => onChange([...options, { id: crypto.randomUUID(), label: '' }])}>
          <PlusSignIcon className="h-4 w-4" />
          Add option
        </Button>
      )}
      {options.length > 0 && (
        <SettingsSwitch className="py-0.5" id="quick-options-show-when-closed" label="Show options above the closed launcher"
          checked={showWhenClosed} onCheckedChange={onShowWhenClosedChange} />
      )}
      {options.length > 0 && showWhenClosed && (
        <SettingsSwitch className="py-0.5" id="quick-options-show-greeting" label="Show the greeting above the options"
          checked={showGreeting} onCheckedChange={onShowGreetingChange} />
      )}
    </div>
  );
}
