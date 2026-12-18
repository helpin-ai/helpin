import { describe, expect, it } from 'vitest'
import { waitingDuration } from '../conversationWaiting'

describe('waitingDuration', () => {
  const since = '2026-12-17T22:00:00Z'
  const start = Date.parse(since)

  it('shows sub-minute waits only in the popover and never displays negative time', () => {
    for (const delta of [-1000, 0, 59999]) {
      const elapsed = waitingDuration(since, start + delta)
      expect(elapsed?.short).toBeUndefined()
      expect(elapsed?.precise).toBe('<1m')
    }
    expect(waitingDuration(since, start + 60000)?.short).toBe('1m')
  })

  it('uses the largest whole unit on the toolbar and includes remaining time in the popover', () => {
    expect(waitingDuration(since, start + (1440 + 123) * 60000)).toEqual({
      short: '1d', precise: '1d 2h 3m', spoken: '1 day, 2 hours, 3 minutes',
    })
    expect(waitingDuration(null, start)).toBeNull()
    expect(waitingDuration('invalid', start)).toBeNull()
  })
})
