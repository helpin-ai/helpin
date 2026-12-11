import { useRef } from 'react';
import { QuietIconAction } from '@/components/design-system/quiet';
import { Button } from '@/components/ui/button';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { AttachmentIcon, Cancel01Icon, Loading01Icon } from '@/lib/icons';
import type { PendingSupportAttachment } from './draftAttachments';

export function SupportAttachmentPicker({ accept, onFiles, disabled }: {
  accept?: string;
  onFiles: (files: File[]) => Promise<void>;
  disabled?: boolean;
}) {
  const fileInputRef = useRef<HTMLInputElement>(null);
  return (
    <>
      <Tooltip>
        <TooltipTrigger asChild>
          <Button type="button" aria-label="Attach file" disabled={disabled} variant="ghost" size="sm" className="h-7 w-7 p-0 text-muted-foreground/60 hover:text-foreground transition-colors" onClick={() => fileInputRef.current?.click()}>
            <AttachmentIcon className="h-4 w-4" />
          </Button>
        </TooltipTrigger>
        <TooltipContent side="top">Attach file</TooltipContent>
      </Tooltip>
      <input
        ref={fileInputRef}
        type="file"
        className="hidden"
        multiple
        accept={accept}
        onChange={(event) => {
          const files = Array.from(event.currentTarget.files ?? []);
          event.currentTarget.value = '';
          void onFiles(files);
        }}
      />
    </>
  );
}

export function SupportAttachmentPreviews({ attachments, onRemove, disabled }: {
  attachments: PendingSupportAttachment[];
  onRemove: (id: string) => void;
  disabled?: boolean;
}) {
  if (!attachments.length) return null;
  return (
    <ul aria-label="Attached files" className="mb-2 max-h-40 min-w-0 divide-y divide-quiet-divider-light overflow-y-auto px-4">
      {attachments.map((att) => (
        <li key={att.localId} className="flex items-center gap-2.5 py-1">
          {att.previewUrl ? (
            <img src={att.previewUrl} alt="" className="size-9 shrink-0 rounded-md object-cover" />
          ) : (
            <span className="flex size-9 shrink-0 items-center justify-center rounded-md bg-quiet-icon-well text-quiet-text-tertiary">
              <AttachmentIcon className="size-4" aria-hidden="true" />
            </span>
          )}
          <div className="min-w-0 flex-1">
            <bdi className="whitespace-pre-wrap wrap-anywhere text-sm font-medium text-quiet-text-primary">{att.fileName}</bdi>
            {att.status === 'uploading' && (
              <span role="status" className="flex items-center gap-1 text-[11.5px] text-quiet-text-tertiary">
                <Loading01Icon className="size-3 animate-spin" aria-hidden="true" />
                Uploading…
              </span>
            )}
            {att.status === 'error' && (
              <span role="status" className="block text-[11.5px] text-destructive">Failed to upload</span>
            )}
          </div>
          <QuietIconAction
            type="button"
            disabled={disabled}
            aria-label={`Remove ${att.fileName}`}
            onClick={() => onRemove(att.localId)}
          >
            <Cancel01Icon className="size-3.5" aria-hidden="true" />
          </QuietIconAction>
        </li>
      ))}
    </ul>
  );
}
