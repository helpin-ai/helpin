import { useRef } from 'react';
import { attachmentErrorDetail, splitAttachmentFilename } from '@helpin-ai/shared';
import { QuietIconAction } from '@/components/design-system/quiet';
import { Button } from '@/components/ui/button';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { AttachmentIcon, Cancel01Icon, Loading01Icon, AlertCircleIcon } from '@/lib/icons';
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
  const { prefix, suffix, extension } = splitAttachmentFilename(fileName);
  return (
    <Popover>
      <PopoverTrigger asChild>
        <button type="button" title={fileName} aria-label={status === 'uploading' ? `Uploading ${fileName}` : fileName} className="flex min-w-0 max-w-full items-center gap-1.5 rounded px-1 text-[12.5px] font-medium text-quiet-text-primary hover:bg-quiet-hover focus-visible:bg-quiet-hover">
          {status === 'uploading' ? (
            <Loading01Icon className="size-3.5 shrink-0 animate-spin" aria-hidden="true" />
          ) : status === 'error' ? null : previewUrl ? (
            <img src={previewUrl} alt="" className="size-5 shrink-0 rounded object-cover" />
          ) : (
            <AttachmentIcon className="size-3.5 shrink-0 text-quiet-text-tertiary" aria-hidden="true" />
          )}
          <bdi className="helpin-compact-filename" aria-hidden="true">
            <span className="helpin-compact-filename__prefix">{prefix}</span>
            <span className="helpin-compact-filename__ending">
              <span>{suffix}</span><span className="helpin-compact-filename__extension">{extension}</span>
            </span>
          </bdi>
          {status === 'uploading' && <span className="shrink-0 text-[11.5px] text-quiet-text-tertiary">Uploading…</span>}
        </button>
      </PopoverTrigger>
      <PopoverContent side="top" align="start" aria-label="Full filename" className="w-fit max-w-[min(20rem,90vw)] px-3 py-2">
        <bdi className="whitespace-pre-wrap wrap-anywhere">{fileName}</bdi>
      </PopoverContent>
    </Popover>
  );
}

export function SupportAttachmentPreviews({ attachments, onRetry, onRemove, disabled }: {
  attachments: PendingSupportAttachment[];
  onRetry: (attachment: PendingSupportAttachment) => void;
  onRemove: (id: string) => void;
  disabled?: boolean;
}) {
  if (!attachments.length) return null;
  const failed = attachments.filter(att => att.status === 'error');
  const active = attachments.filter(att => att.status !== 'error');

  function removeButton(att: PendingSupportAttachment) {
    return (
      <QuietIconAction type="button" disabled={disabled} aria-label={`Remove ${att.fileName}`} onClick={() => onRemove(att.localId)} className="size-7 p-1">
        <Cancel01Icon className="size-3.5" aria-hidden="true" />
      </QuietIconAction>
    );
  }

  return (
    <>
      {active.length > 0 && (
        <ul aria-label="Attached files" className="mb-1 flex min-w-0 gap-1.5 overflow-x-auto px-4 py-1 [scrollbar-width:thin]">
          {active.map(att => (
            <li key={att.localId} className="flex max-w-[min(14rem,100%)] shrink-0 items-stretch rounded-md border border-quiet-divider-strong">
              <AttachmentLabel attachment={att} />
              {removeButton(att)}
            </li>
          ))}
        </ul>
      )}
      {failed.length > 0 && (
        <ul aria-label="Failed uploads" className="mx-4 mb-2 max-h-40 divide-y divide-quiet-divider-light overflow-y-auto">
          {failed.map(att => (
            <li key={att.localId} className="flex items-center gap-2 py-1">
              <AlertCircleIcon className="size-4 shrink-0 text-destructive" aria-hidden="true" />
              <div role="alert" className="min-w-0 flex-1">
                <AttachmentLabel attachment={att} />
                <span className="block wrap-anywhere text-[12px] text-destructive">{att.refusalReason ? attachmentErrorDetail(att.refusalReason, att.fileName) : 'Failed to upload'}</span>
              </div>
              {att.retryFile && (
                <Button type="button" variant="outline" size="sm" disabled={disabled} aria-label={`Retry upload of ${att.fileName}`} onClick={() => onRetry(att)}>Retry</Button>
              )}
              {removeButton(att)}
            </li>
          ))}
        </ul>
      )}
    </>
  );
}
