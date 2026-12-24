import { SettingsSwitch } from './SettingsFields';
import { useHelpAssistantSetting } from './useHelpAssistantSetting';

/**
 * HelpAssistantSetting turns the Ask AI help assistant on or off. The help
 * center and the customer portal share this one setting, so it appears on
 * both settings pages; it saves as soon as it changes.
 */
export function HelpAssistantSetting({ workspaceId, editable }: { workspaceId: string; editable: boolean }) {
  const assistant = useHelpAssistantSetting(workspaceId);
  return (
    <SettingsSwitch label="Ask AI help assistant" className="border-t border-quiet-divider-strong"
      description="Visitors can ask questions in a conversation on the help center and in the customer portal. The Help assistant agent answers only from published articles, cites them, and offers support when the articles don&apos;t answer. Signed-in portal customers also get answers from spaces for signed-in customers. Changes apply immediately to both the help center and the customer portal."
id={`help-assistant-${workspaceId}`}
      checked={assistant.enabled}
      disabled={!editable || !assistant.ready || assistant.pending}
      onCheckedChange={assistant.onChange}
      aria-label="Ask AI help assistant"
    />
  );
}
