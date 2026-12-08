import type { User, Workspace } from '@/lib/types'

// Per user, so a second account on the same Mac doesn't land in the first one's workspace.
const storageKey = (userId: string) => `helpin_desktop_last_workspace:${userId}`

export function rememberLastWorkspace(userId: string, slug: string) {
  try { localStorage.setItem(storageKey(userId), slug) } catch { /* storage may be unavailable */ }
}

/** The workspace the app opens: the last one used here, else the user's default, else the first. */
export function pickLandingWorkspace(workspaces: Workspace[], user: User | null): Workspace | null {
  let lastSlug: string | null = null
  if (user) {
    try { lastSlug = localStorage.getItem(storageKey(user.id)) } catch { /* storage may be unavailable */ }
  }
  return workspaces.find((workspace) => workspace.slug === lastSlug)
    ?? workspaces.find((workspace) => workspace.id === user?.default_workspace_id)
    ?? workspaces[0]
    ?? null
}
