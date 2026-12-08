import { createFileRoute, redirect } from '@tanstack/react-router';

// Support search moved into the unified search page; old links keep their filters.
export const Route = createFileRoute('/_authenticated/w/$slug/support/search')({
  beforeLoad: ({ params, search }) => {
    throw redirect({
      to: '/w/$slug/search',
      params: { slug: params.slug },
      search: { ...(search as Record<string, unknown>), apps: 'support', type: 'support_conversation' } as never,
      replace: true,
    });
  },
});
