import { useRef } from 'react';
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
    <div className="flex gap-2 overflow-x-auto px-4 pb-2 pt-1">
      {attachments.map((att) => (
        <div key={att.localId} className="relative flex-shrink-0">
          {att.previewUrl ? (
            <img src={att.previewUrl} alt={att.fileName} className="h-14 w-14 rounded-lg object-cover border border-border" />
          ) : (
            <div className="flex h-14 w-14 flex-col items-center justify-center rounded-lg border border-border bg-muted px-1">
              <AttachmentIcon className="h-3.5 w-3.5 text-muted-foreground" />
              <span className="mt-0.5 max-w-[48px] truncate text-[8px] text-muted-foreground">{att.fileName}</span>
            </div>
          )}
          {att.status === 'uploading' && (
            <div className="absolute inset-0 flex items-center justify-center rounded-lg bg-black/40">
              <Loading01Icon className="h-4 w-4 animate-spin text-white" />
            </div>
          )}
          {att.status === 'error' && (
            <div className="absolute inset-0 flex items-center justify-center rounded-lg bg-red-500/20 border border-red-400">
              <span className="text-[9px] font-medium text-red-600 dark:text-red-400">Failed</span>
            </div>
          )}
          <button
            type="button"
            disabled={disabled}
            aria-label={`Remove ${att.fileName}`}
            onClick={() => onRemove(att.localId)}
            className="absolute -right-1 -top-1 flex h-4 w-4 items-center justify-center rounded-full bg-foreground/80 text-background hover:bg-foreground"
          >
            <Cancel01Icon className="h-2.5 w-2.5" />
          </button>
        </div>
      ))}
    </div>
  );
}
