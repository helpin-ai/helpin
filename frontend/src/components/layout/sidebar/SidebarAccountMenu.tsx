import { useContext } from 'react';
import { KEYBOARD_SHORTCUTS_KEY } from '@/lib/keyboardShortcuts';
import { KeyboardShortcutsContext } from '../workspaceShortcuts';
import { reloadToUpdate, useAppUpdate } from '@/lib/appUpdates';
import { ArrowReloadHorizontalIcon, HelpCircleIcon, KeyboardIcon, Logout01Icon, Setting07Icon, Shield01Icon, UserIcon, UserGroupIcon } from '@/lib/icons';
import { Avatar, AvatarFallback, AvatarImage } from '@/components/ui/avatar';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { resolveTeamMemberAvatarSrc } from '@/lib/teamMemberAvatar';
import { useTheme } from 'next-themes';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuShortcut,
  DropdownMenuSub,
  DropdownMenuSubContent,
  DropdownMenuSubTrigger,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';

const themeOptions = [
  { value: 'light', label: 'Light' },
  { value: 'dark', label: 'Dark' },
  { value: 'system', label: 'System' },
];

type SupportPresence = {
  status: 'online' | 'away' | 'offline';
  manual_status?: 'online' | 'away' | 'offline' | 'auto' | null;
};

type SidebarAccountMenuProps = {
  user?: {
    full_name?: string | null;
    email?: string | null;
    avatar_url?: string | null;
    avatar_style?: string | null;
    avatar_seed?: string | null;
    avatar_background_mode?: string | null;
    avatar_background_color?: string | null;
  } | null;
  initials: string;
  presence: SupportPresence | null;
  selectedPresenceMode: 'online' | 'away' | 'offline' | 'auto';
  onPresenceChange: (value: 'online' | 'away' | 'offline' | 'auto') => void;
  onProfile: () => void;
  onSettings: () => void;
  /** Omit to hide "All Workspaces"; the desktop app switches workspaces from the sidebar. */
  onWorkspaces?: () => void;
  onGetHelp?: () => void;
  onSignOut: () => void;
  /** Admin console URL; shown only to platform admins on deployments that have one. */
  adminConsoleUrl?: string;
};

function getPresenceColor(status: SupportPresence['status']) {
  if (status === 'online') return 'bg-emerald-500';
  if (status === 'away') return 'bg-amber-500';
  return 'bg-slate-300 dark:bg-slate-600';
}

export function SidebarAccountMenu({
  user,
  initials,
  presence,
  selectedPresenceMode,
  onPresenceChange,
  onProfile,
  onSettings,
  onWorkspaces,
  onGetHelp,
  onSignOut,
  adminConsoleUrl,
}: SidebarAccountMenuProps) {
  const showShortcuts = useContext(KeyboardShortcutsContext)?.show;
  const updateAvailable = useAppUpdate(state => state.available);
  const avatarSrc = resolveTeamMemberAvatarSrc({
    avatarUrl: user?.avatar_url,
    avatarStyle: user?.avatar_style,
    avatarSeed: user?.avatar_seed,
    avatarBackgroundMode: user?.avatar_background_mode,
    avatarBackgroundColor: user?.avatar_background_color,
    fallbackSeed: user?.full_name ?? user?.email,
  });
  const { theme, setTheme } = useTheme();

  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <button
          type="button"
          className="relative rounded-full transition-opacity hover:opacity-80"
          aria-label="Account menu"
        >
          <Avatar className="size-8">
            <AvatarImage src={avatarSrc} alt={user?.full_name || user?.email || 'Account'} />
            <AvatarFallback className="text-[11px]">
              {initials}
            </AvatarFallback>
          </Avatar>
          {presence && (
            <span className={`absolute bottom-0 right-0 h-2.5 w-2.5 rounded-full border-2 border-background ${getPresenceColor(presence.status)}`} />
          )}
        </button>
      </DropdownMenuTrigger>
      <DropdownMenuContent side="right" align="end" className="w-56">
        <DropdownMenuLabel className="truncate">
          {user?.full_name || user?.email || 'Account'}
        </DropdownMenuLabel>
        <DropdownMenuSeparator />
        <DropdownMenuLabel className="pt-0.5 pb-1">Appearance</DropdownMenuLabel>
        <DropdownMenuRadioGroup
          aria-label="Appearance"
          value={theme ?? 'system'}
          onValueChange={setTheme}
          className="mx-2 grid grid-cols-3 gap-0.5 rounded-lg border border-border bg-muted p-0.5"
          onKeyDown={(event) => {
            if (event.key !== 'ArrowLeft' && event.key !== 'ArrowRight') return;
            const item = (event.target as HTMLElement).closest('[role="menuitemradio"]');
            const next = event.key === 'ArrowLeft' ? item?.previousElementSibling : item?.nextElementSibling;
            event.preventDefault();
            if (next instanceof HTMLElement) next.focus();
          }}
        >
          {themeOptions.map(({ value, label }) => (
            <DropdownMenuRadioItem
              key={value}
              value={value}
              onSelect={(event) => event.preventDefault()}
              className="justify-center rounded-md border border-transparent px-1 py-1 text-xs font-normal text-muted-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-inset data-[state=checked]:border-border data-[state=checked]:bg-popover data-[state=checked]:font-medium data-[state=checked]:text-foreground [&>[data-slot=dropdown-menu-radio-item-indicator]]:hidden"
            >
              {label}
            </DropdownMenuRadioItem>
          ))}
        </DropdownMenuRadioGroup>
        <DropdownMenuSeparator />
        {presence && (
          <DropdownMenuSub>
            <DropdownMenuSubTrigger>
              <span className="flex items-center gap-2">
                <span className={`h-2 w-2 rounded-full ${getPresenceColor(presence.status)}`} />
                <span>Support status</span>
              </span>
            </DropdownMenuSubTrigger>
            <DropdownMenuSubContent className="w-44">
              <DropdownMenuLabel className="text-xs font-medium text-muted-foreground">
                Set your status
              </DropdownMenuLabel>
              <DropdownMenuSeparator />
              <DropdownMenuRadioGroup
                value={selectedPresenceMode}
                onValueChange={(value) => onPresenceChange(value as 'online' | 'away' | 'offline' | 'auto')}
              >
                <Tooltip>
                  <TooltipTrigger asChild>
                    <DropdownMenuRadioItem value="auto">
                      Automatic
                      <HelpCircleIcon className="ml-auto h-3.5 w-3.5 text-muted-foreground" aria-hidden="true" />
                    </DropdownMenuRadioItem>
                  </TooltipTrigger>
                  <TooltipContent side="right" className="max-w-64">
                    Online while active in Helpin. Away after 5 minutes of inactivity,
                    or when you disconnect. Offline when disconnected with no activity
                    in the last 5 minutes.
                  </TooltipContent>
                </Tooltip>
                <Tooltip>
                  <TooltipTrigger asChild>
                    <DropdownMenuRadioItem value="online">
                      Online
                      <HelpCircleIcon className="ml-auto h-3.5 w-3.5 text-muted-foreground" aria-hidden="true" />
                    </DropdownMenuRadioItem>
                  </TooltipTrigger>
                  <TooltipContent side="right" className="max-w-64">
                    Online while you use Helpin. Away after 15 minutes of inactivity,
                    or when you close Helpin. Your choice is kept for when you come back.
                  </TooltipContent>
                </Tooltip>
                <DropdownMenuRadioItem value="away">Away</DropdownMenuRadioItem>
                <DropdownMenuRadioItem value="offline">Offline</DropdownMenuRadioItem>
              </DropdownMenuRadioGroup>
            </DropdownMenuSubContent>
          </DropdownMenuSub>
        )}
        {presence && <DropdownMenuSeparator />}
        <DropdownMenuItem onClick={onProfile}>
          <UserIcon className="h-4 w-4" />
          <span>Profile</span>
        </DropdownMenuItem>
        <DropdownMenuItem onClick={onSettings}>
          <Setting07Icon className="h-4 w-4" />
          <span>Settings</span>
        </DropdownMenuItem>
        {onWorkspaces && (
          <DropdownMenuItem onClick={onWorkspaces}>
            <UserGroupIcon className="h-4 w-4" />
            <span>All Workspaces</span>
          </DropdownMenuItem>
        )}
        {adminConsoleUrl && (
          <DropdownMenuItem asChild>
            <a href={adminConsoleUrl} target="_blank" rel="noopener noreferrer">
              <Shield01Icon className="h-4 w-4" />
              <span>Admin console</span>
            </a>
          </DropdownMenuItem>
        )}
        <DropdownMenuSeparator />
        {updateAvailable && (
          <DropdownMenuItem onSelect={() => { void reloadToUpdate(); }}>
            <ArrowReloadHorizontalIcon className="h-4 w-4" />
            <span>Update available</span>
            <span className="ml-auto underline underline-offset-2">Reload</span>
          </DropdownMenuItem>
        )}
        {showShortcuts && (
          <DropdownMenuItem onSelect={showShortcuts} aria-keyshortcuts={KEYBOARD_SHORTCUTS_KEY}>
            <KeyboardIcon className="h-4 w-4" />
            <span>Keyboard shortcuts</span>
            <DropdownMenuShortcut>{KEYBOARD_SHORTCUTS_KEY}</DropdownMenuShortcut>
          </DropdownMenuItem>
        )}
        {onGetHelp && <DropdownMenuItem onClick={onGetHelp}>
          <HelpCircleIcon className="h-4 w-4" />
          <span>Get Help</span>
        </DropdownMenuItem>}
        <DropdownMenuItem onClick={onSignOut} variant="destructive">
          <Logout01Icon className="h-4 w-4" />
          <span>Sign out</span>
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
