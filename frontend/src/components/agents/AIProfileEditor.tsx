import { useId, useState } from "react";
import { toast } from "sonner";
import { AIRouteFields } from "./AIRouteFields";
import { AISetupHelp } from "./AISetupHelp";
import { useSaveAIProfile } from "@/hooks/queries/useAIProfiles";
import type { AIConnection } from "@/lib/services/aiConnectionService";
import type { AIProfile, AIProfileRoute } from "@/lib/services/aiProfileService";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import { QuietPrimaryAction, QuietTextAction, QuietUnderlineInput } from "@/components/design-system/quiet";

const emptyRoute = (): AIProfileRoute => ({
  connection_id: "",
  model: { provider: "", model: "", controls: {} },
});

export function AIProfileEditor({
  workspaceId,
  scope,
  profile,
  connections,
  onClose,
}: {
  workspaceId: string;
  scope: "personal" | "workspace";
  profile?: AIProfile;
  connections: AIConnection[];
  onClose: () => void;
}) {
  const id = useId();
  const [name, setName] = useState(profile?.name ?? "");
  const [primary, setPrimary] = useState(profile?.primary ?? emptyRoute());
  const [fallback, setFallback] = useState<AIProfileRoute | null>(profile?.fallback ?? null);
  const save = useSaveAIProfile(workspaceId);

  // Primaries stay in scope. Preserve existing authorized shared fallbacks
  // on personal configurations without offering other members' connections.
  const scoped = connections.filter((connection) => connection.scope === scope);
  const fallbackOptions = connections.filter(
    (connection) => connection.id !== primary.connection_id && (connection.scope === scope || connection.id === profile?.fallback?.connection_id),
  );

  function validate(): string | null {
    if (profile?.agent_grant_id && (primary.connection_id !== profile.primary.connection_id || primary.model.model !== profile.primary.model.model)) {
      return "Make this model personal before changing its subscription or model.";
    }
    if (!name.trim()) return "Name is required";
    if (!primary.connection_id) return "Choose a primary connection";
    if (!primary.model.model.trim()) return "Enter a primary model";
    if (fallback) {
      if (!fallback.connection_id) return "Choose a fallback connection";
      if (!fallback.model.model.trim()) return "Enter a fallback model";
      if (fallback.connection_id === primary.connection_id)
        return "The fallback must use a different connection";
    }
    return null;
  }

  async function submit() {
    const problem = validate();
    if (problem) {
      toast.error(problem);
      return;
    }
    try {
      await save.mutateAsync({
        value: { name: name.trim(), scope, primary, fallback, revision: profile?.revision },
        id: profile?.id,
      });
      toast.success(profile ? "Model settings updated" : "Model added");
      onClose();
    } catch (error) {
      const message = error instanceof Error ? error.message : "Could not save model settings.";
      toast.error(
        message.toLowerCase().includes("revision")
          ? "This model configuration changed elsewhere. Close and reopen it to edit the latest version."
          : message,
      );
    }
  }

  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !save.isPending) onClose();
      }}
    >
      <DialogContent variant="flush" className="max-h-[88dvh] grid-rows-[auto_minmax(0,1fr)_auto] overflow-hidden sm:max-w-lg" onOpenAutoFocus={(event) => {
        const nameField = document.getElementById(`${id}-name`);
        if (nameField) { event.preventDefault(); nameField.focus(); }
      }}>
        <DialogHeader className="border-b border-border/60 py-4 pr-14 pl-6 text-left">
          <DialogTitle creation={!profile} className="truncate leading-6">{profile ? `Edit “${profile.name}”` : "Add model"}</DialogTitle>
          <div className="flex items-center gap-1">
            <DialogDescription>{profile?.agent_grant_id ? "Shared through your ChatGPT subscription" : scope === "personal" ? "Only you can use this model" : "Shared with your workspace"}</DialogDescription>
            <AISetupHelp label="About this model" description={profile?.agent_grant_id ? "Make this model personal to change its subscription or model." : scope === "personal" ? "Use this model in your chats and manual runs." : "Changes apply to new chats and automation runs."} />
          </div>
        </DialogHeader>

        <form
          id={`${id}-form`}
          className="min-h-0 min-w-0 space-y-5 overflow-y-auto px-6 py-5"
          onSubmit={(event) => {
            event.preventDefault();
            void submit();
          }}
        >
          <div className="space-y-1.5">
            <Label htmlFor={`${id}-name`}>Display name</Label>
            <QuietUnderlineInput
              id={`${id}-name`}
              value={name}
              onChange={(event) => setName(event.target.value)}
              maxLength={100}
              placeholder="e.g. Everyday tasks"
              disabled={save.isPending}
            />
          </div>

          <section>
            {fallback && <h3 className="mb-3 text-sm font-medium">Primary model</h3>}
            <AIRouteFields
              workspaceId={workspaceId}
              route={primary}
              onChange={setPrimary}
              connections={scoped}
              disabled={save.isPending}
              emptyHint={
                scope === "personal"
                  ? "Add a personal connection before adding a model."
                  : "Add a shared connection before adding a model."
              }
            />
          </section>

          <section>
            <div className="mb-3 flex items-center gap-1">
              {fallback && <h3 className="text-sm font-medium">Fallback model</h3>}
              {!fallback && <Button type="button" size="sm" variant="ghost" className="h-auto p-0 text-sm" disabled={save.isPending} onClick={() => setFallback(emptyRoute())}>Add fallback</Button>}
              <AISetupHelp label="About fallback" description="Optional. Uses a different connection only if the primary is unavailable before a run starts. An accepted run keeps its selected model and connection." />
              {fallback && <Button type="button" size="sm" variant="ghost" className="ml-auto h-auto p-0 text-xs" disabled={save.isPending} onClick={() => setFallback(null)}>Remove fallback</Button>}
            </div>
            {fallback &&
              (primary.connection_id ? (
                <AIRouteFields
                  workspaceId={workspaceId}
                  route={fallback}
                  onChange={setFallback}
                  connections={fallbackOptions}
                  disabled={save.isPending}
                  emptyHint="Add a second connection in this scope to use a fallback."
                />
              ) : (
                <p className="text-xs text-muted-foreground">Choose a primary connection first.</p>
              ))}
          </section>

        </form>

        <DialogFooter className="gap-4 border-t border-border/60 px-6 py-3">
          <QuietTextAction type="button" onClick={onClose} disabled={save.isPending}>
            Cancel
          </QuietTextAction>
          <QuietPrimaryAction type="submit" form={`${id}-form`} disabled={save.isPending}>
            {save.isPending ? "Saving…" : profile ? "Save changes" : "Add model"}
          </QuietPrimaryAction>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
