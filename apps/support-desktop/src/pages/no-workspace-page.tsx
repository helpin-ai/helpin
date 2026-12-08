import { useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { PublicPageShell } from '@/components/layout/PublicPageShell'
import { Button } from '@/components/ui/button'
import { Card, CardDescription, CardFooter, CardHeader, CardTitle } from '@/components/ui/card'
import { useAuthStore } from '@/stores/authStore'
import { openWorkspaceWebUrl } from '@desktop/lib/webApp'

/** Shown only to people who belong to no workspace; everyone else lands in an inbox. */
export function NoWorkspacePage() {
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const signOut = useAuthStore((state) => state.signOut)

  return (
    <PublicPageShell websiteLinks={false}>
      <Card className="w-full">
        <CardHeader className="text-center">
          <CardTitle role="heading" aria-level={1} className="text-2xl">No workspace yet</CardTitle>
          <CardDescription>
            Create a workspace in the Helpin web app, or ask your admin to invite you. Then come back here.
          </CardDescription>
        </CardHeader>
        <CardFooter className="mt-4 flex flex-col gap-3">
          <Button className="w-full" onClick={() => openWorkspaceWebUrl('/onboarding?step=website')}>
            Create a workspace
          </Button>
          <Button
            variant="outline"
            className="w-full"
            onClick={async () => {
              await queryClient.invalidateQueries({ queryKey: ['desktop-index-workspaces'] })
              await navigate({ to: '/' })
            }}
          >
            Check again
          </Button>
          <button type="button" className="text-sm text-muted-foreground hover:text-foreground" onClick={() => void signOut()}>
            Sign out
          </button>
        </CardFooter>
      </Card>
    </PublicPageShell>
  )
}
