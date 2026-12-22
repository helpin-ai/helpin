import { api, API_BASE, fetchWithSessionAuth } from '../api';
import type {
  AssignableMember,
  MemberWithUser,
  Workspace,
  WorkspaceModule,
  WorkspaceAccess,
  WorkspaceMember,
  WorkspaceMemberPresenceStatus,
} from '../types';

export type MemberTaskHandoff = { action: 'remove' } | { action: 'reassign'; replacement_member_id: string };

export const workspacesService = {
  list: (organizationId?: string) =>
    api.get<Workspace[]>(organizationId ? `/workspaces?organization_id=${organizationId}` : '/workspaces'),
  create: (data: { name: string; slug: string; workspace_key: string; organization_id: string; description?: string; company_product_context?: string; website_url?: string; timezone?: string; setup_goals?: string[] }) =>
    api.post<Workspace>('/workspaces', data),
  /**
   * Drafts company/product context from a website. With `workspace_id` the
   * server uses that workspace's AI connection. Failures answer 400 (bad URL)
   * or 422 with a sentence that can be shown to the person as is.
   */
  generateCompanyProductDescription: (data: { website_url: string; workspace_id?: string; workspace_name?: string }) =>
    api.post<{ description: string; company_product_context: string }>('/workspaces/context/generate-description', data),
  getBySlug: (slug: string) => api.get<Workspace>(`/workspaces/by-slug/${slug}`),
  update: (id: string, data: Partial<Workspace>) =>
    api.put<Workspace>(`/workspaces/${id}`, data),
  delete: (id: string) => api.del(`/workspaces/${id}`),
  getMyRole: (id: string) => api.get<{ role: string }>(`/workspaces/${id}/my-role`),
  getMe: (id: string) => api.get<WorkspaceAccess>(`/workspaces/${id}/me`),
  listMembers: (id: string) => api.get<MemberWithUser[]>(`/workspaces/${id}/members`),
  listDeactivatedMembers: (id: string) =>
    api.get<AssignableMember[]>(`/workspaces/${id}/members/deactivated`),
  memberTaskImpact: (id: string, memberId: string) =>
    api.get<{ open: number; sole_active: number }>(`/workspaces/${id}/members/${memberId}/task-impact`),
  offboardMember: (id: string, memberId: string, handoff: MemberTaskHandoff) =>
    api.post(`/workspaces/${id}/members/${memberId}/offboard`, handoff),
  listMemberPresence: (id: string) => api.get<WorkspaceMemberPresenceStatus[]>(`/workspaces/${id}/members/presence`),
  updateMemberRole: (id: string, memberId: string, data: { role: WorkspaceMember['role'] }) =>
    api.put(`/workspaces/${id}/members/${memberId}`, data),
  removeMember: (id: string, memberId: string) =>
    api.del(`/workspaces/${id}/members/${memberId}`),
  listAssignableMembers: (id: string, module?: WorkspaceModule) => api.get<AssignableMember[]>(`/workspaces/${id}/assignable-members${module ? `?module=${module}` : ''}`),
  getKeyHistory: (id: string) => api.get<{ id: string; workspace_id: string; old_key: string; new_key: string; changed_at: string; changed_by: string }[]>(`/workspaces/${id}/key-history`),

  uploadLogo: async (id: string, file: File): Promise<{ data: Workspace | null; error: string | null }> => {
    const formData = new FormData();
    formData.append('logo', file);
    try {
      const res = await fetchWithSessionAuth(API_BASE, `/workspaces/${id}/logo`, {
        method: 'POST',
        body: formData,
      });
      if (!res.ok) {
        const err = await res.json().catch(() => ({ error: res.statusText }));
        return { data: null, error: err.error || res.statusText };
      }
      const data = await res.json();
      return { data, error: null };
    } catch (e) {
      return { data: null, error: e instanceof Error ? e.message : 'Upload failed' };
    }
  },

  deleteLogo: (id: string) => api.del<Workspace>(`/workspaces/${id}/logo`),

  updateSupportTaskPreferences: (workspaceId: string, data: {
    support_task_inbox_id?: string;
    support_default_team_id?: string;
    support_task_dialog_dismissed?: boolean;
  }) => api.patch<{ status: string }>(`/workspaces/${workspaceId}/me/support-task-preferences`, data),
};
