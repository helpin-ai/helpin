// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { beginSlackTaskReplies, finishSlackTaskReplies } from '../slackTaskReplyAuthorization'
import { slackService } from '../services/slackService'

vi.mock('../services/slackService', () => ({
  slackService: { authorizeTaskReplies: vi.fn(), completeTaskReplies: vi.fn() },
}))

const flow = { workspaceId: 'w1', slug: 'project' }
const state = 'reply-test'
const url = 'https://slack.com/oauth/v2/authorize?user_scope=chat%3Awrite&state=' + state
const location = { assign: vi.fn(), replace: vi.fn() }

beforeEach(() => {
  vi.stubGlobal('window', { location })
  vi.mocked(slackService.authorizeTaskReplies).mockResolvedValue({ url })
})

afterEach(() => {
  sessionStorage.clear()
  vi.unstubAllGlobals()
  vi.clearAllMocks()
})

it('returns members to their settings and keeps workspace installation state separate', async () => {
  sessionStorage.setItem('slack-install', 'other-flow')
  await beginSlackTaskReplies(flow)
  expect(location.assign).toHaveBeenCalledWith(url)
  const params = new URLSearchParams({ state, code: 'code' })
  await finishSlackTaskReplies(params)
  expect(slackService.completeTaskReplies).toHaveBeenCalledWith('w1', 'code', state)
  expect(location.replace).toHaveBeenCalledWith('/w/project/settings/notifications?slack=task-replies')
  expect(sessionStorage.getItem('slack-install')).toBe('other-flow')
  await expect(finishSlackTaskReplies(params)).rejects.toThrow('expired')
  expect(slackService.completeTaskReplies).toHaveBeenCalledTimes(1)
})

it('does not exchange an unrelated state or a declined permission after pairing', async () => {
  await beginSlackTaskReplies({ workspaceId: 'w1', paired: true, note: true })
  await expect(finishSlackTaskReplies(new URLSearchParams({ state: 'reply-other', code: 'code' }))).rejects.toThrow('expired')
  const result = await finishSlackTaskReplies(new URLSearchParams({ state, error: 'access_denied' }))
  expect(result).toContain('save your original note')
  expect(result).toContain('not granted')
  expect(slackService.completeTaskReplies).not.toHaveBeenCalled()
})
