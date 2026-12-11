import { useRef } from 'react';
import { QuietIconAction } from '@/components/design-system/quiet';
import { Button } from '@/components/ui/button';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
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

function AttachmentLabel({ attachment }: { attachment: PendingSupportAttachment }) {
  const { fileName, previewUrl, status } = attachment;
  const dot = fileName.lastIndexOf('.');
  const hasExtension = dot > 0 && dot < fileName.length - 1;
  return (
    <Popover>
      <PopoverTrigger asChild>
        <button type="button" title={fileName} className="flex min-w-0 items-center gap-1.5 rounded px-1 text-[12.5px] font-medium text-quiet-text-primary hover:bg-quiet-hover focus-visible:bg-quiet-hover">
          {status === 'uploading' ? (
            <Loading01Icon className="size-3.5 shrink-0 animate-spin" role="img" aria-label="Uploading" />
          ) : previewUrl ? (
            <img src={previewUrl} alt="" className="size-5 shrink-0 rounded object-cover" />
          ) : (
            <AttachmentIcon className="size-3.5 shrink-0 text-quiet-text-tertiary" aria-hidden="true" />
          )}
          <span className="flex min-w-0 items-baseline">
            <bdi className="truncate">{hasExtension ? fileName.slice(0, dot) : fileName}</bdi>
            {hasExtension && <span className="max-w-20 shrink-0 truncate">{fileName.slice(dot)}</span>}
          </span>
          {status === 'error' && <span className="shrink-0 text-[11.5px] text-destructive">Failed</span>}
        </button>
      </PopoverTrigger>
      <PopoverContent side="top" align="start" aria-label="Full filename" className="w-fit max-w-[min(20rem,90vw)] px-3 py-2">
        <bdi className="whitespace-pre-wrap wrap-anywhere">{fileName}</bdi>
      </PopoverContent>
    </Popover>
  );
}

export function SupportAttachmentPreviews({ attachments, onRemove, disabled }: {
  attachments: PendingSupportAttachment[];
  onRemove: (id: string) => void;
  disabled?: boolean;
}) {
  if (!attachments.length) return null;
  return (
    <ul aria-label="Attached files" className="mb-1 flex min-w-0 gap-1.5 overflow-x-auto px-4 py-1 [scrollbar-width:thin]">
      {attachments.map((att) => (
        <li key={att.localId} className="flex max-w-[min(14rem,100%)] shrink-0 items-stretch rounded-md border border-quiet-divider-strong">
          <AttachmentLabel attachment={att} />
          <QuietIconAction
            type="button"
            disabled={disabled}
            aria-label={`Remove ${att.fileName}`}
            onClick={() => onRemove(att.localId)}
            className="size-7 p-1"
          >
            <Cancel01Icon className="size-3.5" aria-hidden="true" />
          </QuietIconAction>
        </li>
      ))}
    </ul>
  );
}
