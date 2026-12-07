import { FunctionComponent } from 'preact';
import { useState, useRef, useEffect } from 'preact/hooks';
import type { WidgetConfig } from '../types';
import { MailIcon, PhoneIcon, XIcon } from './icons';

interface PreChatFormProps {
  config: WidgetConfig;
  onSubmit: (data: { phone: string; email: string }) => void | Promise<void>;
  purpose?: 'chat' | 'handoff' | 'reply-notifications';
  onDismiss?: () => void;
}

export const PreChatForm: FunctionComponent<PreChatFormProps> = ({
  config,
  onSubmit,
  purpose = 'handoff',
  onDismiss,
}) => {
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  const [email, setEmail] = useState('');
  const [step, setStep] = useState<'email' | 'phone' | 'done'>('email');
  const formRef = useRef<HTMLDivElement>(null);
  const brandColor = config.branding?.primaryColor || '#6366f1';

  const notifications = purpose === 'reply-notifications';
  const emailTitle = notifications ? 'We’ll reply by email if you leave.' : 'Enter your email';

  useEffect(() => {
    if (!notifications && typeof formRef.current?.scrollIntoView === 'function') {
      formRef.current.scrollIntoView({ behavior: 'smooth', block: 'end' });
    }
  }, [notifications, step]);

  const requirePhone = config.features?.requirePhone === true;
  const emailRequired = config.features?.forceIdentify === true;
  const isOnline = config.availability?.isOnline !== false;
  const emailDescription = purpose === 'chat'
    ? <>
        <span className="helpin-chat-email-full">Keep chatting and we'll email you if you leave.</span>
        <span className="helpin-chat-email-short">We'll email you if you leave.</span>
      </>
    : isOnline
      ? 'We’ll email replies if you leave.'
      : 'We’re offline. Get replies by email.';
  const continueLabel = notifications ? 'Notify me' : (purpose === 'chat' ? 'Continue chatting' : 'Continue to human support');
  const emailSubmitLabel = requirePhone ? 'Continue' : continueLabel;

  const saveEmail = async (address: string) => {
    if (saving) return;
    setSaving(true);
    setError('');
    try {
      await onSubmit({ email: address, phone: '' });
      setStep(requirePhone ? 'phone' : 'done');
    } catch {
      setError('Couldn’t save your email. Try again.');
    } finally {
      setSaving(false);
    }
  };
  const handleEmailSubmit = (e: Event) => {
    e.preventDefault();
    if (!email.trim() || saving) return;
    const field = (e.currentTarget as HTMLFormElement).querySelector('input')!;
    if (!field.validity.valid) {
      setError('Enter a valid email address.');
      field.focus();
      return;
    }
    void saveEmail(email.trim());
  };
  const handleSkipEmail = () => {
    setEmail('');
    if (requirePhone) setStep('phone');
    else void saveEmail('');
  };

  if (step === 'phone') {
    return <OptionalPhoneForm
      config={config}
      emailSaved={Boolean(email.trim())}
      onSubmit={async phone => {
        if (phone || !email.trim()) await onSubmit({ email: email.trim(), phone });
        setStep('done');
      }}
    />;
  }
  if (step === 'done') return null;

  return (
    <div className="helpin-human-contact-card" ref={formRef} role="region" aria-label={emailTitle}>
      {onDismiss && !emailRequired && !saving && (
        <button type="button" className="helpin-email-dismiss" aria-label="Dismiss email request" onClick={onDismiss}><XIcon size={16} /></button>
      )}
      <div className="helpin-human-contact-card__heading">
        <label
          className={notifications ? 'helpin-human-contact-card__description' : 'helpin-human-contact-card__title'}
          htmlFor="helpin-prechat-email"
        >{emailTitle}</label>
        {!notifications && <span className="helpin-human-contact-card__description">{emailDescription}</span>}
      </div>
      <form noValidate onSubmit={handleEmailSubmit} className="helpin-human-contact-form">
        <div className="helpin-human-contact-input-wrap">
          <MailIcon size={16} class="helpin-human-contact-icon" />
          <input
            id="helpin-prechat-email"
            aria-describedby={error ? 'helpin-email-error' : undefined}
            type="email"
            aria-label={notifications ? undefined : 'Email address'}
            autoComplete="email"
            className="helpin-human-contact-input"
            placeholder="you@example.com"
            value={email}
            onInput={(e) => {
              setEmail((e.target as HTMLInputElement).value);
              setError('');
            }}
            required
            disabled={saving}
            autoFocus={!notifications}
          />
        </div>
        <button
          type="submit"
          className="helpin-human-contact-primary"
          style={{ backgroundColor: brandColor }}
          disabled={!email.trim() || saving}
        >
          {saving ? 'Saving…' : emailSubmitLabel}
        </button>
        {error && <p id="helpin-email-error" role="alert" className="helpin-email-error">{error}</p>}
      </form>
      {!notifications && !emailRequired && (!onDismiss || purpose === 'handoff') && (
        <button
          type="button"
          className="helpin-human-contact-secondary"
          disabled={saving}
          onClick={handleSkipEmail}
        >
          Continue without email
        </button>
      )}
      {!notifications && (
        <span className="helpin-human-contact-card__privacy">
          Your email is only used for this chat.
        </span>
      )}
    </div>
  );
};

export const OptionalPhoneForm: FunctionComponent<{
  config: WidgetConfig;
  emailSaved: boolean;
  onSubmit: (phone: string) => Promise<void>;
}> = ({ config, emailSaved, onSubmit }) => {
  const [phone, setPhone] = useState('');
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  const brandColor = config.branding?.primaryColor || '#6366f1';

  const submit = async (value: string) => {
    if (saving) return;
    setSaving(true);
    setError('');
    try {
      await onSubmit(value);
    } catch {
      setError('Couldn’t save your number. Try again.');
    } finally {
      setSaving(false);
    }
  };

  const handlePhoneSubmit = (event: Event) => {
    event.preventDefault();
    if (phone.trim()) void submit(phone.trim());
  };

  return (
    <div className="helpin-human-contact-card" role="region" aria-label="Optional phone number">
      <div className="helpin-human-contact-card__heading">
        <span className="helpin-human-contact-card__title">Phone number (optional)</span>
        <span className="helpin-human-contact-card__description">
          {emailSaved ? 'Email saved. We can call if needed.' : 'We can call if needed.'}
        </span>
      </div>
      <form onSubmit={handlePhoneSubmit} className="helpin-human-contact-form">
        <label className="helpin-sr-only" htmlFor="helpin-prechat-phone">Your phone number</label>
        <div className="helpin-human-contact-input-wrap">
          <PhoneIcon size={16} class="helpin-human-contact-icon" />
          <input
            id="helpin-prechat-phone"
            aria-describedby={error ? 'helpin-phone-error' : undefined}
            type="tel"
            autoComplete="tel"
            className="helpin-human-contact-input"
            placeholder="+1 (555) 000-0000"
            value={phone}
            onInput={(e) => {
              setPhone((e.target as HTMLInputElement).value);
              setError('');
            }}
            disabled={saving}
            autoFocus
          />
        </div>
        <button
          type="submit"
          className="helpin-human-contact-primary"
          style={{ backgroundColor: brandColor }}
          disabled={saving || !phone.trim()}
        >
          {saving ? 'Saving…' : 'Save phone number'}
        </button>
        {error && <p id="helpin-phone-error" role="alert" className="helpin-email-error">{error}</p>}
      </form>
      <button
        type="button"
        className="helpin-human-contact-secondary"
        disabled={saving}
        onClick={() => void submit('')}
      >
        Skip
      </button>
    </div>
  );
};
