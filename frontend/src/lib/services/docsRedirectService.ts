import { api } from '../api';

const qs = (wsId: string) => `?workspace_id=${encodeURIComponent(wsId)}`;


export interface RedirectTarget {
  kind: 'article' | 'collection';
  public_id: string;
  path: string;
  title: string;
  space_id: string;
  space_name: string;
  collection_slug: string;
  collection_public_id?: string;
  article_slug?: string;
  locale: string;
}

export interface RedirectPair {
  source_path: string;
  target_path: string;
}

export interface RedirectReviewRow extends RedirectPair {
  row: number;
  action: 'create' | 'update' | 'unchanged' | 'blocked';
  destination?: RedirectTarget;
  current_page?: RedirectTarget;
  redirects_to?: string;
  candidates?: RedirectTarget[];
  before?: DocsRedirect;
  problem?: string;
}

export interface RedirectPreview {
  token: string;
  rows: RedirectReviewRow[];
}

export interface RedirectImport {
  id: string;
  filename: string;
  created: number;
  updated: number;
  created_at: string;
  restored_at?: string;
}

export interface RedirectBackup extends RedirectImport {
  changes: { before: DocsRedirect | null; after: DocsRedirect; conflict?: boolean }[];
}

export interface DocsRedirect {
  status?: 'published' | 'missing';
  destination?: RedirectTarget;
  id: string;
  workspace_id: string;
  source_path: string;
  target_collection_slug: string;
  target_article_slug?: string;
  target_path?: string;
  type: 'imported' | 'slug_change' | 'manual' | 'auto_article_move' | 'auto_collection_rename';
  source_system?: string | null;
  source_object_type?: string;
  source_object_id?: string;
  created_at: string;
}

export interface RedirectListResponse {
  items: DocsRedirect[];
  total: number;
  published: number;
  missing: number;
  base_url?: string;
}

export const docsRedirectService = {
  list: (wsId: string, params?: { search?: string; type?: string; source?: string; status?: string; page?: number; per_page?: number }) => {
    const searchParams = new URLSearchParams({ workspace_id: wsId });
    if (params?.search) searchParams.set('search', params.search);
    if (params?.type) searchParams.set('type', params.type);
    if (params?.source) searchParams.set('source', params.source);
    if (params?.status) searchParams.set('status', params.status);
    if (params?.page) searchParams.set('page', String(params.page));
    if (params?.per_page) searchParams.set('per_page', String(params.per_page));
    return api.get<RedirectListResponse>(`/docs/redirects?${searchParams}`);
  },
  create: (wsId: string, data: RedirectPair) =>
    api.post<DocsRedirect>(`/docs/redirects${qs(wsId)}`, data),
  update: (wsId: string, id: string, data: RedirectPair) =>
    api.patch<DocsRedirect>(`/docs/redirects/${id}${qs(wsId)}`, data),
  targets: (wsId: string) => api.get<RedirectTarget[]>(`/docs/redirects/targets${qs(wsId)}`),
  preview: (wsId: string, csv: string) =>
    api.post<RedirectPreview>(`/docs/redirects/preview${qs(wsId)}`, { csv }),
  apply: (wsId: string, csv: string, filename: string, token: string, selectedRows: number[]) =>
    api.post<RedirectImport>(`/docs/redirects/imports${qs(wsId)}`, { csv, filename, token, selected_rows: selectedRows }),
  history: (wsId: string) => api.get<RedirectImport[]>(`/docs/redirects/imports${qs(wsId)}`),
  backup: (wsId: string, id: string) => api.get<RedirectBackup>(`/docs/redirects/imports/${id}${qs(wsId)}`),
  restore: (wsId: string, id: string) => api.post(`/docs/redirects/imports/${id}/restore${qs(wsId)}`, {}),
  delete: (wsId: string, id: string) =>
    api.del(`/docs/redirects/${id}${qs(wsId)}`),
};
