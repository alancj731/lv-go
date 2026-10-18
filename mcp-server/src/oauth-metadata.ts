import type { OAuthMetadata } from "@modelcontextprotocol/server";
import * as z from "zod/v4";
import type { McpConfig } from "./config.ts";

const DISCOVERY_TIMEOUT_MS = 5_000;
const OAuthDiscoverySchema = z
  .object({
    issuer: z.url(),
    authorization_endpoint: z.url(),
    token_endpoint: z.url(),
    registration_endpoint: z.url(),
    response_types_supported: z.array(z.string()).min(1),
    code_challenge_methods_supported: z.array(z.string()).optional(),
    grant_types_supported: z.array(z.string()).optional(),
    jwks_uri: z.url().optional(),
    scopes_supported: z.array(z.string()).optional(),
    token_endpoint_auth_methods_supported: z.array(z.string()).optional(),
  })
  .passthrough();

export async function loadOAuthMetadata(
  config: McpConfig,
  fetchImpl: typeof fetch = globalThis.fetch,
): Promise<OAuthMetadata> {
  let response: Response;
  try {
    response = await fetchImpl(config.discoveryUrl, {
      headers: { accept: "application/json" },
      signal: AbortSignal.timeout(DISCOVERY_TIMEOUT_MS),
    });
  } catch (error) {
    throw new Error("Could not load Supabase OAuth discovery metadata", {
      cause: error,
    });
  }

  if (!response.ok) {
    throw new Error(
      `Supabase OAuth discovery returned HTTP ${response.status}`,
    );
  }

  let body: unknown;
  try {
    body = await response.json();
  } catch (error) {
    throw new Error("Supabase OAuth discovery returned invalid JSON", {
      cause: error,
    });
  }

  const parsed = OAuthDiscoverySchema.safeParse(body);
  if (!parsed.success) {
    throw new Error("Supabase OAuth discovery returned invalid metadata");
  }
  if (parsed.data.issuer !== config.issuer.toString()) {
    throw new Error(
      "Supabase OAuth discovery issuer does not match SUPABASE_URL",
    );
  }
  return parsed.data as OAuthMetadata;
}
