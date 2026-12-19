import { UserAvatar } from './UserAvatar'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { formatAssignableMemberName, isDeactivatedMember } from '@/lib/assignableMembers'
import { cn } from '@/lib/utils'
import type { AssignableMember } from '@/lib/types'

interface OwnerAvatarStackProps {
  memberIds: string[]
  nameMap?: Map<string, string>
  members?: AssignableMember[]
  size?: 'sm' | 'md'
  max?: number
  className?: string
  singleAvatarClassName?: string
  singleFallbackClassName?: string
  showSingleName?: boolean
  showHoverList?: boolean
}

function memberName(member: AssignableMember | undefined, fallback: string) {
  return member ? formatAssignableMemberName(member) || fallback : fallback
}

function ownerTooltipContent(ids: string[], memberById: Map<string, AssignableMember>, nameMap?: Map<string, string>) {
  return (
    <div data-owner-hover-list className="flex flex-col gap-1">
      {ids.map((id) => {
        const member = memberById.get(id)
        const name = memberName(member, nameMap?.get(id) ?? 'Unknown owner')
        return (
          <div key={id} className="flex min-w-0 items-center gap-2">
            <UserAvatar
              name={member?.display_name || name}
              avatarUrl={member?.avatar_url}
              avatarStyle={member?.avatar_style}
              avatarSeed={member?.avatar_seed}
              avatarBackgroundMode={member?.avatar_background_mode}
              avatarBackgroundColor={member?.avatar_background_color}
              className={cn('h-5 w-5', isDeactivatedMember(member) && 'grayscale')}
              fallbackClassName="text-[8px]"
            />
            <span className="truncate text-xs">{name}</span>
          </div>
        )
      })}
    </div>
  )
}

export function OwnerAvatarStack({
  memberIds,
  nameMap,
  members,
  size = 'sm',
  max = 3,
  className,
  singleAvatarClassName,
  singleFallbackClassName,
  showSingleName = true,
  showHoverList = true,
}: OwnerAvatarStackProps) {
  const ids = memberIds.filter(Boolean)
  const memberById = new Map((members ?? []).map((member) => [member.id, member]))
  const visibleIds = ids.slice(0, max)
  const overflow = Math.max(0, ids.length - visibleIds.length)
  const names = ids.map((id) => memberName(memberById.get(id), nameMap?.get(id) ?? 'Unknown owner'))
  const avatarSize = size === 'md' ? 'h-7 w-7' : 'h-6 w-6'
  const singleName = names[0]

  if (ids.length === 0) {
    return null
  }

  if (ids.length === 1 && showSingleName) {
    const member = memberById.get(ids[0])
    const deactivated = isDeactivatedMember(member)
    return (
      <div
        data-owner-avatar-stack
        className={cn('inline-flex min-w-0 items-center gap-1.5', deactivated && 'text-muted-foreground', className)}
        aria-label={singleName}
      >
        <span data-owner-avatar className="inline-flex shrink-0">
          <UserAvatar
            name={member?.display_name || singleName}
            avatarUrl={member?.avatar_url}
            avatarStyle={member?.avatar_style}
            avatarSeed={member?.avatar_seed}
            avatarBackgroundMode={member?.avatar_background_mode}
            avatarBackgroundColor={member?.avatar_background_color}
            className={cn(singleAvatarClassName ?? avatarSize, deactivated && 'grayscale')}
            fallbackClassName={singleFallbackClassName}
          />
        </span>
        <span data-owner-single-name title={singleName} className="flex min-w-0 items-baseline gap-0.5">
          <span className="truncate">{deactivated ? member?.display_name || member?.email : singleName}</span>
          {deactivated && <span className="shrink-0 text-[11px] tracking-tight"> (Deactivated)</span>}
        </span>
      </div>
    )
  }

  const stack = (
    <div
      data-owner-avatar-stack
      className={cn('inline-flex items-center', className)}
      aria-label={names.join(', ')}
    >
      {visibleIds.map((id, index) => (
        <span key={id} data-owner-avatar className={cn('inline-flex', index > 0 && '-ml-1.5')}>
          <UserAvatar
            name={memberById.get(id)?.display_name || names[index]}
            avatarUrl={memberById.get(id)?.avatar_url}
            avatarStyle={memberById.get(id)?.avatar_style}
            avatarSeed={memberById.get(id)?.avatar_seed}
            avatarBackgroundMode={memberById.get(id)?.avatar_background_mode}
            avatarBackgroundColor={memberById.get(id)?.avatar_background_color}
            className={cn(avatarSize, 'border-border/30', isDeactivatedMember(memberById.get(id)) && 'grayscale')}
          />
        </span>
      ))}
      {overflow > 0 ? (
        <span
          data-owner-overflow
          className={cn(
            '-ml-1.5 inline-flex items-center justify-center rounded-full border border-border/30 bg-muted text-[10px] font-semibold text-muted-foreground shadow-sm ring-1 ring-background/80',
            avatarSize,
          )}
        >
          +{overflow}
        </span>
      ) : null}
    </div>
  )

  if (!showHoverList) {
    return stack
  }

  return (
    <Tooltip>
      <TooltipTrigger asChild>{stack}</TooltipTrigger>
      <TooltipContent side="top" className="max-w-56 items-stretch">
        {ownerTooltipContent(ids, memberById, nameMap)}
      </TooltipContent>
    </Tooltip>
  )
}
