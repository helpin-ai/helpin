import { describe, expect, it } from 'vitest'
import { markdownImageLineNode, proposalDiffRows } from '../proposalPreview'

describe('proposalDiffRows', () => {
  it('ignores the anchor text for an insert', () => {
    const rows = proposalDiffRows('insert_after', 'Anchor', 'New one\n\nNew two')
    expect(rows.filter((row) => row.kind === 'deleted')).toEqual([])
    expect(rows.filter((row) => row.kind === 'added').map((row) => row.text)).toEqual(['New one', 'New two'])
  })

  it('shows only removed lines for a delete', () => {
    expect(proposalDiffRows('delete_block', 'Old note', '').map((row) => [row.kind, row.text]))
      .toEqual([['deleted', 'Old note']])
  })

  it('keeps both sides for a block replacement', () => {
    expect(proposalDiffRows('block', 'Old text', 'New text').map((row) => row.kind))
      .toEqual(['deleted', 'added'])
  })
})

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
