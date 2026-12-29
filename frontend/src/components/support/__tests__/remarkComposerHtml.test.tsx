// @vitest-environment jsdom
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import Markdown from 'react-markdown';
import remarkGfm from 'remark-gfm';
import { describe, expect, it } from 'vitest';
import { remarkComposerHtml } from '../remarkComposerHtml';
import { stripComposerMarkup } from '../replyPreviewContent';

const render = (markdown: string) =>
  renderToStaticMarkup(createElement(Markdown, { remarkPlugins: [remarkGfm, remarkComposerHtml] }, markdown));

describe('remarkComposerHtml', () => {
  it('shows composer underline', () => {
    expect(render('Please <u>read this</u> first')).toBe('<p>Please <u>read this</u> first</p>');
  });

  it('keeps underline inside bold', () => {
    expect(render('**<u>both</u>**')).toBe('<p><strong><u>both</u></strong></p>');
  });

  it('turns a table cell <br> into a line break', () => {
    expect(render('| Notes |\n| --- |\n| one<br>two |')).toMatch(/<td>one<br\/>\s*two<\/td>/);
  });

  it('does not render other HTML', () => {
    const html = render('<script>alert(1)</script> and <b>x</b>');
    expect(html).not.toContain('<script>');
    expect(html).not.toContain('<b>');
  });

  it('ignores an unclosed <u>', () => {
    expect(render('a <u> b')).not.toContain('<u>');
  });
});

describe('stripComposerMarkup', () => {
  it('matches what the server sends to chat', () => {
    expect(stripComposerMarkup('Hi <u>there</u> | a<br>b |')).toBe('Hi there | a b |');
  });

  it('cleans list and draft previews', () => {
    expect(stripComposerMarkup('Please <u>read</u> this<br />now')).toBe('Please read this now');
  });

  it('preserves code inside quotes and indented blocks', () => {
    expect(stripComposerMarkup('> ~~~html\n> <u>x</u><br>\n> ~~~\n<u>ok</u>')).toBe('> ~~~html\n> <u>x</u><br>\n> ~~~\nok');
    expect(stripComposerMarkup('    <u>x</u>\n\n<u>ok</u>')).toBe('    <u>x</u>\n\nok');
  });

  it('keeps tags inside code, like the server', () => {
    expect(stripComposerMarkup('Use `<br>` and <u>this</u>')).toBe('Use `<br>` and this');
    expect(stripComposerMarkup('<u>Hi</u>\n```html\n<u>a</u><br>\n```\n<br>')).toBe('Hi\n```html\n<u>a</u><br>\n```\n ');
    expect(stripComposerMarkup('a ` <u>b</u>')).toBe('a ` b');
    expect(stripComposerMarkup('\\`<u>b</u>`')).toBe('\\`b`');
  });
});
