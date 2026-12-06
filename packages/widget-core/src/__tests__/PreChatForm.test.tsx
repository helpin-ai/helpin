import { describe, it, expect, vi } from 'vitest';
import { render, fireEvent, waitFor } from '@testing-library/preact';
import { PreChatForm } from '../components/PreChatForm';
import type { WidgetConfig } from '../types';

const mockConfig: WidgetConfig = {
  workspaceId: 'ws-1',
  workspaceName: 'Test Support',
  branding: {
    primaryColor: '#6366f1',
    welcomeMessage: 'Hi there',
    widgetPosition: 'bottom-right',
    showBranding: true,
  },
  features: {
    aiEnabled: false,
    aiFirst: false,
    showTalkToHuman: false,
    escalationMessage: 'Let me connect you with a team member who can help further.',
    fileUploads: false,
    preChatForm: true,
    requirePhone: true,
    csatRating: false,
    forceIdentify: false,
  },
  availability: {
    isOnline: true,
    statusText: 'Online now',
    replyTimeText: 'We typically reply in a few minutes',
  },
};

describe('PreChatForm', () => {
  it('renders a human contact card with an email input', () => {
    const { container } = render(<PreChatForm config={mockConfig} onSubmit={() => {}} />);
    expect(container.querySelector('.helpin-human-contact-card')).toBeTruthy();
    expect(container.querySelector('input[type="email"]')).toBeTruthy();
  });

  it('explains why the email is useful and when the team replies', () => {
    const { container } = render(<PreChatForm config={mockConfig} onSubmit={() => {}} />);
    expect(container.textContent).toContain('Enter your email');
    expect(container.textContent).toContain('Get replies from our team, even if you leave the chat.');
    expect(container.textContent).toContain('used only for this conversation');
  });

  it('renders the email prompt without duplicating workspace identity', () => {
    const { container } = render(<PreChatForm config={mockConfig} onSubmit={() => {}} />);
    expect(container.textContent).toContain('Enter your email');
    expect(container.textContent).not.toContain('Test Support');
  });

  it('waits for the email save before offering phone, even if the visitor then leaves', async () => {
    let finish!: () => void;
    const save = vi.fn(() => new Promise<void>(resolve => { finish = resolve; }));
    const { container, unmount } = render(<PreChatForm config={mockConfig} onSubmit={save} />);

    const emailInput = container.querySelector('input[type="email"]') as HTMLInputElement;
    fireEvent.input(emailInput, { target: { value: 'test@example.com' } });

    const form = container.querySelector('form') as HTMLFormElement;
    fireEvent.submit(form);
    expect(save).toHaveBeenCalledWith({ email: 'test@example.com', phone: '' });
    expect(container.querySelector('input[type="tel"]')).toBeNull();
    finish();

    await waitFor(() => {
      const phoneInput = container.querySelector('input[type="tel"]');
      expect(phoneInput).toBeTruthy();
      expect(container.textContent).toContain('Your email is saved.');
    });
    unmount();
    expect(save).toHaveBeenCalledTimes(1);
  });

  it('calls onSubmit with email and phone after both steps', async () => {
    const onSubmit = vi.fn();
    const { container } = render(<PreChatForm config={mockConfig} onSubmit={onSubmit} />);

    // Submit email
    const emailInput = container.querySelector('input[type="email"]') as HTMLInputElement;
    fireEvent.input(emailInput, { target: { value: 'test@example.com' } });
    fireEvent.submit(container.querySelector('form') as HTMLFormElement);

    // Submit phone
    await waitFor(() => {
      expect(container.querySelector('input[type="tel"]')).toBeTruthy();
    });
    const phoneInput = container.querySelector('input[type="tel"]') as HTMLInputElement;
    fireEvent.input(phoneInput, { target: { value: '+1234567890' } });
    fireEvent.submit(container.querySelector('form') as HTMLFormElement);

    await waitFor(() => {
      expect(onSubmit).toHaveBeenCalledWith({
        phone: '+1234567890',
        email: 'test@example.com',
      });
    });
  });

  it('skips phone step when requirePhone is false', async () => {
    const onSubmit = vi.fn();
    const emailOnlyConfig: WidgetConfig = {
      ...mockConfig,
      features: { ...mockConfig.features, requirePhone: false },
    };
    const { container } = render(<PreChatForm config={emailOnlyConfig} onSubmit={onSubmit} />);

    const emailInput = container.querySelector('input[type="email"]') as HTMLInputElement;
    fireEvent.input(emailInput, { target: { value: 'test@example.com' } });
    fireEvent.submit(container.querySelector('form') as HTMLFormElement);

    await waitFor(() => {
      expect(onSubmit).toHaveBeenCalledWith({
        phone: '',
        email: 'test@example.com',
      });
    });
  });

  it('dismisses the optional phone step without submitting the email again', async () => {
    const onSubmit = vi.fn();
    const { container, getByRole } = render(<PreChatForm config={mockConfig} onSubmit={onSubmit} />);

    // Submit email
    const emailInput = container.querySelector('input[type="email"]') as HTMLInputElement;
    fireEvent.input(emailInput, { target: { value: 'test@example.com' } });
    fireEvent.submit(container.querySelector('form') as HTMLFormElement);

    // Submit phone (skip)
    await waitFor(() => {
      expect(container.querySelector('input[type="tel"]')).toBeTruthy();
    });
    fireEvent.click(getByRole('button', { name: 'Skip' }));

    await waitFor(() => {
      expect(onSubmit).toHaveBeenCalledTimes(1);
      expect(container.querySelector('.helpin-human-contact-card')).toBeFalsy();
    });
  });

  it('lets optional visitors continue without email', async () => {
    const onSubmit = vi.fn();
    const emailOnlyConfig: WidgetConfig = {
      ...mockConfig,
      features: { ...mockConfig.features, requirePhone: false },
    };
    const { getByText } = render(<PreChatForm config={emailOnlyConfig} onSubmit={onSubmit} />);

    fireEvent.click(getByText('Continue without email'));

    await waitFor(() => {
      expect(onSubmit).toHaveBeenCalledWith({ phone: '', email: '' });
    });
  });

  it('does not offer email bypass when contact details are required', () => {
    const requiredConfig: WidgetConfig = {
      ...mockConfig,
      features: { ...mockConfig.features, forceIdentify: true },
    };
    const { queryByText } = render(<PreChatForm config={requiredConfig} onSubmit={() => {}} />);

    expect(queryByText('Continue without email')).toBeNull();
  });

  it('uses offline-specific benefit copy', () => {
    const offlineConfig: WidgetConfig = {
      ...mockConfig,
      features: { ...mockConfig.features, requirePhone: false },
      availability: {
        ...mockConfig.availability,
        isOnline: false,
      },
    };
    const { getByText } = render(<PreChatForm config={offlineConfig} onSubmit={() => {}} />);

    expect(getByText(/currently offline/)).toBeTruthy();
    expect(getByText('Continue to human support')).toBeTruthy();
  });
});

it('keeps the email form open until saving succeeds and permits retry after failure', async () => {
  const save = vi.fn().mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce(undefined);
  const config = {...mockConfig, features: {...mockConfig.features, requirePhone: false, forceIdentify: true}};
  const view = render(<PreChatForm config={config} purpose="chat" onSubmit={save} />);
  fireEvent.input(view.getByPlaceholderText('you@example.com'), {target:{value:'visitor@example.com'}});
  fireEvent.submit(view.container.querySelector('form')!);
  await waitFor(()=>expect(view.getByRole('alert')).toBeTruthy());
  expect(view.getByPlaceholderText('you@example.com')).toBeTruthy();
  fireEvent.submit(view.container.querySelector('form')!);
  await waitFor(()=>expect(view.queryByPlaceholderText('you@example.com')).toBeNull());
});

it('shows invalid email feedback directly below the submit button', () => {
  const save = vi.fn();
  const view = render(<PreChatForm config={mockConfig} onSubmit={save} />);
  fireEvent.input(view.getByPlaceholderText('you@example.com'), { target: { value: 'incomplete' } });
  const button = view.getByRole('button', { name: 'Continue' });
  fireEvent.click(button);
  expect(button.nextElementSibling).toBe(view.getByRole('alert'));
  expect(save).not.toHaveBeenCalled();
});
