import { SettingsDisclosure } from "@/components/settings/SettingsSection";
import { SettingsSwitch } from "@/components/settings/SettingsFields";
import { ColorPicker } from '@/components/pm/ColorPicker';
import { defaultStageColor } from '@/lib/crmStageColors';
import { useState } from "react";
import { FormActions } from "@/components/design-system/form-actions";
import { FormDialogBody, FormDialogContent, FormField, FormFieldGroup } from "@/components/design-system/overlay-layout";
import {
  QuietUnderlineInput as Input,
  QuietTextAction,
} from "@/components/design-system/quiet";
import { Label } from "@/components/ui/label";
import {
  Dialog,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/design-system/quiet-dropdown-select";
import type {
  CRMDealCommercialMotion,
  CRMPipeline,
  CRMPipelineStage,
  CreateCRMPipelineRequest,
  PipelineStageType,
  UpdateCRMPipelineRequest,
} from "@/lib/crmTypes";
import {
  DEFAULT_STAGES,
  deletionBlock,
  DEAL_TYPE_OPTIONS,
  pipelineDealType,
  MOTION_DESCRIPTIONS,
  sortStages,
  stagePayload,
  STAGE_LABELS,
  STAGE_TYPES,
} from "./pipelineSettingsUtils";

type DialogProps = {
  pending: boolean;
  onClose: () => void;
  onReload?: () => void;
};

function ConflictNotice({
  onReload,
  pending,
}: {
  onReload?: () => void;
  pending: boolean;
}) {
  if (!onReload) return null;
  return (
    <div
      role="alert"
      className="space-y-2 border-y border-quiet-divider-strong py-3 text-sm text-quiet-text-secondary"
    >
      <p>
        This pipeline changed while you were editing. Reload to review the
        latest version. Your unsaved changes will be discarded.
      </p>
      <QuietTextAction type="button" disabled={pending} onClick={onReload}>
        Reload editor
      </QuietTextAction>
    </div>
  );
}
type SavePipeline = (data: UpdateCRMPipelineRequest) => Promise<void>;

export function PipelineDetailsDialog({
  pipeline,
  pipelines,
  pending,
  onClose,
  onSave,
  onReload,
}: DialogProps & {
  pipeline?: CRMPipeline;
  pipelines: CRMPipeline[];
  onSave: (
    data: Omit<CreateCRMPipelineRequest, "workspace_id">,
  ) => Promise<void>;
}) {
  const [name, setName] = useState(pipeline?.name ?? "");
  const [isDefault, setIsDefault] = useState(
    pipeline?.is_default ?? pipelines.length === 0,
  );
  const [motion, setMotion] = useState<CRMDealCommercialMotion>(
    pipeline?.default_commercial_motion ?? "new_business",
  );
  const dealType = pipelineDealType(motion);
  const [defaultsOpen, setDefaultsOpen] = useState(!!pipeline);
  const [template, setTemplate] = useState("standard");
  const sourceStages: NonNullable<CreateCRMPipelineRequest["stages"]> =
    template === "standard"
      ? DEFAULT_STAGES
      : sortStages(
          pipelines.find((item) => item.id === template)?.stages ?? [],
        );

  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !pending) onClose();
      }}
    >
      <FormDialogContent aria-describedby={undefined}>
        <DialogHeader>
          <DialogTitle creation={!pipeline}>
            {pipeline ? "Pipeline details" : "Create pipeline"}
          </DialogTitle>
        </DialogHeader>
        <form
          onSubmit={(event) => {
            event.preventDefault();
            if (!pending && name.trim())
              void onSave({
                name: name.trim(),
                is_default: isDefault,
                default_commercial_motion: motion,
                ...(!pipeline
                  ? {
                      stages: sourceStages.map(
                        ({ name, stage_type, probability, color }, position) => ({
                          name,
                          stage_type,
                          probability,
                          color,
                          position,
                        }),
                      ),
                    }
                  : {}),
              });
          }}
        >
          <FormDialogBody>
            <ConflictNotice onReload={onReload} pending={pending} />
            <FormField id="pipeline-name" label="Pipeline name">
              <Input
                disabled={pending}
                autoFocus
                id="pipeline-name"
                value={name}
                onChange={(event) => setName(event.target.value)}
                required
                maxLength={200}
                placeholder="e.g. Outbound sales"
              />
            </FormField>
            {!pipeline && (
              <>
                <FormField id="pipeline-template" label="Start with">
                  <Select
                    disabled={pending}
                    value={template}
                    onValueChange={setTemplate}
                  >
                    <SelectTrigger
                      variant="underline"
                      className="w-full px-0.5"
                      id="pipeline-template"
                    >
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="standard">
                        Standard sales stages
                      </SelectItem>
                      {pipelines.map((item) => (
                        <SelectItem key={item.id} value={item.id}>
                          Copy stages from {item.name}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </FormField>
                <div aria-live="polite">
                  <table className="w-full table-fixed text-left text-[13px] leading-[18px]">
                    <thead className="border-b border-quiet-divider-strong text-xs text-quiet-text-secondary">
                      <tr>
                        <th scope="col" className="pb-1.5 font-medium">Stages ({sourceStages.length})</th>
                        <th scope="col" className="w-[21%] pb-1.5 font-medium max-sm:w-[68px]">Outcome</th>
                        <th scope="col" className="w-[15%] pb-1.5 text-right font-medium max-sm:w-12">Win %</th>
                      </tr>
                    </thead>
                    <tbody>
                      {sourceStages.map((stage, index) => (
                        <tr key={index} className="border-b border-quiet-divider-light">
                          <td className="py-[7px] pr-2 font-medium">
                            <div className="flex items-center gap-[9px] wrap-anywhere">
                              <span aria-hidden className="size-[9px] shrink-0 rounded-full"
                                style={{ backgroundColor: stage.color || defaultStageColor(stage.stage_type, index) }} />
                              {stage.name}
                            </div>
                          </td>
                          <td className="text-quiet-text-secondary">{STAGE_LABELS[stage.stage_type]}</td>
                          <td className="text-right tabular-nums">{stage.probability}%</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                  <p className="mt-2 text-xs leading-[18px] text-quiet-text-secondary">
                    {template === "standard"
                      ? "You can customize these stages after creating the pipeline."
                      : "Only the stages are copied. Deals stay in their original pipeline."}
                  </p>
                </div>
              </>
            )}
            <SettingsDisclosure
              title="Pipeline defaults"
              expanded={defaultsOpen}
              onToggle={() => setDefaultsOpen(!defaultsOpen)}
              summary={DEAL_TYPE_OPTIONS.find((option) => option.value === dealType)?.label + (isDefault ? ", default pipeline" : "")}
              className="form-disclosure"
              bodyClassName="space-y-4"
            >
              <FormField id="pipeline-motion" label="Default deal type">
                <Select
                  disabled={pending}
                  value={dealType}
                  onValueChange={(value) =>
                    setMotion(value as CRMDealCommercialMotion)
                  }
                >
                  <SelectTrigger
                    variant="underline"
                    className="w-full px-0.5"
                    id="pipeline-motion"
                    aria-describedby="pipeline-motion-help"
                  >
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {DEAL_TYPE_OPTIONS.map(({ value, label }) => (
                      <SelectItem key={value} value={value}>
                        {label}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                <p id="pipeline-motion-help" className="mt-1 text-xs leading-[18px] text-quiet-text-secondary">
                  {MOTION_DESCRIPTIONS[dealType]}{" "}
                  {pipeline
                    ? "Changing this affects existing deals that inherit this type."
                    : "Deals inherit this type unless you choose another."}
                </p>
                {(motion === "renewal" || motion === "expansion") && (
                  <p className="text-xs text-quiet-text-secondary">
                    The saved {motion} type stays until you change it.
                  </p>
                )}
              </FormField>
              <SettingsSwitch
                id="pipeline-default"
                label="Default pipeline"
                className="py-0"
                description={pipeline?.is_default
                  ? "Make another pipeline the default to change this."
                  : "Preselected when your team creates a deal."}
                checked={isDefault}
                onCheckedChange={setIsDefault}
                disabled={pending || !!pipeline?.is_default || pipelines.length === 0}
              />
            </SettingsDisclosure>
          </FormDialogBody>
          <FormActions type="submit" pending={pending} onCancel={onClose} disabled={!name.trim()}
            pendingLabel={pipeline ? "Saving…" : "Creating…"}>
            {pipeline ? "Save pipeline" : "Create pipeline"}
          </FormActions>
        </form>
      </FormDialogContent>
    </Dialog>
  );
}

export function PipelineStageDialog({
  pipeline,
  stage,
  initialType,
  pending,
  onClose,
  onSave,
  onReload,
}: DialogProps & {
  pipeline: CRMPipeline;
  stage?: CRMPipelineStage;
  initialType: PipelineStageType;
  onSave: SavePipeline;
}) {
  const [name, setName] = useState(stage?.name ?? "");
  const [type, setType] = useState(stage?.stage_type ?? initialType);
  const [selectedColor, setColor] = useState(stage?.color);
  const color = selectedColor || defaultStageColor(stage?.stage_type ?? type, stage?.position ?? 0);
  const [probability, setProbability] = useState(
    String(stage?.probability ?? (initialType === "won" ? 100 : 0)),
  );
  const stages = sortStages(pipeline.stages ?? []);
  const [position, setPosition] = useState(
    stage
      ? stages
          .filter((s) => s.stage_type === stage.stage_type)
          .findIndex((s) => s.id === stage.id)
      : stages.filter((s) => s.stage_type === initialType).length,
  );
  const otherStages = stages.filter((candidate) => candidate.id !== stage?.id);
  const group = otherStages.filter(
    (candidate) => candidate.stage_type === type,
  );
  const effectiveProbability =
    type === "won" ? 100 : type === "lost" ? 0 : Number(probability);
  const validProbability =
    (type !== "open" || probability.trim() !== "") &&
    Number.isInteger(effectiveProbability) &&
    effectiveProbability >= 0 &&
    effectiveProbability <= 100;
  const typeBlock =
    stage &&
    ((stage.deal_count ?? 0) > 0
      ? "Move deals out of this stage before changing its outcome."
      : deletionBlock(stages, stage));

  const save = () => {
    if (pending || !name.trim() || !validProbability) return;
    const updated = {
      ...stage,
      id: stage?.id ?? "",
      pipeline_id: pipeline.id,
      name: name.trim(),
      stage_type: type,
      probability: effectiveProbability,
      color,
      position: 0,
      created_at: stage?.created_at ?? "",
      updated_at: stage?.updated_at ?? "",
    };
    const nextGroup = [...group];
    nextGroup.splice(position, 0, updated);
    const next = STAGE_TYPES.flatMap((candidate) =>
      candidate === type
        ? nextGroup
        : otherStages.filter((s) => s.stage_type === candidate),
    );
    void onSave({
      stages: stagePayload(next),
      expected_updated_at: pipeline.updated_at,
    });
  };

  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !pending) onClose();
      }}
    >
      <FormDialogContent size="wide">
        <DialogHeader>
          <DialogTitle creation={!stage}>{stage ? "Edit stage" : "Add stage"}</DialogTitle>
          <DialogDescription>
            {stage
              ? `Update this stage in ${pipeline.name}.`
              : `Add a step to ${pipeline.name}.`}
          </DialogDescription>
        </DialogHeader>
        <form
          onSubmit={(event) => {
            event.preventDefault();
            save();
          }}
        >
          <FormDialogBody>
            <ConflictNotice onReload={onReload} pending={pending} />
            <fieldset disabled={pending} className="grid min-w-0 grid-cols-1 gap-[var(--overlay-gap)]">
              <FormFieldGroup>
                <Label htmlFor="stage-name">Stage name</Label>
                <Input
                  autoFocus
                  id="stage-name"
                  required
                  maxLength={200}
                  value={name}
                  onChange={(event) => setName(event.target.value)}
                  placeholder="e.g. Discovery call"
                />
              </FormFieldGroup>
              <FormFieldGroup className="gap-2.5">
                <span id="stage-color" data-slot="label">Color</span>
                <div role="group" aria-labelledby="stage-color">
                  <ColorPicker
                    value={color}
                    onChange={setColor}
                    className="form-color-grid"
                  />
                </div>
              </FormFieldGroup>
              <div className="grid grid-cols-2 gap-x-4 gap-y-2 max-[416px]:gap-x-3 max-[355px]:grid-cols-1">
                <FormFieldGroup>
                  <Label htmlFor="stage-type">Outcome</Label>
                  <Select
                    value={type}
                    disabled={pending || !!typeBlock}
                    onValueChange={(value) => {
                      const nextType = value as PipelineStageType;
                      setType(nextType);
                      setPosition(
                        otherStages.filter((s) => s.stage_type === nextType)
                          .length,
                      );
                    }}
                  >
                    <SelectTrigger
                      variant="underline"
                      className="w-full px-0.5"
                      id="stage-type"
                      aria-describedby="stage-outcome-hint"
                    >
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {STAGE_TYPES.map((value) => (
                        <SelectItem value={value} key={value}>
                          {STAGE_LABELS[value]}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </FormFieldGroup>
                <FormFieldGroup>
                  <Label htmlFor="stage-probability">Win probability (%)</Label>
                  <Input
                    id="stage-probability"
                    type="number"
                    aria-describedby={validProbability ? "stage-outcome-hint" : "stage-probability-error"}
                    aria-invalid={!validProbability}
                    min={0}
                    max={100}
                    step={1}
                    required
                    disabled={type !== "open"}
                    value={type === "open" ? probability : effectiveProbability}
                    onChange={(event) => setProbability(event.target.value)}
                  />
                </FormFieldGroup>
                <p id="stage-outcome-hint" className="col-span-full text-xs leading-[18px] text-quiet-text-secondary">
                  {typeBlock ||
                    (type === "open"
                      ? "Open stages track deals in progress. Set their estimated chance of winning."
                      : `${STAGE_LABELS[type]} stages close the deal and use ${effectiveProbability}% probability.`)}
                </p>
                {!validProbability && (
                  <p id="stage-probability-error" role="alert" className="col-span-full text-xs text-quiet-danger-action">
                    Enter a whole number from 0 to 100.
                  </p>
                )}
              </div>
              <FormFieldGroup>
                <Label htmlFor="stage-position">
                  Position in {STAGE_LABELS[type].toLowerCase()} stages
                </Label>
                <Select
                  disabled={pending}
                  value={String(position)}
                  onValueChange={(value) => setPosition(Number(value))}
                >
                  <SelectTrigger
                    variant="underline"
                    className="w-full px-0.5"
                    id="stage-position"
                  >
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="0">1 · First stage</SelectItem>
                    {group.map((candidate, index) => (
                      <SelectItem value={String(index + 1)} key={candidate.id}>
                        {index + 2} · After {candidate.name}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </FormFieldGroup>
            </fieldset>
          </FormDialogBody>
          <FormActions type="submit" onCancel={onClose} pending={pending} pendingLabel="Saving…" disabled={!name.trim() || !validProbability}>
            {stage ? "Save stage" : "Add stage"}
          </FormActions>
        </form>
      </FormDialogContent>
    </Dialog>
  );
}

export function DeletePipelineStageDialog({
  pipeline,
  stage,
  pending,
  onClose,
  onSave,
  onReload,
}: DialogProps & {
  pipeline: CRMPipeline;
  stage: CRMPipelineStage;
  onSave: SavePipeline;
}) {
  const [destination, setDestination] = useState("");
  const count = stage.deal_count ?? 0;
  const remaining = sortStages(pipeline.stages ?? []).filter(
    (candidate) => candidate.id !== stage.id,
  );
  const destinations = remaining.filter(
    (candidate) => candidate.stage_type === stage.stage_type,
  );
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !pending) onClose();
      }}
    >
      <FormDialogContent size="compact">
        <DialogHeader>
          <DialogTitle>Delete “{stage.name}”?</DialogTitle>
          <DialogDescription>
            {count > 0
              ? `${count} ${count === 1 ? "deal uses" : "deals use"} this stage. Choose where to move ${count === 1 ? "it" : "them"} before removing it.`
              : "This stage has no deals. Removing it cannot be undone."}
          </DialogDescription>
        </DialogHeader>
        <FormDialogBody>
          <ConflictNotice onReload={onReload} pending={pending} />
          {destinations.length > 0 && (
            <FormFieldGroup>
              <Label htmlFor="stage-destination">
                Move deals to{count === 0 ? " (optional)" : ""}
              </Label>
              <Select
                value={destination}
                onValueChange={setDestination}
                disabled={pending}
              >
                <SelectTrigger
                  variant="underline"
                  className="w-full px-0.5"
                  id="stage-destination"
                >
                  <SelectValue placeholder="Choose a stage" />
                </SelectTrigger>
                <SelectContent>
                  {destinations.map((candidate) => (
                    <SelectItem key={candidate.id} value={candidate.id}>
                      {candidate.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </FormFieldGroup>
          )}
          <p className="border-l border-quiet-divider-strong pl-3 text-sm leading-relaxed text-muted-foreground">
            {count > 0
              ? "Your deals will be kept. Only stages with the same outcome are available, so open deals stay open and closed deals keep their outcome."
              : "If deals arrive before deletion, they will move to your chosen stage. Without a destination, deletion will be stopped."}
          </p>
        </FormDialogBody>
        <FormActions
          destructive
          pending={pending}
          onCancel={onClose}
          disabled={count > 0 && !destination}
          onClick={() =>
            void onSave({
              stages: stagePayload(remaining),
              expected_updated_at: pipeline.updated_at,
              stage_migrations: destination
                ? { [stage.id]: destination }
                : undefined,
            })
          }
        >
          {count > 0 || destination ? "Move deals & delete stage" : "Delete stage"}
        </FormActions>
      </FormDialogContent>
    </Dialog>
  );
}
