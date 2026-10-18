import { describe, expect, it } from "vitest";
import { loadConfig } from "./config.ts";

const baseEnv = {
  SUPABASE_URL: "https://project.supabase.co",
  MCP_REQUEST_STATE_SECRET: "test-secret-that-is-at-least-32-bytes",
};

describe("loadConfig", () => {
  it("loads secure defaults for local development", () => {
    const config = loadConfig(baseEnv);
    expect(config.host).toBe("127.0.0.1");
    expect(config.port).toBe(3001);
    expect(config.publicUrl.toString()).toBe("http://127.0.0.1:3001/mcp");
    expect(config.backendApiUrl.toString()).toBe("http://127.0.0.1:8080/");
    expect(config.issuer.toString()).toBe(
      "https://project.supabase.co/auth/v1",
    );
    expect(config.discoveryUrl.toString()).toBe(
      "https://project.supabase.co/.well-known/oauth-authorization-server/auth/v1",
    );
  });

  it("requires a Supabase project URL", () => {
    expect(() =>
      loadConfig({
        MCP_REQUEST_STATE_SECRET: baseEnv.MCP_REQUEST_STATE_SECRET,
      }),
    ).toThrow("SUPABASE_URL is required");
  });

  it("requires a long request-state secret", () => {
    expect(() =>
      loadConfig({ ...baseEnv, MCP_REQUEST_STATE_SECRET: "too-short" }),
    ).toThrow("MCP_REQUEST_STATE_SECRET must be at least 32 bytes");
  });

  it("requires HTTPS for a remote backend API", () => {
    expect(() =>
      loadConfig({ ...baseEnv, BACKEND_API_URL: "http://api.example.com" }),
    ).toThrow("BACKEND_API_URL must use HTTPS");
  });

  it("requires HTTPS for non-loopback public URLs", () => {
    expect(() =>
      loadConfig({ ...baseEnv, MCP_PUBLIC_URL: "http://mcp.example.com/mcp" }),
    ).toThrow("MCP_PUBLIC_URL must use HTTPS");
  });

  it("requires the public URL to identify the MCP endpoint", () => {
    expect(() =>
      loadConfig({ ...baseEnv, MCP_PUBLIC_URL: "https://mcp.example.com/" }),
    ).toThrow("MCP_PUBLIC_URL must point to the /mcp endpoint");
  });

  it("rejects invalid ports", () => {
    expect(() => loadConfig({ ...baseEnv, MCP_PORT: "70000" })).toThrow(
      "MCP_PORT",
    );
  });
});
