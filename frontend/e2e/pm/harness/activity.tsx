import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { createRoot } from 'react-dom/client';
import { TaskUpdatesView } from '@/components/pm/task-detail/TaskUpdatesView';
import { EpicUpdatesView } from '@/components/pm/epic-detail/EpicUpdatesView';
import { TooltipProvider } from '@/components/ui/tooltip';
import '@/index.css';

const params = new URLSearchParams(location.search);
document.documentElement.classList.toggle('dark', params.get('theme') === 'dark');
const stamp = '2026-09-10T12:00:00Z';
const actor = { id: 'morgan', full_name: 'Morgan Lee', email: 'morgan@example.com', created_at: stamp, updated_at: stamp };
const epicChange = {
  activity: {
    id: 'state', workspace_id: 'ws', entity_type: 'epic', entity_id: 'launch', action: 'updated', field_name: 'epic_state_id',
    old_value: 'state-1', new_value: 'state-2', metadata: { old_label: 'Planning', new_label: 'In progress' }, created_at: stamp,
  },
  actor,
};
const shared = { workspaceId: 'ws', comments: [], members: [], teams: [], onCommentsChange: () => {} };
const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
createRoot(document.getElementById('root')!).render(
  <QueryClientProvider client={client}><TooltipProvider>
    <div className="mx-auto max-w-xl bg-background p-4 text-foreground">
      {params.get('entity') === 'epic'
        ? <EpicUpdatesView {...shared} epicId="launch" activity={[epicChange]} activityLoading={false} commentsLoading={false}
            activityError={false} hasEarlier={false} loadingEarlier={false} onLoadEarlier={() => {}} onRetry={() => {}} />
        : <TaskUpdatesView {...shared} taskId="launch" onOpenDelivery={() => {}} />}
    </div>
  </TooltipProvider></QueryClientProvider>,
);
