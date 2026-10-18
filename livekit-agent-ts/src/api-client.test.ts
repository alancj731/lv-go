import { describe, expect, it, vi } from 'vitest';
import { BackendClient, BackendResponseError } from './api-client.ts';
import { callContext } from './test-fixtures.ts';

describe('BackendClient', () => {
  it('sends internal authentication and validates call context', async () => {
    const fetchMock = vi.fn(async (_url: string | URL | Request, init?: RequestInit) => {
      expect(new Headers(init?.headers).get('Authorization')).toBe('Bearer internal-token');
      return Response.json(callContext());
    });
    const client = new BackendClient(
      'https://api.example.com',
      'internal-token',
      fetchMock,
      vi.fn(),
    );
    await expect(client.getCallContext(callContext().call_id)).resolves.toEqual(callContext());
    expect(fetchMock).toHaveBeenCalledOnce();
  });

  // Template agents (restaurant booking) publish an empty system_prompt on purpose.
  it('accepts a call context with an empty reusable prompt', async () => {
    const templateContext = {
      ...callContext(),
      agent: { ...callContext().agent, system_prompt: '' },
    };
    const fetchMock = vi.fn(async () => Response.json(templateContext));
    const client = new BackendClient('https://api.example.com', 'token', fetchMock, vi.fn());
    await expect(client.getCallContext(templateContext.call_id)).resolves.toMatchObject({
      agent: { system_prompt: '' },
    });
  });

  it('retries server errors but not a missing call', async () => {
    const sleep = vi.fn(async () => undefined);
    const retryFetch = vi
      .fn<typeof fetch>()
      .mockResolvedValueOnce(new Response(null, { status: 503 }))
      .mockResolvedValueOnce(Response.json(callContext()));
    const retryClient = new BackendClient('https://api.example.com', 'token', retryFetch, sleep);
    await retryClient.getCallContext(callContext().call_id);
    expect(retryFetch).toHaveBeenCalledTimes(2);
    expect(sleep).toHaveBeenCalledWith(300);

    const missingFetch = vi
      .fn<typeof fetch>()
      .mockResolvedValue(new Response(null, { status: 404 }));
    const missingClient = new BackendClient(
      'https://api.example.com',
      'token',
      missingFetch,
      sleep,
    );
    await expect(missingClient.getCallContext(callContext().call_id)).rejects.toBeInstanceOf(
      BackendResponseError,
    );
    expect(missingFetch).toHaveBeenCalledOnce();
  });

  it('asks the backend to dial the outbound leg', async () => {
    const fetchMock = vi.fn(async (url: string | URL | Request, init?: RequestInit) => {
      expect(String(url)).toBe('https://api.example.com/internal/v1/calls/call-1/dial');
      expect(init?.method).toBe('POST');
      expect(new Headers(init?.headers).get('Authorization')).toBe('Bearer internal-token');
      expect(JSON.parse(String(init?.body))).toEqual({ max_call_seconds: 600 });
      return Response.json({ sip_participant_id: 'PA_1', already_dialed: false });
    });
    const client = new BackendClient(
      'https://api.example.com',
      'internal-token',
      fetchMock,
      vi.fn(),
    );
    await expect(client.dial('call-1', 600)).resolves.toBeUndefined();
    expect(fetchMock).toHaveBeenCalledOnce();
  });

  it('reports an idempotent human confirmation and requires an active acknowledgement', async () => {
    const fetchMock = vi.fn(async (_url: string | URL | Request, init?: RequestInit) => {
      const body = JSON.parse(String(init?.body));
      expect(body).toMatchObject({
        event_id: 'call-room:human-confirmed',
        type: 'human_confirmed',
        room: 'call-room',
      });
      return Response.json({ status: 'active' });
    });
    const client = new BackendClient(
      'https://api.example.com',
      'internal-token',
      fetchMock,
      vi.fn(),
    );
    await expect(client.confirmHuman('call-1', 'call-room')).resolves.toBeUndefined();

    const ended = new BackendClient(
      'https://api.example.com',
      'internal-token',
      vi.fn<typeof fetch>().mockResolvedValue(Response.json({ status: 'failed' })),
      vi.fn(),
    );
    await expect(ended.confirmHuman('call-1', 'call-room')).rejects.toThrow('active call');
  });

  // A refused dial must surface: the agent tears the room down rather than sit in silence.
  it('rejects when the backend refuses to dial', async () => {
    const fetchMock = vi.fn<typeof fetch>().mockResolvedValue(new Response(null, { status: 409 }));
    const client = new BackendClient('https://api.example.com', 'token', fetchMock, vi.fn());
    await expect(client.dial('call-1', 600)).rejects.toBeInstanceOf(BackendResponseError);
    expect(fetchMock).toHaveBeenCalledOnce();
  });
});
