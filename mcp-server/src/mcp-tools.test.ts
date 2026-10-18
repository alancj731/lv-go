import {
  OAuthError,
  OAuthErrorCode,
  type AuthInfo,
  type OAuthMetadata,
  type OAuthTokenVerifier,
} from "@modelcontextprotocol/server";
import type { Hono } from "hono";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { createApp } from "./app.ts";
import { loadConfig } from "./config.ts";

const CONTACT_ID = "11111111-1111-4111-8111-111111111111";
const TEMPLATE_ID = "22222222-2222-4222-8222-222222222222";
const VERSION_ID = "33333333-3333-4333-8333-333333333333";
const PROFILE_ID = "44444444-4444-4444-8444-444444444444";
const CALL_ID = "55555555-5555-4555-8555-555555555555";
const SCHEDULE_ID = "66666666-6666-4666-8666-666666666666";

const config = loadConfig({
  SUPABASE_URL: "https://project.supabase.co",
  BACKEND_API_URL: "https://api.example.com",
  MCP_REQUEST_STATE_SECRET: "test-secret-that-is-at-least-32-bytes",
});
const oauthMetadata = {
  issuer: "https://project.supabase.co/auth/v1",
  authorization_endpoint: "https://project.supabase.co/auth/v1/oauth/authorize",
  token_endpoint: "https://project.supabase.co/auth/v1/oauth/token",
  registration_endpoint: "https://project.supabase.co/auth/v1/oauth/register",
  response_types_supported: ["code"],
  grant_types_supported: ["authorization_code", "refresh_token"],
  code_challenge_methods_supported: ["S256"],
  token_endpoint_auth_methods_supported: ["none"],
} as OAuthMetadata;
const authInfo: AuthInfo = {
  token: "valid-token",
  clientId: "oauth-client-123",
  scopes: [],
  expiresAt: Math.floor(Date.now() / 1000) + 3_600,
  extra: { userId: "user-123" },
};
const verifier: OAuthTokenVerifier = {
  async verifyAccessToken(token) {
    if (token === authInfo.token) return authInfo;
    throw new OAuthError(OAuthErrorCode.InvalidToken, "invalid token");
  },
};

const contact = {
  id: CONTACT_ID,
  user_id: "must-not-leak",
  kind: "business",
  display_name: "Example Restaurant",
  phone_e164: "+12045550123",
  do_not_call_at: null,
  idempotency_key: "must-not-leak",
};
const callingTemplate = {
  id: TEMPLATE_ID,
  user_id: "must-not-leak",
  name: "Restaurant booking",
  description: "Book a table",
  is_default: true,
  template_kind: "restaurant_booking",
  active_version_id: VERSION_ID,
  active_version_number: 1,
  active_voice_name: "Elise",
  created_at: "2026-09-20T12:00:00Z",
};
const callerProfile = {
  id: PROFILE_ID,
  user_id: "must-not-leak",
  kind: "personal",
  display_name: "Jian",
  is_default: true,
  legal_name: "Jian Example",
  business_name: null,
  business_category: null,
  description: null,
  email: null,
  callback_phone_e164: "+12045550999",
  website: null,
  preferred_language: "en",
  timezone: "America/Winnipeg",
  default_address_id: null,
  default_phone_number_id: null,
};
const call = {
  id: CALL_ID,
  user_id: "must-not-leak",
  agent_version_id: VERSION_ID,
  caller_profile_id: PROFILE_ID,
  contact_id: CONTACT_ID,
  scheduled_call_id: null,
  to_phone_e164: "+12045550123",
  from_phone_e164: "+12045550000",
  instructions: "Book for two",
  caller_context_fields: ["preferred_name", "business_name", "callback_phone"],
  status: "queued",
  idempotency_key: "must-not-leak",
};

function backendResponse(url: URL, init?: RequestInit): Response {
  if (url.pathname === "/v1/contacts" && init?.method !== "POST") {
    return Response.json({
      items: [contact],
      pagination: { limit: 25, offset: 0 },
    });
  }
  if (url.pathname === `/v1/contacts/${CONTACT_ID}`) {
    return Response.json(contact);
  }
  if (url.pathname === "/v1/agents") {
    return Response.json({ items: [callingTemplate] });
  }
  if (url.pathname === "/v1/caller-profiles") {
    return Response.json({ items: [callerProfile] });
  }
  if (url.pathname === "/v1/billing/credits") {
    return Response.json({
      user_id: "must-not-leak",
      currency: "USD",
      balance_cents: 2_000,
      reserved_cents: 500,
    });
  }
  if (url.pathname === "/v1/calls" && init?.method !== "POST") {
    return Response.json({
      items: [call],
      pagination: { limit: 25, offset: 0, has_more: false },
    });
  }
  if (url.pathname === `/v1/calls/${CALL_ID}`) {
    return Response.json({
      call,
      transcript: {
        schema_version: 1,
        source: "livekit",
        document: "transcript",
        finalized_at: "2026-09-20T13:00:00Z",
      },
      analysis: {
        status: "completed",
        outcome: "booked",
        goal_completed: true,
        summary: "A table was booked.",
        callback_required: false,
        do_not_call: false,
        model_name: "must-not-leak",
      },
      recording: {
        status: "available",
        mime_type: "audio/ogg",
        size_bytes: 1234,
        duration_seconds: 90,
        object_key: "must-not-leak",
      },
    });
  }
  if (url.pathname === "/v1/calls" && init?.method === "POST") {
    return Response.json(call, { status: 201 });
  }
  if (url.pathname === "/v1/schedules" && init?.method === "POST") {
    const input = JSON.parse(String(init.body)) as {
      scheduled_for: string;
      timezone: string;
    };
    return Response.json(
      {
        schedule: {
          id: SCHEDULE_ID,
          scheduled_for: input.scheduled_for,
          timezone: input.timezone,
          status: "pending",
          triggered_at: null,
          canceled_at: null,
          failure_reason: null,
        },
        call: { ...call, scheduled_call_id: SCHEDULE_ID, status: "scheduled" },
      },
      { status: 201 },
    );
  }
  if (
    url.pathname === `/v1/schedules/${SCHEDULE_ID}` &&
    init?.method === "DELETE"
  ) {
    return Response.json({
      schedule: {
        id: SCHEDULE_ID,
        scheduled_for: "2026-09-21T18:00:00Z",
        timezone: "America/Winnipeg",
        status: "canceled",
        triggered_at: null,
        canceled_at: "2026-09-20T18:00:00Z",
        failure_reason: null,
      },
      call: { ...call, scheduled_call_id: SCHEDULE_ID, status: "canceled" },
    });
  }
  return Response.json(
    { error: { code: "not_found", message: "test route not found" } },
    { status: 404 },
  );
}

async function responseBody(
  response: Response,
): Promise<Record<string, unknown>> {
  const text = await response.text();
  if (response.headers.get("content-type")?.includes("application/json")) {
    return JSON.parse(text);
  }
  const dataLine = text.split("\n").find((line) => line.startsWith("data: "));
  if (!dataLine) throw new Error(`Missing MCP data line: ${text}`);
  return JSON.parse(dataLine.slice("data: ".length));
}

async function rpc(
  app: Hono,
  id: number,
  method: string,
  params: Record<string, unknown>,
): Promise<Record<string, unknown>> {
  const modern = typeof params._meta === "object" && params._meta !== null;
  const headers = new Headers({
    accept: "application/json, text/event-stream",
    authorization: "Bearer valid-token",
    "content-type": "application/json",
    host: "127.0.0.1:3001",
  });
  if (modern) {
    headers.set("mcp-method", method);
    headers.set("mcp-protocol-version", "2026-07-28");
    if (typeof params.name === "string") headers.set("mcp-name", params.name);
  }
  const response = await app.request(
    new Request(config.publicUrl, {
      method: "POST",
      headers,
      body: JSON.stringify({ jsonrpc: "2.0", id, method, params }),
    }),
  );
  if (response.status !== 200) {
    throw new Error(`MCP HTTP ${response.status}: ${await response.text()}`);
  }
  return responseBody(response);
}

describe("Callperator MCP tools", () => {
  let fetchImpl: ReturnType<typeof vi.fn<typeof fetch>>;
  let app: Hono;

  beforeEach(async () => {
    fetchImpl = vi.fn<typeof fetch>(async (input, init) =>
      backendResponse(new URL(String(input)), init),
    );
    app = await createApp(config, {
      oauthMetadata,
      verifier,
      fetch: fetchImpl,
    });
  });

  it("forwards the user's bearer token and strips backend-only fields", async () => {
    const body = (await rpc(app, 1, "tools/call", {
      name: "list_contacts",
      arguments: {},
    })) as {
      result: { structuredContent: { items: Array<Record<string, unknown>> } };
    };

    expect(body.result.structuredContent.items[0]).toMatchObject({
      id: CONTACT_ID,
      display_name: "Example Restaurant",
    });
    expect(body.result.structuredContent.items[0]).not.toHaveProperty(
      "user_id",
    );
    expect(body.result.structuredContent.items[0]).not.toHaveProperty(
      "idempotency_key",
    );
    const headers = new Headers(fetchImpl.mock.calls[0]![1]?.headers);
    expect(headers.get("authorization")).toBe("Bearer valid-token");
  });

  it("computes available credit without exposing ownership fields", async () => {
    const body = (await rpc(app, 2, "tools/call", {
      name: "get_credit_balance",
      arguments: {},
    })) as {
      result: { structuredContent: Record<string, unknown> };
    };
    expect(body.result.structuredContent).toEqual({
      currency: "USD",
      balance_cents: 2_000,
      reserved_cents: 500,
      available_cents: 1_500,
    });
  });

  it.each([
    {
      tool: "get_contact",
      arguments: { contact_id: CONTACT_ID },
      path: `/v1/contacts/${CONTACT_ID}`,
    },
    {
      tool: "list_calls",
      arguments: { status: "queued", phone: "204-555" },
      path: "/v1/calls",
    },
    {
      tool: "get_call",
      arguments: { call_id: CALL_ID },
      path: `/v1/calls/${CALL_ID}`,
    },
    {
      tool: "list_caller_profiles",
      arguments: {},
      path: "/v1/caller-profiles",
    },
    {
      tool: "list_calling_templates",
      arguments: {},
      path: "/v1/agents",
    },
  ])("routes $tool through $path", async ({ tool, arguments: args, path }) => {
    const body = (await rpc(app, 10, "tools/call", {
      name: tool,
      arguments: args,
    })) as { result: { isError?: boolean; structuredContent: unknown } };
    expect(body.result.isError).not.toBe(true);
    expect(body.result.structuredContent).toBeDefined();
    expect(
      fetchImpl.mock.calls.some(
        ([input]) => new URL(String(input)).pathname === path,
      ),
    ).toBe(true);
    expect(JSON.stringify(body.result.structuredContent)).not.toContain(
      "must-not-leak",
    );
  });

  it("cancels a schedule through the owned backend route", async () => {
    const body = (await rpc(app, 3, "tools/call", {
      name: "cancel_scheduled_call",
      arguments: { schedule_id: SCHEDULE_ID },
    })) as {
      result: { structuredContent: { schedule: { status: string } } };
    };
    expect(body.result.structuredContent.schedule.status).toBe("canceled");
    const callRecord = fetchImpl.mock.calls.find(([input]) =>
      new URL(String(input)).pathname.includes("/v1/schedules/"),
    );
    expect(callRecord?.[1]?.method).toBe("DELETE");
  });

  it("requires confirmation before posting a call and reuses sealed idempotency", async () => {
    const modernMeta = {
      "io.modelcontextprotocol/protocolVersion": "2026-07-28",
      "io.modelcontextprotocol/clientCapabilities": {
        elicitation: { form: {} },
      },
    };
    const argumentsValue = {
      calling_template_id: TEMPLATE_ID,
      caller_profile_id: PROFILE_ID,
      contact_id: CONTACT_ID,
      instructions: "Book for two",
    };
    const first = (await rpc(app, 4, "tools/call", {
      name: "place_call",
      arguments: argumentsValue,
      _meta: modernMeta,
    })) as {
      result: {
        resultType: string;
        requestState: string;
        inputRequests: Record<string, unknown>;
      };
    };

    expect(first.result.resultType).toBe("input_required");
    expect(first.result.inputRequests).toHaveProperty("confirm");
    expect(
      fetchImpl.mock.calls.filter(
        ([input, init]) =>
          new URL(String(input)).pathname === "/v1/calls" &&
          init?.method === "POST",
      ),
    ).toHaveLength(0);

    const tampered = (await rpc(app, 5, "tools/call", {
      name: "place_call",
      arguments: { ...argumentsValue, instructions: "Different request" },
      inputResponses: {
        confirm: { action: "accept", content: { confirm: true } },
      },
      requestState: first.result.requestState,
      _meta: modernMeta,
    })) as {
      result: { isError: boolean; content: Array<{ text: string }> };
    };
    expect(tampered.result.isError).toBe(true);
    expect(tampered.result.content[0]!.text).toContain("invalid_confirmation");

    const second = (await rpc(app, 6, "tools/call", {
      name: "place_call",
      arguments: argumentsValue,
      inputResponses: {
        confirm: { action: "accept", content: { confirm: true } },
      },
      requestState: first.result.requestState,
      _meta: modernMeta,
    })) as {
      result: {
        structuredContent: { executed: boolean; call: { id: string } };
      };
    };
    expect(second.result.structuredContent).toMatchObject({
      executed: true,
      call: { id: CALL_ID },
    });

    const posts = fetchImpl.mock.calls.filter(
      ([input, init]) =>
        new URL(String(input)).pathname === "/v1/calls" &&
        init?.method === "POST",
    );
    expect(posts).toHaveLength(1);
    const headers = new Headers(posts[0]![1]?.headers);
    expect(headers.get("idempotency-key")).toMatch(
      /^[0-9a-f]{8}-[0-9a-f-]{27}$/,
    );
    const postedBody = JSON.parse(String(posts[0]![1]?.body));
    expect(postedBody).not.toHaveProperty("do_not_call_override_reason");
    expect(postedBody.caller_context_fields).toEqual([
      "preferred_name",
      "business_name",
      "callback_phone",
    ]);

    await rpc(app, 7, "tools/call", {
      name: "place_call",
      arguments: argumentsValue,
      inputResponses: {
        confirm: { action: "accept", content: { confirm: true } },
      },
      requestState: first.result.requestState,
      _meta: modernMeta,
    });
    const replayPosts = fetchImpl.mock.calls.filter(
      ([input, init]) =>
        new URL(String(input)).pathname === "/v1/calls" &&
        init?.method === "POST",
    );
    expect(replayPosts).toHaveLength(2);
    expect(
      new Headers(replayPosts[1]![1]?.headers).get("idempotency-key"),
    ).toBe(headers.get("idempotency-key"));
  });

  it("uses a signed two-step confirmation on a 2025-era connection", async () => {
    const argumentsValue = {
      calling_template_id: TEMPLATE_ID,
      caller_profile_id: PROFILE_ID,
      contact_id: CONTACT_ID,
      instructions: "Book for two",
    };
    const first = (await rpc(app, 20, "tools/call", {
      name: "place_call",
      arguments: argumentsValue,
    })) as {
      result: {
        structuredContent: {
          executed: false;
          reason: string;
          confirmation_token: string;
          confirmation_message: string;
        };
      };
    };

    expect(first.result.structuredContent).toMatchObject({
      executed: false,
      reason: "confirmation_required",
    });
    expect(first.result.structuredContent.confirmation_token).toMatch(/^v1\./);
    expect(first.result.structuredContent.confirmation_message).toContain(
      "Example Restaurant",
    );
    expect(
      fetchImpl.mock.calls.some(([, init]) => init?.method === "POST"),
    ).toBe(false);

    const tampered = (await rpc(app, 21, "tools/call", {
      name: "place_call",
      arguments: {
        ...argumentsValue,
        instructions: "Changed after confirmation",
        confirmation_token: first.result.structuredContent.confirmation_token,
      },
    })) as {
      result: { isError: boolean; content: Array<{ text: string }> };
    };
    expect(tampered.result.isError).toBe(true);
    expect(tampered.result.content[0]!.text).toContain("invalid_confirmation");
    expect(
      fetchImpl.mock.calls.some(([, init]) => init?.method === "POST"),
    ).toBe(false);

    const second = (await rpc(app, 22, "tools/call", {
      name: "place_call",
      arguments: {
        ...argumentsValue,
        confirmation_token: first.result.structuredContent.confirmation_token,
      },
    })) as {
      result: {
        structuredContent: { executed: boolean; call: { id: string } };
      };
    };
    expect(second.result.structuredContent).toMatchObject({
      executed: true,
      call: { id: CALL_ID },
    });
  });

  it("does not post a call when confirmation is declined", async () => {
    const modernMeta = {
      "io.modelcontextprotocol/protocolVersion": "2026-07-28",
      "io.modelcontextprotocol/clientCapabilities": {
        elicitation: { form: {} },
      },
    };
    const argumentsValue = {
      calling_template_id: TEMPLATE_ID,
      caller_profile_id: PROFILE_ID,
      to_phone_e164: "+12045550124",
    };
    const first = (await rpc(app, 8, "tools/call", {
      name: "place_call",
      arguments: argumentsValue,
      _meta: modernMeta,
    })) as { result: { requestState: string } };
    const declined = (await rpc(app, 9, "tools/call", {
      name: "place_call",
      arguments: argumentsValue,
      inputResponses: {
        confirm: { action: "accept", content: { confirm: false } },
      },
      requestState: first.result.requestState,
      _meta: modernMeta,
    })) as {
      result: { structuredContent: Record<string, unknown> };
    };
    expect(declined.result.structuredContent).toEqual({
      executed: false,
      reason: "not_confirmed",
    });
    expect(
      fetchImpl.mock.calls.some(([, init]) => init?.method === "POST"),
    ).toBe(false);
  });

  it("confirms and creates a future schedule", async () => {
    const modernMeta = {
      "io.modelcontextprotocol/protocolVersion": "2026-07-28",
      "io.modelcontextprotocol/clientCapabilities": {
        elicitation: { form: {} },
      },
    };
    const scheduledFor = new Date(Date.now() + 3_600_000).toISOString();
    const argumentsValue = {
      scheduled_for: scheduledFor,
      timezone: "America/Winnipeg",
      call: {
        calling_template_id: TEMPLATE_ID,
        caller_profile_id: PROFILE_ID,
        contact_id: CONTACT_ID,
      },
    };
    const first = (await rpc(app, 11, "tools/call", {
      name: "schedule_call",
      arguments: argumentsValue,
      _meta: modernMeta,
    })) as { result: { requestState: string } };
    const confirmed = (await rpc(app, 12, "tools/call", {
      name: "schedule_call",
      arguments: argumentsValue,
      inputResponses: {
        confirm: { action: "accept", content: { confirm: true } },
      },
      requestState: first.result.requestState,
      _meta: modernMeta,
    })) as {
      result: {
        structuredContent: {
          executed: boolean;
          schedule: { id: string; scheduled_for: string };
        };
      };
    };
    expect(confirmed.result.structuredContent).toMatchObject({
      executed: true,
      schedule: { id: SCHEDULE_ID, scheduled_for: scheduledFor },
    });
    const post = fetchImpl.mock.calls.find(
      ([input, init]) =>
        new URL(String(input)).pathname === "/v1/schedules" &&
        init?.method === "POST",
    );
    expect(post).toBeDefined();
    expect(new Headers(post![1]?.headers).get("idempotency-key")).toBeTruthy();
  });

  it("uses signed two-step confirmation to schedule on a 2025-era connection", async () => {
    const scheduledFor = new Date(Date.now() + 3_600_000).toISOString();
    const argumentsValue = {
      scheduled_for: scheduledFor,
      timezone: "America/Winnipeg",
      call: {
        calling_template_id: TEMPLATE_ID,
        caller_profile_id: PROFILE_ID,
        contact_id: CONTACT_ID,
      },
    };
    const first = (await rpc(app, 30, "tools/call", {
      name: "schedule_call",
      arguments: argumentsValue,
    })) as {
      result: {
        structuredContent: {
          reason: string;
          confirmation_token: string;
        };
      };
    };
    expect(first.result.structuredContent.reason).toBe("confirmation_required");

    const second = (await rpc(app, 31, "tools/call", {
      name: "schedule_call",
      arguments: {
        ...argumentsValue,
        confirmation_token: first.result.structuredContent.confirmation_token,
      },
    })) as {
      result: {
        structuredContent: {
          executed: boolean;
          schedule: { id: string };
        };
      };
    };
    expect(second.result.structuredContent).toMatchObject({
      executed: true,
      schedule: { id: SCHEDULE_ID },
    });
  });

  it("fails closed before confirmation for a do-not-call contact", async () => {
    fetchImpl.mockImplementation(async (input, init) => {
      const url = new URL(String(input));
      if (url.pathname === `/v1/contacts/${CONTACT_ID}`) {
        return Response.json({
          ...contact,
          do_not_call_at: "2026-09-20T12:00:00Z",
        });
      }
      return backendResponse(url, init);
    });
    const body = (await rpc(app, 6, "tools/call", {
      name: "place_call",
      arguments: {
        calling_template_id: TEMPLATE_ID,
        caller_profile_id: PROFILE_ID,
        contact_id: CONTACT_ID,
      },
    })) as {
      result: { isError: boolean; content: Array<{ text: string }> };
    };
    expect(body.result.isError).toBe(true);
    expect(body.result.content[0]!.text).toContain("do_not_call");
    expect(
      fetchImpl.mock.calls.some(([, init]) => init?.method === "POST"),
    ).toBe(false);
  });
});
