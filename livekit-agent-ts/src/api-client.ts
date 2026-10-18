import { callContextSchema, lifecycleEventSchema } from './schemas.ts';
import type { CallContext, LifecycleEvent } from './schemas.ts';

type Fetch = typeof fetch;
type Sleep = (milliseconds: number) => Promise<void>;

export class BackendResponseError extends Error {
  readonly status: number;

  constructor(status: number, message: string) {
    super(message);
    this.status = status;
  }
}

export class BackendClient {
  private readonly baseUrl: string;
  private readonly token: string;
  private readonly fetchImpl: Fetch;
  private readonly sleep: Sleep;

  constructor(
    baseUrl: string,
    token: string,
    fetchImpl: Fetch = fetch,
    sleep: Sleep = (milliseconds) => new Promise((resolve) => setTimeout(resolve, milliseconds)),
  ) {
    this.baseUrl = baseUrl;
    this.token = token;
    this.fetchImpl = fetchImpl;
    this.sleep = sleep;
  }

  async getCallContext(callId: string): Promise<CallContext> {
    // Runs inside the LiveKit job-acceptance window, so the whole ladder must stay under ~10s.
    const response = await this.request(
      `/internal/v1/calls/${encodeURIComponent(callId)}/context`,
      { method: 'GET' },
      [0, 300, 900],
      3_000,
    );
    return callContextSchema.parse(await response.json());
  }

  /**
   * Asks the backend to place the outbound leg. Called only once this worker is in the
   * room, so the callee's phone never rings into a room with no agent in it. The backend
   * owns the SIP trunk, so no telephony credentials are needed here.
   */
  async dial(callId: string, maxCallSeconds: number): Promise<void> {
    await this.request(
      `/internal/v1/calls/${encodeURIComponent(callId)}/dial`,
      { method: 'POST', body: JSON.stringify({ max_call_seconds: maxCallSeconds }) },
      [0, 300, 900],
    );
  }

  async reportEvent(callId: string, event: LifecycleEvent): Promise<void> {
    const body = JSON.stringify(lifecycleEventSchema.parse(event));
    await this.request(
      `/internal/v1/calls/${encodeURIComponent(callId)}/events`,
      { method: 'POST', body },
      [0, 250, 1000, 3000, 5000],
    );
  }

  async confirmHuman(callId: string, room: string): Promise<void> {
    const event = lifecycleEventSchema.parse({
      event_id: `${room}:human-confirmed`,
      type: 'human_confirmed',
      room,
      occurred_at: new Date().toISOString(),
    });
    const response = await this.request(
      `/internal/v1/calls/${encodeURIComponent(callId)}/events`,
      { method: 'POST', body: JSON.stringify(event) },
      [0, 250, 1000, 3000, 5000],
    );
    const result = (await response.json()) as { status?: string };
    if (result.status !== 'active') {
      throw new Error('Human confirmation did not acknowledge an active call');
    }
  }

  private async request(
    path: string,
    init: RequestInit,
    delays: number[],
    timeoutMs = 10_000,
  ): Promise<Response> {
    let lastError: unknown;
    for (const delay of delays) {
      if (delay > 0) {
        await this.sleep(delay);
      }
      try {
        const response = await this.fetchImpl(`${this.baseUrl}${path}`, {
          ...init,
          headers: {
            Authorization: `Bearer ${this.token}`,
            Accept: 'application/json',
            ...(init.body === undefined ? {} : { 'Content-Type': 'application/json' }),
          },
          signal: AbortSignal.timeout(timeoutMs),
        });
        if (response.ok) {
          return response;
        }
        const error = new BackendResponseError(
          response.status,
          `backend returned HTTP ${response.status}`,
        );
        if (response.status < 500 && response.status !== 429) {
          throw error;
        }
        lastError = error;
      } catch (error) {
        if (error instanceof BackendResponseError && error.status < 500 && error.status !== 429) {
          throw error;
        }
        lastError = error;
      }
    }
    throw lastError instanceof Error ? lastError : new Error('backend request failed');
  }
}
