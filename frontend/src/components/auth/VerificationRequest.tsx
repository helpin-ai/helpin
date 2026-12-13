import { useState, type FormEvent } from 'react';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { authService } from '@/lib/services/authService';
import { useResendCooldown } from './useResendCooldown';

interface VerificationRequestProps {
  email?: string;
  token?: string;
  justSignedUp?: boolean;
  onRequested?: (requested: boolean) => void;
}

export function VerificationRequest({ email, token, justSignedUp, onRequested }: VerificationRequestProps) {
  const [address, setAddress] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [requested, setRequested] = useState(false);
  const [error, setError] = useState('');
  const cooldown = useResendCooldown(justSignedUp ? 60 : 0);

  function showConfirmation(value: boolean) {
    setRequested(value);
    onRequested?.(value);
  }

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (submitting || cooldown.seconds > 0) return;
    setSubmitting(true);
    setError('');
    try {
      const recipient = token ? { token } : { email: email ?? address.trim() };
      const result = await authService.requestVerification(recipient);
      showConfirmation(!result.error);
      if (result.status === 429) {
        cooldown.start();
        setError('Too many requests. Please wait before trying again.');
      } else if (result.error) {
        setError(result.status === 400 ? 'Enter a valid email address.' : 'We couldn’t request an email. Please try again.');
      } else {
        cooldown.start();
      }
    } finally {
      setSubmitting(false);
    }
  }

  const resend = !!email || requested;
  const label = resend ? 'Resend email' : 'Send verification email';

  return (
    <form className="w-full space-y-4" onSubmit={submit}>
      {!token && !email && (
        <div className="space-y-2 text-left">
          <Label htmlFor="verification-email">Email address</Label>
          <Input
            id="verification-email"
            type="email"
            autoComplete="email"
            required
            maxLength={254}
            value={address}
            disabled={submitting}
            onChange={(event) => {
              setAddress(event.target.value);
              showConfirmation(false);
              setError('');
            }}
          />
        </div>
      )}
      {error ? <p role="alert" className="text-sm text-destructive">{error}</p> : requested && !onRequested && (
        <p role="status" className="text-center text-sm text-muted-foreground">
          Check your inbox and spam folder for the verification link.
        </p>
      )}
      <Button type="submit" className="w-full" variant={resend ? 'outline' : 'default'} disabled={submitting || cooldown.seconds > 0}>
        {submitting ? 'Requesting email…' : cooldown.seconds > 0 ? `Resend in ${cooldown.seconds}s` : label}
      </Button>
    </form>
  );
}
