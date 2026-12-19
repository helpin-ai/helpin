import { useEffect, useMemo, useRef, useState } from "react";
import type { DiscoveredAIModel } from "@/lib/services/aiConnectionService";
import { QuietDropdown } from "@/components/design-system/quiet-dropdown";
import { quietUnderlineControlClassName } from "@/components/design-system/quiet";
import { Button } from "@/components/ui/button";
import { catalogLabel, catalogTier, discoveredModelLabel, modelCatalogFor } from "@/lib/aiProviders";
import { ArrowUpDownIcon } from "@/lib/icons";
import { cn } from "@/lib/utils";

const CUSTOM_PREFIX = "custom:";

/**
 * Model picker with catalog suggestions grouped by tier. Any identifier can still
 * be typed, which is what compatible endpoints and unlisted models need.
 */
export function AIModelCombobox({
  id,
  provider,
  value,
  disabled,
  onChange,
  models,
}: {
  models?: DiscoveredAIModel[];
  id?: string;
  provider: string;
  value: string;
  disabled?: boolean;
  onChange: (model: string) => void;
}) {
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const [enteringID, setEnteringID] = useState(false);
  const menu = useRef<HTMLDivElement>(null);
  const catalog = useMemo(() => models ? [{
    key: "connection",
    label: "",
    models: models.map(m => ({ selectionModel: m.id, canonicalModel: m.id, label: discoveredModelLabel(provider, m) })),
  }] : modelCatalogFor(provider), [provider, models]);
  const acceptsID = provider !== "openai_chatgpt";
  const showIDInput = acceptsID && (enteringID || !catalog.some(group => group.models.length));
  useEffect(() => {
    if (!enteringID) return;
    const frame = requestAnimationFrame(() => menu.current?.querySelector("input")?.focus());
    return () => cancelAnimationFrame(frame);
  }, [enteringID]);
  const trimmed = query.trim();
  const known = catalog.some((group) =>
    group.models.some((model) => model.selectionModel === trimmed),
  );

  const groups = useMemo(() => {
    const catalogGroups = catalog.map((group) => ({
      id: group.key,
      label: group.label,
      options: group.models.map((model) => ({
        value: model.selectionModel,
        label: model.label,
        keywords: [model.selectionModel, model.canonicalModel],
      })),
    }));
    if (!trimmed || known || !showIDInput) return catalogGroups;
    return [
      {
        id: "custom",
        label: "Custom",
        options: [
          {
            value: `${CUSTOM_PREFIX}${trimmed}`,
            label: `Use “${trimmed}”`,
            keywords: [trimmed],
          },
        ],
      },
      ...catalogGroups,
    ];
  }, [catalog, trimmed, known, showIDInput]);

  const tier = provider === "openai_chatgpt" ? undefined : catalogTier(provider, value);
  const selectedModel = models?.find((model) => model.id === value);
  const label = selectedModel ? discoveredModelLabel(provider, selectedModel) : catalogLabel(provider, value);

  return (
    <div className="space-y-1">
      <QuietDropdown
        label="Model"
        contentClassName="w-[var(--radix-popover-trigger-width)]"
        contentProps={{ ref: menu }}
        open={open}
        onOpenChange={(next) => {
          setOpen(next);
          setQuery("");
          setEnteringID(false);
        }}
        disabled={disabled}
        searchMode={showIDInput ? "always" : "auto"}
        searchPlaceholder={showIDInput ? "Enter model ID" : "Search models"}
        footer={acceptsID && !showIDInput && (
          <Button type="button" variant="ghost" size="sm" className="w-full justify-start" onClick={() => setEnteringID(true)}>
            Enter model ID
          </Button>
        )}
        query={query}
        onQueryChange={setQuery}
        groups={groups}
        selected={value ? [value] : []}
        onSelect={(selected) => {
          onChange(showIDInput && selected === `${CUSTOM_PREFIX}${trimmed}` ? trimmed : selected);
        }}
        empty={
          <span className="px-2 py-1.5 text-xs text-muted-foreground">
            {showIDInput ? "Use the exact ID from your provider." : "No matching models."}
          </span>
        }
        trigger={
          <button
            type="button"
            id={id}
            role="combobox"
            aria-label="Model"
            aria-expanded={open}
            disabled={disabled}
            className={cn(
              quietUnderlineControlClassName,
              "flex w-full items-center justify-between gap-2 px-0.5 text-left disabled:opacity-60",
            )}
          >
            <span className={cn("truncate", !value && "text-muted-foreground")}>
              {label || value || "Choose model"}
            </span>
            <ArrowUpDownIcon className="h-3.5 w-3.5 shrink-0 text-muted-foreground" />
          </button>
        }
      />
      {disabled ? (
        <p className="text-xs text-muted-foreground">
          Choose a connection to see suggested models.
        </p>
      ) : tier ? (
        <p className="text-xs text-muted-foreground">
          {tier.label} · {tier.description}
        </p>
      ) : value && acceptsID && !label ? (
        <p className="text-xs text-muted-foreground">
          Custom model. Make sure your provider accepts this id.
        </p>
      ) : null}
    </div>
  );
}
