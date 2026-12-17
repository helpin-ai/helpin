import { describe, expect, it } from 'vitest';
import { getSupportInvestigationReport, getSupportReplyDraft } from '../supportInvestigationReport';

const report = "## What's happening\n\nThe post was saved as a draft.\n\n## Suggested reply\n\nOpen the post and click Schedule.\n\n## For engineering\n\n`ApprovalBuilder.php:233` skips drafts.";

describe('getSupportInvestigationReport', () => {
  it('splits engineering detail from the support summary', () => {
    const metadata = JSON.stringify({ report_format: 'support_v1', suggested_reply: 'Open the post and click Schedule.' });
    expect(getSupportInvestigationReport({ metadata }, report)).toEqual({
      summary: "## What's happening\n\nThe post was saved as a draft.\n\n## Suggested reply\n\nOpen the post and click Schedule.",
      engineering: '`ApprovalBuilder.php:233` skips drafts.',
      suggestedReply: 'Open the post and click Schedule.',
    });
  });

  it('keeps a note without the engineering heading whole', () => {
    const metadata = JSON.stringify({ report_format: 'support_v1' });
    expect(getSupportInvestigationReport({ metadata }, 'Translated summary')).toEqual({ summary: 'Translated summary', engineering: '', suggestedReply: '' });
  });

  it.each([
    ['older code check notes', JSON.stringify({ investigation_id: 'job' })],
    ['notes without metadata', undefined],
    ['unreadable metadata', '{'],
  ])('ignores %s', (_label, metadata) => {
    expect(getSupportInvestigationReport({ metadata }, report)).toBeNull();
  });
});

describe('getSupportReplyDraft', () => {
  it('returns trimmed suggested_reply when reply_draft is true', () => {
    const metadata = JSON.stringify({ reply_draft: true, suggested_reply: '  Thanks for reaching out!  ' });
    expect(getSupportReplyDraft({ metadata })).toBe('Thanks for reaching out!');
  });

  it.each([
    ['regular internal note', JSON.stringify({ ai_assisted: true })],
    ['reply_draft false', JSON.stringify({ reply_draft: false, suggested_reply: 'Hello' })],
    ['empty draft', JSON.stringify({ reply_draft: true, suggested_reply: '   ' })],
    ['unreadable metadata', '{'],
  ])('returns empty string for %s', (_label, metadata) => {
    expect(getSupportReplyDraft({ metadata })).toBe('');
  });
});
