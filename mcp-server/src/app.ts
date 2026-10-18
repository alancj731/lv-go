import { createMcpHonoApp } from "@modelcontextprotocol/hono";
import {
  createMcpHandler,
  getOAuthProtectedResourceMetadataUrl,
  oauthMetadataResponse,
  requireBearerAuth,
  type OAuthMetadata,
  type OAuthTokenVerifier,
} from "@modelcontextprotocol/server";
import type { McpConfig } from "./config.ts";
import { createCallperatorMcpServer } from "./mcp.ts";
import { loadOAuthMetadata } from "./oauth-metadata.ts";
import { createSupabaseTokenVerifier } from "./token-verifier.ts";

export type AppDependencies = {
  fetch?: typeof fetch;
  oauthMetadata?: OAuthMetadata;
  verifier?: OAuthTokenVerifier;
};

export async function createApp(
  config: McpConfig,
  dependencies: AppDependencies = {},
) {
  const oauthMetadata =
    dependencies.oauthMetadata ??
    (await loadOAuthMetadata(config, dependencies.fetch ?? globalThis.fetch));
  const verifier = dependencies.verifier ?? createSupabaseTokenVerifier(config);
  const resourceMetadataUrl = getOAuthProtectedResourceMetadataUrl(
    config.publicUrl,
  );
  const authGate = requireBearerAuth({ verifier, resourceMetadataUrl });
  const mcpHandler = createMcpHandler(({ authInfo, era }) =>
    createCallperatorMcpServer(authInfo, {
      backendApiUrl: config.backendApiUrl,
      requestStateSecret: config.requestStateSecret,
      protocolEra: era,
      ...(dependencies.fetch ? { fetch: dependencies.fetch } : {}),
    }),
  );

  const app = createMcpHonoApp({
    host: config.host,
    allowedHosts: [config.publicUrl.hostname],
    allowedOrigins: [config.publicUrl.hostname],
  });

  app.use("*", async (context, next) => {
    const metadataResponse = oauthMetadataResponse(context.req.raw, {
      oauthMetadata,
      resourceName: "Callperator MCP",
      resourceServerUrl: config.publicUrl,
    });
    if (metadataResponse) return metadataResponse;
    await next();
  });

  app.get("/healthz", (context) => context.json({ status: "ok" }));
  app.all("/mcp", async (context) => {
    const authInfo = await authGate(context.req.raw);
    if (authInfo instanceof Response) return authInfo;
    return mcpHandler.fetch(context.req.raw, { authInfo });
  });
  app.notFound((context) => context.json({ error: "not_found" }, 404));

  return app;
}
