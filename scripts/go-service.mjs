import { spawn } from "node:child_process";

const allowed = new Set(["api", "outbox-worker", "call-dispatcher", "credit-adjust", "call-reap"]);
const service = process.argv[2];
const args = process.argv.slice(3).filter((arg) => arg !== "--");

if (!allowed.has(service)) {
  console.error("Usage: node scripts/go-service.mjs <api|outbox-worker|call-dispatcher|credit-adjust|call-reap>");
  process.exit(2);
}

const child = spawn("go", ["run", `./cmd/${service}`, ...args], {
  cwd: new URL("../backend-go", import.meta.url),
  env: process.env,
  stdio: "inherit",
});

for (const signal of ["SIGINT", "SIGTERM"]) {
  process.on(signal, () => child.kill(signal));
}

child.on("exit", (code, signal) => {
  if (signal) process.kill(process.pid, signal);
  process.exit(code ?? 1);
});
