import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { RouterProvider } from '@tanstack/react-router'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'

import { AdminApiError } from './lib/adminApi'
import { createAdminRouter } from './router'
import '@/index.css'

// The admin console (EE), served on its own host with its own session.
const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      staleTime: 30_000,
      // Client errors (401, 403, 404) are answers, not blips worth retrying.
      retry: (count, error) => !(error instanceof AdminApiError && error.status < 500) && count < 1,
    },
    mutations: { retry: 0 },
  },
})
const router = createAdminRouter(queryClient)

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  </StrictMode>,
)
