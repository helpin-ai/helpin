import { useState } from 'react';
import { MailCheck } from 'lucide-react';
import { toast } from 'sonner';

import { Button } from '@/components/ui/button';
import { useResendCooldown } from './useResendCooldown';
import { authService } from '@/lib/services/authService';

interface EmailVerificationBannerProps {
  emailVerified?: boolean;
  resendCooldownSeconds?: number;
  onVerified?: () => void;
}

export function EmailVerificationBanner({ emailVerified, onVerified, resendCooldownSeconds = 60 }: EmailVerificationBannerProps) {
  const [resending, setResending] = useState(false);
  const { seconds: cooldownSeconds, start } = useResendCooldown();

  if (emailVerified !== false) {
    return null;
  }

  const handleResend = async () => {
    if (resending || cooldownSeconds > 0) {
      return;
    }
    setResending(true);
    try {
      const { data, error, status } = await authService.resendVerification();
      if (data?.email_verified) {
        onVerified?.();
        toast.success('Your email is already verified.');
        return;
      }
      if (status === 429) start(resendCooldownSeconds);
      if (error) {
        toast.error(error);
        return;
      }
      start(resendCooldownSeconds);
      toast.success('Verification email sent. Check your inbox.');
    } finally {
      setResending(false);
    }
  };

  return (
    <div className="sticky top-0 z-50 border-b border-amber-200 bg-amber-50 px-4 py-2 text-amber-950 shadow-sm">
      <div className="mx-auto flex max-w-screen-2xl flex-wrap items-center justify-center gap-x-3 gap-y-2">
        <div className="flex min-w-0 items-center justify-center gap-2 text-center text-sm">
          <MailCheck className="h-4 w-4 shrink-0" aria-hidden="true" />
          <span className="min-w-0">
            <span className="font-medium">Verify your email address.</span>{' '}
            <span className="text-amber-900">Open the link in your inbox or request a new email.</span>
          </span>
        </div>
        <Button
          type="button"
          size="sm"
          variant="outline"
          className="h-8 shrink-0 border-amber-300 bg-white text-amber-950 hover:bg-amber-100"
          disabled={resending || cooldownSeconds > 0}
          onClick={() => void handleResend()}
        >
          {resending ? 'Sending...' : cooldownSeconds > 0 ? `Resend in ${cooldownSeconds}s` : 'Resend email'}
        </Button>
      </div>
    </div>
  );
}
