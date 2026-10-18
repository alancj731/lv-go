import { describe, expect, it, vi } from "vitest";
import { loadConfig } from "./config.ts";
import { loadOAuthMetadata } from "./oauth-metadata.ts";

const config = loadConfig({
  SUPABASE_URL: "https://project.supabase.co",
  MCP_REQUEST_STATE_SECRET: "test-secret-that-is-at-least-32-bytes",
});
const metadata = {
  issuer: "https://project.supabase.co/auth/v1",
  authorization_endpoint: "https://project.supabase.co/auth/v1/oauth/authorize",
  token_endpoint: "https://project.supabase.co/auth/v1/oauth/token",
  registration_endpoint: "https://project.supabase.co/auth/v1/oauth/register",
  response_types_supported: ["code"],
  code_challenge_methods_supported: ["S256"],
};

describe("loadOAuthMetadata", () => {
  it("loads and validates Supabase discovery metadata", async () => {
    const fetchImpl = vi
      .fn<typeof fetch>()
      .mockResolvedValue(Response.json(metadata));
    await expect(loadOAuthMetadata(config, fetchImpl)).resolves.toMatchObject(
      metadata,
    );
    expect(fetchImpl).toHaveBeenCalledWith(
      config.discoveryUrl,
      expect.objectContaining({ headers: { accept: "application/json" } }),
    );
  });

  it("rejects issuer mix-ups", async () => {
    const fetchImpl = vi.fn<typeof fetch>().mockResolvedValue(
      Response.json({
        ...metadata,
        issuer: "https://attacker.example/auth/v1",
      }),
    );
    await expect(loadOAuthMetadata(config, fetchImpl)).rejects.toThrow(
      "issuer does not match",
    );
  });

  it("requires dynamic client registration metadata", async () => {
    const fetchImpl = vi
      .fn<typeof fetch>()
      .mockResolvedValue(
        Response.json({ ...metadata, registration_endpoint: undefined }),
      );
    await expect(loadOAuthMetadata(config, fetchImpl)).rejects.toThrow(
      "invalid metadata",
    );
  });

  it("fails startup when discovery is unavailable", async () => {
    const fetchImpl = vi
      .fn<typeof fetch>()
      .mockResolvedValue(new Response("", { status: 503 }));
    await expect(loadOAuthMetadata(config, fetchImpl)).rejects.toThrow(
      "HTTP 503",
    );
  });
});
