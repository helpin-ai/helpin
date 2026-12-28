import { useEffect, useState } from 'react';
import { GlobeIcon, LockIcon } from '@/lib/icons';
import { FormActions } from '@/components/design-system/form-actions';
import { FormDialogBody, FormDialogContent, FormFieldGroup } from '@/components/design-system/overlay-layout';
import { QuietUnderlineInput } from '@/components/design-system/quiet';
import { Dialog, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Label } from '@/components/ui/label';
import { cn } from '@/lib/utils';

const visibilityOptions = [
  { shared: false, text: 'Personal', icon: LockIcon },
  { shared: true, text: 'Shared', icon: GlobeIcon },
];

export function SaveViewDialog({
  open,
  onOpenChange,
  onSave,
  initialName,
  initialIsShared,
  title,
  saveLabel = 'Save view',
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onSave: (name: string, isShared: boolean) => void;
  initialName?: string;
  initialIsShared?: boolean;
  title: string;
  saveLabel?: string;
}) {
  const [name, setName] = useState(initialName ?? '');
  const [isShared, setIsShared] = useState(initialIsShared ?? false);

  useEffect(() => {
    if (open) {
      setName(initialName ?? '');
      setIsShared(initialIsShared ?? false);
    }
  }, [open, initialName, initialIsShared]);

  const submit = () => {
    if (!name.trim()) return;
    onSave(name.trim(), isShared);
    onOpenChange(false);
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <FormDialogContent size="compact" aria-describedby={undefined}>
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
        </DialogHeader>
        <form onSubmit={(event) => { event.preventDefault(); submit(); }}>
          <FormDialogBody>
            <FormFieldGroup>
              <Label htmlFor="view-name">View name</Label>
              <QuietUnderlineInput
                id="view-name"
                value={name}
                onChange={(e) => setName(e.target.value)}
                placeholder="Untitled view"
                autoFocus
              />
            </FormFieldGroup>
            <fieldset className="min-w-0">
              <legend className="mb-2">Visibility</legend>
              <div className="grid grid-cols-2 gap-1 rounded-lg border border-quiet-divider-strong bg-quiet-hover p-[3px]">
                {visibilityOptions.map(({ shared, text, icon: Icon }) => (
                  <button
                    key={text}
                    type="button"
                    aria-pressed={isShared === shared}
                    onClick={() => setIsShared(shared)}
                    className={cn(
                      'flex h-8 items-center justify-center gap-1.5 rounded-md text-[12.5px] font-medium focus-visible:outline-2 focus-visible:outline-ring',
                      isShared === shared
                        ? 'bg-popover text-quiet-text-primary shadow-sm'
                        : 'text-quiet-text-secondary hover:text-quiet-text-primary',
                    )}
                  >
                    <Icon className="size-3.5" aria-hidden="true" />
                    {text}
                  </button>
                ))}
              </div>
              <p aria-live="polite" className="mt-2 text-xs text-quiet-text-secondary">
                {isShared ? 'Visible to everyone in this workspace.' : 'Only visible to you.'}
              </p>
            </fieldset>
          </FormDialogBody>
          <FormActions type="submit" disabled={!name.trim()} onCancel={() => onOpenChange(false)}>
            {saveLabel}
          </FormActions>
        </form>
      </FormDialogContent>
    </Dialog>
  );
}
