import {
  OAuthError,
  OAuthErrorCode,
  type AuthInfo,
  type OAuthMetadata,
  type OAuthTokenVerifier,
} from "@modelcontextprotocol/server";
import { beforeAll, describe, expect, it } from "vitest";
import type { Hono } from "hono";
import { createApp } from "./app.ts";
import { loadConfig } from "./config.ts";

const config = loadConfig({
  SUPABASE_URL: "https://project.supabase.co",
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
  scopes_supported: ["openid", "email", "profile", "phone"],
} as OAuthMetadata;

const authInfo: AuthInfo = {
  token: "valid-token",
  clientId: "oauth-client-123",
  scopes: ["email"],
  expiresAt: Math.floor(Date.now() / 1000) + 3_600,
  extra: { userId: "user-123" },
};

const verifier: OAuthTokenVerifier = {
  async verifyAccessToken(token) {
    if (token === authInfo.token) return authInfo;
    throw new OAuthError(
      OAuthErrorCode.InvalidToken,
      "The access token is invalid or expired",
    );
  },
};

let app: Hono;

beforeAll(async () => {
  app = await createApp(config, { oauthMetadata, verifier });
});

function mcpRequest(
  token?: string,
  body: Record<string, unknown> = {
    jsonrpc: "2.0",
    id: 1,
    method: "tools/call",
    params: { name: "whoami", arguments: {} },
  },
): Request {
  const headers = new Headers({
    accept: "application/json, text/event-stream",
    "content-type": "application/json",
    host: "127.0.0.1:3001",
  });
  if (token) headers.set("authorization", `Bearer ${token}`);
  return new Request(config.publicUrl, {
    method: "POST",
    headers,
    body: JSON.stringify(body),
  });
}

async function mcpBody(response: Response): Promise<Record<string, unknown>> {
  const responseText = await response.text();
  const dataLine = responseText
    .split("\n")
    .find((line) => line.startsWith("data: "));
  expect(dataLine).toBeDefined();
  return JSON.parse(dataLine!.slice("data: ".length));
}

describe("authenticated MCP app", () => {
  it("keeps health and discovery public", async () => {
    const health = await app.request(
      new Request("http://127.0.0.1:3001/healthz", {
        headers: { host: "127.0.0.1:3001" },
      }),
    );
    expect(health.status).toBe(200);
    await expect(health.json()).resolves.toEqual({ status: "ok" });

    const metadataResponse = await app.request(
      new Request(
        "http://127.0.0.1:3001/.well-known/oauth-protected-resource/mcp",
        {
          headers: { host: "127.0.0.1:3001" },
        },
      ),
    );
    expect(metadataResponse.status).toBe(200);
    await expect(metadataResponse.json()).resolves.toMatchObject({
      resource: "http://127.0.0.1:3001/mcp",
      authorization_servers: ["https://project.supabase.co/auth/v1"],
    });
  });

  it("challenges requests without a bearer token", async () => {
    const response = await app.request(mcpRequest());
    expect(response.status).toBe(401);
    expect(response.headers.get("www-authenticate")).toContain(
      'resource_metadata="http://127.0.0.1:3001/.well-known/oauth-protected-resource/mcp"',
    );
  });

  it("rejects invalid bearer tokens", async () => {
    const response = await app.request(mcpRequest("invalid-token"));
    expect(response.status).toBe(401);
    await expect(response.json()).resolves.toMatchObject({
      error: "invalid_token",
    });
  });

  it("returns only the authenticated identity from whoami", async () => {
    const response = await app.request(mcpRequest("valid-token"));
    expect(response.status).toBe(200);
    const responseText = await response.text();
    const dataLine = responseText
      .split("\n")
      .find((line) => line.startsWith("data: "));
    expect(dataLine).toBeDefined();
    const body = JSON.parse(dataLine!.slice("data: ".length));
    expect(body).toMatchObject({
      result: {
        structuredContent: {
          user_id: "user-123",
          client_id: "oauth-client-123",
        },
      },
    });
    expect(responseText).not.toContain("valid-token");
  });

  it("advertises whoami and all ten Callperator API tools", async () => {
    const response = await app.request(
      mcpRequest("valid-token", {
        jsonrpc: "2.0",
        id: 2,
        method: "tools/list",
        params: {},
      }),
    );
    const body = (await mcpBody(response)) as {
      result: { tools: Array<{ name: string }> };
    };
    const names = body.result.tools.map((tool: { name: string }) => tool.name);
    expect(names).toEqual([
      "whoami",
      "list_contacts",
      "get_contact",
      "list_calls",
      "get_call",
      "get_credit_balance",
      "list_caller_profiles",
      "list_calling_templates",
      "place_call",
      "schedule_call",
      "cancel_scheduled_call",
    ]);
  });

  it("returns a JSON 404 for unknown routes", async () => {
    const response = await app.request(
      new Request("http://127.0.0.1:3001/unknown", {
        headers: { host: "127.0.0.1:3001" },
      }),
    );
    expect(response.status).toBe(404);
    await expect(response.json()).resolves.toEqual({ error: "not_found" });
  });
});
