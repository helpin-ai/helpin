type Step = {
  id: string;
  name: string;
  color?: string | null;
  alternative?: boolean;
};

/** Keep each separator with the step it introduces when the sequence wraps. */
export function WorkflowSequence({ steps }: { steps: readonly Step[] }) {
  return (
    <span className="flex min-w-0 flex-wrap items-center gap-x-1.5 gap-y-1">
      {steps.map((step, index) => (
        <span key={step.id} className="inline-flex min-w-0 max-w-full items-center gap-1">
          {index > 0 && (
            <span className="text-quiet-text-tertiary">
              {step.alternative ? 'or' : '→'}
            </span>
          )}
          <span className="size-2 shrink-0 rounded-full" style={{ backgroundColor: step.color ?? '#9ca3af' }} />
          <span className="min-w-0 wrap-anywhere">{step.name}</span>
        </span>
      ))}
    </span>
  );
}
