import { cn } from '@/lib/utils';

export function ClientSourceLabel({ name, className }: { name: string; className?: string }) {
  return <span className={cn('text-[11px] text-muted-foreground [overflow-wrap:anywhere]', className)}>via {name}</span>;
}
