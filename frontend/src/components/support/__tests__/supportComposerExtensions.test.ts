// @vitest-environment jsdom
import { Editor, type Content } from '@tiptap/core';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import Markdown from 'react-markdown';
import remarkGfm from 'remark-gfm';
import { afterEach, describe, expect, it } from 'vitest';
import { createSupportComposerExtensions, normalizeSupportLinkInput } from '../supportComposerExtensions';

let editor: Editor | undefined;
afterEach(() => editor?.destroy());

function createEditor(content: Content = '') {
  editor = new Editor({ extensions: createSupportComposerExtensions(), content });
  return editor;
}

function hrefs(instance: Editor) {
  const element = document.createElement('div');
  element.innerHTML = instance.getHTML();
  return [...element.querySelectorAll('a')].map(link => link.getAttribute('href'));
}

describe('support composer table paste', () => {
  const rows = [['Invoice', 'Status'], ['INV-101', 'Paid'], ['INV-102', 'Pending']];
  const markdown = '| Invoice | Status |\n| --- | --- |\n| INV-101 | Paid |\n| INV-102 | Pending |';
  const html = '<table><tr><th>Invoice</th><th>Status</th></tr><tr><td>INV-101</td><td>Paid</td></tr><tr><td>INV-102</td><td>Pending</td></tr></table>';

  function tableRows(root: Element) {
    return [...root.querySelectorAll<HTMLTableRowElement>('table tr')].map(row => [...row.cells].map(cell => cell.textContent));
  }

  it.each([
    ['Markdown source', 'text/plain', markdown],
    ['a copied table', 'text/html', html],
    ['cells copied without header formatting', 'text/html', html.replaceAll('th>', 'td>')],
  ])('preserves %s in the editor, sent message, and reopened draft', (_, mime, value) => {
    const instance = createEditor();
    const event = new Event('paste', { bubbles: true, cancelable: true });
    Object.defineProperty(event, 'clipboardData', { value: {
      getData: (type: string) => type === mime ? value : '',
    } });
    instance.view.dom.dispatchEvent(event);
    expect(tableRows(instance.view.dom)).toEqual(rows);

    const saved = (instance.storage as unknown as { markdown: { getMarkdown(): string } }).markdown.getMarkdown();
    const message = document.createElement('div');
    message.innerHTML = renderToStaticMarkup(createElement(Markdown, { remarkPlugins: [remarkGfm] }, saved));
    expect(tableRows(message)).toEqual(rows);
    instance.commands.setContent(saved);
    expect(tableRows(instance.view.dom)).toEqual(rows);
  });

  it('keeps formatting, literal pipes and empty cells when saving a draft', () => {
    const instance = createEditor('| Invoice | Amount |\n| --- | ---: |\n| **A \\| B** | |');
    const saved = (instance.storage as unknown as { markdown: { getMarkdown(): string } }).markdown.getMarkdown();
    instance.commands.setContent(saved);
    expect(tableRows(instance.view.dom)).toEqual([['Invoice', 'Amount'], ['A | B', '']]);
    expect(instance.view.dom.querySelector('td strong')?.textContent).toBe('A | B');
    expect(instance.view.dom.querySelectorAll('th')[1]?.style.textAlign).toBe('right');
  });
});

describe('support composer links', () => {
  it('uses HTTPS when a bare domain is typed', () => {
    const instance = createEditor();
    instance.view.dispatch(instance.state.tr.insertText('help.example.com '));
    expect(hrefs(instance)).toEqual(['https://help.example.com']);
  });

  it('uses HTTPS in drafts, inserted Markdown, and pasted text', () => {
    const instance = createEditor('Visit **help.example.com** for help.');
    expect(hrefs(instance)).toEqual(['https://help.example.com']);
    expect(instance.getHTML()).toContain('<strong>');
    instance.commands.setContent('Visit www.example.com/path.');
    expect(hrefs(instance)).toEqual(['https://www.example.com/path']);
    instance.commands.setContent('');
    const paste = new Event('paste', { bubbles: true, cancelable: true });
    Object.defineProperty(paste, 'clipboardData', { value: {
      getData: (type: string) => type === 'text/plain' ? 'Visit **help.example.com/docs** for help.' : '',
    } });
    instance.view.dom.dispatchEvent(paste);
    expect(hrefs(instance)).toEqual(['https://help.example.com/docs']);
    expect(instance.getHTML()).toContain('<strong>');
  });

  it('preserves explicit HTTP, HTTPS, email, and relative links', () => {
    const instance = createEditor('http://example.com https://example.org user@example.com [Article](/docs/article)');
    expect(hrefs(instance)).toEqual(['http://example.com', 'https://example.org', 'mailto:user@example.com', '/docs/article']);
    instance.commands.setContent('[Named link](http://example.com) and `help.example.com`');
    expect(hrefs(instance)).toEqual(['http://example.com']);
  });

  it('keeps the HTTPS URL when a draft is saved and restored', () => {
    const instance = createEditor('help.example.com');
    const markdown = (instance.storage as unknown as { markdown: { getMarkdown(): string } }).markdown.getMarkdown();
    expect(markdown).toContain('(https://help.example.com)');
    instance.commands.setContent(markdown);
    expect(hrefs(instance)).toEqual(['https://help.example.com']);
  });

  it.each([
    'https://contentstudio.io/?_ptxn=txn_01m4tvpfyjv4rq2v9qky346agq',
    'https://example.com/_files/a*b?first=one&second=two#_section',
  ])('preserves pasted URL %s in replies, notes, and restored drafts', (url) => {
    const instance = createEditor();
    const paste = new Event('paste', { bubbles: true, cancelable: true });
    Object.defineProperty(paste, 'clipboardData', { value: {
      getData: (type: string) => type === 'text/plain' ? url : '',
    } });
    instance.view.dom.dispatchEvent(paste);
    expect(hrefs(instance)).toEqual([url]);

    const markdown = (instance.storage as unknown as { markdown: { getMarkdown(): string } }).markdown.getMarkdown();
    const rendered = document.createElement('div');
    rendered.innerHTML = renderToStaticMarkup(createElement(Markdown, { remarkPlugins: [remarkGfm] }, markdown));
    expect(rendered.querySelector('a')?.getAttribute('href')).toBe(url);
    expect(rendered.textContent).toBe(url);
    instance.commands.setContent(markdown);
    expect(hrefs(instance)).toEqual([url]);
    expect(instance.getText()).toBe(url);
  });

  it('preserves literal Markdown characters in ordinary text and named links', () => {
    const instance = createEditor({
      type: 'doc', content: [{ type: 'paragraph', content: [
        { type: 'text', text: '*literal* _text_ <tag> ' },
        { type: 'text', text: '_billing_', marks: [{ type: 'link', attrs: { href: 'https://example.com/?_ref=one' } }] },
      ] }],
    });
    const text = instance.getText();
    const markdown = (instance.storage as unknown as { markdown: { getMarkdown(): string } }).markdown.getMarkdown();
    instance.commands.setContent(markdown);
    expect(instance.getText()).toBe(text);
    expect(hrefs(instance)).toEqual(['https://example.com/?_ref=one']);
    expect(instance.getHTML()).not.toMatch(/<(em|strong|tag)>/);
  });

  it.each([
    [' help.example.com/docs ', 'https://help.example.com/docs'],
    ['//help.example.com/docs', 'https://help.example.com/docs'],
    ['http://example.com', 'http://example.com'],
    ['https://example.com', 'https://example.com'],
    ['mailto:user@example.com', 'mailto:user@example.com'],
    ['tel:+123456789', 'tel:+123456789'],
    ['/docs/article', '/docs/article'],
    ['../article', '../article'],
    ['#section', '#section'],
    ['', ''],
  ])('normalizes manually entered link %s without changing explicit destinations', (input, expected) => {
    expect(normalizeSupportLinkInput(input)).toBe(expected);
  });
});

describe('support composer formatting round trip', () => {
  const markdownOf = (instance: Editor) =>
    (instance.storage as unknown as { markdown: { getMarkdown(): string } }).markdown.getMarkdown();
  const text = (value: string, marks: string[] = []) => ({ type: 'text', text: value, marks: marks.map(type => ({ type })) });
  const paragraph = (...content: object[]) => ({ type: 'paragraph', content });

  it('saves underline as <u> and reopens it as underline', () => {
    const instance = createEditor({ type: 'doc', content: [paragraph(text('Please '), text('read this', ['underline']), text(' first'))] });
    const markdown = markdownOf(instance);
    expect(markdown).toBe('Please <u>read this</u> first');
    instance.commands.setContent(markdown);
    expect(instance.view.dom.querySelector('u')?.textContent).toBe('read this');
  });

  it('keeps typed tags as text, not formatting', () => {
    const instance = createEditor({ type: 'doc', content: [paragraph(text('Type <u> and <br> here'))] });
    const markdown = markdownOf(instance);
    expect(markdown).toBe('Type &lt;u&gt; and &lt;br&gt; here');
    instance.commands.setContent(markdown);
    expect(instance.getText()).toBe('Type <u> and <br> here');
    expect(instance.view.dom.querySelector('u, br')).toBeNull();
  });

  it('keeps two paragraphs in a table cell on separate lines', () => {
    const cell = (type: string, ...content: object[]) => ({ type, content });
    const instance = createEditor({ type: 'doc', content: [{ type: 'table', content: [
      { type: 'tableRow', content: [cell('tableHeader', paragraph(text('Step'))), cell('tableHeader', paragraph(text('Notes')))] },
      { type: 'tableRow', content: [cell('tableCell', paragraph(text('1'))), cell('tableCell', paragraph(text('First line')), paragraph(text('Second line')))] },
    ] }] });
    const markdown = markdownOf(instance);
    expect(markdown).toContain('| 1 | First line<br>Second line |');
    instance.commands.setContent(markdown);
    const notes = instance.view.dom.querySelectorAll('td')[1];
    expect(notes?.querySelector('br')).not.toBeNull();
    expect(notes?.textContent).toBe('First lineSecond line');
  });

  it('saves a divider line', () => {
    const instance = createEditor({ type: 'doc', content: [paragraph(text('a')), { type: 'horizontalRule' }, paragraph(text('b'))] });
    expect(markdownOf(instance)).toBe('a\n\n---\n\nb');
  });
});
