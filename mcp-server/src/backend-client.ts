export type BackendErrorBody = {
  error?: {
    code?: unknown;
    message?: unknown;
    fields?: unknown;
  };
};

export class BackendApiError extends Error {
  readonly status: number;
  readonly code: string;
  readonly fields: Record<string, string> | undefined;

  constructor(
    status: number,
    code: string,
    message: string,
    fields?: Record<string, string>,
  ) {
    super(message);
    this.name = "BackendApiError";
    this.status = status;
    this.code = code;
    this.fields = fields;
  }
}

export type BackendRequestOptions = {
  method?: "GET" | "POST" | "DELETE";
  query?: Record<string, string | number | undefined>;
  body?: unknown;
  idempotencyKey?: string;
  signal?: AbortSignal;
};

function errorFields(value: unknown): Record<string, string> | undefined {
  if (!value || typeof value !== "object" || Array.isArray(value)) return;
  const entries = Object.entries(value).filter(
    (entry): entry is [string, string] => typeof entry[1] === "string",
  );
  return entries.length > 0 ? Object.fromEntries(entries) : undefined;
}

function backendError(status: number, value: unknown): BackendApiError {
  const body = value as BackendErrorBody;
  const code =
    typeof body?.error?.code === "string" ? body.error.code : "backend_error";
  const message =
    typeof body?.error?.message === "string"
      ? body.error.message
      : `Callperator API request failed with status ${status}`;
  return new BackendApiError(
    status,
    code,
    message,
    errorFields(body?.error?.fields),
  );
}

export class CallperatorBackendClient {
  private readonly baseUrl: URL;
  private readonly accessToken: string;
  private readonly fetchImpl: typeof fetch;

  constructor(
    baseUrl: URL,
    accessToken: string,
    fetchImpl: typeof fetch = globalThis.fetch,
  ) {
    this.baseUrl = baseUrl;
    this.accessToken = accessToken;
    this.fetchImpl = fetchImpl;
  }

  async request<T>(
    path: string,
    options: BackendRequestOptions = {},
  ): Promise<T> {
    const base = new URL(this.baseUrl);
    base.pathname = `${base.pathname.replace(/\/$/, "")}/`;
    const url = new URL(path.replace(/^\//, ""), base);
    for (const [name, value] of Object.entries(options.query ?? {})) {
      if (value !== undefined) url.searchParams.set(name, String(value));
    }

    const headers = new Headers({
      accept: "application/json",
      authorization: `Bearer ${this.accessToken}`,
    });
    if (options.body !== undefined) {
      headers.set("content-type", "application/json");
    }
    if (options.idempotencyKey) {
      headers.set("idempotency-key", options.idempotencyKey);
    }

    let response: Response;
    try {
      const init: RequestInit = {
        method: options.method ?? "GET",
        headers,
        ...(options.body === undefined
          ? {}
          : { body: JSON.stringify(options.body) }),
        ...(options.signal ? { signal: options.signal } : {}),
      };
      response = await this.fetchImpl(url, init);
    } catch (error) {
      if (error instanceof Error && error.name === "AbortError") throw error;
      throw new BackendApiError(
        0,
        "backend_unavailable",
        "The Callperator API could not be reached",
      );
    }

    if (response.status === 204) return undefined as T;

    let value: unknown;
    try {
      value = await response.json();
    } catch {
      if (!response.ok) throw backendError(response.status, undefined);
      throw new BackendApiError(
        response.status,
        "invalid_backend_response",
        "The Callperator API returned an invalid response",
      );
    }

    if (!response.ok) throw backendError(response.status, value);
    return value as T;
  }
}
