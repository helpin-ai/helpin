import { splitAttachmentFilename } from '@helpin-ai/shared';

export function AttachmentFilename({ name, expandable = false }: { name: string; expandable?: boolean }) {
  const { prefix, suffix, extension } = splitAttachmentFilename(name);
  const label = (
    <bdi className="helpin-compact-filename" aria-hidden="true">
      <span className="helpin-compact-filename__prefix">{prefix}</span>
      <span className="helpin-compact-filename__ending">
        <span>{suffix}</span><span className="helpin-compact-filename__extension">{extension}</span>
      </span>
    </bdi>
  );
  if (!expandable) return <>{label}<span className="helpin-sr-only">{name}</span></>;
  return (
    <details className="helpin-compose-upload-name">
      <summary title={name}>
        {label}<bdi className="helpin-sr-only helpin-compose-full-name">{name}</bdi>
      </summary>
    </details>
  );
}
