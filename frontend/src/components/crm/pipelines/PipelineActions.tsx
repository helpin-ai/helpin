import { useId } from "react";
import { QuietIconAction } from "@/components/design-system/quiet";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Delete01Icon, MoreHorizontalIcon, PencilEdit01Icon } from "@/lib/icons";

type Props = {
  kind: "pipeline" | "stage";
  name: string;
  disabled: boolean;
  deleteBlock: string | null;
  onEdit: () => void;
  onDelete: () => void;
};

export function PipelineActions({ kind, name, disabled, deleteBlock, onEdit, onDelete }: Props) {
  const reasonId = useId();
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <QuietIconAction
          type="button"
          className="relative size-8 text-quiet-text-secondary"
          aria-label={`Actions for ${kind} ${name}`}
          disabled={disabled}
        >
          <MoreHorizontalIcon aria-hidden />
        </QuietIconAction>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className={deleteBlock ? "w-60" : undefined}>
        <DropdownMenuItem disabled={disabled} onSelect={onEdit}>
          <PencilEdit01Icon aria-hidden />
          Edit {kind}
        </DropdownMenuItem>
        <DropdownMenuSeparator />
        <DropdownMenuItem
          variant="destructive"
          disabled={disabled || !!deleteBlock}
          aria-describedby={deleteBlock ? reasonId : undefined}
          onSelect={onDelete}
        >
          <Delete01Icon aria-hidden />
          Delete {kind}
        </DropdownMenuItem>
        {deleteBlock && (
          <p id={reasonId} className="px-2 pt-1 pb-2 text-xs leading-relaxed text-quiet-text-secondary">
            {deleteBlock}
          </p>
        )}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
