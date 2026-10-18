import { spawn } from "node:child_process";

const allServices = [
  ["api", "dev:api"],
  ["outbox", "dev:outbox"],
  ["dispatcher", "dev:dispatcher"],
  ["agent", "dev:agent"],
  ["web", "dev:web"],
  ["mcp", "dev:mcp"],
];

// DEV_SKIP=agent leaves the LiveKit worker to the deployed Cloud agent. Running both registers
// two workers under the same LIVEKIT_AGENT_NAME, and a dispatch lands on whichever claims it.
const skipped = (process.env.DEV_SKIP ?? "")
  .split(",")
  .map((name) => name.trim())
  .filter(Boolean);

const unknown = skipped.filter((name) => !allServices.some(([service]) => service === name));
if (unknown.length > 0) {
  console.error(
    `DEV_SKIP names unknown service(s): ${unknown.join(", ")}. ` +
      `Known services: ${allServices.map(([service]) => service).join(", ")}.`,
  );
  process.exit(1);
}

const services = allServices.filter(([name]) => !skipped.includes(name));
if (skipped.length > 0) {
  console.log(`[dev] skipping ${skipped.join(", ")}; starting ${services.map(([name]) => name).join(", ")}`);
}

const children = new Map();
let stopping = false;

function write(name, stream, chunk) {
  const prefix = `[${name}] `;
  const output = chunk.toString();
  stream.write(output.split(/(?<=\n)/).map((line) => `${prefix}${line}`).join(""));
}

// Each service is spawned as its own process group leader, so signalling -pid reaches the
// whole tree. Signalling the child alone only reaches the `pnpm run` wrapper: `next-server`
// and `go run`'s compiled binary are grandchildren and survive, then hold ports 3000 and
// 8080 against the next start.
function signalGroup(child, signal) {
  if (child.exitCode !== null || child.signalCode !== null) return;
  try {
    process.kill(-child.pid, signal);
  } catch {
    // The group is already gone, or the child never started; fall back to the child alone.
    try {
      child.kill(signal);
    } catch {
      // Nothing left to signal.
    }
  }
}

function stop(code = 0) {
  if (stopping) return;
  stopping = true;

  for (const child of children.values()) {
    signalGroup(child, "SIGTERM");
  }

  setTimeout(() => {
    for (const child of children.values()) {
      signalGroup(child, "SIGKILL");
    }
    process.exit(code);
  }, 5_000).unref();
}

for (const [name, script] of services) {
  const child = spawn("pnpm", ["run", script], {
    cwd: new URL("../", import.meta.url),
    env: process.env,
    // Not inherited, because a shared group would deliver Ctrl+C straight to every
    // grandchild and skip the ordered shutdown in stop().
    stdio: ["ignore", "pipe", "pipe"],
    detached: true,
  });
  children.set(name, child);
  child.stdout.on("data", (chunk) => write(name, process.stdout, chunk));
  child.stderr.on("data", (chunk) => write(name, process.stderr, chunk));
  child.on("error", (error) => {
    console.error(`[${name}] failed to start: ${error.message}`);
    stop(1);
  });
  child.on("exit", (code, signal) => {
    if (!stopping) {
      console.error(`[${name}] exited unexpectedly (${signal ?? `code ${code ?? 1}`})`);
      stop(code ?? 1);
    }
  });
}

for (const signal of ["SIGINT", "SIGTERM"]) {
  process.on(signal, () => stop(0));
}
