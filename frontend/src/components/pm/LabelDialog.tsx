import { useState } from 'react';
import { FormActions } from '@/components/design-system/form-actions';
import { FormDialogBody, FormDialogContent, FormField } from '@/components/design-system/overlay-layout';
import { QuietUnderlineInput } from '@/components/design-system/quiet';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/design-system/quiet-dropdown-select';
import { Dialog, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { TeamLabel } from '@/components/workspace/TeamLabel';
import { useCreateLabel, useUpdateLabel } from '@/hooks/queries/useLabels';
import type { LabelWithStats } from '@/lib/pmTypes';
import { ColorPicker, PRESET_COLORS } from './ColorPicker';

interface LabelFormState {
  name: string;
  description: string;
  color: string;
  team_id: string;
}

interface Props {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  label?: LabelWithStats['label'];
  initialTeamId?: string;
  teams: Array<{ id: string; name: string }>;
  workspaceId: string;
}

/** Share one draft and the same save behavior across Settings and Tasks. */
export function LabelDialog({ open, ...props }: Props) {
  return open ? <LabelForm key={props.label?.id ?? 'new'} {...props} /> : null;
}

function LabelForm({ label, initialTeamId, teams, workspaceId, onOpenChange }: Omit<Props, 'open'>) {
  const create = useCreateLabel(workspaceId);
  const update = useUpdateLabel(workspaceId);
  const saving = create.isPending || update.isPending;
  const error = create.error || update.error;
  const onCancel = () => onOpenChange(false);
  const [form, setForm] = useState<LabelFormState>(() => ({
    name: label?.name ?? '',
    description: label?.description ?? '',
    color: label?.color || PRESET_COLORS[0],
    team_id: label ? label.team_id || '' : (initialTeamId ?? ''),
  }));

  const handleSubmit = (event: React.FormEvent) => {
    event.preventDefault();
    if (saving || !form.name.trim()) return;
    const values = { ...form, name: form.name.trim(), description: form.description.trim() };
    if (label) {
      // The API distinguishes clearing the scope or description from leaving it unchanged.
      update.mutate({ id: label.id, ...values }, { onSuccess: onCancel });
    } else {
      create.mutate(
        {
          ...values,
          workspace_id: workspaceId,
          team_id: values.team_id || undefined,
          description: values.description || undefined,
        },
        { onSuccess: onCancel },
      );
    }
  };

  return (
    <Dialog
      open
      onOpenChange={(next) => {
        if (!saving) onOpenChange(next);
      }}
    >
      <FormDialogContent size="wide" aria-describedby={undefined}>
        <DialogHeader>
          <DialogTitle creation={!label}>{label ? 'Edit label' : 'Create label'}</DialogTitle>
        </DialogHeader>
        <form onSubmit={handleSubmit}>
          <FormDialogBody>
            <FormField id="label-name" label="Name">
              <QuietUnderlineInput
                id="label-name"
                autoFocus
                placeholder="Label name"
                value={form.name}
                onChange={(e) => setForm({ ...form, name: e.target.value })}
              />
            </FormField>
            <FormField id="label-description" label="Description" optional>
              <QuietUnderlineInput
                id="label-description"
                placeholder="When should teammates use this label?"
                value={form.description}
                onChange={(e) => setForm({ ...form, description: e.target.value })}
              />
            </FormField>
            <FormField id="label-scope" label="Scope">
              <Select
                value={form.team_id || '__shared__'}
                onValueChange={(value) => setForm({ ...form, team_id: value === '__shared__' ? '' : value })}
              >
                <SelectTrigger id="label-scope" variant="underline" className="w-full px-0.5">
                  <SelectValue placeholder="All teams" />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="__shared__">All teams</SelectItem>
                  {teams.map((team) => (
                    <SelectItem key={team.id} value={team.id} textValue={team.name}>
                      <TeamLabel team={team} />
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </FormField>
            <fieldset className="min-w-0">
              <legend className="mb-2.5">Color</legend>
              <ColorPicker
                className="form-color-grid"
                value={form.color}
                onChange={(color) => setForm({ ...form, color })}
              />
            </fieldset>
          </FormDialogBody>
          <FormActions
            type="submit"
            disabled={!form.name.trim()}
            pending={saving}
            feedback={
              error && (
                <p role="alert" className="text-xs leading-[18px] text-quiet-danger-action">
                  {error.message}
                </p>
              )
            }
            pendingLabel={label ? 'Saving…' : 'Creating…'}
            onCancel={onCancel}
          >
            {label ? 'Save label' : 'Create label'}
          </FormActions>
        </form>
      </FormDialogContent>
    </Dialog>
  );
}
