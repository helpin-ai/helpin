import { useId, useState } from "react";
import { helpinClient } from "@/lib/helpin";
import { toast } from "sonner";
import { AIConnectionPolicyNotice } from "./AIConnectionPolicyNotice";
import { ChatGPTDeviceLogin, useChatGPTDeviceLogin } from "./ChatGPTDeviceLogin";
import { ProviderIcon } from "./ProviderIcon";
import {
  useAIModelEndpoints,
  useCreateAIConnection,
  useReconnectAIConnection,
} from "@/hooks/queries/useAIConnections";
import {
  PROVIDER_ORDER,
  providerLabel,
  providerShortLabel,
  providerMeta,
  type AIProviderKey,
} from "@/lib/aiProviders";
import type {
  AIConnection,
  AIConnectionLogin,
  AIConnectionModel,
} from "@/lib/services/aiConnectionService";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { QuietIconAction, QuietPrimaryAction, QuietTextAction, QuietUnderlineInput } from "@/components/design-system/quiet";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/design-system/quiet-dropdown-select";
import { Label } from "@/components/ui/label";
import { QuickTooltip } from "@/components/ui/quick-tooltip";
import { ArrowLeft01Icon, InformationCircleIcon } from "@/lib/icons";
import { Skeleton } from "@/components/ui/skeleton";

function ConnectionHelp({ label, description }: { label: string; description: string }) {
  return <QuickTooltip label={description}><button type="button" aria-label={label} className="inline-flex size-5 shrink-0 items-center justify-center rounded-sm text-muted-foreground hover:text-foreground focus-visible:outline-2 focus-visible:outline-ring"><InformationCircleIcon className="size-3.5" /></button></QuickTooltip>;
}

export type AIConnectionDialogMode =
  | { kind: "add"; provider?: AIProviderKey }
  | { kind: "reconnect"; connection: AIConnection; autoPoll?: boolean };

type AIConnectionFormProps = {
  workspaceId: string;
  scope: "personal" | "workspace";
  canChooseScope?: boolean;
  mode: AIConnectionDialogMode;
  models: AIConnectionModel[];
  onOpenChange: (open: boolean) => void;
  onBack?: () => void;
  onConnected?: (connection: AIConnection) => void;
};

export function AIConnectionDialog({ open, ...props }: AIConnectionFormProps & { open: boolean }) {
  const { mode, scope } = props;
  // Discard the form, including any credentials, when closed or switching providers.
  const key = mode.kind === "reconnect" ? mode.connection.id : mode.provider;
  return (
    <Dialog open={open} onOpenChange={props.onOpenChange}>
      <DialogContent
        variant="flush"
        className="max-h-[85dvh] grid-rows-[auto_minmax(0,1fr)_auto] overflow-hidden sm:max-w-xl"
        onOpenAutoFocus={(event) => {
          const field = (event.target as HTMLElement).querySelector<HTMLElement>(
            mode.kind === "reconnect" ? 'input[type="password"]' : '[aria-label="Provider"]',
          );
          if (field) { event.preventDefault(); field.focus(); }
        }}
      >
        {open && <AIConnectionForm key={`${scope}-${key}`} {...props} />}
      </DialogContent>
    </Dialog>
  );
}

export function AIConnectionForm({
  workspaceId,
  scope: initialScope,
  canChooseScope = false,
  mode,
  models,
  onOpenChange,
  onBack,
  onConnected,
}: AIConnectionFormProps) {
  const id = useId();
  const [scope, setScope] = useState(initialScope);
  const chosenProvider = mode.kind === "add" ? mode.provider : undefined;
  const reconnecting = mode.kind === "reconnect" ? mode.connection : undefined;
  const availableProviders = PROVIDER_ORDER.filter(
    (key) =>
      providerMeta[key].scopes.includes(scope) &&
      (key === "openai_compatible" || models.some((model) => model.provider === key)),
  );
  const first = chosenProvider ?? availableProviders[0] ?? "openai";
  const [name, setName] = useState(reconnecting?.name ?? providerShortLabel(first));
  const [provider, setProvider] = useState<string>(reconnecting?.provider ?? first);
  const [apiKey, setApiKey] = useState("");
  const [endpointId, setEndpointId] = useState(reconnecting?.endpoint?.id ?? "");
  const [login, setLogin] = useState<AIConnectionLogin>();

  const create = useCreateAIConnection(workspaceId);
  const reconnect = useReconnectAIConnection(workspaceId);
  const endpoints = useAIModelEndpoints(workspaceId, provider === "openai_compatible" && !reconnecting);
  const endpoint = reconnecting
    ? reconnecting.endpoint
    : endpoints.data?.find((entry) => entry.id === endpointId);
  const isChatGPT = provider === "openai_chatgpt";
  const needsKey =
    !isChatGPT && !(provider === "openai_compatible" && endpoint?.auth_mode === "none");

  const device = useChatGPTDeviceLogin({
    workspaceId,
    login,
    onLogin: setLogin,
  });

  async function startDeviceLoginAgain() {
    const target = login?.connection.id ?? reconnecting?.id;
    if (!target) return;
    try {
      setLogin(await reconnect.mutateAsync({ id: target }));
    } catch (error) {
      toast.error(error instanceof Error ? error.message : "Could not restart the login.");
    }
  }

  function validate(): string | null {
    if (!reconnecting) {
      if (!provider) return "Choose a provider";
      if (!name.trim()) return "Name is required";
      if (provider === "openai_compatible" && !endpoint)
        return endpoints.data?.length
          ? "Choose an endpoint"
          : "No compatible endpoints are available. Contact Helpin support to request one.";
    }
    if (needsKey && !apiKey.trim()) return "API key is required";
    return null;
  }

  async function submit() {
    const problem = validate();
    if (problem) {
      toast.error(problem);
      return;
    }
    try {
      const result = reconnecting
        ? await reconnect.mutateAsync({ id: reconnecting.id, apiKey: apiKey || undefined })
        : await create.mutateAsync({
            name: name.trim(),
            scope,
            provider,
            api_key: needsKey ? apiKey || undefined : undefined,
            endpoint_id: provider === "openai_compatible" ? endpointId : undefined,
          });
      setApiKey("");
      if (result.user_code || result.connection.status === "pending") {
        setLogin(result);
        return;
      }
      toast.success(reconnecting ? "Connection updated" : "Connection added");
      if (onConnected) onConnected(result.connection);
      else onOpenChange(false);
    } catch (error) {
      toast.error(error instanceof Error ? error.message : "Could not save the connection.");
    }
  }

  const pending = create.isPending || reconnect.isPending;
  const showDeviceLogin = Boolean(login && (login.user_code || isChatGPT));
  const title = reconnecting
    ? `Reconnect “${reconnecting.name}”`
    : chosenProvider === "openai_compatible"
      ? "Connect a custom endpoint"
      : chosenProvider ? `Connect ${providerShortLabel(provider)}` : "Add connection";

  return (
    <>
      <DialogHeader className="space-y-1.5 border-b border-border/60 px-6 py-4 text-left">
        <div className="flex items-center gap-2 pr-8">
          {onBack && !showDeviceLogin && (
            <QuietIconAction aria-label={reconnecting ? "Back to connections" : "Back to providers"} onClick={onBack} disabled={pending}>
              <ArrowLeft01Icon className="size-4" />
            </QuietIconAction>
          )}
          {(chosenProvider || reconnecting) && <ProviderIcon provider={provider} className="size-5 shrink-0" />}
          <DialogTitle className="line-clamp-2 min-w-0 leading-5 wrap-anywhere">{title}</DialogTitle>
        </div>
        {reconnecting ? (
          <div className="flex items-center gap-1">
            <DialogDescription>
              {isChatGPT ? "Your ChatGPT subscription" : scope === "personal" ? "Only you can use this connection" : "Shared with your workspace"}
            </DialogDescription>
            <ConnectionHelp label="About reconnecting" description="New runs use the updated connection. Active runs keep their current connection." />
          </div>
        ) : (
          <DialogDescription className="sr-only">Connect a provider to add its models.</DialogDescription>
        )}
      </DialogHeader>

      <div className="min-h-0 space-y-4 overflow-y-auto px-6 py-5">
        {showDeviceLogin && login ? (
          <ChatGPTDeviceLogin
            login={login}
            phase={device.phase}
            failure={device.failure}
            countdown={device.countdown}
            isChecking={device.isChecking}
            onCheckNow={() => void device.checkNow()}
            onStartAgain={() => void startDeviceLoginAgain()}
          />
        ) : (
          <form
            id={`${id}-form`}
            className="space-y-4"
            onSubmit={(event) => {
              event.preventDefault();
              void submit();
            }}
          >
            {!reconnecting && !chosenProvider && (
              <div className="space-y-1.5">
                <div className="flex items-center gap-1">
                  <Label htmlFor={`${id}-provider`}>Provider</Label>
                  <ConnectionHelp label="About this provider" description={providerMeta[provider as AIProviderKey]?.description ?? providerLabel(provider)} />
                </div>
                <Select
                  value={provider}
                  disabled={pending}
                  onValueChange={(next) => {
                    setProvider(next);
                    setApiKey("");
                    setEndpointId("");
                    const previous = providerMeta[provider as AIProviderKey]?.shortLabel;
                    const nextMeta = providerMeta[next as AIProviderKey];
                    if (nextMeta && (!name.trim() || name === previous))
                      setName(nextMeta.shortLabel);
                  }}
                >
                  <SelectTrigger
                    aria-label="Provider"
                    id={`${id}-provider`}
                    variant="underline"
                    className="w-full px-0.5"
                  >
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {availableProviders.map((key) => (
                      <SelectItem key={key} value={key} textValue={providerMeta[key].label}>
                        <span className="flex items-center gap-2">
                          <ProviderIcon provider={key} className="h-3.5 w-3.5 shrink-0" />
                          <span>{providerMeta[key].label}</span>
                        </span>
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
            )}

            {!reconnecting && canChooseScope && providerMeta[provider as AIProviderKey]?.scopes.includes("workspace") && (
              <div className="space-y-1.5">
                <div className="flex items-center gap-1"><Label htmlFor={`${id}-access`}>Access</Label><ConnectionHelp label="About connection access" description="Personal models are available only to you. Workspace-wide models are shared with workspace members. Access is fixed when the connection is created." /></div>
                <Select value={scope} onValueChange={(value) => setScope(value as "personal" | "workspace")} disabled={pending}>
                  <SelectTrigger id={`${id}-access`} aria-label="Access" variant="underline" className="w-full px-0.5"><SelectValue /></SelectTrigger>
                  <SelectContent><SelectItem value="personal">Personal</SelectItem><SelectItem value="workspace">Workspace-wide</SelectItem></SelectContent>
                </Select>
              </div>
            )}
            {!reconnecting && (
              <div className="space-y-1.5">
                <Label htmlFor={`${id}-name`}>Connection name</Label>
                <QuietUnderlineInput
                  id={`${id}-name`}
                  value={name}
                  onChange={(event) => setName(event.target.value)}
                  maxLength={100}
                  placeholder={scope === "personal" ? "My connection" : "Team connection"}
                  disabled={pending}
                />
              </div>
            )}

            {provider === "openai_compatible" && !reconnecting && (
              <div className="space-y-1.5">
                <Label htmlFor={`${id}-endpoint`}>Endpoint</Label>
                {endpoints.isPending ? (
                  <Skeleton className="h-8 w-full" />
                ) : (
                  <Select
                    value={endpointId}
                    onValueChange={(value) => {
                      setEndpointId(value);
                      setApiKey("");
                    }}
                    disabled={pending || endpoints.isError || !endpoints.data?.length}
                  >
                    <SelectTrigger
                      id={`${id}-endpoint`}
                      variant="underline"
                      className="w-full px-0.5"
                    >
                      <SelectValue placeholder="Choose an endpoint" />
                    </SelectTrigger>
                    <SelectContent>
                      {endpoints.data?.map((entry) => (
                        <SelectItem key={entry.id} value={entry.id} textValue={entry.id}>
                          <span className="min-w-0 flex-1">
                          <span className="block">{entry.id}</span>
                          <span className="block truncate text-xs text-muted-foreground">
                            {entry.base_url} ·{" "}
                            {entry.auth_mode === "none" ? "No authentication" : "API key"}
                          </span>
                          </span>
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                )}
                {endpoints.isError ? (
                  <p className="flex items-center gap-2 text-xs text-destructive">
                    Could not load endpoints.
                    <button
                      type="button"
                      className="underline"
                      onClick={() => void endpoints.refetch()}
                    >
                      Retry
                    </button>
                  </p>
                ) : !endpoints.isPending && !endpoints.data?.length ? (
                  <div className="space-y-1 text-xs">
                    <p className="text-muted-foreground">No compatible endpoints are available.</p>
                    <button type="button" className="underline underline-offset-4" onClick={() => {
                      onOpenChange(false);
                      helpinClient?.show();
                      helpinClient?.open();
                    }}>Contact Helpin support to request one</button>
                  </div>
                ) : null}
              </div>
            )}

            {provider === "openai_compatible" && endpoint && (
              <p className="break-all text-xs text-muted-foreground">
                {endpoint.base_url}
                {endpoint.auth_mode === "none" ? " · No API key is sent." : ""}
              </p>
            )}

            {needsKey && (
              <div className="space-y-1.5">
                <div className="flex items-center gap-1">
                  <Label htmlFor={`${id}-key`}>API key</Label>
                  <ConnectionHelp label="About API key storage" description={reconnecting ? "Paste a new key to replace the stored credential. The key is stored encrypted and never returned by the API." : "Stored encrypted. It is never returned by the API."} />
                </div>
                <QuietUnderlineInput
                  id={`${id}-key`}
                  type="password"
                  autoComplete="off"
                  value={apiKey}
                  onChange={(event) => setApiKey(event.target.value)}
                  disabled={pending}
                />

              </div>
            )}

            {isChatGPT && (
              <p className="text-xs text-muted-foreground">Sign in with a one-time code. You choose which models to share.</p>
            )}

            {reconnecting?.policy && <AIConnectionPolicyNotice policy={reconnecting.policy} inModelChooser />}
          </form>
        )}
      </div>

      <DialogFooter className="shrink-0 gap-4 border-t border-border/60 px-6 py-3">
        <QuietTextAction id={`${id}-cancel`} type="button" onClick={() => {
          if (device.phase === "connected" && login && onConnected) onConnected(login.connection);
          else onOpenChange(false);
        }}>
          {device.phase === "connected" ? onConnected ? "Choose models" : "Done" : "Cancel"}
        </QuietTextAction>
        {!showDeviceLogin && (
          <QuietPrimaryAction type="submit" form={`${id}-form`} disabled={pending}>
            {pending
              ? "Connecting…"
              : isChatGPT
                ? "Continue to ChatGPT"
                : reconnecting
                  ? "Save changes"
                  : "Add connection"}
          </QuietPrimaryAction>
        )}
      </DialogFooter>
    </>
  );
}
