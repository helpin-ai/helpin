import { describe, expect, it } from 'vitest'

import { normalizeTagColor, TAG_COLOR_PALETTE, tagColorFromName } from '../tagColor'

describe('tag colours', () => {
  it('gives the same name the same palette colour', () => {
    expect(tagColorFromName('Enterprise')).toBe(tagColorFromName('enterprise '))
    expect(TAG_COLOR_PALETTE).toContain(tagColorFromName('Enterprise'))
  })

  it('accepts 3- and 6-digit hex colours with or without #', () => {
    expect(normalizeTagColor('2563EB')).toBe('#2563eb')
    expect(normalizeTagColor('#abc')).toBe('#aabbcc')
    expect(normalizeTagColor('not-a-color')).toBeNull()
  })

})
