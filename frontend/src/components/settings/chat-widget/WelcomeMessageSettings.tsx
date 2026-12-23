import { useState } from 'react';
import { isDefaultWelcomeMessage, resolveWelcomeMessage } from '@helpin-ai/widget-core';
import { QuietUnderlineTextarea } from '@/components/design-system/quiet';
import { SettingsRow } from '../SettingsFields';

export function WelcomeMessageSettings({ value, aiFirst, onChange, onFocus }: {
  value: string;
  aiFirst: boolean;
  onChange: (value: string) => void;
  onFocus?: () => void;
}) {
  // Keep an editable copy while focused, so clearing the field doesn't replace
  // the text mid-keystroke. Merely focusing a default must not save an override.
  const [editingValue, setEditingValue] = useState<string | null>(null);
  const welcomeMessage = resolveWelcomeMessage(value, aiFirst);

  return (
    <SettingsRow label="Welcome message" htmlFor="welcome-msg"
      description={isDefaultWelcomeMessage(value)
        ? aiFirst ? 'The default greeting introduces your AI assistant.' : 'The default greeting welcomes visitors on behalf of your team.'
        : 'Leave blank to use the default greeting.'}>
      <QuietUnderlineTextarea
        id="welcome-msg" aria-describedby="welcome-msg-description"
        value={editingValue ?? welcomeMessage}
        onFocus={() => { setEditingValue(welcomeMessage); onFocus?.(); }}
        onChange={(event) => {
          setEditingValue(event.target.value);
          onChange(event.target.value);
        }}
        onBlur={() => setEditingValue(null)}
      />
      {!isDefaultWelcomeMessage(value) && (
        <button type="button" className="mt-1 text-xs font-medium text-quiet-positive hover:underline" onClick={() => {
          setEditingValue(null);
          onChange('');
        }}>
          Reset to default
        </button>
      )}
    </SettingsRow>
  );
}
