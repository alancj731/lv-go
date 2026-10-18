import { spawnSync } from "node:child_process";
import { fileURLToPath } from "node:url";
import path from "node:path";

const projectRef = process.env.SUPABASE_PROJECT_REF?.trim();
const accessToken = process.env.SUPABASE_ACCESS_TOKEN?.trim();

if (!projectRef) {
  console.error(
    "SUPABASE_PROJECT_REF is missing. Add it to the repository's .env file.",
  );
  process.exit(1);
}

if (!/^[a-z0-9]+$/.test(projectRef)) {
  console.error("SUPABASE_PROJECT_REF must contain only lowercase letters and digits.");
  process.exit(1);
}

if (!accessToken) {
  console.error(
    [
      "Supabase CLI authentication is missing.",
      "Add SUPABASE_ACCESS_TOKEN to .env or run `pnpm exec supabase login`.",
      "Create a token at https://supabase.com/dashboard/account/tokens.",
    ].join("\n"),
  );
  process.exit(1);
}

const scriptDirectory = path.dirname(fileURLToPath(import.meta.url));
const repositoryRoot = path.resolve(scriptDirectory, "..");
const executable = path.join(
  repositoryRoot,
  "node_modules",
  ".bin",
  process.platform === "win32" ? "supabase.cmd" : "supabase",
);

const result = spawnSync(
  executable,
  ["link", "--project-ref", projectRef],
  {
    cwd: repositoryRoot,
    env: process.env,
    stdio: "inherit",
  },
);

if (result.error) {
  console.error(`Unable to start the Supabase CLI: ${result.error.message}`);
  process.exit(1);
}

process.exit(result.status ?? 1);
