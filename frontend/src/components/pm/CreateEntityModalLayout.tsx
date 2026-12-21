import type { ComponentProps, ElementType, ReactNode } from "react";

import { Button } from "@/components/ui/button";
import { DialogContent, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { QuickTooltip } from "@/components/ui/quick-tooltip";
import { Cancel01Icon } from "@/lib/icons";
import { cn } from "@/lib/utils";

export function CreateEntityDialogContent({
  className,
  children,
}: {
  className?: string;
  children: ReactNode;
}) {
  return (
    <DialogContent
      variant="flush"
      className={cn(
        "w-[1080px] max-w-[calc(100vw-2rem)] overflow-visible sm:max-w-[calc(100vw-2rem)]",
        className,
      )}
      showCloseButton={false}
    >
      {children}
    </DialogContent>
  );
}

export function CreateEntityModalFrame({
  className,
  children,
}: {
  className?: string;
  children: ReactNode;
}) {
  return (
    <div className={cn("flex h-[85vh] max-h-[960px] flex-col", className)}>
      {children}
    </div>
  );
}

export function CreateEntityModalHeader({
  title,
  editing = false,
  onClose,
  children,
}: {
  title: ReactNode;
  editing?: boolean;
  onClose: () => void;
  children?: ReactNode;
}) {
  return (
    <DialogHeader className="flex-row items-center justify-between px-5">
      <div className="flex min-w-0 items-center gap-3">
        <DialogTitle
          creation={!editing}
          className={editing ? "text-[17px] font-semibold leading-[18px] tracking-[-0.01em]" : undefined}
        >
          {title}
        </DialogTitle>
        {children}
      </div>
      <Button
        variant="ghost"
        size="icon"
        className="h-8 w-8 shrink-0 rounded-md text-muted-foreground"
        onClick={onClose}
      >
        <Cancel01Icon className="h-4 w-4" />
        <span className="sr-only">Close</span>
      </Button>
    </DialogHeader>
  );
}

export function CreateEntityModalBody({ children }: { children: ReactNode }) {
  return (
    <div data-form-body="scroll" className="grid flex-1 grid-cols-1 max-md:auto-rows-max md:grid-cols-[minmax(0,1fr)_300px] md:overflow-hidden">
      {children}
    </div>
  );
}

export function CreateEntityModalMain({
  className,
  children,
}: {
  className?: string;
  children: ReactNode;
}) {
  return (
    <div className={cn("min-h-0 md:overflow-y-auto", className)}>
      {children}
    </div>
  );
}

export function CreateEntityModalSidebar({
  className,
  description,
  children,
}: {
  className?: string;
  description?: ReactNode;
  children: ReactNode;
}) {
  return (
    <aside
      className={cn(
        "min-h-0 overflow-y-auto border-t border-border/50 px-5 py-4 md:border-t-0 md:border-l",
        className,
      )}
    >
      {description ? (
        <p className="mb-4 text-ui text-muted-foreground">{description}</p>
      ) : null}
      {children}
    </aside>
  );
}

export function CreateEntityTitleInput({
  className,
  ...props
}: ComponentProps<typeof Input>) {
  return (
    <div className="border-b border-border/60 px-6 py-[17px] transition-colors focus-within:border-foreground/70">
      <Input
        variant="plain"
        className={cn(
          "text-xl font-medium tracking-[-0.015em] md:text-xl",
          className,
        )}
        {...props}
      />
    </div>
  );
}

export function CreateEntityMetadataGrid({
  className,
  children,
}: {
  className?: string;
  children: ReactNode;
}) {
  return (
    <div
      className={cn(
        "grid grid-cols-[16px_80px_1fr] items-center gap-x-3 gap-y-3",
        className,
      )}
    >
      {children}
    </div>
  );
}

export function CreateEntityMetadataRow({
  icon: Icon,
  label,
  tooltip,
  children,
}: {
  icon: ElementType;
  label: string;
  tooltip?: string;
  children: ReactNode;
}) {
  const labelNode = (
    <span className="self-center text-ui text-muted-foreground">{label}</span>
  );

  return (
    <>
      <Icon className="h-3.5 w-3.5 shrink-0 self-center text-muted-foreground" />
      {tooltip ? (
        <QuickTooltip label={tooltip} side="left">
          {labelNode}
        </QuickTooltip>
      ) : (
        labelNode
      )}
      <div className="min-w-0 self-center text-ui [&_button]:text-ui">
        {children}
      </div>
    </>
  );
}

export function CreateEntityModalFooter({
  className,
  children,
}: {
  className?: string;
  children: ReactNode;
}) {
  return (
    <div
      className={cn(
        "flex flex-wrap items-center justify-end gap-3 border-t border-border/60 px-5 py-3.5",
        className,
      )}
    >
      {children}
    </div>
  );
}
