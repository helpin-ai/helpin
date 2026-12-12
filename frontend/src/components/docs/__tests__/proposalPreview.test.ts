import { describe, expect, it } from 'vitest'
import { markdownImageLineNode } from '../proposalPreview'

describe('markdownImageLineNode', () => {
  it('reads an image line', () => {
    expect(markdownImageLineNode('![Settings page](helpin://artifacts/abc)')).toEqual({
      type: 'image',
      attrs: { alt: 'Settings page', src: 'helpin://artifacts/abc' },
    })
  })

  it('ignores text and inline images', () => {
    expect(markdownImageLineNode('Step 2: click Save.')).toBeNull()
    expect(markdownImageLineNode('See ![icon](https://example.com/a.png) here')).toBeNull()
  })
})
