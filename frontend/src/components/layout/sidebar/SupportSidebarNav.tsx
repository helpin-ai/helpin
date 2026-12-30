import { useEffect, useMemo, useState } from 'react';
import { ArchiveInboxDialog } from '@/components/settings/ArchiveInbox';
import { useLocation, useNavigate } from '@tanstack/react-router';
import { useWorkspaceAccess } from '@/hooks/queries/useSession';
import { useRequestTypes } from '@/hooks/queries/useCustomFields';
import {
  useArchiveMailbox,
  useCreateSupportInboxView,
  useDeleteSupportInboxView,
  useInboxScopes,
  useSupportInboxViewCounts,
  useSupportInboxViews,
  useSupportTags,
  useUnreadStats,
  useUpdateSupportInboxView,
} from '@/hooks/queries/useSupport';
import { useSLAPolicies } from '@/hooks/queries/useSupportOperations';
import { SupportViewEditDialog } from '@/components/support/SupportViewEditDialog';
import { buildSupportInboxSearch } from '@/lib/supportInboxRouting';
import { supportInboxCountMailboxScope } from '@/lib/supportInboxFilters';
import type { SupportInboxView, SupportMailbox } from '@/lib/pmTypes';
import { useSupportInboxStore } from '@/stores/supportInboxStore';
import { SupportRailNav } from './SupportRailNav';
import { useSupportBuiltinViewFilters } from './useSupportBuiltinViewFilters';

interface SupportSidebarProps {
  workspaceId: string;
  wsSlug: string;
  canManageSettings: boolean;
  enabled?: boolean;
}

function useSelectSupportView(wsSlug: string) {
  const navigate = useNavigate();
  const applyCustomView = useSupportInboxStore((state) => state.applyCustomView);
  return (view: SupportInboxView) => {
    applyCustomView(view);
    const next = useSupportInboxStore.getState();
    navigate({
      to: '/w/$slug/support',
      params: { slug: wsSlug },
      search: buildSupportInboxSearch({
        navFilter: next.navFilter,
        selectedMailboxId: next.selectedMailboxId,
        statusFilter: next.statusFilter,
        searchQuery: next.searchQuery,
        activeCustomViewId: view.id,
        listFilters: next.conversationListFilters,
        includeFilterParams: false,
      }),
    });
  };
}

/**
 * SupportSidebarNav wires the support rail to its data and URL-backed
 * navigation. The web sidebar and the desktop app both render it, so support
 * sidebar fixes reach both. Render SupportViewEditor next to the sidebar.
 */
export function SupportSidebarNav({
  workspaceId,
  wsSlug,
  canManageSettings,
  currentUserId,
  enabled = true,
}: SupportSidebarProps & { currentUserId?: string }) {
  const navigate = useNavigate();
  const location = useLocation();
  const {
    navFilter,
    setNavFilter,
    selectedMailboxId,
    setSelectedMailboxId,
    activeCustomViewId,
    searchQuery,
    openCustomViewEditor,
    setTeamInboxDialogOpen,
    setEditMailboxId,
  } = useSupportInboxStore();
  const selectSupportView = useSelectSupportView(wsSlug);

  const { data: access } = useWorkspaceAccess(enabled ? workspaceId : '');
  const { data: inboxScopes } = useInboxScopes(workspaceId, enabled);
  const { data: customViews = [] } = useSupportInboxViews(workspaceId, enabled);
  const { data: customViewCounts = [] } = useSupportInboxViewCounts(workspaceId, enabled);
  useSupportBuiltinViewFilters(workspaceId, enabled);
  const { data: unreadStats } = useUnreadStats(workspaceId, undefined, enabled);
  const { data: inboxUnreadStats } = useUnreadStats(workspaceId, supportInboxCountMailboxScope('all'), enabled);
  const archiveMailbox = useArchiveMailbox(workspaceId);
  const [archiveTarget, setArchiveTarget] = useState<Pick<SupportMailbox, 'id' | 'name'> | null>(null);
  const deleteSupportInboxView = useDeleteSupportInboxView(workspaceId);

  const sortedCustomViews = useMemo(
    () => [...customViews].sort((a, b) => a.name.localeCompare(b.name, undefined, { sensitivity: 'base' })),
    [customViews],
  );
  const customViewCountMap = useMemo(
    () => Object.fromEntries(customViewCounts.map((count) => [count.view_id, count])),
    [customViewCounts],
  );

  return (
    <>
      <SupportRailNav
        showImprovements={!!access?.can_review_support_improvements && access.membership.user_id === currentUserId && access.permissions.includes('support.read')}
        navFilter={navFilter}
        unreadStats={unreadStats}
        inboxUnreadStats={inboxUnreadStats}
        globalUnreadStats={unreadStats}
        inboxScopes={inboxScopes}
        selectedMailboxId={selectedMailboxId}
        activeCustomViewId={activeCustomViewId}
        currentUserId={currentUserId}
        customViews={sortedCustomViews}
        customViewCounts={customViewCountMap}
        canManageSettings={canManageSettings}
        wsSlug={wsSlug}
        pathname={location.pathname}
        onNavFilterChange={(filter) => {
          setNavFilter(filter);
          navigate({
            to: '/w/$slug/support',
            params: { slug: wsSlug },
            search: buildSupportInboxSearch({ navFilter: filter, selectedMailboxId: 'all', statusFilter: 'all', searchQuery }),
          });
        }}
        onMailboxSelect={(id) => {
          setSelectedMailboxId(id);
          navigate({
            to: '/w/$slug/support',
            params: { slug: wsSlug },
            search: buildSupportInboxSearch({ navFilter: 'inbox', selectedMailboxId: id, statusFilter: 'all', searchQuery }),
          });
        }}
        onCustomViewSelect={selectSupportView}
        onCreateCustomView={() => openCustomViewEditor(workspaceId)}
        onEditCustomView={(view) => openCustomViewEditor(workspaceId, view)}
        onDeleteCustomView={(view) => {
          if (!window.confirm(`Delete "${view.name}"?`)) return;
          deleteSupportInboxView.mutate(view.id);
        }}
        onCreateMailbox={() => { setEditMailboxId(null); setTeamInboxDialogOpen(true); }}
        onEditMailbox={(id) => { setEditMailboxId(id); setTeamInboxDialogOpen(true); }}
        onArchiveMailbox={(id) => {
          const box = inboxScopes?.mailboxes.find(item => item.id === id);
          if (box) setArchiveTarget(box);
        }}
        onNavigate={(to) => navigate({ to })}
      />
      {archiveTarget && (
        <ArchiveInboxDialog workspaceId={workspaceId} mailbox={archiveTarget}
          pending={archiveMailbox.isPending} onClose={() => setArchiveTarget(null)}
          onArchive={() => archiveMailbox.mutate(archiveTarget.id, { onSuccess: () => setArchiveTarget(null) })} />
      )}
    </>
  );
}

/**
 * SupportViewEditor creates and edits custom inbox views. Render it next to
 * the sidebar, not inside it: the web sidebar remounts when the window
 * crosses the mobile breakpoint, which would discard an unsaved draft.
 */
export function SupportViewEditor({ workspaceId, wsSlug, canManageSettings, enabled = true }: SupportSidebarProps) {
  const editor = useSupportInboxStore((state) => state.customViewEditor);
  const closeEditor = useSupportInboxStore((state) => state.closeCustomViewEditor);
  const selectSupportView = useSelectSupportView(wsSlug);
  // An editor opened in another workspace is dropped, never saved here.
  const staleEditor = !!editor && editor.workspaceId !== workspaceId;
  useEffect(() => {
    if (staleEditor) closeEditor();
  }, [staleEditor, closeEditor]);
  const open = enabled && !!editor && !staleEditor;
  const editingCustomView = open ? editor.view : null;
  const { data: inboxScopes } = useInboxScopes(workspaceId, open);
  const { data: tags = [] } = useSupportTags(open ? workspaceId : '');
  const { data: slaPolicies } = useSLAPolicies(workspaceId, open);
  const { requestTypes } = useRequestTypes(workspaceId, open);
  const updateSupportInboxView = useUpdateSupportInboxView(workspaceId);
  const createSupportInboxView = useCreateSupportInboxView(workspaceId);

  if (!open) return null;

  return (
    <SupportViewEditDialog
      key={editingCustomView?.id ?? 'create'}
      view={editingCustomView ?? undefined}
      canManageSettings={canManageSettings}
      tags={tags}
      mailboxes={inboxScopes?.mailboxes ?? []}
      slaEnabled={slaPolicies?.some((policy) => policy.enabled) ?? true}
      requestTypes={requestTypes}
      isPending={editingCustomView ? updateSupportInboxView.isPending : createSupportInboxView.isPending}
      onClose={closeEditor}
      onSave={(values) => {
        if (editingCustomView) {
          updateSupportInboxView.mutate({ id: editingCustomView.id, ...values }, {
            onSuccess: closeEditor,
          });
        } else {
          createSupportInboxView.mutate({ ...values, is_shared: values.is_shared ?? false }, {
            onSuccess: (view) => { closeEditor(); selectSupportView(view); },
          });
        }
      }}
    />
  );
}
