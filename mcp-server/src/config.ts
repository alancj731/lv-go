const DEFAULT_HOST = "127.0.0.1";
const DEFAULT_PORT = 3001;
const DEFAULT_PUBLIC_URL = `http://${DEFAULT_HOST}:${DEFAULT_PORT}/mcp`;
const DEFAULT_BACKEND_API_URL = "http://127.0.0.1:8080";

export type McpConfig = {
  host: string;
  port: number;
  publicUrl: URL;
  backendApiUrl: URL;
  requestStateSecret: string;
  supabaseUrl: URL;
  issuer: URL;
  discoveryUrl: URL;
  jwksUrl: URL;
};

function isLoopback(hostname: string): boolean {
  return (
    hostname === "localhost" ||
    hostname === "127.0.0.1" ||
    hostname === "[::1]" ||
    hostname === "::1"
  );
}

function parseAbsoluteUrl(value: string, name: string): URL {
  let url: URL;
  try {
    url = new URL(value);
  } catch {
    throw new Error(`${name} must be an absolute URL`);
  }

  if (url.username || url.password || url.search || url.hash) {
    throw new Error(
      `${name} must not contain credentials, a query string, or a fragment`,
    );
  }
  if (
    url.protocol !== "https:" &&
    !(url.protocol === "http:" && isLoopback(url.hostname))
  ) {
    throw new Error(
      `${name} must use HTTPS, except for loopback development URLs`,
    );
  }
  return url;
}

export function loadConfig(env: NodeJS.ProcessEnv = process.env): McpConfig {
  const host = env.MCP_HOST?.trim() || DEFAULT_HOST;
  const portValue = env.MCP_PORT?.trim() || String(DEFAULT_PORT);
  const port = Number(portValue);
  if (!Number.isInteger(port) || port < 1 || port > 65_535) {
    throw new Error("MCP_PORT must be an integer between 1 and 65535");
  }

  const publicUrl = parseAbsoluteUrl(
    env.MCP_PUBLIC_URL?.trim() || DEFAULT_PUBLIC_URL,
    "MCP_PUBLIC_URL",
  );
  if (publicUrl.pathname !== "/mcp") {
    throw new Error("MCP_PUBLIC_URL must point to the /mcp endpoint");
  }

  const backendApiUrl = parseAbsoluteUrl(
    env.BACKEND_API_URL?.trim() || DEFAULT_BACKEND_API_URL,
    "BACKEND_API_URL",
  );
  backendApiUrl.pathname = backendApiUrl.pathname.replace(/\/$/, "");

  const requestStateSecret = env.MCP_REQUEST_STATE_SECRET?.trim();
  if (!requestStateSecret) {
    throw new Error("MCP_REQUEST_STATE_SECRET is required");
  }
  if (new TextEncoder().encode(requestStateSecret).byteLength < 32) {
    throw new Error("MCP_REQUEST_STATE_SECRET must be at least 32 bytes");
  }

  const rawSupabaseUrl = env.SUPABASE_URL?.trim();
  if (!rawSupabaseUrl) {
    throw new Error("SUPABASE_URL is required");
  }
  const supabaseUrl = parseAbsoluteUrl(rawSupabaseUrl, "SUPABASE_URL");
  supabaseUrl.pathname = supabaseUrl.pathname.replace(/\/$/, "");

  return {
    host,
    port,
    publicUrl,
    backendApiUrl,
    requestStateSecret,
    supabaseUrl,
    issuer: new URL("/auth/v1", supabaseUrl),
    discoveryUrl: new URL(
      "/.well-known/oauth-authorization-server/auth/v1",
      supabaseUrl,
    ),
    jwksUrl: new URL("/auth/v1/.well-known/jwks.json", supabaseUrl),
  };
}
