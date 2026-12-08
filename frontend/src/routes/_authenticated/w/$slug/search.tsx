import { createFileRoute } from '@tanstack/react-router';
import { WorkspaceSearchPage, type WorkspaceSearchRouteSearch } from '@/pages/search/WorkspaceSearchPage';

export const Route = createFileRoute('/_authenticated/w/$slug/search')({
  component: WorkspaceSearchRoute,
  // Support filters (statuses, tag_ids, …) ride along as extra params for the embedded support search.
  validateSearch: (search: Record<string, unknown>): WorkspaceSearchRouteSearch => search,
});

function WorkspaceSearchRoute() {
  return (
    <div className="h-full overflow-hidden">
      <WorkspaceSearchPage />
    </div>
  );
}
