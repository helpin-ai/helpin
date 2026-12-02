// Must stay first: strips a view-as code from the URL before anything else loads.
import '@/lib/impersonationEntry'
import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { configureSessionStorage, createCookieSessionStorage } from '@helpin-ai/support-core'
import { clearClientSession } from '@/stores/authStore'
import { installAppLoadRecovery } from '@/lib/appLoadRecovery'
import { initializeAppAnalytics } from '@/lib/analytics'
import { App } from './App'
import { isLogoutPath } from './appPaths'
import 'streamdown/styles.css'
import './index.css'

configureSessionStorage(createCookieSessionStorage())
const removeAppLoadRecovery = installAppLoadRecovery()
if (import.meta.hot) import.meta.hot.dispose(removeAppLoadRecovery)
initializeAppAnalytics()

if (isLogoutPath) {
  void clearClientSession().then(
    () => window.location.replace('/login'),
    () => window.location.replace('/'), // Return to the view-as banner to retry.
  )
}

if (!isLogoutPath) {
  createRoot(document.getElementById('root')!).render(
    <StrictMode>
      <App />
    </StrictMode>,
  )
}
