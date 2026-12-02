export function ClientSourceLabel({ name }: { name: string }) {
  return <span className="text-[11px] text-muted-foreground [overflow-wrap:anywhere]">via {name}</span>;
}
