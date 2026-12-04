import { toast } from 'sonner'
import {
  configureSupportApi,
  createApiClient,
  fetchWithSessionAuth,
  IMPERSONATION_READ_ONLY_MESSAGE,
  setImpersonationReadOnlyHandler,
  setupVisibilityRefresh as setupSharedVisibilityRefresh,
  startTokenRefreshTimer as startSharedTokenRefreshTimer,
  stopTokenRefreshTimer as stopSharedTokenRefreshTimer,
} from '@helpin-ai/support-core'
import { buildLoginPathForCurrentLocation, storeRedirectAfterLogin } from '@/lib/authRedirect'

export const API_BASE = import.meta.env.VITE_API_URL || 'http://localhost:8080/api'

export type { ApiResponse } from '@helpin-ai/support-core'

const handleUnauthorized = () => {
  if (typeof window !== 'undefined') {
    storeRedirectAfterLogin()
    window.location.href = buildLoginPathForCurrentLocation()
  }
}

export const api = createApiClient(API_BASE, { onUnauthorized: handleUnauthorized })
configureSupportApi(api)
// One toast, however many writes a view-as tab tries.
setImpersonationReadOnlyHandler(() => toast.error(IMPERSONATION_READ_ONLY_MESSAGE, { id: 'impersonation-read-only' }))

export function startTokenRefreshTimer(): void {
  startSharedTokenRefreshTimer(API_BASE)
}

export function stopTokenRefreshTimer(): void {
  stopSharedTokenRefreshTimer()
}

export function setupVisibilityRefresh(): () => void {
  return setupSharedVisibilityRefresh(API_BASE)
}

/**
 * Upload a file directly to S3 using a presigned PUT URL. Aborting `signal`
 * cancels the transfer and resolves with an "Upload cancelled" error.
 */
export async function uploadToS3(
  presignedUrl: string,
  file: File,
  onProgress?: (pct: number) => void,
  extraHeaders?: Record<string, string>,
  signal?: AbortSignal,
): Promise<{ ok: boolean; error: string | null }> {
  return new Promise((resolve) => {
    if (signal?.aborted) {
      resolve({ ok: false, error: 'Upload cancelled' })
      return
    }
    const xhr = new XMLHttpRequest()
    signal?.addEventListener('abort', () => {
      xhr.abort()
      resolve({ ok: false, error: 'Upload cancelled' })
    }, { once: true })
    xhr.open('PUT', presignedUrl, true)
    xhr.setRequestHeader('Content-Type', file.type || 'application/octet-stream')
    if (extraHeaders) {
      for (const [key, value] of Object.entries(extraHeaders)) {
        xhr.setRequestHeader(key, value)
      }
    }

    if (onProgress) {
      xhr.upload.addEventListener('progress', (event) => {
        if (event.lengthComputable) {
          onProgress(Math.round((event.loaded / event.total) * 100))
        }
      })
    }

    xhr.onload = () => {
      if (xhr.status >= 200 && xhr.status < 300) {
        resolve({ ok: true, error: null })
      } else {
        resolve({ ok: false, error: `Upload failed: ${xhr.status}` })
      }
    }
    xhr.onerror = () => resolve({ ok: false, error: 'Network error during upload' })
    xhr.send(file)
  })
}

export { fetchWithSessionAuth }
