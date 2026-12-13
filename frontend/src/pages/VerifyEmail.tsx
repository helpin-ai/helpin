import { useEffect, useRef, useState } from 'react';
import { Link, useSearch } from '@tanstack/react-router';
import { useTitle } from '@/hooks/useTitle';
import { authService } from '@/lib/services/authService';
import { markEmailVerified, useAuthStore } from '@/stores/authStore';
import { Button } from '@/components/ui/button';
import { Card, CardDescription, CardFooter, CardHeader, CardTitle } from '@/components/ui/card';
import { PublicPageShell } from '@/components/layout/PublicPageShell';
import { VerificationRequest } from '@/components/auth/VerificationRequest';
import { Loading01Icon } from '@/lib/icons';

type Result = Awaited<ReturnType<typeof authService.verifyEmail>>;

export default function VerifyEmail() {
  useTitle('Verify Email');
  const search = useSearch({ strict: false }) as { token?: unknown };
  const token = typeof search.token === 'string' ? search.token.trim() : '';
  const [attempt, setAttempt] = useState(0);

  return (
    <PublicPageShell>
      <VerificationCard key={`${token}:${attempt}`} token={token} retry={() => setAttempt((n) => n + 1)} />
    </PublicPageShell>
  );
}

function VerificationCard({ token, retry }: { token: string; retry: () => void }) {
  const user = useAuthStore((state) => state.user);
  const request = useRef<Promise<Result> | null>(null);
  const [result, setResult] = useState<Result | null>(null);
  const [requested, setRequested] = useState(false);

  // The token and explicit retries own this request. Restoring a session
  // or replaying effects must never submit a second verification.
  useEffect(() => {
    if (!token) return;
    let active = true;
    request.current ??= authService.verifyEmail(token);
    request.current.then((response) => {
      if (active) setResult(response);
    });
    return () => { active = false; };
  }, [token]);

  const verified = result?.data?.email_verified ? result.data : null;
  const sameAccount = !!user && user.id === verified?.id;
  useEffect(() => {
    if (verified && sameAccount) markEmailVerified(verified.id, verified.email_verified_at);
  }, [verified, sameAccount]);

  const invalid = !token || result?.status === 400;
  const pending = token && !result;
  return (
    <Card className="w-full">
      {pending ? (
        <CardHeader className="text-center" role="status">
          <Loading01Icon className="mx-auto h-8 w-8 animate-spin text-muted-foreground" />
          <CardTitle role="heading" aria-level={1} className="text-2xl">Verifying your email…</CardTitle>
        </CardHeader>
      ) : verified ? (
        <>
          <CardHeader className="text-center" role="status">
            <CardTitle role="heading" aria-level={1} className="text-2xl">Email verified</CardTitle>
            <CardDescription>
              {user && !sameAccount
                ? 'You’re signed in to a different account. Sign in with the email you just verified.'
                : 'Your email address has been verified successfully.'}
            </CardDescription>
          </CardHeader>
          <CardFooter>
            <Button asChild className="w-full">
              <Link to={sameAccount ? '/workspaces' : '/login'}>{sameAccount ? 'Continue to Helpin' : 'Continue to sign in'}</Link>
            </Button>
          </CardFooter>
        </>
      ) : invalid ? (
        <>
          <CardHeader className="text-center" role="status">
            <CardTitle role="heading" aria-level={1} className="text-2xl">
              {requested ? 'Check your email' : token ? 'This link is no longer valid' : 'Verify your email'}
            </CardTitle>
            <CardDescription>
              {requested
                ? 'If this address needs verification, look for a link in your inbox or spam folder.'
                : result?.code === 'expired_verification_link'
                  ? 'Request a new link to verify your email address.'
                  : 'Enter the email address you used to sign up. We’ll send you a new link if needed.'}
            </CardDescription>
          </CardHeader>
          <CardFooter className="flex-col gap-4">
            <VerificationRequest
              token={result?.code === 'expired_verification_link' ? token : undefined}
              onRequested={setRequested}
            />
            <Link to="/login" className="text-sm text-primary hover:underline">Already verified? Sign in</Link>
          </CardFooter>
        </>
      ) : (
        <>
          <CardHeader className="text-center" role="status">
            <CardTitle role="heading" aria-level={1} className="text-2xl">We couldn’t verify your email</CardTitle>
            <CardDescription>There was a temporary problem. Please try again.</CardDescription>
          </CardHeader>
          <CardFooter>
            <Button type="button" className="w-full" onClick={retry}>Try again</Button>
          </CardFooter>
        </>
      )}
    </Card>
  );
}
