import { getPrivacyPolicyURL } from '@helpin-ai/shared';
import { QuietUnderlineInput, QuietUnderlineTextarea } from '@/components/design-system/quiet';
import { SettingsRow, SettingsSwitch } from '../SettingsFields';

interface PrivacyNoticeSettingsProps {
  enabled: boolean;
  policyUrl: string;
  text: string;
  error?: string;
  onEnabledChange: (value: boolean) => void;
  onPolicyUrlChange: (value: string) => void;
  onTextChange: (value: string) => void;
}

export function PrivacyNoticeSettings({ enabled, policyUrl, text, error, onEnabledChange, onPolicyUrlChange, onTextChange }: PrivacyNoticeSettingsProps) {
  const validPolicy = getPrivacyPolicyURL(policyUrl);
  return (
    <>
      <SettingsSwitch id="privacy-notice-enabled" label="Show a privacy notice"
        description="Appears before the first message in each new conversation."
        checked={enabled} onCheckedChange={onEnabledChange} />
      {enabled && (
        <>
          <SettingsRow label="Privacy policy URL" htmlFor="privacy-policy-url">
            <QuietUnderlineInput
              id="privacy-policy-url" type="url" placeholder="https://example.com/privacy"
              value={policyUrl} onChange={event => onPolicyUrlChange(event.target.value)}
              aria-invalid={Boolean(error && !validPolicy)}
              aria-describedby={error && !validPolicy ? 'privacy-notice-error' : undefined}
            />
            {error && !validPolicy && <p id="privacy-notice-error" role="alert" className="mt-1 text-xs text-quiet-danger-action">{error}</p>}
          </SettingsRow>
          <SettingsRow label="Notice text" htmlFor="privacy-notice-text" description="The privacy policy link follows this text.">
            <QuietUnderlineTextarea
              id="privacy-notice-text" maxLength={500} value={text} onChange={event => onTextChange(event.target.value)}
              aria-invalid={Boolean(error && validPolicy)}
              aria-describedby={error && validPolicy ? 'privacy-notice-error' : 'privacy-notice-text-description'}
            />
            {error && validPolicy && <p id="privacy-notice-error" role="alert" className="mt-1 text-xs text-quiet-danger-action">{error}</p>}
          </SettingsRow>
          {!error && validPolicy && (
            <p className="mt-2 border-t border-quiet-divider-strong py-3 text-xs wrap-anywhere text-quiet-text-secondary">
              {text}{' '}<a href={validPolicy} rel="noreferrer" target="_blank" className="underline underline-offset-2">Privacy Policy</a>
            </p>
          )}
        </>
      )}
    </>
  );
}
