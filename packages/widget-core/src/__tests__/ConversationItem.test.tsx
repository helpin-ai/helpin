import { describe, it, expect, vi } from 'vitest';
import { fireEvent, render } from '@testing-library/preact';
import { ConversationItem } from '../components/ConversationItem';

describe('ConversationItem', () => {
  it('leads with who wrote and marks unread with a bold name and a dot', () => {
    const onSelect = vi.fn();
    const { container, getByText } = render(
      <ConversationItem
        conversation={{ id: 'c1', subject: 'Billing', lastMessage: 'Card updated', unreadCount: 2, activeTeammate: { name: 'Sara' } } as never}
        fallbackName="Acme"
        onSelect={onSelect}
      />,
    );
    expect(getByText('Sara')).toBeTruthy();
    expect(getByText('Card updated')).toBeTruthy();
    expect(container.querySelector('.helpin-conversation-item--unread')).not.toBeNull();
    expect(container.querySelector('[aria-label="2 unread"]')).not.toBeNull();
    fireEvent.click(container.querySelector('button')!);
    expect(onSelect).toHaveBeenCalledWith('c1');
  });

  it('falls back to the workspace name and shows no dot when read', () => {
    const { container, getByText } = render(
      <ConversationItem conversation={{ id: 'c2', subject: 'Export', unreadCount: 0 } as never} fallbackName="Acme" onSelect={() => {}} />,
    );
    expect(getByText('Acme')).toBeTruthy();
    expect(getByText('Export')).toBeTruthy();
    expect(container.querySelector('.helpin-conversation-item-unread')).toBeNull();
  });
});
