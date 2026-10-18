import { serve } from "@hono/node-server";
import { createApp } from "./app.ts";
import { loadConfig } from "./config.ts";

async function main(): Promise<void> {
  const config = loadConfig();
  const app = await createApp(config);
  const server = serve(
    { fetch: app.fetch, hostname: config.host, port: config.port },
    () => console.error(`[mcp] listening on ${config.publicUrl.toString()}`),
  );

  let stopping = false;
  const stop = (signal: string) => {
    if (stopping) return;
    stopping = true;
    console.error(`[mcp] received ${signal}; shutting down`);
    server.close((error) => {
      if (error) {
        console.error("[mcp] shutdown failed");
        process.exitCode = 1;
      }
    });
  };

  process.on("SIGINT", () => stop("SIGINT"));
  process.on("SIGTERM", () => stop("SIGTERM"));
}

main().catch(() => {
  console.error(
    "[mcp] startup failed; check MCP and Supabase OAuth configuration",
  );
  process.exitCode = 1;
});
