import { WorkflowSequence } from "@/components/settings/WorkflowSequence";
import { SettingsChevron } from "@/components/settings/SettingsSection";
import { settingsDisclosureHeader, settingsDisclosurePanel, restoreSettingsTitle } from "@/components/settings/settingsStyles";
import { cn } from "@/lib/utils";
import { useState } from "react";
import { toast } from "sonner";
import {
  QuietEmptyState,
  QuietPrimaryAction,
  QuietTextAction,
  QuietStatusText,
} from "@/components/design-system/quiet";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Skeleton } from "@/components/ui/skeleton";
import {
  useCreatePipeline,
  useDeletePipeline,
  usePermissions,
  usePipelines,
  useUpdatePipeline,
  useWorkspaceAccess,
} from "@/hooks/queries";
import { PlusSignIcon } from "@/lib/icons";
import { defaultStageColor } from "@/lib/crmStageColors";
import type {
  CRMPipeline,
  CRMPipelineStage,
  PipelineStageType,
  UpdateCRMPipelineRequest,
} from "@/lib/crmTypes";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { PipelineActions } from "./pipelines/PipelineActions";
import { PipelineStageTable } from "./pipelines/PipelineStageTable";
import {
  DeletePipelineStageDialog,
  PipelineDetailsDialog,
  PipelineStageDialog,
} from "./pipelines/PipelineSettingsDialogs";
import { MOTION_LABELS, sortStages, stagePayload } from "./pipelines/pipelineSettingsUtils";

type Editor =
  | { kind: "pipeline"; pipeline?: CRMPipeline }
  | {
      kind: "stage";
      pipeline: CRMPipeline;
      stage?: CRMPipelineStage;
      type: PipelineStageType;
    }
  | { kind: "delete-stage"; pipeline: CRMPipeline; stage: CRMPipelineStage }
  | { kind: "delete-pipeline"; pipeline: CRMPipeline };

export function PipelineSettings() {
  const wsId = useWorkspaceStore((state) => state.currentWorkspace?.id ?? "");
  const {
    data: pipelines = [],
    isLoading,
    isError,
    isLoadingError,
    refetch,
  } = usePipelines(wsId);
  const { data: access } = useWorkspaceAccess(wsId);
  const editable = usePermissions(access).has("crm.admin");
  const createPipeline = useCreatePipeline(wsId);
  const updatePipeline = useUpdatePipeline(wsId);
  const deletePipeline = useDeletePipeline(wsId);
  const [expandedId, setExpandedId] = useState<string | null>(null);
  const [editor, setEditor] = useState<Editor | null>(null);
  const [conflict, setConflict] = useState(false);
  const [reloading, setReloading] = useState(false);
  const [editorRevision, setEditorRevision] = useState(0);
  const [stageEditVersions, setStageEditVersions] = useState<
    Record<string, number>
  >({});
  const pending =
    reloading ||
    createPipeline.isPending ||
    updatePipeline.isPending ||
    deletePipeline.isPending;

  const openEditor = (next: Editor) => {
    setConflict(false);
    setEditor(next);
  };
  const reloadEditor = async () => {
    if (!editor || !editor.pipeline) return;
    setReloading(true);
    try {
      const result = await refetch();
      if (result.error) throw result.error;
      const latest = result.data?.find(
        (item) => item.id === editor.pipeline?.id,
      );
      if (!latest) {
        setEditor(null);
        return;
      }
      if (editor.kind === "stage" || editor.kind === "delete-stage") {
        const stage = latest.stages?.find(
          (item) => item.id === editor.stage?.id,
        );
        if (editor.stage && !stage) {
          setEditor(null);
          toast.info("This stage has already been removed.");
          return;
        }
        if (editor.kind === "delete-stage" && stage)
          setEditor({ ...editor, pipeline: latest, stage });
        else if (editor.kind === "stage")
          setEditor({ ...editor, pipeline: latest, stage });
      } else {
        setEditor({ ...editor, pipeline: latest });
      }
      setConflict(false);
      setEditorRevision((value) => value + 1);
    } catch (error) {
      toast.error(
        error instanceof Error
          ? error.message
          : "Could not reload the pipeline.",
      );
    } finally {
      setReloading(false);
    }
  };
  const reportError = (error: unknown) => {
    if (error instanceof Error && "status" in error && error.status === 409)
      setConflict(true);
    toast.error(
      error instanceof Error
        ? error.message
        : "Could not save changes. Please try again.",
    );
  };
  const save = async (
    target: CRMPipeline,
    data: UpdateCRMPipelineRequest,
    success: string,
  ): Promise<boolean> => {
    if (pending || !editable) return false;
    try {
      await updatePipeline.mutateAsync({
        id: target.id,
        expected_updated_at: target.updated_at,
        ...data,
      });
      setEditor(null);
      if (editor?.kind === "stage" && editor.stage) {
        const stageId = editor.stage.id;
        setStageEditVersions((versions) => ({
          ...versions,
          [stageId]: (versions[stageId] ?? 0) + 1,
        }));
      }
      toast.success(success);
      return true;
    } catch (error) {
      reportError(error);
      return false;
    }
  };

  if (isLoading)
    return (
      <div className="space-y-4">
        <Skeleton className="h-10 w-72" />
        <Skeleton className="h-96 w-full" />
      </div>
    );
  if (isLoadingError)
    return (
      <div className="rounded-xl border p-6 text-center">
        <p className="mb-3 text-sm text-muted-foreground">
          Could not load pipelines.
        </p>
        <Button variant="outline" onClick={() => void refetch()}>
          Try again
        </Button>
      </div>
    );

  return (
    <div className="space-y-5">
      {isError && (
        <div
          role="alert"
          className="flex flex-wrap items-center justify-between gap-2 border-b border-quiet-divider-strong pb-3 text-sm text-quiet-text-secondary"
        >
          <span>
            Could not refresh pipelines. Showing the last loaded version.
          </span>
          <QuietTextAction onClick={() => void refetch()}>
            Try again
          </QuietTextAction>
        </div>
      )}
      {editable && (
        <div className="flex justify-end">
          <QuietPrimaryAction
            disabled={pending}
            onClick={() => openEditor({ kind: "pipeline" })}
          >
            <PlusSignIcon className="size-4" />
            Create pipeline
          </QuietPrimaryAction>
        </div>
      )}

      {pipelines.length === 0 ? (
        <QuietEmptyState
          title="Build your first sales pipeline"
          description="Start with a few stages that match how your team sells. You can rename, reorder, and add stages as your process evolves."
        />
      ) : (
        pipelines.map((pipeline) => {
          const expanded = pipeline.id === expandedId;
          const stages = pipeline.stages ?? [];
          const deleteBlock = pipeline.is_default
            ? "Choose another default pipeline before deleting this one."
            : (pipeline.deal_count ?? 0) > 0
              ? "Move all deals to another pipeline before deleting this one, including won and lost deals."
              : null;
          return (
            <section
              key={pipeline.id}
              className={settingsDisclosurePanel(expanded)}
            >
              <div
                className={cn(
                  settingsDisclosureHeader(expanded),
                  "grid grid-cols-[minmax(0,1fr)_auto] gap-x-3 gap-y-2",
                  !expanded && "relative",
                )}
              >
                <h2
                  id={`pipeline-${pipeline.id}`}
                  className="min-w-0"
                >
                  <span className="block min-w-0 space-y-1">
                    <span className="flex flex-wrap items-center gap-2">
                      <span className="min-w-0 wrap-anywhere text-sm font-semibold text-quiet-text-primary">
                        {pipeline.name}
                      </span>
                      {pipeline.is_default && (
                        <QuietStatusText>Default</QuietStatusText>
                      )}
                    </span>
                    <span className="flex flex-wrap items-center gap-x-1.5 text-xs font-normal text-muted-foreground">
                      <span>{MOTION_LABELS[pipeline.default_commercial_motion ?? "new_business"]}</span>
                      <span className="whitespace-nowrap">· {stages.length} {stages.length === 1 ? "stage" : "stages"}</span>
                      <span className="whitespace-nowrap">· {pipeline.deal_count ?? 0} {pipeline.deal_count === 1 ? "deal" : "deals"}</span>
                    </span>
                  </span>
                </h2>
                <div className="flex items-center gap-2">
                  <button
                    type="button"
                    id={`pipeline-toggle-${pipeline.id}`}
                    aria-label={`${expanded ? "Hide" : "Show"} stages for ${pipeline.name}`}
                    aria-expanded={expanded}
                    aria-controls={`pipeline-stages-${pipeline.id}`}
                    disabled={pending}
                    onClick={(event) => {
                      const header = event.currentTarget.parentElement?.parentElement;
                      if (expanded && header?.parentElement) restoreSettingsTitle(header, header.parentElement);
                      setExpandedId(expanded ? null : pipeline.id);
                    }}
                    className="flex size-8 cursor-pointer items-center justify-center gap-1 text-[12.5px] text-quiet-text-secondary after:absolute after:inset-0 hover:text-quiet-text-primary focus-visible:outline-none focus-visible:after:outline-2 focus-visible:after:-outline-offset-2 focus-visible:after:outline-ring disabled:cursor-default disabled:opacity-50 sm:w-auto"
                  >
                    <span className="hidden sm:inline">{expanded ? "Hide stages" : "Show stages"}</span>
                    <SettingsChevron open={expanded} />
                  </button>
                  {editable && (
                    <PipelineActions
                      kind="pipeline"
                      name={pipeline.name}
                      disabled={pending}
                      deleteBlock={deleteBlock}
                      onEdit={() => openEditor({ kind: "pipeline", pipeline })}
                      onDelete={() => openEditor({ kind: "delete-pipeline", pipeline })}
                    />
                  )}
                </div>
                {!expanded && stages.length > 0 && (
                  <div className="col-span-full min-w-0 text-xs leading-relaxed text-quiet-text-secondary">
                    <WorkflowSequence
                      steps={sortStages(stages).map((stage, index, ordered) => ({
                        id: stage.id,
                        name: stage.name,
                        color: stage.color || defaultStageColor(stage.stage_type, stage.position),
                        alternative: index > 0 && ordered[index - 1].stage_type !== "open",
                      }))}
                    />
                  </div>
                )}
              </div>
              <div
                id={`pipeline-stages-${pipeline.id}`}
                role="region"
                aria-labelledby={`pipeline-${pipeline.id}`}
                hidden={!expanded}
              >
                {expanded && (
                  <PipelineStageTable
                    key={pipeline.id}
                    stages={stages}
                    editable={editable}
                    pending={pending}
                    editVersions={stageEditVersions}
                    onReorder={async (stages) => {
                      await save(
                        pipeline,
                        { stages: stagePayload(stages) },
                        "Stage order updated",
                      );
                    }}
                    onUpdate={(stage, changes) =>
                      save(
                        pipeline,
                        {
                          stages: stagePayload(
                            stages.map((item) =>
                              item.id === stage.id
                                ? { ...item, ...changes }
                                : item,
                            ),
                          ),
                        },
                        "Stage updated",
                      )
                    }
                    onAdd={(type) =>
                      openEditor({ kind: "stage", pipeline, type })
                    }
                    onEdit={(stage) =>
                      openEditor({
                        kind: "stage",
                        pipeline,
                        stage,
                        type: stage.stage_type,
                      })
                    }
                    onDelete={(stage) =>
                      openEditor({ kind: "delete-stage", pipeline, stage })
                    }
                  />
                )}
              </div>
            </section>
          );
        })
      )}

      {editor?.kind === "pipeline" && (
        <PipelineDetailsDialog
          key={editorRevision}
          onReload={conflict ? () => void reloadEditor() : undefined}
          pipeline={editor.pipeline}
          pipelines={pipelines}
          pending={pending}
          onClose={() => setEditor(null)}
          onSave={async (data) => {
            if (!editable || pending) return;
            if (editor.pipeline) {
              await save(editor.pipeline, data, "Pipeline updated");
              return;
            }
            try {
              const created = await createPipeline.mutateAsync({
                ...data,
                workspace_id: wsId,
              });
              setExpandedId(created.id);
              setEditor(null);
              toast.success("Pipeline created");
            } catch (error) {
              reportError(error);
            }
          }}
        />
      )}
      {editor?.kind === "stage" && (
        <PipelineStageDialog
          key={editorRevision}
          onReload={conflict ? () => void reloadEditor() : undefined}
          pipeline={editor.pipeline}
          stage={editor.stage}
          initialType={editor.type}
          pending={pending}
          onClose={() => setEditor(null)}
          onSave={async (data) => {
            await save(
              editor.pipeline,
              data,
              editor.stage ? "Stage updated" : "Stage added",
            );
          }}
        />
      )}
      {editor?.kind === "delete-stage" && (
        <DeletePipelineStageDialog
          key={editorRevision}
          onReload={conflict ? () => void reloadEditor() : undefined}
          pipeline={editor.pipeline}
          stage={editor.stage}
          pending={pending}
          onClose={() => setEditor(null)}
          onSave={async (data) => {
            await save(editor.pipeline, data, "Stage deleted");
          }}
        />
      )}
      {editor?.kind === "delete-pipeline" && (
        <Dialog
          open
          onOpenChange={(open) => {
            if (!open && !pending) setEditor(null);
          }}
        >
          <DialogContent>
            <DialogHeader>
              <DialogTitle>Delete “{editor.pipeline.name}”?</DialogTitle>
              <DialogDescription>
                This pipeline and its stages will be permanently removed. This
                action cannot be undone.
              </DialogDescription>
            </DialogHeader>
            <DialogFooter>
              <Button
                variant="outline"
                disabled={pending}
                onClick={() => setEditor(null)}
              >
                Cancel
              </Button>
              <Button
                variant="destructive"
                disabled={pending}
                onClick={async () => {
                  if (!editable || pending) return;
                  try {
                    await deletePipeline.mutateAsync(editor.pipeline.id);
                    setEditor(null);
                    setExpandedId((current) =>
                      current === editor.pipeline.id ? null : current,
                    );
                    toast.success("Pipeline deleted");
                  } catch (error) {
                    reportError(error);
                  }
                }}
              >
                {pending ? "Deleting…" : "Delete pipeline"}
              </Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>
      )}
    </div>
  );
}
