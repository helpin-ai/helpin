// @vitest-environment jsdom
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { FormActions } from '../form-actions';

describe('FormActions', () => {
  let container: HTMLDivElement;
  let root: Root;

  beforeEach(() => {
    vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true);
    container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
  });

  afterEach(() => {
    act(() => root.unmount());
    container.remove();
    vi.unstubAllGlobals();
  });

  it('lets Cancel bypass validation and keeps submission explicit', () => {
    const cancel = vi.fn();
    const submit = vi.fn();
    const render = (disabled: boolean) => act(() => root.render(
      <form onSubmit={event => { event.preventDefault(); submit(); }}>
        <FormActions type="submit" disabled={disabled} onCancel={cancel}>Create team</FormActions>
      </form>,
    ));
    render(true);
    const [secondary, primary] = container.querySelectorAll('button');
    secondary.click();
    primary.click();
    expect(cancel).toHaveBeenCalledOnce();
    expect(submit).not.toHaveBeenCalled();
    render(false);
    primary.click();
    expect(submit).toHaveBeenCalledOnce();
  });

  it('names the spinner and prevents duplicate actions while sending', () => {
    const send = vi.fn();
    const render = (pending: boolean) => act(() => root.render(
      <FormActions pending={pending} onClick={send} spinnerOnly pendingLabel="Sending…">Send</FormActions>,
    ));
    render(true);
    const primary = container.querySelector('button')!;
    expect(primary.getAttribute('aria-busy')).toBe('true');
    expect(primary.getAttribute('aria-label')).toBe('Sending…');
    primary.click();
    expect(send).not.toHaveBeenCalled();
    render(false);
    expect(primary.getAttribute('aria-busy')).toBe('false');
    expect(primary.hasAttribute('aria-label')).toBe(false);
    primary.click();
    expect(send).toHaveBeenCalledOnce();
  });

  it('never submits the parent form from a confirmation button', () => {
    const confirm = vi.fn();
    const submit = vi.fn();
    act(() => root.render(
      <form onSubmit={event => { event.preventDefault(); submit(); }}>
        <FormActions destructive onClick={confirm}>Delete label</FormActions>
      </form>,
    ));
    container.querySelector('button')!.click();
    expect(confirm).toHaveBeenCalledOnce();
    expect(submit).not.toHaveBeenCalled();
  });
});
