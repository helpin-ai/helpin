import { LinkSquare01Icon } from '@/lib/icons';
import type { RedirectTarget } from '@/lib/services/docsRedirectService';

interface LinkProps {
  base: string;
  path: string;
  label?: string;
}

export function RedirectLink({ base, path, label }: LinkProps) {
  const local = base && path.startsWith(base + '/') ? path.slice(base.length) : path;
  if (!/^https:\/\/[^/]/i.test(base) || !/^\/[^/\\]/.test(local) || /[\\?#\s]/.test(local) || /\/\.{1,2}(\/|$)/.test(local)) return null;
  const title = 'Open ' + (label || local) + ' in a new tab';
  return (
    <a className="inline-flex size-6 shrink-0 items-center justify-center rounded text-muted-foreground hover:bg-muted hover:text-foreground"
      title={title} aria-label={title} href={base + local} target="_blank" rel="noopener noreferrer">
      <LinkSquare01Icon className="size-3.5" />
    </a>
  );
}

export function RedirectPath({ base, path }: LinkProps) {
  return (
    <span className="flex min-w-0 items-center gap-1">
      <code className="truncate text-xs text-muted-foreground" title={path}>{path}</code>
      <RedirectLink base={base} path={path} />
    </span>
  );
}

export function RedirectDestination({ base, path, page, showPath = false }: LinkProps & { page?: RedirectTarget; showPath?: boolean }) {
  if (!page) return <RedirectPath base={base} path={path} />;
  return (
    <div className="min-w-0">
      <div className="flex items-center gap-1">
        <span className="truncate text-sm font-medium" title={page.path}>{page.title}</span>
        <RedirectLink base={base} path={page.path} label={page.title} />
      </div>
      {showPath && page.path && <code className="block text-xs text-muted-foreground">{page.path}</code>}
      <div className="truncate text-xs text-muted-foreground">{page.space_name} · <code>{page.public_id}</code></div>
    </div>
  );
}
