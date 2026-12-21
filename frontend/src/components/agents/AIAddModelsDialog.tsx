import { useCallback, useState } from "react";
import { useEnableAIModel, useSetAIModelVisibility } from "@/hooks/queries/useAIProfiles";
import type { AIProfile } from "@/lib/services/aiProfileService";
import { cn } from "@/lib/utils";
import { AIConnectionForm, type AIConnectionDialogMode } from "./AIConnectionDialog";
import { AIConnectionModelsPanel } from "./AIConnectionModelsDialog";
import { QuietIconAction } from "@/components/design-system/quiet";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import {
  PROVIDER_ORDER,
  providerMeta,
  connectionDisplayName,
  chatGPTAccountLabel,
} from "@/lib/aiProviders";
import type {
  AIConnection,
  AIConnectionModel,
} from "@/lib/services/aiConnectionService";
import { ProviderIcon } from "./ProviderIcon";
import { AIConnectionStatusBadge } from "./AIConnectionStatusBadge";
import { ArrowLeft01Icon, ArrowRight01Icon, MoreHorizontalIcon, PlusSignIcon } from "@/lib/icons";

type Step =
  | { kind: "connections" }
  | { kind: "providers" }
  | { kind: "models"; connection: AIConnection }
  | AIConnectionDialogMode;

export function AIAddModelsDialog({
  workspaceId,
  connections,
  models,
  canManageWorkspace,
  initialReconnect,
  onClose,
  onRemove,
  onDisconnect,
}: {
  workspaceId: string;
  connections: AIConnection[];
  models: AIConnectionModel[];
  canManageWorkspace: boolean;
  initialReconnect?: AIConnection;
  onClose: () => void;
  onRemove: (profile: AIProfile) => void;
  onDisconnect: (connection: AIConnection) => void;
}) {
  const [{ step, direction, returnTo }, setNavigation] = useState<{
    step: Step;
    direction?: "forward" | "back";
    returnTo?: string;
  }>({
    step: initialReconnect
      ? { kind: "reconnect", connection: initialReconnect }
      : { kind: connections.length ? "connections" : "providers" },
  });
  const forward = (step: Step) => setNavigation({ step, direction: "forward" });
  const back = (step: Step, returnTo?: string) => setNavigation({ step, direction: "back", returnTo });
  const save = useEnableAIModel(workspaceId);
  const visibility = useSetAIModelVisibility(workspaceId);
  const selected = step.kind === "models"
    ? connections.find((c) => c.id === step.connection.id) ?? step.connection
    : null;

  // Keep the dialog and focus trap mounted. Only the current step is interactive.
  const [height, setHeight] = useState<number>();
  const measureStep = useCallback((panel: HTMLDivElement | null) => {
    if (!panel) return;
    const measure = () => setHeight(panel.offsetHeight || undefined);
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(panel);
    if (direction) {
      const previous = Array.from(panel.querySelectorAll<HTMLElement>("[data-entry]"))
        .find((entry) => entry.dataset.entry === returnTo);
      (previous ?? panel.querySelector<HTMLElement>("button:not(:disabled)"))?.focus();
    }
    return () => observer.disconnect();
  }, [direction, returnTo]);

  const providers = PROVIDER_ORDER.filter(
    (key) =>
      key === "openai_compatible" ||
      models.some((m) => m.provider === key) ||
      connections.some((c) => c.provider === key),
  );

  function connectionRow(connection: AIConnection) {
    const managed = connection.funding === "managed";
    const editable = connection.scope === "personal" || canManageWorkspace;
    const repair = editable && !managed && connection.status !== "connected";
    const action = repair
      ? connection.status === "pending"
        ? "Continue login"
        : "Reconnect"
      : editable && connection.status === "connected"
        ? "Choose models"
        : "View models";
    const name = connectionDisplayName(connection);
    const detail = chatGPTAccountLabel(connection);
    return (
      <div
        key={connection.id}
        className="flex items-center border-b last:border-b-0"
      >
        <button
          type="button"
          data-entry={connection.id}
          aria-label={repair ? action + " for " + name : "Models for " + name}
          aria-description={detail}
          className="grid min-w-0 flex-1 grid-cols-[minmax(0,1fr)_auto] items-center gap-x-2 gap-y-1 rounded-md px-2 py-3 text-left outline-none hover:bg-quiet-hover focus-visible:bg-quiet-hover focus-visible:ring-2 focus-visible:ring-quiet-field sm:grid-cols-[minmax(0,1fr)_auto_auto]"
          onClick={() =>
            forward(repair ? { kind: "reconnect", connection } : { kind: "models", connection })
          }
        >
          <span className="flex min-w-0 items-center gap-2">
            <ProviderIcon
              provider={connection.provider}
              className="size-5 shrink-0"
            />
            <span className="min-w-0">
              <span className="block truncate text-sm font-medium" title={name}>
                {name}
              </span>
              {detail && (
                <span className="block text-xs text-muted-foreground">
                  {detail}
                </span>
              )}
            </span>
          </span>
          <AIConnectionStatusBadge
            status={connection.status}
            verificationError={connection.last_verification_error}
            className="col-start-1 row-start-2 justify-self-start sm:col-auto sm:row-auto"
          />
          <span className="col-start-2 row-start-1 flex items-center justify-end gap-1 whitespace-nowrap text-sm sm:col-auto sm:row-auto">
            <span className={repair ? undefined : "sr-only"}>{action}</span>
            <ArrowRight01Icon className="size-4 text-muted-foreground" />
          </span>
        </button>
        <div className="w-8 shrink-0">
          {editable && !managed && connection.status !== "disconnected" && (
            <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <QuietIconAction
                  aria-label={`Connection actions for ${name}`}
                >
                  <MoreHorizontalIcon className="size-4" />
                </QuietIconAction>
              </DropdownMenuTrigger>
              <DropdownMenuContent align="end">
                {connection.status === "connected" && connection.endpoint?.auth_mode !== "none" && (
                  <DropdownMenuItem onSelect={() => forward({ kind: "reconnect", connection })}>
                    {connection.provider === "openai_chatgpt" ? "Reconnect" : "Replace API key"}
                  </DropdownMenuItem>
                )}
                <DropdownMenuItem
                  variant="destructive"
                  onSelect={() => onDisconnect(connection)}
                >
                  Disconnect
                </DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
          )}
        </div>
      </div>
    );
  }

  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !save.isPending && !visibility.isPending) onClose();
      }}
    >
      <DialogContent variant="flush" aria-describedby={undefined} className="block overflow-hidden sm:max-w-xl">
        <div className="motion-safe:transition-[height] motion-safe:duration-200 motion-safe:ease-out" style={{ height }}>
          <div
            key={step.kind}
            ref={measureStep}
            className={cn(
              "flex max-h-[85dvh] flex-col overflow-y-auto",
              direction && "motion-safe:animate-in motion-safe:fade-in motion-safe:duration-200 motion-safe:ease-out",
              direction === "forward" && "motion-safe:slide-in-from-right-5",
              direction === "back" && "motion-safe:slide-in-from-left-5",
            )}
          >
            {step.kind === "connections" && (
              <div className="space-y-4 p-6">
                <DialogHeader className="mb-6 text-left">
                  <DialogTitle creation>Add models</DialogTitle>
                </DialogHeader>
                {[true, false].map((managed) => {
                  const group = connections.filter(
                    (c) => (c.funding === "managed") === managed,
                  );
                  return (
                    group.length > 0 && (
                      <section key={String(managed)}>
                        <h3 className="px-2 py-1.5 text-xs font-medium text-muted-foreground">
                          {managed ? "Helpin-managed" : "Your connections"}
                        </h3>
                        {group.map(connectionRow)}
                      </section>
                    )
                  );
                })}
                <Button variant="outline" size="sm" data-entry="providers" onClick={() => forward({ kind: "providers" })}>
                  <PlusSignIcon className="size-4" />
                  Connect a provider
                </Button>
              </div>
            )}
            {step.kind === "providers" && (
              <div className="space-y-4 p-6">
                <DialogHeader className="mb-6 flex-row items-center gap-2 pr-8 text-left">
                  {!!connections.length && (
                    <QuietIconAction aria-label="Back to connections" onClick={() => back({ kind: "connections" }, "providers")}>
                      <ArrowLeft01Icon className="size-4" />
                    </QuietIconAction>
                  )}
                  <DialogTitle>Connect a provider</DialogTitle>
                </DialogHeader>
                <div className="divide-y">
                  {providers.map((provider) => (
                    <button
                      type="button"
                      key={provider}
                      data-entry={provider}
                      className="flex w-full items-center gap-3 rounded-md px-2 py-3 text-left outline-none hover:bg-quiet-hover focus-visible:bg-quiet-hover focus-visible:ring-2 focus-visible:ring-quiet-field"
                      onClick={() => forward({ kind: "add", provider })}
                    >
                      <ProviderIcon provider={provider} className="size-5" />
                      {provider === "openai_compatible" ? "Custom endpoint" : providerMeta[provider].label}
                      <ArrowRight01Icon className="ml-auto size-4 text-muted-foreground" />
                    </button>
                  ))}
                </div>
              </div>
            )}
            {(step.kind === "add" || step.kind === "reconnect") && (
              <AIConnectionForm
                workspaceId={workspaceId}
                scope={step.kind === "reconnect" ? step.connection.scope : "personal"}
                canChooseScope={canManageWorkspace}
                mode={step}
                models={models}
                onOpenChange={(open) => { if (!open) onClose(); }}
                onBack={() => step.kind === "reconnect"
                  ? back({ kind: "connections" }, step.connection.id)
                  : back({ kind: "providers" }, step.provider)}
                onConnected={(connection) => forward({ kind: "models", connection })}
              />
            )}
            {selected && (
              <AIConnectionModelsPanel
                workspaceId={workspaceId}
                connection={selected}
                connections={connections}
                canManage={selected.scope === "personal" || canManageWorkspace}
                save={save}
                visibility={visibility}
                onRemove={onRemove}
                onBack={() => back({ kind: "connections" }, selected.id)}
                onClose={onClose}
              />
            )}
          </div>
        </div>
      </DialogContent>
    </Dialog>
  );
}
