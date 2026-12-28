/** Keep the HTTP status and retry deadline for conversation reads. */
export class SupportConversationLoadError extends Error {
  readonly status?: number;
  readonly retryAt?: number;

  constructor(message: string, status?: number, retryAt?: number) {
    super(message);
    this.name = 'SupportConversationLoadError';
    this.status = status;
    this.retryAt = retryAt;
  }
}

export function conversationRetryAt(error: unknown): number | undefined {
  return error instanceof SupportConversationLoadError ? error.retryAt : undefined;
}

/** Missing and access-denied conversations look the same to the viewer. */
export function isConversationUnavailableError(error: unknown): boolean {
  return error instanceof SupportConversationLoadError && (error.status === 403 || error.status === 404);
}
