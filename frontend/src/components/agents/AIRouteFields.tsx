import { useId, useState } from "react";
import { useConnectionModels } from "@/hooks/queries/useAIConnections";
import { AISetupHelp } from "./AISetupHelp";
import { ArrowRight01Icon } from "@/lib/icons";
import { AIConnectionPolicyNotice } from "./AIConnectionPolicyNotice";
import { AIModelCombobox } from "./AIModelCombobox";
import { ProviderIcon } from "./ProviderIcon";
import { AI_MODELS } from "@/generated/aiModels";
import { connectionDisplayName, connectionStatusInfo, providerControls, providerShortLabel } from "@/lib/aiProviders";
import type { AIConnection } from "@/lib/services/aiConnectionService";
import type { AIProfileRoute } from "@/lib/services/aiProfileService";
import { Label } from "@/components/ui/label";
import { QuietUnderlineInput } from "@/components/design-system/quiet";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/design-system/quiet-dropdown-select";

const REASONING_EFFORTS = ["default", "none", "minimal", "low", "medium", "high", "xhigh"];

function unavailableReason(connection: AIConnection): string | null {
  if (connection.policy?.allowed === false)
    return connection.policy.message ?? "Unavailable for new runs";
  if (connection.status !== "connected") return connectionStatusInfo(connection.status).label;
  return null;
}

export function AIRouteFields({
  route,
  workspaceId,
  onChange,
  connections,
  disabled,
  emptyHint,
}: {
  workspaceId: string;
  route: AIProfileRoute;
  onChange: (route: AIProfileRoute) => void;
  connections: AIConnection[];
  disabled: boolean;
  emptyHint?: string;
}) {
  const id = useId();
  const discovered = useConnectionModels(workspaceId, route.connection_id, !!route.connection_id);
  const connection = connections.find((entry) => entry.id === route.connection_id);
  const controls = providerControls(route.model.provider);
  const showTwoColumns =
    [controls.serviceTier, controls.openrouterQuantizations].filter(
      Boolean,
    ).length > 1;

  return (
    <div className="space-y-4">
      <div className="space-y-1.5">
        <Label htmlFor={`${id}-connection`}>Connection</Label>
        <Select
          value={route.connection_id}
          disabled={disabled || connections.length === 0}
          onValueChange={(value) => {
            const next = connections.find((entry) => entry.id === value);
            if (!next) return;
            onChange({
              connection_id: value,
              model: {
                provider: next.provider,
                endpoint: next.endpoint,
                model: "",
                controls: {},
              },
            });
          }}
        >
          <SelectTrigger id={`${id}-connection`} variant="underline" className="w-full px-0.5">
            <SelectValue placeholder="Choose a connection" />
          </SelectTrigger>
          <SelectContent>
            {connections.map((entry) => {
              const reason = unavailableReason(entry);
              const name = connectionDisplayName(entry);
              const provider = providerShortLabel(entry.provider);
              const detail = entry.funding === "managed" ? "Managed" : name === provider ? "" : provider;
              return (
                <SelectItem
                  key={entry.id}
                  value={entry.id}
                  textValue={name}
                  disabled={entry.policy?.allowed === false}
                >
                  <span className="flex min-w-0 flex-1 items-center gap-2">
                    <ProviderIcon provider={entry.provider} className="h-3.5 w-3.5 shrink-0" />
                    <span className="min-w-0">
                      <span className="block truncate">{name}</span>
                      {reason && <span className="block text-xs text-muted-foreground">{reason}</span>}
                    </span>
                    {detail && <span className="ml-auto shrink-0 text-xs text-muted-foreground">{detail}</span>}
                  </span>
                </SelectItem>
              );
            })}
          </SelectContent>
        </Select>
        {connections.length === 0 && emptyHint && (
          <p className="text-xs text-muted-foreground">{emptyHint}</p>
        )}
        <AIConnectionPolicyNotice policy={connection?.policy} inModelChooser />
        {connection?.endpoint && (
          <p className="break-all text-xs text-muted-foreground">
            Endpoint: {connection.endpoint.id} ·{" "}
            {connection.endpoint.auth_mode === "none" ? "No authentication" : "API key"}
          </p>
        )}
      </div>

      <div className="space-y-1.5">
        <Label htmlFor={`${id}-model`}>Model</Label>
        <AIModelCombobox
          id={`${id}-model`}
          models={discovered.data?.source === "provider" ? discovered.data.models : undefined}
          provider={route.model.provider}
          value={route.model.model}
          disabled={disabled || !route.connection_id}
          onChange={(model) => onChange({ ...route, model: { ...route.model, model } })}
        />
      </div>

      {controls.reasoningEffort && (
        <div className="space-y-1.5">
          <div className="flex items-center gap-1"><Label htmlFor={`${id}-reasoning`}>Thinking level</Label><AISetupHelp label="About thinking level" description="Higher levels spend more time reasoning. Leave Default selected to use the provider’s setting." /></div>
          <Select
            value={route.model.controls.reasoning_effort ?? "default"}
            disabled={disabled}
            onValueChange={(value) =>
              onChange({
                ...route,
                model: {
                  ...route.model,
                  controls: {
                    ...route.model.controls,
                    reasoning_effort: value === "default" ? undefined : value,
                  },
                },
              })
            }
          >
            <SelectTrigger
              id={`${id}-reasoning`}
              variant="underline"
              className="w-full px-0.5"
            >
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {(route.model.provider === "openai_chatgpt"
                ? ["default", "low", "medium", "high", "xhigh", ...(["none", "minimal"].includes(route.model.controls.reasoning_effort ?? "") ? [route.model.controls.reasoning_effort!] : [])]
                : REASONING_EFFORTS).map((value) => (
                <SelectItem key={value} value={value}>
                  {value === "default" ? "Default" : value === "xhigh" ? "Extra high" : value.charAt(0).toUpperCase() + value.slice(1)}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
      )}

      {(controls.serviceTier || controls.openrouterQuantizations) && (
        <details key={route.connection_id} className="group/advanced">
          <summary className="flex cursor-pointer list-none items-center gap-1.5 rounded-sm text-sm text-muted-foreground hover:text-foreground focus-visible:outline-2 focus-visible:outline-ring [&::-webkit-details-marker]:hidden">
            <ArrowRight01Icon className="size-3.5 transition-transform group-open/advanced:rotate-90" />
            Advanced settings
            {[route.model.controls.service_tier, route.model.controls.openrouter].some(value => value !== undefined) && <span className="ml-auto text-xs">Customized</span>}
          </summary>
          <div className={showTwoColumns ? "mt-4 grid gap-4 sm:grid-cols-2" : "mt-4 space-y-4"}>


          {controls.serviceTier && (
            <div className="space-y-1.5">
              <div className="flex items-center gap-1"><Label htmlFor={`${id}-service`}>Service tier</Label><AISetupHelp label="About service tier" description="Use the provider default unless you need a specific processing tier. Availability and billing depend on the provider." /></div>
              <Select
                value={route.model.controls.service_tier ?? "unset"}
                disabled={disabled}
                onValueChange={(value) =>
                  onChange({
                    ...route,
                    model: {
                      ...route.model,
                      controls: {
                        ...route.model.controls,
                        service_tier: value === "unset" ? undefined : value,
                      },
                    },
                  })
                }
              >
                <SelectTrigger id={`${id}-service`} variant="underline" className="w-full px-0.5">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {[
                    "unset",
                    ...AI_MODELS.service_tiers,
                    ...(["default", "priority"].includes(route.model.controls.service_tier ?? "")
                      ? [route.model.controls.service_tier!]
                      : []),
                  ].map((value) => (
                    <SelectItem key={value} value={value}>
                      {value === "unset" ? "Provider default" : value}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          )}

          {controls.openrouterQuantizations && (
            <div className="space-y-1.5">
              <div className="flex items-center gap-1"><Label htmlFor={`${id}-quantizations`}>Provider quantizations</Label><AISetupHelp label="About provider quantizations" description="Optional. Restrict OpenRouter to providers using these quantizations. Enter comma-separated values; leave blank for no restriction." /></div>
              <QuantizationsInput
                key={route.connection_id}
                id={`${id}-quantizations`}
                disabled={disabled}
                initialValue={
                  route.model.controls.openrouter?.provider?.quantizations?.join(", ") ?? ""
                }
                onChange={(quantizations) =>
                  onChange({
                    ...route,
                    model: {
                      ...route.model,
                      controls: {
                        ...route.model.controls,
                        openrouter: quantizations.length
                          ? { provider: { quantizations } }
                          : undefined,
                      },
                    },
                  })
                }
              />
            </div>
          )}
          </div>
        </details>
      )}
    </div>
  );
}

function QuantizationsInput({
  id,
  disabled,
  initialValue,
  onChange,
}: {
  id: string;
  disabled: boolean;
  initialValue: string;
  onChange: (values: string[]) => void;
}) {
  const [text, setText] = useState(initialValue);
  return (
    <QuietUnderlineInput
      id={id}
      disabled={disabled}
      value={text}
      placeholder="Comma-separated values"
      onChange={(event) => {
        setText(event.target.value);
        onChange(
          event.target.value
            .split(",")
            .map((value) => value.trim())
            .filter(Boolean),
        );
      }}
    />
  );
}
