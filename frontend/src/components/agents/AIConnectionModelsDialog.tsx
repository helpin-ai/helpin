import { useLayoutEffect, useRef, useState } from "react";
import { toast } from "sonner";
import {
  useConnectionModels,
  useRefreshConnectionModels,
} from "@/hooks/queries/useAIConnections";
import {
  useAIProfiles,
  useAISettings,
  type useEnableAIModel,
  type useSetAIModelVisibility,
} from "@/hooks/queries/useAIProfiles";
import type {
  AIConnection,
  DiscoveredAIModel,
} from "@/lib/services/aiConnectionService";
import type { AIProfile } from "@/lib/services/aiProfileService";
import { catalogLabel, chatGPTAccountLabel, modelCatalogFor, connectionDisplayName, discoveredModelLabel } from "@/lib/aiProviders";
import {
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Button } from "@/components/ui/button";
import { QuietIconAction, QuietPrimaryAction, QuietSearchInput, QuietUnderlineInput } from "@/components/design-system/quiet";
import { QuickTooltip } from "@/components/ui/quick-tooltip";
import { ArrowLeft01Icon, ArrowReloadHorizontalIcon } from "@/lib/icons";
import { ProviderIcon } from "./ProviderIcon";
import { AISetupHelp } from "./AISetupHelp";
import { AIModelNewBadge } from "./AIModelNewBadge";
import { AIConfiguredModelRow } from "./AIConfiguredModelRow";
import { AIProfileEditor } from "./AIProfileEditor";
import { AIConnectionPolicyNotice } from "./AIConnectionPolicyNotice";

export function AIConnectionModelsPanel({
  workspaceId,
  connection,
  connections,
  canManage,
  save,
  visibility,
  onRemove,
  onBack,
  onClose,
}: {
  workspaceId: string;
  connection: AIConnection;
  connections: AIConnection[];
  canManage: boolean;
  save: ReturnType<typeof useEnableAIModel>;
  visibility: ReturnType<typeof useSetAIModelVisibility>;
  onRemove: (profile: AIProfile) => void;
  onBack: () => void;
  onClose: () => void;
}) {
  const [search, setSearch] = useState("");
  const [custom, setCustom] = useState("");
  const [editing, setEditing] = useState<AIProfile | null>(null);
  const liveDiscovery =
    connection.funding !== "managed" &&
    ["openai", "anthropic", "openrouter", "openai_chatgpt"].includes(connection.provider);
  const canRefresh = canManage && liveDiscovery && connection.status === "connected";
  const profiles = useAIProfiles(workspaceId);
  const discovered = useConnectionModels(workspaceId, connection.id, true, {
    refreshOnOpen: canRefresh,
  });
  const refresh = useRefreshConnectionModels(workspaceId, connection.id);
  const settings = useAISettings(workspaceId);
  const busy = save.isPending || visibility.isPending;
  const existing = (profiles.data ?? []).filter(
    (p) => p.primary.connection_id === connection.id,
  );
  const known = new Set(existing.map((p) => p.primary.model.model));
  const available: DiscoveredAIModel[] =
    discovered.data?.source === "catalog" && connection.funding !== "managed"
      ? [
          ...new Map(
            [
              ...modelCatalogFor(connection.provider).flatMap((group) =>
                group.models.map((m) => ({
                  id: m.selectionModel,
                  name: m.label,
                })),
              ),
              ...discovered.data.models,
            ].map((m) => [m.id, m]),
          ).values(),
        ]
      : (discovered.data?.models ?? []).map((model) => ({
          ...model,
          name: discoveredModelLabel(connection.provider, model),
        }));
  const availableIDs = new Set(available.map((m) => m.id));
  const query = search.trim().toLowerCase();
  const matches = (name: string, id: string) =>
    `${name} ${id}`.toLowerCase().includes(query);
  const savedRows = existing.filter((p) =>
    matches(p.name, p.primary.model.model),
  );
  const newRows = available.filter(
    (m) => !known.has(m.id) && matches(m.name, m.id),
  );
  const [recentCutoff] = useState(() => Date.now() - 7 * 24 * 60 * 60 * 1000);
  const recentDiscoveries = new Map(
    available.flatMap((model) => {
      const discoveredAt = Date.parse(model.discovered_at ?? "");
      return discoveredAt > recentCutoff ? [[model.id, discoveredAt] as const] : [];
    }),
  );
  const rows = [
    ...savedRows.map((profile) => ({ id: profile.primary.model.model, profile, model: null })),
    ...newRows.map((model) => ({ id: model.id, profile: null, model })),
  ].sort((a, b) => (recentDiscoveries.get(b.id) ?? 0) - (recentDiscoveries.get(a.id) ?? 0));
  const listRef = useRef<HTMLDivElement>(null);
  const searchBar = useRef<HTMLDivElement>(null);
  const [showSearch, setShowSearch] = useState(false);
  useLayoutEffect(() => {
    const list = listRef.current;
    if (!list || search) return;
    const measure = () => {
      // Include the space the search bar would release if we hid it.
      const available = list.clientHeight + (searchBar.current?.offsetHeight ?? 0);
      setShowSearch(list.scrollHeight > available + 1);
    };
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(list);
    return () => observer.disconnect();
  }, [rows.length, search, showSearch]);
  const editable = canManage && !profiles.isPending && !profiles.isError;
  const canEnable =
    editable &&
    connection.status === "connected" &&
    connection.policy?.allowed !== false;

  async function refreshList() {
    if (!canRefresh) {
      await discovered.refetch();
      return;
    }
    try {
      await refresh.mutateAsync();
    } catch {
      toast.error("Could not refresh models.");
    }
  }

  async function enable(model: DiscoveredAIModel) {
    try {
      await save.mutateAsync({
        connection_id: connection.id,
        model: model.id,
        name: model.name,
      });
      setCustom("");
    } catch (error) {
      toast.error(
        error instanceof Error ? error.message : "Could not enable model.",
      );
    }
  }
  async function toggle(profile: AIProfile, shown: boolean) {
    try {
      await visibility.mutateAsync({ profile, hidden: !shown });
    } catch (error) {
      toast.error(
        error instanceof Error ? error.message : "Could not update visibility.",
      );
    }
  }
  const account = chatGPTAccountLabel(connection);
  const customID = custom.trim();
  const customExists = known.has(customID);

  return (
    <>
      <DialogHeader className="shrink-0 px-6 py-4 text-left">
        <div className="flex items-center gap-2 pr-8">
          <QuietIconAction aria-label="Back to connections" disabled={busy} onClick={onBack}>
            <ArrowLeft01Icon className="size-4" />
          </QuietIconAction>
          <ProviderIcon provider={connection.provider} className="size-5 shrink-0" />
          <div className="min-w-0 flex-1">
            <DialogTitle className="truncate leading-6">{connectionDisplayName(connection)}</DialogTitle>
            {account && <p className="truncate text-xs text-muted-foreground">{account}</p>}
          </div>
          {canManage && liveDiscovery && (
            <QuickTooltip label="Check for new models">
              <QuietIconAction
                aria-label="Refresh models"
                disabled={refresh.isPending || discovered.isFetching || !canRefresh}
                onClick={() => void refreshList()}
              >
                <ArrowReloadHorizontalIcon
                  className={refresh.isPending || discovered.isFetching ? "size-4 animate-spin" : "size-4"}
                />
              </QuietIconAction>
            </QuickTooltip>
          )}
        </div>
      </DialogHeader>
      {showSearch && (
        <div ref={searchBar} className="shrink-0 px-6 pb-3">
          <QuietSearchInput
            aria-label="Search models"
            placeholder="Search models…"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
          />
        </div>
      )}
      <div ref={listRef} role="region" aria-label="Models" className="min-h-0 overflow-y-auto border-t px-6" style={{ height: search ? "85dvh" : undefined }}>
        <AIConnectionPolicyNotice policy={connection.policy} inModelChooser />
        {(discovered.data?.warning || discovered.isError) && (
          <p
            role="status"
            className="py-3 text-xs text-amber-700 dark:text-amber-400"
          >
            {discovered.data?.warning ?? "Could not load available models."}{" "}
            <button
              className="underline"
              disabled={refresh.isPending || discovered.isFetching}
              onClick={() => void refreshList()}
            >
              Retry
            </button>
          </p>
        )}
        {profiles.isError ? (
          <p role="alert" className="py-4 text-sm">
            Could not load saved models.{" "}
            <button
              className="underline"
              onClick={() => void profiles.refetch()}
            >
              Retry
            </button>
          </p>
        ) : profiles.isPending ? (
          <p role="status" className="py-4 text-sm text-muted-foreground">
            Loading saved models…
          </p>
        ) : (
          <>
            {rows.map(({ id: modelID, profile, model }) => {
              const isNew = recentDiscoveries.has(modelID);
              if (profile) {
                const isDefault =
                  (settings.data?.personal_default_profile_id || settings.data?.default_profile_id) === profile.id;
                const notListed =
                  discovered.data?.source === "provider" &&
                  !discovered.data.stale &&
                  !availableIDs.has(modelID);
                return (
                  <AIConfiguredModelRow
                    key={profile.id}
                    profile={profile}
                    isDefault={isDefault}
                    notListed={notListed}
                    isNew={isNew}
                    editable={editable}
                    busy={busy}
                    onEdit={() => setEditing(profile)}
                    onRemove={() => onRemove(profile)}
                    onVisibility={(shown) => void toggle(profile, shown)}
                  />
                );
              }
              return (
                <div
                  key={model.id}
                  className="flex items-center gap-3 border-b py-3 last:border-0"
                >
                  <div className="flex min-w-0 flex-1 items-center gap-2">
                    <p className="truncate text-sm">{model.name}</p>
                    {isNew && <AIModelNewBadge />}
                  </div>
                  <Button variant="outline" size="sm" aria-label={`Add ${model.name}`}
                    disabled={!canEnable || busy} onClick={() => void enable(model)}>Add</Button>
                </div>
              );
            })}
            {discovered.isPending && (
              <p
                role="status"
                className="py-4 text-sm text-muted-foreground"
              >
                Finding models…
              </p>
            )}
            {!discovered.isPending &&
              savedRows.length + newRows.length === 0 && (
                <p className="py-6 text-center text-sm text-muted-foreground">
                  {query ? "No matching models." : "No models listed yet."}
                </p>
              )}
          </>
        )}
      </div>
      {settings.isError && connection.scope === "workspace" && (
        <p className="px-6 pt-3 text-xs text-destructive">
          Could not load the workspace default.{" "}
          <button
            className="underline"
            onClick={() => void settings.refetch()}
          >
            Retry
          </button>
        </p>
      )}
      {canManage && connection.funding !== "managed" && (
        <details className="shrink-0 border-t px-6 py-4">
          <summary className="cursor-pointer text-sm text-muted-foreground">
            Add a model by ID
          </summary>
          <form
            className="mt-3 flex min-w-0 items-center gap-2"
            onSubmit={(e) => {
              e.preventDefault();
              if (customID && !customExists && canEnable && !busy)
                void enable({
                  id: customID,
                  name:
                    catalogLabel(connection.provider, customID) ??
                    customID,
                });
            }}
          >
            <QuietUnderlineInput
              aria-label="Model ID"
              placeholder="Exact model ID"
              maxLength={200}
              value={custom}
              onChange={(e) => setCustom(e.target.value)}
            />
            <AISetupHelp
              label="About custom model IDs"
              description="Use the exact ID of a model available to this account."
            />
            <Button
              size="sm"
              disabled={!customID || customExists || !canEnable || busy}
            >
              {customExists ? "Already added" : "Add"}
            </Button>
          </form>
        </details>
      )}
      {!canManage && (
        <span className="flex items-center gap-1 border-t px-6 py-4 text-xs text-muted-foreground">
          Managed by your workspace admins
          <AISetupHelp
            label="About available models"
            description="Ask an administrator to change shared model visibility. You can manage your own personal connections in Settings."
          />
        </span>
      )}
      <div className="flex shrink-0 justify-end border-t px-6 py-3">
        <QuietPrimaryAction disabled={busy} onClick={onClose}>Done</QuietPrimaryAction>
      </div>
      {editing && (
        <AIProfileEditor
          workspaceId={workspaceId}
          scope={editing.scope}
          profile={editing}
          connections={connections}
          onClose={() => setEditing(null)}
        />
      )}
    </>
  );
}
