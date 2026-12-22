import type { RedirectPair } from './services/docsRedirectService';

export function redirectCsv(rows: RedirectPair[]) {
  const quote = (path: string) => '"' + path.replaceAll('"', '""') + '"';
  return ['source_path,target_path', ...rows.map(row => quote(row.source_path) + ',' + quote(row.target_path))].join('\r\n') + '\r\n';
}

export function downloadRedirectFile(name: string, contents: string, type = 'text/csv') {
  const link = document.createElement('a');
  link.href = URL.createObjectURL(new Blob([contents], { type: type + ';charset=utf-8' }));
  link.download = name;
  link.click();
  setTimeout(() => URL.revokeObjectURL(link.href), 1000);
}
