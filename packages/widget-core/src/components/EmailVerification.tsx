import { useEffect, useLayoutEffect, useRef, useState } from 'preact/hooks';
import type { VerifyWidgetEmail, WidgetVerificationView } from '../types';
import { XIcon } from './icons';

interface Props {
  conversationId: string;
  revision?: number;
  request: VerifyWidgetEmail;
}

// Codes live only in this keyed form. No composer, transcript, autosave or
// offline message queue receives the code, even when the network is down.
export function EmailVerification({ conversationId, revision, request }: Props) {
  const [view, setView] = useState<WidgetVerificationView>({ state: 'none' });
  const [dismissed, setDismissed] = useState<string>();
  const [now, setNow] = useState(Date.now);
  const [code, setCode] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const submitting = useRef(false);
  const input = useRef<HTMLInputElement>(null);
  const generation = useRef(0);

  useEffect(() => {
    let disposed = false;
    const refresh = () => {
      if (submitting.current || document.hidden) return;
      const attempt = ++generation.current;
      request(conversationId, 'status').then(next => {
        if (!disposed && generation.current === attempt) {
          setNow(Date.now());
          setView(next);
        }
      }).catch(() => { /* Keep chat usable when verification is unavailable. */ });
    };
    refresh();
    document.addEventListener('visibilitychange', refresh);
    return () => {
      disposed = true;
      document.removeEventListener('visibilitychange', refresh);
    };
  }, [conversationId, request, revision]);

  const enteringCode = view.state === 'sent';
  const active = enteringCode || view.state === 'offered';
  const expired = active && !!view.expires_at && Date.parse(view.expires_at) <= now;
  const wait = view.resend_at ? Math.max(0, Math.ceil((Date.parse(view.resend_at) - now) / 1000)) : 0;
  useEffect(() => {
    if (!active || expired) return;
    const timer = window.setInterval(() => setNow(Date.now()), 1000);
    return () => window.clearInterval(timer);
  }, [active, expired]);
  useLayoutEffect(() => {
    setCode('');
    setError('');
    if (enteringCode && !expired) input.current?.focus();
  }, [view.request_id, enteringCode, expired]);

  if (!view.request_id || view.request_id === dismissed || view.state === 'none' || view.state === 'skipped') return null;

  async function act(action: 'verify' | 'send' | 'skip') {
    if (submitting.current || expired || (action === 'verify' && code.length !== 6)) return;
    submitting.current = true;
    generation.current++;
    setBusy(true);
    setError('');
    setCode('');
    try {
      const next = await request(conversationId, action, view.request_id, action === 'verify' ? code : undefined);
      setNow(Date.now());
      setView(next);
      if (next.issue === 'invalid') {
        setError('That code didn’t match. Try the most recent code.');
        input.current?.focus();
      }
    } catch {
      if (action === 'skip') {
        setDismissed(view.request_id);
      } else {
        setError('We couldn’t complete verification. Try again later or continue in chat.');
        const next = await request(conversationId, 'status').catch(() => null);
        if (next) setView(next);
      }
    } finally {
      submitting.current = false;
      setBusy(false);
    }
  }

  if (!active || expired) {
    const verified = view.state === 'verified';
    return (
      <div className="helpin-verify helpin-verify-result" role="status">
        <span>{verified ? 'Email verified for this chat.' : view.state === 'locked'
          ? 'Verification is paused. You can continue in chat.'
          : 'This request expired. Ask the team to try again.'}</span>
        <button type="button" aria-label="Dismiss" onClick={() => setDismissed(view.request_id)}><XIcon size={16} /></button>
      </div>
    );
  }
  return (
    <form className="helpin-verify" aria-label="Email verification" data-enter-code={enteringCode ? 'true' : undefined}
      onSubmit={event => { event.preventDefault(); void act(enteringCode ? 'verify' : 'send'); }}>
      <h3>Verify your email</h3>
      {enteringCode ? <>
        <p>Enter the 6-digit code sent to <strong>{view.masked_email}</strong>. It expires in 10 minutes.</p>
        <input ref={input} aria-label="6-digit verification code" inputMode="numeric" autoComplete="one-time-code"
          type="text" value={code} readOnly={busy} placeholder="000000"
          onInput={e => { setError(''); setCode(e.currentTarget.value.replace(/[^0-9]/g, '').slice(0, 6)); }} />
        <p className="helpin-verify-hint">Only enter your code here. Never share it in a message.</p>
      </> : <p>To check that you can receive private information at <strong>{view.masked_email}</strong>, we’ll send you a code.</p>}
      {error && <p role="alert">{error}</p>}
      <div className="helpin-verify-actions">
        <button type="submit" className="helpin-verify-primary" disabled={busy || (enteringCode ? code.length !== 6 : wait > 0)}>
          {busy ? 'Please wait…' : enteringCode ? 'Verify email' : wait > 0 ? `Send code in ${wait}s` : 'Send code'}
        </button>
        {enteringCode && view.resend_at && <button type="button" disabled={busy || wait > 0} onClick={() => void act('send')}>
          {wait > 0 ? `Resend in ${wait}s` : 'Resend code'}
        </button>}
        <button type="button" disabled={busy} onClick={() => void act('skip')}>Continue in chat</button>
      </div>
    </form>
  );
}
