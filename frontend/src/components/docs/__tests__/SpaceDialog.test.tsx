// @vitest-environment jsdom
import { describe, expect, it, vi } from 'vitest'
import type { DocsSpace } from '@/lib/docsTypes'
import { button, choose, click, fill, setupDocsForm, submit } from './docsFormTestUtils'

const mocks = vi.hoisted(() => ({
  create: vi.fn(),
  update: vi.fn(),
}))

vi.mock('@/hooks/queries', () => ({
  useCreateDocsSpace: () => ({ mutateAsync: mocks.create, isPending: false }),
  useUpdateDocsSpace: () => ({ mutateAsync: mocks.update, isPending: false }),
  useDocsHelpcenterLocales: () => ({ data: { default_locale: 'en', enabled_locales: ['en'] } }),
}))
vi.mock('@/hooks/useWorkspaceTeams', () => ({ useWorkspaceTeams: () => ({ teams: [{ id: 'ops', name: 'Ops' }, { id: 'docs', name: 'Docs' }] }) }))
vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }))

import { SpaceDialog } from '../SpaceDialog'

const space: DocsSpace = {
  id: 'space-1', workspace_id: 'ws', team_ids: [], name: 'Guides', slug: 'guides', visibility: 'workspace_wide',
  type: 'external_capable', helpcenter_audience: 'public', is_system: false, position: 0, created_by: 'u',
  created_at: '2026-10-27T00:00:00Z', updated_at: '2026-10-27T00:00:00Z',
}

describe('SpaceDialog', () => {
  const render = setupDocsForm()

  it('limits published articles to signed-in customers and explains what moves', async () => {
    await render(<SpaceDialog wsId="ws" open onOpenChange={vi.fn()} space={space} />)
    expect(button('#space-readers').textContent).toBe('Everyone')
    await choose('#space-readers', 'Signed-in customers')
    expect(document.body.textContent).toContain('Published articles will leave the public help center')
    await click(submit())
    expect(mocks.update).toHaveBeenCalledWith(expect.objectContaining({ id: space.id, helpcenter_audience: 'customers' }))
  })

  it('shows the impact of making articles public or switching to an internal space', async () => {
    await render(<SpaceDialog wsId="ws" open onOpenChange={vi.fn()} space={{ ...space, helpcenter_audience: 'customers' }} />)
    await choose('#space-readers', 'Everyone')
    expect(document.body.textContent).toContain('Saving will make published articles in this space public.')
    await click(button('[aria-label="Space type"] button'))
    expect(document.querySelector('#space-readers')).toBeNull()
    expect(document.body.textContent).toContain('Saving will unpublish')
  })

  it('never widens access implicitly when the last team is removed', async () => {
    await render(<SpaceDialog wsId="ws" open onOpenChange={vi.fn()} space={{ ...space, visibility: 'team_only', team_ids: ['ops'] }} />)
    await choose('#space-teams', 'Ops, selected')
    expect(submit().disabled).toBe(true)
    expect(document.querySelector('[role="alert"]')?.textContent).toContain('Choose a team')
    await choose('#space-teams', 'All teams')
    await click(submit())
    expect(mocks.update).toHaveBeenCalledWith(expect.objectContaining({
      visibility: 'workspace_wide', team_ids: [], set_team_ids: true,
    }))
  })

  it('asks no audience for an internal space and saves all selected teams', async () => {
    const onOpenChange = vi.fn()
    await render(<SpaceDialog wsId="ws" open onOpenChange={onOpenChange} />)
    expect(document.body.textContent).not.toContain('Readers')
    fill('#space-name', ' Runbooks ')
    await choose('#space-teams', 'Docs')
    await choose('#space-teams', 'Ops')
    await click(submit())
    expect(mocks.create).toHaveBeenCalledWith(expect.objectContaining({
      name: 'Runbooks', visibility: 'team_only', team_ids: ['docs', 'ops'], type: 'internal',
    }))
    expect(onOpenChange).toHaveBeenCalledWith(false)
  })
})
