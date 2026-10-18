import type { Session } from '@supabase/supabase-js';

const apiUrl = (process.env.NEXT_PUBLIC_API_URL || 'http://localhost:8080').replace(/\/$/, '');

type APIErrorEnvelope = {
  error?: { code?: string; message?: string; fields?: Record<string, string> };
};

export class APIError extends Error {
  readonly status: number;
  readonly code?: string;
  readonly fields?: Record<string, string>;

  constructor(status: number, body: APIErrorEnvelope) {
    super(body.error?.message || `Request failed with status ${status}`);
    this.name = 'APIError';
    this.status = status;
    this.code = body.error?.code;
    this.fields = body.error?.fields;
  }
}

/**
 * The API returns per-field detail for a 422 in `fields`, which the UI used to drop — leaving the
 * user with "contact is invalid" and no idea which input was wrong. Fold it into the message.
 */
export function errorMessage(reason: unknown, fallback: string): string {
  if (reason instanceof APIError && reason.fields) {
    const detail = Object.entries(reason.fields)
      .map(([field, message]) => `${field} ${message}`)
      .join(', ');
    if (detail) return `${reason.message} (${detail})`;
  }
  return reason instanceof Error ? reason.message : fallback;
}

export async function apiRequest<T>(
  session: Session,
  path: string,
  init: RequestInit = {},
): Promise<T> {
  const headers = new Headers(init.headers);
  headers.set('Authorization', `Bearer ${session.access_token}`);
  headers.set('Accept', 'application/json');
  if (init.body && !headers.has('Content-Type')) headers.set('Content-Type', 'application/json');

  const response = await fetch(`${apiUrl}${path}`, { ...init, headers, cache: 'no-store' });
  if (!response.ok) {
    let body: APIErrorEnvelope = {};
    try {
      body = (await response.json()) as APIErrorEnvelope;
    } catch {
      // Preserve the stable fallback rather than leaking an upstream body.
    }
    throw new APIError(response.status, body);
  }
  if (response.status === 204) return undefined as T;
  return (await response.json()) as T;
}
