import { TeamLabel } from '@/components/workspace/TeamLabel';
import { useCallback, useEffect, useState } from 'react';
import { useNavigate } from '@tanstack/react-router';
import { gitService } from '@/lib/services/gitService';
import { useWorkspaceStore } from '@/stores/workspaceStore';
import type { TeamRepoDefault, WorkspaceTeam } from '@/lib/types';
import type { GitRepository } from '@/lib/pmTypes';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { SettingsGroup } from '@/components/settings/SettingsSection';
import { GitBranchIcon, GitPullRequestIcon } from '@/lib/icons';

export function ProjectDeliveryTab({ workspaceId, editable, teams = [], teamRepoDefaults = [] }: {
  workspaceId: string;
  editable: boolean;
  teams?: WorkspaceTeam[];
  teamRepoDefaults?: TeamRepoDefault[];
}) {
  const navigate = useNavigate();
  const workspaceSlug = useWorkspaceStore((state) => state.currentWorkspace?.slug);
  const [repositories, setRepositories] = useState<GitRepository[]>([]);

  const loadRepositories = useCallback(async () => {
    const { data } = await gitService.listRepositories(workspaceId);
    setRepositories(data ?? []);
  }, [workspaceId]);

  useEffect(() => {
    void loadRepositories();
  }, [loadRepositories]);

  const selectedRepositories = repositories.filter((repo) => repo.selected && repo.active && !repo.archived);

  return (
    <div className="space-y-4">
      <SettingsGroup title="Repository source" icon={GitPullRequestIcon}
        description="Project delivery uses repositories from the shared workspace catalog."
        action={workspaceSlug ? (
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={() => void navigate({ to: '/w/$slug/settings/repositories', params: { slug: workspaceSlug } })}
          >
            {selectedRepositories.length > 0 ? 'Manage repositories' : 'Add repositories'}
          </Button>
        ) : null} bodyClassName="py-4">
        {selectedRepositories.length > 0 ? (
          <div className="flex flex-wrap gap-2">
            {selectedRepositories.slice(0, 8).map((repo) => (
              <Badge key={repo.id} variant="outline" className="max-w-full truncate">
                {repo.full_name}
              </Badge>
            ))}
            {selectedRepositories.length > 8 ? (
              <Badge variant="secondary">+{selectedRepositories.length - 8} more</Badge>
            ) : null}
          </div>
        ) : (
          <div className="px-4 py-5 text-center text-sm text-muted-foreground">
            No repositories are available for delivery yet. Add repositories to this workspace before configuring team defaults.
          </div>
        )}
      </SettingsGroup>

      <SettingsGroup title="Team delivery defaults" icon={GitBranchIcon}
        description="Each team can pin a default repository, base branch, and branch template for new tasks. Task-level overrides still take precedence." bodyClassName="p-0">
        {teams.length === 0 ? (
          <div className="px-4 py-5 text-center text-sm text-muted-foreground">
            No teams in this workspace yet. Create a team in Workspace Settings - Teams to assign delivery defaults.
          </div>
        ) : (
          <ul className="divide-y divide-quiet-divider-light">
            {teams.map((team) => {
              const teamDefault = teamRepoDefaults.find((entry) => entry.team_id === team.id);
              const repo = teamDefault
                ? repositories.find((entry) => entry.id === teamDefault.repository_id)
                : null;
              const meta = teamDefault
                ? `${repo?.full_name ?? 'Repository selected'} · base ${teamDefault.base_branch}`
                : 'Not configured';
              return (
                <li key={team.id} className="flex flex-wrap items-center justify-between gap-3 px-4 py-3">
                  <div className="min-w-0">
                    <p className="truncate text-sm font-medium"><TeamLabel team={team} /></p>
                    <p className="truncate text-xs text-muted-foreground">{meta}</p>
                  </div>
                  <div className="flex shrink-0 items-center gap-2">
                    {teamDefault ? (
                      <Badge variant="outline" className="border-emerald-500/40 bg-emerald-500/10 text-[10px] uppercase tracking-wide text-emerald-700 dark:text-emerald-400">
                        Configured
                      </Badge>
                    ) : null}
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      disabled={!editable || !workspaceSlug}
                      onClick={() => {
                        if (!workspaceSlug) return;
                        void navigate({
                          to: '/w/$slug/settings/teams',
                          params: { slug: workspaceSlug },
                          search: { team: team.id, section: 'delivery' },
                        });
                      }}
                    >
                      {teamDefault ? 'Edit' : 'Configure'}
                    </Button>
                  </div>
                </li>
              );
            })}
          </ul>
        )}
      </SettingsGroup>
    </div>
  );
}
