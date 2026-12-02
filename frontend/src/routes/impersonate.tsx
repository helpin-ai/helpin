import { createFileRoute } from '@tanstack/react-router';
import { ImpersonateRoute } from '@edition';

// EE only: opens a read-only "view as user" tab started from the admin console.
export const Route = createFileRoute('/impersonate')({
  component: ImpersonateRoute,
});
