import { useCallback, useEffect, useRef, useState } from 'react';
import { SupportAttachmentRefusedError, supportAttachmentService } from '@/lib/services/supportAttachmentService';
import { toast } from 'sonner';
import { useSupportAttachmentPolicy, useUploadSupportAttachment } from '@/hooks/queries/useSupport';
import { acceptAttributeFor, fileRejection, isPreviewableImageType, withInferredFileType } from '@/lib/supportAttachmentFiles';
import type { PendingSupportAttachment } from './draftAttachments';

export function useSupportComposerAttachments(workspaceId: string, conversationId: string | null, initial: () => PendingSupportAttachment[] = () => []) {
  const { data: attachmentPolicy } = useSupportAttachmentPolicy(workspaceId);
  const uploadMutation = useUploadSupportAttachment(workspaceId, conversationId);
  const [pendingAttachments, setPendingAttachments] = useState(initial);
  const attachmentsPending = pendingAttachments.some((attachment) => attachment.status !== 'done' || !attachment.attachmentId);
  const accept = attachmentPolicy ? acceptAttributeFor(attachmentPolicy.content_types) : undefined;

  // Draft uploads may finish after the dialog closes or a file is removed.
  const draftFiles = useRef(new Map<string, { previewUrl?: string; attachmentId?: string }>());
  const attempts = useRef(new Map<string, 'ready' | 'uploading'>());
  useEffect(() => {
    const current = attempts.current;
    return () => current.clear();
  }, []);
  const releaseDraftFile = useCallback((localId: string, sent: boolean) => {
    const file = draftFiles.current.get(localId);
    if (!file) return;
    draftFiles.current.delete(localId);
    if (file.previewUrl) URL.revokeObjectURL(file.previewUrl);
    if (!sent && file.attachmentId) void supportAttachmentService.discardDraft(workspaceId, file.attachmentId);
  }, [workspaceId]);
  const releaseDraft = useCallback((sent = false) => {
    attempts.current.clear();
    for (const id of draftFiles.current.keys()) releaseDraftFile(id, sent);
  }, [releaseDraftFile]);

  const uploadFile = useCallback(async (localId: string, file: File) => {
    if (attempts.current.get(localId) !== 'ready') return;
    attempts.current.set(localId, 'uploading');
    setPendingAttachments(prev => prev.map(a => a.localId === localId && a.status === 'error'
      ? { ...a, status: 'uploading', retryFile: undefined, refusalReason: undefined } : a));
    try {
      const result = await uploadMutation.mutateAsync({ file });
      if (!attempts.current.delete(localId)) {
        // Removed or closed while the request was in flight.
        if (conversationId === null) void supportAttachmentService.discardDraft(workspaceId, result.id);
        else void supportAttachmentService.deleteAttachment(workspaceId, result.id);
        return;
      }
      const draft = draftFiles.current.get(localId);
      if (draft) draft.attachmentId = result.id;
      setPendingAttachments(prev => prev.map(a => a.localId === localId ? { ...a, status: 'done', attachmentId: result.id } : a));
    } catch (error) {
      if (!attempts.current.has(localId)) return;
      const refused = error instanceof SupportAttachmentRefusedError;
      if (refused) attempts.current.delete(localId);
      else attempts.current.set(localId, 'ready');
      setPendingAttachments(prev => prev.map(a => a.localId === localId
        ? { ...a, status: 'error', retryFile: refused ? undefined : file, refusalReason: refused ? error.message : undefined }
        : a));
    }
  }, [conversationId, uploadMutation, workspaceId]);

  const uploadFiles = useCallback(async (files: File[]) => {
    if (files.length === 0) return;
    const batch: { file: File; attachment: PendingSupportAttachment }[] = [];
    for (const original of files) {
      // Server attachment rules; the server enforces them too.
      const file = withInferredFileType(original);
      const rejection = attachmentPolicy ? fileRejection(file, attachmentPolicy) : null;
      if (rejection) {
        toast.error(rejection);
        continue;
      }
      const localId = `att-${Date.now()}-${Math.random().toString(36).slice(2, 6)}`;
      const previewUrl = isPreviewableImageType(file.type) ? URL.createObjectURL(file) : undefined;
      attempts.current.set(localId, 'ready');
      if (conversationId === null) draftFiles.current.set(localId, { previewUrl });
      batch.push({ file, attachment: { localId, fileName: file.name, fileType: file.type, status: 'uploading', previewUrl, previewObjectUrl: !!previewUrl } });
    }
    // Register the entire selection before awaiting the first upload so Send
    // cannot drop files that are still queued behind a large video.
    setPendingAttachments((prev) => [...prev, ...batch.map(({ attachment }) => attachment)]);
    for (const { file, attachment } of batch) await uploadFile(attachment.localId, file);
  }, [attachmentPolicy, conversationId, uploadFile]);

  const retryAttachment = useCallback((attachment: PendingSupportAttachment) => {
    if (attachment.status !== 'error' || !attachment.retryFile) return;
    return uploadFile(attachment.localId, attachment.retryFile);
  }, [uploadFile]);

  const removeAttachment = useCallback((localId: string) => {
    attempts.current.delete(localId);
    releaseDraftFile(localId, false);
    setPendingAttachments((prev) => {
      const att = prev.find((a) => a.localId === localId);
      if (conversationId !== null && att?.previewUrl && att.previewObjectUrl) URL.revokeObjectURL(att.previewUrl);
      return prev.filter((a) => a.localId !== localId);
    });
  }, [conversationId, releaseDraftFile]);

  return { releaseDraft, accept, uploadFiles, retryAttachment, removeAttachment, pendingAttachments, setPendingAttachments, attachmentsPending };
}
